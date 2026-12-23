package config

import (
	"time"

	"github.com/jkratz55/nanaki/internal/configload"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/secret"
)

// Config is the content of the configuration file.
type Config struct {
	// DevMode allows what is only acceptable on a developer's machine: the local Git
	// provider, and plain HTTP to the outside (SPEC §19.6).
	DevMode    bool             `koanf:"devMode"`
	HTTP       HTTPConfig       `koanf:"http"`
	GRPC       GRPCConfig       `koanf:"grpc"`
	Ops        OpsConfig        `koanf:"ops"`
	DB         DBConfig         `koanf:"db"`
	Auth       AuthConfig       `koanf:"auth"`
	GitOps     GitOpsConfig     `koanf:"gitops"`
	Agents     AgentsConfig     `koanf:"agents"`
	Retention  RetentionConfig  `koanf:"retention"`
	Dragonfly  DragonflyConfig  `koanf:"dragonfly"`
	Operations OperationsConfig `koanf:"operations"`
	TLS        TLSConfig        `koanf:"tls"`
	Log        LogConfig        `koanf:"log"`
}

// HTTPConfig configures the listener for the web UI and the API.
type HTTPConfig struct {
	Address           string   `koanf:"address"`
	PublicURL         string   `koanf:"publicUrl"`         // as users see it; scheme and host only
	TrustedProxyCIDRs []string `koanf:"trustedProxyCidrs"` // peers allowed to set X-Forwarded-For
}

// GRPCConfig configures the listener for Agents.
type GRPCConfig struct {
	Address string        `koanf:"address"`
	TLS     GRPCTLSConfig `koanf:"tls"`
}

// GRPCTLSConfig names the Portal's own certificate. Without one, something in front
// of the Portal terminates TLS.
type GRPCTLSConfig struct {
	CertFile string `koanf:"certFile"`
	KeyFile  string `koanf:"keyFile"`
}

// OpsConfig configures the listener for health checks and metrics.
type OpsConfig struct {
	Address string `koanf:"address"`
}

// DBConfig configures the connection to PostgreSQL.
type DBConfig struct {
	URL         secret.Value `koanf:"url"`
	MaxConns    int32        `koanf:"maxConns"`
	AutoMigrate bool         `koanf:"autoMigrate"` // apply migrations when the Portal starts
}

// AuthConfig configures how users sign in.
type AuthConfig struct {
	OIDC            OIDCConfig    `koanf:"oidc"`
	Session         SessionConfig `koanf:"session"`
	BootstrapAdmins []string      `koanf:"bootstrapAdmins"` // e-mail addresses made platform admin at login
}

// OIDCConfig describes the identity provider.
type OIDCConfig struct {
	IssuerURL    string       `koanf:"issuerUrl"`
	ClientID     string       `koanf:"clientId"` // of the browser flow
	ClientSecret secret.Value `koanf:"clientSecret"`
	Scopes       []string     `koanf:"scopes"`
	Audience     string       `koanf:"audience"`    // required in the bearer tokens of the CLI
	CLIClientID  string       `koanf:"cliClientId"` // of the CLI's device flow
}

// SessionConfig configures browser sessions.
type SessionConfig struct {
	CookieName   string        `koanf:"cookieName"`
	AbsoluteTTL  time.Duration `koanf:"absoluteTtl"`
	IdleTTL      time.Duration `koanf:"idleTtl"`
	SecureCookie bool          `koanf:"secureCookie"`
}

// GitProvider is the kind of system that holds the fleet repository.
type GitProvider string

// Supported Git providers.
const (
	GitProviderBitbucketDataCenter GitProvider = "bitbucket-datacenter"
	GitProviderLocal               GitProvider = "local" // development only
)

// GitAuth is how Git itself, unlike the REST API, signs in to Bitbucket.
type GitAuth string

// Supported ways to sign in.
const (
	GitAuthBearer GitAuth = "bearer"
	GitAuthBasic  GitAuth = "basic"
)

// GitOpsConfig configures the fleet repository and how changes get into it.
type GitOpsConfig struct {
	Provider          GitProvider     `koanf:"provider"`
	Bitbucket         BitbucketConfig `koanf:"bitbucket"`
	Local             LocalGitConfig  `koanf:"local"`
	Branch            string          `koanf:"branch"` // empty means the default branch
	BasePath          string          `koanf:"basePath"`
	Author            AuthorConfig    `koanf:"author"`
	DefaultReviewers  []string        `koanf:"defaultReviewers"` // names with which they sign in to Bitbucket
	AllowSelfApproval bool            `koanf:"allowSelfApproval"`
	WorkDir           string          `koanf:"workDir"` // each replica's clone
	PollInterval      time.Duration   `koanf:"pollInterval"`
	ApplyWarningAfter time.Duration   `koanf:"applyWarningAfter"`
}

