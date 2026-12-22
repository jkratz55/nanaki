package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

// The operator refuses resources that set labels it manages.
func TestDragonflyOwnedLabels_LeaveTheOperatorsAlone(t *testing.T) {
	primary, err := dragonflyResource(full(instancespec.EngineDragonfly))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		naming.LabelInstance: "session-store", naming.LabelEngine: "dragonfly",
	}, primary.Spec.OwnedObjectsMetadata.Labels)
	for _, labels := range []map[string]string{primary.Spec.OwnedObjectsMetadata.Labels, primary.Spec.PodMetadata.Labels} {
		for key := range labels {
			assert.Contains(t, key, naming.Domain+"/")
		}
	}
}

func TestDragonflyArgs(t *testing.T) {
	options := instancespec.DragonflyOptions{Shards: 2}
	assert.Equal(t, []string{"--proactor_threads=2"}, dragonflyArgs(options, nil))

	options.Snapshot = &instancespec.SnapshotOptions{}
	config := map[string]string{"dbnum": "4", "cache_mode": "true", "aaa": "", "zzz": "a b=c"}
	assert.Equal(t, []string{
		"--proactor_threads=2", "--dbfilename=snapshot", "--aaa=", "--cache_mode=true", "--dbnum=4", "--zzz=a b=c",
	}, dragonflyArgs(options, config))
}

// Without a schedule, Dragonfly still saves when a pod stops, which takes time.
func TestSnapshotGracePeriod_AlsoWithoutASchedule(t *testing.T) {
	in := full(instancespec.EngineDragonfly)
	in.spec.Dragonfly.Snapshot.Cron = ""
	text := string(mustRender(t, in))
	assert.NotContains(t, text, "\n    cron:")
	assert.Contains(t, text, "terminationGracePeriodSeconds: 300")
	assert.Contains(t, text, "--dbfilename=snapshot")
	assert.Contains(t, text, "storage: 16Gi")
}
