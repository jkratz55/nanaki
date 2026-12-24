package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/jobs"
	"github.com/jkratz55/nanaki/internal/secret"
)

// csrfHeader carries the session's token on requests that change something. Other
// sites can make a browser send the cookie, but not this header.
const csrfHeader = "X-CSRF-Token"

// Reasons for refusing a request.
var (
	ErrUnauthenticated = errors.New("no valid session or access token")
	ErrCSRF            = errors.New("the header " + csrfHeader + " is missing or wrong")
)

// Authenticator finds out who has made a request.
type Authenticator struct {
	provider *Provider
	users    *users
	sessions *sessions
	logger   *zap.Logger
}

// NewAuthenticator returns an Authenticator for callers that provider knows.
func NewAuthenticator(
	provider *Provider, store *db.Store, settings config.AuthConfig, now clock.Clock, logger *zap.Logger,
) *Authenticator {
	logger = logger.Named("auth")
	return &Authenticator{
		provider: provider,
		users:    newUsers(store, settings.BootstrapAdmins, now, logger),
		sessions: &sessions{store: store, settings: settings.Session, clock: now},
		logger:   logger,
	}
}

// Authenticate returns the caller, or ErrUnauthenticated. Any other error means that
// the answer is not known.
//
// An access token takes precedence over a session, even if it is not valid.
func (a *Authenticator) Authenticate(ctx context.Context, request *http.Request) (Caller, error) {
	return a.identify(ctx, request, a.sessions.find)
}

// Recheck is Authenticate for a request that takes long, during which access can end or
// change. It does not count as a use of the session. Otherwise, a page that somebody has
// left open would keep them signed in.
func (a *Authenticator) Recheck(ctx context.Context, request *http.Request) (Caller, error) {
	return a.identify(ctx, request, func(ctx context.Context, token string) (Caller, error) {
		caller, _, err := a.sessions.look(ctx, token)
		return caller, err
	})
}

func (a *Authenticator) identify(
	ctx context.Context, request *http.Request, find func(ctx context.Context, token string) (Caller, error),
) (Caller, error) {
	if token, found := bearerToken(request); found {
		return a.authenticateBearer(ctx, token)
	}
	cookie, err := request.Cookie(a.sessions.settings.CookieName)
	if err != nil || cookie.Value == "" {
		return Caller{}, ErrUnauthenticated
	}
	return find(ctx, cookie.Value)
}

func bearerToken(request *http.Request) (token string, found bool) {
	scheme, token, _ := strings.Cut(request.Header.Get(echo.HeaderAuthorization), " ")
	return strings.TrimSpace(token), strings.EqualFold(scheme, "bearer")
}

func (a *Authenticator) authenticateBearer(ctx context.Context, token string) (Caller, error) {
	logger := logging.FromContext(ctx, a.logger)
	claims, err := a.provider.verifyBearer(ctx, token)
	if err != nil {
		// Usually expired. The caller learns no more than that it is not valid.
		logger.Info("access token refused", zap.Error(err))
		return Caller{}, ErrUnauthenticated
	}
	identity, err := a.users.identify(ctx, claims)
	if errors.Is(err, errAccountConflict) || errors.Is(err, errUnverifiedEmail) {
		logger.Warn("access token refused", zap.Error(err), zap.String("subject", claims.Subject))
		return Caller{}, ErrUnauthenticated
	}
	if err != nil {
		return Caller{}, err
	}
	return Caller{Identity: identity}, nil
}

// Middleware refuses requests without a known caller, and requests that change
// something without the session's CSRF token. It does both, so that no route can have
// one without the other. Handlers get the caller from CallerFrom.
func (a *Authenticator) Middleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		request := c.Request()
		caller, err := a.Authenticate(request.Context(), request)
		if err != nil {
			return err
		}
		if caller.Via == ViaSession && !isSafe(request.Method) && !hasCSRFToken(request, caller) {
			return ErrCSRF
		}
		c.SetRequest(request.WithContext(withCaller(request.Context(), caller)))
		return next(c)
	}
}

// isSafe reports whether requests with this method change nothing. Unknown methods
// count as unsafe.
func isSafe(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func hasCSRFToken(request *http.Request, caller Caller) bool {
	sent := request.Header.Get(csrfHeader)
	return !caller.CSRFToken.IsEmpty() && caller.CSRFToken.Equal(secret.New(sent))
}

// CleanupJob returns the job that deletes expired sessions and abandoned logins.
func (a *Authenticator) CleanupJob() jobs.Job {
	return jobs.Job{Name: "session-cleanup", Every: cleanupInterval, Singleton: true, Run: a.sessions.cleanUp}
}
