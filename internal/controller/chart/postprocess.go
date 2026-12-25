package chart

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

// Files in the ConfigMap of the chart.
const (
	haproxyConfigKey    = "haproxy.cfg"
	splitBrainScriptKey = "fix-split-brain.sh"
)

// expectedKinds are the kinds the chart may produce. Anything else means that a
// value or a new chart version turned on something nobody considered.
var expectedKinds = []string{
	"StatefulSet", "Deployment", "Service", "ConfigMap", "ServiceAccount", "PodDisruptionBudget", "ServiceMonitor",
}

// PostProcessor corrects the rendered chart and completes it with the objects
// Nanaki builds itself (SPEC §8.6).
type PostProcessor struct {
	controllerNamespace string
}

// NewPostProcessor returns a PostProcessor. Pods in controllerNamespace are
// always allowed to connect to Redis and Sentinel.
func NewPostProcessor(controllerNamespace string) *PostProcessor {
	return &PostProcessor{controllerNamespace: controllerNamespace}
}

// Process returns the complete object set of an instance. It modifies rendered.
func (p *PostProcessor) Process(rendered []*unstructured.Unstructured, in ValuesInput) ([]*unstructured.Unstructured, error) {
	if err := checkKinds(rendered); err != nil {
		return nil, err
	}
	for _, object := range rendered {
		normalise(object)
	}
	if err := labelPods(rendered, in.Instance); err != nil {
		return nil, err
	}
	if err := annotateProxyPods(rendered, in); err != nil {
		return nil, err
	}
	if _, err := patchFile(rendered, in.Instance.Name, splitBrainScriptKey, PatchSplitBrainScript); err != nil {
		return nil, err
	}
	if in.tls() {
		if err := useTLSOnReadOnlyPort(rendered, in.Instance.Name); err != nil {
			return nil, err
		}
	}
	generated, err := p.generate(in)
	if err != nil {
		return nil, err
	}
	objects := slices.Concat(rendered, generated)
	for _, object := range objects {
		adopt(object, in.Instance)
	}
	return objects, nil
}

// generate builds the objects that do not come from the chart.
func (p *PostProcessor) generate(in ValuesInput) ([]*unstructured.Unstructured, error) {
	var objects []*unstructured.Unstructured
	if policy := in.Instance.Spec.NetworkPolicy; policy != nil && policy.Enabled {
		policies, err := networkPolicies(in.Instance, p.controllerNamespace)
		if err != nil {
			return nil, err
		}
		objects = append(objects, policies...)
	}
	if !in.tls() {
		return objects, nil
	}
	if in.Certificate == nil {
		return nil, errors.New("the instance uses TLS, but its certificate has not been issued yet")
	}
	certificate, err := buildCertificate(in.Instance, in.Config.ClusterDomain)
	if err != nil {
		return nil, err
	}
	secret, err := in.Certificate.proxySecret(in.Instance)
	if err != nil {
		return nil, err
	}
	return append(objects, certificate, secret), nil
}

func checkKinds(objects []*unstructured.Unstructured) error {
	for _, object := range objects {
		if !slices.Contains(expectedKinds, object.GetKind()) {
			return fmt.Errorf("the chart rendered an unexpected %s named %s", object.GetKind(), object.GetName())
		}
	}
	return nil
}

// normalise removes what the templates leave behind when a value is not set:
// nulls and empty maps and lists, which server-side apply would refuse or take
// ownership of. It must only be used on chart output. In a NetworkPolicy an empty
// list means something entirely different from a missing one.
func normalise(object *unstructured.Unstructured) {
	prune(object.Object)
}

func prune(value any) (empty bool) {
	switch typed := value.(type) {
	case nil:
		return true
	case map[string]any:
		for key, child := range typed {
			empty := prune(child)
			// An empty emptyDir is what makes a volume an emptyDir.
			isSetting := key == "emptyDir" && child != nil
			if empty && !isSetting {
				delete(typed, key)
			}
		}
		return len(typed) == 0
	case []any:
		for _, item := range typed {
			prune(item) // Removing items would change the meaning of the others.
		}
		return len(typed) == 0
	default:
		return false
	}
}

// adopt marks object as belonging to instance. Labels of the instance itself are
// not copied: Argo CD's tracking label would make Argo CD claim the object.
func adopt(object *unstructured.Unstructured, instance *v1alpha1.RedisInstance) {
	object.SetNamespace(instance.Namespace)
	labels := object.GetLabels()
	if labels == nil {
		labels = map[string]string{}
	}
	maps.Copy(labels, objectLabels(instance))
	object.SetLabels(labels)
	object.SetOwnerReferences([]metav1.OwnerReference{
		*metav1.NewControllerRef(instance, v1alpha1.GroupVersion.WithKind("RedisInstance")),
	})
}

