package instances

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/db/dbtest"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// office is a Provisioner with a catalog, and a member of a team who uses it.
type office struct {
	*Provisioner
	dbtest.Catalog
	store  *db.Store
	member audit.Source
}

func newOffice(t *testing.T, limits config.DragonflyConfig) *office {
	t.Helper()
	store := dbtest.NewStore(t)
	catalog := dbtest.NewCatalog(t, store)
	return &office{
		Provisioner: NewProvisioner(limits), Catalog: catalog, store: store,
		member: audit.Source{Actor: audit.Actor{UserID: catalog.MemberID, Email: "dev@example.com"}},
	}
}

func (o *office) redis() NewInstance {
	return NewInstance{
		Engine: instancespec.EngineRedis, Name: "orders-cache", EnvironmentID: o.EnvironmentID, TeamID: o.TeamID, CostCenterID: o.CostCenterID,
		Version: instancespectest.RedisVersion, MemoryMb: 4096, Replicas: 3, Config: map[string]string{"maxmemory-policy": "allkeys-lru"},
		Reason: "for the shop",
	}
}

func (o *office) dragonfly(name string, shards int) NewInstance {
	return NewInstance{
		Engine: instancespec.EngineDragonfly, Name: name, EnvironmentID: o.EnvironmentID, TeamID: o.TeamID, CostCenterID: o.CostCenterID,
		Version: instancespectest.DragonflyVersion, MemoryMb: 8192, Replicas: 2,
		Dragonfly: &NewDragonfly{Shards: shards, Snapshot: &NewSnapshot{Cron: "0 */6 * * *"}},
	}
}

func (o *office) create(t *testing.T, in NewInstance) (Submission, error) {
	t.Helper()
	return db.InTx(t.Context(), o.store, func(tx *db.Tx) (Submission, error) { return o.Create(t.Context(), tx, o.member, in) })
}

// change updates an instance on the basis of its current spec.
func (o *office) change(t *testing.T, id string, in Change) (Submission, error) {
	t.Helper()
	row := o.instance(t, id)
	etag, err := ETag(*row.DesiredSpec)
	require.NoError(t, err)
	return db.InTx(t.Context(), o.store, func(tx *db.Tx) (Submission, error) {
		return o.Update(t.Context(), tx, o.member, row, etag, in)
	})
}

func (o *office) delete(t *testing.T, id, confirmName string) (Submission, error) {
	t.Helper()
	return db.InTx(t.Context(), o.store, func(tx *db.Tx) (Submission, error) {
		return o.Delete(t.Context(), tx, o.member, id, confirmName, "not needed")
	})
}

func (o *office) instance(t *testing.T, id string) dbgen.Instance {
	t.Helper()
	row, err := o.store.GetInstance(t.Context(), id)
	require.NoError(t, err)
	return row.Instance
}

func (o *office) request(t *testing.T, id string) dbgen.ChangeRequest {
	t.Helper()
	row, err := o.store.GetChangeRequest(t.Context(), id)
	require.NoError(t, err)
	return row.ChangeRequest
}

// merge pretends that the GitOps worker has carried out a change request.
func (o *office) merge(t *testing.T, submission Submission) {
	t.Helper()
	request := o.request(t, submission.ChangeID)
	require.NoError(t, o.store.WithTx(t.Context(), func(tx *db.Tx) error {
		before, err := tx.LockInstance(t.Context(), submission.InstanceID)
		if err != nil {
			return err
		}
		after := before
		if request.SpecAfter != nil {
			if err := SetDesired(t.Context(), tx, &after, *request.SpecAfter); err != nil {
				return err
			}
		}
		return SaveDesired(t.Context(), tx, before, after)
	}))
	dbtest.Execute(t, o.store, `UPDATE change_requests SET status = 'merged', merged_at = now() WHERE id = $1`, submission.ChangeID)
	dbtest.Execute(t, o.store, `UPDATE instances SET status = 'ready', observed_at = now() WHERE id = $1`, submission.InstanceID)
}

