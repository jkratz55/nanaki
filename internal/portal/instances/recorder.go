package instances

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
)

// Where the team of an instance comes from.
const (
	teamFromNowhere = "none"
	teamFromLabel   = "label"
)

const bytesPerMiB = 1 << 20

// Key identifies an instance within a cluster.
type Key struct {
	Kind, Namespace, Name string
}

// NewKey returns the Key of what an Agent refers to. It fails for a reference that no
// instance can have.
func NewKey(ref *agentpb.InstanceRef) (Key, error) {
	kind, known := kinds[ref.GetKind()]
	if !known || ref.GetNamespace() == "" || ref.GetName() == "" {
		return Key{}, fmt.Errorf("the reference %q to an instance is not valid", ref)
	}
	return Key{Kind: kind.name, Namespace: ref.GetNamespace(), Name: ref.GetName()}, nil
}

// Recorder stores what the Agent of one cluster reports about its instances (SPEC
// §13.7.4). The caller's transaction must have locked the cluster, so that neither
// another Agent nor a new environment gets in between.
type Recorder struct {
	clusterID string
	logger    *zap.Logger
}

// NewRecorder returns a Recorder for a cluster.
func NewRecorder(clusterID string, logger *zap.Logger) *Recorder {
	return &Recorder{clusterID: clusterID, logger: logger}
}

// Update stores the current state of an instance. It changes nothing, and announces
// nothing, if that is known already.
func (r *Recorder) Update(ctx context.Context, tx *db.Tx, message *agentpb.Instance) error {
	key, err := NewKey(message.GetRef())
	if err != nil {
		return err
	}
	deleted, err := r.wasDeleted(ctx, tx, message)
	if err != nil {
		return err
	}
	if deleted {
		r.logger.Debug("report about a deleted instance ignored", logging.Instance(key.Namespace, key.Name))
		return nil
	}
	row, err := r.lock(ctx, tx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return r.insert(ctx, tx, message)
	}
	if err != nil {
		return err
	}
	if row.ResourceKind == key.Kind {
		return r.observe(ctx, tx, row, message)
	}
	if row.Managed {
		// It is for the people who own the manifest in Git to sort this out.
		r.logger.Warn("another kind of resource has the name of a managed instance; it is ignored",
			logging.InstanceID(row.ID), logging.Instance(key.Namespace, key.Name), zap.String("kind", key.Kind))
		return nil
	}
	if err := r.forget(ctx, tx, row); err != nil {
		return err
	}
	return r.insert(ctx, tx, message)
}

// Remove records that an instance is not in the cluster any more. It ignores what is not
// about the instance as last reported.
func (r *Recorder) Remove(ctx context.Context, tx *db.Tx, ref *agentpb.InstanceRef) error {
	key, err := NewKey(ref)
	if err != nil {
		return err
	}
	return r.remove(ctx, tx, key, ref.GetUid())
}

// RemoveOthers removes all instances but those in present, which are the ones that a
// snapshot consisted of.
func (r *Recorder) RemoveOthers(ctx context.Context, tx *db.Tx, present map[Key]bool) error {
	known, err := tx.ListObservedInstances(ctx, r.clusterID)
	if err != nil {
		return err
	}
	for _, row := range known {
		key := Key{Kind: row.ResourceKind, Namespace: row.Namespace, Name: row.Name}
		if present[key] {
			continue
		}
		if err := r.remove(ctx, tx, key, ""); err != nil {
			return err
		}
	}
	return nil
}

