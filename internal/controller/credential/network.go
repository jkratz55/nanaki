package credential

import (
	"context"

	"github.com/jkratz55/nanaki/internal/engine/dragonfly"
	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/secret"
)

// redisChange is what a Redis server is told about passwords.
type redisChange struct {
	known     []secret.Value // to connect with, in this order
	accept    []secret.Value // in addition to those it accepts already
	forMaster secret.Value   // to connect to its master with; unchanged if empty
}

// servers changes the passwords of single servers. Tests replace it.
type servers interface {
	configureRedis(ctx context.Context, address string, change redisChange) error
	configureSentinel(ctx context.Context, address string, password secret.Value) error
	configureDragonfly(ctx context.Context, adminAddress string, password secret.Value) error
}

// network is the servers that exist.
type network struct{}

func (network) configureRedis(ctx context.Context, address string, change redisChange) error {
	client, err := redisconn.Open(ctx, redisconn.Options{Address: address, Passwords: change.known, Timeout: podTimeout})
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }() // Every command has been answered.
	for _, password := range change.accept {
		if err := redisconn.AddPassword(ctx, client, password); err != nil {
			return err
		}
	}
	if change.forMaster.IsEmpty() {
		return nil
	}
	return redisconn.SetMasterPassword(ctx, client, change.forMaster)
}

func (network) configureSentinel(ctx context.Context, address string, password secret.Value) error {
	connection, err := sentinel.Open(ctx, address, naming.SentinelMasterGroup, podTimeout)
	if err != nil {
		return err
	}
	defer func() { _ = connection.Close() }() // Every command has been answered.
	return connection.SetPassword(ctx, password)
}

func (network) configureDragonfly(ctx context.Context, adminAddress string, password secret.Value) error {
	client, err := redisconn.Open(ctx, redisconn.Options{Address: adminAddress, Timeout: podTimeout})
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }() // Every command has been answered.
	return dragonfly.SetPassword(ctx, client, password)
}