// provision creates an instance that is ready.
func (o *office) provision(t *testing.T, in NewInstance) string {
	t.Helper()
	submission, err := o.create(t, in)
	require.NoError(t, err)
	o.merge(t, submission)
	return submission.InstanceID
}

func (o *office) audited(t *testing.T, action string) int {
	t.Helper()
	connection, err := o.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(context.WithoutCancel(t.Context())) }()
	rows, err := connection.Query(t.Context(), `SELECT id::text FROM audit_log WHERE action = $1`, action)
	require.NoError(t, err)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return len(ids)
}

// auditedDetail returns a detail of the latest entry of the audit log about an action, or "".
func (o *office) auditedDetail(t *testing.T, action, key string) (detail string) {
	t.Helper()
	connection, err := o.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(context.WithoutCancel(t.Context())) }()
	require.NoError(t, connection.QueryRow(t.Context(),
		`SELECT coalesce(details->>$2, '') FROM audit_log WHERE action = $1 ORDER BY id DESC LIMIT 1`, action, key).Scan(&detail))
	return detail
}

// requireCode checks that err is a refusal with the code, and names the fields.
func requireCode(t *testing.T, err error, code problem.Code, fields ...string) {
	t.Helper()
	var refusal *problem.Error
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, code, refusal.Code, refusal)
	var found []string
	for _, field := range refusal.Fields {
		found = append(found, field.Field)
	}
	assert.Equal(t, fields, found)
}

func TestProvisioner_Create(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	submission, err := o.create(t, o.redis())
	require.NoError(t, err)

	row := o.instance(t, submission.InstanceID)
	want := instancespectest.RedisSpec()
	assert.Equal(t, &want, row.DesiredSpec, "storage and its class come from the environment")
	assert.Equal(t, string(StatusRequested), row.Status)
	assert.Equal(t, []any{true, "redis", o.TeamID, o.CostCenterID, int32(4096), int32(3), "8.12.2"},
		[]any{row.Managed, row.Namespace, *row.TeamID, *row.CostCenterID, *row.MemoryMb, *row.Replicas, *row.Version})
	assert.Equal(t, KindRedisInstance, row.ResourceKind)

	request := o.request(t, submission.ChangeID)
	assert.Equal(t, []any{TypeCreate, "pending", "auto", "for the shop", o.MemberID},
		[]any{request.Type, request.Status, request.MergePolicy, request.Reason, *request.RequestedBy})
	assert.Nil(t, request.SpecBefore)
	assert.Equal(t, &want, request.SpecAfter)
	assert.Equal(t, 1, o.audited(t, "instance.create"))
}

func TestProvisioner_Create_WakesTheWorker(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	connection, err := o.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(context.WithoutCancel(t.Context())) }()
	_, err = connection.Exec(t.Context(), "LISTEN "+string(events.ChannelChanges))
	require.NoError(t, err)
	o.provision(t, o.redis())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err = connection.WaitForNotification(ctx)
	require.NoError(t, err)
}

func TestProvisioner_Create_Refused(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	in := o.redis()
	in.EnvironmentID, in.TeamID, in.CostCenterID = o.TeamID, o.EnvironmentID, o.TeamID
	_, err := o.create(t, in)
	requireCode(t, err, problem.CodeInvalid, "teamId", "costCenterId", "environmentId")

	_, err = o.create(t, o.redis())
	require.NoError(t, err)
	_, err = o.create(t, o.redis())
	requireCode(t, err, problem.CodeNameTaken)
	_, err = o.create(t, o.dragonfly("orders-cache", 1))
	requireCode(t, err, problem.CodeNameTaken) // The other engine shares the names.
	assert.Equal(t, 1, o.audited(t, "instance.create"))
}

