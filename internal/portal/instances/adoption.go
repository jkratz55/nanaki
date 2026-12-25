package instances

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// Adoptee identifies an instance whose file was found in the fleet repository, and which
// the Portal does not manage yet.
type Adoptee struct {
	ID            string // as the file says
	ClusterID     string
	EnvironmentID string
	Namespace     string
	Name          string
	Engine        instancespec.Engine
	// Replaces is the ID of the managed instance whose place it takes, or "".
	Replaces string
}

// Adopt begins to manage an instance. If an Agent has reported it already, what is known
// about it stays known. It is the same one only if it has the ID; otherwise something else has
// the name. The result is locked and has no desired state yet; see SetDesired.
// The error is a problem.Error if another managed instance has the name.
func Adopt(ctx context.Context, tx *db.Tx, found Adoptee) (dbgen.Instance, error) {
	// This keeps the Agent from reporting the instance in the meantime.
	if _, err := tx.LockCluster(ctx, found.ClusterID); err != nil {
		return dbgen.Instance{}, err
	}
	row, err := tx.LockLiveInstance(ctx, dbgen.LockLiveInstanceParams{
		ClusterID: found.ClusterID, Namespace: found.Namespace, Name: found.Name,
	})
	known, err := ifFound(row, err)
	if err != nil {
		return dbgen.Instance{}, err
	}
	next := dbgen.InsertIndexedInstanceParams{
		ID: found.ID, ClusterID: found.ClusterID, EnvironmentID: &found.EnvironmentID, Namespace: found.Namespace, Name: found.Name,
		Engine: found.Engine, ResourceKind: resourceKind(found.Engine),
	}
	if known != nil {
		if known.Managed && known.ID != found.Replaces {
			return dbgen.Instance{}, problem.NameTaken("instance", found.Name)
		}
		if known.ResourceKind == next.ResourceKind && known.ID == found.ID {
			return tx.ManageInstance(ctx, dbgen.ManageInstanceParams{ID: known.ID, EnvironmentID: &found.EnvironmentID})
		}
		if err := inherit(&next, *known); err != nil {
			return dbgen.Instance{}, err
		}
		if err := retire(ctx, tx, *known); err != nil {
			return dbgen.Instance{}, err
		}
	}
	row, err = tx.InsertIndexedInstance(ctx, next)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, problem.NameTaken("instance", found.Name)
	}
	return row, err
}

// inherit fills in what an Agent has reported under the name of the new instance.
func inherit(next *dbgen.InsertIndexedInstanceParams, known dbgen.Instance) error {
	document := known.Observed
	if known.Managed { // Its own resource is about to go.
		document = known.ForeignObserved
	}
	message, err := DecodeObserved(document)
	if err != nil || message == nil {
		return err
	}
	if !belongsTo(message, dbgen.Instance{ID: next.ID, ResourceKind: next.ResourceKind}) {
		next.ForeignObserved = document
		return nil
	}
	next.Observed, next.ObservedUID, next.ObservedChangeID = document, optional(message.GetRef().GetUid()), changeIDOf(message)
	next.ObservedAt = new(time.Now())
	switch {
	case !known.Managed:
		next.FirstReadyAt = known.FirstReadyAt
	case message.GetPhase() == agentpb.Phase_PHASE_READY:
		next.FirstReadyAt = next.ObservedAt
	}
	return nil
}

// retire ends the record of an instance that goes on under another ID.
func retire(ctx context.Context, tx *db.Tx, row dbgen.Instance) error {
	if err := tx.RetireInstance(ctx, row.ID); err != nil {
		return err
	}
	return announce(ctx, tx, row, row)
}

// CheckFound returns what is wrong with a spec that was found in the fleet repository.
// before is nil if the instance is new to the Portal. Such an instance may be older than
// the current limits, so only what cannot work at all counts.
func CheckFound(
	ctx context.Context, queries *dbgen.Queries, spec instancespec.InstanceSpec, before *instancespec.InstanceSpec,
	environment dbgen.Environment,
) ([]instancespec.FieldError, error) {
	catalog, err := readCatalog(ctx, queries, spec, environment)
	if err != nil {
		return nil, err
	}
	if before == nil {
		before = &spec
	}
	found := instancespec.Validate(spec, before, catalog, instancespec.ValidateOptions{})
	// Without these, nobody but administrators sees the instance.
	if catalog.team == nil && before.Team == spec.Team {
		found = append(found, instancespec.FieldError{
			Field: "team", Code: instancespec.CodeUnknownTeam, Message: "there is no team \"" + spec.Team + "\"",
		})
	}
	if catalog.costCenter == nil && before.CostCenter == spec.CostCenter {
		found = append(found, instancespec.FieldError{
			Field: "costCenter", Code: instancespec.CodeUnknownCostCenter, Message: "there is no cost center \"" + spec.CostCenter + "\"",
		})
	}
	return found, nil
}
