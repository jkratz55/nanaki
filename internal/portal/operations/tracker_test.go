package operations

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

// fixture is a connected cluster with a team's instances orders (a release) and sessions (a
// Dragonfly), and a Tracker.
type fixture struct {
	*Tracker
	store                      *db.Store
	logs                       *observer.ObservedLogs
	cluster, team, environment string
	orders, sessions           string
	connection                 string // the present one of the Agent
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	core, logs := observer.New(zap.DebugLevel)
	store := dbtest.NewStore(t)
	f := &fixture{
		Tracker: NewTracker(store, config.OperationsConfig{AckTimeout: 15 * time.Second}, prometheus.NewRegistry(), zap.New(core)),
		store:   store, logs: logs, cluster: naming.NewID(), team: naming.NewID(), environment: naming.NewID(),
		orders: naming.NewID(), sessions: naming.NewID(),
	}
	f.execute(t, `INSERT INTO clusters (id, name, display_name) VALUES ($1, 'prod-east', 'East')`, f.cluster)
	f.execute(t, `INSERT INTO teams (id, slug, name) VALUES ($1, 'payments', 'Payments')`, f.team)
	f.execute(t, `INSERT INTO environments (id, name, display_name, cluster_id, settings) VALUES ($1, 'live', 'Live', $2, '{}')`, f.environment, f.cluster)
	insert := `INSERT INTO instances (id, cluster_id, environment_id, team_id, namespace, name, engine, resource_kind, managed, status, observed, observed_uid)
		VALUES ($1, $2, $3, $4, 'data', $5, $6, $7, false, 'ready', '{}', $8)`
	f.execute(t, insert, f.orders, f.cluster, f.environment, f.team, "orders", "redis", "redis_ha_release", "uid-1")
	f.execute(t, insert, f.sessions, f.cluster, f.environment, f.team, "sessions", "dragonfly", "dragonfly", "uid-2")
	f.connect(t, "process-1", "replica-1")
	return f
}

func (f *fixture) execute(t *testing.T, statement string, arguments ...any) {
	t.Helper()
	dbtest.Execute(t, f.store, statement, arguments...)
}

// connect makes the Agent connect to a replica.
func (f *fixture) connect(t *testing.T, sessionID, replica string) {
	t.Helper()
	f.connection = naming.NewID()
	require.NoError(t, f.store.ConnectCluster(t.Context(), dbgen.ConnectClusterParams{
		ID: f.cluster, ConnectionID: f.connection, SessionID: sessionID, Replica: replica, Capabilities: []byte("{}"),
	}))
	require.NoError(t, f.AbandonOthers(t.Context(), f.cluster, sessionID))
}

func (f *fixture) create(t *testing.T, instance string, request Request) (dbgen.Operation, error) {
	t.Helper()
	return db.InTx(t.Context(), f.store, func(tx *db.Tx) (dbgen.Operation, error) {
		return Create(t.Context(), tx, audit.Source{Actor: audit.Actor{Email: "ada@example.com"}}, instance, request)
	})
}

// restart creates a restart of an instance and returns its ID.
func (f *fixture) restart(t *testing.T, instance string) string {
	t.Helper()
	operation, err := f.create(t, instance, Request{Kind: engine.OperationRestart})
	require.NoError(t, err)
	return operation.ID
}

func (f *fixture) diagnose(t *testing.T, instance string) string {
	t.Helper()
	operation, err := f.create(t, instance, Request{Kind: engine.OperationDiagnostic, Params: Params{Diagnostic: engine.DiagnosticInfo}})
	require.NoError(t, err)
	return operation.ID
}

func (f *fixture) claim(t *testing.T) (ids []string) {
	t.Helper()
	commands, err := f.Claim(t.Context(), f.cluster, f.connection)
	require.NoError(t, err)
	for _, command := range commands {
		ids = append(ids, command.GetId())
	}
	return ids
}

func (f *fixture) get(t *testing.T, id string) dbgen.Operation {
	t.Helper()
	row, err := f.store.GetOperation(t.Context(), id)
	require.NoError(t, err)
	return row.Operation
}

