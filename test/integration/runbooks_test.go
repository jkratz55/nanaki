package integration

import (
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/api/v1alpha1"
)

var metricName = regexp.MustCompile(`nanaki_(?:portal|agent|controller|redisinstance)_[a-z_]+`)

// metricsInCode returns the names of all metrics, sorted.
func metricsInCode(t *testing.T) (names []string) {
	t.Helper()
	declared := regexp.MustCompile(`"(` + metricName.String() + `)"`)
	sources := os.DirFS("../../internal")
	require.NoError(t, fs.WalkDir(sources, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		content, err := fs.ReadFile(sources, path)
		for _, match := range declared.FindAllStringSubmatch(string(content), -1) {
			names = append(names, match[1])
		}
		return err
	}))
	slices.Sort(names)
	return slices.Compact(names)
}

func TestRunbooks_KnowTheMetrics(t *testing.T) {
	runbooks, err := os.ReadFile("../../docs/runbooks.md")
	require.NoError(t, err)
	names := metricName.FindAllString(string(runbooks), -1)
	require.NotEmpty(t, names)
	assert.Subset(t, metricsInCode(t), names, "an alert would never fire")

	known := []v1alpha1.RedisInstancePhase{
		v1alpha1.PhasePending, v1alpha1.PhaseProvisioning, v1alpha1.PhaseReady, v1alpha1.PhaseUpdating,
		v1alpha1.PhaseDegraded, v1alpha1.PhaseFailed, v1alpha1.PhaseTerminating,
	}
	for _, match := range regexp.MustCompile(`phase=~?"([^"]+)"`).FindAllStringSubmatch(string(runbooks), -1) {
		for phase := range strings.SplitSeq(match[1], "|") {
			assert.Contains(t, known, v1alpha1.RedisInstancePhase(phase))
		}
	}
}

// Whoever builds a dashboard reads the specification (§8.14, §11.11, §18.2).
func TestSpecification_ListsTheMetrics(t *testing.T) {
	specification, err := os.ReadFile("../../SPEC.md")
	require.NoError(t, err)
	names := metricName.FindAllString(string(specification), -1)
	slices.Sort(names)
	assert.Equal(t, metricsInCode(t), slices.Compact(names))
}
