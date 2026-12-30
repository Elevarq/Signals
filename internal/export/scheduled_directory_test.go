package export

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/db"
)

// Pause after a prefix reached the real destination temporary file. The
// backing SQLite store and archive builder stay fully operational.
type stalledHandoff struct {
	io.Writer
	entered chan struct{}
	resume  chan struct{}
}

func (w *stalledHandoff) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p[:min(len(p), 8)])
	if err != nil {
		return n, err
	}
	select {
	case w.entered <- struct{}{}:
	default:
	}
	<-w.resume
	m, err := w.Writer.Write(p[n:])
	return n + m, err
}

// SE-AC-11 / #1045. Collection commits and the production retention path
// must progress while the destination is stuck, even past the deadline.
func TestScheduledDirectoryBlockedRetention(t *testing.T) {
	t.Setenv("SIGNALS_EXPORT_SIGNING_KEY", "")
	for _, shutdown := range []bool{false, true} {
		t.Run(fmt.Sprintf("shutdown=%t", shutdown), func(t *testing.T) {
			local, dest := t.TempDir(), t.TempDir()
			open := func() *db.DB {
				d, err := db.Open(filepath.Join(local, "store.db"), true)
				if err != nil {
					t.Fatal(err)
				}
				if err := d.Migrate(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = d.Close() })
				return d
			}
			store := open()
			id := seedTarget(t, store, "pg", 5432)
			const q = "pg_settings_v1"
			if err := store.UpsertQueryCatalog(db.QueryCatalogRow{QueryID: q, RetentionClass: "short"}); err != nil {
				t.Fatal(err)
			}
			insert := func(num int, at time.Time) {
				ts := at.UTC().Format(time.RFC3339)
				s := db.Snapshot{ID: fmt.Sprintf("s%d", num), TargetID: id, CollectedAt: ts, Payload: json.RawMessage(`{}`),
					SourceHost: "h", SourcePort: 5432, SourceDB: "db", SourceUser: "u"}
				r := db.QueryRun{ID: "run-" + s.ID, TargetID: id, SnapshotID: s.ID, QueryID: q, Status: "success", RowCount: 1, CollectedAt: ts, CreatedAt: ts}
				result := db.QueryResult{RunID: r.ID, Payload: []byte(fmt.Sprintf("{\"cycle\":%d}\n", num))}
				if err := store.InsertCollectionAtomic(s, []db.QueryRun{r}, []db.QueryResult{result}); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Now()
			insert(0, now.Add(-48*time.Hour))
			timeout := make(chan struct{}, 1)
			newExporter := func() *ScheduledExporter {
				b := NewBuilder(store, "unit")
				b.SetSigningKeyDir(local)
				se := NewScheduledExporter(b, dest, "unit", nil, func(msg string, _ ...any) {
					if strings.Contains(msg, "deadline") {
						timeout <- struct{}{}
					}
				})
				se.SetStagingDir(local)
				return se
			}
			se := newExporter()
			entered, resume := make(chan struct{}, 1), make(chan struct{})
			unstall := sync.OnceFunc(func() { close(resume) })
			defer unstall()
			var once sync.Once
			var namedTemp string
			se.wrapHandoff = func(w io.Writer) io.Writer {
				once.Do(func() {
					if path := w.(*os.File).Name(); filepath.Dir(path) == dest {
						namedTemp = filepath.Base(path)
					}
					w = &stalledHandoff{w, entered, resume}
				})
				return w
			}
			done := make(chan error, 1)
			se.SetAfterDelivery(func(_ []string, err error) { done <- err })
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if !shutdown {
				se.SetDeliveryTimeout(500 * time.Millisecond)
			}
			if !se.Deliver(ctx) {
				t.Fatal("initial delivery refused")
			}
			select {
			case <-entered:
			case err := <-done:
				t.Fatalf("delivery finished before handoff: %v", err)
			case <-time.After(3 * time.Second):
				t.Fatal("writer never entered")
			}
			want := context.DeadlineExceeded
			if shutdown {
				cancel()
				want = context.Canceled
			}
			for i := 1; i <= 3; i++ {
				insert(i, now.Add(time.Duration(i-4)*time.Second))
				// Drive real collector.cleanup after each atomic fixture commit.
				// No remote queries are needed for this store-level test.
				coll := collector.New(store, nil, time.Hour, 1)
				cycle, stop := context.WithCancel(t.Context())
				coll.SetAfterCycle(func(context.Context) { stop() })
				finished := make(chan struct{})
				go func() { coll.Run(cycle); close(finished) }()
				select {
				case <-finished:
				case <-time.After(2 * time.Second):
					stop()
					unstall()
					<-finished
					t.Fatal("blocked directory writer held up retention")
				}
				stop()
				if se.Deliver(t.Context()) {
					t.Fatal("a second delivery started while blocked")
				}
				if n, err := store.CountSnapshots(); err != nil || n != i {
					t.Fatalf("retained snapshots=%d want %d err=%v", n, i, err)
				}
				if i == 1 && !shutdown {
					select {
					case <-timeout:
					case <-time.After(3 * time.Second):
						t.Fatal("deadline not surfaced while writer blocked")
					}
				}
			}
			if old, err := store.GetQueryResultByRunID("run-s0"); err != nil || old != nil {
				t.Fatalf("expired payload survived cleanup: %v %v", old, err)
			}
			entries, err := os.ReadDir(dest)
			if err != nil || (namedTemp == "" && len(entries) != 0) ||
				(namedTemp != "" && (len(entries) != 1 || entries[0].Name() != namedTemp || !strings.HasSuffix(namedTemp, ".tmp"))) {
				t.Fatalf("partial ZIP published or unbounded work: %v %v", entries, err)
			}
			unstall()
			select {
			case err := <-done:
				if !errors.Is(err, want) {
					t.Fatalf("delivery returned %v want %v", err, want)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("blocked transfer did not exit")
			}
			if files, err := os.ReadDir(dest); err != nil || len(files) != 0 {
				t.Fatalf("expired transfer left files: %v %v", files, err)
			}
			if files, err := filepath.Glob(filepath.Join(local, ".signals-stage-*")); err != nil || len(files) != 0 {
				t.Fatalf("staging path leaked: %v %v", files, err)
			}
			if shutdown {
				if err := store.Close(); err != nil {
					t.Fatal(err)
				}
				store = open()
				se = newExporter()
			}
			files, err := se.ExportLatest(t.Context())
			if err != nil || len(files) != 1 {
				t.Fatalf("recovery returned %v, %v", files, err)
			}
			assertRecoveredArchive(t, files[0])
		})
	}
}

func assertRecoveredArchive(t *testing.T, path string) {
	t.Helper()
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = z.Close() }()
	read := func(name string) []byte {
		b, err := fs.ReadFile(&z.Reader, name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	decode := func(name string, v any) {
		if err := json.Unmarshal(read(name), v); err != nil {
			t.Fatal(err)
		}
	}
	var run struct {
		ID       string
		Snapshot string `json:"snapshot_id"`
	}
	var result struct {
		Run     string `json:"run_id"`
		Payload []struct{ Cycle int }
	}
	decode("query_runs.ndjson", &run)
	decode("query_results.ndjson", &result)
	if run.Snapshot != "s3" || run.ID != "run-s3" || result.Run != run.ID || len(result.Payload) != 1 || result.Payload[0].Cycle != 3 {
		t.Fatalf("inconsistent or stale recovery: %+v %+v", run, result)
	}
	var m struct {
		Key string `json:"public_key"`
	}
	decode(ManifestName, &m)
	pub, err := hex.DecodeString(m.Key)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		t.Fatal("invalid signing key")
	}
	sig, err := hex.DecodeString(string(read(ManifestSigName)))
	if err != nil || !ed25519.Verify(pub, read(ManifestName), sig) {
		t.Fatal("invalid signature")
	}
}

func TestScheduledDirectoryStagingFailure(t *testing.T) {
	dest := t.TempDir()
	e := NewScheduledExporter(&fakeWriter{targetIDs: []int64{1}, payload: []byte("zip")}, dest, "unit", nil, nil)
	e.SetStagingDir(filepath.Join(t.TempDir(), "missing"))
	if paths, err := e.ExportLatest(t.Context()); err == nil || len(paths) > 0 {
		t.Fatalf("staging failure reported as success: %v, %v", paths, err)
	}
	if files, err := os.ReadDir(dest); err != nil || len(files) != 0 {
		t.Fatalf("failed stage left artifacts: %v, %v", files, err)
	}
}

func TestNamedTransferCleanup(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, ".own.tmp")
	if err := os.WriteFile(target, []byte("own"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "foreign")
	if err := os.Rename(target, other); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := removeTransfer(t.Context(), target, info); err == nil {
		t.Fatal("accepted replacement")
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "different" {
		t.Fatal("removed another writer's file")
	}
	if err := removeTransfer(t.Context(), other, info); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Fatal("own file remained")
	}
	if err := removeTransfer(t.Context(), other, info); err != nil {
		t.Fatal(err)
	}
}

func TestTransferIdentificationRetries(t *testing.T) {
	attempts := 0
	err := retryTransfer(t.Context(), func() error {
		attempts++
		if attempts == 1 {
			return io.ErrUnexpectedEOF
		}
		return nil
	})
	if err != nil || attempts != 2 {
		t.Fatalf("attempts=%d err=%v", attempts, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(retryTransfer(ctx, func() error { return io.ErrUnexpectedEOF }), context.Canceled) {
		t.Fatal("ignored cancellation")
	}
}
