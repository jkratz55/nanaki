// Package db is the Portal's access to PostgreSQL (SPEC §13.5).
//
// Store holds the connection pool and every query. Queries are written in SQL in
// queries/ and compiled by sqlc into the package dbgen; "make generate" does that.
// The schema is the sum of the files in migrations/, which Migrator applies.
//
// Changes that belong together run in Store.WithTx. No transaction may stay open
// while waiting for another system.
package db
