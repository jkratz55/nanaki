package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.uber.org/zap"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/controller/apply"
)

const (
	fieldManager = "devsync"
	// healInterval is how often to apply the same commit again, which undoes manual changes.
	healInterval = 30 * time.Second
)

// syncer makes a cluster look like the fleet repository says.
type syncer struct {
	kube      client.Client
	applier   *apply.Applier
	inventory inventory
	fleet     fleet
	logger    *zap.Logger

	applied string // the last commit that was applied completely
}

func newSyncer(kube client.Client, fleet fleet, logger *zap.Logger) *syncer {
	return &syncer{kube: kube, applier: apply.NewApplier(kube, fieldManager), inventory: inventory{kube: kube}, fleet: fleet, logger: logger}
}

// run syncs whenever there is a new commit or the last sync has failed, and from time to
// time anyway, until the context is over.
func (s *syncer) run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var lastSync time.Time
	var lastError string
	for {
		commit, err := s.fleet.head()
		if err == nil && (commit.Hash.String() != s.applied || time.Since(lastSync) >= healInterval) {
			err = s.sync(ctx)
			lastSync = time.Now()
		}
		switch {
		case ctx.Err() != nil:
			return
		case err == nil:
			lastError = ""
		case err.Error() != lastError: // Once is enough for an error that stays.
			lastError = err.Error()
			s.logger.Error("sync failed; will keep trying", zap.Error(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// sync applies the current commit and then deletes what is no longer in it. It deletes
// nothing if anything could not be applied.
func (s *syncer) sync(ctx context.Context) error {
	commit, err := s.fleet.head()
	if err != nil {
		return err
	}
	manifests, err := s.fleet.manifests(commit)
	if err != nil {
		return err
	}
	known, err := s.inventory.load(ctx)
	if err != nil {
		return err
	}
	var wanted []entry
	for _, manifest := range manifests {
		for _, object := range manifest.objects {
			wanted = append(wanted, entryOf(object))
		}
	}
	if len(wanted) == 0 && len(known) > 0 { // As Argo CD does without allowEmpty (SPEC §10.4).
		return fmt.Errorf("%s contains no objects any more; not deleting everything", s.fleet.directory)
	}
	// First what may exist soon: if devsync stops halfway, nothing gets forgotten.
	if all := union(known, wanted); !slices.Equal(all, known) {
		if err := s.inventory.save(ctx, all); err != nil {
			return err
		}
	}
	// One bad file must not keep the others from being applied.
	var failures []error
	for _, manifest := range manifests {
		if err := s.applier.Apply(ctx, manifest.objects); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", manifest.path, err))
		}
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	if err := s.prune(ctx, union(known, nil), wanted); err != nil {
		return err
	}
	if id := commit.Hash.String(); id != s.applied {
		s.applied = id
		s.logger.Info("synced", zap.String("commit", id), zap.Int("objects", len(wanted)))
	}
	return nil
}

func (s *syncer) prune(ctx context.Context, known, wanted []entry) error {
	obsolete := slices.DeleteFunc(known, func(e entry) bool { return slices.Contains(wanted, e) })
	if len(obsolete) == 0 {
		return nil
	}
	for _, e := range obsolete {
		if err := s.delete(ctx, e); err != nil {
			return fmt.Errorf("delete %s %s: %w", e.Kind, e.Name, err)
		}
		s.logger.Info("deleted", zap.String("kind", e.Kind), zap.String("namespace", e.Namespace), zap.String("name", e.Name))
	}
	return s.inventory.save(ctx, union(wanted, nil))
}

func (s *syncer) delete(ctx context.Context, e entry) error {
	mapping, err := s.kube.RESTMapper().RESTMapping(schema.GroupKind{Group: e.Group, Kind: e.Kind})
	if meta.IsNoMatchError(err) {
		return nil // The kind was uninstalled, and its objects with it.
	}
	if err != nil {
		return err
	}
	object := &unstructured.Unstructured{}
	object.SetGroupVersionKind(mapping.GroupVersionKind)
	object.SetNamespace(e.Namespace)
	object.SetName(e.Name)
	return client.IgnoreNotFound(s.kube.Delete(ctx, object, client.PropagationPolicy(metav1.DeletePropagationBackground)))
}
