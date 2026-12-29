package postgres

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-PCS-01..04 — non-default settings, file attribution, overrides,
// preload record (fixture: scripts/dev/pg-fixture-config.sql).
func TestLive_PGConfigSurface(t *testing.T) {
	area, err := CollectConfigSurface(context.Background(), liveCfg(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected || area.StatusDetail != "" {
		t.Fatalf("area = %s (%s)", area.Status, area.StatusDetail)
	}
	byName := map[string]migrationsnapshot.SettingFact{}
	for _, s := range area.Settings {
		byName[s.Name] = s
	}

	mc, ok := byName["max_connections"]
	if !ok || mc.Source != "configuration file" || mc.PendingRestart {
		t.Fatalf("max_connections = %+v (present %v)", mc, ok)
	}
	if _, ok := byName["password_encryption"]; ok {
		t.Fatal("default settings must not appear (password_encryption is default on the target)")
	}
	if !sort.SliceIsSorted(area.Settings, func(i, j int) bool { return area.Settings[i].Name < area.Settings[j].Name }) {
		t.Fatal("settings not canonically ordered")
	}

	// AC-PCS-02 — file attribution.
	if mc.SourceFile == "" || mc.SourceLine <= 0 {
		t.Fatalf("max_connections file attribution = %q:%d", mc.SourceFile, mc.SourceLine)
	}

	// AC-PCS-03 — the fixture per-database override.
	found := false
	for _, o := range area.Overrides {
		if o.Database == "sybase_target" && o.Role == "" {
			for _, c := range o.SetConfig {
				if c == "work_mem=32MB" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("fixture override missing (apply scripts/dev/pg-fixture-config.sql): %+v", area.Overrides)
	}

	// AC-PCS-04 — preload always recorded (default-empty on the target).
	if area.Preload.Name != "shared_preload_libraries" || area.Preload.Source != "default" || area.Preload.Setting != "" {
		t.Fatalf("preload = %+v", area.Preload)
	}
}

// AC-PCS-05 — the file-attribution gap is named; the rest stands.
func TestLive_PGConfigSurfaceFileGap(t *testing.T) {
	orig := readFileSettings
	readFileSettings = func(ctx context.Context, db *sql.DB) (map[string]fileAttr, error) {
		return nil, errors.New("pg_file_settings: permission denied injected")
	}
	defer func() { readFileSettings = orig }()

	area, err := CollectConfigSurface(context.Background(), liveCfg(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area must stay collected: %s", area.Status)
	}
	if !strings.Contains(area.StatusDetail, "file attribution") {
		t.Fatalf("detail must name the file-attribution gap, got %q", area.StatusDetail)
	}
	if len(area.Settings) == 0 || len(area.Overrides) == 0 {
		t.Fatalf("B1/B3 must stand: %d settings, %d overrides", len(area.Settings), len(area.Overrides))
	}
	for _, s := range area.Settings {
		if s.SourceFile != "" {
			t.Fatalf("no file attribution under the gap: %+v", s)
		}
	}
}
