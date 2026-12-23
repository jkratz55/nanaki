package httpapi

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestAuditHandler_ListAuditEntries_Filters(t *testing.T) {
	r := start(t)
	r.userID(t, administrator)
	const instance, team = "01891f0e-0000-7000-8000-000000000001", "01891f0e-0000-7000-8000-000000000002"
	r.execute(t, `DELETE FROM audit_log;
		INSERT INTO audit_log (id, at, actor_email, action, target_type, target_name, instance_id, team_id, outcome) VALUES
		(gen_random_uuid(), '2026-01-01T10:00:00Z', 'Ada_L@example.com', 'login', 'user', '1', NULL, NULL, 'success'),
		(gen_random_uuid(), '2026-01-02T10:00:00Z', 'ada_l@example.com', 'instance.update', 'instance', '2', '`+instance+`', '`+team+`', 'denied'),
		(gen_random_uuid(), '2026-01-03T10:00:00Z', 'system', 'operation.failed', 'operation', '3', '`+instance+`', NULL, 'error'),
		(gen_random_uuid(), '2026-01-04T10:00:00Z', 'bob@example.com', 'team.update', 'team', '4', NULL, '`+team+`', 'success')`)
	for query, want := range map[string][]string{
		"":                       {"4", "3", "2", "1"},
		"actor=ada_l":            {"2", "1"},
		"actor=EXAMPLE.com":      {"4", "2", "1"},
		"actor=%25":              {}, // Is not a wildcard.
		"action=login":           {"1"},
		"action=log":             {},
		"targetType=instance":    {"2"},
		"instanceId=" + instance: {"3", "2"},
		"teamId=" + team:         {"4", "2"},
		"outcome=success":        {"4", "1"},
		"from=2026-01-03T10:00:00Z&to=2026-01-04T10:00:00Z": {"3"},
		"from=2026-01-03T11:00:00%2B01:00":                  {"4", "3"},
		"to=2026-01-01T10:00:00Z":                           {},
		"actor=ada&outcome=denied&teamId=" + team:           {"2"},
	} {
		var list apigen.AuditEntryList
		require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/admin/audit?"+query, nil, &list).status, query)
		assert.Equal(t, want, convert(list.Items, func(e apigen.AuditEntry) string { return e.TargetName }), query)
		assert.Equal(t, len(want), list.Total, query)
	}
	var page apigen.AuditEntryList
	r.call(t, administrator, http.MethodGet, "/admin/audit?pageSize=3&page=2", nil, &page)
	assert.Len(t, page.Items, 1)
	assert.Equal(t, 4, page.Total)
	for _, query := range []string{"outcome=maybe", "from=yesterday", "teamId=one", "actor=" + url.QueryEscape("a\x00")} {
		r.refused(t, administrator, http.MethodGet, "/admin/audit?"+query, nil, http.StatusBadRequest)
	}
	r.refused(t, ada, http.MethodGet, "/admin/audit", nil, http.StatusForbidden)
}

func TestAuditHandler_ListAuditEntries_Content(t *testing.T) {
	r := start(t)
	r.userID(t, administrator)
	r.execute(t, `DELETE FROM audit_log`)
	team := r.create(t, "/teams", object{"slug": "one", "name": "One"})
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPatch, "/teams/"+team, object{"name": "Uno"}, nil).status)
	r.execute(t, `INSERT INTO audit_log (id, at, actor_email, action, target_type, outcome)
		VALUES (gen_random_uuid(), now() - interval '1 hour', 'system', 'made.up', 'nothing', 'error')`)

	var list apigen.AuditEntryList
	r.call(t, administrator, http.MethodGet, "/admin/audit", nil, &list)
	require.Len(t, list.Items, 3)
	entry := list.Items[0]
	assert.Equal(t, administrator, entry.Actor.Email)
	assert.Equal(t, r.userID(t, administrator), entry.Actor.ID.String())
	assert.Equal(t, "team.update", entry.Action)
	assert.Equal(t, "team", entry.TargetType)
	assert.Equal(t, team, entry.TargetID.String())
	assert.Equal(t, "one", entry.TargetName)
	assert.Equal(t, team, entry.TeamID.String())
	assert.Nil(t, entry.InstanceID)
	assert.Equal(t, apigen.AuditOutcomeSuccess, entry.Outcome)
	assert.Equal(t, map[string]any{"name": map[string]any{"before": "One", "after": "Uno"}}, entry.Details)
	assert.Equal(t, "127.0.0.1", *entry.SourceIP)
	assert.NotEmpty(t, *entry.RequestID)
	assert.WithinDuration(t, time.Now(), entry.At, time.Minute)

	automatic := list.Items[2]
	assert.Nil(t, automatic.Actor.ID)
	assert.Nil(t, automatic.TargetID)
	assert.Nil(t, automatic.SourceIP)
	assert.Nil(t, automatic.RequestID)
	assert.NotNil(t, automatic.Details, "an empty object, not null")
}
