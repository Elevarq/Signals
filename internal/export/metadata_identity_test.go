package export

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/elevarq/signals/internal/db"
)

// Tests derive from specifications/engine-keyed-reporting.acceptance.md
// (TC-MKR-13..17, MKR-R009/R010/R011, INV-MKR-02 as amended by #915): the
// observed engine-identity block (server_version + extensions +
// metadata_contract_version) in the signed metadata.json.

// seedIdentitySnap inserts one snapshot (with a single successful run so the
// default export scope picks it up) carrying the given observed server version
// and extension inventory.
func seedIdentitySnap(t *testing.T, store *db.DB, snapID string, targetID int64, engine, version string, ext map[string]string) {
	t.Helper()
	snap := db.Snapshot{
		ID: snapID, TargetID: targetID, CollectedAt: "2026-12-09T00:00:00Z",
		PGVersion: version, Engine: engine,
		Payload: json.RawMessage(`{}`), SizeBytes: 2,
		Extensions: ext,
	}
	run := db.QueryRun{
		ID: "run-" + snapID, TargetID: targetID, SnapshotID: snapID,
		QueryID: "c_v1", CollectedAt: "2026-12-09T00:00:00Z", PGVersion: version,
		CreatedAt: "2026-12-09T00:00:00Z", Status: "success", RowCount: 1,
	}
	results := []db.QueryResult{{RunID: run.ID, Payload: []byte("{\"k\":\"v\"}\n"), SizeBytes: 8}}
	if err := store.InsertCollectionAtomic(snap, []db.QueryRun{run}, results); err != nil {
		t.Fatalf("InsertCollectionAtomic %s: %v", snapID, err)
	}
}

// rawExportFile returns the raw bytes of one file inside the export ZIP.
func rawExportFile(t *testing.T, store *db.DB, opts Options, name string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := NewBuilder(store, "inst").WriteTo(&buf, opts); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, _ := f.Open()
		defer rc.Close()
		var out bytes.Buffer
		if _, err := out.ReadFrom(rc); err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return out.Bytes()
	}
	t.Fatalf("%s not present in export", name)
	return nil
}

// TC-MKR-13: every export carries the observed server_version + contract version.
func TestMetadataObservedServerVersionAllEngines(t *testing.T) {
	store := openReportTestDB(t)
	pg, err := store.UpsertTarget("pg", "h", 5432, "postgres", "u", "disable", "none", "", true)
	if err != nil {
		t.Fatalf("UpsertTarget pg: %v", err)
	}
	my, err := store.UpsertTarget("my", "h2", 3306, "db", "u", "disable", "none", "", true)
	if err != nil {
		t.Fatalf("UpsertTarget my: %v", err)
	}
	seedIdentitySnap(t, store, "pg-1", pg, "postgresql", "PostgreSQL 16.4 on x86_64-pc-linux-gnu, compiled by gcc", nil)
	seedIdentitySnap(t, store, "my-1", my, "mysql", "8.4.0", nil)

	pgMeta := exportJSONFile(t, store, Options{TargetID: pg}, "metadata.json")
	if pgMeta["server_version"] != "16.4" {
		t.Errorf("PostgreSQL server_version = %v, want 16.4 (normalized from the version() banner)", pgMeta["server_version"])
	}
	if pgMeta["metadata_contract_version"] != float64(1) {
		t.Errorf("metadata_contract_version = %v, want 1", pgMeta["metadata_contract_version"])
	}
	myMeta := exportJSONFile(t, store, Options{TargetID: my}, "metadata.json")
	if myMeta["server_version"] != "8.4.0" {
		t.Errorf("MySQL server_version = %v, want 8.4.0", myMeta["server_version"])
	}
}

// TC-MKR-14: extensions mirrors the observed pg_extension inventory.
func TestMetadataExtensionsReflectObservation(t *testing.T) {
	store := openReportTestDB(t)
	pg, err := store.UpsertTarget("pg", "h", 5432, "postgres", "u", "disable", "none", "", true)
	if err != nil {
		t.Fatalf("UpsertTarget: %v", err)
	}
	seedIdentitySnap(t, store, "pg-1", pg, "postgresql", "PostgreSQL 17.2 on x86_64",
		map[string]string{"timescaledb": "2.27.2", "plpgsql": "1.0"})

	meta := exportJSONFile(t, store, Options{TargetID: pg}, "metadata.json")
	ext, ok := meta["extensions"].(map[string]any)
	if !ok {
		t.Fatalf("extensions is not an object: %T %v", meta["extensions"], meta["extensions"])
	}
	if ext["timescaledb"] != "2.27.2" || ext["plpgsql"] != "1.0" {
		t.Errorf("extensions = %v, want {timescaledb:2.27.2, plpgsql:1.0}", ext)
	}
}

