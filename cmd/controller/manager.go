package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"go.uber.org/zap"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/selection"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/discovery"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/controller/chart"
	"github.com/jkratz55/nanaki/internal/controller/config"
	"github.com/jkratz55/nanaki/internal/controller/credential"
	"github.com/jkratz55/nanaki/internal/controller/keyvault"
	"github.com/jkratz55/nanaki/internal/controller/redisinstance"
	"github.com/jkratz55/nanaki/internal/controller/tlssecret"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
)

const (
	// name is that of the leader election lease and the source of events.
	name                    = "nanaki-controller"
	resyncInterval          = 10 * time.Minute
	capabilityCheckInterval = 5 * time.Minute
)

// newManager wires the reconcilers into a controller-runtime manager.
func newManager(options options, controllerConfig config.ControllerConfig, level http.Handler, logger *zap.Logger) (ctrl.Manager, error) {
	restConfig, err := ctrl.GetConfig()
	if err != nil {
		return nil, fmt.Errorf("find the Kubernetes API: %w", err)
	}
	discoveryClient, err := discovery.NewDiscoveryClientForConfig(restConfig)
	if err != nil {
		return nil, err
	}
	capabilities, err := chart.DiscoverCapabilities(discoveryClient)
	if err != nil {
		return nil, err
	}
	logger.Info("discovered the cluster", zap.Any("capabilities", capabilities))
	embedded, err := chart.Load()
	if err != nil {
		return nil, err
	}

	manager, err := ctrl.NewManager(restConfig, ctrl.Options{
		Scheme:                        newScheme(),
		Cache:                         cacheOptions(controllerConfig.WatchNamespaces, capabilities),
		Metrics:                       server.Options{BindAddress: options.metricsAddress, ExtraHandlers: map[string]http.Handler{"/loglevel": level}},
		HealthProbeBindAddress:        options.probeAddress,
		LeaderElection:                options.leaderElection,
		LeaderElectionID:              name,
		LeaderElectionNamespace:       options.namespace,
		LeaderElectionReleaseOnCancel: true, // Nothing runs after the manager has stopped.
	})
	if err != nil {
		return nil, err
	}
	if err := addReconcilers(manager, embedded, options, controllerConfig, capabilities, logger); err != nil {
		return nil, err
	}
	discover := func() (chart.Capabilities, error) { return chart.DiscoverCapabilities(discoveryClient) }
	if err := manager.Add(foreignapi.NewCapabilityMonitor(discover, capabilities, capabilityCheckInterval, logger)); err != nil {
		return nil, err
	}
	if err := manager.AddHealthzCheck("ping", healthz.Ping); err != nil {
		return nil, err
	}
	return manager, manager.AddReadyzCheck("caches", cachesSynced(manager.GetCache()))
}

// cachesSynced is ready when the Controller knows the state of the cluster. A replica that
// is not the leader has nothing to know yet.
func cachesSynced(informers cache.Informers) healthz.Checker {
	return func(request *http.Request) error {
		ctx, cancel := context.WithTimeout(request.Context(), time.Second)
		defer cancel()
		if !informers.WaitForCacheSync(ctx) {
			return errors.New("the caches are not filled yet")
		}
		return nil
	}
}

func addReconcilers(
	manager ctrl.Manager, embedded *chart.Chart, options options, controllerConfig config.ControllerConfig,
	capabilities chart.Capabilities, logger *zap.Logger,
) error {
	recorder := manager.GetEventRecorder(name)
	instances := redisinstance.NewReconciler(redisinstance.Dependencies{
		Client: manager.GetClient(), Live: manager.GetAPIReader(), Builder: chart.NewBuilder(embedded, options.namespace), Config: controllerConfig,
		Capabilities: capabilities, Recorder: recorder, Metrics: metrics.Registry, Clock: clock.System{}, Logger: logger,
	})
	if err := instances.SetupWithManager(manager); err != nil {
		return err
	}
	vaults, err := keyvault.New(keyvault.Options{
		ExtraCAFile: controllerConfig.TLS.ExtraCAFile, Timeout: controllerConfig.KeyVault.RequestTimeout,
		Metrics: metrics.Registry, Logger: logger,
	})
	if err != nil {
		return err
	}
	credentials := credential.NewReconciler(credential.Dependencies{
		Client: manager.GetClient(), Live: manager.GetAPIReader(), Store: vaults, Config: controllerConfig,
		Recorder: recorder, Metrics: metrics.Registry, Clock: clock.System{}, Logger: logger,
	})
	if err := credentials.SetupWithManager(manager); err != nil {
		return err
	}
	if !capabilities.Certificates {
		return nil
	}
	return tlssecret.NewJanitor(manager.GetClient(), manager.GetAPIReader(), clock.System{}, logger).SetupWithManager(manager)
}

func newScheme() *runtime.Scheme {
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(v1alpha1.AddToScheme(scheme))
	return scheme
}

// cacheOptions keeps other people's objects out of memory. That matters most for
// Secrets, which the Controller has no business holding.
func cacheOptions(namespaces []string, capabilities chart.Capabilities) cache.Options {
	managed := cache.ByObject{Label: labels.SelectorFromSet(labels.Set{naming.LabelManagedBy: naming.ManagedByNanaki})}
	belongsToInstance, err := labels.NewRequirement(naming.LabelInstance, selection.Exists, nil)
	utilruntime.Must(err)
	options := cache.Options{
		SyncPeriod: new(resyncInterval),
		ByObject: map[client.Object]cache.ByObject{
			&corev1.Secret{}:                managed,
			&corev1.ConfigMap{}:             managed,
			&corev1.Service{}:               managed,
			&corev1.ServiceAccount{}:        managed,
			&appsv1.StatefulSet{}:           managed,
			&appsv1.Deployment{}:            managed,
			&policyv1.PodDisruptionBudget{}: managed,
			&networkingv1.NetworkPolicy{}:   managed,
			// Pods get their labels from the chart, which does not know managed-by.
			&corev1.Pod{}: {Label: labels.NewSelector().Add(*belongsToInstance)},
		},
	}
	if capabilities.Certificates { // An unknown kind would be an error.
		options.ByObject[foreignapi.NewCertificate()] = managed
	}
	if len(namespaces) > 0 {
		options.DefaultNamespaces = map[string]cache.Config{}
		for _, namespace := range namespaces {
			options.DefaultNamespaces[namespace] = cache.Config{}
		}
	}
	return options
}
