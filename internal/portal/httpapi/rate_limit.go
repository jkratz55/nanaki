package httpapi

import (
	"errors"
	"math"
	"strconv"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"github.com/jkratz55/nanaki/internal/portal/auth"
)

// errRateLimited means that the client has to wait. The header Retry-After says how long.
var errRateLimited = errors.New("too many requests")

// rateLimit is how many requests a client may make. Every replica counts for itself:
// the limits are there to blunt abuse and not to be fair (SPEC §17.7).
type rateLimit struct {
	perSecond float64
	burst     int
}

// Limits of SPEC §17.7.
var (
	loginLimit = rateLimit{perSecond: 10.0 / 60, burst: 10} // per address
	apiLimit   = rateLimit{perSecond: 50, burst: 100}       // per session or user

	revealLimit = rateLimit{perSecond: 10.0 / 60, burst: 10} // per user
)

// middleware enforces the limit for each client, whom identify tells apart.
func (l rateLimit) middleware(identify func(c *echo.Context) (string, error)) echo.MiddlewareFunc {
	return middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		IdentifierExtractor: identify,
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
			Rate: l.perSecond, Burst: l.burst,
		}),
		ErrorHandler: func(_ *echo.Context, err error) error { return err },
		DenyHandler: func(c *echo.Context, _ string, _ error) error {
			c.Response().Header().Set(echo.HeaderRetryAfter, strconv.Itoa(int(math.Ceil(1/l.perSecond))))
			return errRateLimited
		},
	})
}

func byAddress(c *echo.Context) (string, error) {
	return c.RealIP(), nil
}

// byUser counts all sessions of a user together.
func byUser(c *echo.Context) (string, error) {
	caller, ok := auth.CallerFrom(c.Request().Context())
	if !ok {
		return "", auth.ErrUnauthenticated
	}
	return caller.UserID, nil
}

func byCaller(c *echo.Context) (string, error) {
	caller, ok := auth.CallerFrom(c.Request().Context())
	if !ok {
		return "", auth.ErrUnauthenticated
	}
	return caller.Key(), nil
}
