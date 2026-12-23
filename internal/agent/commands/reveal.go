package commands

import (
	"context"
	"errors"

	"github.com/jkratz55/nanaki/internal/agent/access"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/sealing"
)

// defaultUser is who clients are that give only a password.
const defaultUser = "default"

// revealer hands out the password of an instance so that only the replica of the Portal can
// read it that has asked (SPEC §11.8.4).
type revealer struct {
	resolver Resolver
}

// execute implements executor.
func (r *revealer) execute(ctx context.Context, work work) (output, error) {
	password, version, err := r.resolver.Password(ctx, work.instance)
	if errors.Is(err, access.ErrNoPassword) {
		return output{}, newFailure(agentpb.CommandResult_ERROR_CODE_NO_CREDENTIALS, "The instance has no password, or its Secret cannot be found.")
	}
	if err != nil {
		return output{}, newKubernetesFailure(err)
	}
	credentials := sealing.Credentials{Username: defaultUser, Password: password, PasswordVersion: version}
	sealed, err := credentials.Seal(work.command.GetReveal().GetRecipientPublicKey())
	if errors.Is(err, sealing.ErrKeySize) {
		return output{}, newRejection(agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, "The key to seal the password with is invalid.")
	}
	if err != nil {
		return output{}, err
	}
	return output{content: map[string]any{"passwordVersion": version}, sealed: sealed}, nil
}
