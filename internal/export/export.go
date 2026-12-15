package export

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/safety"
	"github.com/elevarq/signals/snapshot"
)

// ErrSnapshotNotFound is returned when an export is requested with
// SnapshotID set to an ID that does not exist in the daemon's
// store. Callers (HTTP handler / signalsctl) translate this to FC-08
// (HTTP 404 / non-zero exit). Distinct from a generic SQL error so
// the API layer doesn't have to scrape error strings.
var ErrSnapshotNotFound = errors.New("snapshot not found")

// ErrConflictingSelectors is returned when the caller supplies two
// selectors that name disjoint scopes — currently `All` and
// `SnapshotID` together. Translated to HTTP 400 by the API layer.
var ErrConflictingSelectors = errors.New("conflicting export selectors: --all and --snapshot-id are mutually exclusive")

// ErrHeterogeneousScope is returned when an unscoped export's resolved scope
// spans more than one database engine (#622, MERC-R009/INV-MERC-04). A report
// must truthfully represent ONE engine, so a mixed scope is rejected rather
// than emitted under a single (false) engine identity. The caller must scope
// the export to one target (`--target-id`) or one snapshot (`--snapshot-id`).
// Translated to HTTP 400 by the API layer.
var ErrHeterogeneousScope = errors.New("heterogeneous export scope: snapshots span multiple engines; scope the export to one target (--target-id) or one snapshot (--snapshot-id)")

// metadataContractVersion identifies the engine-identity metadata contract in
// metadata.json (#915, MKR-R011). Version 1 is the version at which
// server_version + extensions were added. A historical export that predates them
// reads as contract version 0 (fields absent).
const metadataContractVersion = 1

// pgVersionBanner extracts the numeric server version from a PostgreSQL
// version() banner, e.g. "PostgreSQL 16.4 on x86_64-pc-linux-gnu, …" → "16.4".
var pgVersionBanner = regexp.MustCompile(`PostgreSQL\s+(\d+(?:\.\d+)?)`)

// normalizeServerVersion returns the observed server version in the engine's
// conventional numeric form (MKR-R009). PostgreSQL's pg_version carrier is the
// full version() banner, so the numeric "major.minor" is extracted from it; all
// other engines already record a numeric-prefixed version string, which is
// returned unchanged. An unparseable/empty input yields the raw value (or "").
func normalizeServerVersion(engine, raw string) string {
	if engine == "postgresql" {
		if m := pgVersionBanner.FindStringSubmatch(raw); m != nil {
			return m[1]
		}
	}
	return raw
}

// Collection-status markers embedded in metadata.json (SIGNALS-R125 /
// INV-SIGNALS-25). They let a consumer machine-detect emptiness or
// failure without inferring it from an absent snapshot row.
const (
	// CollectionStatusOK — successful collection data is packaged.
	CollectionStatusOK = "ok"
	// CollectionStatusNoCollectionYet — no enabled target has ever
	// completed a collection cycle.
	CollectionStatusNoCollectionYet = "no_collection_yet"
	// CollectionStatusLastFailed — an enabled target's most recent
	// cycle failed entirely and no successful data remains.
	CollectionStatusLastFailed = "last_collection_failed"
)

// Pre-status rows only count as successful when no error was recorded.
func successfulRun(r db.QueryRun) bool {
	return r.Status == "success" || (r.Status == "" && r.Error == "")
}

// DefaultScopeCollectionStatus reports the collection_status marker the
// DEFAULT-scope export (R084) would carry, WITHOUT building the ZIP. The
// API layer uses it to decide whether to refuse a data-less default
// export (SIGNALS-R125): "ok" -> serve; "last_collection_failed" /
// "no_collection_yet" -> HTTP 422 with that reason. It also returns the
// bounded failure category (for the last_collection_failed message).
//
//   - "ok"                      — the default scope has at least one
//     successful run to package.
//   - "last_collection_failed"  — no successful default-scope data AND at
//     least one target's last cycle failed. category names the failure.
//   - "no_collection_yet"       — no successful data and no failed cycle
//     recorded (fresh system).
func (b *Builder) DefaultScopeCollectionStatus(targetID int64) (status, category string, err error) {
	runs, err := b.store.GetLatestRunsPerCollector(targetID)
	if err != nil {
		return "", "", fmt.Errorf("latest runs per collector: %w", err)
	}
	for _, r := range runs {
		if successfulRun(r) {
			return CollectionStatusOK, "", nil
		}
	}
	return b.emptyScopeStatus()
}

// emptyScopeStatus classifies an export scope that packages no
// successful data: "last_collection_failed" (with the failure category)
// when any target's last cycle failed, else "no_collection_yet".
func (b *Builder) emptyScopeStatus() (status, category string, err error) {
	outcomes, err := b.store.GetCycleOutcomes()
	if err != nil {
		return "", "", fmt.Errorf("cycle outcomes: %w", err)
	}
	for _, o := range outcomes {
		if o.Status == "failed" {
			return CollectionStatusLastFailed, o.Category, nil
		}
	}
	return CollectionStatusNoCollectionYet, "", nil
}

// collectionStatus computes the metadata.json marker for the scope
// actually packaged in THIS ZIP (any scope). "ok" when the packaged
// run set contains a successful run; otherwise the persisted cycle
// outcomes decide last_collection_failed vs no_collection_yet. Errors
// reading cycle outcomes degrade to "no_collection_yet" rather than
// failing the whole export — the marker is advisory metadata, and a
// missing marker would itself be a false-clean risk.
func (b *Builder) collectionStatus(scope *exportScope) string {
	for _, r := range scope.runSet {
		if successfulRun(r) {
			return CollectionStatusOK
		}
	}
	status, _, err := b.emptyScopeStatus()
	if err != nil {
		return CollectionStatusNoCollectionYet
	}
	return status
}

// Options controls what data is included in the export.
//
// Selector precedence (R084/R085):
//
//   - SnapshotID set → exactly that snapshot.
//   - All == true OR Since/Until set → all snapshots in scope,
//     optionally filtered by target_id and time range. The
//     pre-R084 behavior, now opt-in.
//   - Otherwise (no selectors) → R084 default: latest completed
//     snapshot per active target, optionally narrowed to a single
//     target by TargetID.
//
// SnapshotID + All in the same call is ErrConflictingSelectors.
type Options struct {
	TargetID   int64
	Since      string
	Until      string
	SnapshotID string // R085: --snapshot-id
	All        bool   // R085: --all
	// CollapseToLatestSnapshot (SE-R017, #865) applies only to the R084
	// default scope. When set, the latest-per-collector run set (full
	// collector coverage, cadence-independent) is collapsed under the single
	// newest snapshot for the target: every run's snapshot_id is re-stamped to
	// that newest id and snapshots.ndjson / snapshot_count reflect that one
	// snapshot. This produces a SINGLE-snapshot artifact (one distinct
	// snapshot_id in query_runs.ndjson) that the Analyzer inbox analyzes
	// rather than treating as a legacy multi-snapshot history_only export,
	// without dropping any collector's latest run. The scheduled/on-collect
	// exporter sets it; manual `signalsctl export` does not.
	CollapseToLatestSnapshot bool
}

