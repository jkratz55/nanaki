package naming

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/yaml"
)

func TestValidateInstanceName_Accepts(t *testing.T) {
	for _, name := range []string{
		"abc",
		"orders-cache",
		"a1b",
		"cache2",         // a number is fine without a dash before it
		"v2-cache",       // or when it is not at the end
		"default-cache",  // only the name alone is reserved
		"server",         // reserved endings include the dash
		"redis-frontend", // and only matter at the end
		strings.Repeat("a", maxInstanceNameLength),
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, ValidateInstanceName(name))
			assert.Empty(t, validation.IsDNS1123Label(name))
		})
	}
}

func TestValidateInstanceName_Rejects(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{name: "", want: "3 to 40 characters"},
		{name: "ab", want: "3 to 40 characters"},
		{name: strings.Repeat("a", maxInstanceNameLength+1), want: "3 to 40 characters"},
		{name: "Orders", want: "lower-case letters"},
		{name: "orders_cache", want: "lower-case letters"},
		{name: "orders.cache", want: "lower-case letters"},
		{name: "1orders", want: "start with a letter"},
		{name: "-orders", want: "start with a letter"},
		{name: "orders-", want: "end with a letter or digit"},
		{name: "orders\n", want: "lower-case letters"},
		{name: "orders-1", want: "a dash and a number"},
		{name: "orders-announce-0", want: "a dash and a number"},
		{name: "orders-haproxy", want: `must not end with "-haproxy"`},
		{name: "null", want: "special meaning in YAML"},
		{name: "app", want: `must not be "app"`},
		{name: "release", want: `must not be "release"`},
		{name: "default", want: `must not be "default"`},
		{name: "kubernetes", want: `must not be "kubernetes"`},
		{name: "orders-health", want: `must not end with "-health"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.ErrorContains(t, ValidateInstanceName(tt.name), tt.want)
		})
	}
}

func TestValidateInstanceName_RejectsEveryReservedSuffix(t *testing.T) {
	for _, suffix := range reservedSuffixes {
		require.Error(t, ValidateInstanceName("orders"+suffix), suffix)
	}
}

// A name that YAML does not read back as the same text breaks the chart's
// unquoted labels.
func TestValidateInstanceName_AcceptedNamesAreYAMLText(t *testing.T) {
	for _, name := range []string{"true", "false", "yes", "off", "null", "nan", "inf", "e10", "none", "nil", "tilde"} {
		var value any
		require.NoError(t, yaml.Unmarshal([]byte(name), &value))
		if _, isText := value.(string); !isText {
			assert.Error(t, ValidateInstanceName(name), name)
		}
	}
}

// All instances of an engine share a namespace. If object X of instance "a"
// could have the same name as an object of the same kind of another instance
// "a<something>", then "a<something>" must not be a valid instance name.
//
// The test derives every such "something" from the object names, so that adding
// an object with a new suffix fails here until the suffix is reserved.
func TestValidateInstanceName_PreventsCollisions(t *testing.T) {
	const a = "orders"
	// Object names per kind for one Redis instance. Dragonfly instances have
	// only objects named after the instance, in a namespace of their own.
	kinds := map[string][]string{
		"StatefulSet":         {RedisStatefulSet(a)},
		"Deployment":          {RedisProxy(a)},
		"Pod":                 {RedisPod(a, 0)},
		"Service":             {RedisHeadlessService(a), RedisAnnounceService(a, 0), RedisProxy(a)},
		"ConfigMap":           {RedisConfigMap(a), RedisHealthConfigMap(a)},
		"Secret":              {CredentialsSecret(a), CertificateSecret(a), RedisProxyCertificateSecret(a)},
		"PodDisruptionBudget": {a + "-pdb", a + "-haproxy-pdb"},
		"NetworkPolicy":       {RedisServerNetworkPolicy(a), RedisProxyNetworkPolicy(a)},
		"ServiceAccount":      {a, a + "-haproxy"},
		"Certificate":         {Certificate(a)},
		"InstanceCredential":  {a},
	}
	checked := 0
	for kind, names := range kinds {
		for _, name := range names {
			for _, pattern := range names {
				suffix := strings.TrimPrefix(pattern, a)
				other, collides := strings.CutSuffix(name, suffix)
				if !collides || other == a {
					continue
				}
				checked++
				assert.Error(t, ValidateInstanceName(other),
					"instances %q and %q would both own %s %q", a, other, kind, name)
			}
		}
	}
	assert.Positive(t, checked, "the test found no potential collisions, so it is not testing anything")
}

// Kubernetes copies names into labels, which are limited to 63 characters.
func TestValidateInstanceName_LongestNameFitsEverywhere(t *testing.T) {
	longest := strings.Repeat("a", maxInstanceNameLength)

	for _, name := range []string{
		RedisDataVolumeClaim(longest, 6),
		RedisAnnounceService(longest, 6),
		RedisHealthConfigMap(longest),
		RedisStatefulSet(longest) + "-7c9d8b6f5d", // the controller-revision-hash label
	} {
		assert.Empty(t, validation.IsDNS1123Label(name), name)
	}
}
