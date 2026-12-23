package httpapi

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/edit"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

const fleetTarget = "fleet_repository" // in the audit log

// gitOpsHandler shows administrators how the Portal gets on with the fleet repository
// (SPEC §14.9). Everything comes from the database: no handler talks to the Git host.
type gitOpsHandler struct {
	store    *db.Store
	access   *access
	settings config.GitOpsConfig
}

// GetGitOpsStatus returns the state of the fleet repository.
func (h *gitOpsHandler) GetGitOpsStatus(
	ctx context.Context, _ apigen.GetGitOpsStatusRequestObject,
) (apigen.GetGitOpsStatusResponseObject, error) {
	if err := h.access.toRead(ctx, authz.FleetManage, authz.Resource{}); err != nil {
		return nil, err
	}
	state, err := h.store.GetGitState(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) { // Nothing has happened yet.
		return nil, err
	}
	warnings, err := h.store.ListIndexerWarnings(ctx)
	if err != nil {
		return nil, err
	}
	return apigen.GetGitOpsStatus200JSONResponse{
		Provider: string(h.settings.Provider), Repository: h.repository(), Branch: h.settings.Branch,
		Head: state.Head, IndexedCommit: state.IndexedCommit, IndexedAt: state.IndexedAt, LastError: state.LastError,
		LastSuccessfulPushAt: state.LastSuccessfulPushAt, LastWebhookAt: state.LastWebhookAt,
		LastVetoReason: state.LastVetoReason, LastVetoAt: state.LastVetoAt,
		WebhookEnabled: h.settings.HasWebhook(), Warnings: convert(warnings, newIndexerWarning),
	}, nil
}

// repository names the fleet repository as people know it.
func (h *gitOpsHandler) repository() string {
	if h.settings.Provider == config.GitProviderLocal {
		return h.settings.Local.Repository
	}
	return h.settings.Bitbucket.ProjectKey + "/" + h.settings.Bitbucket.RepositorySlug
}

func newIndexerWarning(row dbgen.IndexerWarning) apigen.IndexerWarning {
	return apigen.IndexerWarning{ID: parseID(row.ID), Path: row.Path, Commit: row.Commit, Message: row.Message, CreatedAt: row.CreatedAt}
}

// ReindexFleetRepository makes the indexer read every file again.
func (h *gitOpsHandler) ReindexFleetRepository(
	ctx context.Context, _ apigen.ReindexFleetRepositoryRequestObject,
) (apigen.ReindexFleetRepositoryResponseObject, error) {
	wanted := intent{permission: authz.FleetManage, action: "fleet.reindex", target: audit.Target{Type: fleetTarget, Name: h.repository()}}
	by, err := h.access.toChange(ctx, wanted)
	if err != nil {
		return nil, err
	}
	err = h.store.WithTx(ctx, func(tx *db.Tx) error {
		if err := tx.ForgetIndexedCommit(ctx); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, by.Entry(wanted.action, wanted.target)); err != nil {
			return err
		}
		return events.Notify(ctx, tx.Queries, events.ChannelFleet, "")
	})
	if err != nil {
		return nil, err
	}
	return apigen.ReindexFleetRepository202Response{}, nil
}

// ResolveIndexerWarning dismisses a warning. It comes back if the file is read again and
// still is not in order.
func (h *gitOpsHandler) ResolveIndexerWarning(
	ctx context.Context, request apigen.ResolveIndexerWarningRequestObject,
) (apigen.ResolveIndexerWarningResponseObject, error) {
	id := request.ID.String()
	wanted := intent{permission: authz.FleetManage, action: "fleet.resolve_warning", target: audit.Target{Type: "indexer_warning", ID: id}}
	by, err := h.access.toChange(ctx, wanted)
	if err != nil {
		return nil, err
	}
	err = h.store.WithTx(ctx, func(tx *db.Tx) error {
		row, err := tx.ResolveIndexerWarning(ctx, id)
		warning, err := edit.Found(row, err, "warning")
		if err != nil {
			return err
		}
		wanted.target.Name = warning.Path
		return audit.Record(ctx, tx, by.Entry(wanted.action, wanted.target, audit.Value("message", warning.Message)))
	})
	if err != nil {
		return nil, err
	}
	return apigen.ResolveIndexerWarning204Response{}, nil
}
