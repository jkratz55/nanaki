package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	agentconfig "github.com/jkratz55/nanaki/internal/agent/config"
	controllerconfig "github.com/jkratz55/nanaki/internal/controller/config"
	portalconfig "github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/testutil/charttest"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

const (
	portalChart  = "../../charts/nanaki-portal"
	clusterChart = "../../charts/nanaki-cluster"
)

// values is short for what a user writes into a file of values.
type values = map[string]any

func TestCharts_AreAcceptedByKubernetes(t *testing.T) {
	kubernetes := kubetest.Start(t, scheme.Scheme, "test/fixtures/crds", "api/crds")
	for _, name := range []string{charttest.Namespace, "caches", "redis", "dragonfly", "dragons", "more", "legacy"} {
		require.NoError(t, kubernetes.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}))
	}
	// Whatever runs in this namespace has to be as harmless as Kubernetes can demand.
	require.NoError(t, kubernetes.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		Name: "strict", Labels: map[string]string{"pod-security.kubernetes.io/enforce": "restricted"},
	}}))
	for _, chart := range []string{portalChart, clusterChart} {
		for _, file := range []string{"minimal-values.yaml", "full-values.yaml"} {
			t.Run(filepath.Base(chart)+"/"+file, func(t *testing.T) {
				objects := charttest.Render(t, chart, file, nil)
				require.NotEmpty(t, objects)
				for _, object := range objects {
					if object.GetKind() == "ConfigMap" && object.GetNamespace() == "" {
						object.SetNamespace(charttest.Namespace) // As Helm does.
					}
					err := kubernetes.Patch(t.Context(), object, client.Apply, client.FieldOwner("test"), client.ForceOwnership, client.DryRunAll) //nolint:staticcheck // The typed variant wants generated types.
					assert.NoError(t, err, "%s %s", object.GetKind(), object.GetName())
				}
				for _, pod := range podsOf(t, objects) {
					pod.Namespace, pod.GenerateName = "strict", "pod-"
					pod.Spec.ServiceAccountName, pod.Spec.PriorityClassName = "", ""
					assert.NoError(t, kubernetes.Create(t.Context(), pod, client.DryRunAll))
				}
			})
		}
	}
}

// podsOf returns the pods that the objects lead to.
func podsOf(t *testing.T, objects charttest.Objects) []*corev1.Pod {
	t.Helper()
	paths := map[string][]string{
		"Deployment": {"spec", "template"}, "Job": {"spec", "template"}, "CronJob": {"spec", "jobTemplate", "spec", "template"},
	}
	var pods []*corev1.Pod
	for kind, path := range paths {
		for _, object := range objects.OfKind(kind) {
			template, _, err := unstructured.NestedMap(object.Object, path...)
			require.NoError(t, err)
			pod := &corev1.Pod{}
			require.NoError(t, runtime.DefaultUnstructuredConverter.FromUnstructured(template, pod))
			pods = append(pods, pod)
		}
	}
	return pods
}

// configOf writes the configuration file of a component to disk. The files that it names are
// there as well.
func configOf(t *testing.T, objects charttest.Objects, name string) (path string) {
	t.Helper()
	content, found, err := unstructured.NestedString(objects.Get(t, "ConfigMap", name).Object, "data", "config.yaml")
	require.NoError(t, err)
	require.True(t, found)
	directory := t.TempDir()
	for _, name := range []string{"database-url", "oidc-client-secret", "bitbucket-token", "bitbucket-webhook-secret"} {
		require.NoError(t, os.WriteFile(filepath.Join(directory, name), []byte("postgres://secret-"+name+"\n"), 0o600))
	}
	path = filepath.Join(directory, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(strings.ReplaceAll(content, "/etc/nanaki/secrets", directory)), 0o600))
	return path
}

func TestPortalChart_WritesAConfigurationThatThePortalAccepts(t *testing.T) {
	config, err := portalconfig.Load(configOf(t, charttest.Render(t, portalChart, "minimal-values.yaml", nil), charttest.Release), nil)
	require.NoError(t, err)
	assert.NoError(t, config.Validate())
	defaults := portalconfig.Default()
	assert.Equal(t, defaults.HTTP.Address, config.HTTP.Address, "the ports of the pod are the usual ones")
	assert.Equal(t, defaults.GRPC.Address, config.GRPC.Address)
	assert.Equal(t, defaults.Ops.Address, config.Ops.Address)
	assert.Empty(t, config.GitOps.Bitbucket.WebhookSecret.Reveal())

	config, err = portalconfig.Load(configOf(t, charttest.Render(t, portalChart, "full-values.yaml", nil), charttest.Release), nil)
	require.NoError(t, err)
	assert.NoError(t, config.Validate())
	assert.Equal(t, "postgres://secret-database-url", config.DB.URL.Reveal())
	assert.Equal(t, "postgres://secret-bitbucket-webhook-secret", config.GitOps.Bitbucket.WebhookSecret.Reveal())
	assert.Equal(t, "/etc/nanaki/ca/ca.crt", config.TLS.ExtraCAFile)
	assert.Equal(t, 30, int(config.DB.MaxConns))
}

