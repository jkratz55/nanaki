package openapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testID = "0195f2c4-79ff-7d21-8a44-51b7e0c3d210"

func load(t *testing.T) *openapi3.T {
	t.Helper()
	document, err := Document()
	require.NoError(t, err)
	return document
}

// eachOperation calls f for every operation of the document.
func eachOperation(t *testing.T, f func(t *testing.T, method string, op *openapi3.Operation)) {
	t.Helper()
	for path, item := range load(t).Paths.Map() {
		for method, op := range item.Operations() {
			t.Run(method+" "+path, func(t *testing.T) { f(t, method, op) })
		}
	}
}

func TestDocument_EveryOperationIsComplete(t *testing.T) {
	name := regexp.MustCompile(`^[a-z][A-Za-z]+$`)
	seen := map[string]bool{}
	eachOperation(t, func(t *testing.T, method string, op *openapi3.Operation) {
		assert.Regexp(t, name, op.OperationID)
		assert.False(t, seen[op.OperationID], "operationId %s is used twice", op.OperationID)
		seen[op.OperationID] = true
		assert.Len(t, op.Tags, 1)
		assert.NotEmpty(t, op.Summary)
		if assert.NotNil(t, op.Responses.Default(), "no default response") {
			assert.Equal(t, "#/components/responses/Error", op.Responses.Default().Ref)
		}
		if method == http.MethodDelete || method == http.MethodGet {
			assert.Nil(t, op.RequestBody, "%s must not have a body", method)
		}
	})
}

func TestDocument_OnlyAuthConfigIsPublic(t *testing.T) {
	document := load(t)
	assert.NotEmpty(t, document.Security)
	eachOperation(t, func(t *testing.T, _ string, op *openapi3.Operation) {
		if op.OperationID == "getAuthConfig" {
			require.NotNil(t, op.Security)
			assert.Empty(t, *op.Security)
			return
		}
		assert.Nil(t, op.Security, "must use the document's security")
	})
}

func TestDocument_ListsUseTheEnvelope(t *testing.T) {
	eachOperation(t, func(t *testing.T, _ string, op *openapi3.Operation) {
		if !strings.HasPrefix(op.OperationID, "list") {
			return
		}
		schema := op.Responses.Value("200").Value.Content["application/json"].Schema.Value
		require.Len(t, schema.AllOf, 2)
		assert.Equal(t, "#/components/schemas/PageInfo", schema.AllOf[0].Ref)
		assert.Equal(t, []string{"items"}, schema.AllOf[1].Value.Required)
	})
}

func TestDocument_RequestBodiesAreClosedAndLimited(t *testing.T) {
	eachOperation(t, func(t *testing.T, _ string, op *openapi3.Operation) {
		if op.RequestBody == nil {
			return
		}
		assertLimited(t, "body", op.RequestBody.Value.Content["application/json"].Schema)
	})
}

// assertLimited checks that a schema of a request body accepts neither unknown
// properties nor text of any length.
func assertLimited(t *testing.T, path string, ref *openapi3.SchemaRef) {
	t.Helper()
	schema := ref.Value
	if ref.Ref == "#/components/schemas/EnvironmentSettingsInput" {
		return // read and limited by the server, see its description
	}
	for _, part := range schema.AllOf {
		assertLimited(t, path, part)
	}
	switch {
	case schema.Type.Is("string"):
		limited := schema.MaxLength != nil || len(schema.Enum) > 0 || schema.Format == "uuid"
		assert.True(t, limited, "%s has no maxLength", path)
	case schema.Type.Is("array"):
		assert.NotNil(t, schema.MaxItems, "%s has no maxItems", path)
		assertLimited(t, path+"[]", schema.Items)
	case schema.Type.Is("object"):
		if values := schema.AdditionalProperties.Schema; values != nil {
			assert.NotNil(t, schema.MaxProps, "%s has no maxProperties", path)
			assertLimited(t, path+".*", values)
		} else if assert.NotNil(t, schema.AdditionalProperties.Has, "%s is open", path) {
			assert.False(t, *schema.AdditionalProperties.Has, "%s is open", path)
		}
	}
	for name, property := range schema.Properties {
		assertLimited(t, path+"."+name, property)
	}
}

