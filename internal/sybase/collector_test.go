//go:build ase_freetds

package sybase

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// liveConfig returns a Config from SIGNALS_ASE_DSN
// ("host=localhost;port=5100;user=sa;pwd=...") or skips the test.
func liveConfig(t *testing.T) Config {
	t.Helper()
	dsn := os.Getenv("SIGNALS_ASE_DSN")
	if dsn == "" {
		t.Skip("SIGNALS_ASE_DSN not set; live ASE test skipped")
	}
	cfg := Config{Databases: []string{"pubs2"}}
	for _, kv := range strings.Split(dsn, ";") {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "host":
			cfg.Host = v
		case "port":
			cfg.Port, _ = strconv.Atoi(v)
		case "user":
			cfg.User = v
		case "pwd":
			cfg.Password = v
		}
	}
	return cfg
}

// AC-ASC-01 — B1, ASC-R001/2/3
func TestASECollector_Live_Pubs2Structural(t *testing.T) {
	area, err := Collect(context.Background(), liveConfig(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area status = %s, want collected (%s)", area.Status, area.StatusDetail)
	}
	// 11 classic pubs2 tables + the committed parity_demo fixture table.
	// 12 shipped pubs2 tables + order_lines from the committed computed-column
	// fixture (scripts/dev/ase-fixture-computed.sql, increment 3).
	// + meta_parent, meta_child, meta_locked from the committed structural-
	// metadata fixture (scripts/dev/ase-fixture-metadata.sql, increment 4).
	// + meta_keyless, meta_keyed from the committed data-profile fixture
	// (scripts/dev/ase-fixture-keyless.sql, #1090).
	if n := area.ItemCount(); n != 18 {
		t.Fatalf("pubs2 user tables = %d, want 18", n)
	}
	var titles *migrationsnapshot.Table
	for i := range area.Databases[0].Tables {
		tb := &area.Databases[0].Tables[i]
		if tb.Name == "titles" {
			titles = tb
		}
		if tb.SchemaOrOwner == "" || tb.Database != "pubs2" {
			t.Fatalf("table %s missing scope fields", tb.Name)
		}
		if strings.HasPrefix(tb.Name, "sys") {
			t.Fatalf("system table %s leaked into user tables", tb.Name)
		}
	}
	if titles == nil {
		t.Fatalf("titles table not found")
	}
	if len(titles.Columns) != 10 {
		t.Fatalf("titles columns = %d, want 10", len(titles.Columns))
	}
	for i, c := range titles.Columns {
		if c.Position != i+1 {
			t.Fatalf("columns not in colid order at %d", i)
		}
		if c.DeclaredType == "" {
			t.Fatalf("column %s missing verbatim declared type", c.Name)
		}
	}
}

// AC-ASC-02 — B2
func TestASECollector_Live_EffectiveNullability(t *testing.T) {
	area, err := Collect(context.Background(), liveConfig(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	var sawNullable, sawNotNull bool
	for _, d := range area.Databases {
		for _, tb := range d.Tables {
			for _, c := range tb.Columns {
				if c.NullableEffective {
					sawNullable = true
				} else {
					sawNotNull = true
				}
				if c.NullableDeclared == "" {
					t.Fatalf("%s.%s: nullable_declared empty", tb.Name, c.Name)
				}
			}
		}
	}
	if !sawNullable || !sawNotNull {
		t.Fatalf("pubs2 should contain both nullable and not-null columns (nullable=%v notnull=%v)", sawNullable, sawNotNull)
	}
}

// AC-ASC-05 — B5, ASC-R005
func TestASECollector_ConnectFailure(t *testing.T) {
	_, err := Collect(context.Background(), Config{Host: "127.0.0.1", Port: 1, User: "sa", Password: "x", Databases: []string{"pubs2"}})
	if !errors.Is(err, ErrConnect) {
		t.Fatalf("expected ErrConnect classification, got %v", err)
	}
}

// AC-ASC-06 — invalid Config is rejected before any connection attempt
func TestASECollector_InvalidConfig(t *testing.T) {
	for name, cfg := range map[string]Config{
		"empty":        {},
		"no-databases": {Host: "localhost", Port: 5100, User: "sa", Password: "x"},
		"no-host":      {Port: 5100, User: "sa", Password: "x", Databases: []string{"pubs2"}},
	} {
		if _, err := Collect(context.Background(), cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("%s: expected ErrInvalidConfig, got %v", name, err)
		}
	}
}

// AC-ASC-07 — B5/ASC-R005: a database the login cannot use is classified
// insufficient-privileges with the server message; it is not a Collect error
// and is distinguishable from a connection failure. Fixture: the lowpriv
// login exists server-side but has no user in privtest (and privtest, unlike
// pubs2, has no guest user to admit arbitrary logins).
func TestASECollector_Live_InsufficientPrivileges(t *testing.T) {
	cfg := liveConfig(t)
	cfg.User, cfg.Password = "lowpriv", "lowpriv123"
	cfg.Databases = []string{"privtest"}
	area, err := Collect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("permission problems must classify, not error: %v", err)
	}
	if len(area.Databases) != 1 || area.Databases[0].Name != "privtest" {
		t.Fatalf("expected a privtest scope, got %+v", area.Databases)
	}
	scope := area.Databases[0]
	if scope.Status != migrationsnapshot.StatusInsufficientPrivileges {
		t.Fatalf("scope status = %s, want insufficient-privileges", scope.Status)
	}
	if scope.StatusDetail == "" {
		t.Fatalf("insufficient-privileges scope must carry the server message")
	}
	if len(scope.Tables) != 0 {
		t.Fatalf("unopenable scope must not carry partial tables")
	}
}
