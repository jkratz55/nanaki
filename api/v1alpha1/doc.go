// Package v1alpha1 defines Nanaki's Kubernetes API: RedisInstance, a managed
// Redis Sentinel deployment, and InstanceCredential, the password of an instance
// of either engine (SPEC §7).
//
// Validation is expressed as markers and becomes part of the generated CRDs, so
// the API server enforces it for hand-written resources too. Run "make generate"
// after changing a type.
//
// The Portal imports this package to write manifests. It must therefore not
// depend on controller-runtime, directly or through generated code.
//
// +kubebuilder:object:generate=true
// +groupName=nanaki.jkratz55.github.io
package v1alpha1
