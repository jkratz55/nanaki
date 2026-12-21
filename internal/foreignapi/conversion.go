package foreignapi

import (
	"fmt"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

// ToUnstructured converts one of this package's types for use with a Kubernetes
// client, which does not know the types themselves. object must be a pointer.
func ToUnstructured(object any) (*unstructured.Unstructured, error) {
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(object)
	if err != nil {
		return nil, fmt.Errorf("convert %T: %w", object, err)
	}
	return &unstructured.Unstructured{Object: content}, nil
}

// FromUnstructured converts what a client returned to one of this package's
// types, leaving out the fields the type does not have.
func FromUnstructured[T any](object *unstructured.Unstructured) (*T, error) {
	var converted T
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(object.Object, &converted); err != nil {
		return nil, fmt.Errorf("convert %s %s/%s: %w", object.GetKind(), object.GetNamespace(), object.GetName(), err)
	}
	return &converted, nil
}
