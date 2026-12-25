package gitops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/manifest"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

var errUnavailable = errors.New("the Git host does not answer")

const redisFile = "clusters/kind/redis/orders-cache.yaml"

// fakeHost is a Git host in memory. It is a Repo and PullRequests at once.
type fakeHost struct {
	commits  map[string]map[string]string // files by commit
	head     string
	branches map[string]string
	pulls    map[int64]*PullRequest
	sources  map[int64]string // the branch of each pull request
	opened   []OpenRequest
	comments []string
	messages []string // of merges

	conflicted bool
	vetoes     []string
	broken     map[string]error  // by the name of the method
	before     map[string]func() // called by the method, once
}

func newFakeHost() *fakeHost {
	return &fakeHost{
		commits: map[string]map[string]string{"c0": {}}, head: "c0", branches: map[string]string{}, pulls: map[int64]*PullRequest{},
		sources: map[int64]string{}, broken: map[string]error{}, before: map[string]func(){},
	}
}

func (h *fakeHost) enter(method string) error {
	if hook := h.before[method]; hook != nil {
		delete(h.before, method)
		hook()
	}
	return h.broken[method]
}

// commit adds a commit on top of a base, in which an empty content deletes a file.
func (h *fakeHost) commit(base string, files map[string]string) string {
	id := fmt.Sprintf("c%d", len(h.commits))
	h.commits[id] = maps.Clone(h.commits[base])
	for path, content := range files {
		if content == "" {
			delete(h.commits[id], path)
			continue
		}
		h.commits[id][path] = content
	}
	return id
}

// push commits to the target branch, as people do.
func (h *fakeHost) push(files map[string]string) { h.head = h.commit(h.head, files) }

func (h *fakeHost) file(path string) string { return h.commits[h.head][path] }

func (h *fakeHost) Sync(context.Context) (string, error) { return h.head, h.enter("Sync") }

func (h *fakeHost) ReadFile(_ context.Context, commit, path string) ([]byte, bool, error) {
	content, found := h.commits[commit][path]
	return []byte(content), found, nil
}

