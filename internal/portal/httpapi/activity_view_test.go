package httpapi

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/api/openapi"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

func TestActivityView_Render_Summary(t *testing.T) {
	for _, test := range []struct{ kind, action, status, details, want string }{
		{"change_request", "create", "awaiting_approval", `{}`, "Creation waiting for approval"},
		{"change_request", "update", "merged", `{}`, "Change merged and on its way to the cluster"},
		{"change_request", "delete", "applied", `{}`, "Deletion applied"},
		{"operation", "restart", "dispatched", `{}`, "Restart requested"},
		{"operation", "flush", "succeeded", `{}`, "Flush succeeded"},
		{"operation", "flush", "failed", `{"db": 0}`, "Flush of database 0 failed"},
		{"operation", "diagnostic", "running", `{"diagnostic": "memory_stats", "pod": "a-0"}`, "Diagnostic memory stats running"},
		{"operation", "rotate_credentials", "timed_out", `{}`, "Password rotation timed out"},
		{"audit", "credentials.reveal", "success", `{}`, "Password revealed"},
		{"audit", "credentials.reveal", "error", `{}`, "Password requested, but not revealed"},
		{"audit", "credentials.reveal", "error", `{"pending": true}`, "Password requested"},
		{"audit", "instance.assign_team", "success", `{"teamId": {"before": "", "after": "x"}}`, "Team assigned"},
		{"audit", "instance.assign_team", "success", `{"costCenterId": {"before": "x", "after": ""}}`, "Cost center assigned"},
		{"audit", "instance.assign_team", "success", `{"teamId": {}, "costCenterId": {}}`, "Team and cost center assigned"},
	} {
		view, err := activityView{dbgen.ListInstanceActivityRow{
			Type: test.kind, ID: uuid.NewString(), Action: test.action, Status: test.status, Details: []byte(test.details),
		}}.render()
		require.NoError(t, err)
		assert.Equal(t, test.want, view.Summary)
		assert.EqualValues(t, test.kind, view.Type)
	}
	_, err := activityView{dbgen.ListInstanceActivityRow{Details: []byte(`[]`), ID: uuid.NewString()}}.render()
	assert.Error(t, err)
}

// Whatever the API knows has words of its own.
func TestActivityView_KnowsEverything(t *testing.T) {
	document, err := openapi.Document()
	require.NoError(t, err)
	values := func(schema string) (names []string) {
		for _, value := range document.Components.Schemas[schema].Value.Enum {
			names = append(names, value.(string))
		}
		require.NotEmpty(t, names)
		return names
	}
	keys := func(kind string, schema string) {
		for _, name := range values(schema) {
			action, status := name, name
			if name == "reveal_credentials" {
				continue // Is shown as an entry of the audit log.
			}
			view, err := activityView{dbgen.ListInstanceActivityRow{
				Type: kind, ID: uuid.NewString(), Action: action, Status: status, Details: []byte(`{}`),
			}}.render()
			require.NoError(t, err)
			assert.NotEqual(t, " ", view.Summary, "%s: %s", schema, name)
		}
	}
	keys("change_request", "ChangeRequestType")
	keys("change_request", "ChangeRequestStatus")
	keys("operation", "OperationKind")
	keys("operation", "OperationStatus")
}