func TestClusterChart_WritesConfigurationsThatBothAccept(t *testing.T) {
	for file, expected := range map[string][]string{"minimal-values.yaml": {"redis", "dragonfly"}, "full-values.yaml": {"caches", "dragons", "more"}} {
		objects := charttest.Render(t, clusterChart, file, nil)
		controller, err := controllerconfig.Load(configOf(t, objects, "nanaki-controller"), nil)
		require.NoError(t, err)
		assert.Equal(t, expected, controller.WatchNamespaces)
		agent, err := agentconfig.Load(configOf(t, objects, "nanaki-agent"), nil)
		require.NoError(t, err)
		assert.Equal(t, "prod-eastus2", agent.ClusterName)
		if file == "minimal-values.yaml" {
			assert.Empty(t, agent.WatchNamespaces, "it finds all instances")
			assert.Equal(t, "cluster.local", agent.ClusterDomain)
		} else {
			assert.Equal(t, []string{"caches", "dragons", "legacy"}, agent.WatchNamespaces)
			assert.Equal(t, "k8s.example.com", agent.ClusterDomain)
			assert.Equal(t, "k8s.example.com", controller.ClusterDomain)
			assert.Equal(t, "/etc/nanaki/ca/ca.crt", controller.TLS.ExtraCAFile)
			assert.Equal(t, "/etc/nanaki/ca/ca.crt", agent.Portal.TLS.CAFile)
		}
	}
}

func TestCharts_RefuseMistakes(t *testing.T) {
	tests := []struct {
		chart  string
		values values
		reason string
	}{
		{portalChart, values{"replica": 3}, "additional properties 'replica' not allowed"},
		{portalChart, values{"config": values{"db": values{"url": "postgres://nanaki:s3cret@db"}}}, "a ConfigMap is no place for secrets"},
		{portalChart, values{"config": values{"auth": values{"oidc": values{"clientSecret": "s3cret"}}}}, "a ConfigMap is no place for secrets"},
		{portalChart, values{"config": values{"gitops": values{"bitbucket": values{"token": "s3cret"}}}}, "a ConfigMap is no place for secrets"},
		{portalChart, values{"config": values{"gitops": values{"bitbucket": values{"webhookSecret": "s3cret"}}}}, "a ConfigMap is no place for secrets"},
		{portalChart, values{"config": values{"tls": values{"extraCaFile": "/ca"}}}, "config.tls: the chart sets this itself"},
		{portalChart, values{"config": values{"http": values{"address": ":80"}}}, "config.http.address: the chart sets this itself"},
		{portalChart, values{"config": values{"http": values{"publicUrl": ""}}}, "config.http.publicUrl is required"},
		{portalChart, values{"secrets": values{"database": values{"name": ""}}}, "secrets.database.name is required"},
		{portalChart, values{"secrets": values{"bitbucketToken": values{"name": ""}}}, "secrets.bitbucketToken.name is required"},
		{portalChart, values{"gateway": values{"parentRefs": []any{}}}, "gateway.parentRefs is required"},
		{portalChart, values{"gateway": values{"grpc": values{"hostname": ""}}}, "gateway.grpc.hostname is required"},
		{portalChart, values{"networkPolicy": values{"enabled": true}}, "networkPolicy.gateway is required"},
		{portalChart, values{"networkPolicy": values{"enabled": true, "gateway": []any{values{}}}}, "minProperties"},
		{portalChart, values{"ingress": values{"enabled": true, "grpc": values{"hostname": "a.example.com"}}}, "either gateway or ingress"},
		{clusterChart, values{"agent": values{"clustername": "a"}}, "additional properties 'clustername' not allowed"},
		{clusterChart, values{"agent": values{"clusterName": ""}}, "agent.clusterName is required"},
		{clusterChart, values{"agent": values{"portal": values{"address": ""}}}, "agent.portal.address is required"},
		{clusterChart, values{"agent": values{"portal": values{"address": "https://nanaki.example.com"}}}, "does not match pattern"},
		{clusterChart, values{"agent": values{"config": values{"portal": values{"address": "a:1"}}}}, "agent.config.portal.address is set by the chart"},
		{clusterChart, values{"controller": values{"config": values{"watchNamespaces": []any{"a"}}}}, "controller.config.watchNamespaces is set by the chart"},
		{clusterChart, values{"namespaces": values{"redis": values{"name": ""}}}, "does not match pattern"},
	}
	for _, test := range tests {
		_, err := charttest.TryRender(t, test.chart, "minimal-values.yaml", test.values)
		require.Error(t, err, test.reason)
		assert.ErrorContains(t, err, test.reason)
		assert.NotContains(t, err.Error(), "s3cret")
	}
}

