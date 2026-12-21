package instancespec

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// CanonicalJSON serialises spec in its one canonical form: the field order of
// the struct, sorted map keys, no insignificant whitespace, no HTML escaping.
//
// It must be used wherever two specs are compared or a spec is written to Git.
// json.Marshal is not a substitute: it escapes <, > and &. A spec read from
// PostgreSQL has to pass through the struct and this function first, because
// jsonb does not preserve key order.
func CanonicalJSON(spec InstanceSpec) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(spec); err != nil {
		return nil, fmt.Errorf("serialise instance spec: %w", err)
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}
