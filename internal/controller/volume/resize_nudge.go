package volume

import (
	"slices"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/jkratz55/nanaki/internal/naming"
)

// nudgeAfter is how long a volume may take to grow by itself. Some storage only
// makes the new space available when the pod starts again.
const nudgeAfter = 5 * time.Minute

// ResizeNudge returns the annotation that makes the pods restart when that is what
// a volume is waiting for. Afterwards it stays what it was, because removing it
// would restart them once more. canRestart tells whether this is a good moment.
func ResizeNudge(
	statefulSet *appsv1.StatefulSet, pods []corev1.Pod, claims []corev1.PersistentVolumeClaim,
	size resource.Quantity, canRestart bool, now time.Time,
) string {
	if canRestart && slices.ContainsFunc(claims, func(c corev1.PersistentVolumeClaim) bool { return isWaitingForPod(c, now) }) {
		return size.String()
	}
	if statefulSet != nil {
		return statefulSet.Spec.Template.Annotations[naming.AnnotationVolumeResize]
	}
	for _, pod := range pods { // The StatefulSet was deleted, but its pods were not.
		if nudge := pod.Annotations[naming.AnnotationVolumeResize]; nudge != "" {
			return nudge
		}
	}
	return ""
}

func isWaitingForPod(claim corev1.PersistentVolumeClaim, now time.Time) bool {
	return slices.ContainsFunc(claim.Status.Conditions, func(condition corev1.PersistentVolumeClaimCondition) bool {
		return condition.Type == corev1.PersistentVolumeClaimFileSystemResizePending &&
			condition.Status == corev1.ConditionTrue && now.Sub(condition.LastTransitionTime.Time) >= nudgeAfter
	})
}
