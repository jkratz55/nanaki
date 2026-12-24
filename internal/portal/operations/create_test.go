package operations

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func requireProblem(t *testing.T, want problem.Code, err error) {
	t.Helper()
	var found *problem.Error
	require.ErrorAs(t, err, &found)
	require.Equal(t, want, found.Code)
}

func TestCreate(t *testing.T) {
	f := newFixture(t)
	restart, err := f.create(t, f.orders, Request{Kind: engine.OperationRestart})
	require.NoError(t, err)
	assert.Equal(t, "queued", restart.Status)
	assert.Equal(t, 30*time.Minute, restart.Deadline.Sub(restart.CreatedAt))
	assert.JSONEq(t, `{}`, string(restart.Params))
	flush, err := f.create(t, f.sessions, Request{Kind: engine.OperationFlush, ConfirmName: "sessions"})
	require.NoError(t, err)
	assert.Equal(t, 2*time.Minute, flush.Deadline.Sub(flush.CreatedAt))
}

// Diagnostics of one team must not keep the Agent from everything else.
func TestCreate_LimitsDiagnostics(t *testing.T) {
	f := newFixture(t)
	ping := Request{Kind: engine.OperationDiagnostic, Params: Params{Diagnostic: engine.DiagnosticPing}}
	for range maxOpenDiagnostics {
		_, err := f.create(t, f.orders, ping)
		require.NoError(t, err)
	}
	_, err := f.create(t, f.orders, ping)
	requireProblem(t, problem.CodeOperationInProgress, err)
	_, err = f.create(t, f.orders, Request{Kind: engine.OperationFlush, ConfirmName: "orders"})
	require.NoError(t, err, "nothing else is limited")
	dbtest.Execute(t, f.store, `UPDATE operations SET status = 'succeeded' WHERE id = (SELECT id FROM operations WHERE kind = 'diagnostic' LIMIT 1)`)
	_, err = f.create(t, f.orders, ping)
	require.NoError(t, err)
}

func TestCreate_Diagnostic(t *testing.T) {
	f := newFixture(t)
	slowlog := Params{Diagnostic: engine.DiagnosticSlowlog, DiagnosticParams: engine.DiagnosticParams{Count: new(5)}}
	for range 2 { // They change nothing, so there may be several.
		operation, err := f.create(t, f.orders, Request{Kind: engine.OperationDiagnostic, Params: slowlog})
		require.NoError(t, err)
		assert.Equal(t, 30*time.Second, operation.Deadline.Sub(operation.CreatedAt))
		assert.JSONEq(t, `{"diagnostic": "slowlog", "count": 5}`, string(operation.Params))
	}
	f.restart(t, f.orders)
	assert.Contains(t, strings.Join(f.audited(t), "\n"), `"diagnostic": "slowlog"`)

	for diagnostic, want := range map[engine.Diagnostic]problem.Code{
		"": problem.CodeInvalid, "exec": problem.CodeNoSuchDiagnostic, engine.DiagnosticLogs: problem.CodeInvalid,
	} {
		_, err := f.create(t, f.orders, Request{Kind: engine.OperationDiagnostic, Params: Params{Diagnostic: diagnostic}})
		requireProblem(t, want, err)
	}
	f.execute(t, `UPDATE instances SET engine = 'dragonfly' WHERE id = $1`, f.orders)
	_, err := f.create(t, f.orders, Request{Kind: engine.OperationDiagnostic, Params: Params{Diagnostic: engine.DiagnosticSentinel}})
	requireProblem(t, problem.CodeNoSuchDiagnostic, err)
}

func TestCreate_OneChangeAtATime(t *testing.T) {
	f := newFixture(t)
	f.diagnose(t, f.orders)
	first := f.restart(t, f.orders)
	_, err := f.create(t, f.orders, Request{Kind: engine.OperationFlush, ConfirmName: "orders"})
	requireProblem(t, problem.CodeOperationInProgress, err)
	f.restart(t, f.sessions)
	f.execute(t, `UPDATE operations SET status = 'timed_out' WHERE id = $1`, first)
	f.restart(t, f.orders)
}

func TestCreate_NeedsAConfirmation(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"", "Orders", "sessions"} {
		_, err := f.create(t, f.orders, Request{Kind: engine.OperationFlush, ConfirmName: name})
		requireProblem(t, problem.CodeConfirmationMismatch, err)
	}
	f.execute(t, `UPDATE environments SET settings = '{"production": true}'`)
	_, err := f.create(t, f.orders, Request{Kind: engine.OperationRestart})
	requireProblem(t, problem.CodeConfirmationMismatch, err)
	_, err = f.create(t, f.orders, Request{Kind: engine.OperationRestart, ConfirmName: "orders"})
	require.NoError(t, err)

	f.execute(t, `UPDATE instances SET environment_id = NULL`)
	f.restart(t, f.sessions)
}

func TestCreate_NeedsAnInstanceInAConnectedCluster(t *testing.T) {
	f := newFixture(t)
	f.execute(t, `UPDATE instances SET observed = NULL WHERE id = $1`, f.orders)
	_, err := f.create(t, f.orders, Request{Kind: engine.OperationRestart})
	requireProblem(t, problem.CodeClusterOffline, err)
	f.execute(t, `UPDATE clusters SET connected = false`)
	_, err = f.create(t, f.sessions, Request{Kind: engine.OperationRestart})
	requireProblem(t, problem.CodeClusterOffline, err)
}

func TestCreate_OnlyWhatIsPossible(t *testing.T) {
	f := newFixture(t)
	// Nanaki manages none of them, so their passwords are not Nanaki's to change.
	for _, kind := range []engine.Operation{engine.OperationRotateCredentials, "", "x"} {
		_, err := f.create(t, f.orders, Request{Kind: kind, ConfirmName: "orders"})
		requireProblem(t, problem.CodeInvalid, err)
	}
	_, err := f.create(t, f.orders, Request{Kind: engine.OperationFlush, Params: Params{DB: new(16)}, ConfirmName: "orders"})
	requireProblem(t, problem.CodeInvalid, err)
	assert.Empty(t, f.query(t, `SELECT id::text FROM operations`))
}

func TestCreate_Credentials(t *testing.T) {
	f := newFixture(t)
	f.execute(t, `UPDATE instances SET managed = true, resource_kind = 'redis_instance' WHERE id = $1`, f.orders)
	_, err := f.create(t, f.orders, Request{Kind: engine.OperationRotateCredentials})
	requireProblem(t, problem.CodeConfirmationMismatch, err)
	rotation, err := f.create(t, f.orders, Request{Kind: engine.OperationRotateCredentials, ConfirmName: "orders"})
	require.NoError(t, err)
	assert.Equal(t, 45*time.Minute, rotation.Deadline.Sub(rotation.CreatedAt))

	// To look at a password changes nothing, so it needs neither a name nor any patience.
	reveal, err := f.create(t, f.orders, Request{Kind: engine.OperationRevealCredentials, Params: Params{RecipientPublicKey: []byte("key")}})
	require.NoError(t, err)
	assert.Equal(t, 15*time.Second, reveal.Deadline.Sub(reveal.CreatedAt))
	_, err = f.create(t, f.orders, Request{Kind: engine.OperationRestart})
	requireProblem(t, problem.CodeOperationInProgress, err)
}
