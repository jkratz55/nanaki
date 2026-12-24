package e2e

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/test/e2e/stack"
)

// TestPortalChart covers the suite "Portal chart": the image and the chart of the Portal, which
// all other tests run as a process on this machine. It has a namespace, a database and a
// configuration without devMode of its own.
func TestPortalChart(t *testing.T) {
	t.Parallel()
	s := stack.Use(t)
	namespace := "e2e-portal-" + s.Run
	object := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		// The chart promises that its pods need nothing more.
		Name: namespace, Labels: map[string]string{"pod-security.kubernetes.io/enforce": "restricted"},
	}}
	require.NoError(t, s.Kube.Create(t.Context(), object))
	t.Cleanup(func() { assert.NoError(t, s.Kube.Delete(context.WithoutCancel(t.Context()), object)) })
	kubectl := func(arguments ...string) string {
		t.Helper()
		output, err := s.Kubectl(t.Context(), append([]string{"--namespace", namespace}, arguments...)...)
		require.NoError(t, err)
		return output
	}
	kubectl("apply", "--server-side", "--filename", "test/e2e/environment/portal-surroundings.yaml")
	kubectl("wait", "--for=condition=Ready", "certificate/surroundings", "--timeout=2m")
	var certificate corev1.Secret
	require.NoError(t, s.Kube.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: "surroundings-tls"}, &certificate))
	kubectl("create", "configmap", "internal-ca", "--from-literal=ca.crt="+string(certificate.Data["ca.crt"]))
	kubectl("rollout", "status", "deployment/postgres", "--timeout=5m")
	kubectl("rollout", "status", "deployment/provider", "--timeout=5m")

	install := func(values ...string) {
		t.Helper()
		_, err := s.Helm(t.Context(), append([]string{
			"upgrade", "--install", "nanaki", "charts/nanaki-portal", "--namespace", namespace,
			"--values", "test/e2e/environment/portal-values.yaml", "--timeout", "4m",
		}, values...)...)
		require.NoError(t, err)
		// Not "helm --wait": it waits for the volume of the catalog export as well, which there is only
		// after the first export.
		_, err = s.Kubectl(t.Context(), "rollout", "status", "--namespace", namespace, "deployment/nanaki", "--timeout=4m")
		if err != nil {
			t.Log(s.Kubectl(t.Context(), "logs", "--namespace", namespace, "deployment/nanaki", "--all-pods", "--tail=20"))
		}
		require.NoError(t, err)
	}
	install() // Both replicas start at the same time with an empty database.
	requirePortalAnswers(t, s, namespace)

	install("--set", "config.db.autoMigrate=false", "--set", "podAnnotations.example\\.com/restarted=yes")
	assert.Equal(t, "2", kubectl("get", "deployment/nanaki", "--output=jsonpath={.status.readyReplicas}"))
	requirePortalAnswers(t, s, namespace)

	// Readiness shows that the kubelet still gets in. Forwarded ports are no proof of anything here:
	// they come from the pod itself.
	host := "nanaki-http." + namespace + ".svc"
	for source, want := range map[string]bool{"e2e-gateway": true, stack.Applications: false} {
		isReachable, err := s.CanReach(t.Context(), source, host, 80)
		require.NoError(t, err)
		assert.Equal(t, want, isReachable, "from %s", source)
	}

	kubectl("create", "job", "export", "--from=cronjob/nanaki-catalog-export")
	kubectl("wait", "--for=condition=Complete", "job/export", "--timeout=2m")

	_, err := s.Helm(t.Context(), "uninstall", "nanaki", "--namespace", namespace, "--wait", "--timeout", "2m")
	require.NoError(t, err)
}

// requirePortalAnswers looks at everything that the Portal serves: the web application, the API
// and the connections of Agents.
func requirePortalAnswers(t *testing.T, s *stack.Suite, namespace string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	address, err := s.Forward(ctx, namespace, "service/nanaki-http", 80)
	require.NoError(t, err)
	get := func(path string) (*http.Response, string) {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+path, http.NoBody)
		require.NoError(t, err)
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		defer func() { _ = response.Body.Close() }()
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response, string(body)
	}
	page, body := get("/")
	assert.Equal(t, http.StatusOK, page.StatusCode)
	assert.Contains(t, body, `<div id="root">`, "the image has no web application")
	assert.NotEmpty(t, page.Header.Get("Content-Security-Policy"))
	answer, _ := get("/api/v1/me")
	assert.Equal(t, http.StatusUnauthorized, answer.StatusCode)

	address, err = s.Forward(ctx, namespace, "service/nanaki-grpc", 9090)
	require.NoError(t, err)
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer func() { _ = connection.Close() }()
	stream, err := agentpb.NewAgentHubClient(connection).Connect(metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer nnk_unknown"))
	require.NoError(t, err)
	_, err = stream.Recv()
	assert.Equal(t, codes.Unauthenticated, status.Code(err), "%v", err)
}
