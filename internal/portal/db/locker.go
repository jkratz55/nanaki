package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// unlockTimeout limits how long a lock is given back. After that the connection is
// closed, which also gives it back.
const unlockTimeout = 5 * time.Second

// Locker hands out locks that at most one replica of the Portal holds at a time.
//
// PostgreSQL ties such a lock to the connection that took it. Every held lock
// therefore occupies one connection of the pool, and is gone if that connection
// breaks.
type Locker struct {
	pool *pgxpool.Pool
}

// NewLocker returns a Locker that uses the connections of store.
func NewLocker(store *Store) *Locker {
	return &Locker{pool: store.pool}
}

// TryLock takes the lock called name if it is free. If it is not, locked is false.
// The caller must call unlock when it is done.
func (l *Locker) TryLock(ctx context.Context, name string) (unlock func() error, locked bool, err error) {
	conn, err := l.pool.Acquire(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("lock %s: %w", name, err)
	}
	locked, err = dbgen.New(conn).TryAdvisoryLock(ctx, name)
	if err != nil {
		// The answer may have been lost, so the lock may be held.
		destroy(ctx, conn)
		return nil, false, fmt.Errorf("lock %s: %w", name, err)
	}
	if !locked {
		conn.Release()
		return nil, false, nil
	}
	return func() error { return release(ctx, conn, name) }, true, nil
}

// Lock takes the lock called name, and waits for as long as another replica holds it.
func (l *Locker) Lock(ctx context.Context, name string) (unlock func() error, err error) {
	conn, err := l.pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", name, err)
	}
	if err := dbgen.New(conn).WaitForAdvisoryLock(ctx, name); err != nil {
		destroy(ctx, conn)
		return nil, fmt.Errorf("lock %s: %w", name, err)
	}
	return func() error { return release(ctx, conn, name) }, nil
}

// release gives a lock back and returns its connection to the pool. If that is not
// certain to have worked, the connection is closed instead: in the pool, it would
// hold the lock against every replica until it happened to be closed.
func release(ctx context.Context, conn *pgxpool.Conn, name string) error {
	// The caller's context may be over, for instance because the Portal is stopping.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unlockTimeout)
	defer cancel()
	unlocked, err := dbgen.New(conn).ReleaseAdvisoryLock(ctx, name)
	if err == nil && !unlocked {
		err = errors.New("the connection did not hold it")
	}
	if err != nil {
		destroy(ctx, conn)
		return fmt.Errorf("unlock %s: %w", name, err)
	}
	conn.Release()
	return nil
}

// destroy closes a connection and takes it out of the pool.
func destroy(ctx context.Context, conn *pgxpool.Conn) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unlockTimeout)
	defer cancel()
	_ = conn.Hijack().Close(ctx) // Closed either way; the error only says how politely.
}
