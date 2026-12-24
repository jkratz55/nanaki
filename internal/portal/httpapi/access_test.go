package httpapi

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
)

func TestAccess_WithoutCaller(t *testing.T) {
	a := &access{policy: authz.NewPolicy(false)}
	assert.ErrorIs(t, a.toRead(t.Context(), authz.CatalogRead, authz.Resource{}), auth.ErrUnauthenticated)
	_, err := a.toChange(t.Context(), intent{permission: authz.TeamManage})
	assert.ErrorIs(t, err, auth.ErrUnauthenticated)
	_, err = a.toReadInstance(t.Context(), authz.Resource{})
	assert.ErrorIs(t, err, auth.ErrUnauthenticated)
}

// Whoever looks for an instance in the audit log also finds what was refused.
func TestAccess_ToChange_RefusalNamesTheInstance(t *testing.T) {
	r := start(t)
	cluster, _, team := recordSome(t, r)
	id := r.instance(t, "a").ID.String()
	r.refused(t, ada, http.MethodPut, "/instances/"+id+"/assignment", object{"teamId": nil}, http.StatusForbidden)
	assert.Equal(t, []string{id + " " + cluster + " " + team + " a"}, r.query(t, `SELECT
		instance_id || ' ' || cluster_id || ' ' || team_id || ' ' || target_name FROM audit_log WHERE outcome = 'denied'`))
}

// Whoever tries something with an instance of another team is told that it does not exist. The
// audit log knows better.
func TestAccess_ToChange_IsAuditedAlsoIfTheTargetIsHidden(t *testing.T) {
	const eve = "eve@example.com"
	r := start(t)
	_, _, team := recordSome(t, r)
	id := "/instances/" + r.instance(t, "a").ID.String()
	for _, attempt := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPut, id, object{"memoryMb": 1024}},
		{http.MethodPost, id + "/credentials/reveal", nil},
		{http.MethodPost, id + "/operations", object{"kind": "flush", "confirmName": "a"}},
		{http.MethodPost, id + "/delete", object{"confirmName": "a"}},
		{http.MethodPut, id + "/assignment", object{"teamId": nil}},
	} {
		refusal := r.refused(t, eve, attempt.method, attempt.path, attempt.body, http.StatusNotFound)
		assert.Equal(t, "This instance does not exist.", refusal.Message, attempt.path)
	}
	assert.Equal(t, []string{
		"instance.update " + team, "credentials.reveal " + team, "operation.flush " + team, "instance.delete " + team, "instance.assign_team " + team,
	}, r.query(t, `SELECT action || ' ' || team_id FROM audit_log WHERE outcome = 'denied' AND actor_email = 'eve@example.com' ORDER BY id`))
	r.refused(t, eve, http.MethodGet, id, nil, http.StatusNotFound)
	r.refused(t, eve, http.MethodPost, "/instances/"+uuid.NewString()+"/delete", object{"confirmName": "a"}, http.StatusNotFound)
	assert.Len(t, r.query(t, `SELECT action FROM audit_log WHERE outcome = 'denied'`), 5, "neither reading nor guessing")
}

func TestAccess_ToChange_IsAudited(t *testing.T) {
	r := start(t)
	team := r.create(t, "/teams", object{"slug": "payments", "name": "Payments"})
	eve := r.userID(t, "eve@example.com")
	refusal := r.refused(t, "eve@example.com", http.MethodPatch, "/teams/"+team, object{"name": "Mine"}, http.StatusNotFound)

	type entry struct {
		Outcome, ActorEmail, TargetType, RequestID, SourceIP, UserAgent string
		ActorID, TargetID, TeamID                                       *uuid.UUID
	}
	connection, err := r.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	rows, err := connection.Query(t.Context(), `SELECT outcome, actor_email, target_type, request_id,
		host(source_ip) AS source_ip, user_agent, actor_id, target_id, team_id FROM audit_log WHERE action = 'team.update'`)
	require.NoError(t, err)
	found, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[entry])
	require.NoError(t, err)
	id := uuid.MustParse(team)
	assert.Equal(t, entry{
		Outcome: "denied", ActorEmail: "eve@example.com", TargetType: "team", RequestID: refusal.RequestID, SourceIP: "127.0.0.1",
		UserAgent: "Go-http-client/1.1", ActorID: new(uuid.MustParse(eve)), TargetID: &id, TeamID: &id,
	}, found)
}