func (f *fixture) requireStatus(t *testing.T, id string, want Status) {
	t.Helper()
	require.Equal(t, string(want), f.get(t, id).Status)
}

func (f *fixture) acknowledge(t *testing.T, id string) {
	t.Helper()
	require.NoError(t, f.Acknowledge(t.Context(), f.cluster, &agentpb.CommandAck{CommandId: id}))
}

func (f *fixture) finish(t *testing.T, result *agentpb.CommandResult) {
	t.Helper()
	require.NoError(t, f.Finish(t.Context(), f.cluster, result))
}

// audited returns what is in the audit log.
func (f *fixture) audited(t *testing.T) []string {
	t.Helper()
	return f.query(t, `SELECT action || ' ' || outcome || ' ' || actor_email || ' ' || target_name || ' ' || details::text FROM audit_log WHERE instance_id IS NOT NULL AND team_id IS NOT NULL
		AND cluster_id IS NOT NULL ORDER BY id`)
}

func (f *fixture) query(t *testing.T, statement string) []string {
	t.Helper()
	connection, err := f.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	rows, err := connection.Query(t.Context(), statement)
	require.NoError(t, err)
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return found
}

func TestTracker_FollowsAnOperationToItsEnd(t *testing.T) {
	f := newFixture(t)
	listener, err := f.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = listener.Close(context.WithoutCancel(t.Context())) }()
	_, err = listener.Exec(t.Context(), `LISTEN nanaki_events; LISTEN nanaki_ops`)
	require.NoError(t, err)
	expect := func(want ...string) {
		t.Helper()
		for _, payload := range want {
			limited, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			message, err := listener.WaitForNotification(limited)
			cancel()
			require.NoError(t, err)
			require.Equal(t, payload, message.Channel+" "+message.Payload)
		}
	}
	operation, err := f.create(t, f.orders, Request{Kind: engine.OperationFlush, Params: Params{DB: new(3)}, ConfirmName: "orders"})
	require.NoError(t, err)
	updated := fmt.Sprintf(`nanaki_events {"type":"operation.updated","id":"%s","teamId":"%s","clusterId":"%s"}`, operation.ID, f.team, f.cluster)
	expect(updated, "nanaki_ops "+f.cluster)

	commands, err := f.Claim(t.Context(), f.cluster, f.connection)
	require.NoError(t, err)
	require.Len(t, commands, 1)
	assert.Equal(t, operation.ID, commands[0].GetId())
	assert.True(t, operation.Deadline.Equal(commands[0].GetDeadline().AsTime()))
	assert.EqualValues(t, 3, commands[0].GetFlush().GetDb())
	target := commands[0].GetTarget()
	assert.Equal(t, []string{"RESOURCE_KIND_REDIS_HA_RELEASE", "data", "orders", "uid-1"},
		[]string{target.GetKind().String(), target.GetNamespace(), target.GetName(), target.GetUid()})
	expect(updated)
	stored := f.get(t, operation.ID)
	assert.Equal(t, "dispatched", stored.Status)
	assert.Equal(t, "replica-1", *stored.DispatchedBy)
	assert.Equal(t, "process-1", *stored.AgentSessionID)
	assert.Empty(t, f.claim(t))

	f.acknowledge(t, operation.ID)
	f.acknowledge(t, operation.ID)
	stored = f.get(t, operation.ID)
	assert.Equal(t, "running", stored.Status)
	require.NotNil(t, stored.StartedAt)
	content, err := structpb.NewStruct(map[string]any{"masterPod": "orders\x00-1", "db": 3, "keysBefore": 123456789})
	require.NoError(t, err)
	f.finish(t, &agentpb.CommandResult{CommandId: operation.ID, Status: agentpb.CommandResult_STATUS_SUCCEEDED, Result: content})
	expect(updated, updated)
	stored = f.get(t, operation.ID)
	assert.Equal(t, "succeeded", stored.Status)
	assert.JSONEq(t, `{"masterPod": "orders\ufffd-1", "db": 3, "keysBefore": 123456789}`, string(stored.Result))
	assert.NotNil(t, stored.FinishedAt)

	// It is over. Whatever still comes changes nothing.
	f.finish(t, &agentpb.CommandResult{CommandId: operation.ID, Status: agentpb.CommandResult_STATUS_FAILED})
	f.acknowledge(t, operation.ID)
	f.requireStatus(t, operation.ID, StatusSucceeded)
	assert.Equal(t, []string{
		`operation.flush success ada@example.com orders {"db": 3, "operationId": "` + operation.ID + `"}`, `operation.succeeded success system orders {"kind": "flush"}`,
	}, f.audited(t))
	assert.Equal(t, 1.0, testutil.ToFloat64(f.metrics.finished.WithLabelValues("flush", "succeeded")))
	var transitions []string
	for _, entry := range f.logs.FilterLevelExact(zap.InfoLevel).All() {
		transitions = append(transitions, fmt.Sprint(entry.ContextMap()["from"], " ", entry.ContextMap()["to"]))
	}
	assert.Equal(t, []string{"queued dispatched", "dispatched running", "running succeeded"}, transitions)
}

