package httpapi

import (
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/api/openapi"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/sealing"
)

// operationIDs returns the IDs of all operations of the contract for which there are
// generated routes.
func operationIDs(t *testing.T) []string {
	t.Helper()
	document, err := openapi.Document()
	require.NoError(t, err)
	var ids []string
	for _, path := range document.Paths.Map() {
		for _, operation := range path.Operations() {
			if operation.OperationID != "streamEvents" {
				ids = append(ids, operation.OperationID)
			}
		}
	}
	return ids
}

// object is a JSON object.
type object = map[string]any

// TestNewAPI_MatchesTheContract calls every operation. The method call compares the
// answers with the contract.
func TestNewAPI_MatchesTheContract(t *testing.T) {
	r := start(t)
	ok := func(method, path string, body any, status int) {
		t.Helper()
		assert.Equal(t, status, r.call(t, administrator, method, path, body, nil).status, "%s %s", method, path)
	}
	user := r.userID(t, "ada@example.com")
	costCenter := r.create(t, "/admin/cost-centers", object{"code": "CC-1", "name": "Platform"})
	cluster := r.create(t, "/admin/clusters", object{"name": "prod-1", "displayName": "Production"})
	token := r.create(t, "/admin/clusters/"+cluster+"/tokens", object{"description": "first"})
	environment := r.create(t, "/admin/environments", object{
		"name": "production", "displayName": "Production", "clusterId": cluster, "settings": object{"production": true},
	})
	version := r.create(t, "/admin/versions", object{"engine": "redis", "version": "8.99.0", "image": "example.com/redis:8.99.0"})
	key := r.create(t, "/admin/config-keys", object{"engine": "redis", "key": "made-up", "valueType": "int", "min": 1, "max": nil})
	team := r.create(t, "/teams", object{"slug": "payments", "name": "Payments", "defaultCostCenterId": costCenter})

	ok(http.MethodPost, "/teams/"+team+"/members", object{"email": "ada@example.com", "role": "member"}, http.StatusOK)
	ok(http.MethodPatch, "/teams/"+team+"/members/"+user, object{"role": "owner"}, http.StatusOK)
	ok(http.MethodPatch, "/teams/"+team, object{"name": "Money"}, http.StatusOK)
	ok(http.MethodPatch, "/admin/clusters/"+cluster, object{"description": "Frankfurt"}, http.StatusOK)
	ok(http.MethodPut, "/admin/environments/"+environment, object{"sortOrder": 5}, http.StatusOK)
	ok(http.MethodPatch, "/admin/versions/"+version, object{"notes": "New"}, http.StatusOK)
	ok(http.MethodPatch, "/admin/cost-centers/"+costCenter, object{"name": "Shared"}, http.StatusOK)
	ok(http.MethodPatch, "/admin/config-keys/"+key, object{"description": "Nothing"}, http.StatusOK)
	ok(http.MethodPatch, "/admin/users/"+user, object{"isAdmin": true}, http.StatusOK)
	r.record(t, cluster, &agentpb.Instance{
		Ref: &agentpb.InstanceRef{Kind: agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE, Name: "cache"},
	})
	instance := "/instances/" + r.instance(t, "cache").ID.String()
	for _, path := range []string{
		"/instances", instance, instance + "/metrics", "/auth/config", "/me", "/capabilities", "/catalog/environments", "/catalog/versions", "/catalog/cost-centers",
		"/catalog/config-keys", "/teams", "/teams/" + team, "/admin/clusters", "/admin/clusters/" + cluster,
		"/admin/clusters/" + cluster + "/tokens", "/admin/environments", "/admin/environments/" + environment,
		"/admin/versions", "/admin/cost-centers", "/admin/config-keys?pageSize=100", "/admin/users", "/admin/gitops/status",
	} {
		ok(http.MethodGet, path, nil, http.StatusOK)
	}
	ok(http.MethodPut, instance+"/assignment", object{"teamId": team, "costCenterId": nil}, http.StatusOK)
	r.execute(t, `UPDATE clusters SET connected = true`)
	startAgent(t, r, cluster).answer = func(command *agentpb.Command) *agentpb.CommandResult {
		if command.GetReveal() == nil {
			return nil
		}
		sealed, err := sealing.Credentials{Username: "default"}.Seal(command.GetReveal().GetRecipientPublicKey())
		assert.NoError(t, err)
		return &agentpb.CommandResult{Status: agentpb.CommandResult_STATUS_SUCCEEDED, Sealed: sealed}
	}
	ok(http.MethodPost, instance+"/credentials/reveal", nil, http.StatusOK)
	var operation apigen.Operation
	require.Equal(t, http.StatusAccepted, r.call(t, administrator, http.MethodPost, instance+"/operations", object{"kind": "restart", "confirmName": "cache"}, &operation).status)
	ok(http.MethodGet, instance+"/operations", nil, http.StatusOK)
	ok(http.MethodGet, "/operations/"+operation.ID.String(), nil, http.StatusOK)
	callProvisioning(t, r, environment, team, costCenter)
	ok(http.MethodDelete, "/teams/"+team+"/members/"+user, nil, http.StatusNoContent)
	ok(http.MethodDelete, "/admin/clusters/"+cluster+"/tokens/"+token, nil, http.StatusNoContent)
	const warning = "01891f0e-0000-7000-8000-000000000001"
	r.execute(t, `INSERT INTO indexer_warnings (id, path, commit, message) VALUES ('`+warning+`', 'a.yaml', 'c1', 'bad')`)
	ok(http.MethodPost, "/admin/gitops/warnings/"+warning+"/resolve", nil, http.StatusNoContent)
	ok(http.MethodPost, "/admin/gitops/reindex", nil, http.StatusAccepted)
	unused := r.create(t, "/admin/clusters", object{"name": "prod-2", "displayName": "Unused"})
	ok(http.MethodDelete, "/admin/clusters/"+unused, nil, http.StatusNoContent)

	for _, id := range operationIDs(t) {
		assert.Equal(t, !slices.Contains(laterOperations, id), r.answered[id], id)
	}
}

