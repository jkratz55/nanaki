package integration

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	lua "github.com/yuin/gopher-lua"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/charttest"
)

const argocdExamples = "../../deploy/argocd"

// healthOf runs one of the scripts on a resource, as Argo CD does.
func healthOf(t *testing.T, script, resource string) (status, message string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(argocdExamples, "health", script))
	require.NoError(t, err)
	var object map[string]any
	require.NoError(t, yaml.UnmarshalStrict([]byte(resource), &object))
	state := lua.NewState()
	defer state.Close()
	state.SetGlobal("obj", toLua(state, object))
	require.NoError(t, state.DoString(string(content)))
	health, isTable := state.Get(-1).(*lua.LTable)
	require.True(t, isTable, "it returns a table")
	return lua.LVAsString(health.RawGetString("status")), lua.LVAsString(health.RawGetString("message"))
}

func toLua(state *lua.LState, value any) lua.LValue {
	switch value := value.(type) {
	case map[string]any:
		table := state.NewTable()
		for key, inner := range value {
			table.RawSetString(key, toLua(state, inner))
		}
		return table
	case []any:
		table := state.NewTable()
		for _, inner := range value {
			table.Append(toLua(state, inner))
		}
		return table
	case string:
		return lua.LString(value)
	case float64:
		return lua.LNumber(value)
	case bool:
		return lua.LBool(value)
	default:
		return lua.LNil
	}
}

func TestArgoCD_HealthChecks(t *testing.T) {
	tests := []struct{ script, resource, status, message string }{
		{"redis-instance.lua", `{metadata: {generation: 1}}`, "Progressing", "Waiting for the Controller"},
		{"redis-instance.lua", `{metadata: {generation: 1}, status: {phase: Pending, observedGeneration: 1}}`, "Progressing", "Waiting for the Controller"},
		{
			"redis-instance.lua",
			`{metadata: {generation: 2}, status: {phase: Ready, observedGeneration: 1, conditions: [{type: Ready, status: "True"}]}}`,
			"Progressing", "Waiting for the Controller",
		},
		{
			"redis-instance.lua",
			`{metadata: {generation: 2}, status: {phase: Failed, observedGeneration: 1, conditions: [{type: Ready, status: "False", message: "spec is invalid"}]}}`,
			"Degraded", "spec is invalid",
		},
		{
			"redis-instance.lua",
			`{metadata: {generation: 2}, status: {phase: Ready, observedGeneration: 2, conditions: [{type: Available, status: "True"}, {type: Ready, status: "True"}]}}`,
			"Healthy", "",
		},
		{
			"redis-instance.lua",
			`{metadata: {generation: 2}, status: {phase: Updating, observedGeneration: 2, conditions: [{type: Ready, status: "False", message: "1 of 3"}]}}`,
			"Progressing", "1 of 3",
		},
		{
			"redis-instance.lua",
			`{metadata: {generation: 2}, status: {phase: Degraded, observedGeneration: 2, conditions: [{type: Ready, status: "False", message: "no master"}]}}`,
			"Degraded", "no master",
		},
		{"instance-credential.lua", `{metadata: {generation: 1}}`, "Progressing", "Waiting for the Controller"},
		{"instance-credential.lua", `{metadata: {generation: 1}, status: {observedGeneration: 1, conditions: [{type: Ready, status: "True"}]}}`, "Healthy", ""},
		{
			"instance-credential.lua",
			`{metadata: {generation: 1}, status: {observedGeneration: 1, conditions: [{type: Ready, status: "False", reason: Pending}]}}`, "Progressing", "",
		},
		{
			"instance-credential.lua",
			`{metadata: {generation: 1}, status: {observedGeneration: 1, conditions: [{type: Ready, status: "False", reason: Forbidden, message: "no role"}]}}`,
			"Degraded", "no role",
		},
		{
			"instance-credential.lua",
			`{metadata: {generation: 1}, status: {observedGeneration: 1, conditions: [{type: Ready, status: "False", reason: SecretOwnedByOther, message: "taken"}]}}`,
			"Degraded", "taken",
		},
		{"dragonfly.lua", `{}`, "Progressing", "Waiting for the Dragonfly operator"},
		{"dragonfly.lua", `{status: {phase: Configuring}}`, "Progressing", "Configuring"},
		{"dragonfly.lua", `{status: {phase: Ready}}`, "Healthy", ""},
		{"dragonfly.lua", `{status: {phase: ready}}`, "Healthy", ""},
		{"dragonfly.lua", `{status: {phase: NotReady}}`, "Degraded", "The operator reports that the instance is not ready"},
	}
	for _, test := range tests {
		status, message := healthOf(t, test.script, test.resource)
		assert.Equal(t, test.status, status, "%s %s", test.script, test.resource)
		assert.Equal(t, test.message, message, "%s %s", test.script, test.resource)
	}
}

func TestArgoCD_LeavesTheRequestsOfTheAgentAlone(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(argocdExamples, "fleet.application.example.yaml"))
	require.NoError(t, err)
	for _, annotation := range []string{
		naming.AnnotationRestartRequestedAt, naming.AnnotationRotateRequestedAt, naming.AnnotationRestartedAt, naming.AnnotationTLSReloadedHash,
	} {
		assert.Contains(t, string(content), `annotations["`+annotation+`"]`)
	}
	assert.NotContains(t, string(content), "- Replace=true")
}

func TestArgoCD_AllowsWhatNanakiWrites(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(argocdExamples, "fleet.appproject.example.yaml"))
	require.NoError(t, err)
	var project struct {
		Spec struct {
			NamespaceResourceWhitelist []struct{ Group, Kind string }
		}
	}
	require.NoError(t, yaml.Unmarshal(content, &project))
	allowed := map[string]bool{}
	for _, kind := range project.Spec.NamespaceResourceWhitelist {
		allowed[kind.Group+"/"+kind.Kind] = true
	}
	files, err := filepath.Glob("../fixtures/manifests/*/*.yaml")
	require.NoError(t, err)
	more, err := filepath.Glob("../fixtures/manifests/*.yaml")
	require.NoError(t, err)
	files = append(files, more...)
	require.NotEmpty(t, files)
	seen := map[string]bool{}
	for _, file := range files {
		content, err := os.ReadFile(file)
		require.NoError(t, err)
		for _, object := range charttest.Parse(t, file, string(content)) {
			kind := object.GroupVersionKind()
			assert.True(t, allowed[kind.Group+"/"+kind.Kind], "%s: %s", file, kind)
			seen[kind.Kind] = true
		}
	}
	assert.True(t, seen["Dragonfly"] && seen["RedisInstance"], "the manifests are examples of everything")
}
