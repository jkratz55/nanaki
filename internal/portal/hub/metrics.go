package hub

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"google.golang.org/protobuf/proto"
)

// outcome is what became of an attempt to connect.
type outcome string

const (
	outcomeAccepted   outcome = "accepted"
	outcomeRejected   outcome = "rejected"
	outcomeSuperseded outcome = "superseded" // accepted before, and now replaced
)

// direction is where a message goes, as seen from the Portal.
type direction string

const (
	received direction = "received"
	sent     direction = "sent"
)

// metrics are the Prometheus metrics about Agents (SPEC §18.2).
type metrics struct {
	connected prometheus.Gauge
	sessions  *prometheus.CounterVec
	messages  *prometheus.CounterVec
}

func newMetrics(registerer prometheus.Registerer) *metrics {
	factory := promauto.With(registerer)
	return &metrics{
		connected: factory.NewGauge(prometheus.GaugeOpts{
			Name: "nanaki_portal_agents_connected", Help: "Agents connected to this replica.",
		}),
		sessions: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_portal_agent_sessions_total",
			Help: "Connections of Agents, by outcome (accepted, rejected, superseded).",
		}, []string{"outcome"}),
		messages: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_portal_agent_messages_total", Help: "Messages exchanged with Agents.",
		}, []string{"type", "direction"}),
	}
}

func (m *metrics) countSession(o outcome) {
	m.sessions.WithLabelValues(string(o)).Inc()
}

func (m *metrics) countMessage(message proto.Message, d direction) {
	m.messages.WithLabelValues(typeOf(message), string(d)).Inc()
}

// typeOf returns which body an AgentMessage or PortalMessage has. A newer Agent may
// send some that this Portal does not know.
func typeOf(message proto.Message) string {
	reflected := message.ProtoReflect()
	body := reflected.WhichOneof(reflected.Descriptor().Oneofs().ByName("body"))
	if body == nil {
		return "unknown"
	}
	return string(body.Name())
}
