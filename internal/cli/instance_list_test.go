package cli_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

func TestNewInstanceListCommand(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	found := clitest.Summary(clitest.Dragonfly())
	found.Managed, found.Stale, found.Team, found.Environment = false, true, nil, nil
	portal.Answer("GET /instances", 200, clitest.Page(clitest.Summary(clitest.Redis()), found))
	result := clitest.NewSignedInTerminal(t, portal).Run("ls")
	assert.Equal(t, ""+
		"INSTANCE     ENGINE     STATUS                VERSION  MEMORY  READY  TLS  TEAM      MANAGED\n"+
		"prod/orders  redis      ready                 8.12.2      4Gi  3/3    yes  payments  yes\n"+
		"sessions     dragonfly  ready (disconnected)  8.12.2      4Gi  3/3    yes  -         no\n", result.Out)
}

func TestNewInstanceListCommand_Filters(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("GET /instances", 200, clitest.Page[apiclient.InstanceSummary]())
	terminal := clitest.NewSignedInTerminal(t, portal)
	result := terminal.Run("instance", "list", "--engine", "redis", "--env", "prod", "--team", "search",
		"--status", "ready,failed", "--unmanaged")
	assert.Zero(t, result.Code, result.Err)
	assert.Empty(t, result.Out)
	assert.Equal(t, "No instances.\n", result.Err)
	assert.Equal(t, "engine=redis&environmentId="+clitest.EnvironmentID.String()+"&managed=false&page=1&pageSize=100"+
		"&status=ready&status=failed&teamId="+clitest.OtherTeamID.String(), portal.Only("GET /instances").Query.Encode())

	for _, flag := range []string{"--env", "--team"} {
		result := terminal.Run("instance", "list", flag, "nonsense")
		assert.Equal(t, 2, result.Code)
		assert.Regexp(t, `unknown (environment|team) "nonsense": there is (prod|payments, search)`, result.Err)
	}
}

func TestNewInstanceListCommand_ReadsAllPages(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Handle("GET /instances", func(request clitest.Request) (int, any) {
		size := map[string]int{"1": 100, "2": 100, "3": 7}[request.Query.Get("page")]
		items := make([]apiclient.InstanceSummary, size)
		for i := range items {
			items[i] = clitest.Summary(clitest.Redis())
		}
		return 200, map[string]any{"items": items, "page": 1, "pageSize": 100, "total": 207}
	})
	result := clitest.NewSignedInTerminal(t, portal).Run("instance", "list", "-o", "json")
	var list apiclient.InstanceList
	require.NoError(t, json.Unmarshal([]byte(result.Out), &list))
	assert.Len(t, list.Items, 207)
	assert.Equal(t, []int{1, 207, 207}, []int{list.Page, list.PageSize, list.Total})
	assert.Len(t, portal.Requests("GET /instances"), 3)
}
