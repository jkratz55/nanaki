package integration

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/inventory"
	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/operations"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

// operationsTest is an instance in a cluster on which a Portal carries out operations.
type operationsTest struct {
	store      *db.Store
	cluster    *rest.Config
	kube       client.Client
	instance   *v1alpha1.RedisInstance
	clusterID  string
	tokenFile  string
	stopPortal func()
	address    string // of portal-1
}

func newOperationsTest(t *testing.T, password string) *operationsTest {
	t.Helper()
	o := &operationsTest{store: dbtest.NewStore(t), cluster: kubetest.StartServer(t, "api/crds"), tokenFile: filepath.Join(t.TempDir(), "token")}
	o.kube = kubetest.NewClient(t, o.cluster, inventory.NewScheme())
	o.instance = createRedis(t, o.kube, password)
	o.clusterID = createCluster(t, o.store)
	createToken(t, o.store, o.clusterID, o.tokenFile)
	o.address, o.stopPortal = startPortal(t, o.store, "portal-1", "127.0.0.1:0")
	return o
}

// create requests an operation as soon as the Portal knows the instance.
func (o *operationsTest) create(t *testing.T, request operations.Request) (id string) {
	t.Helper()
	request.ConfirmName = o.instance.Name
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		found, err := o.store.ListInstances(t.Context(), dbgen.ListInstancesParams{Everything: true, MaxRows: 2})
		require.NoError(c, err)
		require.Len(c, found, 1)
		operation, err := db.InTx(t.Context(), o.store, func(tx *db.Tx) (dbgen.Operation, error) {
			return operations.Create(t.Context(), tx, audit.Source{}, found[0].Instance.ID, request)
		})
		require.NoError(c, err)
		id = operation.ID
	}, patience, 25*time.Millisecond)
	return id
}

func (o *operationsTest) await(t *testing.T, id string, want operations.Status) dbgen.Operation {
	t.Helper()
	var operation dbgen.Operation
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		row, err := o.store.GetOperation(t.Context(), id)
		require.NoError(c, err)
		operation = row.Operation
		require.Equal(c, string(want), operation.Status, "%v", operation.ErrorMessage)
	}, patience, 25*time.Millisecond)
	return operation
}

func TestOperations_Flush(t *testing.T) {
	const password = "first-password"
	address := enginetest.StartRedis(t, "--requirepass", password)
	server := func(database int) *redis.Client {
		connection := redis.NewClient(&redis.Options{Addr: address, Password: password, DB: database})
		t.Cleanup(func() { _ = connection.Close() })
		return connection
	}
	for database := range 2 {
		require.NoError(t, server(database).Set(t.Context(), "greeting", "hello", 0).Err())
	}
	o := newOperationsTest(t, password)
	startInventory(t, o.cluster, o.address, o.tokenFile, address, false)

	id := o.create(t, operations.Request{Kind: engine.OperationFlush, Params: operations.Params{DB: new(1)}})
	operation := o.await(t, id, operations.StatusSucceeded)
	var result map[string]any
	require.NoError(t, json.Unmarshal(operation.Result, &result))
	assert.EqualValues(t, 1, result["keysBefore"])
	assert.EqualValues(t, 1, result["db"])
	assert.Zero(t, server(1).DBSize(t.Context()).Val())
	assert.EqualValues(t, 1, server(0).DBSize(t.Context()).Val(), "nobody asked for this")

	o.await(t, o.create(t, operations.Request{Kind: engine.OperationFlush}), operations.StatusSucceeded)
	assert.Zero(t, server(0).DBSize(t.Context()).Val())
}

// The Agent finishes a command while it is connected to another replica than the one that
// has sent it.
func TestOperations_SurviveTheReplacementOfAPortal(t *testing.T) {
	o := newOperationsTest(t, "first-password")
	startInventory(t, o.cluster, o.address, o.tokenFile, "", false)
	id := o.create(t, operations.Request{Kind: engine.OperationRestart})
	o.await(t, id, operations.StatusRunning)
	key, marker := client.ObjectKeyFromObject(o.instance), ""
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		require.NoError(c, o.kube.Get(t.Context(), key, o.instance))
		marker = o.instance.Annotations[naming.AnnotationRestartRequestedAt]
		require.NotEmpty(c, marker)
	}, patience, 25*time.Millisecond)

	o.stopPortal()
	waitFor(t, o.store, o.clusterID, "disconnected", isDisconnected)
	// The test plays the part of the Controller, which goes on without a Portal.
	o.instance.Status.ObservedRestartRequest = marker
	require.NoError(t, o.kube.Status().Update(t.Context(), o.instance))
	startPortal(t, o.store, "portal-2", o.address)
	operation := o.await(t, id, operations.StatusSucceeded)
	assert.Equal(t, "portal-1", *operation.DispatchedBy)
	assert.Contains(t, string(operation.Result), "podsRestarted")
	waitFor(t, o.store, o.clusterID, "connected to the other", isConnectedTo("portal-2", "test"))
	require.NoError(t, o.kube.Get(t.Context(), key, o.instance))
	assert.Equal(t, marker, o.instance.Annotations[naming.AnnotationRestartRequestedAt], "there was only one restart")
}

// What another process of the Agent had begun has failed. It must not begin a second time.
func TestOperations_FailWhenTheAgentRestarts(t *testing.T) {
	o := newOperationsTest(t, "first-password")
	stopAgent := startInventory(t, o.cluster, o.address, o.tokenFile, "", false)
	id := o.create(t, operations.Request{Kind: engine.OperationRestart})
	o.await(t, id, operations.StatusRunning)
	stopAgent()
	o.await(t, id, operations.StatusRunning)
	startInventory(t, o.cluster, o.address, o.tokenFile, "", false)
	operation := o.await(t, id, operations.StatusFailed)
	assert.Equal(t, "agent_restarted", *operation.ErrorCode)
}
