package db

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// IsRefusal reports whether the database does not accept the data, as opposed to not
// working. The classes are data exceptions and integrity constraint violations.
func IsRefusal(err error) bool {
	var refusal *pgconn.PgError
	if !errors.As(err, &refusal) || len(refusal.Code) < 2 {
		return false
	}
	class := refusal.Code[:2]
	return class == "22" || class == "23"
}
