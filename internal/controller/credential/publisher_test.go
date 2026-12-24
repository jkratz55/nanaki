package credential

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/controller/keyvault"
)

const vaultURL = "https://my-vault.vault.azure.net"

// fakeStore is a Key Vault in memory. Like the real one it ignores case.
type fakeStore struct {
	secrets map[string]keyvault.Secret
	calls   []string
	failure error // of every call, if set
}

func newFakeStore() *fakeStore {
	return &fakeStore{secrets: map[string]keyvault.Secret{}}
}

func (s *fakeStore) Set(_ context.Context, location keyvault.Location, content keyvault.Secret) (string, error) {
	s.calls = append(s.calls, "set "+location.SecretName)
	if s.failure != nil {
		return "", s.failure
	}
	s.secrets[strings.ToLower(location.String())] = content
	return fmt.Sprintf("version%d", len(s.calls)), nil
}

func (s *fakeStore) Delete(_ context.Context, location keyvault.Location, owner keyvault.Owner) error {
	s.calls = append(s.calls, "delete "+location.SecretName)
	if s.failure != nil {
		return s.failure
	}
	if s.secrets[strings.ToLower(location.String())].Owner == owner {
		delete(s.secrets, strings.ToLower(location.String()))
	}
	return nil
}

func (s *fakeStore) at(name string) (keyvault.Secret, bool) {
	found, ok := s.secrets[vaultURL+"/secrets/"+name]
	return found, ok
}

func (s *fakeStore) drainCalls() []string {
	calls := s.calls
	s.calls = nil
	return calls
}

// inVault makes a credential that publishes its password.
func inVault(name string, policy v1alpha1.DeletionPolicy) func(*v1alpha1.InstanceCredential) {
	return func(c *v1alpha1.InstanceCredential) {
		c.Spec.KeyVault = &v1alpha1.KeyVaultSpec{VaultURL: vaultURL, SecretName: name, DeletionPolicy: policy}
	}
}

func TestPublisher(t *testing.T) {
	f := newFixture(t)
	for name, test := range map[string]func(*testing.T, *fixture){
		"publishes once":                         testPublishesOnce,
		"publishes a rotated password when used": testPublishesRotation,
		"describes Dragonfly":                    testPublishesDragonfly,
		"moves":                                  testMoves,
		"takes a change of case for no move":     testChangeOfCase,
		"survives two that swap names":           testSwap,
		"stops publishing":                       testStopsPublishing,
		"explains failures and tries again":      testPublishFailure,
		"waits for a deleted secret":             testRestoring,
		"cleans up":                              testCleansUp,
		"keeps what it should":                   testRetains,
		"is not held up for ever":                testCleanUpFails,
		"does nothing when disabled":             testDisabled,
	} {
		f.store.failure = nil
		f.store.drainCalls()
		f.drainEvents()
		t.Run(name, func(t *testing.T) { test(t, f) })
	}
}

func testPublishesOnce(t *testing.T, f *fixture) {
	f.create(t, "publish", inVault("nanaki-publish", "Delete"))
	credential := f.reconcile(t, "publish")
	assertCondition(t, credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionTrue, "Synced")
	assertCondition(t, credential, v1alpha1.ConditionReady, metav1.ConditionTrue, "Ready")
	assert.Equal(t, []string{finalizer}, credential.Finalizers)
	assert.Equal(t, &v1alpha1.KeyVaultStatus{
		VaultURL: vaultURL, SecretName: "nanaki-publish", SyncedPasswordVersion: 1, SecretVersion: "version1",
		SyncedAt: credential.Status.KeyVault.SyncedAt,
	}, credential.Status.KeyVault)
	assert.True(t, f.clock.Now().Equal(credential.Status.KeyVault.SyncedAt.Time))

	content, _ := f.store.at("nanaki-publish")
	assert.Equal(t, string(f.secret(t, "publish").Data[v1alpha1.SecretKeyPassword]), content.Password.Reveal())
	assert.Equal(t, "publish-haproxy.default.svc.cluster.local", content.Host)
	assert.Equal(t, 6379, content.Port)
	assert.EqualValues(t, 1, content.Version)
	assert.Equal(t, keyvault.Owner{Cluster: "test", Namespace: "default", Engine: "redis", Instance: "publish"}, content.Owner)

	again := f.reconcile(t, "publish")
	assert.Equal(t, credential.ResourceVersion, again.ResourceVersion, "nothing to do")
	assert.Equal(t, []string{"set nanaki-publish"}, f.store.drainCalls(), "each write adds a version")
}

