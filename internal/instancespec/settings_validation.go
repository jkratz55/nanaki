package instancespec

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	// maxRedisReplicas and the percentage bounds repeat limits of the
	// RedisInstance CRD (SPEC §7.1).
	maxRedisReplicas    = 7
	minMaxMemoryPercent = 10
	maxMaxMemoryPercent = 95
	minProxyReplicas    = 2
	// minCertificateDuration is the shortest lifetime cert-manager accepts.
	minCertificateDuration = time.Hour
	// maxSecretNamePrefix leaves room for the longest instance name within Key
	// Vault's limit of 127 characters.
	maxSecretNamePrefix = 87
)

var (
	vaultURLPattern         = regexp.MustCompile(`^https://[a-zA-Z0-9-]{3,24}\.vault\.[a-z.]+/?$`)
	secretNamePrefixPattern = regexp.MustCompile(`^[a-zA-Z][0-9a-zA-Z-]*$`)
)

// settingsCheck collects the problems found in one settings document.
type settingsCheck struct {
	problems []FieldError
}

// require records a problem with field unless ok is true.
func (c *settingsCheck) require(ok bool, field, format string, args ...any) {
	if !ok {
		c.problems = append(c.problems, FieldError{
			Field: field, Code: CodeInvalidSetting, Message: fmt.Sprintf(format, args...),
		})
	}
}

// ValidateSettings checks an environment's settings for values that could never
// produce a working instance. It cannot tell whether the namespaces, storage
// classes and issuers named in them exist in the cluster.
func ValidateSettings(s EnvironmentSettings) []FieldError {
	c := &settingsCheck{}
	c.require(s.MergePolicy == MergePolicyAuto || s.MergePolicy == MergePolicyApproval,
		"mergePolicy", "must be %q or %q", MergePolicyAuto, MergePolicyApproval)
	checkNetworkPolicySettings(c, s.NetworkPolicy)
	if s.TLS != nil {
		checkTLSSettings(c, *s.TLS)
	}
	if s.KeyVault != nil {
		checkKeyVaultSettings(c, *s.KeyVault)
	}
	checkRedisSettings(c, s.Redis)
	checkDragonflySettings(c, s.Dragonfly)
	// Each engine's directory in the fleet repo holds a marker object of the
	// same name, which would clash in a common namespace (SPEC §10.4).
	c.require(s.Redis.Namespace != s.Dragonfly.Namespace,
		"dragonfly.namespace", "must differ from the Redis namespace")
	return c.problems
}

func checkNetworkPolicySettings(c *settingsCheck, s NetworkPolicySettings) {
	if !s.Enabled {
		return
	}
	for i, namespace := range s.MonitoringNamespaces {
		checkNamespace(c, fmt.Sprintf("networkPolicy.monitoringNamespaces[%d]", i), namespace)
	}
	for key, value := range s.MonitoringPodSelector {
		valid := len(validation.IsQualifiedName(key)) == 0 && len(validation.IsValidLabelValue(value)) == 0
		c.require(valid, "networkPolicy.monitoringPodSelector", "%q: %q is not a valid label", key, value)
	}
	checkNamespace(c, "networkPolicy.nanakiNamespace", s.NanakiNamespace)
	checkNamespace(c, "networkPolicy.dragonflyOperatorNamespace", s.DragonflyOperatorNamespace)
}

func checkTLSSettings(c *settingsCheck, s TLSSettings) {
	c.require(s.IssuerName != "", "tls.issuerName", "is required")
	c.require(s.IssuerGroup != "", "tls.issuerGroup", "is required")
	c.require(s.IssuerKind == "ClusterIssuer" || s.IssuerKind == "Issuer",
		"tls.issuerKind", "must be ClusterIssuer or Issuer")
	duration, err := time.ParseDuration(s.Duration)
	c.require(err == nil && duration >= minCertificateDuration,
		"tls.duration", "must be a duration of at least one hour, such as 8760h")
	renewBefore, renewErr := time.ParseDuration(s.RenewBefore)
	c.require(renewErr == nil && renewBefore > 0, "tls.renewBefore", "must be a positive duration, such as 720h")
	if err == nil && renewErr == nil {
		c.require(renewBefore < duration, "tls.renewBefore", "must be shorter than the certificate's duration")
	}
	c.require(len(validation.IsDNS1123Subdomain(s.ClusterDomain)) == 0,
		"tls.clusterDomain", "must be a DNS name, such as cluster.local")
}

