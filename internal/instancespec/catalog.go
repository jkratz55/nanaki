package instancespec

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Status says whether a catalog entry may be used.
type Status string

// Catalog entry statuses. Only versions can be deprecated.
const (
	StatusActive     Status = "active"     // offered to everyone
	StatusDeprecated Status = "deprecated" // existing instances may keep it
	StatusDisabled   Status = "disabled"   // must not be used
)

// VersionRef is the part of a catalog version entry that shared code needs.
type VersionRef struct {
	Version string `json:"version"` // semantic version, such as 8.12.2
	Image   string `json:"image"`   // repository:tag
	Status  Status `json:"status"`
}

// ValueType is the type of a configuration key's value.
type ValueType string

// Configuration value types.
const (
	ValueTypeString ValueType = "string"
	ValueTypeInt    ValueType = "int"
	ValueTypeBool   ValueType = "bool"
	ValueTypeEnum   ValueType = "enum"
)

// ConfigKey is an entry of the configuration allow-list: a setting users may
// change, and the values it accepts (SPEC §6.8).
type ConfigKey struct {
	Key        string
	Type       ValueType
	EnumValues []string // for enum
	Min, Max   *int64   // for int; nil means unbounded
	Pattern    string   // for string; must match the whole value. Empty means any
	Status     Status
}

// Accepts reports why value is not allowed for the key, or nil.
func (k ConfigKey) Accepts(value string) error {
	switch k.Type {
	case ValueTypeEnum:
		if !slices.Contains(k.EnumValues, value) {
			return fmt.Errorf("must be one of %s", strings.Join(k.EnumValues, ", "))
		}
	case ValueTypeBool:
		if value != "true" && value != "false" {
			return errors.New("must be true or false")
		}
	case ValueTypeInt:
		return k.acceptsNumber(value)
	case ValueTypeString:
		return k.acceptsText(value)
	default:
		return fmt.Errorf("the catalog entry has an unknown type %q", k.Type)
	}
	return nil
}

// acceptsNumber checks a value of type int.
func (k ConfigKey) acceptsNumber(value string) error {
	number, err := strconv.ParseInt(value, 10, 64)
	// Comparing the text rules out forms such as "+5" and "007", which the
	// engines may read differently.
	if err != nil || strconv.FormatInt(number, 10) != value {
		return errors.New("must be a whole number")
	}
	if k.Min != nil && number < *k.Min {
		return fmt.Errorf("must be at least %d", *k.Min)
	}
	if k.Max != nil && number > *k.Max {
		return fmt.Errorf("must be at most %d", *k.Max)
	}
	return nil
}

// acceptsText checks a value of type string. The pattern has to match all of it,
// so that a pattern written without anchors is not a hole.
func (k ConfigKey) acceptsText(value string) error {
	if k.Pattern == "" {
		return nil
	}
	pattern, err := regexp.Compile(`^(?:` + k.Pattern + `)$`)
	if err != nil {
		return fmt.Errorf("the catalog entry has an invalid pattern: %w", err)
	}
	if !pattern.MatchString(value) {
		return fmt.Errorf("must match the pattern %s", k.Pattern)
	}
	return nil
}

// CatalogView gives Validate read access to the catalog. The Portal implements
// it over its database.
type CatalogView interface {
	// Environment returns the environment called name.
	Environment(name string) (settings EnvironmentSettings, exists, active bool)
	// Version returns an engine's version entry, whatever its status.
	Version(engine Engine, version string) (entry VersionRef, exists bool)
	// Team reports on the team with the given slug.
	Team(slug string) (exists, active bool)
	// CostCenter reports on the cost center with the given code.
	CostCenter(code string) (exists, active bool)
	// ConfigKey returns an engine's allow-list entry, whatever its status.
	ConfigKey(engine Engine, key string) (entry ConfigKey, exists bool)
}
