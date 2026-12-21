package configload

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/secret"
)

// testConfig has one field of every shape the real configurations use.
type testConfig struct {
	PublicURL string            `koanf:"publicUrl"`
	MaxConns  int               `koanf:"maxConns"`
	Debug     bool              `koanf:"debug"`
	Factor    float64           `koanf:"factor"`
	Timeout   time.Duration     `koanf:"timeout"`
	Scopes    []string          `koanf:"scopes"`
	Selector  map[string]string `koanf:"selector"`
	Limit     *int              `koanf:"limit"`
	Auth      testAuth          `koanf:"auth"`
	Resources foreignResources  `koanf:"resources"`
}

type testAuth struct {
	ClientID     string       `koanf:"clientId"`
	ClientSecret secret.Value `koanf:"clientSecret"`
}

// foreignResources stands in for a Kubernetes API type: JSON tags, no koanf tags.
type foreignResources struct {
	Requests map[string]string `json:"requests,omitempty"`
	Limits   map[string]string `json:"limits,omitempty"`
}

func testDefaults() testConfig {
	return testConfig{
		PublicURL: "https://default.example.com",
		MaxConns:  20,
		Factor:    2,
		Timeout:   30 * time.Second,
		Scopes:    []string{"openid", "profile", "email"},
		Auth:      testAuth{ClientID: "nanaki-portal"},
	}
}

func TestLoad_WithoutSourcesReturnsDefaults(t *testing.T) {
	got, err := Load(testDefaults(), Options{})

	require.NoError(t, err)
	assert.Equal(t, testDefaults(), got)
}

func TestLoad_FileOverridesDefaults(t *testing.T) {
	path := writeFile(t, "config.yaml", `
publicUrl: https://nanaki.example.com
debug: true
factor: 2.5
timeout: 1m30s
scopes: [openid]
selector: {kubernetes.io/os: linux}
limit: 7
auth:
  clientSecret: from-file
resources:
  requests: {cpu: 500m}
`)

	got, err := Load(testDefaults(), Options{File: path})

	require.NoError(t, err)
	assert.Equal(t, "https://nanaki.example.com", got.PublicURL)
	assert.Equal(t, 20, got.MaxConns, "keys the file omits keep their defaults")
	assert.True(t, got.Debug)
	assert.InDelta(t, 2.5, got.Factor, 0)
	assert.Equal(t, 90*time.Second, got.Timeout)
	assert.Equal(t, []string{"openid"}, got.Scopes, "a list replaces the default list")
	assert.Equal(t, map[string]string{"kubernetes.io/os": "linux"}, got.Selector, "dots in map keys are not path separators")
	require.NotNil(t, got.Limit)
	assert.Equal(t, 7, *got.Limit)
	assert.Equal(t, "nanaki-portal", got.Auth.ClientID, "a partly set section keeps its other defaults")
	assert.Equal(t, "from-file", got.Auth.ClientSecret.Reveal())
	assert.Equal(t, map[string]string{"cpu": "500m"}, got.Resources.Requests)
}

func TestLoad_EnvironmentOverridesFile(t *testing.T) {
	path := writeFile(t, "config.yaml", "maxConns: 30\npublicUrl: https://file.example.com\n")

	got, err := Load(testDefaults(), Options{File: path, Environ: []string{
		"NANAKI_MAXCONNS=40",
		"NANAKI_AUTH__CLIENTID=from-environment",
	}})

	require.NoError(t, err)
	assert.Equal(t, 40, got.MaxConns)
	assert.Equal(t, "from-environment", got.Auth.ClientID)
	assert.Equal(t, "https://file.example.com", got.PublicURL)
}

func TestLoad_EmptyListReplacesDefaultList(t *testing.T) {
	path := writeFile(t, "config.yaml", "scopes: []\n")

	got, err := Load(testDefaults(), Options{File: path})

	require.NoError(t, err)
	assert.Empty(t, got.Scopes)
}

func TestLoad_EmptyFileAndEmptySectionKeepDefaults(t *testing.T) {
	for name, content := range map[string]string{
		"empty file":    "",
		"only comments": "# nothing configured yet\n",
		"empty section": "auth:\n",
		"null value":    "maxConns: null\nscopes: null\n",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Load(testDefaults(), Options{File: writeFile(t, "config.yaml", content)})

			require.NoError(t, err)
			assert.Equal(t, testDefaults(), got)
		})
	}
}