func testPublishesRotation(t *testing.T, f *fixture) {
	for engine, r := range map[string]*rotation{
		"redis":     f.runRedis(t, "turning"),
		"dragonfly": f.runDragonfly(t, "turning-fly", "Ready"),
	} {
		f.change(t, r.name, inVault("nanaki-turning", "Delete"))
		first, _ := f.store.at("nanaki-turning")
		f.store.drainCalls()

		r.server(0).isDown = true
		r.request(t, "one")
		credential := f.reconcile(t, r.name)
		assertCondition(t, credential, v1alpha1.ConditionApplied, metav1.ConditionFalse, "PartiallyApplied")
		assert.Empty(t, f.store.drainCalls(), "%s: not every server accepts the new password", engine)

		r.server(0).isDown = false
		credential = f.reconcile(t, r.name)
		second, _ := f.store.at("nanaki-turning")
		assert.Equal(t, []string{"set nanaki-turning"}, f.store.drainCalls(), engine)
		assert.EqualValues(t, 2, second.Version)
		assert.False(t, first.Password.Equal(second.Password))
		assert.Equal(t, r.password(t, v1alpha1.SecretKeyPassword), second.Password.Reveal())
		assertCondition(t, credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionTrue, "Synced")
	}
}

func testPublishesDragonfly(t *testing.T, f *fixture) {
	f.create(t, "fly", inVault("nanaki-fly", "Delete"), func(c *v1alpha1.InstanceCredential) { c.Spec.Engine = "dragonfly" })
	f.reconcile(t, "fly")
	content, _ := f.store.at("nanaki-fly")
	assert.Equal(t, "fly.default.svc.cluster.local", content.Host)
}

func testMoves(t *testing.T, f *fixture) {
	f.create(t, "moving", inVault("old-place", "Delete"))
	f.reconcile(t, "moving")
	credential := f.change(t, "moving", inVault("new-place", "Delete"))
	assert.Equal(t, []string{"set old-place", "set new-place", "delete old-place"}, f.store.drainCalls())
	assert.Equal(t, "new-place", credential.Status.KeyVault.SecretName)

	f.change(t, "moving", inVault("third-place", "Retain"))
	_, isKept := f.store.at("new-place")
	assert.True(t, isKept)
}

func testChangeOfCase(t *testing.T, f *fixture) {
	f.create(t, "case", inVault("nanaki-case", "Delete"))
	f.reconcile(t, "case")
	credential := f.change(t, "case", func(c *v1alpha1.InstanceCredential) {
		c.Spec.KeyVault.SecretName, c.Spec.KeyVault.VaultURL = "Nanaki-Case", vaultURL+"/"
	})
	assert.Equal(t, []string{"set nanaki-case"}, f.store.drainCalls())
	assertCondition(t, credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionTrue, "Synced")
}

func testSwap(t *testing.T, f *fixture) {
	for _, name := range []string{"left", "right"} {
		f.create(t, name, inVault("secret-"+name, "Delete"))
		f.reconcile(t, name)
	}
	f.change(t, "left", inVault("secret-right", "Delete"))
	f.change(t, "right", inVault("secret-left", "Delete"))
	left, _ := f.store.at("secret-right")
	right, _ := f.store.at("secret-left")
	assert.Equal(t, "left", left.Instance, "must not be deleted as the old secret of the other")
	assert.Equal(t, "right", right.Instance)
}

func testStopsPublishing(t *testing.T, f *fixture) {
	for policy, wantKept := range map[v1alpha1.DeletionPolicy]bool{"Delete": false, "Retain": true} {
		name := "stopping-" + strings.ToLower(string(policy))
		f.create(t, name, inVault(name, policy))
		f.reconcile(t, name)
		credential := f.change(t, name, func(c *v1alpha1.InstanceCredential) { c.Spec.KeyVault = nil })
		_, isKept := f.store.at(name)
		assert.Equal(t, wantKept, isKept)
		assert.Nil(t, credential.Status.KeyVault)
		assert.Empty(t, credential.Finalizers)
		assertCondition(t, credential, v1alpha1.ConditionReady, metav1.ConditionTrue, "Ready")
	}
}

func testPublishFailure(t *testing.T, f *fixture) {
	f.store.failure = &keyvault.Failure{Reason: keyvault.ReasonForbidden, Message: "no role"}
	f.create(t, "failing", inVault("nanaki-failing", "Delete"))
	credential := f.reconcile(t, "failing")
	assertCondition(t, credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionFalse, "Forbidden")
	assertCondition(t, credential, v1alpha1.ConditionReady, metav1.ConditionFalse, "Forbidden")
	assertCondition(t, credential, v1alpha1.ConditionSecretReady, metav1.ConditionTrue, "Available")
	assert.Equal(t, []string{"Warning KeyVaultSyncFailed no role"}, f.drainEvents())

	result, err := f.reconciler.Reconcile(t.Context(), ctrl.Request{NamespacedName: nameOf(credential)})
	require.NoError(t, err)
	assert.Equal(t, 5*time.Second, result.RequeueAfter)
	assert.Len(t, f.store.drainCalls(), 1, "too early for another attempt")

	f.clock.Advance(5 * time.Second)
	f.store.failure = errors.New("something else")
	assertCondition(t, f.reconcile(t, "failing"), v1alpha1.ConditionKeyVaultSynced, metav1.ConditionFalse, "RequestFailed")
	assert.Empty(t, f.drainEvents(), "reported once")

	f.store.failure = nil
	credential = f.change(t, "failing", func(c *v1alpha1.InstanceCredential) { c.Spec.KeyVault.SecretName = "corrected" })
	assertCondition(t, credential, v1alpha1.ConditionReady, metav1.ConditionTrue, "Ready")
}

