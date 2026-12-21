package configload

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

// keySeparator joins the segments of a key path, as in "auth.oidc.clientId".
const keySeparator = "."

// Options names the sources to overlay on the defaults.
type Options struct {
	// File is the path of the YAML file. Empty means there is none.
	File string
	// Environ holds "KEY=value" entries, normally os.Environ().
	Environ []string
}

// Load returns defaults overlaid with the YAML file and the environment.
//
// Sections are merged key by key. Lists, maps and foreign types are replaced
// whole by a later source, never merged. A key set to null in YAML counts as
// absent and keeps its default.
//
// Errors name the offending key or variable but never include the value of a
// secret.
func Load[T any](defaults T, opts Options) (T, error) {
	var none T
	schema, err := newSchema(defaults)
	if err != nil {
		return none, fmt.Errorf("configuration struct: %w", err)
	}

	source := koanf.New(keySeparator)
	if opts.File != "" {
		if err := source.Load(file.Provider(opts.File), yaml.Parser()); err != nil {
			return none, fmt.Errorf("read configuration file %s: %w", opts.File, err)
		}
	}
	overrides, err := readEnvironment(schema, opts.Environ)
	if err != nil {
		return none, err
	}
	if err := source.Load(confmap.Provider(overrides, keySeparator), nil); err != nil {
		return none, fmt.Errorf("apply environment variables: %w", err)
	}
	if err := resolveSecretFiles(source, schema); err != nil {
		return none, err
	}

	// Decoding into a copy of the defaults keeps every key no source mentions.
	config := defaults
	if err := decode(withoutNulls(source.Raw()), &config); err != nil {
		return none, fmt.Errorf("decode configuration: %w", err)
	}
	return config, nil
}

// resolveSecretFiles replaces every xFile key with the contents of the file it
// names, stored under x. Surrounding whitespace is removed, because mounted
// secret files usually end in a newline.
func resolveSecretFiles(source *koanf.Koanf, schema *schema) error {
	var problems []error
	for _, key := range schema.secrets {
		fileKey := key + fileSuffix
		path := source.String(fileKey)
		source.Delete(fileKey)
		if path == "" {
			continue
		}
		if source.String(key) != "" {
			problems = append(problems, fmt.Errorf("%s and %s are both set: use one", key, fileKey))
			continue
		}
		content, err := os.ReadFile(path) //nolint:gosec // The operator chooses the path; reading it is the feature.
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", fileKey, err))
			continue
		}
		if err := source.Set(key, strings.TrimSpace(string(content))); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", fileKey, err))
		}
	}
	return errors.Join(problems...)
}

// withoutNulls returns tree without its null entries, at every depth. An empty
// section ("auth:" with nothing below it) reads as null in YAML and must not
// erase that section's defaults.
func withoutNulls(tree map[string]any) map[string]any {
	kept := make(map[string]any, len(tree))
	for key, value := range tree {
		switch typed := value.(type) {
		case nil:
		case map[string]any:
			kept[key] = withoutNulls(typed)
		default:
			kept[key] = value
		}
	}
	return kept
}

// decode writes the merged key tree onto config, which holds the defaults.
func decode(tree map[string]any, config any) error {
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		Result:      config,
		TagName:     tagName,
		ErrorUnused: true,
		// Start lists and maps afresh. Otherwise they are written element by
		// element into the default's memory, which the caller still holds.
		ZeroFields: true,
		// mapstructure ignores case by default. A misspelt key must be reported,
		// not silently accepted.
		MatchName:  func(key, field string) bool { return key == field },
		DecodeHook: decodeHooks(),
	})
	if err != nil {
		return err
	}
	return decoder.Decode(tree)
}
