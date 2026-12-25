package redisconn

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"

	"github.com/jkratz55/nanaki/internal/secret"
)

// Options says how to reach a server.
type Options struct {
	Address string // host:port
	// Passwords are tried in order. There are two while a password is being
	// rotated, and none if the server wants none.
	Passwords []secret.Value
	DB        int
	Timeout   time.Duration // for connecting and for each command
	// MaxReplyBytes is the limit for all replies together; 0 stands for 1 MiB.
	MaxReplyBytes int64
}

// Open connects to a server and authenticates. The client has a single
// connection, so commands that depend on each other, such as SELECT and FLUSHDB,
// are safe. The caller must close it.
func Open(ctx context.Context, options Options) (*redis.Client, error) {
	passwords := options.Passwords
	if len(passwords) == 0 {
		passwords = []secret.Value{{}}
	}
	var err error
	for _, password := range passwords {
		client := newClient(options, password)
		if err = client.Ping(ctx).Err(); err == nil {
			return client, nil
		}
		_ = client.Close() // It never connected, so there is nothing to lose.
		if !IsAuthError(err) {
			break
		}
	}
	return nil, fmt.Errorf("connect to %s: %w", options.Address, err)
}

func newClient(options Options, password secret.Value) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:                  options.Address,
		Password:              password.Reveal(),
		DB:                    options.DB,
		Protocol:              2, // The replies are the same on every server version.
		Dialer:                NewDialer(options.Timeout, options.MaxReplyBytes),
		DialTimeout:           options.Timeout,
		ReadTimeout:           options.Timeout,
		WriteTimeout:          options.Timeout,
		ContextTimeoutEnabled: true,
		PoolSize:              1,
		MaxRetries:            -1, // The caller decides whether to try again.
		DialerRetries:         1,  // By default there are five attempts, each with the full timeout.
		DisableIdentity:       true,
		MaintNotificationsConfig: &maintnotifications.Config{
			Mode: maintnotifications.ModeDisabled,
		},
	})
}

// IsAuthError reports whether err is a server's answer to a wrong or missing password.
func IsAuthError(err error) bool {
	return redis.HasErrorPrefix(err, "WRONGPASS") || redis.HasErrorPrefix(err, "NOAUTH")
}

// IsReadOnly reports whether err is a replica's answer to a command that changes data.
func IsReadOnly(err error) bool {
	return redis.HasErrorPrefix(err, "READONLY")
}

// IsInvalidDatabase reports whether err is a server's answer to a connection for a
// database that it does not have.
func IsInvalidDatabase(err error) bool {
	reply, ok := errors.AsType[redis.Error](err)
	return ok && strings.Contains(strings.ToLower(reply.Error()), "db index is out of range")
}

// IsUnsupported reports whether err is a server's answer to a command it does
// not have or that was disabled.
func IsUnsupported(err error) bool {
	reply, ok := errors.AsType[redis.Error](err)
	if !ok {
		return false
	}
	text := strings.ToLower(reply.Error())
	return strings.Contains(text, "unknown command") || strings.Contains(text, "unknown subcommand")
}
