//go:build ase_freetds

package sybase

import (
	"context"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-ACC-01..04 — live configuration-environment collection against the
// dev server (fixture: scripts/dev/ase-fixture-config.sql on privtest).
func TestLive_ASEConfiguration(t *testing.T) {
	cfg := liveConfig(t)
	cfg.Databases = []string{"privtest", "pubs2"}
	area, err := CollectConfiguration(context.Background(), cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area status = %s (%s)", area.Status, area.StatusDetail)
	}

	// AC-ACC-01 — server identity + charset/sort order facts.
	s := area.Server
	if !strings.Contains(s.VersionString, "Adaptive Server Enterprise") {
		t.Fatalf("version_string = %q", s.VersionString)
	}
	if s.PageSize != 16384 {
		t.Fatalf("page_size = %d, want 16384", s.PageSize)
	}
	if s.DefaultCharset != "iso_1" {
		t.Fatalf("default_charset = %q, want iso_1", s.DefaultCharset)
	}
	if s.DefaultSortOrder != "bin_iso_1" || s.SortOrderDescription == "" {
		t.Fatalf("sort order = %q (%q)", s.DefaultSortOrder, s.SortOrderDescription)
	}
	if s.CaseSensitive == nil || !*s.CaseSensitive {
		t.Fatalf("case_sensitive = %v, want true (binary ordering)", s.CaseSensitive)
	}

	// AC-ACC-02 — allow-listed parameters only, sortorder id present.
	allowed := map[string]bool{
		"default character set id": true, "default sortorder id": true,
		"identity burning set factor": true, "page utilization percent": true,
	}
	sawSortOrder := false
	for _, p := range s.Parameters {
		if !allowed[p.Name] {
			t.Fatalf("parameter %q is outside the spec allow-list", p.Name)
		}
		if p.Name == "default sortorder id" {
			sawSortOrder = true
			if p.Value != 50 {
				t.Fatalf("default sortorder id = %d, want 50", p.Value)
			}
		}
	}
	if !sawSortOrder {
		t.Fatal("default sortorder id missing from parameters")
	}

	// AC-ACC-03 — per-database options decoded with raw bits + sizes.
	byDB := map[string]migrationsnapshot.DatabaseOptions{}
	for _, d := range area.Databases {
		byDB[d.Name] = d
	}
	priv, ok := byDB["privtest"]
	if !ok {
		t.Fatal("privtest scope missing (apply scripts/dev/ase-fixture-config.sql)")
	}
	if !priv.SelectInto || !priv.DDLInTran || priv.TruncLog {
		t.Fatalf("privtest options = %+v (fixture: select into + ddl in tran true, trunc false)", priv)
	}
	if priv.RawStatus&4 == 0 || priv.RawStatus&512 == 0 {
		t.Fatalf("privtest raw bits not preserved: %d", priv.RawStatus)
	}
	pubs2, ok := byDB["pubs2"]
	if !ok || !pubs2.TruncLog {
		t.Fatalf("pubs2 trunc_log_on_chkpt = %+v, want true (ships enabled)", pubs2)
	}
	for _, d := range []migrationsnapshot.DatabaseOptions{priv, pubs2} {
		if d.SizePages <= 0 || d.SizeBytes != int64(d.SizePages)*16384 {
			t.Fatalf("%s size = %d pages / %d bytes (want bytes = pages x 16384)", d.Name, d.SizePages, d.SizeBytes)
		}
	}

	// AC-ACC-04 — devices.
	foundMaster := false
	for _, dev := range area.Devices {
		if dev.RawStatus&2 == 0 {
			t.Fatalf("device %s without physical bit: %d", dev.Name, dev.RawStatus)
		}
		if dev.Name == "master" && dev.PhysicalName != "" {
			foundMaster = true
		}
	}
	if !foundMaster {
		t.Fatal("master device missing")
	}
}
