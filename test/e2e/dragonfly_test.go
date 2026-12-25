package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/test/e2e/stack"
)

const dragonflyNamespace = "dragonfly"

func TestDragonfly_Lifecycle(t *testing.T) {
	t.Parallel()
	s := stack.Use(t)
	request := stack.NewDragonfly("dragon", 3)
	request.Version, request.TLS = "2.2.0", new(true)
	request.Dragonfly.Snapshot = &apiclient.CreateSnapshotOptions{Cron: "0 3 * * *"}
	instance := s.Provision(t, request)
	instance.AwaitReady(t, stack.HasReplicas(3))
	password := instance.Password(t)
	run := func(password, command string) string {
		answer, err := s.Redis(t.Context(), instance.Access(t, password), command)
		require.NoError(t, err)
		return answer
	}
	require.Equal(t, "OK", run(password, "SET greeting hello"))

	restartAndCheck(t, instance)
	assert.Equal(t, "hello", run(password, "GET greeting"), "the data survives")

	change := instance.Update(t, apiclient.UpdateInstanceRequest{Version: new("2.2.1")})
	s.AwaitChange(t, change.ID, apiclient.ChangeRequestStatusApplied)
	instance.AwaitReady(t, stack.HasVersion("2.2.1"), stack.HasReplicas(3))
	assert.Equal(t, "hello", run(password, "GET greeting"))

	instance.Operate(t, apiclient.CreateOperationRequestKindFlush, nil)
	assert.Equal(t, "0", run(password, "DBSIZE"))

	instance.Operate(t, apiclient.CreateOperationRequestKindRotateCredentials, nil)
	fresh := instance.Password(t)
	assert.NotEqual(t, password, fresh)
	assert.Equal(t, "PONG", run(fresh, "PING"))
	assert.NotEqual(t, "PONG", run(password, "PING"), "new connections need the new password")

	require.Equal(t, "OK", run(fresh, "SET kept yes"))
	change = instance.Update(t, apiclient.UpdateInstanceRequest{Replicas: new(1)})
	s.AwaitChange(t, change.ID, apiclient.ChangeRequestStatusApplied)
	stack.Await(t, 5*time.Minute, "the volumes of the removed pods are gone", func(ctx context.Context) error {
		claims, err := instance.Claims(ctx)
		if err == nil && len(claims) != 1 {
			err = fmt.Errorf("there are %v", claims)
		}
		return err
	})
	instance.AwaitReady(t, stack.HasReplicas(1))
	assert.Equal(t, "yes", run(fresh, "GET kept"), "the data survives also if the master was removed")

	instance.Delete(t, func(found apiclient.InstanceDetail) {
		if found.Status == apiclient.InstanceStatusDeleted {
			assert.NoError(t, s.IsGone(t.Context(), &v1alpha1.InstanceCredential{}, dragonflyNamespace, instance.Name))
		}
	})
	stack.Await(t, 6*time.Minute, "nothing is left", func(ctx context.Context) error {
		claims, err := instance.Claims(ctx)
		if err == nil && len(claims) > 0 {
			err = fmt.Errorf("there are %v", claims)
		}
		return errors.Join(err, s.IsGone(ctx, &corev1.Secret{}, dragonflyNamespace, naming.CertificateSecret(instance.Name)))
	})
}

// restartAndCheck restarts an instance. When the Portal says that this has succeeded, every pod
// must be younger than the request (suite "Restart is real").
func restartAndCheck(t *testing.T, instance *stack.Instance) {
	t.Helper()
	before := instance.Pods(t)
	operation := instance.Begin(t, apiclient.CreateOperationRequestKindRestart, nil)
	finished := instance.Finish(t, operation.ID)
	pods := instance.Pods(t)
	assert.Len(t, pods, len(before))
	for name, pod := range pods {
		assert.NotEqual(t, before[name].UID, pod.UID, name)
		require.NotNil(t, pod.Status.StartTime, name)
		// Kubernetes does not tell fractions of a second.
		assert.False(t, pod.Status.StartTime.Time.Before(operation.CreatedAt.Truncate(time.Second)), name)
	}
	result, err := finished.Result.AsRestartResult()
	require.NoError(t, err)
	assert.Equal(t, len(before), result.PodsRestarted)
	instance.AwaitReady(t, stack.HasReplicas(len(before)))
}

