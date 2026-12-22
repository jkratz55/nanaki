package redisconn

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseClientList(t *testing.T) {
	clients := parseClientList("id=3 addr=10.0.0.1:5000 name= idle=12 flags=N cmd=client|list\nnonsense\n\nid=4 idle=x\n")
	require.Len(t, clients, 2)
	assert.Equal(t, "10.0.0.1:5000", clients[0]["addr"])
	assert.Equal(t, "client|list", clients[0]["cmd"])
	assert.Equal(t, 12*time.Second, clients[0].Idle())
	assert.Zero(t, clients[1].Idle())
}
