package stack

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

// Suite is what all tests share.
type Suite struct {
	*Stack

	Developer     *User // owner of the team payments
	Administrator *User

	// Run is part of the names of all instances: a run must not trip over what an earlier one
	// has left behind.
	Run string

	environment apiclient.CatalogEnvironment
	teamID      apiclient.ID
	costCenter  apiclient.ID
}

var shared *Suite

// Main starts everything, runs the tests and stops everything. Without a stack there is nothing
// to test, so that "go test ./..." can include the package.
func Main(m *testing.M) int {
	directory := os.Getenv("E2E_DIR")
	if directory == "" {
		fmt.Fprintln(os.Stderr, "skipped: run the end-to-end tests with \"make test-e2e\"")
		return 0
	}
	// Otherwise the Portal would be left running.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	shared, err = newSuite(ctx, directory)
	if shared != nil {
		defer shared.Close()
		context.AfterFunc(ctx, shared.Close)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "start the stack:", err)
		return 1
	}
	return m.Run()
}

// Use returns what the tests share.
func Use(t *testing.T) *Suite {
	t.Helper()
	require.NotNil(t, shared)
	return shared
}

func newSuite(ctx context.Context, directory string) (*Suite, error) {
	// The tokens of the test users do not belong to the settings of whoever runs the tests.
	if err := os.Setenv("XDG_CONFIG_HOME", filepath.Join(directory, "config")); err != nil {
		return nil, err
	}
	started, err := Start(ctx, directory)
	s := &Suite{Stack: started, Run: strconv.FormatInt(time.Now().Unix()%(36*36*36*36), 36)}
	if err != nil {
		return s, err
	}
	if s.Developer, err = s.SignIn(ctx, "dev@example.com", "dev"); err != nil {
		return s, err
	}
	if s.Administrator, err = s.SignIn(ctx, "admin@example.com", "admin"); err != nil {
		return s, err
	}
	return s, s.ReadCatalog(ctx)
}

// ReadCatalog finds out the IDs of the environment and so on, which are new after the database
// was replaced.
func (s *Suite) ReadCatalog(ctx context.Context) error {
	environments, err := portal.Read[apiclient.CatalogEnvironmentList](s.Developer.ListCatalogEnvironments(ctx))
	if err != nil {
		return err
	}
	me, err := portal.Read[apiclient.Me](s.Developer.GetMe(ctx))
	if err != nil {
		return err
	}
	costCenters, err := portal.Read[apiclient.CatalogCostCenterList](s.Developer.ListCatalogCostCenters(ctx))
	if err != nil {
		return err
	}
	if len(environments.Value.Items) != 1 || len(me.Value.Teams) != 1 || len(costCenters.Value.Items) == 0 {
		return errors.New("the catalog is not that of deploy/dev/cluster/catalog.yaml")
	}
	s.environment, s.teamID, s.costCenter = environments.Value.Items[0], me.Value.Teams[0].ID, costCenters.Value.Items[0].ID
	return nil
}

// ChangeSettings changes the settings of the environment and returns a function that restores
// them. Tests that run at the same time would notice, so only one that runs alone may do it.
func (s *Suite) ChangeSettings(t *testing.T, change func(settings map[string]any)) (restore func()) {
	t.Helper()
	path := "/admin/environments/" + s.environment.ID.String()
	read := func(ctx context.Context) (settings map[string]any, etag string) {
		var environment struct {
			Settings map[string]any `json:"settings"`
			ETag     string         `json:"etag"`
		}
		require.NoError(t, s.Administrator.Call(ctx, "GET", path, nil, &environment))
		return environment.Settings, environment.ETag
	}
	write := func(ctx context.Context, settings map[string]any) {
		_, etag := read(ctx)
		require.NoError(t, s.Administrator.Replace(ctx, path, etag, map[string]any{"settings": settings}))
	}
	before, _ := read(t.Context())
	changed, _ := read(t.Context())
	change(changed)
	write(t.Context(), changed)
	isRestored := false
	restore = func() {
		if !isRestored {
			isRestored = true
			write(context.WithoutCancel(t.Context()), before)
		}
	}
	t.Cleanup(restore)
	return restore
}

