package httpapi

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v5"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

// refusal is how the API reports an error (SPEC §14.1).
type refusal struct {
	status  int
	code    apigen.ErrorCode
	message string // for the user
}

// refusalOf finds the refusal for an error. What it does not know is internal, and the
// user learns nothing about it.
func refusalOf(err error) refusal {
	switch {
	case errors.Is(err, auth.ErrUnauthenticated):
		return refusal{http.StatusUnauthorized, apigen.ErrorCodeUnauthenticated, "Sign in to continue."}
	case errors.Is(err, auth.ErrCSRF):
		return refusal{http.StatusForbidden, apigen.ErrorCodeCsrfFailed, "Reload the page and try again."}
	case errors.Is(err, authz.ErrForbidden):
		return refusal{http.StatusForbidden, apigen.ErrorCodeForbidden, "You are not allowed to do this."}
	}
	switch status := echo.StatusCode(err); status {
	case http.StatusNotFound:
		return refusal{status, apigen.ErrorCodeNotFound, "This does not exist."}
	case http.StatusBadRequest, http.StatusMethodNotAllowed:
		return refusal{status, apigen.ErrorCodeBadRequest, "The request is malformed."}
	default:
		return refusal{http.StatusInternalServerError, apigen.ErrorCodeInternal, "Something went wrong. Try again in a moment."}
	}
}

// newErrorHandler returns the one place that turns errors into responses.
func newErrorHandler(logger *zap.Logger) echo.HTTPErrorHandler {
	return func(c *echo.Context, err error) {
		logger := logging.FromContext(c.Request().Context(), logger)
		answer := refusalOf(err)
		if answer.status == http.StatusInternalServerError {
			logger.Error("request failed", zap.Error(err), zap.String("method", c.Request().Method), zap.String("route", c.Path()))
		}
		if response, _ := echo.UnwrapResponse(c.Response()); response != nil && response.Committed {
			return
		}
		body := apigen.ErrorResponse{Error: apigen.ErrorDetail{
			Code: answer.code, Message: answer.message, RequestID: c.Response().Header().Get(echo.HeaderXRequestID),
		}}
		if err := c.JSON(answer.status, body); err != nil {
			logger.Info("response not delivered", zap.Error(err))
		}
	}
}
