package foreignapi

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"
)

// ErrCapabilitiesChanged is returned by CapabilityMonitor.Start.
var ErrCapabilitiesChanged = errors.New("the capabilities of the cluster have changed")

// CapabilityMonitor notices when Kubernetes was upgraded or one of the other projects
// was installed or removed. Watches are set up once, so a program has to start again
// then. C describes what the program needs to know about its cluster.
type CapabilityMonitor[C comparable] struct {
	discover func() (C, error)
	known    C
	interval time.Duration
	logger   *zap.Logger
}

// NewCapabilityMonitor returns a monitor that compares what discover returns with known.
func NewCapabilityMonitor[C comparable](
	discover func() (C, error), known C, interval time.Duration, logger *zap.Logger,
) *CapabilityMonitor[C] {
	return &CapabilityMonitor[C]{discover: discover, known: known, interval: interval, logger: logger.Named("capabilities")}
}

// Start checks regularly until ctx ends. It returns ErrCapabilitiesChanged as
// soon as there is a difference. An API server that does not answer is not one.
func (m *CapabilityMonitor[C]) Start(ctx context.Context) error {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		current, err := m.discover()
		if err != nil {
			m.logger.Warn("cannot check the capabilities of the cluster", zap.Error(err))
			continue
		}
		if current != m.known {
			m.logger.Info("the capabilities of the cluster have changed", zap.Any("before", m.known), zap.Any("after", current))
			return ErrCapabilitiesChanged
		}
	}
}

// NeedLeaderElection makes the monitor run in every replica of the Controller.
func (*CapabilityMonitor[C]) NeedLeaderElection() bool { return false }
