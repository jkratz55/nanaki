// Package inventory knows the instances in the Agent's cluster (SPEC §11.3).
//
// It watches the Kubernetes objects that instances consist of, describes every instance in
// one message, and reports a message whenever it differs from the last one. Each kind of
// instance has a builder, which is a pure function of the objects.
package inventory