func TestTracker_Finish_RecordsFailures(t *testing.T) {
	f := newFixture(t)
	id := f.restart(t, f.orders)
	f.claim(t)
	other := naming.NewID()
	result := &agentpb.CommandResult{
		CommandId: id, Status: agentpb.CommandResult_STATUS_REJECTED, ErrorCode: agentpb.CommandResult_ERROR_CODE_UNSUPPORTED, ErrorMessage: "OnDelete\x00",
	}
	require.NoError(t, f.Finish(t.Context(), other, result))
	f.requireStatus(t, id, StatusDispatched) // No Agent has a say in the operations of another cluster.
	require.NoError(t, f.Acknowledge(t.Context(), other, &agentpb.CommandAck{CommandId: id}))
	f.requireStatus(t, id, StatusDispatched)

	f.finish(t, result) // without an acknowledgement, which may have been lost
	stored := f.get(t, id)
	assert.Equal(t, "failed", stored.Status)
	assert.Equal(t, "unsupported", *stored.ErrorCode)
	assert.Equal(t, "OnDelete\ufffd", *stored.ErrorMessage)
	assert.Nil(t, stored.Result)
	assert.Contains(t, f.audited(t), `operation.failed error system orders {"kind": "restart", "errorCode": "unsupported"}`)

	f.finish(t, &agentpb.CommandResult{CommandId: "nonsense"})
	f.finish(t, &agentpb.CommandResult{CommandId: naming.NewID()})
	f.restart(t, f.orders) // Nothing is in the way any more.
}

func TestTracker_AddProgress_KeepsTheNewest(t *testing.T) {
	f := newFixture(t)
	id := f.restart(t, f.orders)
	f.claim(t)
	f.acknowledge(t, id)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for i := range 52 {
		require.NoError(t, f.AddProgress(t.Context(), f.cluster, &agentpb.CommandProgress{
			CommandId: id, Message: fmt.Sprintf("%d\x00", i), At: timestamppb.New(at),
		}))
	}
	assert.Equal(t, []string{"50"}, f.query(t, `SELECT jsonb_array_length(progress)::text FROM operations`))
	assert.JSONEq(t, `{"at": "2026-01-02T03:04:05Z", "message": "2\ufffd"}`, f.query(t, `SELECT (progress->0)::text FROM operations`)[0])
	assert.JSONEq(t, `{"at": "2026-01-02T03:04:05Z", "message": "51\ufffd"}`, f.query(t, `SELECT (progress->49)::text FROM operations`)[0])
	f.requireStatus(t, id, StatusRunning)
	assert.Equal(t, 2, f.logs.FilterLevelExact(zap.InfoLevel).Len(), "only changes of the status are worth a line")
}

func TestTracker_Claim_OnlyForThePresentConnection(t *testing.T) {
	f := newFixture(t)
	id := f.restart(t, f.orders)
	former := f.connection
	f.connect(t, "process-1", "replica-2")
	commands, err := f.Claim(t.Context(), f.cluster, former)
	require.NoError(t, err)
	assert.Empty(t, commands)
	other := naming.NewID()
	f.execute(t, `INSERT INTO clusters (id, name, display_name, connection_id) VALUES ($1, 'prod-west', 'West', $2)`, other, other)
	commands, err = f.Claim(t.Context(), other, other)
	require.NoError(t, err)
	assert.Empty(t, commands)
	assert.Equal(t, []string{id}, f.claim(t))
	assert.Equal(t, "replica-2", *f.get(t, id).DispatchedBy)
}

