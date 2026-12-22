package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/portal/gitops/gitrepo"
	"github.com/jkratz55/nanaki/internal/portal/gitops/localprovider"
	"github.com/jkratz55/nanaki/internal/portal/instances"
	"github.com/jkratz55/nanaki/internal/testutil/gittest"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

// landscape is a Portal with a fleet repository, and a cluster with an Agent. The test
// takes the parts of Argo CD, of the operators and of the people.
type landscape struct {
	dbtest.Catalog
	*instances.Provisioner
	store  *db.Store
	kube   client.Client
	remote *gittest.Repository
	host   http.Handler // what stands for the web pages of the Git host
	member audit.Source
	admin  audit.Source
}

func newLandscape(t *testing.T) landscape {
	t.Helper()
	store, logger := dbtest.NewStore(t), zaptest.NewLogger(t)
	catalog := dbtest.NewCatalog(t, store)
	dbtest.Execute(t, store, `UPDATE clusters SET name = $1`, clusterName)
	restConfig := kubetest.StartServer(t, "api/crds", "test/fixtures/crds/dragonflies.dragonflydb.io.yaml")
	kube := kubetest.NewClient(t, restConfig, scheme.Scheme)
	for _, namespace := range []string{"redis", "dragonfly"} {
		require.NoError(t, kube.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}))
	}

	remote := gittest.NewRepository(t, map[string]string{"README.md": "The fleet"})
	pulls, err := localprovider.NewPullRequests(t.Context(), remote.Path, "", "https://git.example.com/pulls")
	require.NoError(t, err)
	repo := gitrepo.New(gitrepo.Options{
		URL: remote.Path, WorkDir: t.TempDir(), Author: gitrepo.Author{Name: "Nanaki", Email: "nanaki@example.com"},
	}, clock.System{}, logger)
	worker := gitops.NewWorker(gitops.WorkerSettings{
		ReplicaID: "portal", BasePath: "clusters", PortalURL: "https://nanaki.example.com", PollInterval: 100 * time.Millisecond,
	}, store, repo, pulls, authz.NewPolicy(false), clock.System{}, prometheus.NewRegistry(), logger)
	start(t, func(ctx context.Context) {
		for ctx.Err() == nil {
			err := worker.Run(ctx)
			assert.True(t, err == nil || ctx.Err() != nil, "%v", err)
			select {
			case <-ctx.Done():
			case <-time.After(50 * time.Millisecond):
			}
		}
	})

	tokenFile := filepath.Join(t.TempDir(), "token")
	createToken(t, store, catalog.ClusterID, tokenFile)
	address, _ := startPortal(t, store, "portal", "127.0.0.1:0")
	startInventory(t, restConfig, address, tokenFile, "", true)
	return landscape{
		Catalog: catalog, Provisioner: instances.NewProvisioner(config.DragonflyConfig{}), store: store, kube: kube, remote: remote,
		host:   localprovider.Handler(pulls),
		member: audit.Source{Actor: audit.Actor{UserID: catalog.MemberID, Email: "dev@example.com"}},
		admin:  audit.Source{Actor: audit.Actor{UserID: catalog.AdminID, Email: "admin@example.com"}},
	}
}

func (l landscape) submit(t *testing.T, request func(tx *db.Tx) (instances.Submission, error)) instances.Submission {
	t.Helper()
	submission, err := db.InTx(t.Context(), l.store, request)
	require.NoError(t, err)
	return submission
}

// await waits until a change request has a status.
func (l landscape) await(t *testing.T, submission instances.Submission, status gitops.Status) dbgen.GetChangeRequestRow {
	t.Helper()
	var row dbgen.GetChangeRequestRow
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var err error
		row, err = l.store.GetChangeRequest(t.Context(), submission.ChangeID)
		assert.NoError(c, err)
		assert.Equal(c, string(status), row.ChangeRequest.Status, "error: %v", row.ChangeRequest.Error)
	}, patience, patience/200)
	return row
}

func (l landscape) awaitStatus(t *testing.T, submission instances.Submission, status string) {
	t.Helper()
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		row, err := l.store.GetInstance(t.Context(), submission.InstanceID)
		assert.NoError(c, err)
		assert.Equal(c, status, row.Instance.Status)
	}, patience, patience/200)
}

// deploy applies the file of an instance, as Argo CD would. It returns the last object,
// which is the instance itself.
func (l landscape) deploy(t *testing.T, file string) *unstructured.Unstructured {
	t.Helper()
	var object *unstructured.Unstructured
	for document := range strings.SplitSeq(l.remote.Git("show", "main:"+file), "\n---\n") {
		object = &unstructured.Unstructured{}
		require.NoError(t, yaml.Unmarshal([]byte(document), &object.Object))
		require.NoError(t, l.kube.Patch(t.Context(), object, client.Apply, client.FieldOwner("argocd"), client.ForceOwnership)) //nolint:staticcheck // As Argo CD does.
	}
	return object
}

