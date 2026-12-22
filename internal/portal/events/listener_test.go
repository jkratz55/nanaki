package events

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
)

const patience = 10 * time.Second

// replica is what one Portal process has of this package.
type replica struct {
	listener     *Listener
	subscription *Subscription
	wakeups      chan string // payloads on ChannelChanges
}

// startReplica starts a Listener and waits until it has announced its first resync.
func startReplica(t *testing.T, connect Connect, configure func(*Listener)) *replica {
	t.Helper()
	broker := NewBroker()
	r := &replica{
		listener: NewListener(connect, broker, zaptest.NewLogger(t)), subscription: broker.Subscribe(),
		wakeups: make(chan string, 10),
	}
	r.listener.Handle(ChannelChanges, func(payload string) { r.wakeups <- payload })
	if configure != nil {
		configure(r.listener)
	}
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { r.listener.Run(ctx); close(stopped) }()
	t.Cleanup(func() {
		cancel()
		<-stopped
		assert.False(t, r.listener.Connected())
	})
	r.expectResync(t)
	return r
}

func (r *replica) expectResync(t *testing.T) {
	t.Helper()
	assert.Equal(t, Event{Type: Resync}, receive(t, r.subscription.Events()))
	assert.Empty(t, receive(t, r.wakeups))
	assert.True(t, r.listener.Connected())
}

func receive[T any](t *testing.T, from <-chan T) T {
	t.Helper()
	select {
	case value := <-from:
		return value
	case <-time.After(patience):
		require.Fail(t, "nothing received")
		panic("unreachable")
	}
}

func TestListener_ReachesEveryReplicaAfterTheCommit(t *testing.T) {
	url := dbtest.NewDatabase(t)
	store := dbtest.OpenStore(t, url)
	replicas := []*replica{
		startReplica(t, store.Connect, nil), startReplica(t, dbtest.OpenStore(t, url).Connect, nil),
	}
	event := Event{Type: InstanceUpdated, ID: "a", TeamID: "b", ClusterID: "c"}
	refused := errors.New("refused")

	require.ErrorIs(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		require.NoError(t, Publish(t.Context(), tx, Event{Type: OperationUpdated}))
		return refused
	}), refused)
	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		return Publish(t.Context(), tx, event)
	}))
	require.NoError(t, Notify(t.Context(), store.Queries, ChannelChanges, "work"))

	for _, r := range replicas {
		assert.Equal(t, event, receive(t, r.subscription.Events()), "and not that of the transaction rolled back")
		assert.Equal(t, "work", receive(t, r.wakeups))
	}
}

func TestListener_IgnoresUnreadableEvents(t *testing.T) {
	store := dbtest.NewStore(t)
	r := startReplica(t, store.Connect, nil)

	require.NoError(t, Notify(t.Context(), store.Queries, ChannelEvents, "nonsense"))
	require.NoError(t, Notify(t.Context(), store.Queries, ChannelChanges, "work"))

	assert.Equal(t, "work", receive(t, r.wakeups))
	assert.Empty(t, r.subscription.Events())
}

func TestListener_ReconnectsAndResyncs(t *testing.T) {
	store := dbtest.NewStore(t)
	pids := make(chan int32, 10)
	r := startReplica(t, func(ctx context.Context) (*pgx.Conn, error) {
		conn, err := store.Connect(ctx)
		if err != nil {
			return nil, err
		}
		var pid int32
		if err := conn.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			return nil, err
		}
		pids <- pid
		return conn, nil
	}, nil)
	admin, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = admin.Close(t.Context()) }()

	_, err = admin.Exec(t.Context(), "SELECT pg_terminate_backend($1)", receive(t, pids))
	require.NoError(t, err)

	r.expectResync(t)
	require.NoError(t, Notify(t.Context(), store.Queries, ChannelChanges, "work"))
	assert.Equal(t, "work", receive(t, r.wakeups))
}

// A firewall that forgets a connection leaves both ends waiting for each other.
func TestListener_NoticesConnectionThatWentSilent(t *testing.T) {
	store := dbtest.NewStore(t)
	network := &unreliableNetwork{}
	address := connString(t, store)
	connect := func(ctx context.Context) (*pgx.Conn, error) {
		config, err := pgx.ParseConfig(address)
		if err != nil {
			return nil, err
		}
		config.DialFunc = network.dial
		return pgx.ConnectConfig(ctx, config)
	}
	r := startReplica(t, connect, func(l *Listener) {
		l.probeAfter, l.probeTimeout = 100*time.Millisecond, 200*time.Millisecond
	})

	time.Sleep(300 * time.Millisecond) // Several probes.
	assert.True(t, r.listener.Connected(), "silence alone is no reason to reconnect")
	require.NoError(t, Notify(t.Context(), store.Queries, ChannelChanges, "work"))
	assert.Equal(t, "work", receive(t, r.wakeups), "messages still arrive after probes")

	network.silence()
	r.expectResync(t)
}

func connString(t *testing.T, store *db.Store) string {
	t.Helper()
	conn, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = conn.Close(t.Context()) }()
	return conn.Config().ConnString()
}

// unreliableNetwork makes connections that can go silent without closing.
type unreliableNetwork struct {
	mu    sync.Mutex
	conns []*silentConn
}

func (n *unreliableNetwork) dial(ctx context.Context, network, address string) (net.Conn, error) {
	server, err := new(net.Dialer).DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	client, inner := net.Pipe()
	conn := &silentConn{Conn: client, server: server, inner: inner}
	go conn.copy(server, inner)
	go conn.copy(inner, server)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.conns = append(n.conns, conn)
	return conn, nil
}

// silence makes the connections opened so far swallow everything.
func (n *unreliableNetwork) silence() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, conn := range n.conns {
		conn.mu.Lock()
		conn.silent = true
		conn.mu.Unlock()
	}
}

type silentConn struct {
	net.Conn
	server, inner net.Conn

	mu     sync.Mutex
	silent bool
}

// Close ends the real connection too.
func (c *silentConn) Close() error {
	return errors.Join(c.Conn.Close(), c.inner.Close(), c.server.Close())
}

func (c *silentConn) copy(to io.Writer, from io.Reader) {
	buffer := make([]byte, 4096)
	for {
		n, err := from.Read(buffer)
		if err != nil {
			return
		}
		c.mu.Lock()
		silent := c.silent
		c.mu.Unlock()
		if silent {
			continue
		}
		if _, err := to.Write(buffer[:n]); err != nil {
			return
		}
	}
}