func TestTracker_Claim_OldestFirstAndNotTooMany(t *testing.T) {
	f := newFixture(t)
	var ids []string
	for i := range MaxClaim + 2 {
		// Another kind, because the number of open diagnostics is limited.
		id := f.diagnose(t, f.orders)
		f.execute(t, `UPDATE operations SET kind = 'reveal_credentials', created_at = now() - make_interval(secs => $2) WHERE id = $1`, id, float64(i))
		ids = append([]string{id}, ids...)
	}
	f.execute(t, `UPDATE operations SET deadline = now() WHERE id = $1`, ids[0])
	assert.Equal(t, ids[1:MaxClaim+1], f.claim(t), "it is too late for the first")
	assert.Equal(t, ids[MaxClaim+1:], f.claim(t))
}

// Two connections of the same Agent may look at the same time.
func TestTracker_Claim_GivesNothingToTwo(t *testing.T) {
	f := newFixture(t)
	for range 5 {
		f.diagnose(t, f.orders)
	}
	results := make(chan int, 4)
	for range cap(results) {
		go func() {
			commands, err := f.Claim(t.Context(), f.cluster, f.connection)
			assert.NoError(t, err)
			results <- len(commands)
		}()
	}
	total := 0
	for range cap(results) {
		total += <-results
	}
	assert.Equal(t, 5, total)
}

func TestTracker_Return(t *testing.T) {
	f := newFixture(t)
	id := f.restart(t, f.orders)
	commands, err := f.Claim(t.Context(), f.cluster, f.connection)
	require.NoError(t, err)
	require.NoError(t, f.Return(t.Context(), commands))
	f.requireStatus(t, id, StatusQueued)
	f.connect(t, "process-2", "replica-1")
	assert.Equal(t, []string{id}, f.claim(t), "nobody has received it, so another process may")

	f.acknowledge(t, id)
	require.NoError(t, f.Return(t.Context(), commands))
	f.requireStatus(t, id, StatusRunning)
}

func TestTracker_Jobs_SendAgainWhatGotLost(t *testing.T) {
	f := newFixture(t)
	restart, flush := f.restart(t, f.orders), f.restart(t, f.sessions)
	f.claim(t)
	f.acknowledge(t, flush)
	require.NoError(t, f.requeueLost(t.Context()))
	f.requireStatus(t, restart, StatusDispatched)

	listener, err := f.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = listener.Close(context.WithoutCancel(t.Context())) }()
	_, err = listener.Exec(t.Context(), `LISTEN nanaki_ops`)
	require.NoError(t, err)
	f.execute(t, `UPDATE operations SET dispatched_at = now() - interval '16 seconds'`)
	require.NoError(t, f.requeueLost(t.Context()))
	f.requireStatus(t, restart, StatusQueued)
	f.requireStatus(t, flush, StatusRunning)
	limited, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	message, err := listener.WaitForNotification(limited)
	require.NoError(t, err, "whoever is connected to the Agent has to know")
	assert.Equal(t, f.cluster, message.Payload)
	assert.Equal(t, []string{restart}, f.claim(t))

	// The replica that had sent it is gone, and what it had sent may be too.
	f.connect(t, "process-1", "replica-2")
	require.NoError(t, f.requeueLost(t.Context()))
	f.requireStatus(t, restart, StatusQueued)
	f.acknowledge(t, restart) // It had arrived after all.
	f.requireStatus(t, restart, StatusRunning)
	assert.Empty(t, f.claim(t))
}

