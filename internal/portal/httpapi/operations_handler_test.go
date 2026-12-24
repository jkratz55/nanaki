package httpapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

// operate requests an operation on an instance of recordSome and expects it to be accepted.
func operate(t *testing.T, r running, email, instance string, body object) apigen.Operation {
	t.Helper()
	var operation apigen.Operation
	path := "/instances/" + r.instance(t, instance).ID.String() + "/operations"
	require.Equal(t, http.StatusAccepted, r.call(t, email, http.MethodPost, path, body, &operation).status)
	return operation
}

func TestOperationsHandler_CreateOperation(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	r.execute(t, `UPDATE clusters SET connected = true`)
	created := operate(t, r, ada, "a", object{"kind": "flush", "params": object{"db": 3}, "confirmName": "a"})
	assert.Equal(t, apigen.OperationStatus("queued"), created.Status)
	assert.Equal(t, apigen.OperationKind("flush"), created.Kind)
	assert.Equal(t, 3, *created.Params.DB)
	assert.Equal(t, ada, created.RequestedBy.Email)
	assert.Empty(t, created.Progress)
	assert.NotNil(t, created.Progress)
	assert.Nil(t, created.Result)
	assert.Equal(t, created.ID, r.instance(t, "a").ActiveOperation.ID)

	mine, others := "/instances/"+r.instance(t, "a").ID.String()+"/operations", "/instances/"+r.instance(t, "b").ID.String()+"/operations"
	r.refused(t, ada, http.MethodPost, others, object{"kind": "restart"}, http.StatusNotFound)
	assert.EqualValues(t, "operation_in_progress", r.refused(t, ada, http.MethodPost, mine, object{"kind": "restart"}, http.StatusConflict).Code)
	assert.EqualValues(t, "confirmation_mismatch", r.refused(t, ada, http.MethodPost, mine, object{"kind": "flush"}, http.StatusUnprocessableEntity).Code)
	r.refused(t, ada, http.MethodPost, mine, object{"kind": "diagnostic"}, http.StatusUnprocessableEntity)
	diagnostic := operate(t, r, ada, "a", object{"kind": "diagnostic", "params": object{
		"diagnostic": "logs", "pod": "a-server-0", "container": "sentinel", "tailLines": 5, "previous": true,
	}})
	assert.EqualValues(t, "logs", *diagnostic.Params.Diagnostic)
	assert.Equal(t, "a-server-0", *diagnostic.Params.Pod)
	assert.Equal(t, "sentinel", *diagnostic.Params.Container)
	assert.Equal(t, 5, *diagnostic.Params.TailLines)
	assert.True(t, *diagnostic.Params.Previous)
	r.execute(t, `UPDATE instances SET engine = 'dragonfly' WHERE name = 'a'`)
	assert.EqualValues(t, "diagnostic_not_supported", r.refused(t, ada, http.MethodPost, mine,
		object{"kind": "diagnostic", "params": object{"diagnostic": "latency"}}, http.StatusUnprocessableEntity).Code)
	// Nanaki does not manage this one, so its password is not Nanaki's to change.
	r.refused(t, ada, http.MethodPost, mine, object{"kind": "rotate_credentials", "confirmName": "a"}, http.StatusUnprocessableEntity)
	r.execute(t, `UPDATE operations SET status = 'failed'; UPDATE instances SET managed = true, resource_kind = 'dragonfly' WHERE name = 'a'`)
	r.refused(t, ada, http.MethodPost, mine, object{"kind": "rotate_credentials"}, http.StatusUnprocessableEntity)
	rotation := operate(t, r, ada, "a", object{"kind": "rotate_credentials", "confirmName": "a"})
	assert.Equal(t, rotation.ID, r.instance(t, "a").ActiveOperation.ID)
	assert.Equal(t, 45*time.Minute, rotation.Deadline.Sub(rotation.CreatedAt).Round(time.Second))
	r.execute(t, `UPDATE clusters SET connected = false`)
	assert.EqualValues(t, "cluster_offline", r.refused(t, administrator, http.MethodPost, others, object{"kind": "restart"}, http.StatusConflict).Code)
	assert.Equal(t, []string{"success"}, r.outcomes(t, "operation.flush"))
}