// Provision submits a request, and deletes the instance when the test ends. It does not wait for
// anything.
func (s *Suite) Provision(t *testing.T, request apiclient.CreateInstanceRequest) *Instance {
	t.Helper()
	request.Name += "-" + s.Run
	created, err := s.TryProvision(t.Context(), request)
	require.NoError(t, err)
	return s.Track(t, created)
}

// Track returns the instance that TryProvision has created, and deletes it at the end.
func (s *Suite) Track(t *testing.T, created apiclient.InstanceChange) *Instance {
	t.Helper()
	i := &Instance{
		ID: created.Instance.ID, Name: created.Instance.Name, Engine: created.Instance.Engine, Creation: created.ChangeRequest.ID, suite: s,
	}
	t.Cleanup(func() { i.cleanUp(t) })
	return i
}

// TryProvision is Provision for a request that may be refused, with exactly the given name.
func (s *Suite) TryProvision(ctx context.Context, request apiclient.CreateInstanceRequest) (apiclient.InstanceChange, error) {
	request.EnvironmentID, request.TeamID, request.CostCenterID = s.environment.ID, s.teamID, s.costCenter
	created, err := portal.Read[apiclient.InstanceChange](s.Developer.CreateInstance(ctx, request))
	return created.Value, err
}

// Adopt returns an instance that Nanaki has discovered.
func (s *Suite) Adopt(t *testing.T, name string, patience time.Duration) *Instance {
	t.Helper()
	i := &Instance{Name: name, suite: s}
	Await(t, patience, name+" is discovered", func(ctx context.Context) error {
		found, err := portal.Read[apiclient.InstanceList](s.Administrator.ListInstances(ctx, &apiclient.ListInstancesParams{Name: &name}))
		if err != nil {
			return err
		}
		if len(found.Value.Items) != 1 {
			return fmt.Errorf("there are %d", len(found.Value.Items))
		}
		i.ID, i.Engine = found.Value.Items[0].ID, found.Value.Items[0].Engine
		return nil
	})
	return i
}

// AwaitChange waits until a change request has a status. If it gets another final one, the test
// fails.
func (s *Suite) AwaitChange(t *testing.T, id apiclient.ID, status apiclient.ChangeRequestStatus) apiclient.ChangeRequest {
	t.Helper()
	var change apiclient.ChangeRequest
	Await(t, patienceApplied, fmt.Sprintf("the change is %s", status), func(ctx context.Context) error {
		found, err := portal.Read[apiclient.ChangeRequest](s.Administrator.GetChangeRequest(ctx, id))
		if err != nil {
			return err
		}
		change = found.Value
		if change.Status != status {
			return fmt.Errorf("it is %s", change.Status)
		}
		return nil
	})
	return change
}

// Redis sends a command like an application in another namespace, and returns the answer.
func (s *Suite) Redis(ctx context.Context, access Access, command string) (string, error) {
	return s.Shell(ctx, Applications, access.Command()+" "+command+" 2>&1 || true")
}

// Await looks every second whether something is as it should be, and fails the test with the
// last reason if it does not get there in time.
func Await(t *testing.T, patience time.Duration, what string, check func(ctx context.Context) error) {
	t.Helper()
	began := time.Now()
	for {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		err := check(ctx)
		cancel()
		if err == nil {
			t.Logf("%s, after %s", what, time.Since(began).Round(time.Second))
			return
		}
		if time.Since(began) > patience {
			t.Fatalf("not within %s: %s: %v", patience, what, err)
		}
		select {
		case <-t.Context().Done():
			t.Fatalf("interrupted while waiting: %s: %v", what, err)
		case <-time.After(time.Second):
		}
	}
}
