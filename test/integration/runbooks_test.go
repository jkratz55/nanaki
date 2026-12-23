package integration

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunbooks_KnowTheMetrics(t *testing.T) {
	runbooks, err := os.ReadFile("../../docs/runbooks.md")
	require.NoError(t, err)
	sources := os.DirFS("../../internal")
	var code strings.Builder
	require.NoError(t, fs.WalkDir(sources, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		content, err := fs.ReadFile(sources, path)
		code.Write(content)
		return err
	}))
	names := regexp.MustCompile(`nanaki_(portal|agent|controller|redisinstance)_[a-z_]+`).FindAllString(string(runbooks), -1)
	require.NotEmpty(t, names)
	for _, name := range names {
		assert.Contains(t, code.String(), `"`+name+`"`, "an alert would never fire")
	}
}
