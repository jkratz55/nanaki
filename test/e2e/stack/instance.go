package stack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/portal"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	// Applications is a namespace that has nothing to do with Nanaki.
	Applications = "e2e-applications"

	// A pod of Redis takes a minute, and images may have to be downloaded.
	patienceReady   = 12 * time.Minute
	patienceApplied = 2 * time.Minute
	patienceDeleted = 5 * time.Minute
)

// Instance is one that a test has provisioned as the developer.
type Instance struct {
	ID     apiclient.ID
	Name   string
	Engine apiclient.Engine
	// Creation is the change request that provisions it, unless it was discovered.
	Creation apiclient.ID

	suite *Suite
}

// NewRedis returns a request for a small Redis instance. The name gets unique in Provision.
func NewRedis(name string) apiclient.CreateInstanceRequest {
	return apiclient.CreateInstanceRequest{Engine: apiclient.EngineRedis, Name: name, Version: "8.12.2", MemoryMb: 256, Replicas: 3}
}

// NewDragonfly returns a request for a small Dragonfly instance.
func NewDragonfly(name string, replicas int) apiclient.CreateInstanceRequest {
	return apiclient.CreateInstanceRequest{
		Engine: apiclient.EngineDragonfly, Name: name, Version: "2.2.1", MemoryMb: 512, Replicas: replicas,
		Dragonfly: &apiclient.CreateDragonflyOptions{Shards: 1},
	}
}

// Get returns what the Portal knows about the instance.
func (i *Instance) Get(t *testing.T) apiclient.InstanceDetail {
	t.Helper()
	found, err := i.TryGet(t.Context())
	require.NoError(t, err)
	return found
}

// TryGet is Get for when the Portal may be away.
func (i *Instance) TryGet(ctx context.Context) (apiclient.InstanceDetail, error) {
	found, err := portal.Read[apiclient.InstanceDetail](i.suite.Administrator.GetInstance(ctx, i.ID))
	return found.Value, err
}

// AwaitReady waits until the instance is ready and has no change on its way, and all conditions
// hold as well.
func (i *Instance) AwaitReady(t *testing.T, conditions ...func(instance apiclient.InstanceDetail) error) apiclient.InstanceDetail {
	t.Helper()
	var found apiclient.InstanceDetail
	Await(t, patienceReady, i.Name+" is ready", func(ctx context.Context) (err error) {
		if found, err = i.TryGet(ctx); err != nil {
			return err
		}
		if found.OpenChangeRequest != nil {
			return fmt.Errorf("its change is %s", found.OpenChangeRequest.Status)
		}
		if found.Status != apiclient.InstanceStatusReady {
			return fmt.Errorf("it is %s: %s", found.Status, found.StatusMessage)
		}
		for _, condition := range conditions {
			if err := condition(found); err != nil {
				return err
			}
		}
		return nil
	})
	return found
}

// HasVersion is a condition for AwaitReady: all engine pods run an image.
func HasVersion(version string) func(apiclient.InstanceDetail) error {
	return func(instance apiclient.InstanceDetail) error {
		for _, pod := range instance.Pods {
			if pod.Component == apiclient.InstancePodComponentEngine && !strings.Contains(pod.Image, version) {
				return fmt.Errorf("%s has the image %s", pod.Name, pod.Image)
			}
		}
		return nil
	}
}

// HasReplicas is a condition for AwaitReady: there are so many engine pods, and all are ready.
func HasReplicas(count int) func(apiclient.InstanceDetail) error {
	return func(instance apiclient.InstanceDetail) error {
		pods := slices.DeleteFunc(slices.Clone(instance.Pods), func(pod apiclient.InstancePod) bool {
			return pod.Component != apiclient.InstancePodComponentEngine || !pod.Ready
		})
		if len(pods) != count || instance.ReadyReplicas != count {
			return fmt.Errorf("%d pods and %d replicas are ready", len(pods), instance.ReadyReplicas)
		}
		return nil
	}
}

// Update submits a change based on the present state.
func (i *Instance) Update(t *testing.T, request apiclient.UpdateInstanceRequest) apiclient.ChangeRequest {
	t.Helper()
	change, err := i.TryUpdate(t.Context(), request)
	require.NoError(t, err)
	return change
}

