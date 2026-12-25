package integration

import (
	"io/fs"
	"iter"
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

// sources returns the content of all Go files except tests.
func sources(t *testing.T) iter.Seq[string] {
	t.Helper()
	return func(yield func(string) bool) {
		root := os.DirFS("../../internal")
		require.NoError(t, fs.WalkDir(root, ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			content, err := fs.ReadFile(root, path)
			if err == nil && !yield(string(content)) {
				return fs.SkipAll
			}
			return err
		}))
	}
}

// metricsInCode returns the names of all metrics, sorted.
func metricsInCode(t *testing.T) (names []string) {
	t.Helper()
	declared := regexp.MustCompile(`"(` + metricName.String() + `)"`)
	for source := range sources(t) {
		for _, match := range declared.FindAllStringSubmatch(source, -1) {
			names = append(names, match[1])
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(content)
}

// "make lint" tests what the alerts do (deploy/prometheus/alerts_test.yaml), but with metrics
// that need not exist.
func TestAlerts_KnowTheMetrics(t *testing.T) {
	alerts := read(t, "../../deploy/prometheus/cluster-alerts.yaml") + read(t, "../../deploy/prometheus/portal-alerts.yaml")
	names := metricName.FindAllString(alerts, -1)
	require.NotEmpty(t, names)
	assert.Subset(t, metricsInCode(t), names, "an alert would never fire")

	known := []v1alpha1.RedisInstancePhase{
		v1alpha1.PhasePending, v1alpha1.PhaseProvisioning, v1alpha1.PhaseReady, v1alpha1.PhaseUpdating,
		v1alpha1.PhaseDegraded, v1alpha1.PhaseFailed, v1alpha1.PhaseTerminating,
	}
	for _, match := range regexp.MustCompile(`phase=~?"([^"]+)"`).FindAllStringSubmatch(alerts, -1) {
		for phase := range strings.SplitSeq(match[1], "|") {
			assert.Contains(t, known, v1alpha1.RedisInstancePhase(phase))
		}
	}
	runbooks := read(t, "../../docs/runbooks.md")
	tests := read(t, "../../deploy/prometheus/alerts_test.yaml")
	for _, match := range regexp.MustCompile(`alert: (\w+)`).FindAllStringSubmatch(alerts, -1) {
		assert.Contains(t, runbooks, "| "+match[1]+" | [", "nobody knows what to do")
		assert.Contains(t, tests, match[1], "it has no test")
	}
}

func TestRunbooks_KnowTheJobs(t *testing.T) {
	code := strings.Join(slices.Collect(sources(t)), "\n") + read(t, "../../cmd/portal/fleet.go")
	section, _, _ := strings.Cut(strings.SplitAfter(read(t, "../../docs/runbooks.md"), "| Job | What stops |")[1], "\n\n")
	names := regexp.MustCompile("`([a-z-]+)`").FindAllStringSubmatch(section, -1)
	require.NotEmpty(t, names)
	for _, name := range names {
		assert.Contains(t, code, `"`+name[1]+`"`)
	}
}

// Prometheus adds these labels to say where a metric comes from, and renames ours if they are
// called the same. An alert that uses them would then look at the wrong ones.
func TestMetrics_HaveNoLabelsOfPrometheus(t *testing.T) {
	reserved := []string{"job", "instance", "namespace", "pod", "container", "service", "endpoint", "node"}
	labels := regexp.MustCompile(`\[\]string\{((?:"[a-z_]+"(?:, )?)+)\}(?:, nil)?\)`)
	found := 0
	for source := range sources(t) {
		if !strings.Contains(source, "client_golang/prometheus") {
			continue
		}
		for _, match := range labels.FindAllStringSubmatch(source, -1) {
			found++
			for label := range strings.SplitSeq(match[1], ", ") {
				assert.NotContains(t, reserved, strings.Trim(label, `"`))
			}
		}
	}
	assert.Greater(t, found, 10)
}

// Whoever builds a dashboard reads the specification (§8.14, §11.11, §18.2).
func TestSpecification_ListsTheMetrics(t *testing.T) {
	names := metricName.FindAllString(read(t, "../../SPEC.md"), -1)
	slices.Sort(names)
	assert.Equal(t, metricsInCode(t), slices.Compact(names))
}