func TestCharts_KeepWhatInstancesNeed(t *testing.T) {
	objects := charttest.Render(t, clusterChart, "minimal-values.yaml", nil)
	kept := slices.Concat(objects.OfKind("Namespace"), objects.OfKind("CustomResourceDefinition"))
	require.Len(t, kept, 4)
	kept = append(kept, charttest.Render(t, portalChart, "full-values.yaml", nil).Get(t, "PersistentVolumeClaim", charttest.Release+"-catalog"))
	for _, object := range kept {
		assert.Equal(t, "keep", object.GetAnnotations()["helm.sh/resource-policy"], object.GetName())
		assert.Equal(t, "Prune=false,Delete=false", object.GetAnnotations()["argocd.argoproj.io/sync-options"], object.GetName())
	}
}

// rulesOf returns the permissions in the roles of a kind, by name of the role.
func rulesOf(t *testing.T, objects charttest.Objects, kind string) map[string][]rbacv1.PolicyRule {
	t.Helper()
	rules := map[string][]rbacv1.PolicyRule{}
	for _, object := range objects.OfKind(kind) {
		role := &rbacv1.Role{} // The rules of both kinds look the same.
		require.NoError(t, runtime.DefaultUnstructuredConverter.FromUnstructured(object.Object, role))
		name := role.Name
		if role.Namespace != "" {
			name = role.Namespace + "/" + name
		}
		require.NotContains(t, rules, name)
		rules[name] = role.Rules
	}
	return rules
}

func TestClusterChart_GrantsNoMoreThanNecessary(t *testing.T) {
	for _, watchesAll := range []bool{false, true} {
		both := values{"watchAllNamespaces": watchesAll}
		objects := charttest.Render(t, clusterChart, "minimal-values.yaml", values{"controller": both, "agent": both})
		everywhere, somewhere := rulesOf(t, objects, "ClusterRole"), rulesOf(t, objects, "Role")
		agent := somewhere["redis/nanaki-agent"]
		if watchesAll {
			assert.Len(t, everywhere, 3)
			assert.Len(t, somewhere, 1, "the leader election")
			agent = everywhere["nanaki-agent"]
		} else {
			assert.Equal(t, []rbacv1.PolicyRule{{
				APIGroups: []string{"storage.k8s.io"}, Resources: []string{"storageclasses"}, Verbs: []string{"get"},
			}}, everywhere["nanaki-controller-cluster"])
			assert.Len(t, everywhere, 1)
			assert.Len(t, somewhere, 5)
		}
		require.NotEmpty(t, agent)
		for _, rule := range agent {
			if slices.Contains(rule.Resources, "secrets") {
				assert.Equal(t, []string{"get"}, rule.Verbs, "SPEC §17.4")
			}
			assert.NotContains(t, rule.Verbs, "create")
			assert.NotContains(t, rule.Verbs, "delete")
		}
		for name, rules := range everywhere {
			assert.NotContains(t, fmt.Sprint(rules), "*", name)
		}
	}
}

func TestClusterChart_NeverLetsEverybodyIn(t *testing.T) {
	policies := func(monitoring ...any) charttest.Objects {
		return charttest.Render(t, clusterChart, "minimal-values.yaml", values{"networkPolicy": values{"enabled": true, "monitoringNamespaces": monitoring}})
	}
	for _, policy := range policies().OfKind("NetworkPolicy") {
		_, hasIngress, err := unstructured.NestedSlice(policy.Object, "spec", "ingress")
		assert.NoError(t, err)
		assert.False(t, hasIngress, "an empty list of namespaces means nobody")
	}
	for _, policy := range policies("monitoring").OfKind("NetworkPolicy") {
		encoded, err := json.Marshal(policy.Object["spec"])
		assert.NoError(t, err)
		assert.Contains(t, string(encoded), `"from":[{"namespaceSelector":{"matchExpressions":[{"key":"kubernetes.io/metadata.name","operator":"In","values":["monitoring"]}]}}]`)
	}
}

