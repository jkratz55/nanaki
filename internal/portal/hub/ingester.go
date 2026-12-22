package hub

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// maxBadSnapshots is after how many incomplete snapshots in a row a session ends. Asking
// for another one each time would go on forever if the reason is a mistake in the Agent.
const maxBadSnapshots = 3

// snapshot is one that the Agent is sending. What it does not contain is not in the
// cluster.
type snapshot struct {
	id       string
	received uint32
	present  map[instances.Key]bool
}

// ingester stores what one Agent reports about its instances (SPEC §13.7.3).
type ingester struct {
	store        *db.Store
	agent        agent
	connectionID string
	recorder     *instances.Recorder
	// requestSnapshot asks the Agent for a new snapshot.
	requestSnapshot func(reason string) error
	snapshot        *snapshot // nil unless one is being received
	badSnapshots    int       // in a row
	logger          *zap.Logger
}

func (i *ingester) begin(begin *agentpb.SnapshotBegin) {
	i.snapshot = &snapshot{id: begin.GetSnapshotId(), present: map[instances.Key]bool{}}
}

// update stores one instance, whether it is part of a snapshot or not.
func (i *ingester) update(ctx context.Context, update *agentpb.InstanceUpdate) error {
	instance := update.GetInstance()
	key, err := instances.NewKey(instance.GetRef())
	if i.snapshot != nil && update.GetSnapshotId() == i.snapshot.id {
		i.snapshot.received++
		if err == nil {
			i.snapshot.present[key] = true
		}
	}
	if err != nil {
		i.logger.Warn("instance ignored", zap.Error(err))
		return nil
	}
	return i.record(ctx, instance.GetRef(), func(ctx context.Context, tx *db.Tx) error {
		return i.recorder.Update(ctx, tx, instance)
	})
}

func (i *ingester) remove(ctx context.Context, removed *agentpb.InstanceRemoved) error {
	ref := removed.GetRef()
	if _, err := instances.NewKey(ref); err != nil {
		i.logger.Warn("removal ignored", zap.Error(err))
		return nil
	}
	return i.record(ctx, ref, func(ctx context.Context, tx *db.Tx) error { return i.recorder.Remove(ctx, tx, ref) })
}

// end removes the instances that the snapshot does not contain, but only if it
// has arrived completely.
func (i *ingester) end(ctx context.Context, end *agentpb.SnapshotEnd) error {
	current := i.snapshot
	i.snapshot = nil
	if current == nil || current.id != end.GetSnapshotId() || current.received != end.GetInstanceCount() {
		return i.reject(current, end)
	}
	i.badSnapshots = 0
	err := i.withCluster(ctx, func(ctx context.Context, tx *db.Tx) error {
		if err := i.recorder.RemoveOthers(ctx, tx, current.present); err != nil {
			return err
		}
		if err := tx.RecordSnapshot(ctx, i.agent.clusterID); err != nil {
			return err
		}
		return publishCluster(ctx, tx, i.agent.clusterID)
	})
	if err != nil {
		return err
	}
	i.logger.Info("snapshot received", zap.Uint32("instances", current.received))
	return nil
}

func (i *ingester) reject(current *snapshot, end *agentpb.SnapshotEnd) error {
	received := uint32(0)
	if current != nil {
		received = current.received
	}
	i.badSnapshots++
	i.logger.Warn("incomplete snapshot", zap.Uint32("received", received), zap.Uint32("expected", end.GetInstanceCount()),
		zap.Int("in_a_row", i.badSnapshots))
	if i.badSnapshots >= maxBadSnapshots {
		return endBadSnapshots
	}
	return i.requestSnapshot("the snapshot was incomplete")
}

// record runs a change to one instance. If the database refuses the data, only that
// instance is skipped: the same would happen again after the next snapshot. Any other
// error ends the session, so that the Agent sends everything once more.
func (i *ingester) record(ctx context.Context, ref *agentpb.InstanceRef, change func(ctx context.Context, tx *db.Tx) error) error {
	err := i.withCluster(ctx, change)
	if !isRefusal(err) {
		return err
	}
	i.logger.Error("cannot store an instance; it is ignored", logging.Instance(ref.GetNamespace(), ref.GetName()), zap.Error(err))
	return nil
}

// withCluster runs a change in a transaction during which this stays the cluster's
// current connection. If it is not, the session ends: a newer one knows better.
func (i *ingester) withCluster(ctx context.Context, change func(ctx context.Context, tx *db.Tx) error) error {
	ctx, cancel := context.WithTimeout(ctx, ingestTimeout)
	defer cancel()
	return i.store.WithTx(ctx, func(tx *db.Tx) error {
		_, err := tx.LockConnection(ctx, dbgen.LockConnectionParams{ID: i.agent.clusterID, ConnectionID: i.connectionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return endSuperseded
		}
		if err != nil {
			return err
		}
		return change(ctx, tx)
	})
}

// isRefusal reports whether the database does not accept the data, as opposed to not
// working. The classes are data exceptions and integrity constraint violations.
func isRefusal(err error) bool {
	var refusal *pgconn.PgError
	if !errors.As(err, &refusal) || len(refusal.Code) < 2 {
		return false
	}
	class := refusal.Code[:2]
	return class == "22" || class == "23"
}
