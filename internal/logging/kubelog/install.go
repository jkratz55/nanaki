package kubelog

import (
	"github.com/go-logr/zapr"
	"go.uber.org/zap"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

// Install makes logger the destination for both of the Kubernetes libraries'
// logging systems: logr, used by controller-runtime, and klog, used by client-go.
//
// It changes process-wide state in those libraries. Call it once, from main,
// before creating a manager or a client.
func Install(logger *zap.Logger) {
	bridge := zapr.NewLogger(logger)
	log.SetLogger(bridge)
	klog.SetLogger(bridge)
}
