// Package kubetest runs a real Kubernetes API server for tests.
//
// It wraps controller-runtime's envtest, which starts kube-apiserver and etcd
// and nothing else: resources are validated and stored, but no controllers run,
// so workloads never get pods and deleted owners leave their children behind.
//
// The server binaries are downloaded into bin/envtest on first use, at the
// version pinned here, so that "go test ./..." needs no preparation.
package kubetest
