package credential

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/naming"
)

// podTimeout limits how long one pod may take.
const podTimeout = 5 * time.Second

// listPods returns the pods of the credential's instance that also have the given
// labels, by ordinal.
func listPods(
	ctx context.Context, live client.Reader, credential *v1alpha1.InstanceCredential, extra client.MatchingLabels,
) ([]corev1.Pod, error) {
	labels := client.MatchingLabels{
		naming.LabelInstance: credential.Spec.InstanceName,
		naming.LabelEngine:   credential.Spec.Engine,
	}
	maps.Copy(labels, extra)
	list := &corev1.PodList{}
	if err := live.List(ctx, list, client.InNamespace(credential.Namespace), labels); err != nil {
		return nil, fmt.Errorf("list the pods: %w", err)
	}
	slices.SortFunc(list.Items, func(a, b corev1.Pod) int {
		return cmp.Compare(naming.PodOrdinal(a.Name), naming.PodOrdinal(b.Name))
	})
	return list.Items, nil
}

func checkCount(pods []corev1.Pod, wanted int32) error {
	if len(pods) < int(wanted) {
		return fmt.Errorf("%d of %d pods exist", len(pods), wanted)
	}
	return nil
}

func isReady(pod corev1.Pod) bool {
	return pod.DeletionTimestamp.IsZero() && slices.ContainsFunc(pod.Status.Conditions, func(condition corev1.PodCondition) bool {
		return condition.Type == corev1.PodReady && condition.Status == corev1.ConditionTrue
	})
}

// eachPod calls do for all pods at the same time. The error names every pod for
// which it failed.
func eachPod(ctx context.Context, pods []corev1.Pod, port int, do func(ctx context.Context, address string) error) error {
	failures := make([]error, len(pods))
	var group sync.WaitGroup
	for i, pod := range pods {
		if pod.Status.PodIP == "" {
			failures[i] = fmt.Errorf("pod %s has no address yet", pod.Name)
			continue
		}
		group.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, podTimeout)
			defer cancel()
			if err := do(ctx, net.JoinHostPort(pod.Status.PodIP, strconv.Itoa(port))); err != nil {
				failures[i] = fmt.Errorf("pod %s: %w", pod.Name, err)
			}
		})
	}
	group.Wait()
	return errors.Join(failures...)
}
