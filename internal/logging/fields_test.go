package logging

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

// The keys are an interface to dashboards and saved searches: changing one is a
// breaking change, which is what this table is meant to make visible.
func TestInstance_AndOtherFieldKeysAreStable(t *testing.T) {
	tests := []struct {
		field zap.Field
		key   string
		value string
	}{
		{RequestID("r"), "request_id", "r"},
		{UserID("u"), "user_id", "u"},
		{Cluster("prod-eastus2"), "cluster", "prod-eastus2"},
		{InstanceID("i"), "instance_id", "i"},
		{Instance("redis", "orders-cache"), "instance", "redis/orders-cache"},
		{Engine("redis"), "engine", "redis"},
		{Pod("orders-cache-server-0"), "pod", "orders-cache-server-0"},
		{ChangeID("c"), "change_id", "c"},
		{OperationID("o"), "operation_id", "o"},
		{SessionID("s"), "session_id", "s"},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			assert.Equal(t, tt.key, tt.field.Key)
			assert.Equal(t, tt.value, tt.field.String)
		})
	}
}
