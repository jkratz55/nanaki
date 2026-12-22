package redisinstance

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/engine/sentinel"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/secret"
)

// podTimeout limits how long a pod may take to answer.
const podTimeout = 2 * time.Second

// observation is the state of an instance in the cluster.
type observation struct {
	clusterDomain string
	statefulSet   *appsv1.StatefulSet // nil if there is none
	proxy         *appsv1.Deployment  // nil if there is none
	pods          []corev1.Pod        // the Redis pods, by ordinal
	claims        []corev1.PersistentVolumeClaim
	roles         sentinel.View
}

// observer finds out how an instance is doing.
type observer struct {
	lookup        lookup
	clusterDomain string
	// observeRoles asks the pods for their roles. Tests replace it, because their
	// API server has no pods to ask.
	observeRoles func(ctx context.Context, cluster sentinel.Cluster) sentinel.View
}

func (o *observer) observe(ctx context.Context, instance *v1alpha1.RedisInstance) (observation, error) {
	result := observation{clusterDomain: o.clusterDomain}
	var err error
	if result.statefulSet, err = o.lookup.statefulSet(ctx, instance); err != nil {
		return observation{}, err
	}
	proxy := &appsv1.Deployment{}
	err = o.lookup.client.Get(ctx, client.ObjectKey{Namespace: instance.Namespace, Name: naming.RedisProxy(instance.Name)}, proxy)
	if client.IgnoreNotFound(err) != nil {
		return observation{}, fmt.Errorf("read the Deployment: %w", err)
	}
	if err == nil {
		result.proxy = proxy
	}
	if result.pods, err = o.lookup.pods(ctx, instance, naming.ComponentRedis); err != nil {
		return observation{}, err
	}
	slices.SortFunc(result.pods, func(a, b corev1.Pod) int { return cmp.Compare(ordinal(a.Name), ordinal(b.Name)) })
	if result.claims, err = o.lookup.dataVolumeClaims(ctx, instance, int(instance.Spec.Replicas)); err != nil {
		return observation{}, err
	}
	cluster, err := o.cluster(ctx, instance, result.pods)
	if err != nil {
		return observation{}, err
	}
	if len(cluster.Members) > 0 {
		result.roles = o.observeRoles(ctx, cluster)
	}
	return result, nil
}

// cluster describes how to reach the instance's Redis servers and Sentinels.
func (o *observer) cluster(ctx context.Context, instance *v1alpha1.RedisInstance, pods []corev1.Pod) (sentinel.Cluster, error) {
	cluster := sentinel.Cluster{
		Replicas:  int(instance.Spec.Replicas),
		Announced: map[string]int{},
		Group:     naming.SentinelMasterGroup,
		Timeout:   podTimeout,
	}
	for _, pod := range pods {
		if pod.Status.PodIP == "" {
			continue
		}
		cluster.Members = append(cluster.Members, sentinel.Member{
			Ordinal:         ordinal(pod.Name),
			RedisAddress:    net.JoinHostPort(pod.Status.PodIP, strconv.Itoa(naming.PortPrimary)),
			SentinelAddress: net.JoinHostPort(pod.Status.PodIP, strconv.Itoa(naming.PortSentinel)),
		})
	}
	services := &corev1.ServiceList{}
	err := o.lookup.client.List(ctx, services, client.InNamespace(instance.Namespace), client.MatchingLabels{naming.LabelInstance: instance.Name})
	if err != nil {
		return sentinel.Cluster{}, fmt.Errorf("list the Services: %w", err)
	}
	for _, service := range services.Items {
		if isAnnounceService(instance.Name, v1alpha1.InventoryEntry{Kind: "Service", Name: service.Name}) {
			cluster.Announced[service.Spec.ClusterIP] = ordinal(service.Name)
		}
	}
	credentials := &corev1.Secret{}
	err = o.lookup.client.Get(ctx, client.ObjectKey{Namespace: instance.Namespace, Name: naming.CredentialsSecret(instance.Name)}, credentials)
	if client.IgnoreNotFound(err) != nil {
		return sentinel.Cluster{}, fmt.Errorf("read the credentials: %w", err)
	}
	for _, key := range []string{v1alpha1.SecretKeyPassword, v1alpha1.SecretKeyPreviousPassword} {
		if password := credentials.Data[key]; len(password) > 0 {
			cluster.Passwords = append(cluster.Passwords, secret.New(string(password)))
		}
	}
	return cluster, nil
}

// ordinal returns the number at the end of a name, or -1.
func ordinal(name string) int {
	number, err := strconv.Atoi(name[strings.LastIndex(name, "-")+1:])
	if err != nil {
		return -1
	}
	return number
}
