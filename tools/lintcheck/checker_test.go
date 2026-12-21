package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChecker_RunFailsWithoutFixtures(t *testing.T) {
	_, err := Checker{Linter: "unused", Root: t.TempDir()}.Run()

	require.ErrorContains(t, err, "no fixtures")
}

func TestParseReport_KeepsOnlyCheckedLinters(t *testing.T) {
	got, err := parseReport([]byte(`{"Issues":[
		{"FromLinter":"depguard","Pos":{"Filename":"a/a.go","Line":3}},
		{"FromLinter":"revive","Pos":{"Filename":"a/a.go","Line":1}}
	]}`))

	require.NoError(t, err)
	assert.Equal(t, []finding{{linter: "depguard", file: "a/a.go", line: 3}}, got)

	_, err = parseReport([]byte("not JSON"))
	require.Error(t, err)
}

func TestMarkedLines(t *testing.T) {
	got := markedLines("a.go", "package a\n\nimport \"log\" // want depguard\n\nfunc f() {} // want nothing special\n")

	assert.Equal(t, []finding{
		{linter: "depguard", file: "a.go", line: 3},
		{linter: "nothing special", file: "a.go", line: 5},
	}, got)
}

func TestCompare(t *testing.T) {
	shared := finding{linter: "depguard", file: "a.go", line: 3}
	missed := finding{linter: "forbidigo", file: "b.go", line: 7}
	surplus := finding{linter: "forbidigo", file: "c.go", line: 9}

	assert.Empty(t, compare([]finding{shared}, []finding{shared}))
	assert.Equal(t, []string{
		"b.go:7: forbidigo should have reported this line; its rule in .golangci.yml is broken",
		"c.go:9: forbidigo reported a line that is allowed",
	}, compare([]finding{shared, missed}, []finding{shared, surplus}))
}