// The validator does not look at "format: uuid"; the generated code refuses
// malformed IDs when it decodes them.
func TestDocument_ValidatesRequests(t *testing.T) {
	const (
		instance    = "/api/v1/instances/" + testID
		environment = "/api/v1/admin/environments/" + testID
		create      = `"engine":"dragonfly","name":"session-store","environmentId":"` + testID + `","teamId":"` + testID +
			`","costCenterId":"` + testID + `","version":"2.2.1","memoryMb":8192,"replicas":2`
	)
	config := func(entries int, value string) string {
		settings := map[string]string{}
		for i := range entries {
			settings["key-"+strings.Repeat("x", i)] = value
		}
		text, err := json.Marshal(map[string]any{"config": settings})
		require.NoError(t, err)
		return string(text)
	}
	tests := map[string]struct {
		method, path, body string
		valid              bool
	}{
		"list with filters":        {"GET", "/api/v1/instances?status=ready&status=failed&sort=-memoryMb&pageSize=100", "", true},
		"unknown status":           {"GET", "/api/v1/instances?status=happy", "", false},
		"unknown sort":             {"GET", "/api/v1/instances?sort=color", "", false},
		"page too large":           {"GET", "/api/v1/instances?pageSize=101", "", false},
		"wait too long":            {"GET", "/api/v1/operations/" + testID + "?wait=31", "", false},
		"create":                   {"POST", "/api/v1/instances", `{` + create + `,"dragonfly":{"shards":4,"snapshot":{"cron":"0 */6 * * *","storageGb":null},"tieringStorageGb":null}}`, true},
		"create, null options":     {"POST", "/api/v1/instances", `{` + create + `,"dragonfly":null}`, true},
		"create without name":      {"POST", "/api/v1/instances", strings.Replace(`{`+create+`}`, `"name":"session-store",`, "", 1), false},
		"create, unknown engine":   {"POST", "/api/v1/instances", strings.Replace(`{`+create+`}`, "dragonfly", "valkey", 1), false},
		"create, unknown option":   {"POST", "/api/v1/instances", `{` + create + `,"dragonfly":{"shards":4,"threads":4}}`, false},
		"update nothing":           {"PUT", instance, `{}`, true},
		"update, null property":    {"PUT", instance, `{"version":null}`, false},
		"update, immutable name":   {"PUT", instance, `{"name":"other"}`, false},
		"update, 32 settings":      {"PUT", instance, config(32, "1"), true},
		"update, 33 settings":      {"PUT", instance, config(33, "1"), false},
		"update, long setting":     {"PUT", instance, config(1, strings.Repeat("x", 257)), false},
		"update, two-line value":   {"PUT", instance, config(1, "yes\nrequirepass x"), false},
		"longest reason":           {"PUT", instance, `{"reason":"` + strings.Repeat("é", 500) + `"}`, true},
		"reason too long":          {"PUT", instance, `{"reason":"` + strings.Repeat("é", 501) + `"}`, false},
		"clear the team":           {"PUT", instance + "/assignment", `{"teamId":null}`, true},
		"flush one database":       {"POST", instance + "/operations", `{"kind":"flush","params":{"db":0},"confirmName":"x"}`, true},
		"flush database 16":        {"POST", instance + "/operations", `{"kind":"flush","params":{"db":16},"confirmName":"x"}`, false},
		"reveal as an operation":   {"POST", instance + "/operations", `{"kind":"reveal_credentials"}`, false},
		"reject without comment":   {"POST", "/api/v1/change-requests/" + testID + "/reject", `{"comment":""}`, false},
		"immutable admin field":    {"PATCH", "/api/v1/admin/cost-centers/" + testID, `{"code":"CC-2"}`, true},
		"clear a limit":            {"PATCH", "/api/v1/admin/config-keys/" + testID, `{"max":null}`, true},
		"partial settings":         {"PUT", environment, `{"settings":{"redis":{"enabled":true}}}`, true},
		"settings that are a list": {"PUT", environment, `{"settings":[]}`, false},
	}
	router, err := legacy.NewRouter(load(t))
	require.NoError(t, err)
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			err := validate(t, router, tt.method, tt.path, tt.body)
			if tt.valid {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}

func validate(t *testing.T, router routers.Router, method, path, body string) error {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	route, params, err := router.FindRoute(request)
	require.NoError(t, err)
	return openapi3filter.ValidateRequest(t.Context(), &openapi3filter.RequestValidationInput{
		Request: request, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
	})
}
