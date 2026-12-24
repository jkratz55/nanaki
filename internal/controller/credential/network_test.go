package credential

import (
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

// fakeServer is what one pod knows about passwords.
type fakeServer struct {
	accepts   []string
	forMaster string
	sentinel  string
	isDown    bool
}

// fakeServers behave like real servers, by IP address.
type fakeServers struct {
	mu      sync.Mutex
	servers map[string]*fakeServer
	refuse  func(server *fakeServer, change redisChange) bool // simulates trouble if set
}

// start replaces the server at an address by one that was started with a password.
func (f *fakeServers) start(ip, password string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.servers == nil {
		f.servers = map[string]*fakeServer{}
	}
	f.servers[ip] = &fakeServer{accepts: []string{password}, forMaster: password, sentinel: password}
}

func (f *fakeServers) at(address string) (*fakeServer, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	server := f.servers[host]
	if server == nil || server.isDown {
		return nil, errors.New("connection refused")
	}
	return server, nil
}

func (f *fakeServers) configureRedis(_ context.Context, address string, change redisChange) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	server, err := f.at(address)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(change.known, func(p secret.Value) bool { return slices.Contains(server.accepts, p.Reveal()) }) {
		return errors.New("WRONGPASS")
	}
	if f.refuse != nil && f.refuse(server, change) {
		return errors.New("refused")
	}
	for _, password := range change.accept {
		if !slices.Contains(server.accepts, password.Reveal()) {
			server.accepts = append(server.accepts, password.Reveal())
		}
	}
	if !change.forMaster.IsEmpty() {
		server.forMaster = change.forMaster.Reveal()
	}
	return nil
}

func (f *fakeServers) configureSentinel(_ context.Context, address string, password secret.Value) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	server, err := f.at(address)
	if err == nil {
		server.sentinel = password.Reveal()
	}
	return err
}

func (f *fakeServers) configureDragonfly(_ context.Context, adminAddress string, password secret.Value) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	server, err := f.at(adminAddress)
	if err == nil {
		server.accepts = []string{password.Reveal()}
	}
	return err
}

// The rest of the package is tested with the fake above. This proves that real
// servers behave like it, and that replication survives the change.
func TestNetwork_ChangesThePasswordsOfRealServers(t *testing.T) {
	set := enginetest.StartReplicaSet(t)
	first, second := secret.New(set.Password), secret.New("second-password")
	isLinkUp := func(c require.TestingT, password secret.Value) bool {
		client, err := redisconn.Open(t.Context(), redisconn.Options{Address: set.Servers[1], Passwords: []secret.Value{password}, Timeout: podTimeout})
		require.NoError(c, err)
		defer func() { _ = client.Close() }()
		info, err := redisconn.ReadInfo(t.Context(), client, "replication")
		require.NoError(c, err)
		return info.Replication().LinkUp
	}
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.True(c, isLinkUp(c, first))
	}, 30*time.Second, 50*time.Millisecond, "the first synchronisation")

	for i := range set.Servers {
		change := redisChange{known: []secret.Value{second, first}, accept: []secret.Value{second}}
		require.NoError(t, network{}.configureRedis(t.Context(), set.Servers[i], change))
	}
	for i := range set.Servers {
		change := redisChange{known: []secret.Value{second}, accept: []secret.Value{second, first}, forMaster: second}
		require.NoError(t, network{}.configureRedis(t.Context(), set.Servers[i], change))
		require.NoError(t, network{}.configureSentinel(t.Context(), set.Sentinels[i], second))
	}
	for _, password := range []secret.Value{first, second} {
		assert.True(t, isLinkUp(t, password), "the link survives the change")
	}
	wrong := redisChange{known: []secret.Value{secret.New("wrong-password")}, accept: []secret.Value{first}}
	assert.ErrorContains(t, network{}.configureRedis(t.Context(), set.Servers[0], wrong), "WRONGPASS")
}

func TestNetwork_ChangesThePasswordOfRealDragonfly(t *testing.T) {
	second := secret.New("second-password")
	clientAddress, adminAddress := enginetest.StartDragonfly(t, "first-password")
	require.NoError(t, network{}.configureDragonfly(t.Context(), adminAddress, second))
	client, err := redisconn.Open(t.Context(), redisconn.Options{Address: clientAddress, Passwords: []secret.Value{second}, Timeout: podTimeout})
	require.NoError(t, err)
	require.NoError(t, client.Close())
}

func TestRedisChange_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, redisChange{known: []secret.Value{secret.New("hunter2")}, accept: []secret.Value{secret.New("hunter2")}, forMaster: secret.New("hunter2")}, "hunter2")
}
