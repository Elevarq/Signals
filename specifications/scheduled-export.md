# Scheduled auto-export (SE)

## Status

ACTIVE

- **Prefix:** `SE`
- **Issue:** [#350](https://github.com/Elevarq/Signals/issues/350)
- **Status:** ACTIVE

## Purpose

Signals collects and stores its data on a schedule. Scheduled auto-export
adds the ability to **write the latest snapshot export to a configured file
location on that schedule**, so the destination always holds a fresh export
with no per-cycle operator action.

This is a self-contained Signals capability: **collect → store →
export-to-a-file-location, repeated on the collection schedule.** What (if
anything) consumes the exported files is out of scope; Signals has no
knowledge of any downstream consumer.

## Configuration

| Setting | Env | YAML | Default | Meaning |
|---|---|---|---|---|
| Enable | `SIGNALS_EXPORT_ON_COLLECT` | `export_on_collect` | `false` | Write an export after each collection cycle. |
| Destination | `SIGNALS_EXPORT_DEST` | `export_dest` | `""` | Directory to write exports into. |

Scheduled export runs only when enabled **and** a non-empty destination is
set; otherwise it is a no-op (existing behaviour unchanged).

## Rules

- **SE-R010** — When enabled, Signals writes the **latest-snapshot** export
  (the default export scope — the newest snapshot per target, the same scope
  a filterless on-demand export uses) to the destination **after every
  completed collection cycle**: the initial baseline cycle, each scheduled
  poll, and each on-demand collection.
- **SE-R011** — Each export is written to a **flat file** in the destination
  directory named `<instance-id>-t<target-id>-<UTC-timestamp>.zip` (no subdirectories).
  The instance-id component disambiguates several Signals instances writing
  to one shared directory; the nanosecond timestamp makes each file unique
  so a new export never overwrites a prior one. The instance-id is sanitized
  to `[A-Za-z0-9._-]` (other runs of characters collapse to `_`); a blank
  instance-id falls back to `signals`.
- **SE-R012** — The write is **atomic**: the export is written to a temporary
  file and published in one atomic operation. Linux filesystems supporting
  anonymous temporary files use a link from the completed descriptor.
  The file has no directory entry until then, so process exit reclaims an
  interrupted transfer. Other destinations retain the named temporary file
  and rename path. Remove the transfer on failure. If the server is
  unavailable, retry removal of only this operation's named file within
  a bounded window on the single delivery worker. Check file identity
  before retrying. Retry transient descriptor identification errors within
  the same delivery deadline. Do not unlink by name if identification fails.
  Use a dedicated exchange with trusted writers. The filesystem cannot
  atomically compare and unlink a path against a concurrent hostile rename.
  Report failed cleanup if access cannot be restored.
  Never sweep temporary names or remove a replacement file.
- **SE-R013** — A failed export (build error, unwritable destination) is
  **logged and skipped**; it MUST NOT disrupt or fail the collection cycle.
- **SE-R014 (archive finalization is the success signal — #717 / F11)** — The
  export builder (`export.Builder.WriteTo`) MUST treat finalization of the ZIP
  as part of success and return any error from it. The ZIP central directory
  and final buffered output are flushed when the `zip.Writer` is **closed**,
  which can fail (short write, closed pipe, disk-full) **after** every entry
  writer has returned success. `WriteTo` MUST therefore close the writer
  explicitly and return that error, never discard it in a deferred close — so a
  truncated/corrupt archive can never be reported as a successful export. The
  scheduled exporter relies on this: a non-nil `WriteTo` result removes the
  temporary file and promotes/uploads **nothing** (SE-R012/SE-R013), so a
  failed finalization is never renamed into place or `PutObject`-ed as a
  completed artifact.
- **SE-R015 (per-target delivery isolation — #721 / F15)** — `ExportLatest`
  delivers one file per target and MUST NOT let one target's delivery failure
  abort the delivery of the other, independent targets. A per-target error is
  recorded and the loop continues to the remaining targets; the method returns
  every file it successfully wrote plus the **aggregate** of the per-target
  errors (`errors.Join`). (Before #721 the first target error returned early,
  so a single bad target starved every later target of its push.)
- **SE-R016 (bounded, coalesced, non-blocking delivery — #721 / F15)** —
  Delivery MUST be decoupled from collection and startup so a hung or slow sink
  cannot gate API/readiness startup, stall the collection loop, or build an
  unbounded backlog:
  - **Non-blocking trigger.** Both the initial push (when push is first
    enabled) and the post-cycle hook trigger delivery via `Deliver(ctx)`, which
    returns immediately. It MUST NOT run the delivery inline on the startup path
    or inside the collector's cycle. Startup proceeds to start the collector and
    API regardless of sink health; a cycle completes without waiting on the
    sink.
  - **Finite deadline.** Each delivery runs under a bounded context
    (`deliveryTimeout`, a finite default, overridable) so a hung sink delivery
    is cancelled rather than hanging forever. Cancellation is honoured at the
    boundaries that can block on the network sink (the S3 `PutObject` takes the
    bounded context).
  - **Directory isolation (#1045).** Finish and sign one target archive
    at a time on private local storage beside SQLite, with mode 0600 and
    no persistent staging path. Release the R110 lock before streaming
    it to the destination temporary file. A blocked filesystem call may
    outlive the deadline. Report expiry while it is blocked, retain one
    worker and at most one local archive, and let retention and collection
    proceed. Check cancellation during assembly and transfer and before
    rename. If cancelled, remove the incomplete transfer when I/O returns.
    A local staging error must fail delivery without publishing a ZIP.
  - **Coalescing, bounded work.** At most **one** delivery runs at a time
    (single-flight). A trigger that arrives while a delivery is in flight is
    **coalesced** (dropped), not queued — so a sink outage can never accumulate
    an unbounded queue of pending deliveries or goroutines. Because each
    delivery reads the *latest* snapshot per target at run time, coalescing
    preserves latest-per-target semantics. After a blocked transfer releases
    the worker, the next cycle delivers current evidence. A blocked
    destination may lag by multiple cycles.
  - **Observable.** Delivery outcome (written count / error) and coalesced
    triggers are logged so an operator can see a backlog/outage without it
    affecting collection.
- **SE-R017 (single-snapshot-per-DB artifact — #865)** — The scheduled /
  on-collect per-target export MUST emit a **single-snapshot** artifact: the
  delivered ZIP for a target MUST carry runs from exactly **one** `snapshot_id`
  in `query_runs.ndjson`, and `metadata.json.snapshot_count` MUST be `1`.

  The constraint exists because the Analyzer inbox classifies an artifact with
  **more than one distinct `snapshot_id` in `query_runs`** as a legacy
  *multi-snapshot* export (the authoritative wire signal) and ingests it
  `history_only` — registering the database but **skipping analysis stages
  4..8**, so auto-delivered snapshots never refresh findings. The default
  export scope (R084, "latest run of each collector per active target")
  deliberately spans snapshots when a target's collectors run on different
  cadences, so the bare default scope produces a multi-snapshot artifact and is
  therefore WRONG for auto-delivery.

  The resolution MUST preserve full collector coverage — it is NOT the
  `--snapshot-id <newest>` scope, which would drop collectors not due in the
  newest cycle. Instead it takes the R084 latest-per-collector run set (every
  collector's most recent run, cadence-independent) and **collapses** it under
  the single newest snapshot for the target: every run's `snapshot_id` is
  re-stamped to that newest id and `snapshots.ndjson` / `snapshot_count` reflect
  that one snapshot. The result is a single-snapshot artifact with no loss of
  collector coverage — exactly the `canonical_replacement` ("Elevarq Signals
  single-snapshot export") the Analyzer names. Manual `signalsctl export`
  (operator/forensic) is unchanged: it keeps the multi-snapshot default and
  `--all` scopes.

  For automatic delivery, the latest snapshot must itself contain a
  successful run with a result. Reject the target before regrouping when
  the newest cycle has only skips or failures. Never attach historical
  successes to a failed cycle and publish it as current. Preserve mixed
  cadence coverage on a successful cycle and keep manual history available.
  The single-snapshot form retains each collector's original collection
  time, cadence and freshness from R107. A fresh fast collector must not
  make an older daily collector appear current. Include eligible collectors
  that have never run under the same target-scoped rule as a manual export.

  Before collapsing, validate that every selected run belongs to the
  requested target and one captured source and engine (R084, R094.1,
  MERC-R009). A missing or ambiguous identity, an empty scope, or a target
  with a changed connection and no matching latest snapshot must produce
  a delivery error for that target without publishing a file (#1041).
  The daemon compares the captured host, port, database, user and engine to
  the enabled configuration at delivery time, including before the first
  successful collection at startup or after a reload. The persisted targets
  table may still describe the previous configuration. Other targets continue
  under SE-R015. Collection policy metadata aggregates every contributing
  snapshot before collapse (CTP-R002), even if only one snapshot ID is emitted.

- **SE-R018 (directory retention, #1034)** — Apply count and age limits
  only within the literal destination directory, even when its name contains
  glob characters. Count only regular files with the exact sanitized instance,
  target and generated UTC timestamp (for example `20261215T070603.123456789Z`).
  Ignore directories, symlinks and unrelated names. Keep the newest exports
  by filename for count limits and use modification time for age limits.
  Use the same cleaned path for publication, inspection and removal.
  Log an age beyond the duration range and apply only the count limit.

## Invariants

- **SE-INV-01** — Scheduled export never changes what is collected or stored,
  nor the export ZIP's contents; it only writes the already-defined
  latest-snapshot export to a file on the collection schedule.
- **SE-INV-02** — Files are flat in the destination (no per-target
  subdirectories), so a flat-directory consumer sees every export.
- **SE-INV-03 (#721)** — Sink health never gates the core: a blocked, slow, or
  failing export destination cannot prevent API/readiness startup, stall the
  collection loop, or accumulate unbounded pending work. Collection continues at
  its cadence through a sink outage, and delivery resumes on its own once the
  sink recovers.
- **SE-INV-04 (#865)** — Every auto-delivered per-target artifact carries
  exactly one distinct `snapshot_id` in `query_runs.ndjson` and
  `snapshot_count == 1`, with no collector coverage lost relative to the R084
  latest-per-collector scope. The Analyzer therefore always analyzes an
  auto-delivered snapshot (never `history_only`).

## Acceptance cases

- **SE-AC-1 (normal)** — With `SIGNALS_EXPORT_ON_COLLECT=true` and
  `SIGNALS_EXPORT_DEST=<dir>`, a fresh `<instance>-t<target>-<ts>.zip` appears in
  `<dir>` after each collection cycle, unattended.
- **SE-AC-2 (boundary — shared destination)** — Two Signals instances with
  distinct instance-ids exporting to one directory never collide (distinct
  filename prefixes); distinct cycles never overwrite (distinct timestamps).
- **SE-AC-14 (literal retention, #1034)** — Populate `exchange[1]` and
  `exchange1` with identically named exports. Prune the older exports in
  `exchange[1]` by count and by age. Preserve every sibling file. In the
  exchange, leave other instances, targets, malformed names, directories
  and symlinks intact and exclude them from the count. Test different
  modification times under a symlink followed by a parent component.
  A 106752-day limit must preserve the new ZIP and still honor the count.
- **SE-AC-3 (failure)** — When the export build fails or the destination is
  unwritable, no partial/temp file remains and the collection cycle
  completes normally (SE-R012/SE-R013). For interrupted named transfers,
  restore the server inside the retry window, verify removal on the server
  and preserve unrelated and substituted paths.
- **SE-AC-4 (disabled)** — With the feature off (default), no files are
  written and behaviour is byte-identical to before.
- **SE-AC-11 (blocked directory, #1045)** — Pause a real signed ZIP
  mid-transfer across its deadline. Confirm the timeout is visible and that
  several further collections and retention passes complete without a
  second transfer or any visible ZIP. Release the writer, check cancellation
  and cleanup, then verify the latest archive and joinable payloads on
  recovery and restart. Exercise shutdown cancellation, failed staging and
  S3 deadline handling separately.
- **SE-AC-12 (abrupt exit, #1045)** — On a Linux filesystem supporting
  anonymous transfer, terminate a writer mid-copy repeatedly. No temporary
  or partial file may survive. Leave unrelated files untouched. A new
  process can publish the complete artifact as a non-root user.
- **SE-AC-9 (single-snapshot — #865)** — For an on-collect export of one target
  whose collectors span cadences (runs exist across several snapshots), the
  delivered ZIP carries exactly **one** distinct `snapshot_id` in
  `query_runs.ndjson` and `metadata.json.snapshot_count == 1`, while still
  carrying the latest run of every collector (no coverage dropped). Contrast:
  the bare default scope over the same store yields `> 1` distinct
  `snapshot_id`.

- **SE-AC-10 (retargeting, #1041)** — Collect A, reuse its name for B and
  collect overlapping and disjoint queries on two cadences. Repeat with a
  changed database and a changed engine, then reopen the store. Verify the
  scheduled ZIP signature, identity, single snapshot, run IDs and payloads.
  Only B's latest observations from both cadences may appear. A's explicit
  snapshot still identifies A. Before B has any evidence, a changed
  connection must fail delivery and leave no artifact. A scope without a
  captured identity must also fail closed. Repeat at startup and after reload
  before an upsert and after a failed first collection, including an engine-only
  change. With mixed sensitivity and unsafe policy across two contributing
  cycles, the signed archive must report both policies as mixed.

- **SE-AC-13 (freshness, #1042)** — Store a successful slow query, then
  a permission-only cycle. No new scheduled archive may be published for
  the failed attempt. The next success must publish again, including the
  older slow result and its original collection time. Explicit historical
  export must remain available throughout.

## S3 destination (#472)

`export_dest` is overloaded: in addition to a local directory it accepts an
`s3://bucket/prefix` URI, in which case each per-database export is uploaded
directly to S3 instead of written to a local file. This closes the Cloud
delivery path (Signals → S3 → analyzer inbox) with no local-file + uploader
workaround. All of SE-R010/SE-R011 (latest-per-target, one object per database,
flat `<instance>-t<targetID>-<ts>.zip` keys) apply unchanged; only the storage
backend differs.

Configuration: `export_s3_region` / `SIGNALS_EXPORT_S3_REGION` (optional; the
pod's ambient region when empty) and `export_s3_kms_key_id` /
`SIGNALS_EXPORT_S3_KMS_KEY_ID` (optional).

### Rules

- **SE-R020** — When `export_dest` begins `s3://`, the exporter uploads each
  per-target export with a single `s3:PutObject` to
  `s3://<bucket>/<prefix>/<instance>-t<targetID>-<ts>.zip`. It MUST NOT list,
  get, or delete — the delivery identity needs exactly one action.
- **SE-R021** — Credentials come only from the default AWS chain (IRSA /
  instance role). No static keys appear in config, env, logs, or state.
- **SE-R022** — Every object is written server-side encrypted: SSE-S3 (AES256)
  by default, or SSE-KMS with `export_s3_kms_key_id` when set. No ACL is set.
- **SE-R023** — A completed PutObject is atomic, so a consumer never observes a
  partial object; no temp/rename is used. A failed PutObject is returned to the
  post-cycle hook, logged, and skipped — it never disrupts collection (SE-R013).
- **SE-R024** — Retention (`export_retention_days` / `export_max_files`) is a
  no-op for the S3 backend; S3 retention is an object-lifecycle rule, because
  pruning would require list/delete (violating SE-R020).
- **SE-R025** — A malformed `s3://` URI (missing scheme or empty bucket) fails
  loud at config validation (startup), like other config errors.

### Acceptance cases (S3)

- **SE-AC-5 (normal)** — With `export_dest=s3://b/p` and two targets, a cycle
  issues two PutObjects with per-database keys under `p`, SSE-S3.
- **SE-AC-6 (KMS)** — With `export_s3_kms_key_id` set, PutObject uses SSE-KMS
  with that key.
- **SE-AC-7 (failure)** — A PutObject error is returned to the hook and logged;
  the collection cycle completes normally (no panic).
- **SE-AC-8 (invalid)** — `export_dest=s3://` (empty bucket) fails config
  validation at startup.