func TestProvisioner_Create_LicenceLimit(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{LicenseVCPULimit: 16, EnforceLicenseLimit: true})
	first, err := o.create(t, o.dragonfly("first", 4)) // 8 vCPUs, only requested
	require.NoError(t, err)
	_, err = o.create(t, o.dragonfly("second", 5))
	requireCode(t, err, problem.CodeLicenceExceeded)
	o.merge(t, first)
	_, err = o.create(t, o.dragonfly("second", 5))
	requireCode(t, err, problem.CodeLicenceExceeded)
	second, err := o.create(t, o.dragonfly("second", 4)) // exactly the limit
	require.NoError(t, err)
	o.merge(t, second)

	smaller, err := o.change(t, first.InstanceID, Change{Dragonfly: &DragonflyChange{Shards: new(2)}})
	require.NoError(t, err)
	_, err = o.create(t, o.dragonfly("third", 1))
	requireCode(t, err, problem.CodeLicenceExceeded) // Not before the smaller one is merged.
	o.merge(t, smaller)
	_, err = o.create(t, o.dragonfly("third", 1))
	require.NoError(t, err)

	o.Provisioner = NewProvisioner(config.DragonflyConfig{LicenseVCPULimit: 1, EnforceLicenseLimit: true})
	_, err = o.change(t, second.InstanceID, Change{MemoryMb: new(12288)})
	require.NoError(t, err, "a change that adds no vCPUs is possible beyond the limit")
	o.Provisioner = NewProvisioner(config.DragonflyConfig{LicenseVCPULimit: 1})
	warned, err := o.create(t, o.dragonfly("fourth", 1))
	require.NoError(t, err)
	require.Len(t, warned.Warnings, 1)
	assert.Equal(t, "dragonfly_vcpu_limit_exceeded", warned.Warnings[0].Code)
}

func TestProvisioner_Update(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	submission, err := o.change(t, id, Change{MemoryMb: new(8192), Config: new(map[string]string{}), Reason: "more orders"})
	require.NoError(t, err)

	request := o.request(t, submission.ChangeID)
	want := instancespectest.RedisSpec()
	assert.Equal(t, &want, request.SpecBefore)
	want.MemoryMb, want.Config, want.Redis.StorageGb = 8192, nil, 16
	assert.Equal(t, &want, request.SpecAfter)
	assert.Equal(t, 4096, o.instance(t, id).DesiredSpec.MemoryMb, "nothing is desired before it is merged")

	_, err = o.change(t, id, Change{MemoryMb: new(4096)})
	requireCode(t, err, problem.CodeChangeInProgress)
	o.merge(t, submission)
	smaller, err := o.change(t, id, Change{MemoryMb: new(4096)})
	require.NoError(t, err)
	assert.Equal(t, 16, o.request(t, smaller.ChangeID).SpecAfter.Redis.StorageGb, "storage never shrinks")
}

func TestProvisioner_Update_NothingToChange(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	dbtest.Execute(t, o.store, `UPDATE versions SET status = 'disabled', is_default = false WHERE engine = 'redis' AND version = '8.12.2'`)
	submission, err := o.change(t, id, Change{MemoryMb: new(4096), TeamID: &o.TeamID, CostCenterID: &o.CostCenterID})
	require.NoError(t, err)
	assert.Equal(t, Submission{InstanceID: id}, submission)
	assert.Zero(t, o.audited(t, "instance.update"))
}