// CollectorStatusSchemaVersion is the schema version embedded in
// collector_status.json. Bumped independently of the snapshot schema so
// auditors can pin tooling to a specific status format.
const CollectorStatusSchemaVersion = "1"

// Builder creates a ZIP export of collected data.
//
// R110 concurrency model (issue #323): a Builder holds ONLY set-once
// construction-time configuration (store handle, instance ID,
// unsafe-mode flag, collector-status file, the per-collector-files
// toggle). Every field below is written before the daemon starts
// serving and is read-only for its lifetime, so the single long-lived
// Builder the daemon shares across concurrent GET /export requests is
// safe to call concurrently. Per-request scope is NOT stored here — it
// lives in a per-call exportScope value threaded through the writers,
// so two concurrent WriteTo calls cannot alias each other's scope.
type Builder struct {
	store                            *db.DB
	instanceID                       string
	unsafeMode                       bool
	unsafeReasonsFunc                func() []string
	collectorStatus                  *collector.CollectorStatusFile
	highSensitivityCollectorsEnabled bool
	collectNormalizedQueryText       bool // #647 structural-query opt-in state
	perCollectorFiles                bool
	scheduledTargets                 func() []config.TargetConfig
	// sg resolves the Ed25519 export-signing key once, lazily (#864,
	// SAR-R005). Set by SetSigningKeyDir; nil until then. The daemon wires
	// it to the database directory so the signed-manifest public key is
	// stable across restarts.
	sg *lazySigner
}

// exportScope is the request-specific scope of a single WriteTo call.
// It is resolved once at the top of WriteTo and passed by value/pointer
// to every writer, so it is local and immutable for that call (issue
// #323). Nothing here is ever stored on the shared Builder.
//
//   - snapshots      — the snapshot rows in scope (R084/R085).
//   - snapshotIDs    — membership set for the scoped snapshots.
//   - runSet         — the resolved query_runs. For selector scopes it
//     is every run in the scoped snapshots; for the R084 default scope
//     it is the latest run per (target_id, query_id). collector_status,
//     query_runs, query_results, and the per-collector view all draw
//     from this one set so they can never disagree (issue #322).
//   - runScope       — metadata.json label (R086): "latest-per-collector"
//     for the default, "snapshot" for selectors.
type exportScope struct {
	snapshots       []db.Snapshot
	policySnapshots []db.Snapshot // contributing cycles before scheduled regrouping
	snapshotIDs     map[string]bool
	runSet          []db.QueryRun
	runScope        string
}

// NewBuilder creates a new export Builder.
func NewBuilder(store *db.DB, instanceID string) *Builder {
	// Default to an ephemeral in-memory signing key so a Builder used in
	// isolation (tests, one-shot tools) still produces a verifiable signed
	// manifest. The daemon replaces this via SetSigningKeyDir before it
	// starts serving. b.sg is set here (not lazily in signerFor) so the
	// shared Builder's field is never mutated by a concurrent WriteTo
	// (#864: the Builder is shared across concurrent GET /export requests).
	return &Builder{store: store, instanceID: instanceID, sg: &lazySigner{ephemeral: true}}
}

// SetScheduledTargets binds daemon deliveries to the live configuration.
// Use the collector's accessor so reloads are visible before any collection
// updates the targets table. A standalone builder has only stored evidence.
func (b *Builder) SetScheduledTargets(current func() []config.TargetConfig) {
	b.scheduledTargets = current
}

// SetSigningKeyDir sets the directory from which the export-signing key is
// resolved/persisted (#864, SAR-R005): SIGNALS_EXPORT_SIGNING_KEY if set,
// else <dir>/export-signing.key (reused if present, generated+persisted at
// 0600 otherwise). The daemon passes the database directory so the signed
// manifest's public key shares the data volume and is stable across
// restarts. Must be called before the first WriteTo.
func (b *Builder) SetSigningKeyDir(dir string) {
	b.sg = &lazySigner{dir: dir}
}

// signerFor returns the resolved export signer. b.sg is always non-nil
// (NewBuilder initializes it to an ephemeral signer; SetSigningKeyDir
// replaces it before serving), so this never mutates the shared Builder and
// is safe under concurrent WriteTo. The lazySigner resolves the key once
// via sync.Once (SAR-R005).
func (b *Builder) signerFor() (*signer, error) {
	return b.sg.get()
}

// SetCollectorStatus provides collector execution status data for
// inclusion in the export ZIP as collector_status.json.
func (b *Builder) SetCollectorStatus(status *collector.CollectorStatusFile) {
	b.collectorStatus = status
}

// SetUnsafeMode marks the export metadata as collected in unsafe mode.
func (b *Builder) SetUnsafeMode(reasonsFunc func() []string) {
	b.unsafeMode = true
	b.unsafeReasonsFunc = reasonsFunc
}

// SetHighSensitivityCollectorsEnabled records the daemon-wide R075 gate
// state so it can be embedded in export metadata. Auditors use this to
// determine whether application-authored SQL definition text could be
// present in the export without parsing the body.
func (b *Builder) SetHighSensitivityCollectorsEnabled(enabled bool) {
	b.highSensitivityCollectorsEnabled = enabled
}

// SetStructuralQueryTextEnabled records the #647 structural-query opt-in
// state in export metadata so a consumer can distinguish a redacted
// (disabled) snapshot from an enabled one, and does not collapse the
// capability states into a plain empty success (SQT-R006 / INV-SQT-05).
func (b *Builder) SetStructuralQueryTextEnabled(enabled bool) {
	b.collectNormalizedQueryText = enabled
}

// SetExportPerCollectorFiles enables R080's per-collector view. When on,
// the export ZIP gains a `per-collector/<query_id>.json` directory with
// the latest run for each collector regrouped from the canonical
// query_runs / query_results data.
func (b *Builder) SetExportPerCollectorFiles(enabled bool) {
	b.perCollectorFiles = enabled
}

// LatestTargetIDs returns the id of every active target that has at least
// one stored snapshot, one id per target. The scheduled auto-exporter
// (#350, SIGNALS-R127) uses it to write one snapshot ZIP per target so a
// downstream consumer receives each database as a separate export — a
// combined multi-target ZIP is read as a single database.
func (b *Builder) LatestTargetIDs() ([]int64, error) {
	snaps, err := b.store.GetLatestSnapshotsPerTarget()
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(snaps))
	for _, s := range snaps {
		ids = append(ids, s.TargetID)
	}
	return ids, nil
}

// WriteTo writes the ZIP export to the given writer.
// zipCreator is the subset of *zip.Writer the file writers use. The
// hashingZip wrapper implements it so every entry is hashed as it is
// written (#455).
type zipCreator interface {
	Create(name string) (io.Writer, error)
}

// ManifestName is the ZIP entry carrying the per-file integrity manifest.
const ManifestName = "manifest.json"

// ManifestSigName is the ZIP entry carrying the detached Ed25519
// signature (lowercase hex) over the exact bytes of ManifestName
// (#864, SAR-R003/R004). It is the final entry in the archive.
const ManifestSigName = "manifest.json.sig"

