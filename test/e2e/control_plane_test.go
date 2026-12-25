package e2e

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/portal"
	"github.com/jkratz55/nanaki/test/e2e/stack"
)

// TestControlPlane covers the suites "Approval flow", "Drift and rebuild" and "Portal HA". They
// share an instance and run one after the other.
func TestControlPlane(t *testing.T) {
	s := stack.Use(t)
	instance := s.Provision(t, stack.NewDragonfly("control", 1))
	instance.AwaitReady(t)
	t.Run("changes wait for an approval", func(t *testing.T) { testApproval(t, s, instance) })
	t.Run("edits by hand are noticed", func(t *testing.T) { testDrift(t, s, instance) })
	t.Run("another Portal takes over", func(t *testing.T) { testTakeover(t, s, instance) })
	t.Run("everything comes back after the database was lost", func(t *testing.T) { testRebuild(t, s, instance) })
}

func testApproval(t *testing.T, s *stack.Suite, instance *stack.Instance) {
	s.ChangeSettings(t, func(settings map[string]any) { settings["mergePolicy"] = "approval" })
	decide := func(change apiclient.ChangeRequest, decision, comment string) {
		require.NoError(t, s.Administrator.Call(t.Context(), "POST", "/change-requests/"+change.ID.String()+"/"+decision,
			map[string]any{"comment": comment}, nil))
	}

	change := instance.Update(t, apiclient.UpdateInstanceRequest{MemoryMb: new(768), AcknowledgeDataLoss: new(true)})
	waiting := s.AwaitChange(t, change.ID, apiclient.ChangeRequestStatusAwaitingApproval)
	assert.Nil(t, waiting.Approval)
	manifest, err := s.ReadManifest(t.Context(), "dragonfly/"+instance.Name+".yaml")
	require.NoError(t, err)
	assert.NotContains(t, manifest, "768Mi", "nothing is merged")
	decide(change, "approve", "")
	s.AwaitChange(t, change.ID, apiclient.ChangeRequestStatusApplied)

	rejected := instance.Update(t, apiclient.UpdateInstanceRequest{MemoryMb: new(1024), AcknowledgeDataLoss: new(true)})
	s.AwaitChange(t, rejected.ID, apiclient.ChangeRequestStatusAwaitingApproval)
	decide(rejected, "reject", "Too much")
	s.AwaitChange(t, rejected.ID, apiclient.ChangeRequestStatusDeclined)
	assert.Equal(t, 768, instance.Get(t).DesiredSpec.MemoryMb)

	merged := instance.Update(t, apiclient.UpdateInstanceRequest{MemoryMb: new(1024), AcknowledgeDataLoss: new(true)})
	merged = s.AwaitChange(t, merged.ID, apiclient.ChangeRequestStatusAwaitingApproval)
	require.NotNil(t, merged.PullRequest)
	require.NoError(t, s.Administrator.ActOnGitHost(t.Context(), merged.PullRequest.ID, "merge"))
	s.AwaitChange(t, merged.ID, apiclient.ChangeRequestStatusApplied)
	stack.Await(t, 3*time.Minute, "the pod has the memory", func(context.Context) error {
		for _, pod := range instance.Pods(t) {
			if memory := pod.Spec.Containers[0].Resources.Limits.Memory(); memory.Value() != 1<<30 {
				return fmt.Errorf("it has %s", memory)
			}
		}
		return nil
	})
	instance.AwaitReady(t, stack.HasReplicas(1))
}

func testDrift(t *testing.T, s *stack.Suite, instance *stack.Instance) {
	path := "dragonfly/" + instance.Name + ".yaml"
	original, err := s.ReadManifest(t.Context(), path)
	require.NoError(t, err)
	require.Contains(t, original, "memory: 1Gi")
	require.NoError(t, s.EditManifest(t.Context(), path, func(content string) string {
		return strings.ReplaceAll(content, "memory: 1Gi", "memory: 1100Mi")
	}))
	stack.Await(t, time.Minute, "the edit is noticed", func(ctx context.Context) error {
		found, err := instance.TryGet(ctx)
		if err == nil && !found.ManifestDrift {
			err = errors.New("it is not")
		}
		return err
	})
	config := apiclient.ConfigSettings{"cache_mode": "true"}
	_, err = instance.TryUpdate(t.Context(), apiclient.UpdateInstanceRequest{Config: &config})
	assert.Equal(t, apiclient.ErrorCodeManifestDrift, portal.CodeOf(err), err)

	change := instance.Update(t, apiclient.UpdateInstanceRequest{Config: &config, OverwriteManualEdits: new(true), AcknowledgeDataLoss: new(true)})
	s.AwaitChange(t, change.ID, apiclient.ChangeRequestStatusApplied)
	assert.False(t, instance.Get(t).ManifestDrift)
	restored, err := s.ReadManifest(t.Context(), path)
	require.NoError(t, err)
	assert.Contains(t, restored, "memory: 1Gi")
	assert.Contains(t, restored, "--cache_mode=true")
	stack.Await(t, 3*time.Minute, "the pod has the setting", func(context.Context) error {
		for _, pod := range instance.Pods(t) {
			if !strings.Contains(strings.Join(pod.Spec.Containers[0].Args, " "), "--cache_mode=true") {
				return errors.New("it has not")
			}
		}
		return nil
	})
	instance.AwaitReady(t, stack.HasReplicas(1))
}