func (h *fakeHost) ListFiles(_ context.Context, commit, dir string) (paths []string, err error) {
	for path := range h.commits[commit] {
		if strings.HasPrefix(path, dir+"/") {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths, h.enter("ListFiles")
}

func (h *fakeHost) ChangedFiles(_ context.Context, from, to, dir string) (changes []FileChange, err error) {
	before, after := h.commits[from], h.commits[to]
	if before == nil {
		return nil, ErrUnknownCommit
	}
	for path, content := range after {
		if before[path] != content && strings.HasPrefix(path, dir+"/") {
			changes = append(changes, FileChange{Path: path})
		}
	}
	for path := range before {
		if _, found := after[path]; !found && strings.HasPrefix(path, dir+"/") {
			changes = append(changes, FileChange{Path: path, Deleted: true})
		}
	}
	return changes, h.enter("ChangedFiles")
}

func (h *fakeHost) PushBranch(_ context.Context, request PushRequest) (string, error) {
	if err := h.enter("PushBranch"); err != nil {
		return "", err
	}
	if h.branches[request.Branch] != "" {
		return "", errors.New("the branch exists")
	}
	files := map[string]string{}
	for _, edit := range request.Edits {
		files[edit.Path] = string(edit.Content)
	}
	h.branches[request.Branch] = h.commit(request.Base, files)
	return h.branches[request.Branch], nil
}

func (h *fakeHost) RemoteBranchHead(_ context.Context, branch string) (string, bool, error) {
	return h.branches[branch], h.branches[branch] != "", nil
}

func (h *fakeHost) DeleteRemoteBranch(_ context.Context, branch string) error {
	if err := h.enter("DeleteRemoteBranch"); err != nil {
		return err
	}
	delete(h.branches, branch)
	return nil
}

func (h *fakeHost) Open(_ context.Context, request OpenRequest) (PullRequest, error) {
	id := int64(len(h.pulls) + 1)
	h.pulls[id] = &PullRequest{ID: id, State: PullRequestOpen, URL: fmt.Sprint("https://git.example.com/", id), Head: h.branches[request.Branch]}
	h.sources[id], h.opened = request.Branch, append(h.opened, request)
	return *h.pulls[id], h.enter("Open")
}

func (h *fakeHost) Get(_ context.Context, id int64) (PullRequest, error) {
	if err := h.enter("Get"); err != nil {
		return PullRequest{}, err
	}
	if h.pulls[id] == nil {
		return PullRequest{}, ErrUnknownPullRequest
	}
	return *h.pulls[id], nil
}

func (h *fakeHost) FindOpenByBranch(_ context.Context, branch string) (*PullRequest, error) {
	for id, pull := range h.pulls {
		if h.sources[id] == branch && pull.State == PullRequestOpen {
			return new(*pull), nil
		}
	}
	return nil, nil
}

func (h *fakeHost) Mergeability(context.Context, int64) (Mergeability, error) {
	return Mergeability{Mergeable: !h.conflicted && h.vetoes == nil, Conflicted: h.conflicted, Vetoes: h.vetoes}, h.enter("Mergeability")
}

func (h *fakeHost) Merge(_ context.Context, id int64, version int, message string) (PullRequest, error) {
	if err := h.enter("Merge"); err != nil {
		return PullRequest{}, err
	}
	if h.pulls[id].Version != version {
		return PullRequest{}, ErrOutOfDate
	}
	h.messages = append(h.messages, message)
	return h.merge(id), nil
}

// merge does not object to anything, like people who may do as they like.
func (h *fakeHost) merge(id int64) PullRequest {
	pull := h.pulls[id]
	h.head, pull.State, pull.MergeCommit = pull.Head, PullRequestMerged, pull.Head
	return *pull
}

func (h *fakeHost) Decline(_ context.Context, id int64, _ int, comment string) error {
	if err := h.enter("Decline"); err != nil {
		return err
	}
	h.pulls[id].State, h.comments = PullRequestDeclined, append(h.comments, comment)
	return nil
}

func (h *fakeHost) Comment(_ context.Context, _ int64, text string) error {
	h.comments = append(h.comments, text)
	return h.enter("Comment")
}

// fixture is a Worker with a Git host, and people who request changes.
type fixture struct {
	*Worker
	dbtest.Catalog
	host        *fakeHost
	provisioner *instances.Provisioner
	indexer     *Indexer
	member      audit.Source
	admin       audit.Source
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	store, host := dbtest.NewStore(t), newFakeHost()
	catalog := dbtest.NewCatalog(t, store)
	settings := WorkerSettings{
		ReplicaID: "replica-1", BasePath: "clusters", PortalURL: "https://nanaki.example.com", Reviewers: []string{"alice"},
		PollInterval: time.Minute,
	}
	return &fixture{
		Worker: NewWorker(settings, store, host, host, authz.NewPolicy(false), clock.System{}, prometheus.NewRegistry(), zaptest.NewLogger(t)),
		host:   host, Catalog: catalog, provisioner: instances.NewProvisioner(config.DragonflyConfig{}),
		indexer: NewIndexer(settings.BasePath, store, host, prometheus.NewRegistry(), zaptest.NewLogger(t)),
		member:  audit.Source{Actor: audit.Actor{UserID: catalog.MemberID, Email: "dev@example.com"}},
		admin:   audit.Source{Actor: audit.Actor{UserID: catalog.AdminID, Email: "admin@example.com"}},
	}
}

// requireApproval makes changes of the environment need approval from now on.
func (f *fixture) requireApproval(t *testing.T) {
	t.Helper()
	dbtest.Execute(t, f.store, `UPDATE environments SET settings = jsonb_set(settings, '{mergePolicy}', '"approval"')`)
}

func (f *fixture) submit(t *testing.T, request func(tx *db.Tx) (instances.Submission, error)) instances.Submission {
	t.Helper()
	submission, err := db.InTx(t.Context(), f.store, request)
	require.NoError(t, err)
	return submission
}

func (f *fixture) create(t *testing.T) instances.Submission {
	t.Helper()
	return f.submit(t, func(tx *db.Tx) (instances.Submission, error) {
		return f.provisioner.Create(t.Context(), tx, f.member, instances.NewInstance{
			Engine: instancespec.EngineRedis, Name: "orders-cache", EnvironmentID: f.EnvironmentID, TeamID: f.TeamID,
			CostCenterID: f.CostCenterID, Version: instancespectest.RedisVersion, MemoryMb: 4096, Replicas: 3,
		})
	})
}

// resize requests twice the memory.
func (f *fixture) resize(t *testing.T, id string) instances.Submission {
	t.Helper()
	row := f.instance(t, id)
	etag, err := instances.ETag(*row.DesiredSpec)
	require.NoError(t, err)
	return f.submit(t, func(tx *db.Tx) (instances.Submission, error) {
		return f.provisioner.Update(t.Context(), tx, f.member, row, etag, instances.Change{MemoryMb: new(8192)})
	})
}

func (f *fixture) delete(t *testing.T, id string) instances.Submission {
	t.Helper()
	return f.submit(t, func(tx *db.Tx) (instances.Submission, error) {
		return f.provisioner.Delete(t.Context(), tx, f.member, id, "orders-cache", "")
	})
}

// provision creates an instance and lets it arrive in the cluster.
func (f *fixture) provision(t *testing.T) string {
	t.Helper()
	submission := f.create(t)
	f.run(t)
	f.arrive(t, submission)
	f.run(t)
	require.Equal(t, "applied", f.change(t, submission).Status)
	return submission.InstanceID
}

// arrive pretends that an Agent has seen the change in the cluster.
func (f *fixture) arrive(t *testing.T, submission instances.Submission) {
	t.Helper()
	dbtest.Execute(t, f.store, `UPDATE instances SET observed_change_id = $2, observed_at = now(), observed = $3 WHERE id = $1`,
		submission.InstanceID, submission.ChangeID, `{"phase": "PHASE_READY", "generation": "2", "observedGeneration": "2"}`)
}

// run lets the worker look at everything, whether it is due or not.
func (f *fixture) run(t *testing.T) {
	t.Helper()
	dbtest.Execute(t, f.store, `UPDATE change_requests SET next_attempt_at = now()`)
	require.NoError(t, f.Run(t.Context()))
}

func (f *fixture) change(t *testing.T, submission instances.Submission) dbgen.ChangeRequest {
	t.Helper()
	row, err := f.store.GetChangeRequest(t.Context(), submission.ChangeID)
	require.NoError(t, err)
	return row.ChangeRequest
}

func (f *fixture) instance(t *testing.T, id string) dbgen.Instance {
	t.Helper()
	row, err := f.store.GetInstance(t.Context(), id)
	require.NoError(t, err)
	return row.Instance
}

// audited returns the actions of the worker in the audit log, the oldest first.
func (f *fixture) audited(t *testing.T) (actions []string) {
	t.Helper()
	connection, err := f.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(context.WithoutCancel(t.Context())) }()
	err = connection.QueryRow(t.Context(),
		`SELECT coalesce(array_agg(action || CASE outcome WHEN 'success' THEN '' ELSE ' (' || outcome || ')' END ORDER BY id), '{}') FROM audit_log WHERE actor_email = 'system'`).Scan(&actions)
	require.NoError(t, err)
	return actions
}

// auditedTeam returns the team of the last audit entry about an action.
func (f *fixture) auditedTeam(t *testing.T, action string) (id string) {
	t.Helper()
	connection, err := f.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(context.WithoutCancel(t.Context())) }()
	err = connection.QueryRow(t.Context(),
		`SELECT coalesce(team_id::text, '') FROM audit_log WHERE action = $1 ORDER BY id DESC LIMIT 1`, action).Scan(&id)
	require.NoError(t, err)
	return id
}

