package httpapi

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

const (
	member   = "ada@example.com" // of the team "one"
	stranger = "eve@example.com"
)

func redisBody(environment, team, costCenter string) object {
	return object{
		"engine": "redis", "name": "orders-cache", "environmentId": environment, "teamId": team, "costCenterId": costCenter,
		"version": "8.12.2", "memoryMb": 4096, "replicas": 3,
	}
}

// newRequest returns the body of a request for an instance of the team "one".
func newRequest(t *testing.T, r running) object {
	t.Helper()
	_, environment, team := recordSome(t, r)
	return redisBody(environment, team, r.create(t, "/admin/cost-centers", object{"code": "CC-1", "name": "Platform"}))
}

func TestProvisioningHandler_CreateInstance(t *testing.T) {
	r := start(t)
	body := newRequest(t, r)
	body["reason"] = "for the shop"
	change := r.provision(t, member, body)
	assert.Equal(t, []any{"orders-cache", apigen.InstanceStatusRequested, true}, []any{change.Instance.Name, change.Instance.Status, change.Instance.Managed})
	request := change.ChangeRequest
	assert.Equal(t, []any{apigen.ChangeRequestStatusPending, "for the shop", member}, []any{request.Status, request.Reason, request.RequestedBy.Email})
	assert.True(t, request.Permissions.Cancel)
	assert.Equal(t, request.ID, change.Instance.OpenChangeRequest.ID)
	assert.NotNil(t, change.Warnings)

	assert.Equal(t, apigen.ErrorCodeNameTaken, r.refused(t, member, http.MethodPost, "/instances", body, http.StatusConflict).Code)
	assert.Equal(t, apigen.ErrorCodeNotFound, r.refused(t, stranger, http.MethodPost, "/instances", body, http.StatusNotFound).Code)
	assert.Equal(t, []string{"success", "denied"}, r.outcomes(t, "instance.create"))
	body["name"], body["memoryMb"] = "other", 5
	refusal := r.refused(t, member, http.MethodPost, "/instances", body, http.StatusUnprocessableEntity)
	require.NotNil(t, refusal.Fields)
	assert.Equal(t, "memoryMb", (*refusal.Fields)[0].Field)
}

func TestProvisioningHandler_CreateInstance_LicenceLimit(t *testing.T) {
	r := startWith(t, func(settings *config.Config) {
		settings.Dragonfly = config.DragonflyConfig{LicenseVCPULimit: 1, EnforceLicenseLimit: true}
	})
	body := newRequest(t, r)
	body["engine"], body["version"], body["replicas"], body["dragonfly"] = "dragonfly", "2.2.1", 2, object{"shards": 1}
	assert.Equal(t, apigen.ErrorCodeDragonflyVcpuLimitExceeded, r.refused(t, member, http.MethodPost, "/instances", body, http.StatusUnprocessableEntity).Code)
}

func TestProvisioningHandler_ValidateNewInstance(t *testing.T) {
	r := start(t)
	body := newRequest(t, r)
	validate := func() (result apigen.ValidationResult) {
		require.Equal(t, http.StatusOK, r.call(t, member, http.MethodPost, "/instances/validate", body, &result).status)
		return result
	}
	result := validate()
	assert.True(t, result.Valid)
	assert.Equal(t, "orders-cache-haproxy.redis.svc.cluster.local:6379", result.Derived.Endpoints.Primary)
	assert.Equal(t, 3+result.Derived.ProxyPods, result.Derived.TotalPods)
	body["replicas"] = 4
	result = validate()
	assert.False(t, result.Valid)
	assert.Equal(t, "replicas", result.Fields[0].Field)
	r.refused(t, stranger, http.MethodPost, "/instances/validate", body, http.StatusNotFound)
}

func TestProvisioningHandler_UpdateInstance(t *testing.T) {
	r := start(t)
	change := r.provision(t, member, newRequest(t, r))
	path, header := "/instances/"+change.Instance.ID.String(), http.Header{"If-Match": {*change.Instance.DesiredSpecEtag}}
	r.execute(t, `UPDATE change_requests SET status = 'applied'`)
	r.execute(t, `UPDATE instances SET status = 'ready' WHERE managed`)

	assert.Equal(t, apigen.ErrorCodePreconditionRequired,
		r.refused(t, member, http.MethodPut, path, object{"memoryMb": 8192}, http.StatusPreconditionRequired).Code)
	r.refused(t, stranger, http.MethodPut, path, object{"memoryMb": 8192}, http.StatusNotFound)
	var updated apigen.InstanceChange
	require.Equal(t, http.StatusOK,
		r.callWith(t, member, http.MethodPut, path, header, object{"memoryMb": 4096, "renderAgain": true}, &updated).status)
	assert.Nil(t, updated.ChangeRequest)
	require.Equal(t, http.StatusUnprocessableEntity,
		r.callWith(t, member, http.MethodPut, path, header, object{"version": "8.10.5", "allowDowngrade": true}, nil).status)

	var preview apigen.ValidationResult
	require.Equal(t, http.StatusOK, r.call(t, member, http.MethodPost, path+"/validate", object{"config": object{"timeout": "60"}}, &preview).status)
	assert.Equal(t, apigen.ConsequenceCodeRollingRestart, preview.Derived.Changes[0].Code)
	require.Equal(t, http.StatusAccepted,
		r.callWith(t, member, http.MethodPut, path, header, object{"memoryMb": 8192, "config": object{"timeout": "60"}}, &updated).status)
	assert.Equal(t, []apigen.ChangedField{
		{Field: "memoryMb", From: 4096.0, To: 8192.0}, {Field: "redis.storageGb", From: 8.0, To: 16.0}, {Field: "config.timeout", To: "60"},
	}, updated.ChangeRequest.Diff)
	assert.Equal(t, 4096, updated.Instance.MemoryMb)
}

