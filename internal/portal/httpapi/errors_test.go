package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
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
		{errors.New("password of the database"), http.StatusInternalServerError, apigen.ErrorCodeInternal},
	} {
		answer := refusalOf(fmt.Errorf("while testing: %w", test.err))
		assert.Equal(t, test.status, answer.status)
		assert.Equal(t, test.code, answer.code)
	}
	assert.NotContains(t, refusalOf(errors.New("password of the database")).message, "password")
}
