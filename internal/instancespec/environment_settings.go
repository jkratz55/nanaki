package instancespec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
)

// MergePolicy decides what happens to a change's pull request (D-01).
type MergePolicy string

// Merge policies.
const (
	MergePolicyAuto     MergePolicy = "auto"     // merged as soon as the Git host allows
	MergePolicyApproval MergePolicy = "approval" // merged once a platform admin approves
)

// EnvironmentSettings are the cluster-specific inputs to validating and
// rendering instances in one environment (SPEC §6.12). Obtain one from
// ParseEnvironmentSettings, which applies the defaults.
type EnvironmentSettings struct {
	Production    bool                  `json:"production"`
	MergePolicy   MergePolicy           `json:"mergePolicy"`
	NetworkPolicy NetworkPolicySettings `json:"networkPolicy"`
	TLS           *TLSSettings          `json:"tls,omitempty"`      // nil: TLS is not offered
	KeyVault      *KeyVaultSettings     `json:"keyVault,omitempty"` // nil: passwords are not pushed
	Scheduling    SchedulingSettings    `json:"scheduling"`
	Redis         RedisSettings         `json:"redis"`
	Dragonfly     DragonflySettings     `json:"dragonfly"`
}

// NetworkPolicySettings decide who may connect to instance pods directly.
type NetworkPolicySettings struct {
	Enabled bool `json:"enabled"`
	// MonitoringNamespaces may scrape metrics. Empty means nobody may.
	MonitoringNamespaces []string `json:"monitoringNamespaces"`
	// MonitoringPodSelector narrows that to pods with these labels.
	MonitoringPodSelector      map[string]string `json:"monitoringPodSelector,omitempty"`
	NanakiNamespace            string            `json:"nanakiNamespace"`
	DragonflyOperatorNamespace string            `json:"dragonflyOperatorNamespace"`
}

// TLSSettings name the cert-manager issuer for instance certificates. Durations
// use Go syntax, such as "8760h".
type TLSSettings struct {
	IssuerKind  string `json:"issuerKind"`
	IssuerName  string `json:"issuerName"`
	IssuerGroup string `json:"issuerGroup"`
	Duration    string `json:"duration"`
	RenewBefore string `json:"renewBefore"`
	// ClusterDomain is the cluster's DNS domain, for the names in certificates. The
	// Controller has the same setting, for those of Redis instances.
	ClusterDomain string `json:"clusterDomain"`
}

// KeyVaultSettings say where instance passwords are published.
type KeyVaultSettings struct {
	VaultURL         string `json:"vaultUrl"`
	SecretNamePrefix string `json:"secretNamePrefix"`
	DeletionPolicy   string `json:"deletionPolicy"` // Delete or Retain
}

// SchedulingSettings constrain the nodes instance pods run on.
type SchedulingSettings struct {
	NodeSelector map[string]string   `json:"nodeSelector,omitempty"`
	Tolerations  []corev1.Toleration `json:"tolerations,omitempty"`
}

// EngineSettings are the settings both engines have.
type EngineSettings struct {
	Enabled          bool   `json:"enabled"`
	Namespace        string `json:"namespace"`        // holds all of the engine's instances (D-07)
	StorageClassName string `json:"storageClassName"` // for new instances; existing ones keep theirs (D-37)
	MinMemoryMb      int    `json:"minMemoryMb"`
	MaxMemoryMb      int    `json:"maxMemoryMb"`
	MemoryStepMb     int    `json:"memoryStepMb"`
	AllowedReplicas  []int  `json:"allowedReplicas"`
	DefaultReplicas  int    `json:"defaultReplicas"`
	// GrafanaURLTemplate may contain {{namespace}} and {{name}}. Empty: no link.
	GrafanaURLTemplate string `json:"grafanaUrlTemplate"`
}

// RedisSettings are the settings for Redis instances.
type RedisSettings struct {
	EngineSettings
	StorageFactor    float64 `json:"storageFactor"`    // data volume as a multiple of memory
	MaxMemoryPercent int     `json:"maxMemoryPercent"` // share of container memory given to Redis
	CPURequestMillis int     `json:"cpuRequestMillis"`
	CPULimitMillis   *int    `json:"cpuLimitMillis"` // nil: no limit
	ProxyReplicas    int     `json:"proxyReplicas"`
}

// DragonflySettings are the settings for Dragonfly instances.
type DragonflySettings struct {
	EngineSettings
	SnapshotStorageFactor   float64 `json:"snapshotStorageFactor"` // snapshot volume as a multiple of memory
	MaxShards               int     `json:"maxShards"`
	MinMemoryPerShardMb     int     `json:"minMemoryPerShardMb"`
	TieringEnabled          bool    `json:"tieringEnabled"`
	TieringStorageClassName string  `json:"tieringStorageClassName"`
	MaxTieringStorageGb     int     `json:"maxTieringStorageGb"`
}