// HasWebhook reports whether the Git host may tell the Portal when something happens.
func (c GitOpsConfig) HasWebhook() bool {
	return c.Provider == GitProviderBitbucketDataCenter && !c.Bitbucket.WebhookSecret.IsEmpty()
}

// BitbucketConfig describes the repository in Bitbucket Data Center.
type BitbucketConfig struct {
	BaseURL           string       `koanf:"baseUrl"`
	ProjectKey        string       `koanf:"projectKey"`
	RepositorySlug    string       `koanf:"repositorySlug"`
	Username          string       `koanf:"username"`
	Token             secret.Value `koanf:"token"`
	GitAuth           GitAuth      `koanf:"gitAuth"`
	WebhookSecret     secret.Value `koanf:"webhookSecret"`   // empty disables the webhook endpoint
	MergeStrategyID   string       `koanf:"mergeStrategyId"` // empty means the repository's default
	RequestsPerSecond float64      `koanf:"requestsPerSecond"`
}

// LocalGitConfig describes the repository of the local provider.
type LocalGitConfig struct {
	Repository string `koanf:"repository"` // path of a bare repository
}

// AuthorConfig is the author of the Portal's commits.
type AuthorConfig struct {
	Name  string `koanf:"name"`
	Email string `koanf:"email"`
}

// AgentsConfig configures the connection to Agents. The intervals are sent to them.
type AgentsConfig struct {
	HeartbeatInterval time.Duration `koanf:"heartbeatInterval"`
	MetricsInterval   time.Duration `koanf:"metricsInterval"`
	DisconnectAfter   time.Duration `koanf:"disconnectAfter"`
}

// RetentionConfig says how long history is kept.
type RetentionConfig struct {
	Metrics    time.Duration `koanf:"metrics"`
	Operations time.Duration `koanf:"operations"`
	Audit      time.Duration `koanf:"audit"`
}

// DragonflyConfig configures licence accounting (D-29).
type DragonflyConfig struct {
	LicenseVCPULimit    int  `koanf:"licenseVcpuLimit"` // 0 disables accounting
	EnforceLicenseLimit bool `koanf:"enforceLicenseLimit"`
}

// OperationsConfig configures commands to Agents.
type OperationsConfig struct {
	AckTimeout time.Duration `koanf:"ackTimeout"`
}

// TLSConfig configures outbound HTTPS.
type TLSConfig struct {
	ExtraCAFile string `koanf:"extraCaFile"` // PEM bundle added to the system roots
}

// LogConfig configures logging.
type LogConfig struct {
	Level  string         `koanf:"level"`
	Format logging.Format `koanf:"format"`
}

// Default returns the configuration used where the file says nothing.
func Default() Config {
	const day = 24 * time.Hour
	return Config{
		HTTP: HTTPConfig{Address: ":8080"},
		GRPC: GRPCConfig{Address: ":9090"},
		Ops:  OpsConfig{Address: ":8081"},
		DB:   DBConfig{MaxConns: 20, AutoMigrate: true},
		Auth: AuthConfig{
			OIDC: OIDCConfig{
				ClientID:    "nanaki-portal",
				Scopes:      []string{"openid", "profile", "email"},
				Audience:    "nanaki-portal",
				CLIClientID: "nanaki-cli",
			},
			Session: SessionConfig{
				CookieName: "nanaki_session", AbsoluteTTL: 12 * time.Hour, IdleTTL: 2 * time.Hour, SecureCookie: true,
			},
		},
		GitOps: GitOpsConfig{
			Provider:          GitProviderBitbucketDataCenter,
			Bitbucket:         BitbucketConfig{GitAuth: GitAuthBearer, RequestsPerSecond: 4},
			BasePath:          "clusters",
			Author:            AuthorConfig{Name: "Nanaki"},
			WorkDir:           "/var/lib/nanaki/git",
			PollInterval:      30 * time.Second,
			ApplyWarningAfter: 10 * time.Minute,
		},
		Agents: AgentsConfig{
			HeartbeatInterval: 15 * time.Second, MetricsInterval: 30 * time.Second, DisconnectAfter: 45 * time.Second,
		},
		Retention:  RetentionConfig{Metrics: 7 * day, Operations: 90 * day, Audit: 365 * day},
		Dragonfly:  DragonflyConfig{LicenseVCPULimit: 100, EnforceLicenseLimit: true},
		Operations: OperationsConfig{AckTimeout: 15 * time.Second},
		Log:        LogConfig{Level: "info", Format: logging.FormatJSON},
	}
}

// Load reads the configuration file and the environment on top of Default. It does not
// check that the values make sense, because commands differ in what they need: call
// Validate, or DB.Validate for a command that only uses the database.
func Load(file string, environ []string) (Config, error) {
	return configload.Load(Default(), configload.Options{File: file, Environ: environ})
}

