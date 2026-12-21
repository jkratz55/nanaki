package configload

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/go-viper/mapstructure/v2"

	"github.com/jkratz55/nanaki/internal/secret"
)

// decodeHooks converts the plain values found in YAML and the environment to
// the richer types configuration structs use.
func decodeHooks() mapstructure.DecodeHookFunc {
	return mapstructure.ComposeDecodeHookFunc(
		mapstructure.DecodeHookFuncType(decodeDuration),
		mapstructure.DecodeHookFuncType(decodeSecret),
		mapstructure.DecodeHookFuncType(decodeForeign),
	)
}

// decodeDuration parses durations such as "30s". A bare number is refused:
// mapstructure would take it as nanoseconds, so "timeout: 30" would mean almost
// no time at all.
func decodeDuration(from, to reflect.Type, data any) (any, error) {
	if to != durationType || from == durationType {
		return data, nil
	}
	text, ok := data.(string)
	if !ok {
		return nil, errors.New(`want a duration with a unit, such as "30s" or "12h"`)
	}
	duration, err := time.ParseDuration(text)
	if err != nil {
		return nil, fmt.Errorf(`%q is not a duration: use a unit, such as "30s" or "12h"`, text)
	}
	return duration, nil
}

// decodeSecret wraps a string as a secret.Value. Its error does not include the
// value.
func decodeSecret(from, to reflect.Type, data any) (any, error) {
	if to != secretType || from == secretType {
		return data, nil
	}
	text, ok := data.(string)
	if !ok {
		return nil, fmt.Errorf("want a string, got a value of type %s: put quotes around it", from)
	}
	return secret.New(text), nil
}

// decodeForeign decodes types owned by other packages through JSON, which is
// the representation their own tags and custom unmarshalling are written for.
func decodeForeign(from, to reflect.Type, data any) (any, error) {
	if from == to || !isForeign(to) {
		return data, nil
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("convert to %s: %w", to, err)
	}
	target := reflect.New(to)
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target.Interface()); err != nil {
		return nil, fmt.Errorf("convert to %s: %w", to, err)
	}
	return target.Elem().Interface(), nil
}

// isForeign reports whether t is a struct declared outside Nanaki's
// configuration, recognised by its lack of koanf tags.
func isForeign(t reflect.Type) bool {
	return t.Kind() == reflect.Struct && t != secretType && !isSection(t)
}
