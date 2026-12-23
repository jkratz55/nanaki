package commands

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	corev1client "k8s.io/client-go/kubernetes/typed/core/v1"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/instancespec"
)

const (
	defaultLogLines = 200
	maxLogBytes     = 256 << 10
)

// logSource answers with the end of a container's log.
type logSource struct {
	pods    corev1client.PodsGetter
	timeout time.Duration // for the log alone
}

type logTail struct {
	Pod       string   `json:"pod"`
	Container string   `json:"container"`
	Lines     []string `json:"lines"`
	Truncated bool     `json:"truncated"`
}

func (s logSource) ask(ctx context.Context, question question) (answer, error) {
	pods := s.pods.Pods(question.instance.GetRef().GetNamespace())
	name := question.pod.GetName()
	pod, err := pods.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return answer{}, newFailure(agentpb.CommandResult_ERROR_CODE_NOT_FOUND, "The pod %s does not exist any more.", name)
	}
	if err != nil {
		return answer{}, newKubernetesFailure(err)
	}
	container := cmp.Or(question.params.Container, mainContainer(question))
	if names := containersOf(pod); !slices.Contains(names, container) {
		return answer{}, newRejection(agentpb.CommandResult_ERROR_CODE_INVALID_ARGUMENT,
			"The pod %s has no container %s, only %s.", name, container, strings.Join(names, ", "))
	}
	options := &corev1.PodLogOptions{Container: container, TailLines: new(int64(defaultLogLines))}
	if question.params.TailLines != nil {
		options.TailLines = new(int64(*question.params.TailLines))
	}
	if question.params.Previous != nil {
		options.Previous = *question.params.Previous
	}
	limited, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	log, err := pods.GetLogs(name, options).Stream(limited)
	if apierrors.IsBadRequest(err) { // It has not started yet, or never before.
		return answer{}, newFailure(agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, "There is no such log: %v", err)
	}
	if err != nil {
		return answer{}, explainLog(err)
	}
	defer func() { _ = log.Close() }() // It was only read.
	text, isCut, err := readEnd(log, maxLogBytes)
	if err != nil {
		return answer{}, explainLog(err)
	}
	return answer{pod: name, data: logTail{Pod: name, Container: container, Lines: splitLines(text), Truncated: isCut}}, nil
}

// explainLog says what an error in reading a log means. The API server passes the request on
// to the node of the pod.
func explainLog(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return newFailure(agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, "The node of the pod does not send the log.")
	}
	return newFailure(agentpb.CommandResult_ERROR_CODE_KUBERNETES_ERROR, "The log cannot be read: %v", err)
}

// mainContainer returns the container that serves clients.
func mainContainer(question question) string {
	switch {
	case question.pod.GetComponent() == agentpb.Component_COMPONENT_PROXY:
		return "haproxy"
	case engineOf(question.instance) == instancespec.EngineDragonfly:
		return "dragonfly"
	default:
		return "redis"
	}
}

func containersOf(pod *corev1.Pod) []string {
	var names []string
	for _, container := range slices.Concat(pod.Spec.Containers, pod.Spec.InitContainers) {
		names = append(names, container.Name)
	}
	return names
}

// readEnd returns at most the last limit bytes, from the beginning of a line, and whether
// there was more. The API server could limit the size too, but it keeps the oldest lines.
func readEnd(reader io.Reader, limit int) (text []byte, isCut bool, err error) {
	chunk := make([]byte, 32<<10)
	for {
		n, err := reader.Read(chunk)
		text = append(text, chunk[:n]...)
		if len(text) > limit {
			text, isCut = append(text[:0], text[len(text)-limit:]...), true
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false, err
		}
	}
	if end := bytes.IndexByte(text, '\n'); isCut && end >= 0 && end < len(text)-1 {
		text = text[end+1:]
	}
	return text, isCut, nil
}

func splitLines(text []byte) []string {
	if len(text) == 0 {
		return []string{}
	}
	return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
}
