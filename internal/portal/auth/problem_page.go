package auth

import (
	"strings"

	"github.com/labstack/echo/v5"
)

// problem is what a user reads when signing in has failed. The texts are fixed: nothing
// from the request ends up in the page.
type problem string

const (
	problemUnknownLogin problem = "This sign-in was not started in this browser, or it took too long. If this happens again, check that the browser accepts cookies from this site."
	problemRefused      problem = "The identity provider did not let you sign in."
	problemProvider     problem = "The identity provider could not confirm who you are. Try again in a moment."
	problemUnverified   problem = "Your e-mail address is not verified. Confirm it with the identity provider, or ask the platform team for help."
	problemConflict     problem = "Another account already uses your e-mail address. Ask the platform team for help."
)

// problemPage does not start the login by itself, which could go round in circles.
const problemPage = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<title>Sign-in failed - Nanaki</title>
<style>body{font:1rem/1.5 system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem;color-scheme:light dark}</style>
</head>
<body>
<h1>Sign-in failed</h1>
<p>{problem}</p>
<p><a href="/auth/login">Sign in again</a></p>
</body>
</html>
`

func showProblem(c *echo.Context, status int, text problem) error {
	c.Response().Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	return c.HTML(status, strings.ReplaceAll(problemPage, "{problem}", string(text)))
}
