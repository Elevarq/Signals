//go:build ase_freetds

package sybase

import (
	"fmt"

	freetds "github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// serverCharset reads the server default character set (B10):
// master..sysconfigures config 131 -> master..syscharsets.
func serverCharset(conn *freetds.Conn) (string, error) {
	rs, err := conn.Exec(`select name from master..syscharsets where id = (select value from master..sysconfigures where config = 131)`)
	if err != nil {
		return "", fmt.Errorf("server charset: %w", err)
	}
	if rs[0].Next() {
		var name string
		if err := rs[0].Scan(&name); err != nil {
			return "", fmt.Errorf("server charset scan: %w", err)
		}
		return name, nil
	}
	return "", fmt.Errorf("server charset: no row")
}

// transcoderFor returns a text transcoder to UTF-8 for a supported source
// charset, or nil for unsupported charsets (the caller classifies the scope
// as a fidelity gap; silent replacement is prohibited — B10).
func transcoderFor(charset string) func(string) string {
	switch charset {
	case "ascii_8", "ascii":
		return func(s string) string { return s }
	case "iso_1", "iso_8859-1", "latin1":
		return func(s string) string {
			// Latin-1: every byte maps to the same Unicode code point.
			ascii := true
			for i := 0; i < len(s); i++ {
				if s[i] > 127 {
					ascii = false
					break
				}
			}
			if ascii {
				return s
			}
			runes := make([]rune, 0, len(s))
			for i := 0; i < len(s); i++ {
				runes = append(runes, rune(s[i]))
			}
			return string(runes)
		}
	default:
		return nil
	}
}

// transcodeStructural rewrites every collected text field to UTF-8 in place.
func transcodeStructural(a *migrationsnapshot.StructuralArea, tr func(string) string) {
	for di := range a.Databases {
		d := &a.Databases[di]
		d.StatusDetail = tr(d.StatusDetail)
		for ti := range d.Tables {
			t := &d.Tables[ti]
			for ci := range t.Columns {
				c := &t.Columns[ci]
				c.DeclaredType = tr(c.DeclaredType)
				c.DefaultExpression = tr(c.DefaultExpression)
			}
			for ki := range t.Checks {
				t.Checks[ki].Expression = tr(t.Checks[ki].Expression)
			}
		}
		for vi := range d.Views {
			d.Views[vi].Definition = tr(d.Views[vi].Definition)
		}
		for ui := range d.UserTypes {
			d.UserTypes[ui].BoundRuleSrc = tr(d.UserTypes[ui].BoundRuleSrc)
			d.UserTypes[ui].BoundDefSrc = tr(d.UserTypes[ui].BoundDefSrc)
		}
	}
}

// transcodeProcedural rewrites every collected text field to UTF-8 in place.
func transcodeProcedural(a *migrationsnapshot.ProceduralArea, tr func(string) string) {
	for di := range a.Databases {
		d := &a.Databases[di]
		d.StatusDetail = tr(d.StatusDetail)
		for oi := range d.Objects {
			d.Objects[oi].Source = tr(d.Objects[oi].Source)
		}
	}
}

// ServerCharsetForConfig opens a short-lived connection to read the server
// charset for manifest recording (emitter use).
func ServerCharsetForConfig(cfg Config) (string, error) {
	conn, err := freetds.NewConn(fmt.Sprintf(
		"host=%s:%d;user=%s;pwd=%s;compatibility_mode=sybase", cfg.Host, cfg.Port, cfg.User, cfg.Password))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrConnect, err)
	}
	defer conn.Close()
	return serverCharset(conn)
}