func TestProvisioner_Update_Refused(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	row := o.instance(t, id)
	update := func(etag string, in Change) error {
		return o.store.WithTx(t.Context(), func(tx *db.Tx) error {
			_, err := o.Update(t.Context(), tx, o.member, row, etag, in)
			return err
		})
	}
	requireCode(t, update("", Change{MemoryMb: new(8192)}), problem.CodePreconditionRequired)
	requireCode(t, update(`"stale"`, Change{MemoryMb: new(8192)}), problem.CodePreconditionFailed)

	_, err := o.change(t, id, Change{Replicas: new(4), Dragonfly: &DragonflyChange{Shards: new(2)}})
	requireCode(t, err, problem.CodeInvalid, "dragonfly", "replicas")
	_, err = o.change(t, id, Change{Version: new("8.10.5")})
	requireCode(t, err, problem.CodeInvalid, "version")
	_, err = o.change(t, id, Change{Version: new("8.10.5"), AllowDowngrade: true})
	require.NoError(t, err)
	dbtest.Execute(t, o.store, `DELETE FROM change_requests WHERE type = 'update'`)

	dbtest.Execute(t, o.store, `UPDATE instances SET manifest_drift = true WHERE id = $1`, id)
	_, err = o.change(t, id, Change{MemoryMb: new(8192)})
	requireCode(t, err, problem.CodeManifestDrift)
	submission, err := o.change(t, id, Change{OverwriteManualEdits: true})
	require.NoError(t, err, "writing the file anew is a change")
	assert.True(t, o.request(t, submission.ChangeID).OverwriteManualEdits)
	dbtest.Execute(t, o.store, `DELETE FROM change_requests WHERE type = 'update'`)

	dbtest.Execute(t, o.store, `UPDATE instances SET manifest_drift = false, status = 'deleting' WHERE id = $1`, id)
	_, err = o.change(t, id, Change{MemoryMb: new(8192)})
	requireCode(t, err, problem.CodeInvalidState)
	dbtest.Execute(t, o.store, `UPDATE instances SET managed = false, status = 'ready' WHERE id = $1`, id)
	_, err = o.change(t, id, Change{MemoryMb: new(8192)})
	requireCode(t, err, problem.CodeNotManaged)
}

// Otherwise new settings of the environment would reach an instance only with its next change.
func TestProvisioner_Update_RenderAgain(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	preview, err := o.PreviewChange(t.Context(), o.store.Queries, id, Change{RenderAgain: true})
	require.NoError(t, err)
	require.Len(t, preview.Consequences, 1)
	assert.Equal(t, "settings_applied", preview.Consequences[0].Code)

	submission, err := o.change(t, id, Change{RenderAgain: true})
	require.NoError(t, err)
	request := o.request(t, submission.ChangeID)
	assert.Equal(t, request.SpecBefore, request.SpecAfter)
	assert.False(t, request.OverwriteManualEdits)

	_, err = retryFailed(t, o, submission, false)
	requireCode(t, err, problem.CodeInvalidState)
	again, err := retryFailed(t, o, submission, true)
	require.NoError(t, err)
	assert.NotEmpty(t, again.ChangeID)
}

func TestProvisioner_Update_TLSHasToBeAcknowledged(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	dbtest.Execute(t, o.store, `UPDATE environments SET settings = jsonb_set(settings, '{tls}',
		'{"issuerRef": {"name": "ca", "kind": "ClusterIssuer", "group": "cert-manager.io"}, "certDuration": "2160h", "certRenewBefore": "720h"}')`)
	_, err := o.change(t, id, Change{TLS: new(true)})
	requireCode(t, err, problem.CodeInvalid, "acknowledgeTlsChange")
	_, err = o.change(t, id, Change{TLS: new(true), AcknowledgeTLSChange: true})
	require.NoError(t, err)
}

func TestProvisioner_Update_DataLossHasToBeAcknowledged(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	in := o.dragonfly("session-store", 4)
	in.Replicas, in.Dragonfly.Snapshot = 1, nil
	id := o.provision(t, in)
	_, err := o.change(t, id, Change{MemoryMb: new(16384)})
	requireCode(t, err, problem.CodeInvalid, "acknowledgeDataLoss")
	_, err = o.change(t, id, Change{RenderAgain: true})
	requireCode(t, err, problem.CodeInvalid, "acknowledgeDataLoss")
	submission, err := o.change(t, id, Change{MemoryMb: new(16384), AcknowledgeDataLoss: true})
	require.NoError(t, err)
	assert.Equal(t, "true", o.auditedDetail(t, "instance.update", "losesData"))
	assert.Empty(t, o.auditedDetail(t, "instance.update", "overwritesManualEdits"))
	_, err = retryFailed(t, o, submission, false)
	require.NoError(t, err)

	dbtest.Execute(t, o.store, `UPDATE change_requests SET status = 'failed'; UPDATE instances SET manifest_drift = true; TRUNCATE audit_log`)
	_, err = o.change(t, id, Change{OverwriteManualEdits: true, AcknowledgeDataLoss: true})
	require.NoError(t, err)
	assert.Equal(t, "true", o.auditedDetail(t, "instance.update", "overwritesManualEdits"))
}

