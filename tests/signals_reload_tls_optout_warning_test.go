package tests

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

// CCF-R009 (customer-config-facade.md, #1028): the per-target `tls: false`
// security warning must surface on EVERY reload path, not only at startup.
// Before this regression test, both reload handlers discarded the
// ValidateEffective warnings — so a config.yaml edit that dropped a target to
// plaintext installed over POST /reload with a plain 200 and ZERO logged
// warning until the next restart: exactly the silent opt-out CCF-R009 forbids
// (independent security review of PR #1029, blocking finding 1).
//
// The reload handler re-reads the config path from disk and config.Load
// dispatches facade-vs-advanced BY CONTENT (CCF-R001), so overwriting the
// fixture with a facade document (top-level `databases:`) exercises the real
// customer path end to end.
func TestReloadSurfacesTLSOptOutWarning(t *testing.T) {
	ts, configPath, cleanup := pauseReloadTestServer(t)
	defer cleanup()

	exportDir := t.TempDir()
	facade := `export_directory: ` + exportDir + `
databases:
  - name: pg-legacy
    engine: postgresql
    host: 127.0.0.1
    port: 5432
    database: postgres
    username: monitor
    tls: false
`
	if err := os.WriteFile(configPath, []byte(facade), 0o600); err != nil {
		t.Fatalf("overwrite config with facade opt-out: %v", err)
	}

	resp := post(t, ts, "/reload", `{}`, testAPIToken)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /reload with an explicit tls:false target: status %d, want 200 (the opt-out is permitted — only the warning is mandatory)", resp.StatusCode)
	}

	var body struct {
		Reloaded bool     `json:"reloaded"`
		Warnings []string `json:"warnings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode reload response: %v", err)
	}
	if !body.Reloaded {
		t.Fatal("reload response did not report reloaded=true")
	}
	if len(body.Warnings) == 0 {
		t.Fatal("CCF-R009: reload response carried NO warnings for an explicit tls:false target — the opt-out went silent on the reload path")
	}
	found := false
	for _, w := range body.Warnings {
		if strings.Contains(w, "pg-legacy") && strings.Contains(w, "TLS is explicitly disabled") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("CCF-R009: reload warnings %q do not name the opted-out target with the TLS-disabled security warning", body.Warnings)
	}
}
