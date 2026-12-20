// Package oracle collects Oracle data-dictionary evidence into the
// migration-evidence snapshot contract
// (specifications/oracle-structural-collector.md, issue #1077). Pure Go
// (go-ora): ships in the default CGO_ENABLED=0 build.
package oracle

import (
	"errors"
)

// Sentinel errors (AC-OSC-04).
var (
	ErrConnect       = errors.New("oracle: connect")
	ErrInvalidConfig = errors.New("oracle: invalid config")
)

// Config addresses one Oracle service.
type Config struct {
	Host     string
	Port     int
	Service  string
	User     string
	Password string
	Schemas  []string
}

// Meta carries collection-time server facts for the snapshot manifest.
type Meta struct {
	ServerVersion string
	Charset       string
}

// columnRow is one ALL_TAB_COLS projection (exported fields for tests).
type columnRow struct {
	DataType   string
	Precision  *int
	Scale      *int
	CharUsed   string // C | B | ""
	CharLength int
	DataLength int
}
