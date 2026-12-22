package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/internal/testutil/gittest"
	"github.com/jkratz55/nanaki/internal/testutil/kubetest"
)

const marker = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: marker, namespace: redis}\n"

func configMap(name, value string) string {
	return "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: " + name + ", namespace: redis}\ndata: {key: " + value + "}\n"
}

type fixture struct {
	*syncer
	remote *gittest.Repository
}

func newFixture(t *testing.T, files map[string]string) fixture {
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	kube := kubetest.Start(t, scheme)
	for _, name := range []string{"redis", "dragonfly", "nanaki-system"} {
		require.NoError(t, kube.Create(t.Context(), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}))
	}
	remote := gittest.NewRepository(t, files)
	return fixture{remote: remote, syncer: newSyncer(kube, fleet{repository: remote.Path, branch: "main", directory: "clusters/dev"}, zaptest.NewLogger(t))}
}

// value returns the value in a ConfigMap, or "-" if that does not exist.
func (f fixture) value(t *testing.T, name string) string {
	t.Helper()
	var stored corev1.ConfigMap
	err := f.kube.Get(t.Context(), client.ObjectKey{Namespace: "redis", Name: name}, &stored)
	if apierrors.IsNotFound(err) {
		return "-"
	}
	require.NoError(t, err)
	return stored.Data["key"]
}

func TestSyncer(t *testing.T) {
	f := newFixture(t, map[string]string{
		"clusters/dev/redis/_nanaki.yaml": marker, "clusters/dev/redis/a.yaml": configMap("a", "one"),
		"clusters/dev/redis/b.yaml": configMap("b", "one") + "---\n" + configMap("b2", "one"),
		"clusters/dev/README.md":    "no manifest", "clusters/prod/redis/c.yaml": configMap("c", "one"),
	})
	require.NoError(t, f.sync(t.Context()))
	assert.Equal(t, []string{"one", "one", "one", "-"}, []string{f.value(t, "a"), f.value(t, "b"), f.value(t, "b2"), f.value(t, "c")})

	t.Run("applies changes and deletes what is gone", func(t *testing.T) {
		f.remote.Commit("main", map[string]string{"clusters/dev/redis/a.yaml": configMap("a", "two"), "clusters/dev/redis/b.yaml": ""})
		require.NoError(t, f.sync(t.Context()))
		assert.Equal(t, []string{"two", "-", "-"}, []string{f.value(t, "a"), f.value(t, "b"), f.value(t, "b2")})
	})
	t.Run("leaves the fields of others alone", func(t *testing.T) {
		var stored corev1.ConfigMap
		require.NoError(t, f.kube.Get(t.Context(), client.ObjectKey{Namespace: "redis", Name: "a"}, &stored))
		stored.Annotations = map[string]string{"restart-requested-at": "now"}
		stored.Data["key"] = "by hand"
		require.NoError(t, f.kube.Update(t.Context(), &stored))
		require.NoError(t, f.sync(t.Context()))
		require.NoError(t, f.kube.Get(t.Context(), client.ObjectKey{Namespace: "redis", Name: "a"}, &stored))
		assert.Equal(t, "now", stored.Annotations["restart-requested-at"])
		assert.Equal(t, "two", stored.Data["key"])
	})
	t.Run("deletes nothing while a file cannot be read", func(t *testing.T) {
		f.remote.Commit("main", map[string]string{"clusters/dev/redis/a.yaml": "", "clusters/dev/redis/bad.yaml": "a: b: c"})
		require.ErrorContains(t, f.sync(t.Context()), "redis/bad.yaml")
		assert.Equal(t, "two", f.value(t, "a"))
	})
	t.Run("applies the others and deletes nothing if one is refused", func(t *testing.T) {
		f.remote.Commit("main", map[string]string{
			"clusters/dev/redis/bad.yaml": configMap("Not_A_Name", "x"), "clusters/dev/redis/z.yaml": configMap("z", "one"),
		})
		require.ErrorContains(t, f.sync(t.Context()), "redis/bad.yaml")
		assert.Equal(t, []string{"two", "one"}, []string{f.value(t, "a"), f.value(t, "z")})
	})
	t.Run("another process knows what to delete", func(t *testing.T) {
		f.remote.Commit("main", map[string]string{"clusters/dev/redis/bad.yaml": ""})
		f.syncer = newSyncer(f.kube, f.fleet, f.logger)
		require.NoError(t, f.sync(t.Context()))
		assert.Equal(t, []string{"-", "one"}, []string{f.value(t, "a"), f.value(t, "z")})
	})
	t.Run("never deletes everything", func(t *testing.T) {
		f.remote.Commit("main", map[string]string{"clusters/dev/redis/z.yaml": "", "clusters/dev/redis/_nanaki.yaml": ""})
		require.ErrorContains(t, f.sync(t.Context()), "not deleting everything")
		assert.Equal(t, "one", f.value(t, "z"))
	})
}

func TestSyncer_Run(t *testing.T) {
	f := newFixture(t, map[string]string{"clusters/dev/redis/_nanaki.yaml": marker})
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		f.run(ctx, 10*time.Millisecond)
	}()
	becomes := func(want string) {
		t.Helper()
		require.EventuallyWithT(t, func(c *assert.CollectT) { assert.Equal(c, want, f.value(t, "a")) }, 10*time.Second, 20*time.Millisecond)
	}
	f.remote.Commit("main", map[string]string{"clusters/dev/redis/a.yaml": "a: b: c"})
	f.remote.Commit("main", map[string]string{"clusters/dev/redis/a.yaml": configMap("a", "one")})
	becomes("one")
	f.remote.Commit("main", map[string]string{"clusters/dev/redis/a.yaml": ""})
	becomes("-")
	cancel()
	<-stopped
}

func TestSyncer_DeletesNothingOfAKindThatIsGone(t *testing.T) {
	f := newFixture(t, map[string]string{"clusters/dev/redis/_nanaki.yaml": marker})
	gone := entry{Namespace: "redis"}
	gone.Group, gone.Kind, gone.Name = "dragonflydb.io", "Dragonfly", "x"
	require.NoError(t, f.inventory.save(t.Context(), []entry{gone}))
	require.NoError(t, f.sync(t.Context()))
	entries, err := f.inventory.load(t.Context())
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.True(t, strings.EqualFold("marker", entries[0].Name))
}
