// Package catalogfile exports the catalog and the teams as YAML and imports them again
// (SPEC §13.1). The file refers to everything by its natural key and never by an ID, so
// that one exported from a database fits into another.
package catalogfile