func TestProvisioner_Delete(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	_, err := o.delete(t, id, "orders")
	requireCode(t, err, problem.CodeConfirmationMismatch)
	submission, err := o.delete(t, id, "orders-cache")
	require.NoError(t, err)
	request := o.request(t, submission.ChangeID)
	assert.Equal(t, []any{TypeDelete, "not needed"}, []any{request.Type, request.Reason})
	assert.NotNil(t, request.SpecBefore)
	assert.Nil(t, request.SpecAfter)
	assert.Equal(t, 1, o.audited(t, "instance.delete"))
	_, err = o.delete(t, id, "orders-cache")
	requireCode(t, err, problem.CodeChangeInProgress)
}

func TestProvisioner_PreviewNew(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{LicenseVCPULimit: 8, EnforceLicenseLimit: true})
	preview, err := o.PreviewNew(t.Context(), o.store.Queries, o.redis())
	require.NoError(t, err)
	assert.Empty(t, preview.Fields)
	assert.Equal(t, "orders-cache-haproxy.redis.svc.cluster.local:6379", preview.Derived.Primary)

	o.provision(t, o.redis())
	taken, err := o.PreviewNew(t.Context(), o.store.Queries, o.redis())
	require.NoError(t, err)
	require.Len(t, taken.Fields, 1)
	assert.Equal(t, "name", taken.Fields[0].Field)
	tooLarge, err := o.PreviewNew(t.Context(), o.store.Queries, o.dragonfly("large", 5))
	require.NoError(t, err)
	require.Len(t, tooLarge.Fields, 1)
	assert.Equal(t, "dragonfly.shards", tooLarge.Fields[0].Field)
	empty, err := o.PreviewNew(t.Context(), o.store.Queries, NewInstance{EnvironmentID: o.TeamID, TeamID: o.TeamID, CostCenterID: o.TeamID})
	require.NoError(t, err)
	assert.NotEmpty(t, empty.Fields)
	assert.Nil(t, empty.Derived)
}

func TestProvisioner_PreviewChange(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	preview, err := o.PreviewChange(t.Context(), o.store.Queries, id, Change{MemoryMb: new(8192)})
	require.NoError(t, err)
	assert.Empty(t, preview.Fields)
	assert.Equal(t, 8192, preview.Derived.MemoryMb)
	assert.Len(t, preview.Consequences, 2)
	_, err = o.PreviewChange(t.Context(), o.store.Queries, o.TeamID, Change{})
	requireCode(t, err, problem.CodeNotFound)
	_, err = o.change(t, id, Change{MemoryMb: new(8192)})
	require.NoError(t, err)
	_, err = o.PreviewChange(t.Context(), o.store.Queries, id, Change{MemoryMb: new(12288)})
	requireCode(t, err, problem.CodeChangeInProgress)
}

// retryFailed makes a change request fail and submits it again.
func retryFailed(t *testing.T, o *office, submission Submission, isAdmin bool) (Submission, error) {
	t.Helper()
	dbtest.Execute(t, o.store, `UPDATE change_requests SET status = 'failed', closed_at = now() WHERE id = $1`, submission.ChangeID)
	return db.InTx(t.Context(), o.store, func(tx *db.Tx) (Submission, error) {
		return o.Retry(t.Context(), tx, o.member, o.request(t, submission.ChangeID), isAdmin)
	})
}

func TestProvisioner_Retry_Create(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	dbtest.Execute(t, o.store, `UPDATE environments SET settings = jsonb_set(settings, '{dragonfly}',
		settings->'dragonfly' || '{"tieringEnabled": true, "tieringStorageClassName": "fast", "maxTieringStorageGb": 500}')`)
	in := o.dragonfly("session-store", 4)
	in.Dragonfly.TieringStorageGb = new(100)
	first, err := o.create(t, in)
	require.NoError(t, err)
	dbtest.Execute(t, o.store, `UPDATE instances SET status = 'rejected' WHERE id = $1`, first.InstanceID)
	second, err := retryFailed(t, o, first, false)
	require.NoError(t, err)
	assert.NotEqual(t, first.InstanceID, second.InstanceID)
	assert.Equal(t, o.instance(t, first.InstanceID).DesiredSpec, o.instance(t, second.InstanceID).DesiredSpec)

	dbtest.Execute(t, o.store, `UPDATE environments SET name = 'renamed'`)
	_, err = retryFailed(t, o, second, false)
	requireCode(t, err, problem.CodeInvalid, "environmentId")
}

