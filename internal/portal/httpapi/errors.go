package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/labstack/echo/v5"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/gitops/bitbucketdc"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// statusClientGone is what logs and metrics say if the client has not waited for the answer.
// Nobody receives it. There is no official status for this; nginx uses the same.
const statusClientGone = 499

// refusal is how the API reports an error (SPEC §14.1).
type refusal struct {
	status  int
	code    apigen.ErrorCode
	message string // for the user
	fields  []instancespec.FieldError
	// agentCode is what the Agent calls the problem, if it was there.
	agentCode string
}

// statusOf returns the HTTP status for each kind of problem.
var statusOf = map[problem.Code]int{
	problem.CodeNotFound:     http.StatusNotFound,
	problem.CodeNameTaken:    http.StatusConflict,
	problem.CodeInvalidState: http.StatusConflict,
	problem.CodeInvalid:      http.StatusUnprocessableEntity,

	problem.CodeChangeInProgress:     http.StatusConflict,
	problem.CodeOperationInProgress:  http.StatusConflict,
	problem.CodeClusterOffline:       http.StatusConflict,
	problem.CodeManifestDrift:        http.StatusConflict,
	problem.CodeNotManaged:           http.StatusUnprocessableEntity,
	problem.CodeConfirmationMismatch: http.StatusUnprocessableEntity,
	problem.CodeNoSuchDiagnostic:     http.StatusUnprocessableEntity,
	problem.CodeLicenceExceeded:      http.StatusUnprocessableEntity,
	problem.CodeNoCredentials:        http.StatusUnprocessableEntity,
	problem.CodeAgentFailed:          http.StatusBadGateway,
	problem.CodeOperationTimedOut:    http.StatusGatewayTimeout,
	problem.CodePreconditionRequired: http.StatusPreconditionRequired,
	problem.CodePreconditionFailed:   http.StatusPreconditionFailed,
}

// refusalOf finds the refusal for an error. What it does not know is internal, and the
// user learns nothing about it.
func refusalOf(err error) refusal {
	var found *problem.Error
	var malformed *malformedError
	switch {
	case errors.As(err, &found):
		return refusal{
			status: statusOf[found.Code], code: apigen.ErrorCode(found.Code), message: found.Message, fields: found.Fields, agentCode: found.AgentCode,
		}
	case errors.Is(err, echo.ErrStatusRequestEntityTooLarge):
		return newRefusal(http.StatusRequestEntityTooLarge, apigen.ErrorCodeBadRequest, "The request is too large.")
	case errors.As(err, &malformed):
		return newRefusal(http.StatusBadRequest, apigen.ErrorCodeBadRequest, "The request is malformed: "+malformed.reason)
	case errors.Is(err, errRateLimited):
		return newRefusal(http.StatusTooManyRequests, apigen.ErrorCodeRateLimited, "Too many requests. Wait a moment.")
	case errors.Is(err, auth.ErrUnauthenticated):
		return newRefusal(http.StatusUnauthorized, apigen.ErrorCodeUnauthenticated, "Sign in to continue.")
	case errors.Is(err, bitbucketdc.ErrInvalidSignature):
		return newRefusal(http.StatusUnauthorized, apigen.ErrorCodeUnauthenticated, "The signature is missing or wrong.")
	case errors.Is(err, bitbucketdc.ErrMalformedWebhook):
		return newRefusal(http.StatusBadRequest, apigen.ErrorCodeBadRequest, "The request is malformed.")
	case errors.Is(err, auth.ErrCSRF):
		return newRefusal(http.StatusForbidden, apigen.ErrorCodeCsrfFailed, "Reload the page and try again.")
	case errors.Is(err, authz.ErrForbidden):
		return newRefusal(http.StatusForbidden, apigen.ErrorCodeForbidden, "You are not allowed to do this.")
	}
	switch status := echo.StatusCode(err); status {
	case http.StatusNotFound:
		return newRefusal(status, apigen.ErrorCodeNotFound, "This does not exist.")
	case http.StatusBadRequest, http.StatusMethodNotAllowed:
		return newRefusal(status, apigen.ErrorCodeBadRequest, "The request is malformed.")
	default:
		return newRefusal(http.StatusInternalServerError, apigen.ErrorCodeInternal, "Something went wrong. Try again in a moment.")
	}
}

func newRefusal(status int, code apigen.ErrorCode, message string) refusal {
	return refusal{status: status, code: code, message: message}
}

// body returns the envelope of SPEC §14.1.
func (r refusal) body(requestID string) apigen.ErrorResponse {
	detail := apigen.ErrorDetail{Code: r.code, Message: r.message, RequestID: requestID}
	if len(r.fields) > 0 {
		detail.Fields = new(convert(r.fields, func(field instancespec.FieldError) apigen.FieldError {
			return apigen.FieldError{Field: field.Field, Code: string(field.Code), Message: field.Message}
		}))
	}
	if r.agentCode != "" {
		detail.AgentErrorCode = &r.agentCode
	}
	return apigen.ErrorResponse{Error: detail}
}

// newErrorHandler returns the one place that turns errors into responses.
func newErrorHandler(logger *zap.Logger) echo.HTTPErrorHandler {
	return func(c *echo.Context, err error) {
		logger := logging.FromContext(c.Request().Context(), logger)
		if errors.Is(err, context.Canceled) && c.Request().Context().Err() != nil {
			// Nobody waits for the answer any more. That is not a failure of the Portal.
			logger.Debug("request given up by the client", zap.Error(err))
			if response, _ := echo.UnwrapResponse(c.Response()); response != nil && !response.Committed {
				c.Response().WriteHeader(statusClientGone)
			}
			return
		}
		answer := refusalOf(err)
		if answer.status == http.StatusInternalServerError {
			logger.Error("request failed", zap.Error(err), zap.String("method", c.Request().Method), zap.String("route", c.Path()))
		}
		if response, _ := echo.UnwrapResponse(c.Response()); response != nil && response.Committed {
			return
		}
		if err := c.JSON(answer.status, answer.body(c.Response().Header().Get(echo.HeaderXRequestID))); err != nil {
			logger.Info("response not delivered", zap.Error(err))
		}
	}
}
