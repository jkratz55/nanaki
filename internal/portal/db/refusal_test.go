package db

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
)

func TestIsRefusal(t *testing.T) {
	for code, want := range map[string]bool{"22P05": true, "23505": true, "40001": false, "57P01": false, "": false} {
		assert.Equal(t, want, IsRefusal(fmt.Errorf("x: %w", &pgconn.PgError{Code: code})), "code %q", code)
	}
	assert.False(t, IsRefusal(errors.New("x")))
	assert.False(t, IsRefusal(nil))
}