func testTakeover(t *testing.T, s *stack.Suite, instance *stack.Instance) {
	first := s.OldestPortal()
	require.True(t, first.HasAgent(t.Context()))
	second, err := s.StartPortal(t.Context())
	require.NoError(t, err)
	events, err := s.Developer.Events(t.Context())
	require.NoError(t, err)

	restart := instance.Begin(t, apiclient.CreateOperationRequestKindRestart, nil)
	stack.Await(t, time.Minute, "the restart has begun", func(ctx context.Context) error {
		operation, err := portal.Read[apiclient.Operation](s.Developer.GetOperation(ctx, restart.ID, &apiclient.GetOperationParams{}))
		if err == nil && operation.Value.Status != apiclient.OperationStatusRunning {
			err = fmt.Errorf("it is %s", operation.Value.Status)
		}
		return err
	})
	first.Kill()
	for range events { // The stream ends, because its Portal is gone.
	}
	events, err = s.Developer.Events(t.Context())
	require.NoError(t, err, "the other Portal answers")
	// Usually it takes a second, but up to a minute if the Agent had only just found the first one
	// after a long search (SPEC §11.2).
	stack.Await(t, 2*time.Minute, "the Agent is connected to the other Portal", func(ctx context.Context) error {
		if !second.HasAgent(ctx) {
			return errors.New("it is not")
		}
		return nil
	})
	instance.Finish(t, restart.ID)
	instance.AwaitReady(t)
	found, isPing := instance.Diagnose(t, apiclient.DiagnosticKindPing).(apiclient.PingDiagnostic)
	require.True(t, isPing)
	assert.True(t, found.Data.Pods[0].Reachable)
	seen := map[string]bool{}
	for !seen["operation.updated"] {
		select {
		case name, isOpen := <-events:
			require.True(t, isOpen, "the stream has ended")
			seen[name] = true
		case <-time.After(20 * time.Second):
			require.Fail(t, "no news about operations", "%v", seen)
		}
	}
}

func testRebuild(t *testing.T, s *stack.Suite, instance *stack.Instance) {
	before := instance.Get(t)
	catalog, err := s.RunPortal(t.Context(), "", "catalog", "export")
	require.NoError(t, err)
	s.OldestPortal().Stop()
	require.NoError(t, s.ReplaceDatabase(t.Context()))
	_, err = s.RunPortal(t.Context(), "", "migrate")
	require.NoError(t, err)
	_, err = s.RunPortal(t.Context(), catalog, "catalog", "import", "--file", "-")
	require.NoError(t, err)
	_, err = s.StartPortal(t.Context())
	require.NoError(t, err)

	stack.Await(t, time.Minute, "the instance is back", func(ctx context.Context) error {
		_, err := instance.TryGet(ctx) // It has the same ID.
		return err
	})
	after := instance.Get(t)
	assert.Equal(t, before.DesiredSpec, after.DesiredSpec)
	assert.Equal(t, before.Team.Slug, after.Team.Slug)
	assert.Equal(t, before.CostCenter.Code, after.CostCenter.Code)
	assert.False(t, after.Cluster.Connected, "the token of the Agent is not in the catalog")

	var token struct {
		Token string `json:"token"`
	}
	require.NoError(t, s.Administrator.Call(t.Context(), "POST", "/admin/clusters/"+after.Cluster.ID.String()+"/tokens",
		map[string]any{"description": "after the loss"}, &token))
	secret := &corev1.Secret{}
	require.NoError(t, s.Kube.Get(t.Context(), client.ObjectKey{Namespace: "nanaki-system", Name: "nanaki-agent-token"}, secret))
	secret.Data = map[string][]byte{"token": []byte(token.Token)}
	require.NoError(t, s.Kube.Update(t.Context(), secret))
	// The new token has to reach the pod first, and the Agent waits longer and longer between
	// two attempts. It is not restarted.
	stack.Await(t, 5*time.Minute, "the Agent is connected again", func(ctx context.Context) error {
		found, err := instance.TryGet(ctx)
		if err == nil && !found.Cluster.Connected {
			err = errors.New("it is not")
		}
		return err
	})
	require.NoError(t, s.ReadCatalog(t.Context()), "the catalog has new IDs")
	instance.AwaitReady(t)
	change := instance.Update(t, apiclient.UpdateInstanceRequest{MemoryMb: new(1280), AcknowledgeDataLoss: new(true)})
	s.AwaitChange(t, change.ID, apiclient.ChangeRequestStatusApplied)
}
