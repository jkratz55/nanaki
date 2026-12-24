package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/secret"
)

const (
	loginPath = "/auth/login"

	// attemptCookieAge is longer than loginTTL, so that somebody who was too slow is
	// recognised, and sent to the identity provider again without having to ask.
	attemptCookieAge = time.Hour
)

// LoginHandler signs browsers in and out (SPEC §13.3.1).
type LoginHandler struct {
	store    *db.Store
	provider *Provider
	users    *users
	sessions *sessions
	logger   *zap.Logger
}

// NewLoginHandler returns a LoginHandler that creates sessions for authenticator.
func NewLoginHandler(store *db.Store, authenticator *Authenticator) *LoginHandler {
	return &LoginHandler{
		store: store, provider: authenticator.provider, users: authenticator.users, sessions: authenticator.sessions,
		logger: authenticator.logger,
	}
}

// Register adds the routes to group, whose prefix is /auth. The middleware
// authenticate is applied to signing out.
func (h *LoginHandler) Register(group *echo.Group, authenticate echo.MiddlewareFunc) {
	group.GET("/login", h.login)
	group.GET("/callback", h.callback)
	group.POST("/logout", h.logout, authenticate)
}

// loginAttempt holds the secrets of one login.
type loginAttempt struct {
	state    string       // comes back with the browser
	nonce    string       // comes back in the ID token
	verifier secret.Value // proves to the provider that both requests are ours (PKCE)
}

// login sends the browser to the identity provider.
func (h *LoginHandler) login(c *echo.Context) error {
	attempt := loginAttempt{state: randomToken(), nonce: randomToken(), verifier: secret.New(randomToken())}
	err := h.store.InsertLoginState(c.Request().Context(), dbgen.InsertLoginStateParams{
		State: attempt.state, Nonce: attempt.nonce, CodeVerifier: attempt.verifier.Reveal(),
		ReturnTo: SafeReturnTo(c.QueryParam("returnTo")), ExpiresAt: h.sessions.clock.Now().Add(loginTTL),
	})
	if err != nil {
		return err
	}
	c.SetCookie(h.attemptCookie(attempt.state, int(attemptCookieAge.Seconds())))
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return c.Redirect(http.StatusFound, h.provider.signInURL(attempt))
}

// attemptCookie returns the cookie that ties a login to the browser that started it.
// Without it, somebody could make another person's browser finish a login of their own,
// and that person would then work in the wrong account. The name differs between
// logins, because several tabs may sign in at the same time.
func (h *LoginHandler) attemptCookie(state string, maxAge int) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // Secure is off only in devMode; the configuration sees to that.
		Name: h.sessions.settings.CookieName + "_login_" + state[:min(len(state), 12)], Value: state, Path: "/auth", MaxAge: maxAge,
		HttpOnly: true, Secure: h.sessions.settings.SecureCookie, SameSite: http.SameSiteLaxMode,
	}
}

// callback receives the browser back from the identity provider.
func (h *LoginHandler) callback(c *echo.Context) error {
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	ctx, state := c.Request().Context(), c.QueryParam("state")
	logger := logging.FromContext(ctx, h.logger)
	if !h.startedHere(c, state) {
		logger.Warn("login refused: this browser did not start it")
		return showProblem(c, http.StatusBadRequest, problemUnknownLogin)
	}
	c.SetCookie(h.attemptCookie(state, -1))

	attempt, err := h.store.TakeLoginState(ctx, state)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !attempt.ExpiresAt.After(h.sessions.clock.Now())) {
		return c.Redirect(http.StatusFound, loginPath+"?returnTo="+url.QueryEscape(SafeReturnTo(attempt.ReturnTo)))
	}
	if err != nil {
		return err
	}
	if problem := c.QueryParam("error"); problem != "" {
		logger.Warn("identity provider refused the login",
			zap.String("reason", problem), zap.String("description", c.QueryParam("error_description")))
		return showProblem(c, http.StatusForbidden, problemRefused)
	}
	claims, idToken, err := h.provider.redeem(ctx, c.QueryParam("code"), attempt.CodeVerifier, attempt.Nonce)
	if err != nil {
		logger.Error("login failed", zap.Error(err))
		return showProblem(c, http.StatusBadGateway, problemProvider)
	}
	token, err := h.signIn(ctx, claims, idToken, originOf(c))
	refusals := map[error]problem{errAccountConflict: problemConflict, errUnverifiedEmail: problemUnverified}
	for reason, text := range refusals {
		if errors.Is(err, reason) {
			logger.Warn("login refused", zap.Error(err), zap.String("subject", claims.Subject))
			return showProblem(c, http.StatusForbidden, text)
		}
	}
	if err != nil {
		return err
	}
	c.SetCookie(h.sessions.cookie(token))
	return c.Redirect(http.StatusFound, attempt.ReturnTo)
}

// startedHere reports whether the browser has the cookie of the login it brings back.
func (h *LoginHandler) startedHere(c *echo.Context, state string) bool {
	if state == "" {
		return false
	}
	cookie, err := c.Cookie(h.attemptCookie(state, 0).Name)
	return err == nil && subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) == 1
}

// signIn starts a session and returns the value for its cookie.
func (h *LoginHandler) signIn(ctx context.Context, claims Claims, idToken string, origin audit.Origin) (token string, err error) {
	entry := audit.Entry{
		Actor: audit.Actor{Email: claims.Email}, Action: "login", Target: audit.Target{Type: "user", Name: claims.Email},
		Origin: origin,
	}
	err = h.store.WithTx(ctx, func(tx *db.Tx) error {
		user, err := h.users.resolve(ctx, tx, claims)
		if err != nil {
			return err
		}
		if token, err = h.sessions.create(ctx, tx, user.ID, idToken); err != nil {
			return err
		}
		entry.Actor.UserID, entry.Target.ID = user.ID, user.ID
		return audit.Record(ctx, tx, entry)
	})
	if errors.Is(err, errAccountConflict) || errors.Is(err, errUnverifiedEmail) {
		return "", errors.Join(err, audit.RecordFailure(ctx, h.store, entry, audit.Denied))
	}
	return token, err
}

// logout ends the session and says where the browser must go to end the one with the
// identity provider too.
func (h *LoginHandler) logout(c *echo.Context) error {
	caller, ok := CallerFrom(c.Request().Context())
	if !ok || caller.session == nil {
		return ErrUnauthenticated // An access token cannot be signed out.
	}
	ctx := c.Request().Context()
	idToken, err := db.InTx(ctx, h.store, func(tx *db.Tx) (string, error) {
		idToken, err := tx.DeleteSession(ctx, caller.session)
		if err != nil {
			return "", err
		}
		// Any replica can have event streams of this session.
		return idToken, events.Publish(ctx, tx, events.Event{Type: events.SessionEnded, ID: caller.Key()})
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) { // Another tab may have been faster.
		return err
	}
	c.SetCookie(h.sessions.cookie(""))
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return c.JSON(http.StatusOK, map[string]string{"logoutUrl": h.provider.signOutURL(idToken)})
}

func originOf(c *echo.Context) audit.Origin {
	return audit.NewOrigin(c.Response().Header().Get(echo.HeaderXRequestID), c.RealIP(), c.Request().UserAgent())
}
