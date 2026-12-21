package naming

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRedisStatefulSet_AndEveryOtherDerivedName(t *testing.T) {
	const instance = "orders-cache"
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"credentials secret", CredentialsSecret(instance), "orders-cache-credentials"},
		{"certificate", Certificate(instance), "orders-cache-tls"},
		{"certificate secret", CertificateSecret(instance), "orders-cache-tls"},
		{"stateful set", RedisStatefulSet(instance), "orders-cache-server"},
		{"redis pod", RedisPod(instance, 2), "orders-cache-server-2"},
		{"data volume", RedisDataVolumeClaim(instance, 0), "data-orders-cache-server-0"},
		{"headless service", RedisHeadlessService(instance), "orders-cache"},
		{"announce service", RedisAnnounceService(instance, 1), "orders-cache-announce-1"},
		{"proxy", RedisProxy(instance), "orders-cache-haproxy"},
		{"proxy certificate", RedisProxyCertificateSecret(instance), "orders-cache-proxy-tls"},
		{"config map", RedisConfigMap(instance), "orders-cache-configmap"},
		{"health config map", RedisHealthConfigMap(instance), "orders-cache-health-configmap"},
		{"server network policy", RedisServerNetworkPolicy(instance), "orders-cache-redis"},
		{"proxy network policy", RedisProxyNetworkPolicy(instance), "orders-cache-proxy"},
		{"dragonfly pod", DragonflyPod(instance, 0), "orders-cache-0"},
		{"dragonfly network policy", DragonflyNetworkPolicy(instance), "orders-cache"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.got)
		})
	}
}

func TestServiceDNSNames(t *testing.T) {
	assert.Equal(t, []string{
		"orders-cache-haproxy",
		"orders-cache-haproxy.redis",
		"orders-cache-haproxy.redis.svc",
		"orders-cache-haproxy.redis.svc.cluster.local",
	}, ServiceDNSNames(RedisProxy("orders-cache"), "redis", "cluster.local"))
}