func TestOperationsHandler_ListInstanceOperations(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	r.execute(t, `UPDATE clusters SET connected = true`)
	first := operate(t, r, administrator, "a", object{"kind": "restart"})
	r.execute(t, `UPDATE operations SET status = 'failed', error_code = 'busy', created_at = created_at - interval '1 minute'`)
	second := operate(t, r, administrator, "a", object{"kind": "flush", "confirmName": "a"})
	operate(t, r, administrator, "b", object{"kind": "restart"})
	path := "/instances/" + r.instance(t, "a").ID.String() + "/operations"
	for query, want := range map[string][]uuid.UUID{
		"": {second.ID, first.ID}, "?pageSize=1": {second.ID}, "?pageSize=1&page=2": {first.ID}, "?kind=restart": {first.ID},
		"?status=queued": {second.ID}, "?status=queued&kind=restart": {},
	} {
		var list apigen.OperationList
		require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, path+query, nil, &list).status)
		assert.Equal(t, want, convert(list.Items, func(o apigen.Operation) uuid.UUID { return o.ID }), query)
		if query == "?pageSize=1" {
			assert.Equal(t, 2, list.Total)
		}
	}
	r.refused(t, "bob@example.com", http.MethodGet, path, nil, http.StatusNotFound)

	// 50 of the largest results would be a gigabyte.
	r.execute(t, `UPDATE operations SET status = 'succeeded', result = '{"podsRestarted": 3, "durationSeconds": 40}'`)
	var list apigen.OperationList
	r.call(t, "ada@example.com", http.MethodGet, path, nil, &list)
	assert.Nil(t, list.Items[1].Result)
	assert.Equal(t, administrator, list.Items[1].RequestedBy.Email)
}

func TestOperationsHandler_GetOperation(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	r.execute(t, `UPDATE clusters SET connected = true`)
	path := "/operations/" + operate(t, r, administrator, "a", object{"kind": "restart"}).ID.String()
	missing := r.refused(t, "bob@example.com", http.MethodGet, path, nil, http.StatusNotFound).Message
	assert.Equal(t, missing, r.refused(t, "bob@example.com", http.MethodGet, "/operations/"+uuid.NewString(), nil, http.StatusNotFound).Message)

	r.execute(t, `UPDATE operations SET status = 'succeeded', finished_at = now(), result = '{"podsRestarted": 3, "durationSeconds": 40}',
		progress = '[{"at": "2026-01-02T03:04:05Z", "message": "1/3 pods restarted"}]'`)
	var operation apigen.Operation
	require.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, path+"?wait=30", nil, &operation).status)
	assert.Equal(t, apigen.OperationStatus("succeeded"), operation.Status)
	assert.Equal(t, "1/3 pods restarted", operation.Progress[0].Message)
	result, err := operation.Result.MarshalJSON()
	require.NoError(t, err)
	assert.JSONEq(t, `{"podsRestarted": 3, "durationSeconds": 40}`, string(result))
}

func TestOperationsHandler_GetOperation_Waits(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	r.execute(t, `UPDATE clusters SET connected = true`)
	id := operate(t, r, administrator, "a", object{"kind": "restart"}).ID.String()
	get := func(wait string) (found apigen.Operation, took time.Duration) {
		began := time.Now()
		r.call(t, administrator, http.MethodGet, "/operations/"+id+"?wait="+wait, nil, &found)
		return found, time.Since(began)
	}
	found, took := get("1")
	assert.Equal(t, apigen.OperationStatus("queued"), found.Status)
	assert.GreaterOrEqual(t, took, time.Second)

	for _, event := range []events.Event{{Type: events.OperationUpdated, ID: id}, {Type: events.Resync}} {
		r.execute(t, `UPDATE operations SET status = 'running'`)
		type answer struct {
			operation apigen.Operation
			took      time.Duration
		}
		answers := make(chan answer, 1)
		go func() {
			found, took := get("30")
			answers <- answer{found, took}
		}()
		select {
		case <-answers:
			require.Fail(t, "it did not wait")
		case <-time.After(300 * time.Millisecond):
		}
		r.events.Broadcast(event) // Only the status counts, and that has not changed.
		r.execute(t, `UPDATE operations SET status = 'failed'`)
		r.events.Broadcast(events.Event{Type: events.OperationUpdated, ID: uuid.NewString()})
		r.events.Broadcast(event)
		got := <-answers
		assert.Equal(t, apigen.OperationStatus("failed"), got.operation.Status)
		assert.Less(t, got.took, 20*time.Second)
	}
}

// Otherwise it would take a replica up to 30 seconds to stop.
func TestOperationsHandler_GetOperation_DoesNotKeepTheServerFromStopping(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	r.execute(t, `UPDATE clusters SET connected = true`)
	id := operate(t, r, administrator, "a", object{"kind": "restart"}).ID.String()
	answers := make(chan apigen.Operation, 1)
	go func() {
		var found apigen.Operation
		assert.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/operations/"+id+"?wait=30", nil, &found).status)
		answers <- found
	}()
	time.Sleep(300 * time.Millisecond)
	began := time.Now()
	r.stop()
	assert.Less(t, time.Since(began), 10*time.Second)
	assert.Equal(t, apigen.OperationStatus("queued"), (<-answers).Status)
}
