package volume

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/internal/naming"
)

var testTime = time.Date(2026, 12, 21, 15, 4, 5, 0, time.UTC)

func TestResizeNudge(t *testing.T) {
	nudged := map[string]string{naming.AnnotationVolumeResize: "2Gi"}
	existing := &appsv1.StatefulSet{}
	existing.Spec.Template.Annotations = nudged
	pods := []corev1.Pod{{}, {ObjectMeta: metav1.ObjectMeta{Annotations: nudged}}}
	pendingFor := func(age time.Duration) []corev1.PersistentVolumeClaim {
		return []corev1.PersistentVolumeClaim{{}, {Status: corev1.PersistentVolumeClaimStatus{Conditions: []corev1.PersistentVolumeClaimCondition{{
			Type: corev1.PersistentVolumeClaimFileSystemResizePending, Status: corev1.ConditionTrue,
			LastTransitionTime: metav1.NewTime(testTime.Add(-age)),
		}}}}}
	}
	for name, tt := range map[string]struct {
		statefulSet *appsv1.StatefulSet
		pods        []corev1.Pod
		claims      []corev1.PersistentVolumeClaim
		cannot      bool // restart
		want        string
	}{
		"nothing to do":                       {statefulSet: &appsv1.StatefulSet{}, want: ""},
		"the volume may still grow by itself": {statefulSet: &appsv1.StatefulSet{}, claims: pendingFor(nudgeAfter - time.Second), want: ""},
		"the volume waits for its pod":        {statefulSet: &appsv1.StatefulSet{}, claims: pendingFor(nudgeAfter), want: "4Gi"},
		"during a rollout":                    {statefulSet: &appsv1.StatefulSet{}, claims: pendingFor(nudgeAfter), cannot: true, want: ""},
		"for the second time":                 {statefulSet: existing, claims: pendingFor(nudgeAfter), want: "4Gi"},
		"stays afterwards":                    {statefulSet: existing, want: "2Gi"},
		"survives the StatefulSet":            {pods: pods, want: "2Gi"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.want, ResizeNudge(tt.statefulSet, tt.pods, tt.claims, resource.MustParse("4Gi"), !tt.cannot, testTime))
		})
	}
}
