package audit

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

// row is what the tests look at.
type row struct {
	ActorEmail string
	Action     string
	TargetID   *string
	InstanceID *string
	Outcome    string
	Details    json.RawMessage
	SourceIP   *netip.Addr
	UserAgent  *string
}

func rows(t *testing.T, store *db.Store) []row {
	t.Helper()
	conn, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = conn.Close(t.Context()) }()
	result, err := conn.Query(t.Context(), `SELECT actor_email, action, target_id, instance_id, outcome, details, source_ip, user_agent
		FROM audit_log ORDER BY at, id`)
	require.NoError(t, err)
	collected, err := pgx.CollectRows(result, pgx.RowToStructByPos[row])
	require.NoError(t, err)
	return collected
}

func TestRecord_ExistsExactlyIfTheChangeDoes(t *testing.T) {
	store := dbtest.NewStore(t)
	refused := errors.New("refused")
	instance := naming.NewID()
	entry := Entry{
		Actor: System, Action: "instance.create", Target: Target{Type: "instance", ID: instance, Name: "orders"},
		InstanceID: instance, Details: []Detail{Value("engine", "redis")},
		Origin: Origin{RequestID: "r1", SourceIP: netip.MustParseAddr("fe80::1%eth0"), UserAgent: "curl\x00"},
	}

	require.ErrorIs(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		require.NoError(t, Record(t.Context(), tx, entry))
		return refused
	}), refused)
	require.Empty(t, rows(t, store))

	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error { return Record(t.Context(), tx, entry) }))
	recorded := rows(t, store)
	require.Len(t, recorded, 1)
	address, client := netip.MustParseAddr("fe80::1"), "curl\ufffd"
	assert.Equal(t, row{
		ActorEmail: "system", Action: "instance.create", TargetID: &instance, InstanceID: &instance, Outcome: "success",
		Details: json.RawMessage(`{"engine": "redis"}`), SourceIP: &address, UserAgent: &client,
	}, recorded[0])
}

func TestRecordEnd_IsPartOfTheChange(t *testing.T) {
	store := dbtest.NewStore(t)
	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		return RecordEnd(t.Context(), tx, Entry{Actor: System, Action: "operation.failed", Target: Target{Type: "operation"}}, Error)
	}))
	recorded := rows(t, store)
	require.Len(t, recorded, 1)
	assert.Equal(t, "error", recorded[0].Outcome)
}

// SPEC §20.2.
func TestRecordFailure_SurvivesTheRollbackOfTheRequest(t *testing.T) {
	store := dbtest.NewStore(t)
	entry := Entry{Actor: Actor{Email: "dev@example.com"}, Action: "operation.flush", Target: Target{Type: "instance"}}
	denied := errors.New("forbidden")

	err := store.WithTx(t.Context(), func(*db.Tx) error {
		require.NoError(t, RecordFailure(t.Context(), store, entry, Denied))
		return denied
	})

	require.ErrorIs(t, err, denied)
	recorded := rows(t, store)
	require.Len(t, recorded, 1)
	assert.Equal(t, "denied", recorded[0].Outcome)
	assert.Equal(t, "dev@example.com", recorded[0].ActorEmail)
}

func TestRecordFailure_SurvivesTheEndOfTheRequest(t *testing.T) {
	store := dbtest.NewStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // The client has hung up.

	require.NoError(t, RecordFailure(ctx, store, Entry{Actor: System, Action: "a", Target: Target{Type: "b"}}, Error))

	assert.Len(t, rows(t, store), 1)
}

func TestRecordFailure_RefusesSuccess(t *testing.T) {
	assert.Error(t, RecordFailure(t.Context(), nil, Entry{}, Success))
}

func TestBegin_IsOnRecordUntilFinished(t *testing.T) {
	store := dbtest.NewStore(t)
	entry := Entry{
		Actor: System, Action: "credentials.reveal", Target: Target{Type: "instance"}, Details: []Detail{Value("user", "default")},
	}

	id, err := Begin(t.Context(), store, entry)
	require.NoError(t, err)
	recorded := rows(t, store)
	require.Len(t, recorded, 1)
	assert.Equal(t, "error", recorded[0].Outcome)
	assert.JSONEq(t, `{"user": "default", "pending": true}`, string(recorded[0].Details))

	require.NoError(t, Finish(t.Context(), store, id, Success))
	recorded = rows(t, store)
	require.Len(t, recorded, 1)
	assert.Equal(t, "success", recorded[0].Outcome)
	assert.JSONEq(t, `{"user": "default"}`, string(recorded[0].Details))

	assert.ErrorContains(t, Finish(t.Context(), store, id, Denied), "not waiting", "the first outcome stays")
	assert.Equal(t, "success", rows(t, store)[0].Outcome)
}
