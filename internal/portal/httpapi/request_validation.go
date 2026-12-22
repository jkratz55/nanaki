package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/labstack/echo/v5"
	validator "github.com/oapi-codegen/echo-v5-middleware"
)

// malformedError is a request that the contract does not allow.
type malformedError struct {
	reason string // for the user; may be empty
	cause  error
}

// Error returns the reason with the cause.
func (e *malformedError) Error() string {
	return "malformed request: " + e.reason
}

// Unwrap returns the cause.
func (e *malformedError) Unwrap() error {
	return e.cause
}

// validateRequests refuses requests that do not match the contract, so that handlers
// need not check what it says.
func validateRequests(contract *openapi3.T) echo.MiddlewareFunc {
	validate := validator.OapiRequestValidatorWithOptions(contract, &validator.Options{
		// The callers have been identified already.
		Options:               openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
		SilenceServersWarning: true, // The only server is /api/v1 on any host.
		ErrorHandler: func(_ *echo.Context, err *echo.HTTPError) error {
			if err.Code == http.StatusInternalServerError {
				return err
			}
			return &malformedError{reason: explain(err), cause: err}
		},
	})
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		next = validate(next)
		return func(c *echo.Context) error {
			if !isStorable(c.Request().URL.Query()) {
				return &malformedError{reason: "the query contains invalid text"}
			}
			return next(c)
		}
	}
}

// isStorable reports whether PostgreSQL accepts the values. It knows neither NUL nor
// invalid UTF-8, and would refuse the whole statement.
func isStorable(query url.Values) bool {
	for _, values := range query {
		for _, value := range values {
			if !utf8.ValidString(value) || strings.Contains(value, "\x00") {
				return false
			}
		}
	}
	return true
}

// explain says which part of a request is wrong, and how.
func explain(err error) string {
	var place []string
	var request *openapi3filter.RequestError
	reason := ""
	if errors.As(err, &request) {
		reason = request.Reason
		if request.Parameter != nil {
			place = append(place, request.Parameter.Name)
		}
	}
	var schema *openapi3.SchemaError
	if errors.As(err, &schema) {
		reason = schema.Reason
		place = append(place, schema.JSONPointer()...)
	}
	if len(place) == 0 {
		return reason
	}
	return strings.Join(place, ".") + ": " + reason
}
