package gitops

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

func TestArrival_Run_WaitsForTheController(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.run(t)
	f.run(t)
	assert.Equal(t, "merged", f.change(t, submission).Status)
	f.arrive(t, submission)
	dbtest.Execute(t, f.store, `UPDATE instances SET observed = jsonb_set(observed, '{generation}', '"3"')`)
	f.run(t)
	assert.Equal(t, "merged", f.change(t, submission).Status)
	dbtest.Execute(t, f.store, `UPDATE instances SET resource_kind = 'dragonfly'`) // Its operator does not say.
	f.run(t)
	assert.Equal(t, "applied", f.change(t, submission).Status)
}

func TestArrival_Run_LaterChangesIncludeEarlierOnes(t *testing.T) {
	f := newFixture(t)
	created := f.create(t)
	f.run(t)
	resized := f.resize(t, created.InstanceID)
	f.run(t)
	f.arrive(t, created)
	f.run(t)
	assert.Equal(t, []string{"applied", "merged"}, []string{f.change(t, created).Status, f.change(t, resized).Status})
	dbtest.Execute(t, f.store, `UPDATE change_requests SET status = 'merged', closed_at = NULL`)
	f.arrive(t, resized)
	f.run(t)
	assert.Equal(t, []string{"applied", "applied"}, []string{f.change(t, created).Status, f.change(t, resized).Status})
}

func TestArrival_Run_DeletionWaitsForTheCluster(t *testing.T) {
	f := newFixture(t)
	submission := f.delete(t, f.provision(t))
	f.run(t)
	f.run(t)
	assert.Equal(t, "merged", f.change(t, submission).Status)
	assert.Nil(t, f.instance(t, submission.InstanceID).DeletedAt)

	// Gone from the cluster, but somebody has brought its file back.
	dbtest.Execute(t, f.store, `UPDATE instances SET observed = NULL, git_present = true`)
	f.run(t)
	assert.Equal(t, "merged", f.change(t, submission).Status)
	dbtest.Execute(t, f.store, `UPDATE instances SET git_present = false`)
	f.run(t)
	assert.Equal(t, "applied", f.change(t, submission).Status)
}
