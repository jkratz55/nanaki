package engine

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/instancespec"
)

func TestDiagnosticParams_Check(t *testing.T) {
	everything := DiagnosticParams{
		Pod: "a", Count: new(1), Event: "command", Container: "redis", TailLines: new(1), Previous: new(false),
	}
	tests := []struct {
		name       string
		diagnostic Diagnostic
		params     DiagnosticParams
		want       []string // names
	}{
		{"nothing", DiagnosticInfo, DiagnosticParams{}, nil},
		{"another pod", DiagnosticConfig, DiagnosticParams{Pod: "a"}, nil},
		{"limits", DiagnosticSlowlog, DiagnosticParams{Count: new(128)}, nil},
		{"too few", DiagnosticSlowlog, DiagnosticParams{Count: new(0)}, []string{"count"}},
		{"too many", DiagnosticSlowlog, DiagnosticParams{Count: new(129)}, []string{"count"}},
		{"slow log with everything", DiagnosticSlowlog, everything, []string{"event", "container", "tailLines", "previous"}},
		{"latency with everything", DiagnosticLatency, everything, []string{"count", "container", "tailLines", "previous"}},
		{"long event", DiagnosticLatency, DiagnosticParams{Event: strings.Repeat("x", 101)}, []string{"event"}},
		{"logs with everything", DiagnosticLogs, everything, []string{"count", "event"}},
		{"logs of no pod", DiagnosticLogs, DiagnosticParams{}, []string{"pod"}},
		{"most lines", DiagnosticLogs, DiagnosticParams{Pod: "a", TailLines: new(1000)}, nil},
		{"too many lines", DiagnosticLogs, DiagnosticParams{Pod: "a", TailLines: new(1001)}, []string{"tailLines"}},
		{"ping is for all pods", DiagnosticPing, DiagnosticParams{Pod: "a"}, []string{"pod"}},
		{"so are events", DiagnosticEvents, DiagnosticParams{Pod: "a"}, []string{"pod"}},
		{"any Sentinel will do", DiagnosticSentinel, DiagnosticParams{Pod: "a"}, []string{"pod"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var names []string
			for _, wrong := range tt.params.Check(tt.diagnostic) {
				names = append(names, wrong.Name)
				assert.Equal(t, tt.name == "logs of no pod", wrong.IsMissing)
				assert.Contains(t, wrong.Error(), wrong.Name+" ")
			}
			assert.Equal(t, tt.want, names)
		})
	}
	for diagnostic := range diagnosticParams {
		assert.True(t, SupportsDiagnostic(instancespec.EngineRedis, diagnostic), diagnostic)
	}
}
