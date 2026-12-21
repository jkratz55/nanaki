package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/jkratz55/nanaki/internal/naming"
)

// Kinds defined by this package.
const (
	KindRedisInstance      = "RedisInstance"
	KindInstanceCredential = "InstanceCredential"
)

// GroupVersion identifies this API.
var GroupVersion = schema.GroupVersion{Group: naming.Domain, Version: "v1alpha1"}

var schemeBuilder = runtime.NewSchemeBuilder(addKnownTypes)

// AddToScheme registers the types of this package with a scheme, which is what
// lets Kubernetes clients read and write them.
var AddToScheme = schemeBuilder.AddToScheme

func addKnownTypes(scheme *runtime.Scheme) error {
	scheme.AddKnownTypes(GroupVersion,
		&RedisInstance{}, &RedisInstanceList{},
		&InstanceCredential{}, &InstanceCredentialList{},
	)
	metav1.AddToGroupVersion(scheme, GroupVersion)
	return nil
}