func TestLoad_ReplacesListsAndMapsWithoutTouchingTheDefaults(t *testing.T) {
	build := func() testConfig {
		defaults := testDefaults()
		defaults.Selector = map[string]string{"pool": "default"}
		return defaults
	}
	defaults := build()

	got, err := Load(defaults, Options{File: writeFile(t, "config.yaml", "scopes: [changed]\nselector: {zone: a}\n")})

	require.NoError(t, err)
	assert.Equal(t, []string{"changed"}, got.Scopes)
	assert.Equal(t, map[string]string{"zone": "a"}, got.Selector, "a map replaces the default map")
	assert.Equal(t, build(), defaults, "the caller's defaults share no memory with the result")
}

func TestWithoutNulls_DropsThemAtEveryDepth(t *testing.T) {
	got := withoutNulls(map[string]any{
		"kept":    "",
		"dropped": nil,
		"nested":  map[string]any{"kept": 0, "dropped": nil},
	})

	assert.Equal(t, map[string]any{"kept": "", "nested": map[string]any{"kept": 0}}, got)
}

func TestLoad_ReadsSecretFromFile(t *testing.T) {
	secretPath := writeFile(t, "client-secret", "  s3cr3t\n")
	configPath := writeFile(t, "config.yaml", "auth: {clientSecretFile: "+secretPath+"}\n")

	t.Run("named in the configuration file", func(t *testing.T) {
		got, err := Load(testDefaults(), Options{File: configPath})
		require.NoError(t, err)
		assert.Equal(t, "s3cr3t", got.Auth.ClientSecret.Reveal(), "surrounding whitespace is removed")
	})
	t.Run("named in the environment", func(t *testing.T) {
		got, err := Load(testDefaults(), Options{Environ: []string{"NANAKI_AUTH__CLIENTSECRETFILE=" + secretPath}})
		require.NoError(t, err)
		assert.Equal(t, "s3cr3t", got.Auth.ClientSecret.Reveal())
	})
	t.Run("an empty path means unset", func(t *testing.T) {
		got, err := Load(testDefaults(), Options{File: writeFile(t, "c.yaml", "auth: {clientSecret: inline, clientSecretFile: ''}\n")})
		require.NoError(t, err)
		assert.Equal(t, "inline", got.Auth.ClientSecret.Reveal())
	})
}

func TestLoad_Errors(t *testing.T) {
	secretPath := writeFile(t, "client-secret", "s3cr3t")
	tests := []struct {
		name    string
		yaml    string
		environ []string
		want    string
	}{
		{name: "unknown key", yaml: "publicUri: x\n", want: "publicUri"},
		{name: "unknown nested key", yaml: "auth: {clientSecretPath: x}\n", want: "clientSecretPath"},
		{name: "key with the wrong case", yaml: "publicURL: x\n", want: "publicURL"},
		{name: "unknown key in a foreign type", yaml: "resources: {request: {cpu: 1}}\n", want: `unknown field "request"`},
		{name: "wrong type", yaml: "maxConns: many\n", want: "maxConns"},
		{name: "duration without a unit", yaml: "timeout: 30\n", want: "want a duration with a unit"},
		{name: "malformed duration", yaml: "timeout: soon\n", want: `"soon" is not a duration`},
		{name: "malformed YAML", yaml: "auth: [\n", want: "read configuration file"},
		{
			name: "secret given twice in the file",
			yaml: "auth: {clientSecret: inline, clientSecretFile: " + secretPath + "}\n",
			want: "auth.clientSecret and auth.clientSecretFile are both set",
		},
		{
			name:    "secret given twice across sources",
			yaml:    "auth: {clientSecret: inline}\n",
			environ: []string{"NANAKI_AUTH__CLIENTSECRETFILE=" + secretPath},
			want:    "are both set",
		},
		{name: "secret file missing", yaml: "auth: {clientSecretFile: /does/not/exist}\n", want: "auth.clientSecretFile"},
		{name: "unknown variable", environ: []string{"NANAKI_AUTH__CLIENT_ID=x"}, want: "NANAKI_AUTH__CLIENT_ID does not match any setting"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(testDefaults(), Options{File: writeFile(t, "config.yaml", tt.yaml), Environ: tt.environ})
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestLoad_MissingFile(t *testing.T) {
	_, err := Load(testDefaults(), Options{File: filepath.Join(t.TempDir(), "absent.yaml")})

	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestLoad_ErrorsDoNotRevealSecrets(t *testing.T) {
	// An unquoted number is the usual way to get a secret's type wrong.
	path := writeFile(t, "config.yaml", "auth: {clientSecret: 8675309}\n")

	_, err := Load(testDefaults(), Options{File: path})

	require.ErrorContains(t, err, "put quotes around it")
	assert.NotContains(t, err.Error(), "8675309")
}

func TestLoad_RejectsUnusableStructs(t *testing.T) {
	_, err := Load("not a struct", Options{})
	require.ErrorContains(t, err, "want a struct")
}

// writeFile creates a file in the test's temporary directory and returns its path.
func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}
