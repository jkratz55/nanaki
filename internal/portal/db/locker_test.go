package db

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// heldLocks counts the advisory locks held in the database.
func heldLocks(t *testing.T, store *Store) int {
	t.Helper()
	return read[int](t, store, `SELECT count(*) FROM pg_locks
		WHERE locktype = 'advisory' AND granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`)
}

func TestLocker_TryLock_IsExclusivePerName(t *testing.T) {
	store := newStore(t)
	first, second := NewLocker(store), NewLocker(store)

	unlock, locked, err := first.TryLock(t.Context(), "retention")
	require.NoError(t, err)
	require.True(t, locked)

	_, locked, err = second.TryLock(t.Context(), "retention")
	require.NoError(t, err)
	assert.False(t, locked, "held elsewhere")
	unlockOther, locked, err := second.TryLock(t.Context(), "indexer")
	require.NoError(t, err)
	assert.True(t, locked, "another name is another lock")

	require.NoError(t, unlock())
	require.NoError(t, unlockOther())
	unlock, locked, err = second.TryLock(t.Context(), "retention")
	require.NoError(t, err)
	assert.True(t, locked, "free again")
	require.NoError(t, unlock())
	assert.Zero(t, heldLocks(t, store))
	assert.Zero(t, store.pool.Stat().AcquiredConns(), "every connection is returned")
}

func TestLocker_Lock_WaitsForTheHolder(t *testing.T) {
	store := newStore(t)
	locker := NewLocker(store)
	unlock, err := locker.Lock(t.Context(), "migrate")
	require.NoError(t, err)

	impatient, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err = locker.Lock(impatient, "migrate")
	require.ErrorIs(t, err, context.DeadlineExceeded)

	released := false
	time.AfterFunc(100*time.Millisecond, func() {
		released = true
		assert.NoError(t, unlock())
	})
	unlockSecond, err := locker.Lock(t.Context(), "migrate")
	require.NoError(t, err)
	assert.True(t, released, "got the lock while it was held")
	require.NoError(t, unlockSecond())
}

func TestLocker_ClosesConnectionThatMayStillHoldTheLock(t *testing.T) {
	store := newStore(t)
	unlock, locked, err := NewLocker(store).TryLock(t.Context(), "retention")
	require.NoError(t, err)
	require.True(t, locked)
	pid := read[int](t, store, "SELECT pid FROM pg_locks WHERE locktype = 'advisory' AND granted")
	require.NoError(t, execute(t, store, "SELECT pg_terminate_backend($1)", pid))

	require.ErrorContains(t, unlock(), "unlock retention")

	assert.Zero(t, store.pool.Stat().AcquiredConns())
	assert.EqualValues(t, 1, store.pool.Stat().TotalConns(), "only the connection the test used is left")
}

func TestRelease_ClosesConnectionThatDidNotHoldTheLock(t *testing.T) {
	store := newStore(t)
	conn, err := store.pool.Acquire(t.Context())
	require.NoError(t, err)

	require.ErrorContains(t, release(t.Context(), conn, "retention"), "did not hold it")

	assert.Zero(t, store.pool.Stat().TotalConns())
}
