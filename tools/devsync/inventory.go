package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/controller/apply"
)

// entry identifies an object that devsync has applied.
type entry struct {
	apply.Reference
	Namespace string
}

func entryOf(object *unstructured.Unstructured) entry {
	return entry{Reference: apply.ReferenceTo(object), Namespace: object.GetNamespace()}
}

// inventory remembers in a ConfigMap what devsync has applied, so that it knows what to
// delete once that disappears from the repository.
type inventory struct {
	kube client.Client
}

const inventoryKey = "objects.json"

func newInventoryMap() *corev1.ConfigMap {
	return &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "devsync-inventory", Namespace: "nanaki-system"}}
}

func (i inventory) load(ctx context.Context) ([]entry, error) {
	stored := newInventoryMap()
	if err := i.kube.Get(ctx, client.ObjectKeyFromObject(stored), stored); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return nil, nil
		}
		return nil, fmt.Errorf("read the inventory: %w", err)
	}
	var entries []entry
	if err := json.Unmarshal([]byte(stored.Data[inventoryKey]), &entries); err != nil {
		return nil, fmt.Errorf("read the inventory in %s: %w", stored.Name, err)
	}
	return entries, nil
}

func (i inventory) save(ctx context.Context, entries []entry) error {
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	stored := newInventoryMap()
	content := map[string]string{inventoryKey: string(data)}
	if err := i.kube.Get(ctx, client.ObjectKeyFromObject(stored), stored); err == nil {
		stored.Data = content
		err = i.kube.Update(ctx, stored)
		return wrapSave(err)
	} else if client.IgnoreNotFound(err) != nil {
		return wrapSave(err)
	}
	stored.Data = content
	return wrapSave(i.kube.Create(ctx, stored))
}

func wrapSave(err error) error {
	if err != nil {
		return fmt.Errorf("write the inventory: %w", err)
	}
	return nil
}

// union returns the entries of both lists, sorted.
func union(a, b []entry) []entry {
	all := slices.Concat(a, b)
	slices.SortFunc(all, func(x, y entry) int {
		return cmp.Or(cmp.Compare(x.Namespace, y.Namespace), cmp.Compare(x.Group, y.Group), cmp.Compare(x.Kind, y.Kind), cmp.Compare(x.Name, y.Name))
	})
	return slices.Compact(all)
}
