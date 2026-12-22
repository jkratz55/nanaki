package manifest

import (
	"maps"
	"slices"
	"strconv"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	// snapshotFile replaces Dragonfly's default, a new name for every snapshot.
	// Dragonfly never deletes old ones, so they would fill the volume.
	snapshotFile = "snapshot"
	// snapshotGracePeriod gives a pod time to write a snapshot when it stops.
	snapshotGracePeriod int64 = 300
)

// dragonflyObjects returns the bundle of SPEC §9.1: the Dragonfly resource, and before it
// what the resource needs.
func dragonflyObjects(in input) ([]any, error) {
	objects := []any{dragonflyCredential(in)}
	if in.spec.TLS {
		certificate, err := dragonflyCertificate(in)
		if err != nil {
			return nil, err
		}
		objects = append(objects, certificate)
	}
	if in.env.NetworkPolicy.Enabled {
		objects = append(objects, dragonflyNetworkPolicy(in))
	}
	primary, err := dragonflyResource(in)
	if err != nil {
		return nil, err
	}
	return append(objects, primary), nil
}

// dragonflyCredential makes the Controller generate the password.
func dragonflyCredential(in input) *v1alpha1.InstanceCredential {
	return &v1alpha1.InstanceCredential{
		TypeMeta:   metav1.TypeMeta{APIVersion: v1alpha1.GroupVersion.String(), Kind: v1alpha1.KindInstanceCredential},
		ObjectMeta: in.objectMeta(in.spec.Name),
		Spec: v1alpha1.InstanceCredentialSpec{
			Engine: string(in.spec.Engine), InstanceName: in.spec.Name, KeyVault: keyVault(in.env.KeyVault, in.spec.Name),
		},
	}
}

func dragonflyResource(in input) (*foreignapi.Dragonfly, error) {
	object, err := in.primaryMeta()
	if err != nil {
		return nil, err
	}
	options := *in.spec.Dragonfly
	dragonfly := &foreignapi.Dragonfly{
		TypeMeta: metav1.TypeMeta{
			APIVersion: foreignapi.DragonflyGVK.GroupVersion().String(), Kind: foreignapi.DragonflyGVK.Kind,
		},
		ObjectMeta: object,
		Spec: foreignapi.DragonflySpec{
			Image:                in.version.Image,
			Replicas:             int32(in.spec.Replicas), //nolint:gosec // Validated: a handful.
			Resources:            dragonflyResources(in.spec.MemoryMb, options.Shards),
			Args:                 dragonflyArgs(options, in.spec.Config),
			PodMetadata:          &foreignapi.ObjectMetadata{Labels: dragonflyPodLabels(in)},
			OwnedObjectsMetadata: &foreignapi.ObjectMetadata{Labels: dragonflyOwnedLabels(in)},
			Authentication: &foreignapi.DragonflyAuthentication{PasswordFromSecret: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: naming.CredentialsSecret(in.spec.Name)},
				Key:                  v1alpha1.SecretKeyPassword,
			}},
			// No volume may outlive its pod: a later instance of the same name would
			// start with the data on it.
			PersistentVolumeClaimRetentionPolicy: &appsv1.StatefulSetPersistentVolumeClaimRetentionPolicy{
				WhenDeleted: appsv1.DeletePersistentVolumeClaimRetentionPolicyType,
				WhenScaled:  appsv1.DeletePersistentVolumeClaimRetentionPolicyType,
			},
			TopologySpreadConstraints: []corev1.TopologySpreadConstraint{{
				MaxSkew: 1, TopologyKey: corev1.LabelHostname, WhenUnsatisfiable: corev1.ScheduleAnyway,
				// The operator's own label.
				LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": in.spec.Name}},
			}},
			NodeSelector: in.env.Scheduling.NodeSelector,
			Tolerations:  in.env.Scheduling.Tolerations,
		},
	}
	if in.spec.TLS {
		dragonfly.Spec.TLSSecretRef = &corev1.SecretReference{Name: naming.CertificateSecret(in.spec.Name)}
	}
	if snapshot := options.Snapshot; snapshot != nil {
		dragonfly.Spec.Snapshot = &foreignapi.DragonflySnapshot{
			Cron: snapshot.Cron, PersistentVolumeClaimSpec: volumeClaim(snapshot.StorageClassName, snapshot.StorageGb),
		}
		dragonfly.Spec.TerminationGracePeriodSeconds = new(snapshotGracePeriod)
	}
	if tiering := options.Tiering; tiering != nil {
		dragonfly.Spec.Tiering = &foreignapi.DragonflyTiering{
			PersistentVolumeClaimSpec: volumeClaim(tiering.StorageClassName, tiering.StorageGb),
		}
	}
	return dragonfly, nil
}

// dragonflyPodLabels are for the Agent, the network policy and cost allocation.
func dragonflyPodLabels(in input) map[string]string {
	return map[string]string{
		naming.LabelInstance:   in.spec.Name,
		naming.LabelEngine:     string(in.spec.Engine),
		naming.LabelTeam:       in.spec.Team,
		naming.LabelCostCenter: in.spec.CostCenter,
	}
}

// dragonflyOwnedLabels are for what the operator creates, such as the StatefulSet. The
// operator sets app.kubernetes.io/managed-by itself, and does nothing at all for a
// resource that asks for another value. Its CRD does not say so.
func dragonflyOwnedLabels(in input) map[string]string {
	labels := in.objectLabels()
	delete(labels, naming.LabelManagedBy)
	return labels
}

// dragonflyResources gives every shard a CPU core of its own.
func dragonflyResources(memoryMb, shards int) *corev1.ResourceRequirements {
	amounts := corev1.ResourceList{
		corev1.ResourceCPU:    *resource.NewQuantity(int64(shards), resource.DecimalSI),
		corev1.ResourceMemory: mebibytes(memoryMb),
	}
	return &corev1.ResourceRequirements{Requests: amounts, Limits: amounts}
}

func dragonflyArgs(options instancespec.DragonflyOptions, config map[string]string) []string {
	args := []string{"--proactor_threads=" + strconv.Itoa(options.Shards)}
	if options.Snapshot != nil {
		args = append(args, "--dbfilename="+snapshotFile)
	}
	for _, key := range slices.Sorted(maps.Keys(config)) {
		args = append(args, "--"+key+"="+config[key])
	}
	return args
}

func volumeClaim(storageClass string, sizeGb int) *corev1.PersistentVolumeClaimSpec {
	return &corev1.PersistentVolumeClaimSpec{
		AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
		StorageClassName: &storageClass,
		Resources: corev1.VolumeResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceStorage: gibibytes(sizeGb)},
		},
	}
}