// TC-MKR-15: empty/legacy observation yields an empty extensions object and an
// empty server_version — never invented.
func TestMetadataEmptyObservationNotInvented(t *testing.T) {
	store := openReportTestDB(t)
	tgt, err := store.UpsertTarget("ss", "h", 3306, "db", "u", "disable", "none", "", true)
	if err != nil {
		t.Fatalf("UpsertTarget: %v", err)
	}
	seedIdentitySnap(t, store, "ss-1", tgt, "singlestore", "", nil)

	meta := exportJSONFile(t, store, Options{TargetID: tgt}, "metadata.json")
	if meta["server_version"] != "" {
		t.Errorf("server_version = %v, want empty when no version recorded", meta["server_version"])
	}
	ext, ok := meta["extensions"].(map[string]any)
	if !ok || len(ext) != 0 {
		t.Errorf("extensions = %v, want an empty object", meta["extensions"])
	}
}

// exportZipAll runs ONE export and returns every entry's raw bytes, so a test can
// compare the manifest-listed hash and the hashed file from the SAME archive.
// metadata.json carries a wall-clock generated_at (export.go), so hashing it from
// one export and reading the manifest hash from a SECOND export is nondeterministic
// — two exports that straddle an RFC3339 one-second tick differ (#953). Within a
// single export, writeManifest hashes the exact bytes written, so the manifest
// always lists the hash of its own metadata.json.
func exportZipAll(t *testing.T, store *db.DB, opts Options) map[string][]byte {
	t.Helper()
	var buf bytes.Buffer
	if err := NewBuilder(store, "inst").WriteTo(&buf, opts); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	out := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		var b bytes.Buffer
		_, err = b.ReadFrom(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		out[f.Name] = b.Bytes()
	}
	return out
}

// TC-MKR-16: the new identity fields are inside the signed manifest (integrity).
func TestMetadataIdentityFieldsAreSigned(t *testing.T) {
	store := openReportTestDB(t)
	pg, err := store.UpsertTarget("pg", "h", 5432, "postgres", "u", "disable", "none", "", true)
	if err != nil {
		t.Fatalf("UpsertTarget: %v", err)
	}
	seedIdentitySnap(t, store, "pg-1", pg, "postgresql", "PostgreSQL 16.4 on x86_64",
		map[string]string{"timescaledb": "2.27.2"})

	// #953: read the manifest AND the metadata.json bytes from the SAME export —
	// metadata.json embeds a wall-clock generated_at, so comparing across two
	// separate exports flaked when they straddled a one-second tick on a loaded
	// CI runner. The property under test is unchanged (and not weakened): the
	// manifest lists the sha256 of the metadata.json actually in this archive.
	arc := exportZipAll(t, store, Options{TargetID: pg})
	var manifest map[string]any
	if err := json.Unmarshal(arc["manifest.json"], &manifest); err != nil {
		t.Fatalf("manifest.json decode: %v", err)
	}
	files, ok := manifest["files"].(map[string]any)
	if !ok {
		t.Fatalf("manifest.files is not the v3 map: %T", manifest["files"])
	}
	want, listed := files["metadata.json"].(string)
	if !listed {
		t.Fatal("manifest does not list metadata.json — the identity block would be unsigned")
	}
	raw := arc["metadata.json"]
	if len(raw) == 0 {
		t.Fatal("export archive contains no metadata.json")
	}
	got := hex.EncodeToString(sha256Sum(raw))
	if got != want {
		t.Errorf("metadata.json sha256 %s != manifest-listed %s — identity block not covered by the signed manifest", got, want)
	}
	// Sanity: the raw bytes actually carry the new fields that are now hashed.
	for _, key := range []string{"server_version", "extensions", "metadata_contract_version"} {
		if !bytes.Contains(raw, []byte(key)) {
			t.Errorf("metadata.json missing %q — expected it in the signed bytes", key)
		}
	}
}

// TC-MKR-17: PostgreSQL collector output stays byte-identical — the new block is
// confined to metadata.json and does not leak into collector_status.json /
// query_catalog.json.
func TestMetadataIdentityConfinedToMetadata(t *testing.T) {
	store := openReportTestDB(t)
	pg, err := store.UpsertTarget("pg", "h", 5432, "postgres", "u", "disable", "none", "", true)
	if err != nil {
		t.Fatalf("UpsertTarget: %v", err)
	}
	seedIdentitySnap(t, store, "pg-1", pg, "postgresql", "PostgreSQL 16.4 on x86_64",
		map[string]string{"timescaledb": "2.27.2"})

	for _, name := range []string{"collector_status.json", "query_catalog.json"} {
		raw := rawExportFile(t, store, Options{TargetID: pg}, name)
		for _, key := range []string{"server_version", "metadata_contract_version"} {
			if bytes.Contains(raw, []byte(key)) {
				t.Errorf("%s unexpectedly contains %q — the identity block must be confined to metadata.json", name, key)
			}
		}
	}
}

func sha256Sum(b []byte) []byte {
	h := sha256.Sum256(b)
	return h[:]
}
