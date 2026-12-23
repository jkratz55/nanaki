package events

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Replicas of different versions have to understand each other during an update.
func TestEvent_JSON(t *testing.T) {
	encoded, err := json.Marshal(Event{Type: ClusterUpdated, ID: "a", ClusterID: "b"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"type": "cluster.updated", "id": "a", "teamId": "", "clusterId": "b"}`, string(encoded))
}