// index lets the indexer look at the fleet repository.
func (f *fixture) index(t *testing.T) {
	t.Helper()
	require.NoError(t, f.indexer.Run(t.Context()))
}

// reindex makes the indexer read every file.
func (f *fixture) reindex(t *testing.T) {
	t.Helper()
	require.NoError(t, f.store.ForgetIndexedCommit(t.Context()))
	f.index(t)
}

// render returns the file of an instance as people make it who know what they do: the
// settings and the manifest fit together.
func (f *fixture) render(t *testing.T, spec instancespec.InstanceSpec, meta manifest.RenderMeta) string {
	t.Helper()
	environment, err := f.store.GetEnvironment(t.Context(), f.EnvironmentID)
	require.NoError(t, err)
	inputs, err := currentInputs(t.Context(), f.store.Queries, environment, spec)
	require.NoError(t, err)
	content, err := manifest.Render(spec, inputs.Settings, inputs.Version, meta)
	require.NoError(t, err)
	return string(content)
}

// edited returns the file of the Redis instance with other settings. The rest stays as it
// is, and so do the ID of the last change request and the checksum, which people leave alone.
func (f *fixture) edited(t *testing.T, change func(spec *instancespec.InstanceSpec)) string {
	t.Helper()
	parsed, err := manifest.Parse([]byte(f.host.file(redisFile)))
	require.NoError(t, err)
	change(parsed.Spec)
	before := strings.SplitAfterN(f.host.file(redisFile), "\n", 3)
	after := strings.SplitAfterN(f.render(t, *parsed.Spec, parsed.Meta()), "\n", 3)
	return before[0] + before[1] + after[2]
}

