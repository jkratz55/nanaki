package redisconn

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fixture reads the output of a real server.
func fixture(t *testing.T, name string) Info {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "..", "test", "fixtures", "info", name+".txt"))
	require.NoError(t, err)
	return ParseInfo(string(text))
}

func TestParseInfo_ReadsEveryServer(t *testing.T) {
	for name, tt := range map[string]struct {
		versionKey string
		version    string
		keys       int64
	}{
		"redis-7.2-master":     {"redis_version", "7.2.17", 2},
		"redis-8.12-master":    {"redis_version", "8.12.2", 2},
		"dragonfly-2.2-master": {"dragonfly_version", "df-v2.2.1", 1},
	} {
		t.Run(name, func(t *testing.T) {
			info := fixture(t, name)
			assert.Equal(t, tt.version, info["server"][tt.versionKey])
			assert.Equal(t, tt.keys, info.Keys())
			assert.Positive(t, info.Int("memory", "used_memory"))
			assert.Positive(t, info.Float("cpu", "used_cpu_user"), "Dragonfly spells the section differently")
			assert.Positive(t, info.Int("clients", "connected_clients"))
			assert.EqualValues(t, 1, info.Int("replication", "connected_slaves"))
		})
	}
}

func TestParseInfo_ToleratesNonsense(t *testing.T) {
	info := ParseInfo("before:any section\r\n# Server\r\nno colon\r\nkey:a:b\r\n\r\n# Empty\r\n")
	assert.Equal(t, Info{"server": {"key": "a:b"}, "empty": {}}, info)
	assert.Zero(t, info.Int("server", "key"))
	assert.Zero(t, info.Float("nowhere", "key"))
	assert.Zero(t, info.Keys())
}

func TestInfo_Replication_ReadsEveryServer(t *testing.T) {
	for name, want := range map[string]Replication{
		"redis-7.2-master":      {Role: RoleMaster, Offset: 144},
		"redis-7.2-replica":     {Role: RoleReplica, LinkUp: true, Offset: 144},
		"redis-8.12-master":     {Role: RoleMaster, Offset: 130},
		"redis-8.12-replica":    {Role: RoleReplica, LinkUp: true, Offset: 130},
		"dragonfly-2.2-master":  {Role: RoleMaster},
		"dragonfly-2.2-replica": {Role: RoleReplica, LinkUp: true, Offset: 3},
	} {
		assert.Equal(t, want, fixture(t, name).Replication(), name)
	}
}

// A replica that is still copying the data set cannot take over.
func TestInfo_Replication_LinkIsDownDuringTheFirstCopy(t *testing.T) {
	copying := ParseInfo("# Replication\nrole:slave\nmaster_link_status:up\nmaster_sync_in_progress:1\n")
	assert.False(t, copying.Replication().LinkUp)
	assert.Equal(t, Replication{}, ParseInfo("").Replication())
}
