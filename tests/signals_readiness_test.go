package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/api"
	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/export"
)

// Tests derive from specifications/api-health-endpoints.acceptance.md
// (TC-HLTH-02..08, #922): /readyz is SERVICE readiness (store operational +
// initialization complete + collector subsystem wired), independent of targets,
// first-collection, and target reachability. Collection health is observable via
// /status.

// readyzFixture builds the API handler + its store with control over whether the
// instance identity is established (initialization complete) and which targets /
// snapshots are seeded.
func readyzFixture(t *testing.T, withInstanceID bool) (http.Handler, *db.DB) {
	t.Helper()
	store, err := db.Open(filepath.Join(t.TempDir(), "readyz.db"), false)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.Migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if withInstanceID {
		if _, err := store.EnsureInstanceID(); err != nil {
			t.Fatalf("EnsureInstanceID: %v", err)
		}
	}
	deps := &api.Deps{
		DB:        store,
		Collector: collector.New(store, nil, 1*time.Hour, 30),
		Exporter:  export.NewBuilder(store, "test-id"),
	}
	srv := api.NewServer("127.0.0.1:0", 10*time.Second, 10*time.Second, testAPIToken, deps)
	return srv.Handler(), store
}

func readyzCode(t *testing.T, handler http.Handler) (int, map[string]string) {
	t.Helper()
	req := httptest.NewRequest("GET", "/readyz", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	var body map[string]string
	_ = json.NewDecoder(w.Body).Decode(&body)
	return w.Code, body
}

// TC-HLTH-02 / TC-HLTH-03 (HLTH-R002, INV-HLTH-01): a daemon with a configured
// target and no collection yet — and whose target would be unreachable — is
// still Ready. Readiness does not wait for a first collection and does not depend
// on target reachability.
func TestReadyz_ConfiguredTargetsPreCollectionReady(t *testing.T) {
	handler, store := readyzFixture(t, true)
	// A configured (never-collected, effectively unreachable) target.
	if _, err := store.UpsertTarget("pg1", "unreachable.invalid", 5432, "postgres", "signals", "disable", "none", "", true); err != nil {
		t.Fatalf("UpsertTarget: %v", err)
	}
	code, body := readyzCode(t, handler)
	if code != http.StatusOK {
		t.Fatalf("/readyz with a configured, uncollected, unreachable target = %d, want 200 (ready)", code)
	}
	if body["status"] != "ready" {
		t.Errorf("status = %q, want ready", body["status"])
	}
}

// TC-HLTH-06 (HLTH-R003, INV-HLTH-02): a wedged/closed internal store keeps the
// daemon out of readiness with reason store_unreachable.
func TestReadyz_StoreFailureNotReady(t *testing.T) {
	handler, store := readyzFixture(t, true)
	if code, _ := readyzCode(t, handler); code != http.StatusOK {
		t.Fatalf("precondition: fresh fixture should be ready, got %d", code)
	}
	_ = store.Close() // wedge the store
	code, body := readyzCode(t, handler)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz with a closed store = %d, want 503", code)
	}
	if body["reason"] != "store_unreachable" {
		t.Errorf("reason = %q, want store_unreachable", body["reason"])
	}
}

// TC-HLTH-08 (HLTH-R003, INV-HLTH-02): a reachable store whose instance identity
// is not yet established is still initializing — not ready.
func TestReadyz_InitializingNotReady(t *testing.T) {
	handler, _ := readyzFixture(t, false) // migrated, but no EnsureInstanceID
	code, body := readyzCode(t, handler)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz before instance identity established = %d, want 503", code)
	}
	if body["reason"] != "initializing" {
		t.Errorf("reason = %q, want initializing", body["reason"])
	}
}