// TryUpdate is Update for a change that may be refused.
func (i *Instance) TryUpdate(ctx context.Context, request apiclient.UpdateInstanceRequest) (apiclient.ChangeRequest, error) {
	found, err := i.TryGet(ctx)
	if err != nil {
		return apiclient.ChangeRequest{}, err
	}
	changed, err := portal.Read[apiclient.InstanceChange](i.suite.Developer.UpdateInstance(ctx, i.ID,
		&apiclient.UpdateInstanceParams{IfMatch: found.DesiredSpecEtag}, request))
	if err != nil {
		return apiclient.ChangeRequest{}, err
	}
	if changed.Value.ChangeRequest == nil {
		return apiclient.ChangeRequest{}, errors.New("the request changes nothing")
	}
	return *changed.Value.ChangeRequest, nil
}

// Delete deletes the instance and waits until it is gone. While it waits, it calls whileThere
// with what the Portal says, unless that is nil.
func (i *Instance) Delete(t *testing.T, whileThere func(instance apiclient.InstanceDetail)) {
	t.Helper()
	_, err := portal.Read[apiclient.InstanceDeletion](i.suite.Developer.DeleteInstance(t.Context(), i.ID,
		apiclient.DeleteInstanceRequest{ConfirmName: i.Name}))
	require.NoError(t, err)
	Await(t, patienceDeleted, i.Name+" is deleted", func(ctx context.Context) error {
		found, err := i.TryGet(ctx)
		if err != nil {
			return err
		}
		if whileThere != nil {
			whileThere(found)
		}
		if found.Status != apiclient.InstanceStatusDeleted {
			return fmt.Errorf("it is %s", found.Status)
		}
		return nil
	})
}