// callProvisioning calls every operation about change requests, and those that lead to one.
func callProvisioning(t *testing.T, r running, environment, team, costCenter string) {
	t.Helper()
	body := redisBody(environment, team, costCenter)
	created := r.provision(t, administrator, body)
	instance, change := "/instances/"+created.Instance.ID.String(), "/change-requests/"+created.ChangeRequest.ID.String()
	r.execute(t, `UPDATE change_requests SET status = 'failed'`)
	r.execute(t, `UPDATE instances SET status = 'rejected' WHERE managed`)
	var again, pending apigen.ChangeRequest
	require.Equal(t, http.StatusAccepted, r.call(t, administrator, http.MethodPost, change+"/retry", nil, &again).status)
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPost, "/change-requests/"+again.ID.String()+"/cancel", nil, nil).status)
	r.execute(t, `UPDATE instances SET status = 'ready' WHERE id = '`+created.Instance.ID.String()+`'`)
	header := http.Header{"If-Match": {*created.Instance.DesiredSpecEtag}}
	require.Equal(t, http.StatusAccepted, r.callWith(t, administrator, http.MethodPut, instance, header, object{"memoryMb": 8192}, nil).status)
	r.execute(t, `UPDATE change_requests SET status = 'applied'`)
	var deletion apigen.InstanceDeletion
	require.Equal(t, http.StatusAccepted, r.call(t, administrator, http.MethodPost, instance+"/delete", object{"confirmName": body["name"]}, &deletion).status)
	pending = deletion.ChangeRequest
	path := "/change-requests/" + pending.ID.String()
	r.execute(t, `UPDATE change_requests SET status = 'awaiting_approval', requested_by = NULL WHERE id = '`+pending.ID.String()+`'`)
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPost, path+"/approve", object{}, nil).status)
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPost, path+"/reject", object{"comment": "no"}, nil).status)
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, path, nil, nil).status)
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/change-requests", nil, nil).status)
	r.execute(t, `UPDATE change_requests SET status = 'applied'`)
	body["name"] = "another"
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPost, "/instances/validate", body, nil).status)
	require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPost, instance+"/validate", object{"replicas": 5}, nil).status)
}

