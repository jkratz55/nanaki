package inventory

import (
	"context"
	"errors"
	"fmt"
	"sync"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/client-go/rest"
	toolscache "k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/agent/config"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

// Labels that the redis-ha chart and the Dragonfly operator give to pods.
const (
	labelApp     = "app"
	labelRelease = "release"
	labelAppName = "app.kubernetes.io/name"

	appNameDragonfly = "dragonfly"
	proxyAppSuffix   = "-haproxy"
)

// clusterCache holds copies of the objects that make up instances and hears of changes
// to them. Secrets and ConfigMaps are not among them.
type clusterCache struct {
	main cache.Cache
	// pods are caches for different kinds of pods. A cache has one selector for each
	// type of object, and a selector cannot say "or". No pod is in two of them.
	pods         []cache.Cache
	capabilities Capabilities
	discovery    config.DiscoveryConfig
	changed      func() // called for every change; must not block
}

func newClusterCache(
	restConfig *rest.Config, settings config.Config, capabilities Capabilities, changed func(),
) (*clusterCache, error) {
	c := &clusterCache{capabilities: capabilities, discovery: settings.Discovery, changed: changed}
	options := cache.Options{
		Scheme: NewScheme(), DefaultTransform: cache.TransformStripManagedFields(), ReaderFailOnMissingInformer: true,
	}
	if len(settings.WatchNamespaces) > 0 {
		options.DefaultNamespaces = map[string]cache.Config{}
		for _, namespace := range settings.WatchNamespaces {
			options.DefaultNamespaces[namespace] = cache.Config{}
		}
	}
	var err error
	if c.main, err = cache.New(restConfig, options); err != nil {
		return nil, err
	}
	for _, selector := range podSelectors(c.discovery, capabilities) {
		options.DefaultLabelSelector = selector
		pods, err := cache.New(restConfig, options)
		if err != nil {
			return nil, err
		}
		c.pods = append(c.pods, pods)
	}
	return c, nil
}

// podSelectors returns the selectors of the pods to watch.
func podSelectors(discovery config.DiscoveryConfig, capabilities Capabilities) []labels.Selector {
	selector := func(requirements ...labels.Requirement) labels.Selector {
		return labels.NewSelector().Add(requirements...)
	}
	selectors := []labels.Selector{selector(requirement(naming.LabelInstance, selection.Exists))}
	isOther := requirement(naming.LabelInstance, selection.DoesNotExist)
	if discovery.RedisHA.Enabled {
		var apps []string
		for _, app := range discovery.RedisHA.AppLabelValues {
			apps = append(apps, app, app+proxyAppSuffix)
		}
		selectors = append(selectors, selector(isOther, requirement(labelApp, selection.In, apps...)))
	}
	if discovery.Dragonfly && capabilities.Dragonflies {
		selectors = append(selectors, selector(isOther, requirement(labelAppName, selection.Equals, appNameDragonfly)))
	}
	return selectors
}

// requirement panics if it makes no sense. The values from the configuration have been
// checked.
func requirement(key string, operator selection.Operator, values ...string) labels.Requirement {
	r, err := labels.NewRequirement(key, operator, values)
	if err != nil {
		panic(err)
	}
	return *r
}

// run keeps the copies up to date until the context is over.
func (c *clusterCache) run(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	caches := append([]cache.Cache{c.main}, c.pods...)
	results := make([]error, len(caches))
	var group sync.WaitGroup
	for i, one := range caches {
		group.Go(func() {
			results[i] = one.Start(ctx)
			stop() // One alone is of no use.
		})
	}
	group.Wait()
	return errors.Join(results...)
}

// subscribe starts to watch. It returns once all objects have been read, which takes as
// long as the API server does not answer. run must be running.
func (c *clusterCache) subscribe(ctx context.Context) error {
	for _, object := range c.kinds() {
		if err := c.watch(ctx, c.main, object); err != nil {
			return err
		}
	}
	for _, pods := range c.pods {
		if err := c.watch(ctx, pods, &corev1.Pod{}); err != nil {
			return err
		}
	}
	return nil
}

// kinds returns an object of each kind that the main cache watches.
func (c *clusterCache) kinds() []client.Object {
	kinds := []client.Object{&appsv1.StatefulSet{}, &corev1.Service{}}
	if c.capabilities.RedisInstances {
		kinds = append(kinds, &v1alpha1.RedisInstance{}, &v1alpha1.InstanceCredential{})
	}
	if c.watchesDragonflies() {
		dragonfly := &unstructured.Unstructured{}
		dragonfly.SetGroupVersionKind(foreignapi.DragonflyGVK)
		kinds = append(kinds, dragonfly)
	}
	if c.capabilities.Certificates {
		kinds = append(kinds, foreignapi.NewCertificate())
	}
	return kinds
}

func (c *clusterCache) watchesDragonflies() bool {
	return c.discovery.Dragonfly && c.capabilities.Dragonflies
}

func (c *clusterCache) watch(ctx context.Context, from cache.Cache, object client.Object) error {
	informer, err := from.GetInformer(ctx, object)
	if err != nil {
		return fmt.Errorf("watch %T: %w", object, err)
	}
	_, err = informer.AddEventHandler(toolscache.ResourceEventHandlerFuncs{
		AddFunc:    func(any) { c.changed() },
		UpdateFunc: func(any, any) { c.changed() },
		DeleteFunc: func(any) { c.changed() },
	})
	return err
}

// read returns the present copies.
func (c *clusterCache) read(ctx context.Context) (*objects, error) {
	found := newObjects()
	return found, errors.Join(
		c.readWorkloads(ctx, found), c.readRedisInstances(ctx, found), c.readDragonflies(ctx, found), c.readCertificates(ctx, found),
	)
}

// shared avoids copying every object for every look at them.
const shared = client.UnsafeDisableDeepCopy

func (c *clusterCache) readWorkloads(ctx context.Context, into *objects) error {
	statefulSets, services := &appsv1.StatefulSetList{}, &corev1.ServiceList{}
	if err := errors.Join(c.main.List(ctx, statefulSets, shared), c.main.List(ctx, services, shared)); err != nil {
		return err
	}
	for i := range statefulSets.Items {
		into.statefulSets[client.ObjectKeyFromObject(&statefulSets.Items[i])] = &statefulSets.Items[i]
	}
	for i := range services.Items {
		into.services[client.ObjectKeyFromObject(&services.Items[i])] = &services.Items[i]
	}
	for _, from := range c.pods {
		pods := &corev1.PodList{}
		if err := from.List(ctx, pods, shared); err != nil {
			return err
		}
		for i := range pods.Items {
			pod := &pods.Items[i]
			into.pods[pod.Namespace] = append(into.pods[pod.Namespace], pod)
		}
	}
	return nil
}

func (c *clusterCache) readRedisInstances(ctx context.Context, into *objects) error {
	if !c.capabilities.RedisInstances {
		return nil
	}
	instances, credentials := &v1alpha1.RedisInstanceList{}, &v1alpha1.InstanceCredentialList{}
	if err := errors.Join(c.main.List(ctx, instances, shared), c.main.List(ctx, credentials, shared)); err != nil {
		return err
	}
	into.redisInstances = instances.Items
	for i := range credentials.Items {
		into.credentials[client.ObjectKeyFromObject(&credentials.Items[i])] = &credentials.Items[i]
	}
	return nil
}

func (c *clusterCache) readDragonflies(ctx context.Context, into *objects) error {
	if !c.watchesDragonflies() {
		return nil
	}
	list, err := c.list(ctx, foreignapi.DragonflyGVK)
	if err != nil {
		return err
	}
	for i := range list {
		dragonfly, err := foreignapi.FromUnstructured[foreignapi.Dragonfly](&list[i])
		if err != nil {
			into.unreadable[client.ObjectKeyFromObject(&list[i])] = err
			continue
		}
		into.dragonflies = append(into.dragonflies, dragonfly)
	}
	return nil
}

func (c *clusterCache) readCertificates(ctx context.Context, into *objects) error {
	if !c.capabilities.Certificates {
		return nil
	}
	list, err := c.list(ctx, foreignapi.CertificateGVK)
	if err != nil {
		return err
	}
	for i := range list {
		certificate, err := foreignapi.FromUnstructured[foreignapi.Certificate](&list[i])
		if err != nil {
			continue // The instance is then reported without its expiry date.
		}
		into.certificates[client.ObjectKey{Namespace: certificate.Namespace, Name: certificate.Spec.SecretName}] = certificate
	}
	return nil
}

func (c *clusterCache) list(ctx context.Context, kind schema.GroupVersionKind) ([]unstructured.Unstructured, error) {
	list := &unstructured.UnstructuredList{}
	list.SetGroupVersionKind(kind.GroupVersion().WithKind(kind.Kind + "List"))
	err := c.main.List(ctx, list, shared)
	return list.Items, err
}

// isOwnedBy reports whether owner is among the owners of an object.
func isOwnedBy(object, owner metav1.Object) bool {
	for _, reference := range object.GetOwnerReferences() {
		if reference.UID == owner.GetUID() {
			return true
		}
	}
	return false
}