// finish reports what the operator would once everything runs.
func (l landscape) finish(t *testing.T, object *unstructured.Unstructured, status map[string]any) {
	t.Helper()
	object.Object["status"] = status
	require.NoError(t, l.kube.Status().Update(t.Context(), object))
}

func TestProvisioning(t *testing.T) {
	l := newLandscape(t)
	for _, tt := range []struct {
		request instances.NewInstance
		file    string
		status  func(generation int64) map[string]any
		want    string
	}{
		{
			request: instances.NewInstance{Engine: instancespec.EngineRedis, Name: "orders-cache", Version: instancespectest.RedisVersion, MemoryMb: 4096, Replicas: 3},
			file:    "redis/orders-cache.yaml", want: "ready",
			status: func(generation int64) map[string]any {
				return map[string]any{"phase": "Ready", "observedGeneration": generation, "readyReplicas": int64(3)}
			},
		},
		{
			request: instances.NewInstance{
				Engine: instancespec.EngineDragonfly, Name: "sessions", Version: instancespectest.DragonflyVersion, MemoryMb: 4096, Replicas: 2,
				Dragonfly: &instances.NewDragonfly{Shards: 2},
			},
			// Without pods, a Dragonfly is not ready, whatever its operator says.
			file: "dragonfly/sessions.yaml", want: "provisioning",
			status: func(int64) map[string]any { return map[string]any{"phase": "resources-created"} },
		},
	} {
		tt.request.EnvironmentID, tt.request.TeamID, tt.request.CostCenterID = l.EnvironmentID, l.TeamID, l.CostCenterID
		created := l.submit(t, func(tx *db.Tx) (instances.Submission, error) { return l.Create(t.Context(), tx, l.member, tt.request) })
		l.await(t, created, gitops.StatusMerged)
		object := l.deploy(t, "clusters/"+clusterName+"/"+tt.file)
		l.finish(t, object, tt.status(object.GetGeneration()))
		l.await(t, created, gitops.StatusApplied)
		l.awaitStatus(t, created, tt.want)
	}
}

func TestProvisioning_WithApproval(t *testing.T) {
	l := newLandscape(t)
	dbtest.Execute(t, l.store, `UPDATE environments SET settings = jsonb_set(settings, '{mergePolicy}', '"approval"')`)
	created := l.submit(t, func(tx *db.Tx) (instances.Submission, error) {
		return l.Create(t.Context(), tx, l.member, instances.NewInstance{
			Engine: instancespec.EngineRedis, Name: "orders-cache", Version: instancespectest.RedisVersion, MemoryMb: 4096, Replicas: 3,
			EnvironmentID: l.EnvironmentID, TeamID: l.TeamID, CostCenterID: l.CostCenterID,
		})
	})
	file := "clusters/" + clusterName + "/redis/orders-cache.yaml"

	// An administrator approves in Nanaki.
	waiting := l.await(t, created, gitops.StatusAwaitingApproval)
	decision := gitops.Decision{Change: waiting.ChangeRequest, Instance: waiting.Instance}
	require.NoError(t, l.store.WithTx(t.Context(), func(tx *db.Tx) error { return decision.Approve(t.Context(), tx, l.admin) }))
	l.await(t, created, gitops.StatusMerged)
	object := l.deploy(t, file)
	l.finish(t, object, map[string]any{"phase": "Ready", "observedGeneration": object.GetGeneration(), "readyReplicas": int64(3)})
	l.await(t, created, gitops.StatusApplied)
	l.awaitStatus(t, created, "ready")

	// The next change is approved on the Git host: by its author, which does not count, and
	// then by an administrator.
	removed := l.submit(t, func(tx *db.Tx) (instances.Submission, error) {
		return l.Delete(t.Context(), tx, l.member, created.InstanceID, "orders-cache", "")
	})
	pull := *l.await(t, removed, gitops.StatusAwaitingApproval).ChangeRequest.PRID
	approve := func(user string) {
		response := httptest.NewRecorder()
		target := fmt.Sprintf("/dev/pull-requests/%d/approve?user=%s", pull, user)
		l.host.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, nil))
		require.Equal(t, http.StatusNoContent, response.Code)
	}
	approve("dev@example.com")
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		row := l.await(t, removed, gitops.StatusAwaitingApproval)
		require.NotNil(c, row.ChangeRequest.MergeBlockedReason)
		assert.Contains(c, *row.ChangeRequest.MergeBlockedReason, "dev@example.com")
	}, patience, patience/200)
	approve("admin@example.com")
	l.await(t, removed, gitops.StatusMerged)
	assert.NotContains(t, strings.Fields(l.remote.Git("ls-tree", "-r", "--name-only", "main")), file)
	require.NoError(t, l.kube.Delete(t.Context(), object))
	l.await(t, removed, gitops.StatusApplied)
	l.awaitStatus(t, created, "deleted")
}
