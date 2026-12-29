package oracle

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-OOP-01/02 — scheduler jobs verbatim; db links credential-free.
func TestLive_OracleOperational(t *testing.T) {
	area, err := CollectOperational(context.Background(), liveCfg(t, "ELEVARQ_MIGRATION"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area = %s (%s)", area.Status, area.StatusDetail)
	}

	var job *migrationsnapshot.ScheduledJob
	for i := range area.Jobs.Jobs {
		if area.Jobs.Jobs[i].Name == "NIGHTLY_CENSUS_JOB" {
			job = &area.Jobs.Jobs[i]
		}
	}
	if job == nil {
		t.Fatal("NIGHTLY_CENSUS_JOB missing (apply the scheduler fixture)")
	}
	if job.Type != "PLSQL_BLOCK" || job.Enabled || job.Schedule != "FREQ=DAILY;BYHOUR=2" ||
		!strings.Contains(job.Action, "null;") {
		t.Fatalf("job = %+v", job)
	}
	if !sort.SliceIsSorted(area.Jobs.Jobs, func(i, j int) bool {
		return area.Jobs.Jobs[i].Name < area.Jobs.Jobs[j].Name
	}) {
		t.Fatal("jobs not canonically ordered")
	}

	var link *migrationsnapshot.RemoteServer
	for i := range area.RemoteServers {
		if area.RemoteServers[i].Name == "SELFLOOP" {
			link = &area.RemoteServers[i]
		}
	}
	if link == nil || link.NetName != "FREEPDB1" || link.User != "ELEVARQ_MIGRATION" {
		t.Fatalf("SELFLOOP link = %+v", link)
	}
	raw, _, err := area.MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	low := strings.ToLower(string(raw))
	for _, needle := range []string{"password", "pwd", "credential", "linkfixture"} {
		if strings.Contains(low, needle) {
			t.Fatalf("credential material must never appear (found %q)", needle)
		}
	}
}

// AC-OOP-03 — an empty jobs list under a collected scope IS
// establishable on Oracle.
func TestLive_OracleOperationalEmpty(t *testing.T) {
	area, err := CollectOperational(context.Background(), liveCfg(t, "ELEVARQ_AUX"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Jobs.Status != migrationsnapshot.StatusCollected || len(area.Jobs.Jobs) != 0 {
		t.Fatalf("aux jobs scope = %+v", area.Jobs)
	}
}
