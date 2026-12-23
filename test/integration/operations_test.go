package integration

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
	"github.com/jkratz55/nanaki/internal/sealing"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

const password = "first-password"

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

func newOperationsTest(t *testing.T) *operationsTest {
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
	address := enginetest.StartRedis(t, "--requirepass", password)
	server := func(database int) *redis.Client {
		connection := redis.NewClient(&redis.Options{Addr: address, Password: password, DB: database})
		t.Cleanup(func() { _ = connection.Close() })
		return connection
	}
	for database := range 2 {
		require.NoError(t, server(database).Set(t.Context(), "greeting", "hello", 0).Err())
	}
	o := newOperationsTest(t)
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

func TestOperations_Diagnostic(t *testing.T) {
	o := newOperationsTest(t)
	startInventory(t, o.cluster, o.address, o.tokenFile, enginetest.StartRedis(t, "--requirepass", password, "--slowlog-log-slower-than", "0"), false)
	ask := func(params operations.Params) (result struct {
		Kind string
		Pod  *string
		Data map[string]any
	}) {
		id := o.create(t, operations.Request{Kind: engine.OperationDiagnostic, Params: params})
		require.NoError(t, json.Unmarshal(o.await(t, id, operations.StatusSucceeded).Result, &result))
		return result
	}
	result := ask(operations.Params{Diagnostic: engine.DiagnosticSlowlog, DiagnosticParams: engine.DiagnosticParams{Count: new(3)}})
	assert.Equal(t, "slowlog", result.Kind)
	require.NotNil(t, result.Pod)
	assert.Len(t, result.Data["entries"], 3)
	assert.NotContains(t, fmt.Sprint(result.Data), password)

	event := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Namespace: o.instance.Namespace, Name: "event"},
		InvolvedObject: corev1.ObjectReference{Namespace: o.instance.Namespace, Kind: "RedisInstance", Name: o.instance.Name, UID: o.instance.UID},
		Reason:         "Tested", Message: "with a \x00 that PostgreSQL does not like", LastTimestamp: metav1.Now(),
	}
	require.NoError(t, o.kube.Create(t.Context(), event))
	result = ask(operations.Params{Diagnostic: engine.DiagnosticEvents})
	assert.Nil(t, result.Pod)
	require.Len(t, result.Data["events"], 1)
	assert.Contains(t, fmt.Sprint(result.Data), "with a \ufffd that")

	id := o.create(t, operations.Request{Kind: engine.OperationDiagnostic, Params: operations.Params{
		Diagnostic: engine.DiagnosticConfig, DiagnosticParams: engine.DiagnosticParams{Pod: "somebody-elses-server-0"},
	}})
	assert.Equal(t, "invalid_argument", *o.await(t, id, operations.StatusFailed).ErrorCode)
}

// The password gets from the Secret to whoever has asked for it, and nowhere else.
func TestOperations_Reveal(t *testing.T) {
	o := newOperationsTest(t)
	startInventory(t, o.cluster, o.address, o.tokenFile, "", false)
	keys, err := sealing.NewKeyPair()
	require.NoError(t, err)
	id := o.create(t, operations.Request{Kind: engine.OperationRevealCredentials, Params: operations.Params{RecipientPublicKey: keys.PublicKey()}})
	operation := o.await(t, id, operations.StatusSucceeded)
	assert.NotContains(t, fmt.Sprintf("%s %s", operation.Result, operation.SealedResult), password)
	sealed, err := o.store.TakeSealedResult(t.Context(), id)
	require.NoError(t, err)
	revealed, err := keys.Open(sealed)
	require.NoError(t, err)
	assert.Equal(t, []string{"default", password}, []string{revealed.Username, revealed.Password.Reveal()})
}

func TestOperations_Rotate(t *testing.T) {
	o := newOperationsTest(t)
	credential := &v1alpha1.InstanceCredential{
		ObjectMeta: metav1.ObjectMeta{Namespace: o.instance.Namespace, Name: o.instance.Name},
		Spec:       v1alpha1.InstanceCredentialSpec{Engine: "redis", InstanceName: o.instance.Name},
	}
	require.NoError(t, o.kube.Create(t.Context(), credential))
	startInventory(t, o.cluster, o.address, o.tokenFile, "", false)
	o.create(t, operations.Request{Kind: engine.OperationDiagnostic, Params: operations.Params{Diagnostic: engine.DiagnosticEvents}})
	dbtest.Execute(t, o.store, `UPDATE instances SET managed = true`) // as if the Portal had created it
	id := o.create(t, operations.Request{Kind: engine.OperationRotateCredentials})
	// The test plays the part of the Controller.
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		require.NoError(c, o.kube.Get(t.Context(), client.ObjectKeyFromObject(credential), credential))
		require.NotEmpty(c, credential.Annotations[naming.AnnotationRotateRequestedAt])
	}, patience, 25*time.Millisecond)
	o.await(t, id, operations.StatusRunning)
	credential.Status = v1alpha1.InstanceCredentialStatus{
		PasswordVersion: 2, AcceptedVersion: 2, ObservedRotationRequest: credential.Annotations[naming.AnnotationRotateRequestedAt],
	}
	require.NoError(t, o.kube.Status().Update(t.Context(), credential))
	assert.JSONEq(t, `{"passwordVersion": 2, "finalizeAfter": null, "keyVaultSynced": false}`, string(o.await(t, id, operations.StatusSucceeded).Result))
}

// The Agent finishes a command while it is connected to another replica than the one that
// has sent it.
func TestOperations_SurviveTheReplacementOfAPortal(t *testing.T) {
	o := newOperationsTest(t)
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
	o := newOperationsTest(t)
	stopAgent := startInventory(t, o.cluster, o.address, o.tokenFile, "", false)
	id := o.create(t, operations.Request{Kind: engine.OperationRestart})
	o.await(t, id, operations.StatusRunning)
	stopAgent()
	o.await(t, id, operations.StatusRunning)
	startInventory(t, o.cluster, o.address, o.tokenFile, "", false)
	operation := o.await(t, id, operations.StatusFailed)
	assert.Equal(t, "agent_restarted", *operation.ErrorCode)
}