func TestPortalChart_LetsOnlyTheGatewayIn(t *testing.T) {
	assert.Empty(t, charttest.Render(t, portalChart, "minimal-values.yaml", nil).OfKind("NetworkPolicy"))
	for _, test := range []struct {
		monitoring []any
		want       string
	}{
		{nil, `[{"from":[{"ipBlock":{"cidr":"10.1.2.0/28"}}],"ports":[{"port":"http"},{"port":"grpc"}]}]`},
		{[]any{"monitoring"}, `[{"from":[{"ipBlock":{"cidr":"10.1.2.0/28"}}],"ports":[{"port":"http"},{"port":"grpc"}]},` +
			`{"from":[{"namespaceSelector":{"matchExpressions":[{"key":"kubernetes.io/metadata.name","operator":"In","values":["monitoring"]}]}}],"ports":[{"port":"ops"}]}]`},
	} {
		objects := charttest.Render(t, portalChart, "minimal-values.yaml", values{"networkPolicy": values{
			"enabled": true, "gateway": []any{values{"ipBlock": values{"cidr": "10.1.2.0/28"}}}, "monitoringNamespaces": test.monitoring,
		}})
		rules, _, err := unstructured.NestedSlice(objects.OfKind("NetworkPolicy")[0].Object, "spec", "ingress")
		require.NoError(t, err)
		encoded, err := json.Marshal(rules)
		require.NoError(t, err)
		assert.JSONEq(t, test.want, string(encoded))
	}
}

func TestClusterChart_KeepsTheProxyAwayFromTheAPIServer(t *testing.T) {
	objects := charttest.Render(t, clusterChart, "full-values.yaml", nil)
	expected := map[string]string{
		"nanaki-controller": ".example.com,$(KUBERNETES_SERVICE_HOST),localhost,.svc,.k8s.example.com",
		"nanaki-agent":      "$(KUBERNETES_SERVICE_HOST),localhost,.svc,.k8s.example.com",
	}
	for name, exceptions := range expected {
		pod := podsOf(t, charttest.Objects{objects.Get(t, "Deployment", name)})[0]
		assert.Contains(t, pod.Spec.Containers[0].Env, corev1.EnvVar{Name: "NO_PROXY", Value: exceptions})
	}
}

func TestPortalChart_LetsEventsFlow(t *testing.T) {
	route := charttest.Render(t, portalChart, "minimal-values.yaml", nil).Get(t, "HTTPRoute", charttest.Release+"-http")
	rules, _, err := unstructured.NestedSlice(route.Object, "spec", "rules")
	require.NoError(t, err)
	require.Len(t, rules, 2)
	events, isMap := rules[0].(map[string]any)
	require.True(t, isMap)
	assert.Equal(t, map[string]any{"request": "0s"}, events["timeouts"])
	assert.Equal(t, []any{"nanaki.example.com"}, route.Object["spec"].(map[string]any)["hostnames"])
}

func TestPortalChart_MigratesInAJobOnlyIfThePortalDoesNot(t *testing.T) {
	assert.Empty(t, charttest.Render(t, portalChart, "minimal-values.yaml", nil).OfKind("Job"))
	job := charttest.Render(t, portalChart, "full-values.yaml", nil).Get(t, "Job", charttest.Release+"-migrate")
	assert.Equal(t, "pre-install,pre-upgrade", job.GetAnnotations()["helm.sh/hook"])
	pod := podsOf(t, charttest.Objects{job})[0]
	for _, volume := range pod.Spec.Volumes { // They do not exist yet when it runs.
		if volume.ConfigMap != nil {
			assert.NotEqual(t, charttest.Release, volume.ConfigMap.Name)
		}
	}
}

