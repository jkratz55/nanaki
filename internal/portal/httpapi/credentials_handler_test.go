package httpapi

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/operations"
	"github.com/jkratz55/nanaki/internal/sealing"
	"github.com/jkratz55/nanaki/internal/secret"
)

// fakeAgent answers every command to reveal credentials, unless answer returns nil.
type fakeAgent struct {
	cluster, connection string
	tracker             *operations.Tracker
	answer              func(command *agentpb.Command) *agentpb.CommandResult
}

// startAgent connects a fakeAgent to a cluster until the test ends.
func startAgent(t *testing.T, r running, cluster string) *fakeAgent {
	t.Helper()
	agent := &fakeAgent{
		cluster: cluster, connection: naming.NewID(),
		tracker: operations.NewTracker(r.store, config.Default().Operations, prometheus.NewRegistry(), zap.NewNop()),
	}
	require.NoError(t, r.store.ConnectCluster(t.Context(), dbgen.ConnectClusterParams{
		ID: cluster, ConnectionID: agent.connection, SessionID: "process-1", Replica: "replica-1", Capabilities: []byte("{}"),
	}))
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for t.Context().Err() == nil {
			time.Sleep(5 * time.Millisecond)
			agent.work(t, r.events)
		}
	}()
	t.Cleanup(func() { <-stopped })
	return agent
}

// work answers the commands that wait.
func (a *fakeAgent) work(t *testing.T, broker *events.Broker) {
	commands, err := a.tracker.Claim(t.Context(), a.cluster, a.connection)
	if t.Context().Err() != nil || !assert.NoError(t, err) {
		return
	}
	for _, command := range commands {
		if result := a.answer(command); result != nil {
			result.CommandId = command.GetId()
			assert.NoError(t, a.tracker.Finish(t.Context(), a.cluster, result))
			broker.Broadcast(events.Event{Type: events.OperationUpdated, ID: command.GetId()})
		}
	}
}

func failWith(code agentpb.CommandResult_ErrorCode) func(*agentpb.Command) *agentpb.CommandResult {
	return func(*agentpb.Command) *agentpb.CommandResult {
		return &agentpb.CommandResult{Status: agentpb.CommandResult_STATUS_FAILED, ErrorCode: code, ErrorMessage: "because"}
	}
}

func TestCredentialsHandler_RevealInstanceCredentials(t *testing.T) {
	r := start(t)
	cluster, _, _ := recordSome(t, r)
	startAgent(t, r, cluster).answer = func(command *agentpb.Command) *agentpb.CommandResult {
		credentials := sealing.Credentials{Username: "default", Password: secret.New("hunter2"), PasswordVersion: 7}
		sealed, err := credentials.Seal(command.GetReveal().GetRecipientPublicKey())
		assert.NoError(t, err)
		return &agentpb.CommandResult{Status: agentpb.CommandResult_STATUS_SUCCEEDED, Sealed: sealed}
	}
	instance := "/instances/" + r.instance(t, "a").ID.String()
	var revealed apigen.RevealedCredentials
	response := r.call(t, "ada@example.com", http.MethodPost, instance+"/credentials/reveal", nil, &revealed)
	require.Equal(t, http.StatusOK, response.status)
	assert.Equal(t, apigen.RevealedCredentials{Username: "default", Password: "hunter2", PasswordVersion: 7}, revealed)
	assert.Equal(t, []string{"no-store", "no-cache"}, []string{response.header.Get("Cache-Control"), response.header.Get("Pragma")})

	assert.Equal(t, []string{"success"}, r.outcomes(t, "credentials.reveal"))
	assert.Equal(t, []string{"succeeded without"}, r.query(t,
		`SELECT status || CASE WHEN sealed_result IS NULL THEN ' without' ELSE ' with' END FROM operations`))
	assert.Empty(t, r.query(t, `SELECT operations::text FROM operations WHERE operations::text LIKE '%hunter2%'`))
	for _, entry := range r.logs.All() {
		require.NotContains(t, entry.Message, "hunter2")
		for _, value := range entry.ContextMap() {
			require.NotContains(t, fmt.Sprint(value), "hunter2")
		}
	}
	// It is on the list of operations like any other.
	var list apigen.OperationList
	require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, instance+"/operations", nil, &list).status)
	require.Len(t, list.Items, 1)
	assert.EqualValues(t, "reveal_credentials", list.Items[0].Kind)

	// This is the only way to ask for it.
	r.refused(t, "ada@example.com", http.MethodPost, instance+"/operations", object{"kind": "reveal_credentials"}, http.StatusBadRequest)
}

