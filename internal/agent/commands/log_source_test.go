package commands

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/engine"
)

// fakeLogs is an API server with a single pod, since that of the other tests runs none.
type fakeLogs struct {
	name     string
	log      string
	refusal  *metav1.Status
	options  url.Values // of the last request for the log
	requests int
	hang     chan struct{} // if not nil, there is no log before it is closed
}

func (f *fakeLogs) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	f.requests++
	path := "/api/v1/namespaces/redis/pods/" + f.name
	status := func(status metav1.Status) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(int(status.Code))
		status.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Status"}
		_ = json.NewEncoder(writer).Encode(status)
	}
	switch {
	case request.URL.Path == path:
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(corev1.Pod{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}, ObjectMeta: metav1.ObjectMeta{Name: f.name},
			Spec: corev1.PodSpec{
				InitContainers: []corev1.Container{{Name: "config-init"}},
				Containers:     []corev1.Container{{Name: "redis"}, {Name: "dragonfly"}, {Name: "haproxy"}, {Name: "sentinel"}},
			},
		})
	case request.URL.Path == path+"/log" && f.refusal == nil:
		f.options = request.URL.Query()
		if f.hang != nil {
			<-f.hang
		}
		_, _ = io.WriteString(writer, f.log)
	case request.URL.Path == path+"/log":
		status(*f.refusal)
	default:
		status(metav1.Status{Code: http.StatusNotFound, Reason: metav1.StatusReasonNotFound, Status: metav1.StatusFailure})
	}
}

func TestLogSource_Ask(t *testing.T) {
	redis, dragonfly := agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY
	kubernetes := &fakeLogs{log: "first\nsecond\xff\n\nlast\n"}
	server := httptest.NewServer(kubernetes)
	defer server.Close()
	pods, err := corev1client.NewForConfig(&rest.Config{Host: server.URL, QPS: -1})
	require.NoError(t, err)
	d := &diagnoser{others: map[engine.Diagnostic]source{engine.DiagnosticLogs: logSource{pods: pods, timeout: 10 * time.Second}}}
	ask := func(t *testing.T, kind agentpb.ResourceKind, pod string, params map[string]any) (map[string]any, error) {
		t.Helper()
		kubernetes.name = pod
		return diagnose(t, d, newTestInstance(kind), engine.DiagnosticLogs, pod, params)
	}

	data, err := ask(t, redis, testMaster, nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"pod": testMaster, "container": "redis", "lines": []any{"first", "second\ufffd", "", "last"}, "truncated": false,
	}, data)
	assert.Equal(t, url.Values{"container": {"redis"}, "tailLines": {"200"}}, kubernetes.options)

	for _, tt := range []struct {
		kind      agentpb.ResourceKind
		pod, want string
	}{{redis, testProxy, "haproxy"}, {dragonfly, testMaster, "dragonfly"}} {
		data, err = ask(t, tt.kind, tt.pod, nil)
		require.NoError(t, err)
		assert.Equal(t, tt.want, data["container"])
	}

	_, err = ask(t, redis, testMaster, map[string]any{"container": "config-init", "tailLines": 7, "previous": true})
	require.NoError(t, err)
	assert.Equal(t, url.Values{"container": {"config-init"}, "tailLines": {"7"}, "previous": {"true"}}, kubernetes.options)

	kubernetes.options = nil
	_, err = ask(t, redis, testMaster, map[string]any{"container": "bash"})
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, codeOf(t, err))
	assert.True(t, asFailure(err).isRejection)
	assert.Nil(t, kubernetes.options)

	kubernetes.refusal = &metav1.Status{
		Code: http.StatusBadRequest, Reason: metav1.StatusReasonBadRequest, Status: metav1.StatusFailure, Message: "waiting to start",
	}
	_, err = ask(t, redis, testMaster, nil)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, codeOf(t, err))
	assert.Contains(t, err.Error(), "There is no such log")
	assert.Contains(t, err.Error(), "waiting to start")

	_, err = d.others[engine.DiagnosticLogs].ask(t.Context(), question{
		instance: newTestInstance(redis), pod: &agentpb.PodInfo{Name: "gone"},
	})
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_NOT_FOUND, codeOf(t, err))
	assert.Contains(t, err.Error(), "pod gone")

	kubernetes.refusal = &metav1.Status{
		Code: http.StatusInternalServerError, Reason: metav1.StatusReasonInternalError, Status: metav1.StatusFailure, Message: "TLS handshake timeout",
	}
	_, err = ask(t, redis, testMaster, nil)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, codeOf(t, err))
	assert.Contains(t, err.Error(), "The log cannot be read")

	requests := kubernetes.requests
	_, err = ask(t, redis, "orders-2-server-0", nil)
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT, codeOf(t, err))
	assert.Equal(t, requests, kubernetes.requests, "nobody has asked for somebody else's pod")
}

func TestLogSource_Ask_DoesNotWaitForeverForANode(t *testing.T) {
	kubernetes := &fakeLogs{name: testMaster, hang: make(chan struct{})}
	server := httptest.NewServer(kubernetes)
	defer server.Close()
	defer close(kubernetes.hang)
	pods, err := corev1client.NewForConfig(&rest.Config{Host: server.URL, QPS: -1})
	require.NoError(t, err)
	_, err = logSource{pods: pods, timeout: 50 * time.Millisecond}.ask(t.Context(), question{
		instance: newTestInstance(agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE), pod: &agentpb.PodInfo{Name: testMaster},
	})
	assert.Equal(t, agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, codeOf(t, err))
	assert.Contains(t, err.Error(), "node of the pod")
}

func TestReadEnd(t *testing.T) {
	long := strings.Repeat("0123456789\n", 10_000)
	tests := []struct {
		name, log string
		limit     int
		want      string
		isCut     bool
	}{
		{"nothing", "", 10, "", false},
		{"just fits", "abc\ndef\n", 8, "abc\ndef\n", false},
		{"from the beginning of a line", "abc\ndef\nghi\n", 6, "ghi\n", true},
		{"a single line", strings.Repeat("a", 20) + "\n", 5, "aaaa\n", true},
		{"many chunks", long + "end", 30, "0123456789\n0123456789\nend", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, isCut, err := readEnd(iotest.DataErrReader(strings.NewReader(tt.log)), tt.limit)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(text))
			assert.Equal(t, tt.isCut, isCut)
		})
	}
	_, _, err := readEnd(iotest.ErrReader(errors.New("connection lost")), 10)
	assert.Error(t, err)
	assert.Equal(t, []string{}, splitLines(nil))
}
