package dragonfly

import (
	"context"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"

	"github.com/jkratz55/nanaki/internal/secret"
)

// SetPassword replaces the password for new client connections. Clients that are
// connected already stay connected.
func SetPassword(ctx context.Context, client redis.Cmdable, password secret.Value) error {
	if password.IsEmpty() {
		return errors.New("an empty password would let everyone in")
	}
	if err := client.ConfigSet(ctx, "requirepass", password.Reveal()).Err(); err != nil {
		return fmt.Errorf("CONFIG SET requirepass: %w", password.HideIn(err))
	}
	return nil
}

// ReloadCertificate makes the server read its TLS files again. It does not do so
// by itself when cert-manager renews them. It fails if the server was started
// without TLS.
func ReloadCertificate(ctx context.Context, client redis.Cmdable) error {
	if err := client.ConfigSet(ctx, "tls", "true").Err(); err != nil {
		return fmt.Errorf("CONFIG SET tls: %w", err)
	}
	return nil
}