func TestCredentialsHandler_RevealInstanceCredentials_Refuses(t *testing.T) {
	r := start(t)
	cluster, _, _ := recordSome(t, r)
	reveal := func(instance string) string {
		return "/instances/" + r.instance(t, instance).ID.String() + "/credentials/reveal"
	}
	r.refused(t, "ada@example.com", http.MethodPost, reveal("b"), nil, http.StatusNotFound)
	assert.EqualValues(t, "cluster_offline", r.refused(t, "ada@example.com", http.MethodPost, reveal("a"), nil, http.StatusConflict).Code)

	agent := startAgent(t, r, cluster)
	for _, test := range []struct {
		answer    agentpb.CommandResult_ErrorCode
		status    int
		code      string
		agentCode string
	}{
		{agentpb.CommandResult_ERROR_CODE_NO_CREDENTIALS, http.StatusUnprocessableEntity, "no_credentials", ""},
		{agentpb.CommandResult_ERROR_CODE_NOT_FOUND, http.StatusConflict, "invalid_state", ""},
		{agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, http.StatusBadGateway, "agent_operation_failed", "kubernetes_error"},
	} {
		agent.answer = failWith(test.answer)
		refusal := r.refused(t, "ada@example.com", http.MethodPost, reveal("a"), nil, test.status)
		assert.EqualValues(t, test.code, refusal.Code)
		assert.Equal(t, "because", refusal.Message)
		assert.Equal(t, test.agentCode, orZero(refusal.AgentErrorCode))
	}
	assert.Equal(t, []string{"denied", "error", "error", "error", "error"}, r.outcomes(t, "credentials.reveal"))
	assert.Empty(t, r.query(t, `SELECT id::text FROM audit_log WHERE details ? 'pending'`), "it is known how each of them ended")
}

func TestCredentialsHandler_RevealInstanceCredentials_DoesNotWaitForever(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	r.execute(t, `UPDATE clusters SET connected = true`)
	path := "/instances/" + r.instance(t, "a").ID.String() + "/credentials/reveal"
	began := time.Now()
	refusal := r.refused(t, "ada@example.com", http.MethodPost, path, nil, http.StatusGatewayTimeout)
	assert.EqualValues(t, "operation_timed_out", refusal.Code)
	assert.InDelta(t, 15, time.Since(began).Seconds(), 5)
	assert.Equal(t, []string{"error"}, r.outcomes(t, "credentials.reveal"))
}

func TestCredentialsHandler_HasALimitOfItsOwn(t *testing.T) {
	r := start(t)
	recordSome(t, r) // whose cluster is not connected
	path := "/instances/" + r.instance(t, "a").ID.String() + "/credentials/reveal"
	for range 10 {
		r.refused(t, "ada@example.com", http.MethodPost, path, nil, http.StatusConflict)
	}
	assert.EqualValues(t, "rate_limited", r.refused(t, "ada@example.com", http.MethodPost, path, nil, http.StatusTooManyRequests).Code)
	assert.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, "/me", nil, nil).status)
	r.refused(t, administrator, http.MethodPost, path, nil, http.StatusConflict)
	assert.Len(t, r.outcomes(t, "credentials.reveal"), 11)
}