// cleanUp deletes what a test has left. If the test has failed, it first writes down how the
// instance looks.
func (i *Instance) cleanUp(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), patienceDeleted)
	defer cancel()
	if t.Failed() {
		i.describe(ctx, t)
	}
	for ctx.Err() == nil {
		found, err := i.TryGet(ctx)
		switch {
		case err != nil: // The Portal may be on its way.
		case found.Status == apiclient.InstanceStatusDeleted || found.Status == apiclient.InstanceStatusRejected:
			return
		case found.Status != apiclient.InstanceStatusDeleting && found.OpenChangeRequest == nil:
			// It is tried again if something else is going on.
			_, _ = portal.Read[apiclient.InstanceDeletion](i.suite.Administrator.DeleteInstance(ctx, i.ID,
				apiclient.DeleteInstanceRequest{ConfirmName: i.Name}))
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("%s could not be deleted", i.Name)
}

func (i *Instance) describe(ctx context.Context, t *testing.T) {
	var report strings.Builder
	if found, err := i.TryGet(ctx); err == nil {
		encoded, _ := json.MarshalIndent(found, "", "  ")
		report.Write(encoded)
	}
	selector := naming.LabelInstance + "=" + i.Name
	for _, arguments := range [][]string{
		{"get", "redisinstances,dragonflies,instancecredentials,certificates,statefulsets,deployments,pods,pvc,secrets", "--all-namespaces", "--selector", selector},
		{"describe", "redisinstances,dragonflies,instancecredentials,pods", "--all-namespaces", "--selector", selector},
		{"logs", "--namespace", "nanaki-system", "deployment/nanaki-controller", "--since=20m"},
		{"logs", "--namespace", "nanaki-system", "deployment/nanaki-agent", "--since=20m"},
	} {
		output, err := i.suite.Kubectl(ctx, arguments...)
		fmt.Fprintf(&report, "\n\n$ kubectl %s\n%s", strings.Join(arguments, " "), output)
		if err != nil {
			fmt.Fprintf(&report, "\n%v", err)
		}
	}
	path := filepath.Join(i.suite.directory, "logs", i.Name+".txt")
	if err := os.WriteFile(path, []byte(report.String()), 0o600); err == nil {
		t.Logf("%s is described in %s", i.Name, path)
	}
}

// Operate runs an operation to its end, which must be a good one. params may be nil.
func (i *Instance) Operate(t *testing.T, kind apiclient.CreateOperationRequestKind, params *apiclient.OperationParams) apiclient.Operation {
	t.Helper()
	operation := i.Begin(t, kind, params)
	return i.Finish(t, operation.ID)
}

// Begin starts an operation as an administrator, who may also touch what belongs to no team.
func (i *Instance) Begin(t *testing.T, kind apiclient.CreateOperationRequestKind, params *apiclient.OperationParams) apiclient.Operation {
	t.Helper()
	operation, err := portal.Read[apiclient.Operation](i.suite.Administrator.CreateOperation(t.Context(), i.ID,
		apiclient.CreateOperationRequest{Kind: kind, Params: params, ConfirmName: &i.Name}))
	require.NoError(t, err)
	return operation.Value
}

// Finish waits until an operation has succeeded.
func (i *Instance) Finish(t *testing.T, id apiclient.ID) apiclient.Operation {
	t.Helper()
	operation := i.Conclude(t, id)
	if operation.Status != apiclient.OperationStatusSucceeded {
		require.NotNil(t, operation.ErrorMessage)
		require.Fail(t, "the operation has not succeeded", "%s of %s: %s: %s", operation.Kind, i.Name, operation.Status, *operation.ErrorMessage)
	}
	return operation
}

// Conclude waits until an operation has ended in any way.
func (i *Instance) Conclude(t *testing.T, id apiclient.ID) apiclient.Operation {
	t.Helper()
	var operation apiclient.Operation
	Await(t, patienceReady, "the operation has ended", func(ctx context.Context) error {
		found, err := portal.Read[apiclient.Operation](i.suite.Administrator.GetOperation(ctx, id, &apiclient.GetOperationParams{Wait: new(5)}))
		if err != nil {
			return err
		}
		operation = found.Value
		switch operation.Status {
		case apiclient.OperationStatusSucceeded, apiclient.OperationStatusFailed, apiclient.OperationStatusTimedOut:
			return nil
		default:
			return fmt.Errorf("it is %s", operation.Status)
		}
	})
	return operation
}

// Diagnose runs a diagnostic and returns what it has found, which is one of the types
// apiclient.InfoDiagnostic and so on.
func (i *Instance) Diagnose(t *testing.T, kind apiclient.DiagnosticKind) any {
	t.Helper()
	operation := i.Operate(t, apiclient.CreateOperationRequestKindDiagnostic, &apiclient.OperationParams{Diagnostic: &kind})
	result, err := operation.Result.AsDiagnosticResult()
	require.NoError(t, err)
	found, err := result.ValueByDiscriminator()
	require.NoError(t, err)
	return found
}

// Password reveals the password.
func (i *Instance) Password(t *testing.T) string {
	t.Helper()
	revealed, err := portal.Read[apiclient.RevealedCredentials](i.suite.Administrator.RevealInstanceCredentials(t.Context(), i.ID))
	require.NoError(t, err)
	require.NotEmpty(t, revealed.Value.Password)
	return revealed.Value.Password
}

// Access is how an application connects.
type Access struct {
	Host     string
	Port     int
	Password string
	TLS      bool // The certificate is not checked. Certificate does that.
}

// Command returns the command redis-cli for a script. It gives up after a few seconds.
func (a Access) Command() string {
	flags := ""
	if a.TLS {
		flags = " --tls --insecure"
	}
	return fmt.Sprintf("REDISCLI_AUTH='%s' timeout 5 redis-cli --no-auth-warning -h %s -p %d%s", a.Password, a.Host, a.Port, flags)
}

// Access returns how to connect to the primary endpoint with a password.
func (i *Instance) Access(t *testing.T, password string) Access {
	t.Helper()
	connection := i.Get(t).Connection
	require.NotNil(t, connection.Primary)
	return Access{Host: connection.Primary.Host, Port: connection.Primary.Port, Password: password, TLS: connection.TLS}
}

// Pods returns the engine pods as Kubernetes knows them, by name.
func (i *Instance) Pods(t *testing.T) map[string]corev1.Pod {
	t.Helper()
	labels := client.MatchingLabels{naming.LabelInstance: i.Name}
	if i.Engine == apiclient.EngineRedis {
		labels[naming.LabelComponent] = naming.ComponentRedis
	}
	return i.podsWith(t, labels)
}

// Proxies returns the pods of HAProxy, by name.
func (i *Instance) Proxies(t *testing.T) map[string]corev1.Pod {
	t.Helper()
	return i.podsWith(t, client.MatchingLabels{naming.LabelInstance: i.Name, naming.LabelComponent: naming.ComponentProxy})
}

func (i *Instance) podsWith(t *testing.T, labels client.MatchingLabels) map[string]corev1.Pod {
	t.Helper()
	list := &corev1.PodList{}
	require.NoError(t, i.suite.Kube.List(t.Context(), list, labels))
	pods := make(map[string]corev1.Pod, len(list.Items))
	for _, pod := range list.Items {
		pods[pod.Name] = pod
	}
	return pods
}

// Claims returns the names of the volume claims in the namespace of the engine that belong to the
// instance. They have the name of a pod at the end.
func (i *Instance) Claims(ctx context.Context) ([]string, error) {
	list := &corev1.PersistentVolumeClaimList{}
	if err := i.suite.Kube.List(ctx, list, client.InNamespace(i.Engine)); err != nil {
		return nil, err
	}
	var names []string
	for _, claim := range list.Items {
		if strings.Contains(claim.Name, "-"+i.Name+"-") {
			names = append(names, claim.Name)
		}
	}
	return names, nil
}