func testRestoring(t *testing.T, f *fixture) {
	f.store.failure = &keyvault.Failure{Reason: keyvault.ReasonRestoring, Message: "wait"}
	f.create(t, "reborn", inVault("nanaki-reborn", "Delete"))
	assertCondition(t, f.reconcile(t, "reborn"), v1alpha1.ConditionKeyVaultSynced, metav1.ConditionFalse, "RestoringDeletedSecret")
	assert.Empty(t, f.drainEvents(), "nothing is wrong")
	f.store.failure = nil
	f.clock.Advance(5 * time.Second)
	assertCondition(t, f.reconcile(t, "reborn"), v1alpha1.ConditionKeyVaultSynced, metav1.ConditionTrue, "Synced")
}

func testCleansUp(t *testing.T, f *fixture) {
	f.create(t, "leaving", inVault("nanaki-leaving", "Delete"))
	credential := f.reconcile(t, "leaving")
	credential.Status.KeyVault = nil // The Controller was stopped before it could save this.
	require.NoError(t, f.kube.Status().Update(t.Context(), credential))
	_, isGone := f.remove(t, "leaving")
	assert.True(t, isGone)
	_, isKept := f.store.at("nanaki-leaving")
	assert.False(t, isKept)

	f.create(t, "moved", inVault("before", "Delete"))
	f.reconcile(t, "moved")
	f.store.failure = errors.New("outage")
	f.change(t, "moved", inVault("after", "Delete"))
	f.store.failure = nil
	_, isGone = f.remove(t, "moved")
	assert.True(t, isGone)
	_, isKept = f.store.at("before")
	assert.False(t, isKept, "the secret at the old place as well")
}

func testRetains(t *testing.T, f *fixture) {
	f.create(t, "retained", inVault("nanaki-retained", "Delete"))
	f.reconcile(t, "retained")
	assert.Empty(t, f.change(t, "retained", inVault("nanaki-retained", "Retain")).Finalizers)
	_, isGone := f.remove(t, "retained")
	assert.True(t, isGone)
	_, isKept := f.store.at("nanaki-retained")
	assert.True(t, isKept)
}

func testCleanUpFails(t *testing.T, f *fixture) {
	f.create(t, "stuck", inVault("nanaki-stuck", "Delete"))
	f.reconcile(t, "stuck")
	f.clock.Set(time.Now().Truncate(time.Second)) // The API server sets the deletion timestamp.
	f.store.failure = &keyvault.Failure{Reason: keyvault.ReasonRequestFailed, Message: "outage"}
	retryAfter, isGone := f.remove(t, "stuck")
	require.False(t, isGone)
	credential := &v1alpha1.InstanceCredential{}
	require.NoError(t, f.kube.Get(t.Context(), client.ObjectKey{Namespace: "default", Name: "stuck"}, credential))
	assertCondition(t, credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionFalse, "RequestFailed")

	started := f.clock.Now()
	for !isGone {
		require.Positive(t, retryAfter)
		f.clock.Advance(retryAfter)
		retryAfter, isGone = f.remove(t, "stuck")
	}
	assert.InDelta(t, cleanUpTimeout.Seconds(), f.clock.Now().Sub(started).Seconds(), 5)
	events := f.drainEvents()
	require.Len(t, events, 2)
	assert.Equal(t, "Warning KeyVaultSyncFailed outage", events[0])
	assert.Equal(t, "Warning KeyVaultCleanupSkipped delete "+vaultURL+"/secrets/nanaki-stuck by hand: outage", events[1])
}

func testDisabled(t *testing.T, f *fixture) {
	f.create(t, "before-disabled", inVault("nanaki-before", "Delete"))
	f.reconcile(t, "before-disabled")
	f.store.drainCalls()
	f.reconciler.publisher.isEnabled = false
	t.Cleanup(func() { f.reconciler.publisher.isEnabled = true })

	f.create(t, "disabled", inVault("nanaki-disabled", "Delete"))
	credential := f.reconcile(t, "disabled")
	assertCondition(t, credential, v1alpha1.ConditionKeyVaultSynced, metav1.ConditionFalse, "Disabled")
	assert.Empty(t, credential.Finalizers)
	_, isGone := f.remove(t, "before-disabled")
	assert.True(t, isGone)
	assert.Empty(t, f.store.calls)
	assert.Contains(t, f.drainEvents()[0], "Warning KeyVaultCleanupSkipped publishing to Key Vault is disabled")

	f.reconciler.publisher.isEnabled = true
	assertCondition(t, f.reconcile(t, "disabled"), v1alpha1.ConditionKeyVaultSynced, metav1.ConditionTrue, "Synced")
}
