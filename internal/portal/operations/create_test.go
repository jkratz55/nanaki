package operations

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/engine"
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
	for _, kind := range []engine.Operation{engine.OperationDiagnostic, engine.OperationRotateCredentials, engine.OperationRevealCredentials, "", "x"} {
		_, err := f.create(t, f.orders, Request{Kind: kind, ConfirmName: "orders"})
		requireProblem(t, problem.CodeInvalid, err)
	}
	_, err := f.create(t, f.orders, Request{Kind: engine.OperationFlush, Params: Params{DB: new(16)}, ConfirmName: "orders"})
	requireProblem(t, problem.CodeInvalid, err)
	assert.Empty(t, f.query(t, `SELECT id::text FROM operations`))
}