// ManifestVersion is the schema version of manifest.json. v2 (#864) adds
// the signing fields — an embedded Ed25519 public_key and a companion
// manifest.json.sig.
//
// Version history (manifest_version is independent of the snapshot format):
//   - v1: per-file sha256 digest list (`files` as an ARRAY of {name,sha256}),
//     no signature.
//   - v2: v1 + Ed25519 signature (public_key, signature_alg, manifest.json.sig).
//     Shipped in v2.0.0-beta.2 / beta.3 (now withdrawn as defective). `files`
//     was still an ARRAY — non-conformant with SAR-R003.
//   - v3: #864 conformance — `files` is a MAP of entry name to hex sha256
//     (SAR-R003), plus the required signals_version and generated_at fields.
//     An explicit version bump (not a silent redefinition of v2) because beta.2/
//     beta.3 released v2 with the array shape. The Analyzer ingest contract does
//     NOT consume manifest.json (it keys off metadata.json + the NDJSON control
//     set), so this shape change is not part of the cross-product ingest surface.
const ManifestVersion = 3

// hashingZip wraps a *zip.Writer and tees every entry's bytes through a
// SHA-256 hasher, so a manifest.json listing each file's digest can be
// written last (#455). It records entries in creation order.
type hashingZip struct {
	zw     *zip.Writer
	order  []string
	hashes map[string]hash.Hash
}

func newHashingZip(zw *zip.Writer) *hashingZip {
	return &hashingZip{zw: zw, hashes: map[string]hash.Hash{}}
}

func (h *hashingZip) Create(name string) (io.Writer, error) {
	w, err := h.zw.Create(name)
	if err != nil {
		return nil, err
	}
	sum := sha256.New()
	h.order = append(h.order, name)
	h.hashes[name] = sum
	return io.MultiWriter(w, sum), nil
}

// writeManifest emits manifest.json (listing the SHA-256 of every prior
// entry, in creation order) followed by manifest.json.sig (#864,
// SAR-R003/R004): a detached Ed25519 signature over the exact serialized
// bytes of manifest.json, with the verifying public key embedded in the
// manifest itself so the archive is self-contained for tamper-evidence
// (INV-SAR-02). Both are written directly to the underlying zip.Writer
// (never through the hasher — a manifest cannot digest itself or its
// signature) and must be the last two entries created.
func (h *hashingZip) writeManifest(sg *signer) error {
	// #864: SAR-R003 defines manifest.files as a MAP of entry name to its
	// lowercase-hex SHA-256 digest, not an array of {name,sha256} objects. Emit
	// the map so the artifact conforms to the active specification. encoding/json
	// sorts map keys, so the serialized (and therefore signed) bytes stay
	// deterministic.
	files := make(map[string]string, len(h.order))
	for _, name := range h.order {
		files[name] = hex.EncodeToString(h.hashes[name].Sum(nil))
	}

	// Serialize to a buffer first so the bytes signed are EXACTLY the
	// bytes written — a consumer verifies over the raw manifest entry.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{
		"manifest_version": ManifestVersion,
		"signals_version":  safety.Version,
		"generated_at":     time.Now().UTC().Format(time.RFC3339),
		"algorithm":        "sha256",
		"public_key":       sg.publicHex(),
		"signature_alg":    "ed25519",
		"files":            files,
	}); err != nil {
		return err
	}
	manifestBytes := buf.Bytes()

	mf, err := h.zw.Create(ManifestName)
	if err != nil {
		return err
	}
	if _, err := mf.Write(manifestBytes); err != nil {
		return err
	}

	sf, err := h.zw.Create(ManifestSigName)
	if err != nil {
		return err
	}
	_, err = sf.Write([]byte(hex.EncodeToString(sg.sign(manifestBytes))))
	return err
}

// WriteTo writes the export ZIP with a background context (no cancellation).
// Retained for callers (tests, signalsctl) that do not thread a request
// context; the HTTP path uses WriteToCtx so a cancelled/timed-out request
// aborts the export and frees resources (#730 / A6).
func (b *Builder) WriteTo(w io.Writer, opts Options) error {
	return b.WriteToCtx(context.Background(), w, opts)
}

