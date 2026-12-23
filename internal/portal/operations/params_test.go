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
		{"diagnostic", engine.OperationDiagnostic, Params{Diagnostic: engine.DiagnosticInfo}, `{"diagnostic": "info"}`, nil},
		{"diagnostic of a pod", engine.OperationDiagnostic, Params{
			Diagnostic: engine.DiagnosticLogs, DiagnosticParams: engine.DiagnosticParams{Pod: "a", Container: "b", Previous: new(false)},
		}, `{"diagnostic": "logs", "pod": "a", "container": "b", "previous": false}`, nil},
		{"key of the recipient", engine.OperationRevealCredentials, Params{RecipientPublicKey: []byte("key")}, `{"recipientPublicKey": "a2V5"}`, nil},
		{"key without a use", engine.OperationRotateCredentials, Params{RecipientPublicKey: []byte("key")}, "", []string{"params.recipientPublicKey"}},
		{"which diagnostic", engine.OperationDiagnostic, Params{}, "", []string{"params.diagnostic"}},
		{"no diagnostic of a database", engine.OperationDiagnostic, Params{DB: new(0), Diagnostic: engine.DiagnosticInfo}, "", []string{"params.db"}},
		{"of another diagnostic", engine.OperationDiagnostic, Params{
			Diagnostic: engine.DiagnosticInfo, DiagnosticParams: engine.DiagnosticParams{Count: new(1)},
		}, "", []string{"params.count"}},
		{"out of range", engine.OperationDiagnostic, Params{
			Diagnostic: engine.DiagnosticSlowlog, DiagnosticParams: engine.DiagnosticParams{Count: new(129)},
		}, "", []string{"params.count"}},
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

func TestParams_CheckDiagnostic_TellsWhatIsMissing(t *testing.T) {
	assert.Equal(t, problem.FieldRequired, Params{}.checkDiagnostic()[0].Code)
	assert.Equal(t, problem.FieldRequired, Params{Diagnostic: engine.DiagnosticLogs}.checkDiagnostic()[0].Code)
	wrong := Params{Diagnostic: engine.DiagnosticPing, DiagnosticParams: engine.DiagnosticParams{Pod: "a"}}
	assert.Equal(t, problem.FieldInvalid, wrong.checkDiagnostic()[0].Code)
}