func TestProvisioningHandler_UpdateInstance_ToAnotherTeam(t *testing.T) {
	r := start(t)
	change := r.provision(t, member, newRequest(t, r))
	path, header := "/instances/"+change.Instance.ID.String(), http.Header{"If-Match": {*change.Instance.DesiredSpecEtag}}
	r.execute(t, `UPDATE change_requests SET status = 'applied'`)
	r.execute(t, `UPDATE instances SET status = 'ready' WHERE managed`)
	var teams apigen.TeamList
	r.call(t, administrator, http.MethodGet, "/teams", nil, &teams)
	other := uuid.Nil
	for _, team := range teams.Items {
		if team.Slug == "two" {
			other = team.ID
		}
	}
	body := object{"teamId": other}
	require.Equal(t, http.StatusNotFound, r.callWith(t, member, http.MethodPut, path, header, body, nil).status)
	r.refused(t, member, http.MethodPost, path+"/validate", body, http.StatusNotFound)
	assert.Equal(t, []string{"denied"}, r.outcomes(t, "instance.update"))
	var moved apigen.InstanceChange
	require.Equal(t, http.StatusAccepted, r.callWith(t, administrator, http.MethodPut, path, header, body, &moved).status)

	// Trying that again is no way around it.
	r.execute(t, `UPDATE change_requests SET status = 'failed' WHERE type = 'update'`)
	retry := "/change-requests/" + moved.ChangeRequest.ID.String() + "/retry"
	r.refused(t, member, http.MethodPost, retry, nil, http.StatusNotFound)
	// Many at once, more than there are connections to the database, must not wait for each other.
	began := time.Now()
	var refusals sync.WaitGroup
	for range 20 {
		refusals.Go(func() {
			assert.Equal(t, http.StatusNotFound, r.call(t, member, http.MethodPost, retry, nil, nil).status)
		})
	}
	refusals.Wait()
	assert.Less(t, time.Since(began), 4*time.Second)
	assert.Len(t, r.outcomes(t, "change.retry"), 21, "each is in the audit log")
	require.Equal(t, http.StatusAccepted, r.call(t, administrator, http.MethodPost, retry, nil, nil).status)
}

func TestProvisioningHandler_DeleteInstance(t *testing.T) {
	r := start(t)
	path := "/instances/" + r.provision(t, member, newRequest(t, r)).Instance.ID.String() + "/delete"
	assert.Equal(t, apigen.ErrorCodeInvalidState,
		r.refused(t, member, http.MethodPost, path, object{"confirmName": "orders-cache"}, http.StatusConflict).Code)
	r.execute(t, `UPDATE change_requests SET status = 'applied'`)
	r.execute(t, `UPDATE instances SET status = 'ready' WHERE managed`)
	assert.Equal(t, apigen.ErrorCodeConfirmationMismatch,
		r.refused(t, member, http.MethodPost, path, object{"confirmName": "orders"}, http.StatusUnprocessableEntity).Code)
	r.refused(t, stranger, http.MethodPost, path, object{"confirmName": "orders-cache"}, http.StatusNotFound)
	var deletion apigen.InstanceDeletion
	require.Equal(t, http.StatusAccepted, r.call(t, member, http.MethodPost, path, object{"confirmName": "orders-cache", "reason": "old"}, &deletion).status)
	assert.Equal(t, []any{apigen.ChangeRequestTypeDelete, "old"}, []any{deletion.ChangeRequest.Type, deletion.ChangeRequest.Reason})
	assert.Empty(t, deletion.ChangeRequest.Diff)
	unmanaged := "/instances/" + r.instance(t, "a").ID.String() + "/delete"
	assert.Equal(t, apigen.ErrorCodeNotManaged,
		r.refused(t, member, http.MethodPost, unmanaged, object{"confirmName": "a"}, http.StatusUnprocessableEntity).Code)
}

func TestProvisioningHandler_AssignInstance(t *testing.T) {
	r := start(t)
	_, _, team := recordSome(t, r)
	path := "/instances/" + r.instance(t, "c").ID.String() + "/assignment"
	var detail apigen.InstanceDetail
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPut, path, object{"teamId": team}, &detail).status)
	assert.Equal(t, "one", detail.Team.Slug)
	r.refused(t, member, http.MethodPut, path, object{"teamId": nil}, http.StatusForbidden)
	detail = apigen.InstanceDetail{}
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPut, path, object{"teamId": nil}, &detail).status)
	assert.Nil(t, detail.Team)
	assert.Equal(t, []string{"success", "denied", "success"}, r.outcomes(t, "instance.assign_team"))
}