// Overlaps reports whether an instance here and one of other could have the same secret.
// The name of a secret is the prefix followed by the name of the instance, so that is
// possible as soon as one prefix begins with the other. Azure ignores case.
func (s KeyVaultSettings) Overlaps(other KeyVaultSettings) bool {
	vault := func(url string) string { return strings.ToLower(strings.TrimSuffix(url, "/")) }
	mine, theirs := strings.ToLower(s.SecretNamePrefix), strings.ToLower(other.SecretNamePrefix)
	return vault(s.VaultURL) == vault(other.VaultURL) && (strings.HasPrefix(mine, theirs) || strings.HasPrefix(theirs, mine))
}

// ForEngine returns the settings common to both engines for one of them.
func (s EnvironmentSettings) ForEngine(engine Engine) EngineSettings {
	if engine == EngineDragonfly {
		return s.Dragonfly.EngineSettings
	}
	return s.Redis.EngineSettings
}

// DefaultEnvironmentSettings returns the settings of a new environment. TLS and
// Key Vault are off, because both need values only the platform team knows.
func DefaultEnvironmentSettings() EnvironmentSettings {
	return EnvironmentSettings{
		MergePolicy: MergePolicyAuto,
		NetworkPolicy: NetworkPolicySettings{
			Enabled:                    true,
			MonitoringNamespaces:       []string{"monitoring"},
			NanakiNamespace:            "nanaki-system",
			DragonflyOperatorNamespace: "dragonfly-operator-system",
		},
		Redis: RedisSettings{
			EngineSettings: EngineSettings{
				Enabled:          true,
				Namespace:        "redis",
				StorageClassName: "managed-csi-premium",
				MinMemoryMb:      256,
				MaxMemoryMb:      65536,
				MemoryStepMb:     256,
				AllowedReplicas:  []int{3, 5},
				DefaultReplicas:  3,
			},
			StorageFactor:    2,
			MaxMemoryPercent: 75,
			CPURequestMillis: 500,
			ProxyReplicas:    3,
		},
		Dragonfly: DragonflySettings{
			EngineSettings: EngineSettings{
				Enabled:          true,
				Namespace:        "dragonfly",
				StorageClassName: "managed-csi-premium",
				MinMemoryMb:      512,
				MaxMemoryMb:      131072,
				MemoryStepMb:     256,
				AllowedReplicas:  []int{1, 2, 3},
				DefaultReplicas:  2,
			},
			SnapshotStorageFactor:   2,
			MaxShards:               16,
			MinMemoryPerShardMb:     512,
			TieringStorageClassName: "managed-csi-premium",
			MaxTieringStorageGb:     1024,
		},
	}
}

// defaultTLSSettings and defaultKeyVaultSettings fill the optional sections,
// which have no defaults of their own until they are present.
func defaultTLSSettings() TLSSettings {
	return TLSSettings{
		IssuerKind:    "ClusterIssuer",
		IssuerGroup:   "cert-manager.io",
		Duration:      "8760h",
		RenewBefore:   "720h",
		ClusterDomain: "cluster.local",
	}
}

func defaultKeyVaultSettings() KeyVaultSettings {
	return KeyVaultSettings{SecretNamePrefix: "nanaki-", DeletionPolicy: "Delete"}
}

// ParseEnvironmentSettings reads a settings document that somebody has written, taking every
// key it does not mention from the defaults. Unknown keys are an error. The result is not yet
// validated; see ValidateSettings.
func ParseEnvironmentSettings(document []byte) (EnvironmentSettings, error) {
	settings, err := decodeSettings(document, (*json.Decoder).DisallowUnknownFields)
	if err != nil {
		return EnvironmentSettings{}, fmt.Errorf("parse environment settings: %w", err)
	}
	return settings, nil
}

// UnmarshalJSON reads settings that Nanaki has stored. What an older release did not know yet
// gets its default instead of zero. What only a newer release knows is ignored.
func (s *EnvironmentSettings) UnmarshalJSON(document []byte) (err error) {
	*s, err = decodeSettings(document, func(*json.Decoder) {})
	return err
}

// decodeSettings decodes a document onto the defaults. They have to be applied while decoding:
// afterwards, "enabled": false and a missing "enabled" can no longer be told apart.
func decodeSettings(document []byte, configure func(*json.Decoder)) (EnvironmentSettings, error) {
	settings := DefaultEnvironmentSettings()

	// Find out which optional sections are present, so that they can start from
	// their defaults too.
	var present struct {
		TLS      json.RawMessage `json:"tls"`
		KeyVault json.RawMessage `json:"keyVault"`
	}
	if err := json.Unmarshal(document, &present); err != nil {
		return EnvironmentSettings{}, err
	}
	if isObject(present.TLS) {
		settings.TLS = new(defaultTLSSettings())
	}
	if isObject(present.KeyVault) {
		settings.KeyVault = new(defaultKeyVaultSettings())
	}

	type plain EnvironmentSettings // without UnmarshalJSON, which would call this again
	decoder := json.NewDecoder(bytes.NewReader(document))
	configure(decoder)
	if err := decoder.Decode((*plain)(&settings)); err != nil {
		return EnvironmentSettings{}, err
	}
	if settings.NetworkPolicy.MonitoringNamespaces == nil { // written as null
		settings.NetworkPolicy.MonitoringNamespaces = []string{}
	}
	return settings, nil
}

// isObject reports whether raw holds a JSON object, as opposed to being absent
// or null.
func isObject(raw json.RawMessage) bool {
	return bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{"))
}