// remove does nothing if uid is known and is not that of the instance.
func (r *Recorder) remove(ctx context.Context, tx *db.Tx, key Key, uid string) error {
	row, err := r.lock(ctx, tx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	isAnother := row.ResourceKind != key.Kind || uid != "" && row.ObservedUID != nil && *row.ObservedUID != uid
	if row.Observed == nil || isAnother {
		return nil
	}
	return r.forget(ctx, tx, row)
}

// forget clears what was observed. That is the end of an instance that is not managed.
func (r *Recorder) forget(ctx context.Context, tx *db.Tx, row dbgen.Instance) error {
	next := row
	next.Observed, next.ObservedUID, next.ObservedChangeID = nil, nil, nil
	if !row.Managed {
		now := time.Now()
		next.DeletedAt = &now
	}
	return r.store(ctx, tx, row, next, nil)
}

// lock returns the live instance with the namespace and name, of whatever kind it is.
func (r *Recorder) lock(ctx context.Context, tx *db.Tx, key Key) (dbgen.Instance, error) {
	return tx.LockLiveInstance(ctx, dbgen.LockLiveInstanceParams{
		ClusterID: r.clusterID, Namespace: key.Namespace, Name: key.Name,
	})
}

// wasDeleted reports whether a resource says that it belongs to an instance that is
// deleted already. Argo CD is about to remove it, so it is no new instance either.
func (r *Recorder) wasDeleted(ctx context.Context, tx *db.Tx, message *agentpb.Instance) (bool, error) {
	id := message.GetAnnotations()[naming.AnnotationInstanceID]
	if uuid.Validate(id) != nil {
		return false, nil
	}
	ref := message.GetRef()
	owner, err := tx.FindInstanceIdentity(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if owner.ClusterID != r.clusterID || owner.Namespace != ref.GetNamespace() || owner.Name != ref.GetName() {
		// A manifest was copied. That must not affect the other instance.
		r.logger.Warn("a resource has the instance ID of another one; the ID is ignored",
			logging.InstanceID(id), logging.Instance(ref.GetNamespace(), ref.GetName()))
		return false, nil
	}
	return Status(owner.Status) == StatusDeleted, nil
}

// insert records an instance that the Portal has not known. One that is on its way out
// is not worth it.
func (r *Recorder) insert(ctx context.Context, tx *db.Tx, message *agentpb.Instance) error {
	if message.GetPhase() == agentpb.Phase_PHASE_TERMINATING {
		return nil
	}
	params := dbgen.InsertObservedInstanceParams{
		ID: naming.NewID(), ClusterID: r.clusterID, Namespace: message.GetRef().GetNamespace(), Name: message.GetRef().GetName(),
		Engine: kinds[message.GetRef().GetKind()].engine, ResourceKind: kinds[message.GetRef().GetKind()].name,
	}
	environment, err := tx.GetEnvironmentOfCluster(ctx, r.clusterID)
	if err == nil {
		params.EnvironmentID = &environment
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	row, err := tx.InsertObservedInstance(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return r.Update(ctx, tx, message) // Somebody has just requested one of that name.
	}
	if err != nil {
		return err
	}
	return r.observe(ctx, tx, row, message)
}

// observe updates row with what the Agent reports.
func (r *Recorder) observe(ctx context.Context, tx *db.Tx, row dbgen.Instance, message *agentpb.Instance) error {
	document, err := encodeObserved(message)
	if err != nil {
		return err
	}
	next := row
	if row.Observed == nil || !isSameObservation(row.Observed, document) {
		next.Observed = document
	}
	next.ObservedUID = optional(message.GetRef().GetUid())
	next.ObservedChangeID = nil
	if id := message.GetAnnotations()[naming.AnnotationChangeID]; uuid.Validate(id) == nil {
		next.ObservedChangeID = &id
	}
	if row.FirstReadyAt == nil && message.GetPhase() == agentpb.Phase_PHASE_READY {
		now := time.Now()
		next.FirstReadyAt = &now
	}
	if !row.Managed {
		// The specification says all this about a managed instance.
		describe(&next, message)
		if err := assignTeam(ctx, tx, &next, message.GetLabels()[naming.LabelTeam]); err != nil {
			return err
		}
	}
	return r.store(ctx, tx, row, next, message)
}

// describe fills in the columns that lists show and sort by.
func describe(row *dbgen.Instance, message *agentpb.Instance) {
	replicas := message.GetDesiredReplicas()
	memory := clamp(message.GetMemoryBytes() / bytesPerMiB)
	row.Version, row.Replicas, row.MemoryMb, row.Vcpus = optional(message.GetVersion()), &replicas, &memory, nil
	if message.GetShards() > 0 {
		vcpus := clamp(int64(message.GetShards()) * int64(replicas))
		row.Vcpus = &vcpus
	}
}

// assignTeam makes the team with the slug own the instance, unless an administrator has
// decided otherwise.
func assignTeam(ctx context.Context, tx *db.Tx, row *dbgen.Instance, slug string) error {
	if row.TeamSource != teamFromNowhere && row.TeamSource != teamFromLabel {
		return nil
	}
	row.TeamID, row.TeamSource = nil, teamFromNowhere
	if slug == "" {
		return nil
	}
	team, err := tx.LockActiveTeam(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	row.TeamID, row.TeamSource = &team, teamFromLabel
	return nil
}

// store derives the status and writes and announces the row if it differs from before.
// observed is what next.Observed holds.
func (r *Recorder) store(ctx context.Context, tx *db.Tx, before, next dbgen.Instance, observed *agentpb.Instance) error {
	state := State{Deleted: next.DeletedAt != nil, Managed: next.Managed, EverObserved: true, Observed: observed}
	mergedChange := false
	if next.Managed {
		changes, err := tx.SummarizeChanges(ctx, next.ID)
		if err != nil {
			return err
		}
		state.CreateRequest, state.DeleteMerged, mergedChange = changes.CreateStatus, changes.DeleteMerged, changes.AnyMerged
	}
	next.Status = string(DeriveStatus(state))
	if reflect.DeepEqual(before, next) {
		return nil
	}
	now := time.Now()
	next.ObservedAt = &now
	err := tx.UpdateObservedInstance(ctx, dbgen.UpdateObservedInstanceParams{
		ID: next.ID, Status: next.Status, Observed: next.Observed, ObservedUID: next.ObservedUID, ObservedAt: next.ObservedAt,
		ObservedChangeID: next.ObservedChangeID, FirstReadyAt: next.FirstReadyAt, Version: next.Version, MemoryMb: next.MemoryMb,
		Replicas: next.Replicas, Vcpus: next.Vcpus, TeamID: next.TeamID, TeamSource: next.TeamSource, DeletedAt: next.DeletedAt,
	})
	if err != nil {
		return err
	}
	if before.Status != next.Status {
		r.logger.Info("instance status changed", logging.InstanceID(next.ID), logging.Instance(next.Namespace, next.Name),
			zap.String("from", before.Status), zap.String("to", next.Status))
	}
	if err := r.announce(ctx, tx, before, next); err != nil || !mergedChange {
		return err
	}
	// This may be what the GitOps worker is waiting for.
	return events.Notify(ctx, tx.Queries, events.ChannelChanges, "")
}

// announce tells the instance's team, and the one that has just lost it.
func (r *Recorder) announce(ctx context.Context, tx *db.Tx, before, next dbgen.Instance) error {
	teams := []string{value(next.TeamID)}
	if old := value(before.TeamID); old != "" && old != teams[0] {
		teams = append(teams, old)
	}
	for _, team := range teams {
		event := events.Event{Type: events.InstanceUpdated, ID: next.ID, TeamID: team, ClusterID: r.clusterID}
		if err := events.Publish(ctx, tx, event); err != nil {
			return err
		}
	}
	return nil
}

// optional returns nil for a text that is empty.
func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func value(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func clamp(number int64) int32 {
	return int32(max(0, min(number, math.MaxInt32)))
}
