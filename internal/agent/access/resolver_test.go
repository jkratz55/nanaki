package access

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

func newSecret(data map[string]string) *corev1.Secret {
	found := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "pw"}, Data: map[string][]byte{}}
	for key, value := range data {
		found.Data[key] = []byte(value)
	}
	return found
}

func newService(name, clusterIP string) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: name}, Spec: corev1.ServiceSpec{ClusterIP: clusterIP},
	}
}

// newMessage describes an instance with two of three pods, one of which has no address yet.
func newMessage(kind agentpb.ResourceKind) *agentpb.Instance {
	return &agentpb.Instance{
		Ref: &agentpb.InstanceRef{Kind: kind, Namespace: "redis", Name: "a"}, DesiredReplicas: 3,
		Pods: []*agentpb.PodInfo{
			{Name: "a-server-0", Component: agentpb.Component_COMPONENT_ENGINE, Ip: "10.0.0.1", Role: agentpb.Role_ROLE_MASTER},
			{Name: "a-server-1", Component: agentpb.Component_COMPONENT_ENGINE},
			{Name: "a-haproxy-x", Component: agentpb.Component_COMPONENT_PROXY, Ip: "10.0.0.9"},
		},
		Endpoints:   &agentpb.Endpoints{},
		Credentials: &agentpb.CredentialsInfo{AuthEnabled: true, SecretName: "pw", SecretKey: "password"},
	}
}

func TestAccess_Passwords(t *testing.T) {
	one, two := secret.New("1"), secret.New("2")
	assert.Empty(t, Access{}.Passwords())
	assert.Equal(t, []secret.Value{one}, Access{Password: one}.Passwords())
	assert.Equal(t, []secret.Value{one, two}, Access{Password: one, PreviousPassword: two}.Passwords())
}

func TestResolver_Resolve_Redis(t *testing.T) {
	kube := fake.NewClientBuilder().WithObjects(
		newSecret(map[string]string{"password": "new", "previous-password": "old"}),
		newService("a-announce-0", "10.1.0.1"), newService("a-announce-2", corev1.ClusterIPNone),
	).Build()
	resolver := NewResolver(kube, kube, "cluster.local")
	message := newMessage(agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE)
	access, err := resolver.Resolve(t.Context(), message)
	require.NoError(t, err)
	assert.Equal(t, []PodTarget{{Name: "a-server-0", IP: "10.0.0.1", Role: agentpb.Role_ROLE_MASTER}}, access.Pods)
	assert.Equal(t, []int{3, 6379, 26379}, []int{access.Replicas, access.Port, access.SentinelPort})
	assert.Equal(t, "mymaster", access.MasterGroup)
	assert.Equal(t, "new", access.Password.Reveal())
	assert.Equal(t, "old", access.PreviousPassword.Reveal())
	for host, ordinal := range map[string]int{
		"10.0.0.1": 0, "10.1.0.1": 0, "a-announce-0": 0, "a-announce-0.redis.svc.cluster.local": 0, "a-announce-2.redis": 2,
		"a-server-0.a.redis.svc.cluster.local": 0,
	} {
		assert.Contains(t, access.Hosts, host)
		assert.Equal(t, ordinal, access.Hosts[host], host)
	}
	assert.NotContains(t, access.Hosts, "None")
	assert.NotContains(t, access.Hosts, "a-announce-1", "there is no such Service")

	message = newMessage(agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE)
	message.Endpoints.SentinelMasterGroup, message.Credentials, message.DesiredReplicas = "other", nil, 1
	message.Pods[1].Name, message.Pods[1].Ip = "a-server-2", "10.0.0.3" // left over from scaling down
	access, err = resolver.Resolve(t.Context(), message)
	require.NoError(t, err)
	assert.Equal(t, "other", access.MasterGroup)
	assert.Empty(t, access.Passwords())
	assert.Contains(t, access.Hosts, "a-announce-2")

	// Whoever claims to have so many pods must not hold up the others.
	message.DesiredReplicas = math.MaxInt32
	started := time.Now()
	_, err = resolver.Resolve(t.Context(), message)
	require.NoError(t, err)
	assert.Less(t, time.Since(started), 5*time.Second)
}

func TestResolver_Password(t *testing.T) {
	stored := newSecret(map[string]string{"password": "new", "previous-password": "old", "next-password": "next"})
	stored.Annotations = map[string]string{"nanaki.jkratz55.github.io/password-version": "7"}
	ask := func(kube client.Reader, change func(*agentpb.Instance)) (string, int64, error) {
		message := newMessage(agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY)
		change(message)
		password, version, err := NewResolver(kube, nil, "cluster.local").Password(t.Context(), message)
		return password.Reveal(), version, err
	}
	as := func(*agentpb.Instance) {}
	password, version, err := ask(fake.NewClientBuilder().WithObjects(stored).Build(), as)
	require.NoError(t, err)
	assert.Equal(t, "new", password)
	assert.EqualValues(t, 7, version)

	stored.Annotations = nil
	kube := fake.NewClientBuilder().WithObjects(stored).Build()
	_, version, err = ask(kube, as)
	require.NoError(t, err)
	assert.Zero(t, version, "it is not Nanaki's")
	for name, change := range map[string]func(*agentpb.Instance){
		"no password": func(i *agentpb.Instance) { i.Credentials.AuthEnabled = false },
		"unknown":     func(i *agentpb.Instance) { i.Credentials = nil },
		"no Secret":   func(i *agentpb.Instance) { i.Credentials.SecretName = "x" },
		"no key":      func(i *agentpb.Instance) { i.Credentials.SecretKey = "x" },
	} {
		password, _, err = ask(kube, change)
		require.ErrorIs(t, err, ErrNoPassword, name)
		assert.Empty(t, password, name)
	}
}

func TestResolver_Resolve_Dragonfly(t *testing.T) {
	resolver := NewResolver(nil, nil, "cluster.local")
	access, err := resolver.Resolve(t.Context(), newMessage(agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY))
	require.NoError(t, err)
	assert.Equal(t, 9999, access.Port)
	assert.Zero(t, access.SentinelPort)
	assert.Empty(t, access.Passwords(), "the admin port wants none")
	assert.Len(t, access.Pods, 1)
}

func TestResolver_Resolve_Fails(t *testing.T) {
	message := newMessage(agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE)
	for _, kube := range []client.Client{
		fake.NewClientBuilder().Build(), fake.NewClientBuilder().WithObjects(newSecret(map[string]string{"password": ""})).Build(),
	} {
		_, err := NewResolver(kube, kube, "cluster.local").Resolve(t.Context(), message)
		assert.ErrorIs(t, err, ErrNoPassword)
	}
	broken := fake.NewClientBuilder().WithInterceptorFuncs(interceptor.Funcs{
		Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
			return errors.New("away")
		},
	}).Build()
	working := fake.NewClientBuilder().WithObjects(newSecret(map[string]string{"password": "x"})).Build()
	_, err := NewResolver(broken, working, "cluster.local").Resolve(t.Context(), message)
	assert.ErrorContains(t, err, "read the password: away")
	assert.NotErrorIs(t, err, ErrNoPassword)
	_, err = NewResolver(working, broken, "cluster.local").Resolve(t.Context(), message)
	assert.ErrorContains(t, err, "announce Service: away")
	_, err = NewResolver(working, working, "cluster.local").Resolve(t.Context(), &agentpb.Instance{})
	assert.ErrorContains(t, err, "unknown kind")
}

func TestAccess_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, Access{Password: secret.New("hunter2"), PreviousPassword: secret.New("hunter2")}, "hunter2")
}
