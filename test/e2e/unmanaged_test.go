package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/portal"
	"github.com/jkratz55/nanaki/test/e2e/stack"
)

// TestUnmanaged_CanBeOperated covers the suite "Unmanaged discovery".
func TestUnmanaged_CanBeOperated(t *testing.T) {
	t.Parallel()
	s := stack.Use(t)
	namespace := "legacy-" + s.Run
	object := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}
	require.NoError(t, s.Kube.Create(t.Context(), object))
	t.Cleanup(func() { assert.NoError(t, s.Kube.Delete(context.WithoutCancel(t.Context()), object)) })
	redisName, dragonflyName := "old-redis-"+s.Run, "old-dragon-"+s.Run
	release, err := s.Render(t.Context(), "internal/controller/chart/embedded/redis-ha", redisName, namespace,
		"fullnameOverride="+redisName, "haproxy.enabled=true", "auth=true", "redisPassword=made-up", "persistentVolume.size=1Gi")
	require.NoError(t, err)
	require.NoError(t, s.Apply(t.Context(), release+`
---
apiVersion: dragonflydb.io/v1alpha1
kind: Dragonfly
metadata: {name: `+dragonflyName+`, namespace: `+namespace+`}
spec:
  replicas: 2
  args: [--proactor_threads=1]
  resources: {requests: {cpu: 100m, memory: 512Mi}, limits: {memory: 512Mi}}
`))

	for _, name := range []string{redisName, dragonflyName} {
		instance := s.Adopt(t, name, 2*time.Minute)
		found := instance.AwaitReady(t)
		assert.False(t, found.Managed)
		assert.Equal(t, namespace, found.Namespace)

		ping, isPing := instance.Diagnose(t, apiclient.DiagnosticKindPing).(apiclient.PingDiagnostic)
		require.True(t, isPing)
		assert.NotEmpty(t, ping.Data.Pods)
		for _, pod := range ping.Data.Pods {
			assert.True(t, pod.Reachable, pod.Pod)
		}
		flush := instance.Conclude(t, instance.Begin(t, apiclient.CreateOperationRequestKindFlush, nil).ID)
		if name == redisName { // The defaults of the chart disable the command.
			require.NotNil(t, flush.ErrorCode)
			assert.Equal(t, "command_disabled", *flush.ErrorCode)
		} else {
			assert.Equal(t, apiclient.OperationStatusSucceeded, flush.Status)
		}
		restart := instance.Operate(t, apiclient.CreateOperationRequestKindRestart, nil)
		result, err := restart.Result.AsRestartResult()
		require.NoError(t, err)
		assert.Equal(t, len(ping.Data.Pods), result.PodsRestarted)

		_, err = portal.Read[apiclient.InstanceChange](s.Administrator.UpdateInstance(t.Context(), instance.ID,
			&apiclient.UpdateInstanceParams{IfMatch: new(`"none"`)}, apiclient.UpdateInstanceRequest{MemoryMb: new(1024)}))
		assert.Equal(t, apiclient.ErrorCodeNotManaged, portal.CodeOf(err), err)
		_, err = portal.Read[apiclient.InstanceDeletion](s.Administrator.DeleteInstance(t.Context(), instance.ID,
			apiclient.DeleteInstanceRequest{ConfirmName: name}))
		assert.Equal(t, apiclient.ErrorCodeNotManaged, portal.CodeOf(err), err)
	}
}
