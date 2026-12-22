package httpapi

import "github.com/labstack/echo/v5"

// contentSecurityPolicy allows no inline scripts. Inline styles are how MUI works.
const contentSecurityPolicy = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"connect-src 'self'; frame-ancestors 'none'"

// setSecurityHeaders sets the headers of SPEC §13.15. Handlers may replace them.
func setSecurityHeaders(httpsOnly bool) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			header := c.Response().Header()
			header.Set(echo.HeaderContentSecurityPolicy, contentSecurityPolicy)
			header.Set(echo.HeaderXContentTypeOptions, "nosniff")
			header.Set(echo.HeaderReferrerPolicy, "same-origin")
			if httpsOnly {
				header.Set(echo.HeaderStrictTransportSecurity, "max-age=31536000")
			}
			if !isWebPath(c.Request().URL.Path) {
				// Nobody else on the computer should find passwords and tokens in a cache.
				header.Set(echo.HeaderCacheControl, "no-store")
			}
			return next(c)
		}
	}
}
