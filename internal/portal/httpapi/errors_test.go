package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func TestRefusalOf(t *testing.T) {
	for _, test := range []struct {
		err    error
		status int
		code   apigen.ErrorCode
	}{
		{auth.ErrUnauthenticated, http.StatusUnauthorized, apigen.ErrorCodeUnauthenticated},
		{auth.ErrCSRF, http.StatusForbidden, apigen.ErrorCodeCsrfFailed},
		{authz.ErrForbidden, http.StatusForbidden, apigen.ErrorCodeForbidden},
		{echo.ErrNotFound, http.StatusNotFound, apigen.ErrorCodeNotFound},
		{echo.ErrStatusRequestEntityTooLarge, http.StatusRequestEntityTooLarge, apigen.ErrorCodeBadRequest},
		{errRateLimited, http.StatusTooManyRequests, apigen.ErrorCodeRateLimited},
		{&malformedError{}, http.StatusBadRequest, apigen.ErrorCodeBadRequest},
		{problem.NotFound("team"), http.StatusNotFound, apigen.ErrorCodeNotFound},
		{problem.NameTaken("team", "a"), http.StatusConflict, apigen.ErrorCodeNameTaken},
		{problem.InvalidState("no"), http.StatusConflict, apigen.ErrorCodeInvalidState},
		{problem.Invalid(), http.StatusUnprocessableEntity, apigen.ErrorCodeValidationFailed},
		{problem.New(problem.CodeNoCredentials, "none"), http.StatusUnprocessableEntity, apigen.ErrorCodeNoCredentials},
		{problem.New(problem.CodeAgentFailed, "no"), http.StatusBadGateway, apigen.ErrorCodeAgentOperationFailed},
		{problem.New(problem.CodeOperationTimedOut, "late"), http.StatusGatewayTimeout, apigen.ErrorCodeOperationTimedOut},
		{errors.New("password of the database"), http.StatusInternalServerError, apigen.ErrorCodeInternal},
	} {
		answer := refusalOf(fmt.Errorf("while testing: %w", test.err))
		assert.Equal(t, test.status, answer.status)
		assert.Equal(t, test.code, answer.code)
	}
	assert.NotContains(t, refusalOf(errors.New("password of the database")).message, "password")
}

func TestNewErrorHandler_DoesNotBlameThePortalIfTheClientIsGone(t *testing.T) {
	core, logs := observer.New(zapcore.InfoLevel)
	router := echo.New()
	router.HTTPErrorHandler = newErrorHandler(zap.New(core))
	router.GET("/", func(*echo.Context) error { return fmt.Errorf("query: %w", context.Canceled) })
	get := func(ctx context.Context) int {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil))
		return recorder.Code
	}
	gone, leave := context.WithCancel(t.Context())
	leave()
	assert.Equal(t, statusClientGone, get(gone))
	assert.Empty(t, logs.All())

	assert.Equal(t, http.StatusInternalServerError, get(t.Context()), "something else was canceled")
	assert.Equal(t, 1, logs.FilterLevelExact(zapcore.ErrorLevel).Len())
}