// WriteToCtx is WriteTo with request-context cancellation (#730 / A6). The
// context is checked at each materialization phase boundary (and inside the
// large per-snapshot / per-run writers), so a cancelled or timed-out export
// stops promptly instead of materializing the full history into memory. On
// cancellation it returns ctx.Err() and the deferred Close discards the
// partial archive.
func (b *Builder) WriteToCtx(ctx context.Context, w io.Writer, opts Options) error {
	// R110: hold the export read lock for the whole sequence of store
	// reads below. Retention DELETEs (`DeleteSnapshotsOlderThan`,
	// `DeleteQueryRunsOlderThanByClass`) take the exclusive lock, so a
	// concurrent cleanup cycle cannot commit between this export's
	// reads and leave it referring to rows that have just been deleted
	// (e.g. the "missing result payload for successful run" tear).
	// Concurrent collection commits are not gated here — they only add
	// rows, so an export reading "old state" before a commit remains
	// internally consistent.
	release := b.store.LockExports()
	defer release()

	if err := ctx.Err(); err != nil {
		return err
	}

	// Resolve the snapshot scope once, up front, into a per-call value.
	// Every writer below reads from this local scope so the six files
	// in the ZIP can never disagree about which cycles are in scope
	// (R084/R085) and two concurrent WriteTo calls cannot alias each
	// other's scope (R110, issue #323).
	scope, err := b.resolveScope(opts)
	if err != nil {
		return err
	}

	// #864 (SAR-R004/R005): resolve the signing key up front so a
	// misconfigured/unreadable key fails the export loud before any byte
	// is written — never a silent ephemeral fallback that breaks the
	// public_key a consumer pins.
	sg, err := b.signerFor()
	if err != nil {
		return fmt.Errorf("resolve export signing key: %w", err)
	}

	zw := zip.NewWriter(w)
	// #717 / F11: the zip central directory + final buffered output are written
	// by Close, which can fail AFTER every entry writer returned success. A
	// deferred Close whose error is discarded would report a truncated/corrupt
	// archive as a successful export, and the scheduled exporter would then
	// promote/upload it. So the success path closes explicitly below and
	// RETURNS the Close error; this defer only guards the early-error returns
	// (best-effort — the real error is already being returned, so a Close error
	// there would just mask it).
	finalized := false
	defer func() {
		if !finalized {
			_ = zw.Close()
		}
	}()

	// #455: tee every entry through SHA-256 so a per-file integrity
	// manifest can be written last.
	hz := newHashingZip(zw)

	if err := b.writeMetadata(hz, opts, scope); err != nil {
		return fmt.Errorf("write metadata.json: %w", err)
	}

	if err := b.writeCollectorStatus(hz, opts, scope); err != nil {
		return fmt.Errorf("write collector_status.json: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := b.writeSnapshots(hz, opts, scope); err != nil {
		return fmt.Errorf("write snapshots.ndjson: %w", err)
	}

	if err := b.writeQueryCatalog(hz, scope); err != nil {
		return fmt.Errorf("write query_catalog.json: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := b.writeQueryRuns(hz, scope); err != nil {
		return fmt.Errorf("write query_runs.ndjson: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := b.writeQueryResults(hz, scope); err != nil {
		return fmt.Errorf("write query_results.ndjson: %w", err)
	}

	if b.perCollectorFiles {
		if err := b.writePerCollectorFiles(hz, opts, scope); err != nil {
			return fmt.Errorf("write per-collector files: %w", err)
		}
	}

	// Manifest + detached signature are the final entries: the manifest
	// digests every file written above (it cannot digest itself or the
	// signature), and manifest.json.sig signs the manifest (#864).
	if err := hz.writeManifest(sg); err != nil {
		return fmt.Errorf("write manifest.json: %w", err)
	}

	// #717 / F11: finalize the archive and surface the result. The central
	// directory is flushed here; its failure means the archive is truncated,
	// so an export is "successful" only once this returns nil.
	finalized = true
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finalize export archive: %w", err)
	}
	return nil
}

// resolveScope selects the snapshot rows that belong in the export
// according to R084/R085 semantics and returns them in a per-call
// exportScope value (issue #323: never stored on the shared Builder).
// The individual file writers all read from the returned scope, so the
// files in the ZIP cannot disagree.
//
//   - All && SnapshotID         → ErrConflictingSelectors.
//   - SnapshotID set            → that one snapshot, or
//     ErrSnapshotNotFound (FC-08).
//   - All / Since / Until set   → "broad" scope: all snapshots in
//     the time window, optionally
//     narrowed by target_id.
//   - default                   → R084: latest completed snapshot
//     per active target, optionally
//     narrowed by target_id.
func (b *Builder) resolveScope(opts Options) (*exportScope, error) {
	if opts.All && opts.SnapshotID != "" {
		return nil, ErrConflictingSelectors
	}

	scope := &exportScope{
		// Selector scopes are snapshot-based; the default scope
		// overrides this to "latest-per-collector" below (R086).
		runScope: "snapshot",
	}

	var snaps []db.Snapshot

	switch {
	case opts.SnapshotID != "":
		s, err := b.store.GetSnapshotByID(opts.SnapshotID)
		if err != nil {
			return nil, fmt.Errorf("lookup snapshot %q: %w", opts.SnapshotID, err)
		}
		if s == nil {
			return nil, fmt.Errorf("%w: %s", ErrSnapshotNotFound, opts.SnapshotID)
		}
		// Honour TargetID as a guard: requesting a snapshot that
		// belongs to a different target is treated as not found, so
		// an HTTP caller can't probe across targets via this path.
		if opts.TargetID > 0 && s.TargetID != opts.TargetID {
			return nil, fmt.Errorf("%w: %s (target_id mismatch)", ErrSnapshotNotFound, opts.SnapshotID)
		}
		snaps = []db.Snapshot{*s}

	case opts.All || opts.Since != "" || opts.Until != "":
		var err error
		if opts.TargetID > 0 {
			snaps, err = b.store.GetSnapshotsByTarget(opts.TargetID, opts.Since, opts.Until)
		} else {
			snaps, err = b.store.GetAllSnapshots(opts.Since, opts.Until)
		}
		if err != nil {
			return nil, fmt.Errorf("scan snapshots in scope: %w", err)
		}

	default:
		// R084 default: latest run of each collector per active target.
		// Resolve at the run level (not the snapshot level) so a target
		// whose collectors span cadences contributes the latest run of
		// every collector, not only those due in its newest cycle.
		runs, err := b.store.GetLatestRunsPerCollector(opts.TargetID)
		if err != nil {
			return nil, fmt.Errorf("latest runs per collector: %w", err)
		}
		scope.runScope = "latest-per-collector"
		scope.runSet = runs

		// Materialise the snapshots those runs belong to so
		// snapshots.ndjson and per-snapshot identity stay consistent.
		seen := make(map[string]bool, len(runs))
		var snapIDs []string
		for _, r := range runs {
			if r.SnapshotID == "" || seen[r.SnapshotID] {
				continue
			}
			seen[r.SnapshotID] = true
			snapIDs = append(snapIDs, r.SnapshotID)
		}
		snaps, err = b.store.GetSnapshotsByIDs(snapIDs)
		if err != nil {
			return nil, fmt.Errorf("snapshots for latest runs: %w", err)
		}
	}

	// Check the original snapshots before any SE-R017 regrouping erases
	// their individual identities. Even one target can change engine (#1041).
	scope.snapshots = snaps
	scope.policySnapshots = snaps
	if err := scope.assertSingleEngine(); err != nil {
		return nil, err
	}
	if opts.CollapseToLatestSnapshot && scope.runScope == "latest-per-collector" {
		// Never infer an automatic delivery's source from the mutable
		// targets row. A retarget in progress, an unbackfilled legacy
		// snapshot or an unscoped request cannot identify one current DB.
		source, ok := scopeSourceIdentity(scope)
		if !ok || opts.TargetID <= 0 {
			return nil, errors.New("cannot collapse export: expected one target with a known current source")
		}
		if err := b.checkScheduledSource(opts.TargetID, source, engineOf(scope)); err != nil {
			return nil, err
		}
		// SE-R017: a slow collector's earlier success cannot establish
		// freshness for a skipped, failed or empty cycle. Check original
		// IDs before collapse. An empty cycle has no row in the run set.
		latest, err := b.store.GetLatestSnapshotForTarget(opts.TargetID)
		if err != nil {
			return nil, fmt.Errorf("latest scheduled snapshot: %w", err)
		}
		if latest == nil || !slices.ContainsFunc(scope.runSet, func(r db.QueryRun) bool {
			return r.SnapshotID == latest.ID && successfulRun(r)
		}) {
			return nil, errors.New("cannot collapse export: latest snapshot has no successful run in scope")
		}
		if len(snaps) > 1 {
			// Keep every cadence's latest run and its own collected_at.
			// Only regroup the runs under the newest snapshot for analysis.
			for i := range scope.runSet {
				scope.runSet[i].SnapshotID = latest.ID
			}
			scope.snapshots = []db.Snapshot{*latest}
			scope.runScope = "latest-per-collector-collapsed"
		}
	}

	scope.snapshotIDs = make(map[string]bool, len(scope.snapshots))
	for _, s := range scope.snapshots {
		scope.snapshotIDs[s.ID] = true
	}

	// Selector scopes draw their run set from the resolved snapshots;
	// the default scope already set runSet at the run level above.
	if scope.runScope == "snapshot" {
		ids := make([]string, 0, len(snaps))
		for _, s := range snaps {
			ids = append(ids, s.ID)
		}
		runs, err := b.store.GetQueryRunsBySnapshotIDs(ids)
		if err != nil {
			return nil, fmt.Errorf("runs for scoped snapshots: %w", err)
		}
		scope.runSet = runs
	}
	return scope, nil
}

// Startup and reload reconcile enabled names only. Even an unchanged host,
// port, database and user can refer to a different engine after a reload.
func (b *Builder) checkScheduledSource(targetID int64, source db.TargetIdentity, engine string) error {
	if b.scheduledTargets == nil {
		return nil
	}
	name, err := b.store.GetTargetName(targetID)
	if err != nil {
		return fmt.Errorf("resolve scheduled target: %w", err)
	}
	for _, current := range b.scheduledTargets() {
		if current.Name != name || !current.Enabled {
			continue
		}
		want := db.TargetIdentity{Host: current.Host, Port: current.Port, DBName: current.DBName, Username: current.User}
		if source == want && engine == current.EffectiveEngine() {
			return nil
		}
		break
	}
	return errors.New("cannot deliver snapshot: source or engine does not match current enabled target")
}

// assertSingleEngine enforces #622 (MERC-R009/INV-MERC-04): the resolved scope's
// snapshots must all belong to ONE engine. An empty/legacy snapshot engine
// normalizes to PostgreSQL (the same rule engineOf uses), so a homogeneous
// PostgreSQL store mixing "" and "postgresql" tags is still one engine. A scope
// spanning >1 distinct engine is rejected with ErrHeterogeneousScope naming the
// engines, so a mixed export can never claim a single (false) engine identity.
func (scope *exportScope) assertSingleEngine() error {
	engines := map[string]bool{}
	for i := range scope.snapshots {
		e := scope.snapshots[i].Engine
		if e == "" {
			e = config.EnginePostgreSQL
		}
		engines[e] = true
	}
	if len(engines) <= 1 {
		return nil
	}
	names := make([]string, 0, len(engines))
	for e := range engines {
		names = append(names, e)
	}
	sort.Strings(names)
	return fmt.Errorf("%w (found: %v)", ErrHeterogeneousScope, names)
}

func (b *Builder) writeMetadata(zw zipCreator, opts Options, scope *exportScope) error {
	f, err := zw.Create("metadata.json")
	if err != nil {
		return err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	// EID-R004 / INV-EID-01: declare the engine identity of the collection,
	// sourced from the scoped snapshot; empty/legacy normalizes to postgresql.
	engine := "postgresql"
	if len(scope.snapshots) > 0 && scope.snapshots[0].Engine != "" {
		engine = scope.snapshots[0].Engine
	}
	// MKR-R008 (#531): for a non-PostgreSQL export, expose the collected server
	// version under an engine-neutral `engine_version` key so `pg_version` is
	// not the generic version carrier. A PostgreSQL export does NOT gain this
	// field — its output stays byte-identical (INV-MKR-02), and `pg_version`
	// remains its carrier in snapshots/query_runs (renaming it would rewrite
	// valid PostgreSQL archives — out of scope).
	var engineVersion string
	if engine != "postgresql" && len(scope.snapshots) > 0 {
		engineVersion = scope.snapshots[0].PGVersion
	}
	// #915 / MKR-R009/R010/R011: the observed engine-identity block, sourced from
	// the scoped snapshot's immutable collection-time observation. server_version
	// is engine-neutral and present for all engines (normalized to the numeric
	// form for PostgreSQL, whose pg_version carrier is the full version() banner);
	// extensions is the observed installed-extension inventory (empty object when
	// unobserved / none / engine has no extension concept — never invented).
	serverVersion := ""
	extensions := map[string]string{}
	if len(scope.snapshots) > 0 {
		serverVersion = normalizeServerVersion(engine, scope.snapshots[0].PGVersion)
		for name, ver := range scope.snapshots[0].Extensions {
			extensions[name] = ver
		}
	}
	data := map[string]any{
		"engine":                          engine,
		"server_version":                  serverVersion,
		"extensions":                      extensions,
		"metadata_contract_version":       metadataContractVersion,
		"schema_version":                  snapshot.SchemaVersion,
		"collector_status_schema_version": CollectorStatusSchemaVersion,
		"instance_id":                     b.instanceID,
		"signals_version":                 safety.Version,
		"collector_version":               safety.Version, // legacy alias
		"collector_commit":                safety.Commit,
		"generated_at":                    now,
		"collected_at":                    now, // legacy alias
		"collect_normalized_query_text":   b.collectNormalizedQueryText,
		// #729 / CTP: these two keys describe the CURRENT EXPORT PROCESS policy
		// (the builder's flags), retained for backward compatibility and used by
		// the forensic unsafe-reasons block below. They are NOT a claim about the
		// policy under which the included historical snapshots were collected — a
		// current `false` here must never be read as "old sensitive text was
		// collected safely / scrubbed". The honest per-content provenance is the
		// `collection_policy` object, aggregated from each packaged snapshot's
		// collection-time policy (uniform true/false, "mixed", or "unknown").
		"unsafe_mode":                         b.unsafeMode,
		"high_sensitivity_collectors_enabled": b.highSensitivityCollectorsEnabled,
		"collection_policy": map[string]any{
			"unsafe_mode":                         aggregateCollectionPolicy(scope.policySnapshots, func(s db.Snapshot) *bool { return s.CollectUnsafeMode }),
			"high_sensitivity_collectors_enabled": aggregateCollectionPolicy(scope.policySnapshots, func(s db.Snapshot) *bool { return s.CollectHighSensitivity }),
			// Opt-out semantics (documented contract): disabling high-sensitivity
			// or unsafe collection suppresses FUTURE collection only; it does not
			// retroactively scrub or filter already-collected history. Mixed/unknown
			// above makes that explicit so no false certainty is advertised.
			"semantics": "per-snapshot collection-time policy; opt-out suppresses future collection only, never rewrites history",
		},
		// R086 — explicit scope intent for downstream consumers.
		// `snapshot_count` is the number of snapshots packaged in
		// this ZIP (0 on an empty store, 1 for --snapshot-id and
		// the typical R084 single-target default, N for --all or
		// multi-target default). `ingest_mode` is "analyze" for
		// every operator-driven export; "history_only" is reserved
		// for R087 backlog-replay traffic and is set only by the
		// (future) replay path.
		"snapshot_count": len(scope.snapshots),
		"ingest_mode":    "analyze",
		// R086: marks how runs were assembled — "latest-per-collector"
		// for the R084 default (runs may carry differing collected_at)
		// or "snapshot" for selector scopes.
		"run_scope": scope.runScope,
		// R125/INV-SIGNALS-25: an unambiguous, machine-detectable marker
		// so a consumer never has to infer emptiness or failure from an
		// absent snapshot row. "ok" when successful data is packaged;
		// "last_collection_failed" / "no_collection_yet" otherwise. The
		// default-scope endpoint refuses the two non-ok cases (R125);
		// the forensic --all scope is permissive but carries the marker.
		"collection_status": b.collectionStatus(scope),
	}
	if engineVersion != "" {
		data["engine_version"] = engineVersion
	}
	if opts.TargetID > 0 {
		if name, err := b.store.GetTargetName(opts.TargetID); err == nil && name != "" {
			data["target_name"] = name
		}
		// R094: embed connection identity (host/port/dbname/username)
		// so an exported ZIP self-identifies its source cluster.
		// Carries no auth material (no sslmode, no secret_ref) per
		// INV-SIGNALS-07.
		//
		// Distinguish the R090 orphan case (target_id does not resolve)
		// from a transient DB error: orphan -> silently omit the field;
		// any other error -> fail the export so the operator sees the
		// problem instead of a misleadingly-clean ZIP with missing
		// identity rows.
		// #716 / R094.1: prefer the immutable source identity shared by the
		// scoped snapshots (so a retargeted target name doesn't relabel the
		// export's top-level block); fall back to the current `targets` row when
		// the scope is empty or its snapshots disagree (per-snapshot identity in
		// snapshots.ndjson is then authoritative).
		if ident, ok := scopeSourceIdentity(scope); ok {
			data["target_identity"] = ident
		} else {
			ident, err := b.store.GetTargetIdentity(opts.TargetID)
			switch {
			case err == nil:
				data["target_identity"] = ident
			case errors.Is(err, sql.ErrNoRows):
				// Orphan — fall through; target_identity stays absent.
			default:
				return fmt.Errorf("target_identity lookup for target_id=%d: %w", opts.TargetID, err)
			}
		}
	}
	if b.unsafeMode && b.unsafeReasonsFunc != nil {
		reasons := b.unsafeReasonsFunc()
		if len(reasons) > 0 {
			data["unsafe_reasons"] = reasons
		}
	}
	return json.NewEncoder(f).Encode(data)
}

func (b *Builder) writeCollectorStatus(zw zipCreator, opts Options, scope *exportScope) error {
	f, err := zw.Create("collector_status.json")
	if err != nil {
		return err
	}

	// Pull runs from the resolved scope. R084/R085: every file in
	// the export draws from the same snapshot set, so
	// collector_status.json reflects only the cycles that actually
	// land in this ZIP — a fresh-install / latest-only export
	// reports just one cycle's collectors per target instead of the
	// daemon's accumulated history.
	scopedRuns := scope.runSet

	// Target-scoped: build status from query runs for that target (MTE-R004).
	if opts.TargetID > 0 {
		targetName := b.resolveTargetName(opts.TargetID)
		statuses := b.applyFreshness(collector.BuildStatusFromRuns(scopedRuns), scopedRuns, true, scope)

		file := collector.CollectorStatusFile{
			SchemaVersion: CollectorStatusSchemaVersion,
			TargetName:    targetName,
			CollectedAt:   time.Now().UTC().Format(time.RFC3339),
			Collectors:    statuses,
		}
		file.Sort()
		return json.NewEncoder(f).Encode(file)
	}

	// Instance-level: use the explicitly-supplied status if any.
	// (collectorStatus is daemon-managed and reflects the most-recent
	// cycle's per-collector outcomes, which the new latest-per-target
	// scope is precisely what the consumer expects.)
	if b.collectorStatus != nil {
		b.collectorStatus.Sort()
		return json.NewEncoder(f).Encode(b.collectorStatus)
	}

	// Unscoped export with no caller-supplied status: synthesise from
	// the scoped runs (post-0.3.1 H-002, refreshed for
	// R084/R085). The legacy behaviour was to write an empty
	// collectors[] array even when matching query runs existed, which
	// made auditors believe nothing had been collected. Synthesising
	// from runs keeps the file non-empty whenever the cycles actually
	// persisted runs. We make no attempt to dedupe across targets —
	// collectors that ran against multiple targets appear once per
	// target/run.
	file := collector.CollectorStatusFile{
		SchemaVersion: CollectorStatusSchemaVersion,
		CollectedAt:   time.Now().UTC().Format(time.RFC3339),
		Collectors:    b.applyFreshness(collector.BuildStatusFromRuns(scopedRuns), scopedRuns, false, scope),
	}
	if file.Collectors == nil {
		file.Collectors = []collector.CollectorStatus{}
	}
	file.Sort()
	return json.NewEncoder(f).Encode(file)
}

// applyFreshness adds R107 freshness metadata to collector_status
// entries. It only applies to the R084 default scope
// ("latest-per-collector"); selector-scoped exports are returned
// unchanged so a forensic --all / --snapshot-id export keeps its
// historical semantics.
//
// For each entry that actually ran (has a timestamp) it records the
// collector's expected cadence and classifies freshness: `fresh` when
// the latest run is at most twice the cadence old, `stale` otherwise.
// Gated/skipped entries get the cadence but no freshness (their
// `reason` already explains the absence). It then appends a
// `never_run` entry for every registered collector that has no run for
// a target in scope, so consumers can distinguish "ran and is current"
// from "never produced data."
//
// withNeverRun is set only for target-scoped exports: the flat,
// instance-level collector_status.json carries no target field, so a
// per-target `never_run` entry there would be ambiguous. Cadence and
// fresh/stale enrichment is unambiguous and applies to both.
func (b *Builder) applyFreshness(statuses []collector.CollectorStatus, runs []db.QueryRun, withNeverRun bool, scope *exportScope) []collector.CollectorStatus {
	// Scheduled exports collapse the snapshot ID, never the observation time.
	if scope.runScope != "latest-per-collector" && scope.runScope != "latest-per-collector-collapsed" {
		return statuses
	}
	now := time.Now().UTC()

	// MKR-R001: enumerate the EXPORT'S engine catalog through the single seam,
	// never pgqueries unconditionally. byID maps collector id -> reporting view.
	cat := catalogFor(engineOf(scope))
	byID := make(map[string]reportCollector, len(cat))
	for _, c := range cat {
		byID[c.ID] = c
	}

	for i := range statuses {
		qd, ok := byID[statuses[i].ID]
		if !ok {
			continue
		}
		statuses[i].Cadence = qd.CadenceString
		// Skip freshness for gated/not-run entries and for engines with no
		// cadence concept (CadenceString == ""; SingleStore). A PostgreSQL
		// collector with a zero cadence still renders "0s", so its prior
		// fresh/stale behavior is preserved (byte-identical).
		if statuses[i].Status == "skipped" || statuses[i].CollectedAt == "" || qd.CadenceString == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339, statuses[i].CollectedAt)
		if err != nil {
			continue
		}
		if now.Sub(ts) <= 2*qd.Cadence {
			statuses[i].Freshness = "fresh"
		} else {
			statuses[i].Freshness = "stale"
		}
	}

	if !withNeverRun {
		return statuses
	}

	// Enumerate eligible-but-never-run collectors per target. A
	// collector gated for a target is recorded as a skipped run every
	// cycle, so a registered collector with no run at all for a cycled
	// target is one whose cadence simply has not fired yet — exactly
	// the "missing coverage" case a consumer needs to see.
	presentByTarget := map[int64]map[string]bool{}
	for _, r := range runs {
		m := presentByTarget[r.TargetID]
		if m == nil {
			m = map[string]bool{}
			presentByTarget[r.TargetID] = m
		}
		m[r.QueryID] = true
	}
	for _, present := range presentByTarget {
		// MKR-R001: never_run entries come from the EXPORT'S engine catalog, so
		// a SingleStore export never gains PostgreSQL collectors as never_run.
		for _, q := range cat {
			if present[q.ID] {
				continue
			}
			statuses = append(statuses, collector.CollectorStatus{
				ID:        q.ID,
				Attempted: false,
				Status:    "never_run",
				Freshness: "never_run",
				Cadence:   q.CadenceString,
			})
		}
	}
	return statuses
}

func (b *Builder) resolveTargetName(targetID int64) string {
	name, err := b.store.GetTargetName(targetID)
	if err != nil || name == "" {
		return fmt.Sprintf("target-%d", targetID)
	}
	return name
}

func (b *Builder) writeQueryCatalog(zw zipCreator, scope *exportScope) error {
	f, err := zw.Create("query_catalog.json")
	if err != nil {
		return err
	}

	catalog, err := b.store.GetQueryCatalog()
	if err != nil {
		return err
	}

	// MKR-R002: a mixed (PostgreSQL + SingleStore) store's query_catalog table
	// carries both engines' collectors. Keep only those belonging to the
	// export's engine, enumerated through the single seam. For a PostgreSQL
	// export every stored row is a pgqueries collector, so nothing is dropped
	// and the exact original value (including a nil/"null" empty catalog) is
	// re-encoded — byte-identical (INV-MKR-02).
	allowed := make(map[string]bool)
	for _, c := range catalogFor(engineOf(scope)) {
		allowed[c.ID] = true
	}
	var filtered []db.QueryCatalogRow
	for _, row := range catalog {
		if allowed[row.QueryID] {
			filtered = append(filtered, row)
		}
	}
	if len(filtered) == len(catalog) {
		return json.NewEncoder(f).Encode(catalog)
	}
	return json.NewEncoder(f).Encode(filtered)
}

// writeQueryRuns emits one NDJSON row per query_run whose
// snapshot_id is in the resolved scope (R084/R085). The set is
// computed once by resolveScope and applies uniformly to runs and
// results so the two files cannot disagree.
func (b *Builder) writeQueryRuns(zw zipCreator, scope *exportScope) error {
	f, err := zw.Create("query_runs.ndjson")
	if err != nil {
		return err
	}

	runs := scope.runSet

	enc := json.NewEncoder(f)
	for _, r := range runs {
		row := map[string]any{
			"id":           r.ID,
			"target_id":    r.TargetID,
			"snapshot_id":  r.SnapshotID,
			"query_id":     r.QueryID,
			"collected_at": r.CollectedAt,
			"duration_ms":  r.DurationMS,
			"row_count":    r.RowCount,
			"error":        r.Error,
			// R118 (#250): the persisted classification crosses the
			// snapshot boundary verbatim, so consumers read an R116
			// owner-only skip as a skip instead of re-deriving it
			// from the SQLSTATE in `error`.
			"status": r.Status,
			"reason": r.Reason,
		}
		setExportVersionFields(row, engineOf(scope), r.PGVersion)
		if err := enc.Encode(row); err != nil {
			return err
		}
	}
	return nil
}

// writeQueryResults emits one NDJSON row per successful run in the
// resolved scope (R084/R085).
func (b *Builder) writeQueryResults(zw zipCreator, scope *exportScope) error {
	f, err := zw.Create("query_results.ndjson")
	if err != nil {
		return err
	}

	runs := scope.runSet

	enc := json.NewEncoder(f)
	for _, r := range runs {
		// Skipped and failed runs legitimately have no payload.
		// Anything not status='success' (with the legacy fallback for
		// pre-status rows where status is empty and error is empty)
		// is allowed to be silently absent.
		if !successfulRun(r) {
			continue
		}

		res, err := b.store.GetQueryResultByRunID(r.ID)
		if err != nil {
			return fmt.Errorf("read result for run %s: %w", r.ID, err)
		}
		// A successful run that has no result payload is a data
		// integrity failure: InsertCollectionAtomic guarantees the
		// pair lands together, so a missing partner means the row
		// was deleted out of band or the storage corrupted.
		// post-0.3.1 M-001 — fail the export instead of silently
		// dropping the row, otherwise audits believe collection
		// produced no data when it actually did.
		if res == nil {
			return fmt.Errorf("missing result payload for successful run %s (query_id=%s)", r.ID, r.QueryID)
		}
		decoded, err := db.DecodeNDJSON(res.Payload, res.Compressed)
		if err != nil {
			return fmt.Errorf("decode result for run %s (query_id=%s): %w", r.ID, r.QueryID, err)
		}
		row := map[string]any{
			"run_id":  r.ID,
			"payload": decoded,
		}
		if err := enc.Encode(row); err != nil {
			return err
		}
	}
	return nil
}

// aggregateCollectionPolicy summarises one collection-time policy flag across
// the packaged snapshots into an honest tri-state-plus-mixed string (#729 /
// CTP). Each snapshot contributes "true"/"false" (recorded) or "unknown" (nil,
// a pre-#729 snapshot). The result is:
//   - "unknown"            — no snapshots, or every packaged snapshot is unknown;
//   - "true" / "false"     — every packaged snapshot agrees on that value;
//   - "mixed"              — the packaged snapshots disagree, OR a recorded value
//     coexists with unknowns.
//
// This guarantees a uniform "false" is reported ONLY when every included
// snapshot was provably collected with that policy — so a consumer can never
// mistake the exporter's current flag for a property of mixed/unknown history.
func aggregateCollectionPolicy(snaps []db.Snapshot, get func(db.Snapshot) *bool) string {
	if len(snaps) == 0 {
		return "unknown"
	}
	sawTrue, sawFalse, sawUnknown := false, false, false
	for _, s := range snaps {
		switch v := get(s); {
		case v == nil:
			sawUnknown = true
		case *v:
			sawTrue = true
		default:
			sawFalse = true
		}
	}
	distinct := 0
	for _, seen := range []bool{sawTrue, sawFalse, sawUnknown} {
		if seen {
			distinct++
		}
	}
	switch {
	case distinct > 1:
		return "mixed"
	case sawTrue:
		return "true"
	case sawFalse:
		return "false"
	default:
		return "unknown"
	}
}

// snapshotSourceIdentity returns the immutable source identity captured on the
// snapshot at collection time (#716 / R094.1) and whether it is populated. A
// pre-#716 snapshot whose source fields were never set (and, post-migration,
// not backfilled — e.g. an orphan) returns ok=false so the caller falls back to
// the current `targets` row.
func snapshotSourceIdentity(s db.Snapshot) (db.TargetIdentity, bool) {
	if s.SourceHost == "" && s.SourceDB == "" && s.SourceUser == "" && s.SourcePort == 0 {
		return db.TargetIdentity{}, false
	}
	return db.TargetIdentity{Host: s.SourceHost, Port: s.SourcePort, DBName: s.SourceDB, Username: s.SourceUser}, true
}

// scopeSourceIdentity returns the single immutable source identity shared by
// every snapshot in scope (#716 / R094.1), or ok=false when the scope is empty
// or the snapshots disagree — e.g. a target retargeted mid-history, where the
// per-snapshot identity in snapshots.ndjson is authoritative and the top-level
// metadata block falls back to the current target row.
func scopeSourceIdentity(scope *exportScope) (db.TargetIdentity, bool) {
	var found *db.TargetIdentity
	for i := range scope.snapshots {
		id, ok := snapshotSourceIdentity(scope.snapshots[i])
		if !ok {
			return db.TargetIdentity{}, false
		}
		if found == nil {
			f := id
			found = &f
			continue
		}
		if *found != id {
			return db.TargetIdentity{}, false
		}
	}
	if found == nil {
		return db.TargetIdentity{}, false
	}
	return *found, true
}

func (b *Builder) writeSnapshots(zw zipCreator, opts Options, scope *exportScope) error {
	f, err := zw.Create("snapshots.ndjson")
	if err != nil {
		return err
	}

	// Cache target_identity lookups within this export so a target
	// with N snapshots only queries `targets` once. `has=false`
	// means orphan (R090 case) — recorded so we don't re-query
	// repeatedly for the same orphan. Transient errors are NOT
	// cached — see below — so a flaky first call for a target
	// gets a second chance on the next snapshot.
	type cachedIdent struct {
		id  db.TargetIdentity
		has bool
	}
	identityCache := make(map[int64]cachedIdent)

	enc := json.NewEncoder(f)
	for _, s := range scope.snapshots {
		row := map[string]any{
			"id":           s.ID,
			"target_id":    s.TargetID,
			"collected_at": s.CollectedAt,
			"payload":      json.RawMessage(s.Payload),
		}
		setExportVersionFields(row, engineOf(scope), s.PGVersion)
		// #729 / CTP: the policy in effect WHEN THIS snapshot was collected,
		// so a consumer attributes sensitivity/unsafe provenance per cycle and
		// not from the current exporter. Tri-state: true/false when recorded,
		// null (JSON) when unknown (pre-#729 snapshot). A nil *bool encodes as
		// JSON null, which is exactly the "unknown" we must not fabricate.
		row["collect_unsafe_mode"] = s.CollectUnsafeMode
		row["collect_high_sensitivity"] = s.CollectHighSensitivity
		// R094: per-snapshot target_identity for multi-target exports
		// (and consistent in single-target exports too — additive). The
		// metadata.json top-level block is still authoritative for
		// single-target exports; this per-row field is what multi-
		// target consumers read to attribute each snapshot to its
		// originating cluster. Absent for orphan snapshots.
		//
		// Distinguish the R090 orphan case from a transient DB error
		// at lookup time. Orphan -> cache and silently omit. Any other
		// error -> fail the export. We do NOT cache transient errors,
		// so the export aborts on first occurrence; an operator's
		// retry then sees a fresh lookup.
		// #716 / R094.1: the snapshot's OWN immutable source identity is
		// authoritative — a retargeted target name must never relabel
		// historical evidence. Fall back to the current `targets` row only for
		// a snapshot whose source identity is empty (pre-#716 + not backfilled,
		// i.e. an orphan).
		if ident, ok := snapshotSourceIdentity(s); ok {
			row["target_identity"] = ident
		} else {
			entry, cached := identityCache[s.TargetID]
			if !cached {
				ident, err := b.store.GetTargetIdentity(s.TargetID)
				switch {
				case err == nil:
					entry = cachedIdent{id: ident, has: true}
					identityCache[s.TargetID] = entry
				case errors.Is(err, sql.ErrNoRows):
					entry = cachedIdent{has: false}
					identityCache[s.TargetID] = entry
				default:
					return fmt.Errorf("target_identity lookup for target_id=%d: %w", s.TargetID, err)
				}
			}
			if entry.has {
				row["target_identity"] = entry.id
			}
		}
		if err := enc.Encode(row); err != nil {
			return err
		}
	}

	return nil
}

// writePerCollectorFiles regroups the export's already-resolved
// in-scope run set into one JSON file per (target_id, query_id) under
// `per-collector/<target_id>/`. R080: the canonical NDJSON layout
// remains authoritative; this directory is a derivative view for human
// browsing.
//
// Issue #322: the view is a STRICT regrouping of scope.runSet — the
// same runs that produced query_runs.ndjson / query_results.ndjson. It
// never re-queries the store with a different or narrower selector, so
// no per-collector run_id or payload can appear that is absent from the
// canonical files. Grouping by (target_id, query_id) preserves target
// attribution: a multi-target export keeps each target's run instead of
// one target silently winning a query_id-only grouping. A missing or
// corrupt payload for a successful in-scope run FAILS the export (same
// guard as writeQueryResults) rather than emitting a zero-row stub.
func (b *Builder) writePerCollectorFiles(zw zipCreator, opts Options, scope *exportScope) error {
	// Latest-run-wins per (target_id, query_id) from the resolved
	// scope. collected_at is RFC 3339 so a lexical compare matches time
	// order.
	type key struct {
		targetID int64
		queryID  string
	}
	latest := make(map[key]db.QueryRun, len(scope.runSet))
	for _, r := range scope.runSet {
		k := key{targetID: r.TargetID, queryID: r.QueryID}
		if cur, ok := latest[k]; !ok || r.CollectedAt > cur.CollectedAt {
			latest[k] = r
		}
	}

	// Stable file ordering inside the ZIP for deterministic output.
	keys := make([]key, 0, len(latest))
	for k := range latest {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].targetID != keys[j].targetID {
			return keys[i].targetID < keys[j].targetID
		}
		return keys[i].queryID < keys[j].queryID
	})

	// Cache target-name lookups so a multi-collector target resolves
	// its name once.
	nameCache := make(map[int64]string)

	for _, k := range keys {
		r := latest[k]

		entry := map[string]any{
			// run_id ties this file back to the canonical
			// query_runs.ndjson so consumers (and the #322 tests) can
			// verify the strict-regrouping invariant.
			"run_id":       r.ID,
			"target_id":    r.TargetID,
			"query_id":     r.QueryID,
			"collected_at": r.CollectedAt,
			"duration_ms":  r.DurationMS,
			"row_count":    r.RowCount,
		}
		setExportVersionFields(entry, engineOf(scope), r.PGVersion)

		// Status: explicit if recorded; fall back to error-derived for
		// pre-migration rows. Mirrors collector.BuildStatusFromRuns.
		status := r.Status
		if status == "" {
			if r.Error != "" {
				status = "failed"
			} else {
				status = "success"
			}
		}
		entry["status"] = status
		if r.Reason != "" {
			entry["reason"] = r.Reason
		}
		if r.Error != "" {
			entry["detail"] = r.Error
		}

		name, ok := nameCache[r.TargetID]
		if !ok {
			name = b.resolveTargetName(r.TargetID)
			nameCache[r.TargetID] = name
		}
		entry["target_name"] = name

		// Row payload only for successful runs. Skipped/failed runs
		// describe themselves with status + reason/detail.
		//
		// Issue #322: for a successful in-scope run a missing or corrupt
		// payload is a data-integrity failure — fail the export with the
		// same guard writeQueryResults applies, never a zero-row stub.
		if status == "success" {
			res, err := b.store.GetQueryResultByRunID(r.ID)
			if err != nil {
				return fmt.Errorf("read result for run %s (query_id=%s): %w", r.ID, r.QueryID, err)
			}
			if res == nil {
				return fmt.Errorf("missing result payload for successful run %s (query_id=%s)", r.ID, r.QueryID)
			}
			rows, err := db.DecodeNDJSON(res.Payload, res.Compressed)
			if err != nil {
				return fmt.Errorf("decode result for run %s (query_id=%s): %w", r.ID, r.QueryID, err)
			}
			entry["rows"] = rows
		}

		f, err := zw.Create("per-collector/" + strconv.FormatInt(r.TargetID, 10) + "/" + r.QueryID + ".json")
		if err != nil {
			return err
		}
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		if err := enc.Encode(entry); err != nil {
			return err
		}
	}

	return nil
}
