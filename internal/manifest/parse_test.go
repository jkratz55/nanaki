package manifest

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/naming"
)

func TestParse_RecoversWhatWasRendered(t *testing.T) {
	inputs := goldenInputs()
	awkward := full(instancespec.EngineRedis)
	// What JSON, HTML and YAML each treat specially, and enough of it to be wrapped.
	awkward.spec.Config["notify-keyspace-events"] = `<a href="x">&  'é' #: {{ }} ` + strings.Repeat(" - |>\t", 20)
	awkward.meta.RequestedBy = "o'neil+nanaki@example.com"
	inputs["awkward"] = awkward
	for name, in := range inputs {
		t.Run(name, func(t *testing.T) {
			data := mustRender(t, in)
			got, err := Parse(data)
			require.NoError(t, err)
			require.NoError(t, got.SpecError)
			assert.Equal(t, in.spec, *got.Spec)
			assert.Equal(t, in.meta, got.Meta())
			assert.Equal(t, in.spec.Engine, got.Engine)
			assert.Equal(t, in.spec.Name, got.Name)
			assert.Equal(t, in.namespace(), got.Namespace)
			assert.Equal(t, map[string]string{
				naming.LabelInstance: in.spec.Name, naming.LabelEngine: string(in.spec.Engine), naming.LabelTeam: "payments",
				naming.LabelCostCenter: "CC-4411", naming.LabelEnvironment: "dev",
			}, got.Labels)
			assert.True(t, IsCanonical(data, *got.Spec, in.env, in.version, got.Meta()))
		})
	}
}

func TestParse_ReadsFilesPeopleWrote(t *testing.T) {
	t.Run("without anything of Nanaki's", func(t *testing.T) {
		got, err := Parse([]byte("---\n# mine\n---\napiVersion: v1\nkind: ConfigMap\n--- \n" +
			"apiVersion: dragonflydb.io/v1beta1\nkind: Dragonfly\nmetadata: {name: sessions}\n---\n"))
		require.NoError(t, err)
		assert.Equal(t, instancespec.EngineDragonfly, got.Engine)
		assert.Equal(t, "sessions", got.Name)
		assert.Nil(t, got.Spec)
		assert.ErrorContains(t, got.SpecError, "spec is missing")
		assert.Empty(t, got.Labels)
		assert.Equal(t, RenderMeta{}, got.Meta())
	})
	t.Run("on Windows, in another order", func(t *testing.T) {
		in := full(instancespec.EngineDragonfly)
		documents := strings.Split(string(mustRender(t, in)), "\n---\n")
		documents[0], documents[3] = documents[3], documents[0]
		data := strings.ReplaceAll(strings.Join(documents, "\n---\n"), "\n", "\r\n")
		got, err := Parse([]byte(data))
		require.NoError(t, err)
		require.NoError(t, got.SpecError)
		assert.Equal(t, in.spec, *got.Spec)
	})
}

func TestParse_RefusesFilesWithoutOneInstance(t *testing.T) {
	redis, dragonfly := mustRender(t, minimal(instancespec.EngineRedis)), mustRender(t, minimal(instancespec.EngineDragonfly))
	tests := map[string]struct{ data, want string }{
		"empty":            {"", "neither a RedisInstance nor a Dragonfly"},
		"not YAML":         {"a: b: c", "read manifest"},
		"a list":           {"- a", "read manifest"},
		"other kinds only": {"apiVersion: v1\nkind: Secret\nmetadata: {name: a}", "neither"},
		"another group":    {"apiVersion: example.com/v1\nkind: Dragonfly\nmetadata: {name: a}", "neither"},
		"bad version":      {"apiVersion: a/b/c\nkind: Dragonfly\nmetadata: {name: a}", "neither"},
		"two instances":    {string(redis) + "---\n" + string(dragonfly), `two instances, "orders-cache" and "session-store"`},
		"no name":          {"apiVersion: dragonflydb.io/v1alpha1\nkind: Dragonfly", "has no name"},
		"half a file":      {string(redis[:bytes.LastIndex(redis, []byte("spec:"))]) + "spec: {", "read manifest"},
		"labels of a list": {"apiVersion: dragonflydb.io/v1alpha1\nkind: Dragonfly\nmetadata: {name: a, labels: [b]}", "read manifest"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tt.data))
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestParse_ReportsAnUnusableSpec(t *testing.T) {
	data := string(mustRender(t, minimal(instancespec.EngineRedis)))
	tests := map[string]struct{ old, new, want string }{
		"not JSON":        {`'{"specVersion"`, `'{specVersion"`, "invalid character"},
		"misspelled key":  {`"replicas":3`, `"replica":3`, `unknown field "replica"`},
		"wrong type":      {`"replicas":3`, `"replicas":"3"`, "cannot unmarshal"},
		"two specs":       {`"managed-csi-premium"}}'`, `"managed-csi-premium"}}{}'`, "something after the spec"},
		"another name":    {`"name":"orders-cache"`, `"name":"orders"`, `instance "orders", but the resource is the redis instance "orders-cache"`},
		"renamed":         {"\n  name: orders-cache", "\n  name: carts", `but the resource is the redis instance "carts"`},
		"another engine":  {`"engine":"redis"`, `"engine":"dragonfly"`, "is about the dragonfly instance"},
		"annotation gone": {naming.AnnotationSpec + ":", "example.com/spec:", "is missing"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, 1, strings.Count(data, tt.old))
			got, err := Parse([]byte(strings.Replace(data, tt.old, tt.new, 1)))
			require.NoError(t, err)
			assert.Nil(t, got.Spec)
			assert.ErrorContains(t, got.SpecError, tt.want)
			assert.NotEmpty(t, got.InstanceID, "the rest can still be used")
		})
	}
}
