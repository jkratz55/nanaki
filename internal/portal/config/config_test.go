package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

// complete returns a configuration with everything that has no default.
func complete() Config {
	c := Default()
	c.HTTP.PublicURL = "https://nanaki.example.com"
	c.DB.URL = secret.New("postgres://nanaki@db/nanaki")
	c.Auth.OIDC.IssuerURL = "https://keycloak.example.com/realms/platform"
	c.Auth.OIDC.ClientSecret = secret.New("s3cr3t")
	c.GitOps.Bitbucket.BaseURL = "https://bitbucket.example.com"
	c.GitOps.Bitbucket.ProjectKey = "PLAT"
	c.GitOps.Bitbucket.RepositorySlug = "fleet"
	c.GitOps.Bitbucket.Username = "svc-nanaki"
	c.GitOps.Bitbucket.Token = secret.New("t0ken")
	c.GitOps.Author.Email = "svc-nanaki@example.com"
	return c
}

func TestLoad_OverlaysFileAndEnvironment(t *testing.T) {
	directory := t.TempDir()
	secretFile := filepath.Join(directory, "client-secret")
	require.NoError(t, os.WriteFile(secretFile, []byte("s3cr3t\n"), 0o600))
	file := filepath.Join(directory, "portal.yaml")
	require.NoError(t, os.WriteFile(file, []byte(`
http: {publicUrl: https://nanaki.example.com}
auth:
  oidc: {issuerUrl: https://keycloak.example.com/realms/platform, clientSecretFile: `+secretFile+`}
retention: {audit: 24h}
`), 0o600))

	config, err := Load(file, []string{"NANAKI_DB__URL=postgres://db/nanaki", "NANAKI_DB__MAXCONNS=12"})

	require.NoError(t, err)
	assert.Equal(t, "https://nanaki.example.com", config.HTTP.PublicURL)
	assert.Equal(t, "s3cr3t", config.Auth.OIDC.ClientSecret.Reveal())
	assert.Equal(t, "postgres://db/nanaki", config.DB.URL.Reveal())
	assert.EqualValues(t, 12, config.DB.MaxConns)
	assert.Equal(t, 24*time.Hour, config.Retention.Audit)
	assert.Equal(t, "nanaki-portal", config.Auth.OIDC.ClientID, "defaults remain")
}

func TestLoad_AcceptsTheDevelopmentConfiguration(t *testing.T) {
	config, err := Load("../../../deploy/dev/portal.yaml", nil)

	require.NoError(t, err)
	assert.NoError(t, config.Validate())
}

func TestDefault_LacksOnlyWhatDiffersBetweenInstallations(t *testing.T) {
	err := Default().Validate()

	require.Error(t, err)
	for _, key := range []string{
		"http.publicUrl", "db.url", "auth.oidc.issuerUrl", "auth.oidc.clientSecret", "gitops.bitbucket.baseUrl",
		"gitops.bitbucket.projectKey", "gitops.bitbucket.repositorySlug", "gitops.bitbucket.username",
		"gitops.bitbucket.token", "gitops.author.email",
	} {
		assert.ErrorContains(t, err, key)
	}
	assert.NoError(t, complete().Validate())
}

func TestConfig_Validate_RefusesWrongValues(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Config)
		want   string
	}{
		{"plain HTTP to the identity provider", func(c *Config) { c.Auth.OIDC.IssuerURL = "http://keycloak" }, "auth.oidc.issuerUrl must start with https://"},
		{"not a URL", func(c *Config) { c.GitOps.Bitbucket.BaseURL = "bitbucket.example.com" }, "gitops.bitbucket.baseUrl must be a URL"},
		{"public URL with a slash", func(c *Config) { c.HTTP.PublicURL += "/" }, "http.publicUrl must have no path"},
		{"proxy that is no range", func(c *Config) { c.HTTP.TrustedProxyCIDRs = []string{"10.0.0.1"} }, "http.trustedProxyCidrs"},
		{"certificate without key", func(c *Config) { c.GRPC.TLS.CertFile = "tls.crt" }, "must be set together"},
		{"pool that can block itself", func(c *Config) { c.DB.MaxConns = 4 }, "db.maxConns must be at least 10"},
		{"no openid scope", func(c *Config) { c.Auth.OIDC.Scopes = []string{"email"} }, "auth.oidc.scopes must contain openid"},
		{"insecure cookie", func(c *Config) { c.Auth.Session.SecureCookie = false }, "auth.session.secureCookie"},
		{"administrator without address", func(c *Config) { c.Auth.BootstrapAdmins = []string{"admin"} }, "auth.bootstrapAdmins must be an e-mail"},
		{"local provider", func(c *Config) { c.GitOps.Provider = GitProviderLocal }, "needs devMode"},
		{"unknown provider", func(c *Config) { c.GitOps.Provider = "github" }, "gitops.provider must be bitbucket-datacenter"},
		{"unknown Git sign-in", func(c *Config) { c.GitOps.Bitbucket.GitAuth = "ssh" }, "gitops.bitbucket.gitAuth"},
		{"impatient disconnect", func(c *Config) { c.Agents.DisconnectAfter = c.Agents.HeartbeatInterval }, "agents.disconnectAfter"},
		{"no retention", func(c *Config) { c.Retention.Operations = 0 }, "retention.operations must be positive"},
		{"negative limit", func(c *Config) { c.Dragonfly.LicenseVCPULimit = -1 }, "dragonfly.licenseVcpuLimit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := complete()
			tt.change(&config)
			assert.ErrorContains(t, config.Validate(), tt.want)
		})
	}
}

func TestDBConfig_Validate_NeedsNothingElse(t *testing.T) {
	c := Default()
	assert.ErrorContains(t, c.DB.Validate(), "db.url")
	c.DB.URL = secret.New("postgres://db/nanaki")
	assert.NoError(t, c.DB.Validate())
}

func TestConfig_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, Config{
		DB: DBConfig{URL: secret.New("hunter2")}, Auth: AuthConfig{OIDC: OIDCConfig{ClientSecret: secret.New("hunter2")}},
		GitOps: GitOpsConfig{Bitbucket: BitbucketConfig{Token: secret.New("hunter2"), WebhookSecret: secret.New("hunter2")}},
	}, "hunter2")
}
