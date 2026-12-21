package configload

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/jkratz55/nanaki/internal/secret"
)

const (
	// tagName is the struct tag that holds a field's key.
	tagName = "koanf"
	// fileSuffix turns a secret's key into the key of the file that holds it.
	fileSuffix = "File"
)

var (
	durationType = reflect.TypeFor[time.Duration]()
	secretType   = reflect.TypeFor[secret.Value]()
)

// schema lists the keys a configuration struct accepts. It is derived from the
// struct by reflection, so that keys are declared in exactly one place.
type schema struct {
	// byEnvironmentName maps the lower-cased key path to the setting, which is
	// how environment variables are matched.
	byEnvironmentName map[string]setting
	// secrets holds the key paths of all secret.Value fields.
	secrets []string
}

// setting is one key that can hold a value.
type setting struct {
	key       string       // full path, such as "auth.oidc.clientId"
	valueType reflect.Type // type of the struct field, with pointers removed
}

// newSchema derives the schema of config, which must be a struct.
func newSchema(config any) (*schema, error) {
	configType := reflect.TypeOf(config)
	if configType == nil || configType.Kind() != reflect.Struct {
		return nil, fmt.Errorf("want a struct, got %T", config)
	}
	s := &schema{byEnvironmentName: make(map[string]setting)}
	if err := s.addStruct(configType, ""); err != nil {
		return nil, err
	}
	return s, nil
}

// addStruct registers every field of structType below prefix.
func (s *schema) addStruct(structType reflect.Type, prefix string) error {
	var problems []error
	for field := range structType.Fields() {
		if !field.IsExported() {
			continue
		}
		name := field.Tag.Get(tagName)
		if name == "" {
			problems = append(problems, fmt.Errorf("field %s.%s has no %s tag", structType, field.Name, tagName))
			continue
		}
		problems = append(problems, s.addField(field.Type, prefix+name))
	}
	return errors.Join(problems...)
}

// addField registers the field at key, descending into nested sections.
func (s *schema) addField(fieldType reflect.Type, key string) error {
	if fieldType.Kind() == reflect.Pointer {
		fieldType = fieldType.Elem()
	}
	if isSection(fieldType) {
		return s.addStruct(fieldType, key+keySeparator)
	}
	if err := s.addSetting(setting{key: key, valueType: fieldType}); err != nil {
		return err
	}
	if fieldType != secretType {
		return nil
	}
	s.secrets = append(s.secrets, key)
	return s.addSetting(setting{key: key + fileSuffix, valueType: reflect.TypeFor[string]()})
}

// addSetting registers one key, refusing two that differ only in case, since
// environment variables could not tell them apart.
func (s *schema) addSetting(added setting) error {
	name := strings.ToLower(added.key)
	if existing, ok := s.byEnvironmentName[name]; ok {
		return fmt.Errorf("keys %q and %q are indistinguishable as environment variables", existing.key, added.key)
	}
	s.byEnvironmentName[name] = added
	return nil
}

// isSection reports whether t is a nested configuration struct, as opposed to a
// value. Structs without koanf tags belong to other packages and count as values.
func isSection(t reflect.Type) bool {
	if t.Kind() != reflect.Struct || t == secretType {
		return false
	}
	for field := range t.Fields() {
		if _, tagged := field.Tag.Lookup(tagName); tagged {
			return true
		}
	}
	return false
}
