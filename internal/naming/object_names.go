package naming

import (
	"fmt"
	"strconv"
	"strings"
)

// SentinelMasterGroup is the name under which Sentinel monitors the master of
// every managed Redis instance.
const SentinelMasterGroup = "mymaster"

// Ports clients and components connect to.
const (
	PortPrimary        = 6379  // current master, for both engines
	PortReadOnly       = 6380  // load-balanced Redis replicas
	PortSentinel       = 26379 // Redis Sentinel
	PortDragonflyAdmin = 9999  // unauthenticated Dragonfly administration and metrics
)

// Names shared by both engines. The primary resource and the InstanceCredential
// are named after the instance itself.

// CredentialsSecret is the Secret holding the instance's password.
func CredentialsSecret(instance string) string { return instance + "-credentials" }

// Certificate is the cert-manager Certificate of an instance with TLS.
func Certificate(instance string) string { return instance + "-tls" }

// CertificateSecret is the Secret cert-manager writes the certificate to.
func CertificateSecret(instance string) string { return instance + "-tls" }

// Names of a managed Redis instance's objects. Those rendered by the redis-ha
// chart follow the chart's scheme with fullnameOverride set to the instance name.

// RedisStatefulSet runs Redis and Sentinel.
func RedisStatefulSet(instance string) string { return instance + "-server" }

// RedisPod is the pod with the given ordinal.
func RedisPod(instance string, ordinal int) string {
	return RedisStatefulSet(instance) + "-" + strconv.Itoa(ordinal)
}

// PodOrdinal returns the number at the end of the name of a StatefulSet's pod, or
// of an object that belongs to one pod. It returns -1 if there is none.
func PodOrdinal(name string) int {
	number, err := strconv.Atoi(name[strings.LastIndex(name, "-")+1:])
	if err != nil {
		return -1
	}
	return number
}

// RedisDataVolumeClaim is the data volume of the pod with the given ordinal.
func RedisDataVolumeClaim(instance string, ordinal int) string {
	return "data-" + RedisPod(instance, ordinal)
}

// RedisHeadlessService covers all Redis pods.
func RedisHeadlessService(instance string) string { return instance }

// RedisAnnounceService gives one Redis pod a stable address.
func RedisAnnounceService(instance string, ordinal int) string {
	return instance + "-announce-" + strconv.Itoa(ordinal)
}

// RedisProxy is both the HAProxy Deployment and the Service clients connect to.
func RedisProxy(instance string) string { return instance + "-haproxy" }

// RedisProxyCertificateSecret holds certificate and key in the single file
// HAProxy requires.
func RedisProxyCertificateSecret(instance string) string { return instance + "-proxy-tls" }

// RedisConfigMap holds the Redis, Sentinel and HAProxy configuration.
func RedisConfigMap(instance string) string { return instance + "-configmap" }

// RedisHealthConfigMap holds the probe scripts.
func RedisHealthConfigMap(instance string) string { return instance + "-health-configmap" }

// RedisServerNetworkPolicy protects the Redis and Sentinel ports.
func RedisServerNetworkPolicy(instance string) string { return instance + "-redis" }

// RedisProxyNetworkPolicy protects the HAProxy pods.
func RedisProxyNetworkPolicy(instance string) string { return instance + "-proxy" }

// Names of a Dragonfly instance's objects. The operator names the StatefulSet,
// Service and disruption budget after the resource, which is the instance name.

// DragonflyPod is the pod with the given ordinal.
func DragonflyPod(instance string, ordinal int) string {
	return instance + "-" + strconv.Itoa(ordinal)
}

// DragonflyNetworkPolicy protects the unauthenticated admin port.
func DragonflyNetworkPolicy(instance string) string { return instance }

// Addresses.

// ServiceHost is the cluster-internal DNS name of a Service.
func ServiceHost(service, namespace, clusterDomain string) string {
	return fmt.Sprintf("%s.%s.svc.%s", service, namespace, clusterDomain)
}

// ServiceDNSNames lists every name under which clients inside the cluster can
// reach a Service, from shortest to fully qualified. Certificates cover them all.
func ServiceDNSNames(service, namespace, clusterDomain string) []string {
	return []string{
		service,
		service + "." + namespace,
		service + "." + namespace + ".svc",
		ServiceHost(service, namespace, clusterDomain),
	}
}