func TestTracker_Jobs_EndWhatTakesTooLong(t *testing.T) {
	f := newFixture(t)
	queued, running, inTime := f.restart(t, f.orders), f.diagnose(t, f.orders), f.restart(t, f.sessions)
	f.acknowledge(t, running)
	f.execute(t, `UPDATE operations SET deadline = now() - interval '1 second' WHERE id <> $1`, inTime)
	require.NoError(t, f.timeOut(t.Context()))
	f.requireStatus(t, queued, StatusTimedOut)
	f.requireStatus(t, running, StatusRunning) // The Agent may still say how far it has come.
	f.execute(t, `UPDATE operations SET deadline = now() - interval '11 seconds' WHERE id = $1`, running)
	require.NoError(t, f.timeOut(t.Context()))
	f.requireStatus(t, running, StatusTimedOut)
	f.requireStatus(t, inTime, StatusQueued)
	assert.NotNil(t, f.get(t, queued).FinishedAt)
	assert.Contains(t, *f.get(t, queued).ErrorMessage, "too long")
	assert.Contains(t, f.audited(t), `operation.timed_out error system orders {"kind": "restart"}`)
	var names []string
	for _, job := range f.Jobs() {
		assert.True(t, job.Singleton)
		names = append(names, job.Name)
	}
	assert.Equal(t, []string{"ops-redelivery", "ops-deadline-sweeper", "sealed-result-scrubber"}, names)
}

// To begin a restart again that another process has begun would restart everything twice.
func TestTracker_AbandonOthers(t *testing.T) {
	f := newFixture(t)
	running, diagnostic := f.restart(t, f.orders), f.diagnose(t, f.orders)
	requeued := f.restart(t, f.sessions)
	f.claim(t)
	f.acknowledge(t, running)
	f.acknowledge(t, diagnostic)
	f.execute(t, `UPDATE operations SET dispatched_at = now() - interval '16 seconds'`)
	require.NoError(t, f.requeueLost(t.Context()))
	f.requireStatus(t, requeued, StatusQueued)

	f.connect(t, "process-1", "replica-2")
	f.requireStatus(t, running, StatusRunning)
	f.requireStatus(t, diagnostic, StatusRunning)

	f.connect(t, "process-2", "replica-2")
	for _, id := range []string{running, requeued} {
		stored := f.get(t, id)
		assert.Equal(t, "failed", stored.Status)
		assert.Equal(t, "agent_restarted", *stored.ErrorCode)
		assert.Contains(t, *stored.ErrorMessage, "Nobody knows")
		assert.NotNil(t, stored.FinishedAt)
	}
	f.requireStatus(t, diagnostic, StatusQueued)
	assert.Nil(t, f.get(t, diagnostic).StartedAt)
	assert.Equal(t, []string{diagnostic}, f.claim(t))
}

// The sweeper may make an operation wait again just after another process has connected.
func TestTracker_Claim_NotWhatAnotherProcessMayHaveBegun(t *testing.T) {
	f := newFixture(t)
	restart, diagnostic := f.restart(t, f.orders), f.diagnose(t, f.sessions)
	f.claim(t)
	f.connect(t, "process-2", "replica-1")
	f.execute(t, `UPDATE operations SET status = 'queued', finished_at = NULL, agent_session_id = 'process-1'`)
	assert.Equal(t, []string{diagnostic}, f.claim(t))
	f.requireStatus(t, restart, StatusQueued)
}

func TestTracker_NewCommand_NeverFlushesMoreThanWasAskedFor(t *testing.T) {
	f := &fixture{Tracker: NewTracker(nil, config.OperationsConfig{}, prometheus.NewRegistry(), zap.NewNop())}
	command := func(params string) *agentpb.Command {
		return f.newCommand(dbgen.ClaimOperationsRow{Operation: dbgen.Operation{Kind: "flush", Params: []byte(params)}, ResourceKind: "dragonfly"})
	}
	assert.Nil(t, command(`{}`).GetFlush().Db)
	assert.EqualValues(t, 0, *command(`{"db": 0}`).GetFlush().Db)
	assert.Nil(t, command(`{"db": "three"}`).GetAction())
}

