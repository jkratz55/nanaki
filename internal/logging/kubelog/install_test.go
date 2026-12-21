package kubelog

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

// Install changes global state and controller-runtime honours only the first
// call, so everything is asserted in one test.
func TestInstall_RoutesBothLibraries(t *testing.T) {
	core, logs := observer.New(zapcore.InfoLevel)

	Install(zap.New(core))

	log.Log.WithName("manager").Info("starting", "workers", 4)
	klog.InfoS("watch closed", "resource", "pods")
	klog.ErrorS(errors.New("connection refused"), "list failed")
	klog.Flush()

	starting := logs.FilterMessage("starting").All()
	require.Len(t, starting, 1)
	assert.Equal(t, "manager", starting[0].LoggerName)
	assert.EqualValues(t, 4, starting[0].ContextMap()["workers"])

	require.Len(t, logs.FilterMessage("watch closed").All(), 1)

	failed := logs.FilterMessage("list failed").All()
	require.Len(t, failed, 1)
	assert.Equal(t, zapcore.ErrorLevel, failed[0].Level)
	assert.Equal(t, "connection refused", failed[0].ContextMap()["error"])
}
