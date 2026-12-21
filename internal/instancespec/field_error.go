package instancespec

// Code identifies the rule a value broke. Codes are part of the REST API:
// clients match on them, so they must not change.
type Code string

// Codes of the rules in SPEC §6.5 and §6.12.
const (
	CodeUnsupportedSpecVersion  Code = "unsupported_spec_version"
	CodeUnknownEngine           Code = "unknown_engine"
	CodeInvalidName             Code = "invalid_name"
	CodeUnknownEnvironment      Code = "unknown_environment"
	CodeEngineNotEnabled        Code = "engine_not_enabled"
	CodeUnknownTeam             Code = "unknown_team"
	CodeUnknownCostCenter       Code = "unknown_cost_center"
	CodeUnknownVersion          Code = "unknown_version"
	CodeVersionNotSelectable    Code = "version_not_selectable"
	CodeMemoryOutOfRange        Code = "memory_out_of_range"
	CodeMemoryNotOnStep         Code = "memory_not_on_step"
	CodeReplicasNotAllowed      Code = "replicas_not_allowed"
	CodeConfigKeyNotAllowed     Code = "config_key_not_allowed"
	CodeConfigValueInvalid      Code = "config_value_invalid"
	CodeConfigTooManyEntries    Code = "config_too_many_entries"
	CodeTLSNotAvailable         Code = "tls_not_available"
	CodeEngineOptionsMismatch   Code = "engine_options_mismatch"
	CodeStorageTooSmall         Code = "storage_too_small"
	CodeStorageCannotShrink     Code = "storage_cannot_shrink"
	CodeShardsOutOfRange        Code = "shards_out_of_range"
	CodeMemoryTooSmallForShards Code = "memory_too_small_for_shards"
	CodeInvalidCron             Code = "invalid_cron"
	CodeSnapshotVolumeTooSmall  Code = "snapshot_volume_too_small"
	CodeTieringNotAvailable     Code = "tiering_not_available"
	CodeTieringStorageRange     Code = "tiering_storage_out_of_range"
	CodeImmutableField          Code = "immutable_field"
	CodeDowngradeNotAllowed     Code = "downgrade_not_allowed"
	CodeInvalidSetting          Code = "invalid_setting" // environment settings only
)

// FieldError says which field broke which rule. Message is written for the user.
type FieldError struct {
	Field   string `json:"field"` // JSON path, such as "dragonfly.shards"
	Code    Code   `json:"code"`
	Message string `json:"message"`
}

// Error implements the error interface, for callers that log or wrap a problem.
func (e FieldError) Error() string {
	return e.Field + ": " + e.Message
}
