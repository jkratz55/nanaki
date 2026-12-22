package inventory

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

// kindNames are the kinds as the Portal's API names them too.
var kindNames = map[agentpb.ResourceKind]string{
	agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE:   "redis_instance",
	agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE: "redis_ha_release",
	agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY:        "dragonfly",
}

// KindName returns what metrics call a kind of instance.
func KindName(kind agentpb.ResourceKind) string { return kindNames[kind] }

func newInstanceCounts(registerer prometheus.Registerer) *prometheus.GaugeVec {
	counts := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "nanaki_agent_instances", Help: "Instances in the cluster by kind.",
	}, []string{"kind"})
	registerer.MustRegister(counts)
	return counts
}