func TestTracker_NewCommand_Diagnostic(t *testing.T) {
	f := newFixture(t)
	_, err := f.create(t, f.orders, Request{Kind: engine.OperationDiagnostic, Params: Params{
		Diagnostic: engine.DiagnosticLogs, DiagnosticParams: engine.DiagnosticParams{Pod: "orders-server-1", TailLines: new(5), Previous: new(false)},
	}})
	require.NoError(t, err)
	commands, err := f.Claim(t.Context(), f.cluster, f.connection)
	require.NoError(t, err)
	require.Len(t, commands, 1)
	command := commands[0].GetDiagnostic()
	assert.Equal(t, "logs", command.GetKind())
	assert.Equal(t, "orders-server-1", command.GetPod())
	assert.Equal(t, map[string]any{"tailLines": 5.0, "previous": false}, command.GetParams().AsMap())
	assert.Nil(t, f.newCommand(dbgen.ClaimOperationsRow{Operation: dbgen.Operation{Kind: "diagnostic", Params: []byte(`{"count": "x"}`)}}).GetAction())
}

// reveal creates a request for credentials that the Agent has received.
func (f *fixture) reveal(t *testing.T) (id string) {
	t.Helper()
	operation, err := f.create(t, f.orders, Request{Kind: engine.OperationRevealCredentials, Params: Params{RecipientPublicKey: []byte("key")}})
	require.NoError(t, err)
	commands, err := f.Claim(t.Context(), f.cluster, f.connection)
	require.NoError(t, err)
	require.Len(t, commands, 1)
	assert.Equal(t, "key", string(commands[0].GetReveal().GetRecipientPublicKey()))
	return operation.ID
}

func TestTracker_Finish_KeepsSealedCredentials(t *testing.T) {
	f := newFixture(t)
	sealedResult := func(id string, status agentpb.CommandResult_Status) *agentpb.CommandResult {
		return &agentpb.CommandResult{CommandId: id, Status: status, Sealed: []byte("sealed")}
	}
	id := f.reveal(t)
	f.finish(t, sealedResult(id, agentpb.CommandResult_STATUS_SUCCEEDED))
	assert.Equal(t, "sealed", string(f.get(t, id).SealedResult))
	taken, err := f.store.TakeSealedResult(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, "sealed", string(taken))
	taken, err = f.store.TakeSealedResult(t.Context(), id)
	require.NoError(t, err)
	assert.Empty(t, taken, "only once")

	id = f.reveal(t)
	f.finish(t, sealedResult(id, agentpb.CommandResult_STATUS_FAILED))
	assert.Nil(t, f.get(t, id).SealedResult)
	id = f.restart(t, f.orders)
	f.claim(t)
	f.finish(t, sealedResult(id, agentpb.CommandResult_STATUS_SUCCEEDED))
	assert.Nil(t, f.get(t, id).SealedResult, "nobody has asked for one")
	assert.NotContains(t, fmt.Sprint(f.audited(t)), "recipientPublicKey")
}

func TestTracker_Jobs_DeleteSealedCredentials(t *testing.T) {
	f := newFixture(t)
	var ids []string
	for _, age := range []string{"59 seconds", "61 seconds"} {
		id := f.reveal(t)
		f.finish(t, &agentpb.CommandResult{CommandId: id, Status: agentpb.CommandResult_STATUS_SUCCEEDED, Sealed: []byte("sealed")})
		f.execute(t, `UPDATE operations SET finished_at = now() - $2::interval WHERE id = $1`, id, age)
		ids = append(ids, id)
	}
	require.NoError(t, f.scrub(t.Context()))
	assert.NotNil(t, f.get(t, ids[0]).SealedResult)
	assert.Nil(t, f.get(t, ids[1]).SealedResult)
	f.requireStatus(t, ids[1], StatusSucceeded)
	require.NoError(t, f.scrub(t.Context()))
	assert.Equal(t, 1, f.logs.FilterMessage("sealed credentials deleted that nobody has fetched").Len())
}

func TestTracker_NewCommand_Rotate(t *testing.T) {
	f := &fixture{Tracker: NewTracker(nil, config.OperationsConfig{}, prometheus.NewRegistry(), zap.NewNop())}
	command := f.newCommand(dbgen.ClaimOperationsRow{Operation: dbgen.Operation{Kind: "rotate_credentials", Params: []byte("{}")}, ResourceKind: "dragonfly"})
	assert.NotNil(t, command.GetRotate())
}
