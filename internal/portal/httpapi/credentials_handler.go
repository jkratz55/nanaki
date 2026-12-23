package httpapi

import (
	"context"
	"errors"
	"fmt"

	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/operations"
	"github.com/jkratz55/nanaki/internal/portal/problem"
	"github.com/jkratz55/nanaki/internal/sealing"
)

// credentialsHandler hands out passwords (SPEC §13.8, D-27).
type credentialsHandler struct {
	store      *db.Store
	access     *access
	operations *operationsHandler
}

// RevealInstanceCredentials fetches the password of an instance from its cluster. The
// attempt is on record before anything else happens.
func (h *credentialsHandler) RevealInstanceCredentials(
	ctx context.Context, request apigen.RevealInstanceCredentialsRequestObject,
) (apigen.RevealInstanceCredentialsResponseObject, error) {
	row, _, err := h.access.findInstance(ctx, h.store.Queries, request.ID.String())
	if err != nil {
		return nil, err
	}
	instance := row.Instance
	wanted := intent{
		permission: authz.InstanceRevealCredentials, resource: resourceOf(instance), action: "credentials.reveal", target: targetOf(instance),
	}
	by, err := h.access.toChange(ctx, wanted)
	if err != nil {
		return nil, err
	}
	entry := by.Entry(wanted.action, wanted.target)
	entry.InstanceID, entry.ClusterID, entry.TeamID = instance.ID, instance.ClusterID, wanted.resource.TeamID
	attempt, err := audit.Begin(ctx, h.store, entry)
	if err != nil {
		return nil, err
	}
	revealed, err := h.reveal(ctx, by, instance.ID)
	if err != nil {
		return nil, errors.Join(err, audit.Finish(ctx, h.store, attempt, audit.Error))
	}
	// Without a complete record there is no password.
	if err := audit.Finish(ctx, h.store, attempt, audit.Success); err != nil {
		return nil, err
	}
	return apigen.RevealInstanceCredentials200JSONResponse{
		Body: apigen.RevealedCredentials{
			Username: revealed.Username, Password: revealed.Password.Reveal(), PasswordVersion: revealed.PasswordVersion,
		},
		Headers: apigen.RevealInstanceCredentials200ResponseHeaders{CacheControl: "no-store", Pragma: "no-cache"},
	}, nil
}

// reveal lets the Agent seal the credentials for a key that exists only here and only for
// this call.
func (h *credentialsHandler) reveal(ctx context.Context, by audit.Source, instanceID string) (sealing.Credentials, error) {
	keys, err := sealing.NewKeyPair()
	if err != nil {
		return sealing.Credentials{}, err
	}
	created, err := db.InTx(ctx, h.store, func(tx *db.Tx) (dbgen.Operation, error) {
		return operations.Create(ctx, tx, by, instanceID, operations.Request{
			Kind: engine.OperationRevealCredentials, Params: operations.Params{RecipientPublicKey: keys.PublicKey()},
		})
	})
	if err != nil {
		return sealing.Credentials{}, err
	}
	row, err := h.operations.await(ctx, created.ID, created.Deadline.Sub(created.CreatedAt))
	if err != nil {
		return sealing.Credentials{}, err
	}
	if err := explainReveal(row.Operation); err != nil {
		return sealing.Credentials{}, err
	}
	sealed, err := h.store.TakeSealedResult(ctx, created.ID)
	if err != nil {
		return sealing.Credentials{}, fmt.Errorf("take the sealed credentials: %w", err)
	}
	return keys.Open(sealed)
}

// explainReveal returns the problem if an operation has not revealed anything.
func explainReveal(operation dbgen.Operation) error {
	switch operations.Status(operation.Status) {
	case operations.StatusSucceeded:
		return nil
	case operations.StatusFailed:
	default:
		return problem.New(problem.CodeOperationTimedOut, "The cluster has not answered in time. Try again in a moment.")
	}
	code, message := orZero(operation.ErrorCode), orZero(operation.ErrorMessage)
	switch code {
	case "no_credentials":
		return problem.New(problem.CodeNoCredentials, message)
	case "not_found":
		return problem.InvalidState(message)
	default:
		return &problem.Error{Code: problem.CodeAgentFailed, Message: message, AgentCode: code}
	}
}