func TestProvisioner_Retry_UpdateKeepsLaterChanges(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	failed, err := o.change(t, id, Change{MemoryMb: new(8192), Config: new(map[string]string{"timeout": "60"})})
	require.NoError(t, err)
	dbtest.Execute(t, o.store, `UPDATE change_requests SET status = 'failed' WHERE id = $1`, failed.ChangeID)
	other, err := o.change(t, id, Change{Replicas: new(5), Config: new(map[string]string{"maxmemory-policy": "noeviction", "maxclients": "500"})})
	require.NoError(t, err)
	o.merge(t, other)

	again, err := retryFailed(t, o, failed, false)
	require.NoError(t, err)
	spec := o.request(t, again.ChangeID).SpecAfter
	assert.Equal(t, 8192, spec.MemoryMb)
	assert.Equal(t, 5, spec.Replicas)
	assert.Equal(t, map[string]string{"timeout": "60", "maxclients": "500"}, spec.Config)
}

func TestProvisioner_Retry_DowngradeOnlyByAdministrators(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	failed, err := o.change(t, id, Change{Version: new("8.10.5"), AllowDowngrade: true})
	require.NoError(t, err)
	_, err = retryFailed(t, o, failed, false)
	requireCode(t, err, problem.CodeInvalid, "version")
	_, err = retryFailed(t, o, failed, true)
	require.NoError(t, err)
}

func TestProvisioner_Retry_Delete(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	failed, err := o.delete(t, o.provision(t, o.redis()), "orders-cache")
	require.NoError(t, err)
	again, err := retryFailed(t, o, failed, false)
	require.NoError(t, err)
	assert.Equal(t, TypeDelete, o.request(t, again.ChangeID).Type)
	_, err = retryFailed(t, o, failed, false)
	requireCode(t, err, problem.CodeChangeInProgress)
}

func TestProvisioner_Retry_OwnerThatIsGone(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	dbtest.Execute(t, o.store, `INSERT INTO teams (id, slug, name) VALUES ($1, 'orders', 'Orders')`, o.MemberID)
	dbtest.Execute(t, o.store, `INSERT INTO cost_centers (id, code, name) VALUES ($1, 'CC-1', 'Orders')`, o.MemberID)
	failed, err := o.change(t, id, Change{TeamID: &o.MemberID, CostCenterID: &o.MemberID})
	require.NoError(t, err)
	again, err := retryFailed(t, o, failed, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"orders", "CC-1"}, []string{o.request(t, again.ChangeID).SpecAfter.Team, o.request(t, again.ChangeID).SpecAfter.CostCenter})
	dbtest.Execute(t, o.store, `DELETE FROM teams WHERE slug = 'orders'`)
	_, err = retryFailed(t, o, again, false)
	requireCode(t, err, problem.CodeInvalid, "teamId")
}

func TestProvisioner_Retry_Refused(t *testing.T) {
	o := newOffice(t, config.DragonflyConfig{})
	id := o.provision(t, o.redis())
	submission, err := o.change(t, id, Change{MemoryMb: new(8192)})
	require.NoError(t, err)
	_, err = db.InTx(t.Context(), o.store, func(tx *db.Tx) (Submission, error) {
		return o.Retry(t.Context(), tx, o.member, o.request(t, submission.ChangeID), false)
	})
	requireCode(t, err, problem.CodeInvalidState)
	o.merge(t, submission)
	_, err = retryFailed(t, o, submission, false)
	requireCode(t, err, problem.CodeInvalidState) // There is nothing left to do.
}
