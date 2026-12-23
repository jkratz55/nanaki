package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewInstanceMetricsCommand(t *testing.T) {
	series := func(values ...float64) apiclient.MetricSeries {
		all := apiclient.MetricSeries{nil}
		for _, value := range values {
			all = append(all, &value)
		}
		return append(all, nil)
	}
	metrics := apiclient.InstanceMetrics{Timestamps: []int64{1, 2, 3, 4}, StepSeconds: 30}
	all := &metrics.Series
	for _, one := range []*apiclient.MetricSeries{
		&all.UsedMemoryBytes, &all.UsedMemoryBytesMax, &all.MaxMemoryBytes, &all.RssBytes, &all.ConnectedClients, &all.ConnectedClientsMax,
		&all.BlockedClients, &all.OpsPerSec, &all.HitRate, &all.Keys, &all.EvictedKeysPerSec, &all.ExpiredKeysPerSec, &all.NetInputBytesPerSec,
		&all.NetOutputBytesPerSec, &all.CPUCoresUsed, &all.MaxReplicationLagBytes, &all.MaxReplicationLagBytesMax, &all.ConnectedReplicas,
		&all.RejectedConnectionsPerSec, &all.MemFragmentationRatio, &all.Reachable,
	} {
		*one = series()
	}
	all.UsedMemoryBytes, all.UsedMemoryBytesMax = series(1<<30, 3<<30), series(2<<30, 4<<30)
	all.HitRate, all.OpsPerSec = series(0.5, 0.975), series(100, 50.128)
	portal := portalWith(t, clitest.Redis())
	portal.Answer("GET "+instancePath+"/metrics", 200, metrics)
	result := clitest.NewSignedInTerminal(t, portal).Run("instance", "metrics", "orders", "--range", "6h")
	assert.Zero(t, result.Code, result.Err)
	assert.Equal(t, "range=6h", portal.Only("GET "+instancePath+"/metrics").Query.Encode())
	assert.Regexp(t, `(?m)^memory used by data +3 GiB +1 GiB +2 GiB +4 GiB$`, result.Out)
	assert.Regexp(t, `(?m)^hit rate +97\.5% +50% +73\.8% +97\.5%$`, result.Out)
	assert.Regexp(t, `(?m)^operations +50\.13/s +50\.13/s +75\.06/s +100/s$`, result.Out)
	assert.Regexp(t, `(?m)^keys +- +- +- +-$`, result.Out)
}