func TestRegisterAPI_ProtectsEverythingButTheAuthConfig(t *testing.T) {
	r := start(t)
	document, err := openapi.Document()
	require.NoError(t, err)
	for path, item := range document.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation.OperationID == publicOperation || operation.OperationID == "streamEvents" {
				continue
			}
			request, err := http.NewRequestWithContext(t.Context(), method, r.url+"/api/v1"+path, nil)
			require.NoError(t, err)
			response, err := http.DefaultClient.Do(request)
			require.NoError(t, err)
			_ = response.Body.Close()
			assert.Equal(t, http.StatusUnauthorized, response.StatusCode, "%s %s", method, path)
		}
	}
}

func TestRegisterAPI_LaterOperationsDoNotExist(t *testing.T) {
	r := start(t)
	for _, path := range []string{"/instances/" + uuid.NewString() + "/activity", "/events", "/admin/audit"} {
		r.refused(t, administrator, http.MethodGet, path, nil, http.StatusNotFound)
	}
}

// TestRegisterAPI_AdministrationIsForAdministrators calls everything below /admin as
// somebody who is not one.
func TestRegisterAPI_AdministrationIsForAdministrators(t *testing.T) {
	r := start(t)
	id := uuid.NewString()
	for _, test := range []struct {
		method, path string
		body         any
		action       string // in the audit log
	}{
		{http.MethodGet, "/admin/clusters", nil, ""},
		{http.MethodGet, "/admin/clusters/" + id, nil, ""},
		{http.MethodGet, "/admin/clusters/" + id + "/tokens", nil, ""},
		{http.MethodGet, "/admin/environments", nil, ""},
		{http.MethodGet, "/admin/environments/" + id, nil, ""},
		{http.MethodGet, "/admin/versions", nil, ""},
		{http.MethodGet, "/admin/cost-centers", nil, ""},
		{http.MethodGet, "/admin/config-keys", nil, ""},
		{http.MethodGet, "/admin/users", nil, ""},
		{http.MethodPost, "/teams", object{"slug": "a", "name": "A"}, "team.create"},
		{http.MethodPost, "/admin/clusters", object{"name": "a", "displayName": "A"}, "cluster.create"},
		{http.MethodPatch, "/admin/clusters/" + id, object{}, "cluster.update"},
		{http.MethodDelete, "/admin/clusters/" + id, nil, "cluster.delete"},
		{http.MethodPost, "/admin/clusters/" + id + "/tokens", object{"description": "a"}, "cluster_token.create"},
		{http.MethodDelete, "/admin/clusters/" + id + "/tokens/" + id, nil, "cluster_token.revoke"},
		{
			http.MethodPost, "/admin/environments",
			object{"name": "a", "displayName": "A", "clusterId": id, "settings": object{}}, "environment.create",
		},
		{http.MethodPut, "/admin/environments/" + id, object{}, "environment.update"},
		{http.MethodPost, "/admin/versions", object{"engine": "redis", "version": "8.0.0", "image": "a:1"}, "version.create"},
		{http.MethodPatch, "/admin/versions/" + id, object{}, "version.update"},
		{http.MethodPost, "/admin/cost-centers", object{"code": "a", "name": "A"}, "cost_center.create"},
		{http.MethodPatch, "/admin/cost-centers/" + id, object{}, "cost_center.update"},
		{http.MethodPost, "/admin/config-keys", object{"engine": "redis", "key": "a", "valueType": "int"}, "config_key.create"},
		{http.MethodPatch, "/admin/config-keys/" + id, object{}, "config_key.update"},
		{http.MethodPatch, "/admin/users/" + id, object{"isAdmin": true}, "user.update"},
	} {
		refusal := r.refused(t, "ada@example.com", test.method, test.path, test.body, http.StatusForbidden)
		assert.Equal(t, apigen.ErrorCodeForbidden, refusal.Code)
		if test.action != "" {
			assert.Equal(t, []string{"denied"}, r.outcomes(t, test.action), test.action)
		}
	}
}