// RBAC cannot express this: the Agent may patch the resources, but only in a few places.
func TestClusterChart_LetsTheAgentChangeOnlyItsAnnotations(t *testing.T) {
	config := kubetest.StartServer(t, "api/crds", "test/fixtures/crds")
	admin := kubetest.NewClient(t, config, scheme.Scheme)
	objects := charttest.Render(t, clusterChart, "minimal-values.yaml", values{"agent": values{"watchAllNamespaces": true}})
	for _, kind := range []string{"ClusterRole", "ClusterRoleBinding", "ValidatingAdmissionPolicy", "ValidatingAdmissionPolicyBinding"} {
		require.NotEmpty(t, objects.OfKind(kind))
		for _, object := range objects.OfKind(kind) {
			require.NoError(t, admin.Create(t.Context(), object))
		}
	}
	impersonated := rest.CopyConfig(config)
	impersonated.Impersonate.UserName = "system:serviceaccount:" + charttest.Namespace + ":nanaki-agent"
	agent := kubetest.NewClient(t, impersonated, scheme.Scheme)

	resources := map[string]*unstructured.Unstructured{}
	for name, manifest := range map[string]string{
		"statefulSet": `{apiVersion: apps/v1, kind: StatefulSet, spec: {serviceName: a, selector: {matchLabels: {app: a}},
			template: {metadata: {labels: {app: a}}, spec: {containers: [{name: a, image: "redis:8"}]}}}}`,
		"dragonfly": `{apiVersion: dragonflydb.io/v1alpha1, kind: Dragonfly, spec: {replicas: 2, image: "dragonfly:1"}}`,
		"redis": `{apiVersion: nanaki.jkratz55.github.io/v1alpha1, kind: RedisInstance, spec: {version: 8.12.2, image: "redis:8.12.2",
			replicas: 3, resources: {limits: {memory: 1Gi}}, persistence: {size: 1Gi, storageClassName: a}}}`,
	} {
		object := &unstructured.Unstructured{}
		require.NoError(t, yaml.Unmarshal([]byte(strings.ReplaceAll(manifest, "\t", " ")), &object.Object))
		object.SetNamespace("default")
		object.SetName("a")
		require.NoError(t, admin.Create(t.Context(), object), name)
		resources[name] = object
	}
	patch := func(resource, change string) error {
		return agent.Patch(t.Context(), resources[resource].DeepCopy(), client.RawPatch(types.MergePatchType, []byte(change)))
	}
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.ErrorContains(c, patch("statefulSet", `{"spec": {"template": {"spec": {"serviceAccountName": "admin"}}}}`), "annotation that restarts it")
	}, 30*time.Second, 200*time.Millisecond, "the policy takes effect after a moment")

	for _, allowed := range [][2]string{
		{"statefulSet", `{"spec": {"template": {"metadata": {"annotations": {"kubectl.kubernetes.io/restartedAt": "1"}}}}}`},
		{"statefulSet", `{"spec": {"template": {"metadata": {"annotations": {"kubectl.kubernetes.io/restartedAt": "2"}}}}}`},
		{"dragonfly", `{"spec": {"podMetadata": {"annotations": {"nanaki.jkratz55.github.io/restarted-at": "1"}}}}`},
		{"dragonfly", `{"metadata": {"annotations": {"nanaki.jkratz55.github.io/tls-reloaded-hash": "a"}}}`},
		{"redis", `{"metadata": {"annotations": {"nanaki.jkratz55.github.io/restart-requested-at": "1"}}}`},
	} {
		assert.NoError(t, patch(allowed[0], allowed[1]), allowed)
	}
	for _, refused := range [][2]string{
		{"statefulSet", `{"spec": {"template": {"spec": {"containers": [{"name": "a", "image": "evil"}]}}}}`},
		{"statefulSet", `{"spec": {"template": {"metadata": {"annotations": {"other": "1"}}}}}`},
		{"statefulSet", `{"spec": {"template": {"metadata": {"labels": {"app": "a", "b": "c"}}}}}`},
		{"statefulSet", `{"spec": {"replicas": 0}}`},
		{"statefulSet", `{"metadata": {"annotations": {"other": "1"}}}`},
		{"statefulSet", `{"metadata": {"ownerReferences": [{"apiVersion": "v1", "kind": "Pod", "name": "a", "uid": "b"}]}}`},
		{"dragonfly", `{"spec": {"image": "evil"}}`},
		{"dragonfly", `{"spec": {"args": ["--x"]}}`},
		{"dragonfly", `{"spec": {"replicas": null}}`},
		{"dragonfly", `{"spec": {"podMetadata": {"labels": {"a": "b"}}}}`},
		{"dragonfly", `{"metadata": {"finalizers": ["example.com/a"]}}`},
		{"redis", `{"spec": {"replicas": 5}}`},
		{"redis", `{"metadata": {"labels": {"a": "b"}}}`},
	} {
		assert.ErrorContains(t, patch(refused[0], refused[1]), "ValidatingAdmissionPolicy", refused)
		assert.NoError(t, admin.Patch(t.Context(), resources[refused[0]].DeepCopy(),
			client.RawPatch(types.MergePatchType, []byte(refused[1])), client.DryRunAll), "others may do that: %s", refused)
	}
}
