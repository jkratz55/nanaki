package httpapi

import (
	"slices"

	"github.com/labstack/echo/v5"

	"github.com/jkratz55/nanaki/api/openapi"
	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// publicOperation is the only one that needs no caller: the CLI asks it how to sign in.
const publicOperation = "getAuthConfig"

// revealOperation hands out passwords and has a limit of its own.
const revealOperation = "revealInstanceCredentials"

// laterOperations are in the contract but do not exist yet (SPEC §21). The operation
// streamEvents is not among them, because no route is generated for it.
var laterOperations = []string{
	// WP-53
	"listInstanceActivity", "listAuditEntries", "getDragonflyLicense",
}

// later stands for the operations that do not exist yet. Its methods must not be called.
type later struct {
	apigen.StrictServerInterface
}

// api is the handler of all operations. Each group has its own type; their methods
// hide those of later, which are nested more deeply.
type api struct {
	later
	*sessionHandler
	*catalogHandler
	*teamsHandler
	*clustersHandler
	*environmentsHandler
	*versionsHandler
	*costCentersHandler
	*configKeysHandler
	*usersHandler
	*instancesHandler
	*provisioningHandler
	*changeRequestsHandler
	*metricsHandler
	*gitOpsHandler
	*operationsHandler
	*credentialsHandler
}

// newAPI returns the API. Requests that wait for something give up once stopping is closed.
func newAPI(settings config.Config, dependencies Dependencies, stopping <-chan struct{}) api {
	store := dependencies.Store
	allowed := &access{policy: authz.NewPolicy(settings.GitOps.AllowSelfApproval), store: store}
	shown := &instancesHandler{store: store, access: allowed, gitOps: settings.GitOps}
	provisioner := instances.NewProvisioner(settings.Dragonfly)
	changes := &changeRequestsHandler{
		store: store, access: allowed, provisioner: provisioner, applyWarningAfter: settings.GitOps.ApplyWarningAfter, clock: clock.System{},
	}
	operated := &operationsHandler{store: store, access: allowed, events: dependencies.Events, stopping: stopping}
	return api{
		sessionHandler:      &sessionHandler{store: store, oidc: settings.Auth.OIDC},
		catalogHandler:      &catalogHandler{store: store},
		teamsHandler:        &teamsHandler{store: store, access: allowed},
		clustersHandler:     &clustersHandler{store: store, access: allowed},
		environmentsHandler: &environmentsHandler{store: store, access: allowed},
		versionsHandler:     &versionsHandler{store: store, access: allowed},
		costCentersHandler:  &costCentersHandler{store: store, access: allowed},
		configKeysHandler:   &configKeysHandler{store: store, access: allowed},
		usersHandler:        &usersHandler{store: store, access: allowed},
		instancesHandler:    shown,
		provisioningHandler: &provisioningHandler{
			store: store, access: allowed, provisioner: provisioner, instances: shown, changes: changes,
		},
		changeRequestsHandler: changes,
		metricsHandler: &metricsHandler{
			store: store, access: allowed, interval: settings.Agents.MetricsInterval, clock: clock.System{},
		},
		gitOpsHandler:      &gitOpsHandler{store: store, access: allowed, settings: settings.GitOps},
		operationsHandler:  operated,
		credentialsHandler: &credentialsHandler{store: store, access: allowed, operations: operated},
	}
}

// registerAPI adds a route for every operation of the contract. All but one get the
// middleware that finds out who is calling, so that a new operation cannot lack it by
// mistake.
func registerAPI(router *echo.Echo, handler api, authenticate echo.MiddlewareFunc) error {
	contract, err := openapi.Document()
	if err != nil {
		return err
	}
	validate := validateRequests(contract)
	limit := apiLimit.middleware(byCaller)
	chains := map[string][]echo.MiddlewareFunc{}
	for _, path := range contract.Paths.Map() {
		for _, operation := range path.Operations() {
			id := operation.OperationID
			switch {
			case id == publicOperation:
				chains[id] = []echo.MiddlewareFunc{validate}
			case id == revealOperation:
				chains[id] = []echo.MiddlewareFunc{authenticate, limit, revealLimit.middleware(byUser), validate}
			case slices.Contains(laterOperations, id):
				chains[id] = []echo.MiddlewareFunc{authenticate, limit, doesNotExistYet}
			default:
				chains[id] = []echo.MiddlewareFunc{authenticate, limit, validate}
			}
		}
	}
	apigen.RegisterHandlersWithOptions(router, apigen.NewStrictHandler(handler, nil),
		apigen.RegisterHandlersOptions{BaseURL: basePath, OperationMiddlewares: chains})
	return nil
}

// doesNotExistYet answers instead of a handler.
func doesNotExistYet(echo.HandlerFunc) echo.HandlerFunc {
	return func(*echo.Context) error { return echo.ErrNotFound }
}
