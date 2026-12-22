package dbtest

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/db"
)

// Catalog holds the IDs of what NewCatalog has created.
type Catalog struct {
	ClusterID     string // the cluster "kind"
	EnvironmentID string
	TeamID        string
	CostCenterID  string
	MemberID      string // of dev@example.com, who belongs to the team
	AdminID       string // of admin@example.com
}

// NewCatalog fills a database with what the specs of instancespectest refer to.
func NewCatalog(t *testing.T, store *db.Store) Catalog {
	t.Helper()
	catalog := Catalog{
		ClusterID: naming.NewID(), EnvironmentID: naming.NewID(), TeamID: naming.NewID(), CostCenterID: naming.NewID(),
		MemberID: naming.NewID(), AdminID: naming.NewID(),
	}
	Execute(t, store, `INSERT INTO clusters (id, name, display_name) VALUES ($1, 'kind', 'Kind')`, catalog.ClusterID)
	Execute(t, store, `INSERT INTO environments (id, name, display_name, cluster_id, settings) VALUES ($1, $2, 'Development', $3, $4)`,
		catalog.EnvironmentID, instancespectest.Environment, catalog.ClusterID, instancespec.DefaultEnvironmentSettings())
	Execute(t, store, `INSERT INTO teams (id, slug, name) VALUES ($1, $2, 'Payments')`, catalog.TeamID, instancespectest.Team)
	Execute(t, store, `INSERT INTO cost_centers (id, code, name) VALUES ($1, $2, 'Payments')`, catalog.CostCenterID, instancespectest.CostCenter)
	Execute(t, store, `INSERT INTO users (id, email, is_admin) VALUES ($1, 'dev@example.com', false), ($2, 'admin@example.com', true)`,
		catalog.MemberID, catalog.AdminID)
	Execute(t, store, `INSERT INTO team_members (team_id, user_id, role) VALUES ($1, $2, 'member')`, catalog.TeamID, catalog.MemberID)
	return catalog
}

// Execute runs a statement on a connection of its own.
func Execute(t *testing.T, store *db.Store, statement string, arguments ...any) {
	t.Helper()
	connection, err := store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	_, err = connection.Exec(t.Context(), statement, arguments...)
	require.NoError(t, err, statement)
}
