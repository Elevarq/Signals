//go:build ase_freetds

package sybase

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-AOP-01/02 — remote servers verbatim; absent Job Scheduler is a
// named gap while remote servers still collect.
func TestLive_ASEOperational(t *testing.T) {
	cfg := liveConfig(t)
	cfg.Databases = []string{"pubs2"}
	area, err := CollectOperational(context.Background(), cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area = %s (%s)", area.Status, area.StatusDetail)
	}

	byName := map[string]migrationsnapshot.RemoteServer{}
	for _, s := range area.RemoteServers {
		byName[s.Name] = s
	}
	backup, ok := byName["SYB_BACKUP"]
	if !ok || backup.NetName == "" {
		t.Fatalf("SYB_BACKUP entry = %+v (present %v)", backup, ok)
	}
	if _, ok := byName["MYSYBASE"]; !ok {
		t.Fatal("self-reference entry missing")
	}
	raw, _, err := area.MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{"password", "pwd", "credential"} {
		if strings.Contains(strings.ToLower(string(raw)), needle) {
			t.Fatalf("credential material must never appear (found %q)", needle)
		}
	}
	if !sort.SliceIsSorted(area.RemoteServers, func(i, j int) bool {
		return area.RemoteServers[i].Name < area.RemoteServers[j].Name
	}) {
		t.Fatal("remote servers not canonically ordered")
	}

	// AC-AOP-02 — the dev server has no sybmgmtdb: the jobs scope must
	// be an honest named gap, never an empty success.
	if area.Jobs.Status != migrationsnapshot.StatusUnavailable {
		t.Fatalf("jobs scope = %s, want unavailable (no Job Scheduler installed)", area.Jobs.Status)
	}
	if !strings.Contains(area.Jobs.StatusDetail, "Job Scheduler") {
		t.Fatalf("jobs detail must name the component, got %q", area.Jobs.StatusDetail)
	}
}