// TestDragonfly_ReloadsItsCertificate covers the suite "Dragonfly TLS reload".
func TestDragonfly_ReloadsItsCertificate(t *testing.T) {
	t.Parallel()
	s := stack.Use(t)
	request := stack.NewDragonfly("reload", 2)
	request.TLS = new(true)
	instance := s.Provision(t, request)
	before := instance.AwaitReady(t, stack.HasReplicas(2), func(found apiclient.InstanceDetail) error {
		if found.Connection.CaPem == nil || found.Connection.CertificateNotAfter == nil {
			return errors.New("the certificate is not known yet")
		}
		return nil
	})
	served := func(ctx context.Context, pod string) (string, error) {
		certificate, err := s.Certificate(ctx, dragonflyNamespace, "pod/"+pod, 6379, before.Connection.Primary.Host, *before.Connection.CaPem)
		if err != nil {
			return "", err
		}
		return certificate.SerialNumber.String(), nil
	}
	pods, serials := instance.Pods(t), map[string]string{}
	for name := range pods {
		serial, err := served(t.Context(), name)
		require.NoError(t, err, "the certificate is valid for the name of the Service")
		serials[name] = serial
	}

	secret := &corev1.Secret{}
	secret.Namespace, secret.Name = dragonflyNamespace, naming.CertificateSecret(instance.Name)
	require.NoError(t, s.Kube.Delete(t.Context(), secret))
	stack.Await(t, 6*time.Minute, "all pods serve the new certificate", func(ctx context.Context) error {
		for name, old := range serials {
			serial, err := served(ctx, name)
			if err != nil {
				return err
			}
			if serial == old {
				return fmt.Errorf("%s serves the old one", name)
			}
		}
		return nil
	})
	for name, pod := range instance.Pods(t) {
		assert.Equal(t, pods[name].UID, pod.UID, "no pod was replaced")
		assert.Zero(t, pod.Status.ContainerStatuses[0].RestartCount)
	}
	require.NoError(t, s.Kube.Get(t.Context(), client.ObjectKeyFromObject(secret), secret))
	hash := sha256.Sum256(secret.Data[corev1.TLSCertKey])
	stack.Await(t, time.Minute, "the Portal knows about it", func(ctx context.Context) error {
		dragonfly := &unstructured.Unstructured{}
		dragonfly.SetGroupVersionKind(foreignapi.DragonflyGVK)
		if err := s.Kube.Get(ctx, client.ObjectKey{Namespace: dragonflyNamespace, Name: instance.Name}, dragonfly); err != nil {
			return err
		}
		if marker := dragonfly.GetAnnotations()[naming.AnnotationTLSReloadedHash]; marker != hex.EncodeToString(hash[:]) {
			return fmt.Errorf("the marker is %q", marker)
		}
		found, err := instance.TryGet(ctx)
		if err != nil {
			return err
		}
		if !found.Connection.CertificateNotAfter.After(*before.Connection.CertificateNotAfter) {
			return errors.New("the end of the certificate has not moved")
		}
		return nil
	})
}

// TestDragonfly_ChangesInQuickSuccession covers the suite "Rapid changes".
func TestDragonfly_ChangesInQuickSuccession(t *testing.T) {
	t.Parallel()
	s := stack.Use(t)
	instance := s.Provision(t, stack.NewDragonfly("rapid", 1))
	instance.AwaitReady(t)
	first := instance.Update(t, apiclient.UpdateInstanceRequest{MemoryMb: new(768), AcknowledgeDataLoss: new(true)})
	var second apiclient.ChangeRequest
	stack.Await(t, time.Minute, "the second change is accepted", func(ctx context.Context) (err error) { // As soon as the first is merged.
		second, err = instance.TryUpdate(ctx, apiclient.UpdateInstanceRequest{
			Config: &apiclient.ConfigSettings{"cache_mode": "true"}, AcknowledgeDataLoss: new(true),
		})
		return err
	})
	s.AwaitChange(t, first.ID, apiclient.ChangeRequestStatusApplied)
	s.AwaitChange(t, second.ID, apiclient.ChangeRequestStatusApplied)
	path := "dragonfly/" + instance.Name + ".yaml"
	both, err := s.ReadManifest(t.Context(), path)
	require.NoError(t, err)
	assert.Contains(t, both, "memory: 768Mi")
	assert.Contains(t, both, "--cache_mode=true")

	// Changes are merged within seconds, so it may take several attempts to be quicker.
	for memory := 1024; ; memory += 256 {
		require.Less(t, memory, 4096, "no change could be cancelled")
		third := instance.Update(t, apiclient.UpdateInstanceRequest{MemoryMb: &memory, AcknowledgeDataLoss: new(true)})
		err := s.Developer.Call(t.Context(), "POST", "/change-requests/"+third.ID.String()+"/cancel", nil, nil)
		if err != nil {
			t.Logf("too late: %v", err)
			s.AwaitChange(t, third.ID, apiclient.ChangeRequestStatusApplied)
			both, err = s.ReadManifest(t.Context(), path)
			require.NoError(t, err)
			continue
		}
		s.AwaitChange(t, third.ID, apiclient.ChangeRequestStatusCancelled)
		unchanged, err := s.ReadManifest(t.Context(), path)
		require.NoError(t, err)
		assert.Equal(t, both, unchanged, "nothing was merged")
		break
	}
}
