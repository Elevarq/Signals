package oracle

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-OCC-01/02/03 — live configuration collection under the documented
// grants (scripts/dev/oracle-fixture-config.sql applied as SYSDBA).
func TestLive_OracleConfiguration(t *testing.T) {
	area, err := CollectConfiguration(context.Background(), liveCfg(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area = %s (%s)", area.Status, area.StatusDetail)
	}
	if area.StatusDetail != "" {
		t.Fatalf("no gaps expected under the fixture grants: %q", area.StatusDetail)
	}

	// AC-OCC-01 — server identity.
	if !strings.Contains(area.Server.VersionString, "Oracle") {
		t.Fatalf("banner = %q", area.Server.VersionString)
	}
	byName := map[string]migrationsnapshot.ConfigParameter{}
	for _, p := range area.Server.Parameters {
		byName[p.Name] = p
	}
	if byName["dbid"].Value <= 0 {
		t.Fatalf("dbid = %+v", byName["dbid"])
	}
	for _, n := range []string{"database_name", "database_role", "platform", "edition", "version_full"} {
		if byName[n].TextValue == "" {
			t.Fatalf("%s missing/empty: %+v", n, byName[n])
		}
	}

	// AC-OCC-02 — full NLS set verbatim + identity mirror + case sens.
	if got := byName["nls:NLS_CHARACTERSET"].TextValue; got != "AL32UTF8" {
		t.Fatalf("NLS_CHARACTERSET = %q, want AL32UTF8", got)
	}
	if area.Server.DefaultCharset != "AL32UTF8" {
		t.Fatalf("default_charset = %q", area.Server.DefaultCharset)
	}
	if area.Server.DefaultSortOrder != "BINARY" || area.Server.CaseSensitive == nil || !*area.Server.CaseSensitive {
		t.Fatalf("sort/case = %q / %v", area.Server.DefaultSortOrder, area.Server.CaseSensitive)
	}

	// AC-OCC-03 — allow-listed v$parameter entries with text values.
	allowed := map[string]bool{"compatible": true, "optimizer_features_enable": true,
		"max_string_size": true, "db_block_size": true}
	for _, p := range area.Server.Parameters {
		if strings.HasPrefix(p.Name, "nls:") {
			continue
		}
		switch p.Name {
		case "dbid", "database_name", "database_role", "platform", "edition", "version_full":
			continue
		}
		if !allowed[p.Name] {
			t.Fatalf("parameter %q outside the allow-list", p.Name)
		}
		if p.TextValue == "" {
			t.Fatalf("parameter %q has empty text value", p.Name)
		}
	}
	if byName["db_block_size"].TextValue == "" || area.Server.PageSize <= 0 {
		t.Fatalf("db_block_size/page_size = %+v / %d", byName["db_block_size"], area.Server.PageSize)
	}

	// AC-OCC-07 — datafile layout under the committed grant.
	users := false
	for _, dev := range area.Devices {
		if dev.Name == "USERS" && dev.PhysicalName != "" && dev.SizeBytes > 0 {
			users = true
		}
	}
	if !users {
		t.Fatalf("USERS tablespace datafile missing from devices: %+v", area.Devices)
	}
}

// AC-OCC-04 — a missing v$ grant is a named gap; the NLS core stands.
func TestLive_OracleConfigurationGrantGap(t *testing.T) {
	orig := readServerFacts
	readServerFacts = func(ctx context.Context, db *sql.DB) (string, []migrationsnapshot.ConfigParameter, error) {
		return "", nil, errors.New("v$database: ORA-00942: table or view does not exist")
	}
	defer func() { readServerFacts = orig }()

	area, err := CollectConfiguration(context.Background(), liveCfg(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area must stay collected on a grant gap: %s", area.Status)
	}
	if area.Server.DefaultCharset != "AL32UTF8" {
		t.Fatalf("NLS core must stand: %q", area.Server.DefaultCharset)
	}
	if !strings.Contains(area.StatusDetail, "ORA-00942") {
		t.Fatalf("detail must name the ORA error, got %q", area.StatusDetail)
	}
	if _, ok := func() (migrationsnapshot.ConfigParameter, bool) {
		for _, p := range area.Server.Parameters {
			if p.Name == "dbid" {
				return p, true
			}
		}
		return migrationsnapshot.ConfigParameter{}, false
	}(); ok {
		t.Fatal("v$database facts must be absent on a grant gap")
	}
}

// AC-OCC-05 — tri-state derivation, never guessed.
func TestOracleCaseSensitivity(t *testing.T) {
	for _, c := range []struct {
		sort string
		want string
	}{{"BINARY", "true"}, {"GERMAN_CI", "false"}, {"XGERMAN_AI", "false"}, {"FRENCH", "absent"}} {
		got := OracleCaseSensitivity(c.sort)
		switch c.want {
		case "true":
			if got == nil || !*got {
				t.Fatalf("%s: want true, got %v", c.sort, got)
			}
		case "false":
			if got == nil || *got {
				t.Fatalf("%s: want false, got %v", c.sort, got)
			}
		case "absent":
			if got != nil {
				t.Fatalf("%s: want absent, got %v", c.sort, *got)
			}
		}
	}
}
