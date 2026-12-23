package cli_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"sigs.k8s.io/yaml"

	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestRun_AnswersMistakes(t *testing.T) {
	terminal := clitest.NewTerminal(t)
	for _, arguments := range [][]string{
		{"nonsense"},
		{"instance", "nonsense"},
		{"instance", "get"},
		{"instance", "get", "a/b", "c"},
		{"instance", "list", "--nonsense"},
		{"instance", "list", "--status", "nonsense"},
		{"instance", "list", "--engine", "memcached"},
		{"instance", "create", "redis", "--name", "orders"},
		{"instance", "credentials", "orders", "--field", "nonsense"},
		{"instance", "diagnose", "orders", "nonsense"},
		{"instance", "metrics", "orders", "--range", "1y"},
		{"instance", "update", "orders"},
		{"change", "list", "--limit", "0"},
		{"change", "get", "orders"},
		{"whoami", "-o", "xml"},
	} {
		result := terminal.Run(arguments...)
		assert.Equal(t, 2, result.Code, "%v: %s", arguments, result.Err)
		assert.Contains(t, result.Err, "Error: ")
		assert.Empty(t, result.Out)
	}
}

func TestRun_ExplainsItself(t *testing.T) {
	terminal := clitest.NewTerminal(t)
	for _, arguments := range [][]string{{}, {"--help"}, {"instance"}, {"--version"}, {"completion", "bash"}} {
		result := terminal.Run(arguments...)
		assert.Zero(t, result.Code, arguments)
		assert.Contains(t, result.Out, "nanaki")
		assert.Empty(t, result.Err)
	}
}

func TestRun_LogsWithoutDisturbingTheResult(t *testing.T) {
	portal := clitest.NewPortal(t)
	portal.Answer("GET /me", 200, clitest.Me())
	terminal := clitest.NewSignedInTerminal(t, portal)
	assert.Equal(t, terminal.Run("whoami").Out, terminal.Run("whoami", "--debug").Out)
}

func TestRun_CompletesValues(t *testing.T) {
	terminal := clitest.NewTerminal(t)
	assert.Contains(t, terminal.Run("__complete", "whoami", "-o", "").Out, "table\njson\nyaml\n")
	assert.Contains(t, terminal.Run("__complete", "instance", "diagnose", "orders", "").Out, "memory-doctor\n")
	assert.Contains(t, terminal.Run("__complete", "instance", "list", "--engine", "").Out, "redis\ndragonfly\n")
}

func TestRun_WritesWhatThePortalHasAnswered(t *testing.T) {
	portal := clitest.NewPortal(t)
	// A later version may answer with more than this one knows.
	answer := map[string]any{
		"user": map[string]any{
			"id": clitest.InstanceID, "email": "dev@example.com", "name": "yes", "isAdmin": false, "favoriteNumber": 9007199254740993,
		},
		"teams": []any{}, "csrfToken": nil,
	}
	portal.Answer("GET /me", 200, answer)
	terminal := clitest.NewSignedInTerminal(t, portal)
	expected, err := json.Marshal(answer)
	assert.NoError(t, err)

	inJSON := terminal.Run("whoami", "-o", "json").Out
	assert.JSONEq(t, string(expected), inJSON)
	assert.Contains(t, inJSON, `"favoriteNumber": 9007199254740993`)
	inYAML := terminal.Run("whoami", "-o", "yaml").Out
	assert.Contains(t, inYAML, "favoriteNumber: 9007199254740993\n")
	converted, err := yaml.YAMLToJSON([]byte(inYAML))
	assert.NoError(t, err)
	assert.JSONEq(t, string(expected), string(converted))
}

func TestRun_CanBeInterruptedWhileItAsks(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	ctx, cancel := context.WithCancel(t.Context())
	portal.Handle("GET /instances/"+clitest.InstanceID.String(), func(clitest.Request) (int, any) {
		cancel()
		return 200, clitest.Redis()
	})
	result := clitest.NewSignedInTerminal(t, portal).RunWithContext(ctx, "", "instance", "delete", "prod/orders")
	assert.Equal(t, 1, result.Code)
	assert.Contains(t, result.Err, "Interrupted.")
}
