package audit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// Outcome is how it went.
type Outcome string

// Outcomes.
const (
	Success Outcome = "success"
	Denied  Outcome = "denied" // the actor was not allowed to
	Error   Outcome = "error"
)

// pendingKey marks entries whose outcome is not known yet. The query FinishAuditEntry
// removes it.
const pendingKey = "pending"

// writeTimeout limits writes that do not depend on the request.
const writeTimeout = 5 * time.Second

// Record records that a change made in tx succeeded. The entry exists only if tx
// commits.
func Record(ctx context.Context, tx *db.Tx, entry Entry) error {
	return write(ctx, tx.Queries, naming.NewID(), entry, Success)
}

// RecordEnd records in tx how something ended that the Portal had begun earlier, such as an
// operation. That it failed is then a change like any other, and is committed.
func RecordEnd(ctx context.Context, tx *db.Tx, entry Entry, outcome Outcome) error {
	return write(ctx, tx.Queries, naming.NewID(), entry, outcome)
}

// RecordFailure records that something was refused or went wrong. Call it with the
// store and not within a transaction, which would take the entry with it when it is
// rolled back. The entry is written even if the client has gone away meanwhile.
func RecordFailure(ctx context.Context, store *db.Store, entry Entry, outcome Outcome) error {
	if outcome == Success {
		return errors.New("audit: a success must be recorded with the change")
	}
	ctx, cancel := detach(ctx)
	defer cancel()
	return write(ctx, store.Queries, naming.NewID(), entry, outcome)
}

// Begin records an attempt whose outcome is not known yet, and returns the ID to give
// to Finish. Until then the entry says that the attempt failed and is pending.
func Begin(ctx context.Context, store *db.Store, entry Entry) (id string, err error) {
	id = naming.NewID()
	entry.Details = append(slices.Clone(entry.Details), Value(pendingKey, true))
	ctx, cancel := detach(ctx)
	defer cancel()
	return id, write(ctx, store.Queries, id, entry, Error)
}

// Finish adds the outcome of an attempt. Only the first call for an attempt counts.
func Finish(ctx context.Context, store *db.Store, id string, outcome Outcome) error {
	ctx, cancel := detach(ctx)
	defer cancel()
	changed, err := store.FinishAuditEntry(ctx, dbgen.FinishAuditEntryParams{ID: id, Outcome: string(outcome)})
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	if changed == 0 {
		return fmt.Errorf("audit: entry %s is not waiting for an outcome", id)
	}
	return nil
}

// detach returns a context that outlives the request, for a limited time.
func detach(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
}

func write(ctx context.Context, queries *dbgen.Queries, id string, entry Entry, outcome Outcome) error {
	details, err := encode(entry.Details)
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	row := dbgen.InsertAuditEntryParams{
		ID:         id,
		ActorID:    optional(entry.Actor.UserID),
		ActorEmail: db.StorableText(entry.Actor.Email),
		Action:     entry.Action,
		TargetType: entry.Target.Type,
		TargetID:   optional(entry.Target.ID),
		TargetName: db.StorableText(entry.Target.Name),
		InstanceID: optional(entry.InstanceID),
		TeamID:     optional(entry.TeamID),
		ClusterID:  optional(entry.ClusterID),
		Outcome:    string(outcome),
		Details:    details,
		RequestID:  optional(db.StorableText(entry.Origin.RequestID)),
		UserAgent:  optional(userAgent(entry.Origin.UserAgent)),
	}
	if entry.Origin.SourceIP.IsValid() {
		address := entry.Origin.SourceIP.WithZone("") // PostgreSQL has no zones.
		row.SourceIP = &address
	}
	if err := queries.InsertAuditEntry(ctx, row); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

// optional returns nil, which is stored as NULL, for an empty string.
func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