// objectLabels are the labels of every object of an instance.
func objectLabels(instance *v1alpha1.RedisInstance) map[string]string {
	return naming.ObjectLabels(instance.Name, string(instancespec.EngineRedis))
}

// labelPods adds Nanaki's labels to the pod templates. The chart has values for
// this, but writes them without quotes: a team or cost center named "4411" would
// become a number, which Kubernetes refuses as a label.
func labelPods(objects []*unstructured.Unstructured, instance *v1alpha1.RedisInstance) error {
	for kind, component := range map[string]string{
		"StatefulSet": naming.ComponentRedis,
		"Deployment":  naming.ComponentProxy,
	} {
		workload, err := find(objects, kind)
		if err != nil {
			return err
		}
		labels := map[string]string{
			naming.LabelInstance:  instance.Name,
			naming.LabelEngine:    string(instancespec.EngineRedis),
			naming.LabelComponent: component,
		}
		for _, key := range []string{naming.LabelTeam, naming.LabelCostCenter} {
			if value := instance.Labels[key]; value != "" {
				labels[key] = value
			}
		}
		if err := addToPodTemplate(workload, "labels", labels); err != nil {
			return err
		}
	}
	return nil
}

// annotateProxyPods makes HAProxy restart when the password or the certificate
// changes. It reads both only when it starts.
func annotateProxyPods(objects []*unstructured.Unstructured, in ValuesInput) error {
	proxy, err := find(objects, "Deployment")
	if err != nil {
		return err
	}
	annotations := map[string]string{
		naming.AnnotationCredentialsVersion: strconv.FormatInt(in.AcceptedCredVersion, 10),
	}
	if in.tls() && in.Certificate != nil {
		annotations[naming.AnnotationTLSCertHash] = in.Certificate.Hash()
	}
	return addToPodTemplate(proxy, "annotations", annotations)
}

// useTLSOnReadOnlyPort applies PatchReadOnlyFrontendTLS. The chart's checksum
// annotation covers the file before the patch, so the patched file gets its own.
func useTLSOnReadOnlyPort(objects []*unstructured.Unstructured, instance string) error {
	patched, err := patchFile(objects, instance, haproxyConfigKey, PatchReadOnlyFrontendTLS)
	if err != nil {
		return err
	}
	proxy, err := find(objects, "Deployment")
	if err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(patched))
	return addToPodTemplate(proxy, "annotations", map[string]string{
		naming.AnnotationHAProxyConfigHash: hex.EncodeToString(hash[:]),
	})
}

// patchFile changes a file in the ConfigMap of the chart, and returns the result.
func patchFile(
	objects []*unstructured.Unstructured, instance, key string, patch func(content string) (string, error),
) (patched string, err error) {
	index := slices.IndexFunc(objects, func(object *unstructured.Unstructured) bool {
		return object.GetKind() == "ConfigMap" && object.GetName() == naming.RedisConfigMap(instance)
	})
	if index < 0 {
		return "", errors.New("the chart rendered no configuration")
	}
	content, _, err := unstructured.NestedString(objects[index].Object, "data", key)
	if err != nil {
		return "", err
	}
	if patched, err = patch(content); err != nil {
		return "", err
	}
	return patched, unstructured.SetNestedField(objects[index].Object, patched, "data", key)
}

// find returns the only object of a kind.
func find(objects []*unstructured.Unstructured, kind string) (*unstructured.Unstructured, error) {
	var found *unstructured.Unstructured
	for _, object := range objects {
		if object.GetKind() != kind {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("the chart rendered more than one %s", kind)
		}
		found = object
	}
	if found == nil {
		return nil, fmt.Errorf("the chart rendered no %s", kind)
	}
	return found, nil
}

// addToPodTemplate adds entries to the labels or annotations of a workload's pods.
func addToPodTemplate(workload *unstructured.Unstructured, field string, entries map[string]string) error {
	path := []string{"spec", "template", "metadata", field}
	existing, _, err := unstructured.NestedStringMap(workload.Object, path...)
	if err != nil {
		return fmt.Errorf("%s %s: %w", workload.GetKind(), workload.GetName(), err)
	}
	if existing == nil {
		existing = map[string]string{}
	}
	maps.Copy(existing, entries)
	return unstructured.SetNestedStringMap(workload.Object, existing, path...)
}
