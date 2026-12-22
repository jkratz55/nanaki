package catalog

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
)

// compareSettings returns a detail for every setting that differs, such as
// settings.redis.maxMemoryMb. The values are written as JSON. Settings contain no
// secrets.
func compareSettings(before, after instancespec.EnvironmentSettings) ([]audit.Detail, error) {
	old, err := flattenSettings(before)
	if err != nil {
		return nil, err
	}
	current, err := flattenSettings(after)
	if err != nil {
		return nil, err
	}
	paths := maps.Clone(old)
	maps.Copy(paths, current)
	var differences []audit.Detail
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		if old[path] != current[path] {
			differences = append(differences, audit.Change(path, old[path], current[path]))
		}
	}
	return differences, nil
}

// flattenSettings returns the JSON of every value that is not an object, by its path.
func flattenSettings(settings instancespec.EnvironmentSettings) (map[string]string, error) {
	document, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	return values, flatten("settings", document, values)
}

func flatten(path string, document json.RawMessage, values map[string]string) error {
	var object map[string]json.RawMessage
	if document[0] != '{' {
		values[path] = string(document)
		return nil
	}
	if err := json.Unmarshal(document, &object); err != nil {
		return err
	}
	for key, value := range object {
		if err := flatten(path+"."+key, value, values); err != nil {
			return err
		}
	}
	return nil
}
