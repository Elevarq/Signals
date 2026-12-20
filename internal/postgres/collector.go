// Package postgres collects PostgreSQL catalog evidence into the
// migration-evidence snapshot contract
// (specifications/postgres-structural-collector.md, issue #1105). Pure Go
// (pgx), default build.
package postgres

import (
	"errors"
)

// Sentinel errors (AC-PGC-04).
var (
	ErrConnect       = errors.New("postgres: connect")
	ErrInvalidConfig = errors.New("postgres: invalid config")
)

// Config addresses one PostgreSQL database.
type Config struct {
	Host     string
	Port     int
	DBName   string
	User     string
	Password string
	Schemas  []string
}

// Meta carries collection-time server facts for the snapshot manifest.
type Meta struct {
	ServerVersion string
	Encoding      string
}
