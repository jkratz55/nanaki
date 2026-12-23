package cli_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/clitest"
)

// portalWith returns a Portal with one instance and what is needed to change it.
func portalWith(t *testing.T, instance apiclient.InstanceDetail) *clitest.Portal {
	t.Helper()
	portal := clitest.NewPortal(t)
	portal.Answer("GET /instances", 200, clitest.Page(clitest.Summary(instance)))
	portal.Answer("GET /instances/"+instance.ID.String(), 200, instance)
	portal.Answer("GET /catalog/environments", 200, clitest.Page(clitest.Environment()))
	portal.Answer("GET /teams", 200, clitest.Page(clitest.Team(clitest.TeamID, "payments"), clitest.Team(clitest.OtherTeamID, "search")))
	portal.Answer("GET /catalog/cost-centers", 200, clitest.Page(clitest.CostCenter()))
	return portal
}

func TestFindInstance(t *testing.T) {
	tests := map[string]string{
		"prod/orders":               "environment=prod&name=orders&pageSize=100",
		"orders":                    "name=orders&pageSize=100",
		clitest.InstanceID.String(): "",
	}
	for reference, query := range tests {
		portal := portalWith(t, clitest.Redis())
		result := clitest.NewSignedInTerminal(t, portal).Run("instance", "get", reference)
		assert.Zero(t, result.Code, result.Err)
		assert.Contains(t, result.Out, "prod/orders")
		if query == "" {
			assert.Empty(t, portal.Requests("GET /instances"))
		} else {
			assert.Equal(t, query, portal.Only("GET /instances").Query.Encode())
		}
	}
}

func TestFindInstance_AsksForTheIDIfTheNameIsNotEnough(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	other := clitest.Summary(clitest.Redis())
	other.ID, other.Managed, other.Namespace, other.Environment = uuid.New(), false, "legacy", nil
	portal.Answer("GET /instances", 200, clitest.Page(clitest.Summary(clitest.Redis()), other))
	result := clitest.NewSignedInTerminal(t, portal).Run("instance", "delete", "orders", "--yes")
	assert.Equal(t, 2, result.Code)
	assert.Contains(t, result.Err, clitest.InstanceID.String()+" (prod/orders, managed, namespace redis in cluster aks-prod)")
	assert.Contains(t, result.Err, other.ID.String()+" (orders, unmanaged, namespace legacy in cluster aks-prod)")
}

func TestFindInstance_SaysThatThereIsNone(t *testing.T) {
	portal := portalWith(t, clitest.Redis())
	portal.Answer("GET /instances", 200, clitest.Page[apiclient.InstanceSummary]())
	portal.Refuse("GET /instances/"+clitest.InstanceID.String(), 404, "not_found", "There is no such instance.")
	terminal := clitest.NewSignedInTerminal(t, portal)
	for _, reference := range []string{"prod/orders", clitest.InstanceID.String()} {
		assert.Equal(t, 3, terminal.Run("instance", "get", reference).Code)
	}
	for _, reference := range []string{"/orders", "prod/", ""} {
		assert.Equal(t, 2, terminal.Run("instance", "get", reference).Code, reference)
	}
}