func checkKeyVaultSettings(c *settingsCheck, s KeyVaultSettings) {
	c.require(vaultURLPattern.MatchString(s.VaultURL),
		"keyVault.vaultUrl", "must be a vault address, such as https://my-vault.vault.azure.net")
	c.require(secretNamePrefixPattern.MatchString(s.SecretNamePrefix) && len(s.SecretNamePrefix) <= maxSecretNamePrefix,
		"keyVault.secretNamePrefix", "must be at most %d letters, digits and dashes, starting with a letter", maxSecretNamePrefix)
	c.require(s.DeletionPolicy == "Delete" || s.DeletionPolicy == "Retain",
		"keyVault.deletionPolicy", "must be Delete or Retain")
}

// checkEngineSettings checks what both engines have in common. Limits of a
// disabled engine are not checked; its namespace is, because existing instances
// still live there.
func checkEngineSettings(c *settingsCheck, prefix string, s EngineSettings) {
	checkNamespace(c, prefix+".namespace", s.Namespace)
	if !s.Enabled {
		return
	}
	c.require(s.StorageClassName != "", prefix+".storageClassName", "is required")
	c.require(s.MemoryStepMb > 0, prefix+".memoryStepMb", "must be greater than zero")
	c.require(s.MinMemoryMb > 0, prefix+".minMemoryMb", "must be greater than zero")
	c.require(s.MaxMemoryMb >= s.MinMemoryMb, prefix+".maxMemoryMb", "must not be less than minMemoryMb")
	c.require(len(s.AllowedReplicas) > 0, prefix+".allowedReplicas", "must not be empty")
	c.require(slices.Contains(s.AllowedReplicas, s.DefaultReplicas),
		prefix+".defaultReplicas", "must be one of allowedReplicas")
	if s.GrafanaURLTemplate != "" {
		c.require(isWebAddress(s.GrafanaURLTemplate), prefix+".grafanaUrlTemplate", "must be an http or https address")
	}
}

func checkRedisSettings(c *settingsCheck, s RedisSettings) {
	checkEngineSettings(c, "redis", s.EngineSettings)
	if !s.Enabled {
		return
	}
	for _, replicas := range s.AllowedReplicas {
		c.require(isRedisReplicaCount(replicas) && replicas <= maxRedisReplicas, "redis.allowedReplicas",
			"%d is not possible: Sentinel needs an odd number from %d to %d", replicas, minRedisReplicas, maxRedisReplicas)
	}
	c.require(s.StorageFactor > 0, "redis.storageFactor", "must be greater than zero")
	c.require(s.MaxMemoryPercent >= minMaxMemoryPercent && s.MaxMemoryPercent <= maxMaxMemoryPercent,
		"redis.maxMemoryPercent", "must be between %d and %d", minMaxMemoryPercent, maxMaxMemoryPercent)
	c.require(s.CPURequestMillis > 0, "redis.cpuRequestMillis", "must be greater than zero")
	if s.CPULimitMillis != nil {
		c.require(*s.CPULimitMillis >= s.CPURequestMillis, "redis.cpuLimitMillis", "must not be less than cpuRequestMillis")
	}
	c.require(s.ProxyReplicas >= minProxyReplicas, "redis.proxyReplicas", "must be at least %d", minProxyReplicas)
}

func checkDragonflySettings(c *settingsCheck, s DragonflySettings) {
	checkEngineSettings(c, "dragonfly", s.EngineSettings)
	if !s.Enabled {
		return
	}
	for _, replicas := range s.AllowedReplicas {
		c.require(replicas >= 1, "dragonfly.allowedReplicas", "%d is not possible: must be at least 1", replicas)
	}
	c.require(s.MaxShards >= 1, "dragonfly.maxShards", "must be at least 1")
	c.require(s.MinMemoryPerShardMb >= 0, "dragonfly.minMemoryPerShardMb", "must not be negative")
	// A smaller factor would make every default snapshot volume fail validation.
	c.require(s.SnapshotStorageFactor*10 >= snapshotVolumeTenths, "dragonfly.snapshotStorageFactor",
		"must be at least %.1f", snapshotVolumeTenths/10.0)
	if s.TieringEnabled {
		c.require(s.TieringStorageClassName != "", "dragonfly.tieringStorageClassName", "is required when tiering is enabled")
		c.require(s.MaxTieringStorageGb >= 1, "dragonfly.maxTieringStorageGb", "must be at least 1")
	}
}

func checkNamespace(c *settingsCheck, field, namespace string) {
	c.require(len(validation.IsDNS1123Label(namespace)) == 0, field, "%q is not a valid namespace name", namespace)
}

// isWebAddress reports whether template, with its placeholders, is a URL that is
// safe to offer as a link.
func isWebAddress(template string) bool {
	address, err := url.Parse(strings.NewReplacer("{{namespace}}", "n", "{{name}}", "n").Replace(template))
	return err == nil && (address.Scheme == "https" || address.Scheme == "http") && address.Host != ""
}
