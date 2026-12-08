package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// OGF-R005/R006 (#870): --target-id accepts a numeric id (verbatim) or a
// target name (resolved via /status); an unknown name is a usage error
// listing the known names.

// AC-OGF-08 (normal): a numeric value is used verbatim, no /status lookup.
func TestResolveTargetID_NumericUsedVerbatim(t *testing.T) {
	// No server configured; a numeric ref must not hit the network.
	apiAddr = "http://127.0.0.1:0"
	id, err := resolveTargetID("2")
	if err != nil {
		t.Fatalf("numeric target-id: %v", err)
	}
	if id != 2 {
		t.Errorf("id = %d, want 2", id)
	}
}

// A non-positive integer is a usage error.
func TestResolveTargetID_ZeroIsUsageError(t *testing.T) {
	apiAddr = "http://127.0.0.1:0"
	if _, err := resolveTargetID("0"); err == nil {
		t.Fatal("--target-id 0 should be a usage error")
	}
}

// statusServer stands up an httptest server returning a /status payload with
// the given (id -> name) targets, and points apiAddr at it.
func statusServer(t *testing.T, body string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/status" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		// Test stub writing a fixed JSON literal (no user input, no HTML) —
		// the XSS sink rule is a false positive here.
		// nosemgrep: go.lang.security.audit.xss.no-fprintf-to-responsewriter.no-fprintf-to-responsewriter
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	prev := apiAddr
	apiAddr = srv.URL
	t.Cleanup(func() { apiAddr = prev })
}

// AC-OGF-07 (normal): a name resolves to its id via /status.
func TestResolveTargetID_NameResolvesToID(t *testing.T) {
	statusServer(t, `{"targets":[{"id":1,"name":"localdb"},{"id":2,"name":"other"}]}`)
	id, err := resolveTargetID("localdb")
	if err != nil {
		t.Fatalf("resolve name: %v", err)
	}
	if id != 1 {
		t.Errorf("id = %d, want 1", id)
	}
}

// AC-OGF-09 (invalid): an unknown name is a usage error listing known names.
func TestResolveTargetID_UnknownNameIsUsageError(t *testing.T) {
	statusServer(t, `{"targets":[{"id":1,"name":"localdb"},{"id":2,"name":"other"}]}`)
	_, err := resolveTargetID("nope")
	if err == nil {
		t.Fatal("unknown name should be a usage error")
	}
	if _, ok := err.(usageError); !ok {
		t.Errorf("want usageError, got %T: %v", err, err)
	}
	for _, name := range []string{"localdb", "other"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("usage error should list known target %q: %v", name, err)
		}
	}
}