// TC-HLTH-07 (HLTH-R002, INV-HLTH-02): a daemon restarted against an existing
// persistent store (instance identity already persisted) is Ready after re-init,
// without a fresh collection.
func TestReadyz_RestartPersistentStateReady(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "persist.db")
	// First boot: establish instance identity, then "stop".
	first, err := db.Open(path, false)
	if err != nil {
		t.Fatalf("db.Open(1): %v", err)
	}
	if err := first.Migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	id1, err := first.EnsureInstanceID()
	if err != nil {
		t.Fatalf("EnsureInstanceID: %v", err)
	}
	_ = first.Close()
	// Restart: reopen the SAME store; identity must persist and the daemon be Ready.
	second, err := db.Open(path, false)
	if err != nil {
		t.Fatalf("db.Open(2): %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })
	if err := second.Migrate(); err != nil {
		t.Fatalf("Migrate(2): %v", err)
	}
	id2, err := second.EnsureInstanceID()
	if err != nil {
		t.Fatalf("EnsureInstanceID(2): %v", err)
	}
	if id1 != id2 {
		t.Fatalf("instance id not persisted across restart: %q != %q", id1, id2)
	}
	deps := &api.Deps{DB: second, Collector: collector.New(second, nil, 1*time.Hour, 30), Exporter: export.NewBuilder(second, "test-id")}
	handler := api.NewServer("127.0.0.1:0", 10*time.Second, 10*time.Second, testAPIToken, deps).Handler()
	if code, _ := readyzCode(t, handler); code != http.StatusOK {
		t.Fatalf("/readyz after restart with persistent state = %d, want 200", code)
	}
}

// TC-HLTH-05 (HLTH-R004, HLTH-R005, INV-HLTH-03): a persisted snapshot is
// observable via /status (collection health) while /readyz stays 200 —
// collection is evidenced separately from readiness.
func TestStatus_ReflectsSuccessfulCollection(t *testing.T) {
	handler, store := readyzFixture(t, true)
	tid, err := store.UpsertTarget("pg1", "db.example", 5432, "postgres", "signals", "disable", "none", "", true)
	if err != nil {
		t.Fatalf("UpsertTarget: %v", err)
	}
	if err := store.InsertSnapshot(db.Snapshot{
		ID: "snap-1", TargetID: tid, CollectedAt: "2026-12-10T00:00:00Z",
		PGVersion: "16.4", Engine: "postgresql", Payload: json.RawMessage(`{}`), SizeBytes: 2,
	}); err != nil {
		t.Fatalf("InsertSnapshot: %v", err)
	}
	// /readyz unaffected by the collection — still 200.
	if code, _ := readyzCode(t, handler); code != http.StatusOK {
		t.Fatalf("/readyz after a collection = %d, want 200", code)
	}
	// /status (authenticated) reports the snapshot.
	req := httptest.NewRequest("GET", "/status", nil)
	req.Header.Set("Authorization", "Bearer "+testAPIToken)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("/status = %d, want 200", w.Code)
	}
	var body map[string]any
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode /status: %v", err)
	}
	if sc, ok := body["snapshot_count"].(float64); !ok || sc < 1 {
		t.Errorf("/status snapshot_count = %v, want >=1 (collection observable separately from readiness)", body["snapshot_count"])
	}
}

// TC-HLTH-04 (HLTH-R002, HLTH-R004): with targets configured, /readyz is 200 and
// /status lists the enabled targets (per-target collection health surface). One
// unhealthy target never marks the whole daemon not-ready.
func TestStatus_ReflectsPerTargetCollectionHealth(t *testing.T) {
	handler, store := readyzFixture(t, true)
	if _, err := store.UpsertTarget("healthy", "h1", 5432, "postgres", "signals", "disable", "none", "", true); err != nil {
		t.Fatalf("UpsertTarget healthy: %v", err)
	}
	if _, err := store.UpsertTarget("unhealthy", "h2.invalid", 5432, "postgres", "signals", "disable", "none", "", true); err != nil {
		t.Fatalf("UpsertTarget unhealthy: %v", err)
	}
	if code, _ := readyzCode(t, handler); code != http.StatusOK {
		t.Fatalf("/readyz with mixed targets = %d, want 200", code)
	}
	req := httptest.NewRequest("GET", "/status", nil)
	req.Header.Set("Authorization", "Bearer "+testAPIToken)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("/status = %d, want 200", w.Code)
	}
	var body map[string]any
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode /status: %v", err)
	}
	ts, ok := body["targets"].([]any)
	if !ok || len(ts) != 2 {
		t.Errorf("/status targets = %v, want 2 enabled targets listed", body["targets"])
	}
}
