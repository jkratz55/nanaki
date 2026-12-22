package catalog

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/edit"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// ClusterInput is what a request says about a cluster. What is nil stays as it is.
type ClusterInput struct {
	Name        *string // cannot change: it is a directory of the fleet repo and in the Agent's configuration
	DisplayName *string
	Description *string
}

func (in ClusterInput) apply(e *edit.Edit, row *dbgen.Cluster) error {
	edit.SetOnce(e, "name", &row.Name, in.Name)
	edit.Set(e, "displayName", &row.DisplayName, in.DisplayName)
	edit.Set(e, "description", &row.Description, in.Description)

	requireSlug(e, "name", row.Name)
	e.RequireLine("displayName", row.DisplayName, maxNameLength)
	e.LimitText("description", row.Description, maxDescriptionLength)
	return e.Err()
}

func requireSlug(e *edit.Edit, field, value string) {
	if err := naming.ValidateSlug(value); err != nil {
		e.Require(false, field, problem.FieldInvalid, "%s", err)
	}
}

// CreateCluster registers a cluster. Its Agent needs a token to connect.
func CreateCluster(ctx context.Context, tx *db.Tx, by audit.Source, in ClusterInput) (dbgen.Cluster, error) {
	e, row := edit.Create(), dbgen.Cluster{ID: naming.NewID()}
	if err := in.apply(e, &row); err != nil {
		return row, err
	}
	created, err := tx.InsertCluster(ctx, dbgen.InsertClusterParams{
		ID: row.ID, Name: row.Name, DisplayName: row.DisplayName, Description: row.Description,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, problem.NameTaken("cluster", row.Name)
	}
	if err != nil {
		return row, err
	}
	return created, recordCluster(ctx, tx, by, "cluster.create", created, e.Details()...)
}

// UpdateCluster changes how a cluster is described.
func UpdateCluster(ctx context.Context, tx *db.Tx, by audit.Source, id string, in ClusterInput) (dbgen.Cluster, error) {
	row, err := lockCluster(ctx, tx, id)
	if err != nil {
		return row, err
	}
	e := edit.Update()
	if err := in.apply(e, &row); err != nil || !e.HasChanges() {
		return row, err
	}
	row, err = tx.UpdateCluster(ctx, dbgen.UpdateClusterParams{
		ID: id, DisplayName: row.DisplayName, Description: row.Description,
	})
	if err != nil {
		return row, err
	}
	return row, recordCluster(ctx, tx, by, "cluster.update", row, e.Details()...)
}

// DeleteCluster forgets a cluster, its tokens and the unmanaged instances found in it.
func DeleteCluster(ctx context.Context, tx *db.Tx, by audit.Source, id string) error {
	row, err := lockCluster(ctx, tx, id)
	if err != nil {
		return err
	}
	inUse, err := tx.IsClusterInUse(ctx, id)
	if err != nil {
		return err
	}
	if inUse {
		return problem.InvalidState("The cluster has an environment or managed instances.")
	}
	if err := tx.DeleteInstancesOfCluster(ctx, id); err != nil {
		return err
	}
	if err := tx.DeleteCluster(ctx, id); err != nil {
		return err
	}
	return recordCluster(ctx, tx, by, "cluster.delete", row)
}

func lockCluster(ctx context.Context, tx *db.Tx, id string) (dbgen.Cluster, error) {
	row, err := tx.LockCluster(ctx, id)
	return edit.Found(row, err, "cluster")
}

// recordCluster writes the audit log and tells the other replicas, one of which may
// have the Agent's connection.
func recordCluster(
	ctx context.Context, tx *db.Tx, by audit.Source, action string, row dbgen.Cluster, details ...audit.Detail,
) error {
	entry := by.Entry(action, audit.Target{Type: "cluster", ID: row.ID, Name: row.Name}, details...)
	entry.ClusterID = row.ID
	if err := audit.Record(ctx, tx, entry); err != nil {
		return err
	}
	return events.Publish(ctx, tx, events.Event{Type: events.ClusterUpdated, ID: row.ID, ClusterID: row.ID})
}
