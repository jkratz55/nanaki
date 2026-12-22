package redisconn

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"

	"github.com/jkratz55/nanaki/internal/secret"
)

// AddPassword makes a Redis server accept one more password. Those it accepts
// already keep working. Repeating it is harmless.
func AddPassword(ctx context.Context, client redis.Cmdable, password secret.Value) error {
	if err := client.ACLSetUser(ctx, "default", ">"+password.Reveal()).Err(); err != nil {
		return fmt.Errorf("ACL SETUSER: %w", password.HideIn(err))
	}
	return nil
}

// SetMasterPassword changes the password a Redis server uses to connect to its
// master.
func SetMasterPassword(ctx context.Context, client redis.Cmdable, password secret.Value) error {
	if err := client.ConfigSet(ctx, "masterauth", password.Reveal()).Err(); err != nil {
		return fmt.Errorf("CONFIG SET masterauth: %w", password.HideIn(err))
	}
	return nil
}