// Validate reports everything that is missing or wrong for running the Portal.
func (c Config) Validate() error {
	v := &validation{devMode: c.DevMode}
	c.checkListeners(v)
	c.DB.check(v)
	c.checkAuth(v)
	c.checkGitOps(v)
	c.checkLimits(v)
	return v.err()
}

// Validate reports everything that is missing or wrong for using the database.
func (c DBConfig) Validate() error {
	v := &validation{}
	c.check(v)
	return v.err()
}

func (c DBConfig) check(v *validation) {
	v.require(!c.URL.IsEmpty(), "db.url (or db.urlFile) is required")
	v.require(c.MaxConns >= minConns, "db.maxConns must be at least %d", minConns)
}

func (c Config) checkListeners(v *validation) {
	v.filled("http.address", c.HTTP.Address)
	v.filled("grpc.address", c.GRPC.Address)
	v.filled("ops.address", c.Ops.Address)
	v.origin("http.publicUrl", c.HTTP.PublicURL)
	for _, cidr := range c.HTTP.TrustedProxyCIDRs {
		v.cidr("http.trustedProxyCidrs", cidr)
	}
	v.require((c.GRPC.TLS.CertFile == "") == (c.GRPC.TLS.KeyFile == ""),
		"grpc.tls.certFile and grpc.tls.keyFile must be set together")
}

func (c Config) checkAuth(v *validation) {
	oidc, session := c.Auth.OIDC, c.Auth.Session
	v.httpURL("auth.oidc.issuerUrl", oidc.IssuerURL)
	v.filled("auth.oidc.clientId", oidc.ClientID)
	v.require(!oidc.ClientSecret.IsEmpty(), "auth.oidc.clientSecret (or auth.oidc.clientSecretFile) is required")
	v.contains("auth.oidc.scopes", oidc.Scopes, "openid")
	v.filled("auth.oidc.audience", oidc.Audience)
	v.filled("auth.oidc.cliClientId", oidc.CLIClientID)
	v.filled("auth.session.cookieName", session.CookieName)
	v.positive("auth.session.absoluteTtl", session.AbsoluteTTL)
	v.positive("auth.session.idleTtl", session.IdleTTL)
	v.require(session.SecureCookie || c.DevMode, "auth.session.secureCookie can only be turned off in devMode")
	for _, address := range c.Auth.BootstrapAdmins {
		v.email("auth.bootstrapAdmins", address)
	}
}

func (c Config) checkGitOps(v *validation) {
	switch c.GitOps.Provider {
	case GitProviderBitbucketDataCenter:
		c.GitOps.Bitbucket.check(v)
	case GitProviderLocal:
		v.require(c.DevMode, "gitops.provider local is only for development and needs devMode")
		v.filled("gitops.local.repository", c.GitOps.Local.Repository)
	default:
		v.require(false, "gitops.provider must be %s", GitProviderBitbucketDataCenter)
	}
	v.filled("gitops.basePath", c.GitOps.BasePath)
	v.filled("gitops.author.name", c.GitOps.Author.Name)
	v.email("gitops.author.email", c.GitOps.Author.Email)
	v.filled("gitops.workDir", c.GitOps.WorkDir)
	v.positive("gitops.pollInterval", c.GitOps.PollInterval)
	v.positive("gitops.applyWarningAfter", c.GitOps.ApplyWarningAfter)
}

func (c BitbucketConfig) check(v *validation) {
	v.httpURL("gitops.bitbucket.baseUrl", c.BaseURL)
	v.filled("gitops.bitbucket.projectKey", c.ProjectKey)
	v.filled("gitops.bitbucket.repositorySlug", c.RepositorySlug)
	v.filled("gitops.bitbucket.username", c.Username)
	v.require(!c.Token.IsEmpty(), "gitops.bitbucket.token (or gitops.bitbucket.tokenFile) is required")
	v.require(c.GitAuth == GitAuthBearer || c.GitAuth == GitAuthBasic,
		"gitops.bitbucket.gitAuth must be %s or %s", GitAuthBearer, GitAuthBasic)
	v.require(c.RequestsPerSecond > 0, "gitops.bitbucket.requestsPerSecond must be positive")
}

func (c Config) checkLimits(v *validation) {
	v.positive("agents.heartbeatInterval", c.Agents.HeartbeatInterval)
	v.positive("agents.metricsInterval", c.Agents.MetricsInterval)
	v.require(c.Agents.DisconnectAfter > c.Agents.HeartbeatInterval,
		"agents.disconnectAfter must be longer than agents.heartbeatInterval")
	v.positive("retention.metrics", c.Retention.Metrics)
	v.positive("retention.operations", c.Retention.Operations)
	v.positive("retention.audit", c.Retention.Audit)
	v.require(c.Dragonfly.LicenseVCPULimit >= 0, "dragonfly.licenseVcpuLimit must not be negative")
	v.positive("operations.ackTimeout", c.Operations.AckTimeout)
}