// writtenByAnotherRelease returns a file as a release would have written it that adds another label.
func (f *fixture) writtenByAnotherRelease(t *testing.T, file string) string {
	t.Helper()
	lines := strings.SplitAfterN(file, "\n", 3)
	objects := strings.Replace(lines[2], "  labels:\n", "  labels:\n    another: release\n", 1)
	require.NotEqual(t, lines[2], objects)
	sum := sha256.Sum256([]byte(objects))
	return lines[0] + "# Checksum: sha256:" + hex.EncodeToString(sum[:]) + "\n" + objects
}

// foundInGit returns the change requests that the indexer has made, the oldest first.
func (f *fixture) foundInGit(t *testing.T) (changes []dbgen.ChangeRequest) {
	t.Helper()
	rows, err := f.store.ListChangeRequests(t.Context(), dbgen.ListChangeRequestsParams{Everything: true, OldestFirst: true, MaxRows: 100})
	require.NoError(t, err)
	for _, row := range rows {
		if row.ChangeRequest.Source == "git" {
			changes = append(changes, row.ChangeRequest)
		}
	}
	return changes
}

func (f *fixture) state(t *testing.T) dbgen.GitState {
	t.Helper()
	state, err := f.store.GetGitState(t.Context())
	require.NoError(t, err)
	return state
}

// warnings returns the unresolved ones by path.
func (f *fixture) warnings(t *testing.T) map[string]string {
	t.Helper()
	rows, err := f.store.ListIndexerWarnings(t.Context())
	require.NoError(t, err)
	found := map[string]string{}
	for _, row := range rows {
		require.Empty(t, found[row.Path], "there is one warning for each file")
		found[row.Path] = row.Message
	}
	return found
}

// report pretends that an Agent has seen a resource with the ID of an instance.
func (f *fixture) report(t *testing.T, id, uid string) {
	t.Helper()
	message := &agentpb.Instance{
		Ref: &agentpb.InstanceRef{
			Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, Namespace: "redis", Name: "orders-cache", Uid: uid,
		},
		Phase: agentpb.Phase_PHASE_READY, Annotations: map[string]string{naming.AnnotationInstanceID: id},
	}
	require.NoError(t, f.store.WithTx(t.Context(), func(tx *db.Tx) error {
		return instances.NewRecorder(f.ClusterID, zaptest.NewLogger(t)).Update(t.Context(), tx, message)
	}))
}

// deploy pretends that an Agent has seen a file in the cluster.
func (f *fixture) deploy(t *testing.T, id, file string) {
	t.Helper()
	parsed, err := manifest.Parse([]byte(file))
	require.NoError(t, err)
	spec, err := instancespec.CanonicalJSON(*parsed.Spec)
	require.NoError(t, err)
	dbtest.Execute(t, f.store, `UPDATE instances SET observed_change_id = $2, observed_at = now(), observed = jsonb_build_object(
		'phase', 'PHASE_READY', 'generation', '3', 'observedGeneration', '3', 'annotations', jsonb_build_object($3::text, $4::text)) WHERE id = $1`,
		id, parsed.ChangeID, naming.AnnotationSpec, string(spec))
}

