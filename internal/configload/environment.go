package configload

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

const (
	// environmentPrefix marks the variables that belong to Nanaki.
	environmentPrefix = "NANAKI_"
	// environmentSeparator joins key segments in a variable name. A single
	// underscore is not a separator, so NANAKI_DB_URL is reported as a mistake.
	environmentSeparator = "__"
)

// serviceLink matches the variables Kubernetes injects into every pod for each
// Service in its namespace. A Service named "nanaki-portal-http" produces
// NANAKI_PORTAL_HTTP_SERVICE_HOST and others, which carry our prefix but are
// not configuration.
var serviceLink = regexp.MustCompile(`_(SERVICE_HOST|SERVICE_PORT(_[A-Z0-9_]+)?|PORT(_\d+_(TCP|UDP|SCTP)(_(PROTO|PORT|ADDR))?)?)$`)

// readEnvironment extracts the settings present in environ, keyed by key path
// and converted to the type of the field they are meant for.
func readEnvironment(s *schema, environ []string) (map[string]any, error) {
	values := make(map[string]any)
	var problems []error
	for _, entry := range environ {
		name, raw, _ := strings.Cut(entry, "=")
		path, ours := strings.CutPrefix(name, environmentPrefix)
		if !ours || serviceLink.MatchString(name) {
			continue
		}
		key := strings.ToLower(strings.ReplaceAll(path, environmentSeparator, keySeparator))
		target, known := s.byEnvironmentName[key]
		if !known {
			problems = append(problems, fmt.Errorf("environment variable %s does not match any setting", name))
			continue
		}
		value, err := parseVariable(raw, target.valueType)
		if err != nil {
			problems = append(problems, fmt.Errorf("environment variable %s: %w", name, err))
			continue
		}
		values[target.key] = value
	}
	return values, errors.Join(problems...)
}

// parseVariable converts the text of a variable to the type of its field. YAML
// values arrive typed, and decoding is strict about types, so text has to be
// converted here. Errors never repeat the text, which could be sensitive.
func parseVariable(raw string, target reflect.Type) (any, error) {
	switch {
	case target == durationType, target == secretType:
		return raw, nil // Converted, with better errors, when decoding.
	case target.Kind() == reflect.Slice && target.Elem().Kind() == reflect.String:
		return splitList(raw), nil
	}
	switch target.Kind() {
	case reflect.String:
		return raw, nil
	case reflect.Bool:
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, errors.New("want true or false")
		}
		return value, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		value, err := strconv.ParseInt(raw, 10, target.Bits())
		if err != nil {
			return nil, errors.New("want a whole number")
		}
		return value, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		value, err := strconv.ParseUint(raw, 10, target.Bits())
		if err != nil {
			return nil, errors.New("want a whole number, zero or greater")
		}
		return value, nil
	case reflect.Float32, reflect.Float64:
		value, err := strconv.ParseFloat(raw, target.Bits())
		if err != nil {
			return nil, errors.New("want a number")
		}
		return value, nil
	default:
		return nil, errors.New("this setting can only be set in the configuration file")
	}
}

// splitList parses a comma-separated list. An empty variable is an empty list,
// not a list holding one empty string.
func splitList(raw string) []string {
	list := []string{}
	for item := range strings.SplitSeq(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			list = append(list, item)
		}
	}
	return list
}
