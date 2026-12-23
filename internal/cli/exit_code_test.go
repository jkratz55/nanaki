package cli

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/portal"
	"github.com/jkratz55/nanaki/internal/cli/session"
)

func TestExitCodeOf(t *testing.T) {
	refused := func(status int, code apiclient.ErrorCode) error {
		return &portal.Error{Status: status, ErrorDetail: apiclient.ErrorDetail{Code: code}}
	}
	tests := []struct {
		err  error
		code int
	}{
		{nil, 0},
		{errors.New("any other"), 1},
		{context.Canceled, 1},
		{refused(409, "change_in_progress"), 1},
		{refused(500, "internal"), 1},
		{refused(422, "no_credentials"), 1},
		{&usageError{}, 2},
		{&notFoundError{}, 3},
		{refused(404, "not_found"), 3},
		{refused(401, "unauthenticated"), 4},
		{refused(403, "forbidden"), 4},
		{session.ErrNone, 4},
		{session.ErrExpired, 4},
		{refused(422, "validation_failed"), 5},
		{refused(400, "bad_request"), 5},
		{&invalidError{}, 5},
		{&tooLateError{}, 6},
		{&failedError{}, 7},
	}
	for _, test := range tests {
		assert.Equal(t, test.code, exitCodeOf(test.err), test.err)
		if test.err != nil {
			assert.Equal(t, test.code, exitCodeOf(fmt.Errorf("with context: %w", test.err)))
		}
	}
}
