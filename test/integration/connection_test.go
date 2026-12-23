package integration

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	agentconfig "github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/agent/stream"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/catalog"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/hub"
	"github.com/jkratz55/nanaki/internal/portal/operations"
)

const (
	clusterName = "prod-east"
	patience    = 20 * time.Second
)

type noInstances struct{}

func (noInstances) Instances() []*agentpb.Instance { return nil }

type noSampler struct{}

func (noSampler) SetInterval(time.Duration) {}

type noCommands struct{}

func (noCommands) Handle(context.Context, *agentpb.Command) {}

func (noCommands) Resend(context.Context, time.Time) {}

// start runs something until the test ends or stop is called, whichever is first.
func start(t *testing.T, run func(ctx context.Context)) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		run(ctx)
	}()
	stop = func() {
		cancel()
		<-stopped
	}
	t.Cleanup(stop)
	return stop
}

// startPortal runs one replica of what the Portal needs for Agents.
func startPortal(t *testing.T, store *db.Store, name, address string) (actualAddress string, stop func()) {
	t.Helper()
	settings := config.Default()
	settings.GRPC.Address = address
	settings.Agents.HeartbeatInterval = 100 * time.Millisecond
	settings.Agents.MetricsInterval = time.Second
	logger := zaptest.NewLogger(t).Named(name)
	registry := prometheus.NewRegistry()
	agents, err := hub.New(t.Context(), settings, hub.Dependencies{
		Store: store, Operations: operations.NewTracker(store, settings.Operations, registry, logger),
		ReplicaID: name, Metrics: registry, Logger: logger,
	})
	require.NoError(t, err)
	listener := events.NewListener(store.Connect, events.NewBroker(), logger)
	listener.Handle(events.ChannelEvents, agents.HandleEvent)
	listener.Handle(events.ChannelOps, agents.HandleOperations)
	stopListener := start(t, listener.Run)
	stopHub := start(t, func(ctx context.Context) { assert.NoError(t, agents.Run(ctx)) })
	require.Eventually(t, listener.Connected, patience, 5*time.Millisecond)
	return agents.Address(), func() {
		stopHub()
		stopListener()
	}
}

func startAgent(t *testing.T, name, address, tokenFile string) (stop func()) {
	t.Helper()
	registry := prometheus.NewRegistry()
	settings := agentconfig.PortalConfig{Address: address, TokenFile: tokenFile}
	client := stream.NewClient(settings, &agentpb.Hello{ClusterName: clusterName, AgentVersion: name}, stream.Dependencies{
		Outbox: stream.NewOutbox(registry), Inventory: noInstances{}, Sampler: noSampler{}, Commands: noCommands{},
		Metrics: registry, Logger: zaptest.NewLogger(t).Named(name),
	})
	return start(t, client.Run)
}

func createCluster(t *testing.T, store *db.Store) (clusterID string) {
	t.Helper()
	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		row, err := catalog.CreateCluster(t.Context(), tx, audit.Source{}, catalog.ClusterInput{Name: new(clusterName), DisplayName: new("Production")})
		clusterID = row.ID
		return err
	}))
	return clusterID
}

// createToken creates a token and writes it to file.
func createToken(t *testing.T, store *db.Store, clusterID, file string) (tokenID string) {
	t.Helper()
	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		row, token, err := catalog.CreateClusterToken(t.Context(), tx, audit.Source{}, clusterID, "Agent")
		if err != nil {
			return err
		}
		tokenID = row.ID
		return os.WriteFile(file, []byte(token.Reveal()), 0o600)
	}))
	return tokenID
}

// waitFor waits until the cluster is as the condition wants it.
func waitFor(t *testing.T, store *db.Store, clusterID, what string, condition func(dbgen.Cluster) bool) {
	t.Helper()
	require.Eventually(t, func() bool {
		rows, err := store.ListClusters(t.Context(), &clusterID)
		return err == nil && len(rows) == 1 && condition(rows[0].Cluster)
	}, patience, 10*time.Millisecond, what)
}

func isConnectedTo(replica, agent string) func(dbgen.Cluster) bool {
	return func(c dbgen.Cluster) bool {
		return c.Connected && *c.ConnectedReplica == replica && *c.AgentVersion == agent
	}
}

func isDisconnected(c dbgen.Cluster) bool { return !c.Connected }

func TestConnection_SurvivesTheReplacementOfAPortal(t *testing.T) {
	store := dbtest.NewStore(t)
	clusterID := createCluster(t, store)
	tokenFile := filepath.Join(t.TempDir(), "token")
	createToken(t, store, clusterID, tokenFile)
	address, stopPortal := startPortal(t, store, "portal-1", "127.0.0.1:0")
	stopAgent := startAgent(t, "agent-1", address, tokenFile)
	waitFor(t, store, clusterID, "connected", isConnectedTo("portal-1", "agent-1"))
	first, err := store.ListClusters(t.Context(), &clusterID)
	require.NoError(t, err)

	stopPortal()
	waitFor(t, store, clusterID, "disconnected", isDisconnected)
	startPortal(t, store, "portal-2", address)
	waitFor(t, store, clusterID, "connected again", isConnectedTo("portal-2", "agent-1"))
	second, err := store.ListClusters(t.Context(), &clusterID)
	require.NoError(t, err)
	assert.Equal(t, first[0].Cluster.SessionID, second[0].Cluster.SessionID, "it is the same process")

	stopAgent()
	waitFor(t, store, clusterID, "the Agent has stopped", isDisconnected)
}

func TestConnection_MovesToTheNewestAgent(t *testing.T) {
	store := dbtest.NewStore(t)
	clusterID := createCluster(t, store)
	tokenFile := filepath.Join(t.TempDir(), "token")
	createToken(t, store, clusterID, tokenFile)
	one, _ := startPortal(t, store, "portal-1", "127.0.0.1:0")
	two, _ := startPortal(t, store, "portal-2", "127.0.0.1:0")

	stopOld := startAgent(t, "agent-1", one, tokenFile)
	waitFor(t, store, clusterID, "the first is connected", isConnectedTo("portal-1", "agent-1"))
	startAgent(t, "agent-2", two, tokenFile)
	waitFor(t, store, clusterID, "the second has taken over", isConnectedTo("portal-2", "agent-2"))
	// The first comes back and takes over in turn, until somebody stops it.
	waitFor(t, store, clusterID, "the first has come back", isConnectedTo("portal-1", "agent-1"))
	stopOld()
	waitFor(t, store, clusterID, "only the second is left", isConnectedTo("portal-2", "agent-2"))
}

func TestConnection_NeedsAValidToken(t *testing.T) {
	store := dbtest.NewStore(t)
	clusterID := createCluster(t, store)
	tokenFile := filepath.Join(t.TempDir(), "token")
	tokenID := createToken(t, store, clusterID, tokenFile)
	address, _ := startPortal(t, store, "portal-1", "127.0.0.1:0")
	startAgent(t, "agent-1", address, tokenFile)
	waitFor(t, store, clusterID, "connected", isConnectedTo("portal-1", "agent-1"))

	require.NoError(t, store.WithTx(t.Context(), func(tx *db.Tx) error {
		return catalog.RevokeClusterToken(t.Context(), tx, audit.Source{}, clusterID, tokenID)
	}))
	waitFor(t, store, clusterID, "disconnected", isDisconnected)
	// The Agent finds the new token without a restart.
	createToken(t, store, clusterID, tokenFile)
	waitFor(t, store, clusterID, "connected with the new token", isConnectedTo("portal-1", "agent-1"))
}
