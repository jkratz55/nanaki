package access

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agentpb"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/secret"
)

// ErrNoPassword means that the Secret with an instance's password does not exist or
// lacks the key.
var ErrNoPassword = errors.New("the instance's password cannot be found")

// maxPods is more than any instance has. Anybody may be able to make a StatefulSet that looks like
// an instance, and claims to have millions.
const maxPods = 100

// PodTarget is an engine pod that can be connected to.
type PodTarget struct {
	Name    string
	IP      string
	Ordinal int
	Role    agentpb.Role // as last reported
}

// Access says how to connect to the pods of an instance right now.
type Access struct {
	Kind     agentpb.ResourceKind
	Pods     []PodTarget
	Replicas int // how many pods there should be
	Port     int
	// Password is empty if the server wants none, as on Dragonfly's admin port.
	Password secret.Value
	// PreviousPassword is not empty while a password is being replaced. Until that is
	// done, a server may accept only this one.
	PreviousPassword secret.Value
	SentinelPort     int // 0 if there are no Sentinels
	MasterGroup      string
	// Hosts maps every address by which a Sentinel may know a pod to its ordinal.
	Hosts map[string]int
}

// Passwords returns the passwords to try, in this order.
func (a Access) Passwords() []secret.Value {
	var passwords []secret.Value
	for _, password := range []secret.Value{a.Password, a.PreviousPassword} {
		if !password.IsEmpty() {
			passwords = append(passwords, password)
		}
	}
	return passwords
}

// Resolver finds out how to connect to instances.
type Resolver struct {
	secrets       client.Reader
	services      client.Reader
	clusterDomain string
}

// NewResolver returns a Resolver. It reads Secrets with secrets, which must ask the API
// server and not a cache, and Services with services.
func NewResolver(secrets, services client.Reader, clusterDomain string) *Resolver {
	return &Resolver{secrets: secrets, services: services, clusterDomain: clusterDomain}
}

// Resolve returns how to connect to the instance, which is as the inventory describes it.
func (r *Resolver) Resolve(ctx context.Context, instance *agentpb.Instance) (Access, error) {
	kind := instance.GetRef().GetKind()
	access := Access{Kind: kind, Pods: targets(instance), Replicas: int(instance.GetDesiredReplicas())}
	switch kind {
	case agentpb.ResourceKind_RESOURCE_KIND_DRAGONFLY:
		access.Port = naming.PortDragonflyAdmin
		return access, nil
	case agentpb.ResourceKind_RESOURCE_KIND_REDIS_INSTANCE, agentpb.ResourceKind_RESOURCE_KIND_REDIS_HA_RELEASE:
		access.Port, access.SentinelPort, access.MasterGroup = naming.PortPrimary, naming.PortSentinel, naming.SentinelMasterGroup
		if group := instance.GetEndpoints().GetSentinelMasterGroup(); group != "" {
			access.MasterGroup = group
		}
	default:
		return Access{}, fmt.Errorf("unknown kind of instance %s", kind)
	}
	var err error
	if access.Password, access.PreviousPassword, err = r.passwords(ctx, instance); err != nil {
		return Access{}, err
	}
	access.Hosts, err = r.hosts(ctx, instance.GetRef(), access)
	return access, err
}

// Password returns the password that clients of the instance use, and its version, which is
// 0 if Nanaki does not manage it. Unlike Resolve, it does so for Dragonfly as well.
func (r *Resolver) Password(ctx context.Context, instance *agentpb.Instance) (password secret.Value, version int64, err error) {
	if !instance.GetCredentials().GetAuthEnabled() {
		return password, 0, fmt.Errorf("%w: it has none", ErrNoPassword)
	}
	found, err := r.readSecret(ctx, instance)
	if err != nil {
		return password, 0, err
	}
	// Only Nanaki's own Secrets have the annotation.
	version, err = strconv.ParseInt(found.Annotations[naming.AnnotationPasswordVersion], 10, 64)
	if err != nil {
		version = 0
	}
	return secret.New(string(found.Data[instance.GetCredentials().GetSecretKey()])), version, nil
}

func targets(instance *agentpb.Instance) []PodTarget {
	var pods []PodTarget
	for _, pod := range instance.GetPods() {
		if pod.GetComponent() == agentpb.Component_COMPONENT_ENGINE && pod.GetIp() != "" {
			pods = append(pods, PodTarget{Name: pod.GetName(), IP: pod.GetIp(), Ordinal: naming.PodOrdinal(pod.GetName()), Role: pod.GetRole()})
		}
	}
	return pods
}

// passwords returns the present password and, during a rotation, the previous one.
func (r *Resolver) passwords(ctx context.Context, instance *agentpb.Instance) (current, previous secret.Value, err error) {
	if !instance.GetCredentials().GetAuthEnabled() {
		return current, previous, nil
	}
	found, err := r.readSecret(ctx, instance)
	if err != nil {
		return current, previous, err
	}
	password := found.Data[instance.GetCredentials().GetSecretKey()]
	// Only Nanaki's own Secrets have this key.
	return secret.New(string(password)), secret.New(string(found.Data[v1alpha1.SecretKeyPreviousPassword])), nil
}

// readSecret returns the Secret with the instance's password, which is not empty.
func (r *Resolver) readSecret(ctx context.Context, instance *agentpb.Instance) (*corev1.Secret, error) {
	credentials, found := instance.GetCredentials(), &corev1.Secret{}
	key := client.ObjectKey{Namespace: instance.GetRef().GetNamespace(), Name: credentials.GetSecretName()}
	err := r.secrets.Get(ctx, key, found)
	if apierrors.IsNotFound(err) || err == nil && len(found.Data[credentials.GetSecretKey()]) == 0 {
		return nil, fmt.Errorf("%w: key %s of Secret %s", ErrNoPassword, credentials.GetSecretKey(), key)
	}
	if err != nil {
		return nil, fmt.Errorf("read the password: %w", err)
	}
	return found, nil
}

// hosts returns the addresses by which Sentinels may know the pods. With the chart's
// defaults these are the cluster IPs of the announce Services, but it can also be made
// to announce the pods' own addresses or names.
func (r *Resolver) hosts(ctx context.Context, ref *agentpb.InstanceRef, access Access) (map[string]int, error) {
	hosts := map[string]int{}
	add := func(name string, ordinal int) {
		for _, host := range naming.ServiceDNSNames(name, ref.GetNamespace(), r.clusterDomain) {
			hosts[host] = ordinal
		}
	}
	pods := access.Replicas
	for _, pod := range access.Pods {
		pods = max(pods, pod.Ordinal+1) // more than there should be while scaling down
		hosts[pod.IP] = pod.Ordinal
		add(pod.Name+"."+naming.RedisHeadlessService(ref.GetName()), pod.Ordinal)
	}
	for ordinal := range min(pods, maxPods) {
		service := &corev1.Service{}
		name := naming.RedisAnnounceService(ref.GetName(), ordinal)
		err := r.services.Get(ctx, client.ObjectKey{Namespace: ref.GetNamespace(), Name: name}, service)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read the announce Service: %w", err)
		}
		add(name, ordinal)
		if ip := service.Spec.ClusterIP; ip != "" && ip != corev1.ClusterIPNone {
			hosts[ip] = ordinal
		}
	}
	return hosts, nil
}
