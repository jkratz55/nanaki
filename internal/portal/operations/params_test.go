package operations

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/engine"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func TestParams_Encode(t *testing.T) {
	tests := []struct {
		name   string
		kind   engine.Operation
		params Params
		want   string   // the document
		wrong  []string // fields
	}{
		{"nothing", engine.OperationRestart, Params{}, `{}`, nil},
		{"all databases", engine.OperationFlush, Params{}, `{}`, nil},
		{"database 0 is one like the others", engine.OperationFlush, Params{DB: new(0)}, `{"db": 0}`, nil},
		{"last database", engine.OperationFlush, Params{DB: new(15)}, `{"db": 15}`, nil},
		{"no such database", engine.OperationFlush, Params{DB: new(16)}, "", []string{"params.db"}},
		{"negative", engine.OperationFlush, Params{DB: new(-1)}, "", []string{"params.db"}},
		{"of another kind", engine.OperationRestart, Params{DB: new(0), Pod: "a"}, "", []string{"params.db", "params.pod"}},
		{"of a diagnostic", engine.OperationFlush, Params{DB: new(99), Previous: new(false)}, "", []string{"params.previous"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			document, err := tt.params.encode(tt.kind)
			if tt.wrong == nil {
				require.NoError(t, err)
				assert.JSONEq(t, tt.want, string(document))
				return
			}
			var invalid *problem.Error
			require.ErrorAs(t, err, &invalid)
			var fields []string
			for _, field := range invalid.Fields {
				fields = append(fields, field.Field)
			}
			assert.Equal(t, tt.wrong, fields)
		})
	}
}