func TestWorker_Run_FromRequestToDeletion(t *testing.T) {
	f := newFixture(t)
	created := f.create(t)
	require.NoError(t, f.Run(t.Context()))
	change, row := f.change(t, created), f.instance(t, created.InstanceID)
	assert.Equal(t, "merged", change.Status)
	assert.Equal(t, []any{"provisioning", true, redisFile, f.host.head}, []any{row.Status, row.GitPresent, *row.GitPath, *row.GitCommit})
	assert.Contains(t, f.host.file(redisFile), created.ChangeID)
	assert.Contains(t, f.host.file("clusters/kind/redis/_nanaki.yaml"), "engine: redis")
	assert.Empty(t, f.host.branches)
	f.arrive(t, created)
	f.run(t)
	assert.Equal(t, "applied", f.change(t, created).Status)
	assert.NotNil(t, f.change(t, created).ClosedAt)

	resized := f.resize(t, created.InstanceID)
	f.run(t)
	assert.Equal(t, 8192, f.instance(t, created.InstanceID).DesiredSpec.MemoryMb)
	deleted := f.delete(t, created.InstanceID)
	f.run(t)
	assert.Empty(t, f.host.file(redisFile))
	assert.NotEmpty(t, f.host.file("clusters/kind/redis/_nanaki.yaml"))
	assert.Equal(t, []string{"merged", "merged", "deleting"},
		[]string{f.change(t, resized).Status, f.change(t, deleted).Status, f.instance(t, created.InstanceID).Status})
	dbtest.Execute(t, f.store, `UPDATE instances SET observed = NULL, observed_change_id = NULL`)
	f.run(t)
	assert.Equal(t, []string{"superseded", "applied", "deleted"},
		[]string{f.change(t, resized).Status, f.change(t, deleted).Status, f.instance(t, created.InstanceID).Status})

	assert.Equal(t, []string{
		"change_request.pr_opened", "change_request.merged", "change_request.applied",
		"change_request.pr_opened", "change_request.merged",
		"change_request.pr_opened", "change_request.merged", "change_request.superseded", "change_request.applied",
	}, f.audited(t))
	assert.InDelta(t, 3, testutil.ToFloat64(f.metrics.transitions.WithLabelValues("pr_open", "merged")), 0)
	assert.InDelta(t, 1, testutil.ToFloat64(f.metrics.transitions.WithLabelValues("merged", "superseded")), 0)
	assert.InDelta(t, 0, testutil.ToFloat64(f.metrics.current.WithLabelValues("merged")), 0)
	f.create(t) // The name is free again.
}

func TestWorker_Run_TriesAgainAfterErrors(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	f.host.broken["Sync"] = errUnavailable
	f.run(t)
	f.run(t)
	change := f.change(t, submission)
	assert.Equal(t, []any{"pending", int32(2), errUnavailable.Error()}, []any{change.Status, change.Attempts, *change.Error})
	assert.WithinDuration(t, time.Now().Add(10*time.Second), change.NextAttemptAt, 5*time.Second)
	assert.Nil(t, change.LockedBy)
	delete(f.host.broken, "Sync")
	f.run(t)
	change = f.change(t, submission)
	assert.Equal(t, []any{"merged", int32(0)}, []any{change.Status, change.Attempts})
	assert.Nil(t, change.Error)
}

func TestWorker_Run_DoesNotTouchWhatAnotherReplicaHas(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	dbtest.Execute(t, f.store, `UPDATE change_requests SET locked_by = 'replica-2', locked_until = now() + interval '1 minute'`)
	require.NoError(t, f.Run(t.Context()))
	assert.Equal(t, "pending", f.change(t, submission).Status)
	dbtest.Execute(t, f.store, `UPDATE change_requests SET locked_until = now() - interval '1 second', next_attempt_at = now() + interval '1 day'`)
	require.NoError(t, f.Run(t.Context()))
	assert.Equal(t, "merged", f.change(t, submission).Status, "a replica that crashed does not hold it forever")
}

func TestWorker_Run_StopsWithoutBlamingTheChange(t *testing.T) {
	f := newFixture(t)
	submission := f.create(t)
	ctx, cancel := context.WithCancel(t.Context())
	f.isWarm = true
	f.host.before["Sync"], f.host.broken["Sync"] = cancel, context.Canceled
	require.Error(t, f.Run(ctx))
	change := f.change(t, submission)
	assert.Zero(t, change.Attempts)
	assert.Nil(t, change.Error)
	assert.Nil(t, change.LockedBy)
}

func TestWorker_WarmUp_IsNotRepeatedAllTheTime(t *testing.T) {
	f := newFixture(t)
	attempts := 0
	try := func() {
		f.host.before["Sync"] = func() { attempts++ }
		f.warmUp(t.Context())
	}
	f.host.broken["Sync"] = errUnavailable
	try()
	try()
	assert.Equal(t, 1, attempts)
	f.nextWarmUp = time.Time{}
	delete(f.host.broken, "Sync")
	try()
	try()
	assert.Equal(t, 2, attempts)
}

func TestBackoff(t *testing.T) {
	assert.Equal(t, 5*time.Second, backoff(0))
	assert.Equal(t, 40*time.Second, backoff(3))
	assert.Equal(t, 5*time.Minute, backoff(6))
	assert.Equal(t, 5*time.Minute, backoff(1000000))
}
