# Changelog

All notable changes to Elevarq Signals will be documented in this file.

This project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [2.0.0-rc.3.1]

- Verify BuildKit OCI attestations against their platform image during staging.
  The application and customer installation instructions are unchanged from RC3.

## [2.0.0-rc.3]

- Install the packaged Helm application version by default and apply database
  egress rules to the effective target ports.
- Protect structured credentials in diagnostic data before storage and
  export. Treat existing snapshots as sensitive.
- Save CLI exports privately, preserving the previous file on transfer errors.
- Reject impossible collection dates at startup and prevent repeated immediate
  runs when a schedule has no future occurrence.
- Verify the shipped installation kit, candidate image and storage access,
  and include updated dependency notices in the distribution.

## [2.0.0-beta.7]

### Installation and collection

- The image uses a named non-root account and prepares private data and
  credentials separately from the shared snapshot directory. Existing
  standalone installations can still mount their credential directory.
- With a mixed PostgreSQL profile, optional privilege checks retry alongside
  the next due collection. All-denied profiles still report failure (#1116).
- Preserve collected text when converting source encodings to UTF-8 (#1100).

### Security

- Refresh Go dependencies and pinned workflow actions (#1113, #1114).

## [2.0.0-beta.6]

### Installation and storage

- Install standalone Signals with Docker Compose using the included
  [installation guide](deploy/standalone/INSTALL.md). The shell installer
  remains optional. The guide covers two PostgreSQL targets and one MySQL
  target, verified TLS, role grants and an independent export check.
- Choose a non-root UID and GID plus a shared group for the export reader.
  Defaults are UID and GID 10001 and shared GID 2000. The one-time
  provisioning step prepares new volumes and restricts credential files to
  the configured user. Existing bind-mounted exchange directories retain
  their ownership. See [storage options](deploy/standalone/STORAGE.md).
- Scheduled ZIP exports now use mode 0640. Add readers to the configured
  shared group before upgrading. Manual file exports remain private (0600).
  The example keeps the newest 168 archives per target. Set
  `export_max_files: 0` to retain every archive.

### Collection and reliability

- Keep previously collected results separate when a target changes.
  Exports report collector freshness and distinguish a skipped cycle from a
  cycle with no work due.
- Bound large MySQL-family and ClickHouse results before storage. A skipped
  result includes its reason. A stalled export no longer holds up collection
  cleanup.
- Validate the installation plan before provisioning and improve diagnostics
  for credential paths, TLS and database access.

### Security and builds

- Keep generated command binaries out of the source distribution. Verify
  CI tool downloads and the Go version embedded in staged binaries.

## [2.0.0-beta.5] - 2026-12-14

### Added

- **Customer configuration facade (`config.yaml`)** — a standalone deployment is
  now configured with ONE customer-facing file: `defaults` (ca_file,
  collection_interval), `export_directory`, and `databases[]` (name, engine,
  host, database where applicable, username, optional per-target overrides).
  Parsed directly into the in-memory configuration (no generated internal file);
  the advanced `signals.yaml` schema is unchanged; facade-vs-advanced is decided
  by document content, not file name. Fail-loud strict parsing; no customer
  field names a container internal. All five engines (#1015).
- **Non-root host installer (`signals-install.sh`)** — `up` derives its plan
  from the same loader the daemon uses (`signalsctl print-install-plan`),
  prompts securely for each missing database credential, provisions them as
  mode-0600 uid-10001 files inside a Docker volume (no host chown, no secret in
  YAML/argv/history/logs), validates CA readability and export-directory
  writability AS the runtime uid before starting anything, and never modifies
  customer-owned paths. `set-credential` rotates one credential; a config.yaml
  edit is applied on the next `up` (config-sha256 service label, #1025).
  Plan-time charset validation blocks compose injection and mis-mounts
  (#1016).
- **Per-target TLS opt-out (`tls: false`)** — TLS remains the secure default
  (full certificate + hostname verification); an explicit per-target
  `tls: false` permits an unencrypted connection to a database that does not
  serve TLS, in every environment including production, with a clear
  non-blocking security warning at startup and on every reload. No automatic
  fallback in either direction; no encrypted-but-unverified mode is
  expressible; mixed TLS and non-TLS targets coexist in one config.yaml
  (#1028).
- **System-trust-store TLS** — verify-full/verify-ca with no configured CA now
  verify against the host system trust store (explicit CA files still pin
  exactly as before); on the PostgreSQL path this is deterministic via pgx's
  `sslrootcert=system` (#1018).
- **Native-Linux installer end-to-end gate** — TC-CIM-01..07 execute against a
  built image on a real Linux Docker Engine as a mandatory CI gate: mixed
  4-target TLS/plaintext customer config, secret-leak sweep, negatives that
  prove nothing-starts, idempotency/rotation, a real Docker-engine restart
  recovery, a cross-uid export consumer, and a no-downgrade proof (#1021).

### Fixed

- **Diagnostics use the collector's effective connection security** — doctor
  and conntest now carry the SAME root source as the collector for every
  auth method: the pinned CA when configured (previously mTLS-only, causing
  false doctor C4/C5 failures against private-CA targets), the system trust
  store for no-CA verify-full, and explicitly authorized plaintext. Genuine
  certificate failures remain visible (#1005).

### Added (qualification infrastructure)

- **G6 Kubernetes-PVC upgrade qualification gate** — a real kind cluster installs
  each prior version (1.9.0, beta.1, beta.2, beta.3) on a real PersistentVolumeClaim
  and `helm upgrade`s to the candidate image on the same PVC under the chart's
  Recreate strategy, asserting migration completion, data preservation, post-upgrade
  collection, and idempotent restart. It is a distinct, fail-closed proof from the
  Docker named-volume variant (a Docker result can never be reported as a K8s-PVC
  result), reuses the shared preservation oracle, and captures the writer's
  terminated exit status before pod removal + verifies exclusive PVC access before
  reading the store (#961).
- Standalone clean-room acceptance for Elevarq Signals as a GitHub-hosted CI
  workflow (`.github/workflows/standalone-cleanroom.yml`) and harness
  (`scripts/release-gates/ci-infra/standalone-cleanroom.sh`). On a stock
  `ubuntu-24.04` runner with `contents: read` only (no secrets, no
  `packages:write`, no environment), it installs the PUBLISHED candidate image
  pulled ANONYMOUSLY from public ghcr — never a source build and with no
  commercial dependency (no Analyzer/Workbench/Insight, no commercial license,
  no `registry.elevarq.com` credentials). The scenario runs ONE Signals
  instance simultaneously monitoring two PostgreSQL targets plus one MySQL
  target (least-privilege roles: PG `pg_monitor`, MySQL `SELECT, PROCESS`) and
  asserts: documented install reaching Ready (authenticated `/status` +
  `/readyz`), first collection covering all three targets, manual
  collect+export, a genuinely scheduled unattended export (new ZIP with no
  manual trigger), a different-UID non-root consumer reading the `0644` handoff
  ZIP, config/targets/history surviving a restart on the same volume, and
  recorded elapsed install time. Primary path is Docker; a second job exercises
  the Helm path on kind, installing the corrected #976 chart (per-target engine
  rendering) from the in-repo OSS source with the candidate image loaded by
  digest (`CLEANROOM_CHART_VERSION` installs a published OCI chart tag instead,
  once candidate #9 publishes one); a third job runs the native linux/amd64
  binaries SHA-256-verified against the distributed `SHA256SUMS`.
  The standalone clean-room is a MANDATORY gate at BOTH authorization points
  (#980): all three installation methods run as `ci.yml` jobs aggregated by
  `ci-gate` (a failed/cancelled/skipped leg blocks merge), and a `G_CLEANROOM`
  gate in `qualify-candidate.yml` runs them against the candidate image+chart
  digests and is in `MANDATORY_GATES` + the fail-closed aggregator (missing or
  failed standalone evidence rejects promotion). Bidirectional enforcement is
  regression-guarded (`tests/release_enforcement_contract_test.go` audits from
  the required gate set toward its enforcement; `RAG-R005`/`INV-RAG-02`). The
  on-demand `standalone-cleanroom.yml` is `workflow_dispatch`-only. Fixture
  readiness reuses the #934/#943 authenticated-TCP helpers (`pg_server_ready`,
  `mysql_server_ready`) for both PostgreSQL and MySQL — readiness is proven by
  authenticated SQL over the networked endpoint, never `pg_isready`, a socket
  ping, or an open port, so the monitoring-role grants cannot race the
  database's first-boot init (the `ERROR 2002` class); guarded by the new
  `cleanroom-readiness-selftest`. (#947, #980)

### Fixed

- **Release-control: one authoritative, nine-gated publication path** (#984).
  `release-staged.yml`'s integrated `qualify`(G1–G6)+`promote` jobs were retired
  — they could publish customer artifacts after only G1–G6, bypassing the
  mandatory nine-gate contract and RSR-R013. `release-staged.yml` is now
  BUILD-ONLY (build-once + immutable inventory). Customer-facing publication is
  reachable only through `promote-candidate.yml`, gated by `consume-decision.py`
  over the `qualify-candidate.yml` nine-gate decision (`qualified` +
  `all_mandatory_satisfied` + digest match, behind the `production` owner
  approval). `release.yml` remains retired fail-closed. Guarded by
  `tests/release_publication_path_test.go` (RAG-R006/INV-RAG-03) plus the
  behavioural `promote-authz-negatives-selftest`. No product or chart change.
- **Helm chart now renders every supported per-target field, including
  `engine`** (#976). The config template previously emitted no `engine` for
  either the single `target` block or the `targets[]` list, so a
  MySQL/MariaDB/SingleStore/ClickHouse target configured through the chart was
  silently treated as PostgreSQL (`config.go`: empty engine => postgresql) and
  a heterogeneous install (e.g. PostgreSQL + MySQL in one instance) was
  impossible via Helm. Both target surfaces now render through a single shared
  `signals.target.render` helper that: renders `engine` validated against
  `SupportedEngines` (an unsupported value FAILS `helm template` — via both
  `values.schema.json` and a template `fail`, never a silent downgrade to
  PostgreSQL); applies the engine-aware default port (5432 PostgreSQL / 3306
  MySQL-wire / 9000 ClickHouse) and dbname (`postgres` for PostgreSQL only — a
  non-PostgreSQL target no longer borrows the PostgreSQL `postgres` database,
  ECONN-R001/R002); and renders the previously-dropped `secret_json_key`,
  `max_cache_ttl`, `pgpass_file`, per-target `enabled`, and the `collectors`
  sensitivity profile (`profile`/`include`/`exclude`). The single `target` also
  gains the generic `passwordFile`/`passwordEnv`/`pgpassFile` references.
  The render path branches on field PRESENCE (`hasKey`), not truthiness, so an
  explicitly-set `enabled: false`, an explicit non-default `port`, or an
  explicit `dbname: ""` on a PostgreSQL target SURVIVES render verbatim and is
  never dropped or overridden by a chart default (HMT-R010). Invalid
  configurations fail closed: an unsupported engine fails `helm template`; an
  unsupported/denylisted field is rejected by the daemon loader
  (`config.Load`, CFG-R001); an incompatible auth/TLS combination (a
  token/secret method with `sslmode` weaker than `verify-full`) is a hard
  `ValidateStrict` error. The complete authoritative per-field mapping is in
  `specifications/helm_multi_target.md`, Appendix A. This is a chart-only change
  folded into the `2.0.0-beta.4` chart; the daemon/config schema already
  accepted these fields, so the app image is unchanged (appVersion / image.tag
  stay `2.0.0-beta.4`). Verified end to end by the kind runtime acceptance
  (`helm-heterogeneous-runtime`): a 2 PostgreSQL + 1 MySQL install where all
  three targets collect with their configured engines, plus the negative cases.

- **G3 qualification producer now selects the database client per engine from a
  single resolver**, so the SingleStore leg always uses the `singlestore` client
  (its image ships no mysql/mariadb client) across readiness, role creation,
  server-version capture and privilege verification. Previously `verify_least_priv`
  keyed on engine family and ran the mysql/mariadb client against SingleStore,
  which exited 127 and FATAL'd the leg before the candidate ran. Mandatory
  qualification operations no longer suppress diagnostics — failures surface
  credential-redacted stderr and the client exit status (#970).
- **G3 producer creates the `app` database for the SingleStore fixture.** The
  candidate connects to `dbname=app` for the whole mysql family; mysql/mariadb get
  it from `MYSQL_DATABASE=app`, but SingleStore (no default user database, no such
  env) was left without it, so — once #970 let the candidate reach SingleStore —
  every collection failed with `Error 1049 Unknown database 'app'` and the leg
  produced no export. The fixture now creates `app` explicitly via the singlestore
  client (#974).

## [2.0.0-beta.4] - 2026-12-08

Recovery release. Beta.2 and Beta.3 were published from the PostgreSQL-only
`main` line and silently dropped the entire multi-engine implementation
(MySQL, MariaDB, SingleStore, ClickHouse) that shipped in Beta.1 — a release
engineering failure. **Beta.2 and Beta.3 are defective and withdrawn from
customer distribution; their tags and artifacts are retained only for incident
investigation.** Beta.4 consolidates the Beta.1 multi-engine baseline
(`db45491`) with the approved hardening improvements from the `main` line onto
a single authoritative branch.

### Added

- Consolidated the multi-engine collection line (PostgreSQL, MySQL, MariaDB,
  SingleStore, ClickHouse) with the `main`-line hardening work: signed snapshot
  manifests, guided onboarding (`connect auto`, `add-target`, `print-grant`),
  boot-time export-destination writability preflight, and the single-snapshot
  scheduled-export artifact.

### Fixed

- **Export directory is created world-traversable (`0o755`) and snapshot
  handoff files are forced to `0o644` independent of the process umask**, so a
  different-UID consuming service can traverse the export directory and read the
  handoff ZIP without cross-UID ownership configuration (#871, #882).
- **Signed snapshot manifest brought into conformance with the active
  snapshot-at-rest-hardening specification** (#864).
- **Guided connection diagnostics no longer permit lowering TLS below the
  daemon's enforced policy for cloud/IAM authentication methods** (#881).

## [2.0.0-beta.3] - 2026-12-08

Onboarding + delivery robustness for self-hosted PostgreSQL: a boot-time
export-destination writability preflight, and non-interactive `connect auto`
for a plain non-TLS + password target.

### Added

- **Export-destination writability preflight (#882).** When scheduled export
  targets a local directory, Signals now `mkdir -p`s it and verifies it is
  writable by the runtime uid (10001) at startup, failing loud at boot with a
  concrete remedy (chown to uid 10001, a named docker volume, or K8s
  `fsGroup`) — instead of failing late at the first delivery with `create
  temp: ... permission denied`. The check is skipped for `s3://` destinations.
- **`connect auto --sslmode` / `--password-env` (#881).** `signalsctl connect
  auto` can now onboard a plain self-hosted non-TLS + password PostgreSQL
  non-interactively: `--sslmode` (one of `disable|allow|prefer|require|
  verify-ca|verify-full`, default `verify-full` — the secure default is
  unchanged) sets the TLS mode for both the diagnostic and the emitted config
  block, and `--password-env NAME` reads the password from an environment
  variable instead of prompting. The cloud/IAM methods still require
  `verify-full` (enforced by config validation), so the relaxation applies
  only to the `password` method; no credential is ever printed.

## [2.0.0-beta.2] - 2026-12-08

Beta of the 2.0.0 line. Hardens the snapshot store and makes the
Signals→Analyzer snapshot handoff zero-config (no cross-uid chown), plus a
guided onboarding flow.

### Added

- **Guided onboarding (#870).** `signalsctl add-target <dsn>` infers engine
  and default port and validates connectivity; `signalsctl print-grant
  --engine <...>` emits the exact least-privilege monitoring SQL (pg_monitor
  for PostgreSQL; never a superuser); `--target-id` now accepts the target
  name as well as the numeric id.
  > **Correction (#880):** the single guided-onboarding command is
  > `signalsctl connect auto` (auto-detects platform + identity, selects the
  > auth method, resolves the credential, runs the verify-full diagnostic,
  > validates the role is read-only, and prints a ready-to-use target config
  > block or the exact grant to apply; `--write <path>` appends it to the
  > config). `add-target` and `print-grant` are lower-level helpers, not the
  > guided flow — see the Beta.4 entry and the CLI reference. This note
  > corrects the onboarding wording above (the cut Beta.2 tag is immutable).
- **Signed export manifest (#864).** Every export ZIP carries a
  `manifest.json` + detached Ed25519 `manifest.json.sig`, so a snapshot is
  tamper-evident and its origin is verifiable.

### Changed

- **Single-snapshot scheduled export (#865).** The scheduled / on-collect
  export now emits a single-snapshot-per-database artifact (`snapshot_count`
  == 1) so the Analyzer analyzes it instead of classifying a multi-snapshot
  bundle as `history_only` and skipping analysis. Full collector coverage is
  retained; manual `signalsctl export` scopes are unchanged.
- **Zero-config cross-uid handoff (#871).** The scheduled handoff ZIP is
  written `0644` (world-readable) so an Analyzer running as a different uid
  reads it out of a shared inbox with no `chown` and no shared-group step;
  trust is the signed manifest, not filesystem permissions. The private
  at-rest files (SQLite db + `-wal`/`-shm` sidecars, the signing key, and the
  manual CLI `-o` export) remain `0600`.

### Security

- **SQLite snapshot hardened at rest (#864).** The database and its sidecars
  are created `0600`; the encrypted-volume production requirement is
  documented (an unencrypted local path / `emptyDir` is unsupported for
  production).

## [1.9.0] - 2026-11-20

PostgreSQL 19 GA support. Signals now collects from, and is live-CI-qualified
against, the final PostgreSQL 19.0 release — PostgreSQL only (MySQL/MariaDB
multi-engine collection remains on the POC branches and is not part of this
release).

### Added

- **PostgreSQL 19 in the required live CI matrix (#815).** The `integration-pg`
  job now exercises the full per-collector output/type contract against a live
  GA `postgres:19` image under the non-superuser `signals` monitoring role,
  alongside PG 14–18. PG 19 moves from *Experimental* to *Supported* in the
  compatibility matrix, citing this live evidence.
- **Per-object `stats_reset` projection for table and index collectors
  (#817).** On PG 19, `pg_stat_user_tables` / `pg_stat_user_indexes` expose a
  per-object `stats_reset` timestamp; the collectors now surface it (nullable,
  capability-gated), so a downstream consumer can identify a counter reset even
  after the cumulative counters catch back up. PG 14–18 emit a typed `NULL`
  (row shape unchanged). Validated live, including a reset-after-catchup
  acceptance fixture.

### Changed

- **Separate the actual server major from the compatible SQL baseline (#816).**
  Capability gating (`MinPGVersion`) now keys on the *actual* connected server
  major, while SQL override resolution uses a clamped catalog baseline. A
  `MinPGVersion:19` collector therefore runs on a real PG 19 even while its SQL
  resolves against the PG 18 baseline catalog. PG 14–18 behaviour is unchanged.

## [1.8.0] - 2026-11-08

Hardening and reliability release: credential-handling and transport
hardening, Kubernetes/cloud deployment correctness, export integrity, and a
new bounded audit-event retention control.

### Added

- **Audit event log retention (#726).** A dedicated `audit_retention_days`
  setting (default 90; `0` keeps forever) bounds the audit event log
  independently of snapshot retention, pruning events older than the window on
  each cleanup cycle.

### Security

- **Redact credentials in `pg_settings` + HBA options before persistence
  (#708, GA port).** Credential-bearing option values are scrubbed before they
  reach the store or any export.
- **Enforce production TLS policy on every config-install path (#711).** No
  install path can silently weaken the required transport security.
- **Scope credential caches by full source identity (#714).** A cached
  credential can no longer be reused across a retargeted source.
- **Bind the cloud collector API to the container interface (#719)**, not a
  broader interface.
- **NetworkPolicy egress covers all target ports + cloud/S3 integrations
  (#727).**
- **Honest collection-time sensitivity / unsafe provenance in exports (#729).**
- **Verify pinned kube-linter and conftest release bytes before extraction
  (#733)** — supply-chain integrity for the CI lint/policy tools.

### Changed

- **Config-only upgrades apply via a ConfigMap checksum annotation (#728)** so
  a values-only change rolls pods without an image bump.
- **`Recreate` deployment strategy for the single-writer collector store
  (#718)** prevents two writers overlapping across a rollout.
## [2.0.0-beta.1] - 2026-11-28

First 2.0 **beta** prerelease, cut from the `poc/multi-engine` integration
branch (umbrella Elevarq/Analyzer#4406, release tracking #843). It promotes the
POC line past the `poc.N` series: a refreshed, independently-qualified engine
version matrix (PostgreSQL 19, MySQL 26.10, MariaDB 13.0/13.1 and 10.6), a
security dependency bump, and the consolidation of all POC work onto a single
canonical branch. No collection-contract changes vs `2.0.0-poc.6`; this beta is
a qualification + hygiene milestone, not a new-capability release.

### Added

- **PostgreSQL 19 qualified (#830, #834).** PG 19 collection is forward-ported
  and qualified as a pinned live CI leg; every collector reports `success`
  against the pinned PG 19 image.
- **MySQL 26.10 (current Innovation) qualified (#831, #837).** Added as its own
  pinned live leg of `integration-mysql`. Per VSP-R002 this qualifies 26.10
  only — it implies nothing for any other 26.x Innovation release.
- **MariaDB 13.0 / 13.1 (current rolling) qualified (#832, #836)** as pinned
  live legs of `integration-mariadb`, independent of the MySQL matrix
  (VSP-R006).
- **MariaDB 10.6 LTS promoted to a qualified pinned CI leg (#838)** under the
  retain-EOL policy (community server 10.6.28, actively maintained).

### Changed

- **MariaDB 13.0 reclassified from qualified to best-effort (#840).** 13.0 is a
  superseded rolling release (replaced by 13.1) at community EOL — demoted to
  best-effort (collected, never rejected; VSP-R004), not dropped. retain-EOL
  protects long-lived LTS lines, not a transient superseded rolling release.
- **POC integration consolidated onto `poc/multi-engine` (#833, #842, umbrella
  Elevarq/Analyzer#4406).** `poc/multi-engine` is now the active 2.0 POC
  integration branch and the canonical home for all new POC work; the former
  `poc/singlestore` branch is frozen/retiring (not deleted). `ci.yml` qualifies
  direct pushes to `poc/multi-engine` (replacing `poc/singlestore` in the push
  trigger), and the specs that name the active POC branch were repointed.

### Security / hardening

- **Bump `go.opentelemetry.io/otel` suite to v1.47.0 (#835)** to clear
  GO-2026-6974.

## [2.0.0-poc.6] - 2026-11-08

POC prerelease. Headline: the #640 Tier-2/Tier-3 higher-fidelity Replay
evidence set for MySQL/MariaDB, plus POC CI qualification coverage and the
shared hardening batch carried from the 1.x line.

### Added

- **#640 MySQL/MariaDB Tier-2/Tier-3 Replay evidence (i1-i6).** Six new
  schema-metadata collectors feeding the Analyzer row-estimate / Replay
  fidelity contract (Analyzer#4142), all read-only and engine-precomputed:
  per-index `CARDINALITY` (i1), InnoDB per-index-prefix cardinality
  `n_diff_pfxNN` (i2), MariaDB EITS per-column selectivity
  `nulls_ratio`/`avg_length`/`avg_frequency` (i3), partition inventory (i4),
  histogram **shape** metadata (i5), and the foreign-key column graph (i6).
  Data-value-bearing fields (column min/max, histogram bucket boundaries) are
  deliberately excluded and deferred behind a future redaction design.
- **Admission-bounded concurrent exports + request cancellation (#730).**

### Changed

- **`poc/singlestore` is qualified on direct push, not only via PRs (#723).**
  `ci.yml` now runs the full qualification matrix on pushes to the active POC
  integration branch.
- **Release publish is gated on CI qualification at the tag SHA and requires
  chart delivery for completion (#724).**

### Fixed

- **Export integrity:** propagate ZIP finalization failures so a truncated
  archive is never reported as success (#717); keep historical source identity
  immutable when a target is retargeted (#716); bound, coalesce and decouple
  scheduled-export delivery (#721); compare export time selectors as instants,
  not RFC3339 text (#720).
- **Connection/credential identity:** bind pools to connection identity so a
  stale cycle cannot install an old-config pool (#715); diagnose config targets
  via the shared credential resolver per `auth_method` (#722).
- **Deployment:** resolve and verify the intended data disk before
  mount/format (#713); make the GCP startup reconcile idempotent on
  reboot/re-run (#732); retain the data PVC across uninstall and correct the
  runbook (#712).
- **Shutdown:** join the collector before closing the store (#731).
- **Mid-cycle connection loss degrades to a partial snapshot (#682, GA port)**
  rather than discarding the whole target.
- **Docs:** correct the production CA config example key (#725); correct
  `pause` help + spec summary to reflect persisted pause state (#734).

## [1.7.0] - 2026-11-07

### Added

- **Real per-target collection error surfaced over `/status` (#681).** A
  collection failure on a healthy database was previously undiagnosable: the
  cycle error was flattened to the bare metric reason `internal` and the real
  error was log-only. `/status` now emits a per-target `last_error`
  (`category`, `message`, `at`) **only** when the last cycle failed, cleared on
  recovery. `classifyFailureReason` maps connection/auth/privilege/TLS/timeout
  errors to the `FailureReasonCode` taxonomy; `redactFailureMessage` scrubs any
  embedded DSN userinfo and length-caps the text before persist, so no
  credential ever reaches `/status` (INV-SIGNALS-07). Additive durable columns
  via migration `007`. Collection, the circuit breaker, and the safety model
  are unchanged.

### Changed

- **Capped exponential backoff for the circuit open-cooldown — never stop
  collecting (#680).** When a target's circuit opens, the re-probe cooldown now
  grows exponentially from the configured base and is capped at
  `maxOpenCooldown` (R097-B), instead of a fixed cooldown. A persistently
  failing target no longer either hammers the database every cycle or gets
  stuck off — it backs off and keeps retrying within bounds.

### Security

- **Go toolchain 1.26.9 → 1.26.10 (#651)** to remediate GO-2026-6809.
- **`golang.org/x/net` 0.61.0 → 0.62.0** to clear CVE-2026-78661 (`net/html`
  denial-of-service, HIGH) flagged by the Trivy release gate. `govulncheck`
  reports 0 reachable vulnerabilities after the bump.
- Dependency group updates: `go-minor` groups (#664, #646) and GitHub Actions
  minor group (#645).
- **Apply target collection profiles to every non-PostgreSQL engine (#709).**
- **Reconcile the production migration ledger so 1.x stores upgrade to 2.0
  (#710).**
- **Mid-cycle connection loss degrades to a partial snapshot (#705)** rather
  than discarding the whole target.
- ClickHouse replicated-cluster live-qualification fixture (#566).

### Security / hardening (shared with the 1.x line)

- Redact credentials in `pg_settings` + HBA options before persistence (#708);
  enforce production TLS policy on every config-install path (#711); scope
  credential caches by full source identity (#714); bind the cloud collector
  API to the container interface (#719); NetworkPolicy egress covers all target
  ports + cloud/S3 (#727); honest export sensitivity/provenance (#729); verify
  pinned kube-linter/conftest release bytes before extraction (#733); audit
  event log retention (#726); export-integrity + deployment + shutdown fixes
  (#712/#713/#715/#716/#717/#718/#720/#721/#722/#728/#731/#732); docs
  (#725/#734).

## [2.0.0-poc.5] - 2026-11-06

### Fixed

- **MySQL/MariaDB OLAP databases no longer collapse into a single
  Analyzer/Workbench card** (#699). The MySQL and MariaDB catalogs now emit the
  neutral `server_identity_v1` collector carrying the connected `database_name`
  (`DATABASE()`, resolved from the target DSN's dbname). The Analyzer keys a
  database's identity on `server_identity_v1.database_name`; previously only
  `mysql_identity_v1` / `mariadb_identity_v1` were emitted (with no database
  name), so two schemas on one server — e.g. a `tpcc` OLTP database and a `tpch`
  OLAP database — both arrived nameless and merged into one card. This matches
  the PostgreSQL path (`current_database()`). `performance_schema` statement
  digests remain server-wide (shared across the cards), but the per-database
  schema + identity is now distinct.

### Security

- Bumped `golang.org/x/net` 0.61.0 → 0.62.0, clearing the low-severity
  advisories GO-2026-6860 / GO-2026-6866 flagged by code scanning (#66, #67);
  `govulncheck` reports 0 reachable vulnerabilities after the bump.

## [2.0.0-poc.4] - 2026-11-04

### Fixed

- **P0: a single slow collector query no longer destroys the entire
  PostgreSQL target snapshot** (#671, SIGNALS-R128). The server-side
  `statement_timeout` was set once per transaction to `query_timeout` and
  ignored each collector's own (smaller) `Timeout`, while the client-side
  per-query context honoured it. For every collector with
  `Timeout < query_timeout` the client deadline was therefore strictly shorter
  than the server timeout, so the client cancelled the in-flight query, pgx
  closed the connection, the per-query `ROLLBACK TO SAVEPOINT` failed on the
  dead connection, and `collectTarget` returned a hard error — discarding the
  whole target snapshot. Under load on a busy database this silently dropped
  **all** PostgreSQL data on the first collector to exceed its budget. The
  server `statement_timeout` is now set per query to the per-query budget, and
  the client context is that budget plus a configurable grace margin
  (`query_timeout_grace`, default `5s`), so the server's clean,
  savepoint-recoverable cancellation always wins; the over-budget collector is
  recorded `failed`/`timeout` and the target plus every other collector
  persist. Regression-locked by a live-PostgreSQL integration test.

### Added

- **`query_timeout_grace` config knob** (default `5s`): the client-side backstop
  margin above the per-query budget (SIGNALS-R128). Optional; `0`/unset uses the
  default.

## [2.0.0-poc.3] - 2026-11-01

### Added

- **MySQL/MariaDB buffer-pool read counters + unconditional deadlock counter**
  (#656): `mysql_global_status_v1` / `mariadb_global_status_v1` now carry
  `Innodb_buffer_pool_reads` + `Innodb_buffer_pool_read_requests`, and a new
  `mysql_innodb_deadlocks_v1` / `mariadb_innodb_deadlocks_v1` collector reads the
  `lock_deadlocks` InnoDB metric **unconditionally** (no `STATUS='enabled'` /
  `ENABLED=1` filter) so the row is always present with its enabled-state. These
  unblock the remaining two Analyzer MySQL/MariaDB rate rules (#3918):
  `memory.buffer_pool_read_pressure` and `innodb.deadlock_rate`. All counters are
  cumulative (no producer-side delta — the Analyzer owns the interval), read-only,
  and carry no sensitive payload. Verified live across MySQL 8.0/8.4/9.7 and
  MariaDB 10.11/11.4/12.3.
- **MySQL/MariaDB config-sizing variables collected** (#660): the
  `mysql_global_variables_v1` / `mariadb_global_variables_v1` IN-lists now carry
  the server-tuning variables the Analyzer config-sizing advisor family needs —
  buffer pool, redo log, temp/sort/join buffers, table/thread caches,
  `innodb_io_capacity`, `binlog_format`, `sync_binlog`, `skip_name_resolve`.
  Version-tolerant (absent variables return no row), read-only, curated allowlist.

### Changed

- **Per-engine version is truthful in export rows** (#531): non-PostgreSQL
  engines never report a `pg_version`; each engine stamps its own server version.
- **Semantic collector qualification enforces a value-assertion lifecycle gate**
  (#624): a collector reaches qualified status only after its required
  value-assertions pass, closing the "ran but asserted nothing" gap.
- **ClickHouse semantic-qual representative is `clickhouse_identity_v1`** (#658):
  the per-engine semantic-qualification representative collector is pinned to the
  identity collector.
- **ClickHouse `clickhouse_parts_v1` is now bounded and aggregated** (#562,
  CHC-R006): the storage collector emits one row per `(database, table,
  partition_id)` — `count() AS parts, sum(rows), sum(bytes_on_disk)` — instead of
  one row per active part. A busy MergeTree can hold millions of active parts, so
  the previous per-part `SELECT` was unbounded in rows/memory/payload; output
  cardinality is now bounded to the schema (`≤ 10000`, `ORDER BY parts DESC`) and
  the parts-per-partition count is the diagnostic merge-pressure signal.
  **Producer-contract change** for the ClickHouse parts evidence (columns change
  from `{part_type, rows, bytes_on_disk}` per part to `{partition_id, parts,
  rows, bytes_on_disk}` per partition); Analyzer consumer coordination tracked in
  the companion Analyzer issue.
- **MariaDB statement digests emit `NOT_ASSESSED` when `performance_schema` is
  OFF** (#665, MDC-R010/R011): the MySQL/MariaDB statement-digest collectors read
  `performance_schema.events_statements_summary_by_digest`, which is empty while
  `performance_schema` is OFF (the MariaDB default). A 0-row result was previously
  recorded as a silent success, indistinguishable from "perf_schema ON but no slow
  queries". These collectors are now perf_schema-aware: on 0 rows with no error a
  cheap read-only probe (`SELECT @@performance_schema`) runs, and if perf_schema is
  OFF the run is recorded as a DEGRADED / NOT_ASSESSED skip (`status=skipped`,
  `reason=perf_schema_disabled`) instead of a silent empty success. A collector
  that returned rows is never probed, perf_schema ON with 0 rows stays a legitimate
  success, and a probe error never downgrades a legitimate outcome. Signals never
  enables `performance_schema` — that is a server/deploy concern; this change only
  surfaces the unavailable state.

### Removed

- **Encrypted mTLS client-key support dropped (#654).** The
  `sslkey_passphrase_file` target field and the encrypted-PEM decrypt path
  are removed. They relied on the deprecated stdlib legacy-PEM encryption API
  (`x509.IsEncryptedPEMBlock` / `DecryptPEMBlock`, SA1019) — RFC-1423 PEM
  encryption is insecure by design, and there is no stdlib-only authenticated
  replacement (NFR001). An encrypted `sslkey` (legacy RFC-1423 or PKCS#8
  `ENCRYPTED PRIVATE KEY`) is now rejected at connect time with a clear,
  redaction-safe message (FC-MTLS-003). **Migration:** supply an unencrypted
  client key protected by the secret store and filesystem permissions. The
  Helm `target.sslKeyPassphraseFile` value is removed.
  redaction-safe message (FC-MTLS-003). This is a **breaking change**.
  **Migration:** supply an unencrypted client key protected by the secret store
  and filesystem permissions. The Helm `target.sslKeyPassphraseFile` value is
  removed.

## [2.0.0-poc.2] - 2026-10-26

### Added

- Opt-in, secure-default-OFF **structural query text** capability (#647): the
  server-normalized `DIGEST_TEXT` for **MySQL and MariaDB** can now be retained
  as bounded (4096-byte) structural evidence via `collect_normalized_query_text`
  / `WithStructuralQueryText`, independent of the generic high-sensitivity
  switch. Literals are never collected (the server normalizes them to `?` before
  Signals reads the column); a machine-visible `digest_text_truncated` flag
  marks any capped value so a consumer never treats a truncated statement as
  complete. Default behaviour is byte-identical to 2.0.0-poc.1 (`DIGEST_TEXT`
  stays null). Qualified live against MySQL 8.0/8.4/9.7 + MariaDB
  10.11/11.4/11.8/12.3 (INV-SQT-01: no runtime literal leakage, per version).
  **SingleStore is explicitly excluded** — its `MV_PLANCACHE.QUERY_TEXT` has
  unestablished normalization and is never auto-enabled via the MySQL-wire path
  (protocol compatibility is not security equivalence). Spec:
  `specifications/structural-query-text.md`. Unblocks Analyzer #15.

## [2.0.0-poc.1] - 2026-10-25

**Multi-engine POC producer boundary — pre-release, NOT production-ready.**

This is a pinned, reproducible pre-release of the completed multi-engine POC so
the rest of the Elevarq multi-engine POC (Analyzer, integration environments,
demo stacks) can pin a stable Signals build instead of tracking `poc/singlestore`
HEAD. It is **not** a claim that Signals 2.0 is production-ready. Built from
source baseline `971e361` (+ this release metadata only).

### Multi-engine producer (proven in this POC)

- **Five engines** collect → persist → export → reconcile through the one
  backend-dispatch seam, each version-qualified live in CI:
  - **PostgreSQL** 14–18 (mature baseline; regression control).
  - **SingleStore** 9.1.x.
  - **MySQL** 8.0 / 8.4 LTS / 9.7 LTS.
  - **MariaDB** 10.11 / 11.4 / 11.8 / 12.3 LTS.
  - **ClickHouse** 24.8.
- **Export contract `signals-snapshot.v1`** with engine-keyed reporting;
  heterogeneous unscoped exports are rejected; engine-aware connection defaults.
- **Tier-1 Replay evidence** for MySQL/MariaDB (per-column inventory + index
  inventory with PK identity), semantically asserted across all seven qualified
  MySQL/MariaDB versions.
- **Producer conformance corpus** (#530): real production-exporter artifacts for
  MySQL/MariaDB/ClickHouse consumed through Analyzer's real ingest → dispatch →
  normalization path (Analyzer #3899); SingleStore real-producer conformance and
  the PostgreSQL path remain green.
- TLS verify-ca/verify-full (fail-closed), documented least-privilege grants, and
  default redaction of query text / locked-key data across engines.

### Known POC limitations (NOT blockers for this artifact)

Deferred production-hardening / fidelity work, explicitly out of scope here:
#568 (heterogeneous concurrency/reload isolation), #624 (residual semantic
assertions beyond Tier-1), #562 (deeper/bounded ClickHouse parts evidence),
#566 (replicated ClickHouse fixture), #531 (internal `pg_version`-column
cleanup), #640 (Tier-2/Tier-3 Replay fidelity).

## [1.6.0] - 2026-10-13

### Added
- **The STDD CSI gates are now enforced in CI (#451).** The traceability
  matrix, knowledge-layer integrity, and spec lifecycle were documented in
  `CLAUDE.md` but not checked. Three dependency-free gates now run in
  `scripts/preflight.sh` (and as discrete CI steps): `check-traceability.sh`
  (Gate 1, matrix-internal — a `COVERED` rule with no Test ID, a duplicate, or
  an empty Rule ID fails; `PLANNED`/`DOC` rows may omit a test),
  `check-spec-status.sh` (every root spec carries an explicit `## Status` and
  every shipped spec is `ACTIVE` — normalized 14 root specs, flipping stale
  `DRAFT` markers on shipped specs like `doctor.md`/`connect-test.md` to
  `ACTIVE`), and `fingerprint.sh` + a committed `.fingerprint` (Gate 3 — a
  deterministic SHA-256 over `specifications/` + `features/signals/` +
  `tests/`, so a spec/test change without a matching `.fingerprint` update
  fails CI; regenerate with `scripts/fingerprint.sh --write`). Full
  source-level bidirectional traceability (reconciling the 42 pre-existing
  dangling matrix IDs + a test→spec convention) is tracked as follow-up #519.
  Spec: `specifications/stdd-gate-enforcement.md`. Guard:
  `tests/signals_stdd_gates_test.go`.
- **Cron-scheduled collection anchor (#491).** Collection ticked every
  `poll_interval` anchored to process start, so there was no way to say "collect
  daily at 02:00" — a restart re-phased it. A new optional `signals.schedule`
  (standard 5-field cron, env `SIGNALS_SCHEDULE`) anchors collection to
  wall-clock times; when set it **replaces** the `poll_interval` ticker and the
  collector waits for each cron match instead of running a start-time baseline.
  `signals.schedule_timezone` (IANA name, default **UTC**, DST-aware) and
  `signals.schedule_jitter` (uniform `[0, jitter)` delay per fire, so a fleet
  doesn't stampede a shared target) tune it. Missed slots are **not** backed up
  across downtime — on restart the collector resumes at the next slot
  (wait-for-next-slot, no catch-up). Cron/timezone/jitter are validated
  fail-fast at config load, so the daemon never starts half-configured.
  Behaviour is unchanged when `schedule` is empty (interval mode). On-demand
  collection stays immediate in both modes. Parsing uses `robfig/cron/v3`
  (`ParseStandard`); the schedule logic lives in `internal/schedule` with
  deterministic (`now`/rand injected) unit tests. Spec:
  `specifications/scheduled-collection-anchor.md`. Guards:
  `internal/schedule/schedule_test.go`,
  `internal/config/schedule_config_test.go`,
  `internal/collector/scheduled_run_test.go`.
- **Optional date-partitioned S3 snapshot delivery (#494).** The native S3
  scheduled exporter wrote every object to one flat prefix
  (`<prefix>/<instance>-t<id>-<ts>.zip`), so a downstream consumer's discovery
  was O(total objects). A new opt-in `signals.export_s3_date_partition`
  (`SIGNALS_EXPORT_S3_DATE_PARTITION`) uploads each export under a
  date-partitioned sub-prefix `<prefix>/YYYY/MM/DD/<file>` (UTC) so a consumer
  can bound its LIST to the recent partitions (Elevarq/Analyzer#3635). Default
  is **false** (flat — fully backward compatible). The partition date is
  derived from the same instant as the filename's timestamp, so they never
  disagree, and the object key stays unique and immutable (the filename keeps
  its nanosecond UTC timestamp) — partitioning only changes where the object
  lands, never risking an overwrite. S3-only; filesystem-mode exports are
  unchanged. Guard: `internal/export/s3sink_test.go`.
- **`poll_interval` (and every duration setting) accepts `d` (day) and `w`
  (week) units (#490).** `time.ParseDuration` supports only `ns`..`h`, so an
  operator could not write `poll_interval: 1d`. A small `parseFlexDuration`
  wrapper adds `d` (= 24h) and `w` (= 168h) and delegates everything else to
  the stock parser, so every existing value (`30s`, `5m`, `1h`, `1h30m`, `1m`
  = one minute) parses byte-for-byte as before. `d`/`w` are fixed durations;
  months and years remain unsupported (calendar-ambiguous — that belongs to
  calendar scheduling, #491). Applied to all duration settings
  (`poll_interval`, `target_timeout`, `query_timeout`, `read_timeout`,
  `write_timeout`, `min_snapshot_interval`, circuit `open_cooldown`, per-target
  `max_cache_ttl`). Unknown units (`1M`, `1mo`, `1y`, `1x`) are rejected with a
  clear error. Guard: `internal/config/duration_test.go`.
- **Canonical `scripts/cut-release.sh` with pre-tag gates (#480).** Releases are
  tag-driven (pushing `vX.Y.Z` fires `release.yml`), but the tag was cut by
  hand, so avoidable defects reached main or only surfaced mid-build — the
  v1.5.1 cut hit three in a row (Chart.yaml ↔ values.yaml `image.tag` drift,
  the `release.yml` CHANGELOG `## [X.Y.Z]` gate, and the required annotated-tag
  message). `cut-release.sh vX.Y.Z [--dry-run] [--yes]` runs every pre-tag gate
  locally — tag format (`^v[0-9]+\.[0-9]+\.[0-9]+$`, no `-rc`/`-beta`), clean
  worktree + `HEAD == origin/main`, version lockstep (Chart.yaml
  `version`/`appVersion` == values.yaml `image.tag` == VERSION), CHANGELOG has
  a `## [VERSION]` section (mirrors `release.yml`), and tag-not-already-present
  (local + remote) — and only then creates and pushes the annotated tag
  (`--dry-run` stops before tagging; a human `y/N` confirm otherwise, or
  `--yes`). Guard: `tests/signals_cut_release_test.go`.
- **Written snapshot/output-format compatibility & deprecation policy (#503).**
  A new `docs/compatibility/snapshot-format-policy.md` documents the
  producer-side stability contract for the already-versioned, self-describing
  export format (`schema_version` = `signals-snapshot.v1`,
  `collector_status_schema_version` = `1`, `manifest_version` = `1`, plus
  per-file SHA-256 integrity). It defines how a version evolves (additive
  changes stay within a major and never bump it; only a breaking change bumps
  the major; consumers must ignore unknown fields/files), how long a version is
  emitted and supported (a superseded major stays emitted + supported for **two
  minor release cycles** — distinct from the SECURITY.md software-line window),
  and exactly what a consumer may rely on (self-description, additive-only
  within a major, SHA-256 integrity manifest, never any secret). No runtime
  producer/consumer negotiation and no new version fields are introduced — this
  is documentation of the existing format. It is the producer side of a
  cross-repo contract whose consumer side (Analyzer ingestion) is tracked in
  Elevarq/Analyzer#3763, and is written entirely in Signals' own terms. The
  written version references are pinned to the live constants by
  `tests/signals_snapshot_format_policy_test.go` so the policy cannot drift from
  the emitted format.
- **Per-mode upgrade documentation that preserves `/data` (#505).** A new
  `docs/upgrading.md` is the operator-facing upgrade procedure for every
  supported deploy mode — container / Docker Compose (named durable volume),
  Helm / EKS (retain-policy PVC), AWS / Azure / GCP single-instance (separate
  durable block volume, with the root-disk pitfall now fixed by #501), and
  air-gapped / offline (offline signed-image import + signature verification +
  offline forward migration). Each mode documents a backup step, an upgrade
  step, post-upgrade verification (same `instance_id`, history + watermarks
  intact, next collection continues incrementally), and recovery. It states
  the already-implemented policy: migrations are forward-only, a newer store
  fails closed with `*SchemaNewerError` (#502), and a "downgrade" is a restore
  from the pre-upgrade backup, never a reverse migration. Fixes a doc-drift in
  `docs/install/kubernetes-production.md`, which cited the stale symbol
  `internal/store::migrate` — the real migration entry point is
  `internal/db.Migrate()`. Anti-drift guards:
  `tests/signals_upgrade_doc_completeness_test.go`.
- **The store now refuses to run an older binary against a newer store, and
  the schema policy is explicit forward-only / no-downgrade (#502).** The
  SQLite store migrates forward via embedded, transactional, additive
  migrations tracked in a `schema_migrations` ledger — but the former
  `Migrate()` only iterated the running binary's embedded migrations and
  skipped already-applied ones; it never inspected the ledger for migrations
  the binary does **not** ship, so an older binary could open a store already
  migrated forward by a newer release and operate blind against a schema it
  did not understand. `Migrate()` now computes the binary's schema ceiling
  from its embedded migration set (`MaxKnownMigration`) and, before applying
  any migration or using the store, reads the ledger and **fails closed** with
  a typed, recognizable `*SchemaNewerError` (`errors.Is(err, ErrSchemaNewer)`)
  if any recorded migration is unknown to the binary — naming the store's
  recorded max, the binary's max, and operator recovery guidance
  (forward-only: run the newer binary, or restore the pre-upgrade store backup
  / durable-volume snapshot). The refusal is non-destructive (nothing applied,
  mutated, truncated, recreated, or discarded). The working forward-migration
  ledger is preserved: fresh, legacy/unversioned, current, and older stores
  continue to adopt and migrate forward exactly as before, each migration
  still committing its DDL and ledger row atomically. Spec:
  `specifications/store-schema-version.md`.
- **Docker Hub repository overview is now kept in sync automatically (#497).**
  A new `DOCKER_HUB.md` supplies the `elevarq/signals` Docker Hub overview page,
  and `.github/workflows/dockerhub-description.yml` (`peter-evans/dockerhub-description`,
  SHA-pinned, read-only token, canonical-repo-only, never on pull requests)
  pushes it to Docker Hub on a change to that file. The sync step no-ops with a
  notice when Docker Hub credentials are absent.

### Changed
- **Docker Hub is now a required production release target; it can no longer
  silently drop out (#499).** Root cause: an invalid org Docker Hub credential
  made every release's Docker Hub login fail with `unauthorized`, and the
  former fail-soft design (`continue-on-error` login + a login-gated image
  list) degraded to a green **GHCR-only** release — so no `elevarq/signals`
  image was ever published despite the workflow and docs claiming it. The
  release `publish` job now **fails** if Docker Hub login, push, or the
  post-push digest check fails, or if the required credentials are absent. The
  only legitimate GHCR-only path is the explicit, auditable repository variable
  `DOCKERHUB_PUBLISH=false`. Build-once/multi-registry, multi-arch, cosign
  signing, SBOM/provenance, `latest=auto`, and GHCR behavior are unchanged. A
  post-push step asserts the Docker Hub tag resolves to the same manifest
  digest as GHCR.
- **Marketplace AMI product updated to Signals 1.5.1 (#485).** The EC2 Image
  Builder component (`deploy/aws/imagebuilder/signals-collector-component.yaml`)
  now pins `ghcr.io/elevarq/signals:1.5.1`, so the golden AMI baked for the
  `AmiProduct@1.0` listing (`prod-cuyands3nsl2c`) ships the 1.5.1 collector
  instead of the 1.5.0 build. The AMI version is published with the canonical
  change-set template `docs/marketplace/catalog-api/07-add-ami-delivery.json`.

### Fixed
- **EKS add-on configuration: ship the schema AWS actually reads (#297).** The
  Marketplace EKS add-on reported *"No configuration support"* (buyers could not
  point it at a database) because AWS does **not** derive the add-on config
  schema from the chart's `values.schema.json` — the disproven #285/#290
  premise. AWS reads a dedicated `aws_mp_configuration_schema.json` at the Helm
  chart top level. Added `deploy/helm/signals/aws_mp_configuration_schema.json`
  (draft-07; keys mirror the chart value paths; a `description` on every
  property for the console label; the buyer-configurable surface — target
  host/port/dbname/user/sslmode/authMethod/region/secretRef/sslRootCertFile and
  `*SecretName` references, persistence, api token-by-reference, collector, env,
  resources) with **no secret-value fields** (identity is by reference only, per
  AWS `INVALID_HELM_SENSITIVE_CONFIG`) and cluster-metadata / add-on-managed keys
  excluded. Corrected the spec (R-EAO-07..09, FC-EAO-05..07) and the
  `values.schema.json` description. The live fix is a human gate: cut a new chart
  version carrying the file, re-host + re-submit, verify
  `describe-addon-configuration`, then `create-addon` and go Public. Guard:
  `tests/signals_helm_addon_config_schema_test.go`.
- **The "collector starting" log renders the poll interval as a readable
  duration, not raw nanoseconds (#489).** `slog` marshals a `time.Duration` as
  its int64 nanosecond count, so a 1h interval logged as
  `"interval":3600000000000`. It now logs `"interval":"1h"` via a compact
  formatter (`1h`, `1h30m`, `30s`, dropping zero components; sub-second
  durations fall back to the full `Duration.String()`). Observability-only; no
  change to collection behaviour. Guard:
  `internal/collector/format_interval_test.go`.
- **README no longer claims the image publishes no `latest` tag (#497).** The
  release workflow uses `flavor: latest=auto`, so a stable release does move
  `latest` (pre-releases never do). The Installation and "Verifying a release"
  sections now document `elevarq/signals` on Docker Hub as an equivalent pull
  source (identical manifest digest to GHCR) with pin-for-production guidance.
- **EC2 collector now uses host networking so it reaches RDS on jumbo-frame
  instances (#488).** On instances with a jumbo-frame ENI (MTU 9001 — the in-VPC
  default for most types), the collector ran as a Docker **bridge** container and
  its TLS handshake to RDS black-holed across the 9001->1500 MTU boundary: TCP
  connected, then the session hung until the collection timeout (`query role
  attributes: context deadline exceeded`). All three EC2 run paths — the EC2
  Image Builder component (`deploy/aws/imagebuilder/signals-collector-component.yaml`),
  `deploy/aws/terraform`, and `deploy/aws/cloudformation` — now run the container
  with `--network host` (R-AMI-07), using the instance ENI directly; the API
  still binds `127.0.0.1:8081`, so the bridge `-p` publish is removed. No change
  to the collector image. The AMI must be re-baked to ship the fix to buyers.

### Security
- **`signalsctl --help` no longer leaks `$SIGNALS_API_TOKEN` in cleartext
  (#492).** The `--api-token` flag used the resolved environment value as its
  Cobra default, which `--help`/`-h` renders as `(default "...")` — so
  `signalsctl --help` printed the live bearer token whenever
  `SIGNALS_API_TOKEN` was set, which it always is inside the collector
  container (`--env-file`). The flag now defaults to empty and the token is
  resolved at request time (`effectiveAPIToken`: explicit `--api-token` wins,
  otherwise `$SIGNALS_API_TOKEN`), so env-based auth is unchanged while
  `--help` shows no value. Low severity (the API binds `127.0.0.1` and the
  token is box-local), but a cleartext secret in help output is a real
  info-leak. Guard: `cmd/signalsctl/main_test.go`.
- **Bumped the Go toolchain 1.26.6 → 1.26.9** across `go.mod`, the Dockerfile
  builder base (`golang:1.26.9-alpine`, digest-pinned), and the CI/release
  `go-version` pins. Clears the standard-library advisories govulncheck
  flagged as reachable — GO-2026-6617/6613/6612/6611/6610 (`net/http`),
  GO-2026-6608 (`net/textproto`), GO-2026-6607 (`crypto/tls`), and
  GO-2026-6605 — all fixed in go1.26.9. govulncheck now reports zero called
  vulnerabilities.
- **Bumped `golang.org/x/net` v0.59.0 → v0.60.0 (indirect).** Clears
  CVE-2026-78669 (HIGH): a `net/http2` denial of service via excessive HTTP/2
  SETTINGS frames. A fixed version exists, so per the release security gate
  it is patched rather than accepted. The Trivy filesystem scan now reports
  zero CRITICAL/HIGH findings.

## [1.5.1] - 2026-09-30

### Fixed
- **Scheduled export delivers natively to S3 (#472).** `export_dest` /
  `SIGNALS_EXPORT_DEST` now accepts an `s3://bucket/prefix` URI in addition to a
  local directory: each per-database export ZIP is uploaded straight to S3 with a
  single `s3:PutObject` (default AWS credential chain / IRSA — no static keys),
  server-side encrypted (SSE-S3 by default, SSE-KMS via `export_s3_kms_key_id` /
  `SIGNALS_EXPORT_S3_REGION`). This closes the Cloud delivery path
  (Signals → S3 → analyzer inbox) with no local-file + external-uploader
  workaround — the scheduled-export path was always meant to deliver without one.
  The exporter never lists or deletes on S3 (least-privilege PutObject); S3
  retention is an object-lifecycle rule. The Helm chart exposes first-class
  `export.onCollect` / `export.dest` / `export.s3.{region,kmsKeyId}` values.
  Filesystem behaviour is unchanged.
- **Container healthcheck now honors the configured API port (#474).** The image
  `HEALTHCHECK` hardcoded `http://localhost:8081/health`, so changing the API
  port (`api.listen_addr` / `SIGNALS_LISTEN_ADDR` / chart `api.port`) made
  Docker/ECS report a working collector `unhealthy`. A new
  `deploy/docker/healthcheck.sh` derives the probe port from
  `SIGNALS_LISTEN_ADDR` at run time (default 8081); the Dockerfile invokes it.
  The Helm chart's Kubernetes probes already followed `api.port` (named `api`
  port) and are unchanged.
- **Clear diagnostic when the SQLite data directory is not writable (#473).**
  A non-writable `/data` (raw `docker run` / ECS over a root-owned bind mount)
  previously died with the misleading `open database: enable WAL: unable to
  open database file` (SQLITE_CANTOPEN). Signals now runs an early
  `db.PreflightWritable` at the config-validate phase that fails with an
  actionable message naming the directory and current uid ("data directory
  <dir> is not writable by uid N — mount a writable volume / chown the bind
  mount"), and the SQLite open path wraps the CANTOPEN error to name the real
  cause instead of blaming WAL.
- **Marketplace publish tooling fails closed on unset template variables (#470).**
  The Signals AWS Marketplace listing shipped a version titled literally
  `${VERSION}` because `envsubst` silently blanks an unset variable, so the
  existing post-render `${...}` grep could never catch a missing `VERSION`, and
  Marketplace VersionTitles are immutable. `scripts/marketplace-changeset.sh`
  now verifies every `${VAR}` referenced by the change-set template is set and
  non-empty *before* `envsubst` runs, aborting with the offending variable
  names; the belt-and-braces post-render literal-`${...}` guard is retained.
  The already-published `${VERSION}` version is immutable and must be handled
  manually (add a new delivery option; do not select the placeholder version).

### Changed
- **AMI-product delivery options can now be retired via the canonical script
  (#468).** `docs/marketplace/catalog-api/06-restrict-delivery.json` parameterizes
  the entity type as `${ENTITY_TYPE}` (defaulted by `scripts/marketplace-changeset.sh`
  to `ContainerProduct@1.0`, so container callers are unchanged); set
  `ENTITY_TYPE=AmiProduct@1.0` to restrict an AMI-product option. Documented that
  `RestrictDeliveryOptions` does not support `Intent: VALIDATE` on `AmiProduct@1.0`
  (APPLY-only; a FAILED change-set is a no-op). Used to retire the superseded
  Signals AMI 1.0.2 delivery option after 1.5.0 went live.
- **Marketplace AMI product updated to Signals 1.5.0 (#466).** The EC2 Image
  Builder component (`deploy/aws/imagebuilder/signals-collector-component.yaml`)
  now pins `ghcr.io/elevarq/signals:1.5.0`, so the golden AMI baked for the
  `AmiProduct@1.0` listing (`prod-cuyands3nsl2c`) ships the current collector
  instead of the July 1.0.2 build. Added the canonical AMI change-set template
  `docs/marketplace/catalog-api/07-add-ami-delivery.json` (schema validated live
  with `Intent: VALIDATE`) and an `INTENT` dry-run knob to
  `scripts/marketplace-changeset.sh`, so the AMI version publish is script-driven
  and auditable rather than a hand-run one-off. No change to the collector or the
  container/Helm/EKS listings.

## [1.5.0] - 2026-09-28

### Added
- **`pg_stats_v1` surfaces the per-column privilege boundary instead of a
  silent empty success (#458).** `pg_stats` filters every row by
  `has_column_privilege`, so a least-privilege monitoring role (`pg_monitor`
  with no table/column `SELECT`) reads zero rows — silently, with no error —
  which is why Analyzer R035 (`stats.create_statistics_candidate.v1`) shipped
  dormant with no signal (Elevarq/Analyzer#3198). The collector now declares a
  column-privilege degrade with a probe: when it returns 0 rows AND the
  database has analyzed user tables (so `pg_statistic` holds rows a privileged
  role would see), the run is recorded `status=skipped,
  reason=privilege_column_filtered` and a warn-once advises the optional
  grant — rather than a silent empty success. The probe runs in its own
  savepoint and fails safe (a genuinely-empty database is never mislabelled).
  Collecting per-column statistics stays an optional customer choice (a
  table/column `GRANT`; no superuser). New skip reason
  `privilege_column_filtered` added to `metrics.CollectorSkippedReasons`.
- **Circuit-breaker state now survives a daemon restart (#455).** The per-target
  circuit state was in-memory only, so a restart silently reset every target to
  `closed` — an auto-tripped target immediately resumed collecting (re-hammering
  a struggling target during the incident it was protecting), and an operator
  pause was silently undone. Non-`closed` state is now persisted to a
  `circuit_state` table (migration 006) on every transition and rehydrated on
  startup before the first cycle; a restored `open` circuit anchors its cooldown
  at the original trip time, so a cooldown that elapsed during downtime closes on
  the first check. (Reverses the prior INV-CIRC-01 "in-memory only" behaviour.)
- **Export ZIP carries a `manifest.json` integrity index (#455).** Every export
  now includes a final `manifest.json` listing each other entry with its
  `sha256`, so a consumer (the Analyzer, or an auditor) can verify the artifact
  was not truncated or tampered with in transit. Additive — existing consumers
  ignore the extra file; the manifest lists all data files and never itself.

### Changed
- **`pg_stat_statements_v1` now emits rows in a stable identity order (#440).**
  Added `ORDER BY userid, dbid, queryid, toplevel` so the same set of statements
  serializes to the same row order across snapshots (INV-01 determinism parity
  with the other rowset collectors). This is a deterministic *identity* sort, not
  ranking: Signals still applies no metric `ORDER BY` and no `LIMIT` — Analyzer
  owns top-N workload selection. The spec + guard test were refined to forbid
  ranking/`LIMIT` specifically rather than any `ORDER BY`.

### Security
- **`SIGNALS_ALLOW_UNSAFE_ROLE` is refused in `env: prod` (#31).** The
  evaluation-only escape hatch that bypasses the superuser/replication/bypassrls
  role-safety hard-stop was only a startup warning in production; it is now a
  hard configuration error in `env: prod`, matching the existing
  `SIGNALS_ALLOW_INSECURE_PG_TLS` prod block. Non-prod behaviour is unchanged.

### Fixed
- **Metric `reason` docs now match what the code emits (#441).** The consumer
  guide advertised `savepoint_rollback` on `signals_collectors_failed_total` (a
  value the code never emits) and omitted `budget_exhausted`,
  `privilege_owner_only`, and `privilege_restricted` from
  `signals_collectors_skipped_total` — so alert rules on those reasons silently
  matched empty series. Added canonical `metrics.CollectorFailedReasons` /
  `metrics.CollectorSkippedReasons` (mirroring `classifyRunError`, the
  `pgqueries` eligibility gates, and the runtime skip constants), reconciled
  `docs/metrics-consumer-guide.md` and `docs/prometheus.md` to them, and added
  drift tests that fail on any missing or phantom documented reason. Clarified
  that the `metrics.FailureReasonCode` enum (`/status` + `doctor`) is a distinct
  vocabulary from the metric `reason` labels.
- **Local store no longer grows unbounded (#443).** Retention DELETEs freed
  rows but never reclaimed disk — SQLite retains freed pages until `VACUUM`, so
  `signals.db` grew monotonically even under active retention. `cleanup()` now
  runs `VACUUM` after a prune that deleted rows (gated on rows-deleted, logging
  bytes reclaimed). A new `signals_store_size_bytes` gauge is refreshed every
  retention pass so operators can alert on growth. The "cleanup disabled"
  startup warning now fires only when retention is *truly* unbounded
  (`retention_days <= 0` **and** no structured `retention:` block) — it
  previously false-fired for structured-retention deployments. Disk-full writes
  remain handled gracefully by the atomic-persist error path (the cycle is
  recorded failed, no crash).
- **Health probes now reflect real health (#444, #442).**
  - `DecodeNDJSON` decodes numbers as `json.Number` so `int8`/`numeric`
    values above 2^53 (bloat byte counts, xids, `pg_stat_statements`
    counters) round-trip through the store and the export ZIP without
    precision loss (#444).
  - Split the always-200 `/health` into `GET /livez` (process liveness)
    and `GET /readyz` (200 only when the snapshot store is reachable AND
    at least one collection cycle has been persisted, else 503) (#442).
    Both are auth-exempt; `/health` is retained as a back-compat liveness
    alias. The Helm chart's liveness probe now targets `/livez` and its
    readiness probe `/readyz`, so a wedged store or a daemon that has
    never completed a cycle is no longer reported healthy. `metrics_path`
    additionally reserves `/livez` and `/readyz`.

### Documentation
- **Document the optional grants that enrich Analyzer reports (#436).** Added an
  "Optional grants for richer reports" section to `docs/postgres-role.md` and
  filled the `pg_statistic_ext_data_v1` / `_mcv_v1` rows in `docs/collectors.md`
  with the `GRANT SELECT ON pg_catalog.pg_statistic_ext_data` requirement and
  the skipped-by-default behaviour (matching the existing `pg_hba_file_rules_v1`
  row). These grants are optional and never require a superuser; they let
  Signals collect extra read-only catalog data that improves report quality.
  Consistent with the customer-facing `signals-install` note
  (Elevarq/elevarq-docs#121).
- **Never advise a superuser (#435).** Reworded the owner-only stats
  collectors' runtime skip advisory, spec prose, and code comments, plus the
  Cloud SQL guidance in `docs/compatibility/support-matrix.md` /
  `docs/adoption-guide.md` and the role-bootstrap line in
  `docs/postgres-role.md`, so no operator-facing surface presents a superuser
  (or `cloudsqlsuperuser`) as a way to gain access. The supported path for the
  owner-only `pg_statistic_ext_data` catalog is an explicit
  `GRANT SELECT ON pg_catalog.pg_statistic_ext_data` to the least-privilege
  monitoring role — Signals already refuses to collect as a superuser. Wording
  only; no behavior change.

### Changed
- **`pg_statistic_ext_data_v1` / `pg_statistic_ext_data_mcv_v1` — lossless
  binary-safe `kind_data` (#433).** Both collectors now emit two new
  columns alongside the existing `kind_data` text form:
  `kind_data_binary` and `kind_data_encoding`. `kind_data_binary` is the
  **hex** encoding of PostgreSQL's binary *send* output for each kind's
  stored value — `pg_ndistinct_send` (`d`), `pg_dependencies_send` (`f`),
  `array_send` over `pg_statistic[]` (`e`), `pg_mcv_list_send` (`m`) — so
  the value round-trips through the matching *recv* function on the
  Analyzer replay path (Analyzer#3045). The prior `::text` form is not a
  lossless replay format (`pg_ndistinct` / `pg_dependencies` reject text
  input; `pg_ndistinct_out` is not a complete serialization) and is
  retained only for human inspection. `kind_data_encoding` is the fixed
  `v1:<send_fn>:hex` codec token so consumers never confuse the binary
  form with the text form; the send wire format is PostgreSQL-major-
  specific, so replay is valid only into a server of the snapshot's
  major. Both new columns are NULL exactly when `kind_data` is NULL (the
  strict send functions map a NULL value to a NULL output). Hex (not
  base64) so the payload carries no embedded newlines. No change to the
  privilege posture or sensitivity classification of either collector —
  the binary form carries the same information as the text form. Spec +
  acceptance updated first per STDD
  (`specifications/collectors/pg_statistic_ext_data_v1.md`, spec v1.1,
  INV-05/INV-06/AT-06).

## [1.4.0] - 2026-09-21

### Added
- **`pg_hba_file_rules_v1` collector — host-based authentication posture**
  (#305). A new read-only collector emits one row per `pg_hba.conf` rule
  from the SQL-queryable `pg_hba_file_rules` view (no filesystem access):
  `rule_number`/`file_name` (PG16+), `line_number`, `type`, `database`,
  `user_name`, `address`, `netmask`, `auth_method`, `options`, `error`.
  This lets the analysis layer flag weak host-auth by pointing at the
  specific rule (Analyzer #1757 `weak-host-auth`). Transport-security GUCs
  (`ssl`, `ssl_min_protocol_version`, `ssl_ciphers`) are already carried by
  `pg_settings_v1` and are not duplicated. Reading the view needs an
  explicit `GRANT SELECT ON pg_catalog.pg_hba_file_rules` plus `GRANT
  EXECUTE ON FUNCTION pg_catalog.pg_hba_file_rules()` (verified on PG16 —
  `pg_monitor`/`pg_read_all_settings` grant neither); a role lacking them
  degrades gracefully via the new `PrivilegedViewDegrade` flag — a
  permission-denied (42501) is recorded `skipped`/`privilege_restricted`,
  not failed, so the default `pg_monitor` deployment never marks the cycle
  partial.
  Config metadata only, no secrets (not high-sensitivity). Behavioral spec
  + acceptance cases added first per STDD
  (`specifications/collectors/pg_hba_file_rules_v1.md`,
  `pg_hba_file_rules_v1.acceptance.md`); live behavior covered by the
  output-contract integration harness.
- **`signals_instance` label on every Prometheus metric** (#408). Each
  exposed series now carries a `signals_instance` constant label whose
  value is the daemon's stable `instance_id` (the same identifier in
  export metadata and the `/status` payload), applied registry-wide via
  `prometheus.WrapRegistererWith` in `metrics.New(instanceID)` — no
  per-metric label plumbing or recorder-signature changes. Multi-instance
  dashboards can now group/filter by instance
  (`label_values(signals_collection_cycles_total, signals_instance)`);
  previously the label did not exist, so the multi-instance Grafana
  dashboard's mandatory instance variable was empty and every panel
  showed "No Data". It is a per-deployment constant, so cardinality is
  unchanged. Behavioral spec (SIGNALS-R079) + metrics test asserting the
  label on every series added per STDD; the timeseries-demo static
  scrape-label workaround (timeseries-demo#419) can be retired once this
  ships.
- Post-build smoke against the **built container image** (#421, umbrella
  elevarq-website#529; Release Protocol Gate A step 4). `scripts/smoke-built-image.sh`
  runs the image built from the current commit against an ephemeral real
  PostgreSQL (seeded from `examples/init.sql`) through the actual
  collect → export path and asserts a non-empty, well-formed snapshot
  (`metadata.json` + `collector_status.json`). Wired into CI as `built-image-smoke`
  on every PR, and into the release pipeline as a gate the `publish` job
  depends on — a broken Dockerfile entrypoint, missing binary, or `/data`
  permission that source-level `go test` cannot see now fails before the
  image is published, instead of shipping green. Behavioral spec +
  acceptance cases (`specifications/built-image-smoke.md`,
  `built-image-smoke.acceptance.md`, TC-BIS-01..05) added first per STDD.
- New collector `wal_archiving_v1` (#304): WAL-archiving and backup-readiness
  signals from `pg_stat_archiver` (archived/failed counts, last archived/failed
  WAL + times, stats_reset) plus recovery-posture settings (`archive_mode`,
  `archive_timeout`, `wal_level`) and **presence-only** flags for
  `archive_command` / `restore_command`. Read-only, one row per cluster, 15m
  cadence. Credential-safe: the archive/restore command strings are never
  persisted — only a boolean indicating whether each is configured.
- Bounded retention for the scheduled auto-export directory (#385, #350
  follow-up). `SIGNALS_EXPORT_RETENTION_DAYS` / `export_retention_days` and
  `SIGNALS_EXPORT_MAX_FILES` / `export_max_files` cap the per-target ZIPs the
  export-on-collect writer accumulates (~288/db/day at a 5m cadence): after
  each cycle the exporter prunes its OWN older ZIPs per target — keeping at
  most `max_files` and deleting any older than `retention_days`. Both default 0
  = unbounded (pre-#385 behaviour); instances sharing one directory never
  delete each other's exports. Pruning is best-effort and never fails a cycle.
- Startup warning when an enabled target's connect host is **non-canonical** —
  a loopback (`localhost` / `127.0.0.0/8` / `::1`) or a bare IP literal (#396).
  The Analyzer keys database identity on `(lower(trim(host)):port, dbname)` with
  the host echoed verbatim, so collecting the same database under a different
  host string (e.g. its DNS endpoint from another Signals instance) produces a
  second, unrecognized identity whose snapshots are silently held unprocessed.
  Signals cannot know the canonical host, so the guard is advisory — but it
  surfaces the split loudly at boot (target name + reason class only; never the
  host value or credentials).
- de-arq guard (CI): `scripts/check-no-legacy-arq.sh` blocks legacy `arq`
  naming — case-insensitive `arq` at a word boundary (cleanly excludes
  `elevarq` and the `de-arq`/`legacy-arq` tooling vocabulary) — wired as the
  `no-legacy-arq` preflight subcommand and a CI gate (#398). Introduced as a
  per-file baseline ratchet; subsequently burned to zero and converted to a
  hard burn-to-zero gate (see Changed, #416).

### Changed
- `extension_inventory_v1` now emits **available-but-not-installed** extensions,
  not only installed ones (#415). Dropped the `WHERE installed_version IS NOT
  NULL` filter, so every extension visible to the collecting role in
  `pg_available_extensions` is carried in the evidence — a NULL
  `installed_version` marks "available to install but not created". This lets a
  downstream consumer distinguish "available to install" from "unavailable on
  this managed platform"; platform visibility still bounds the set (FC-01).
  Evidence only — no diagnosis in Signals. Collector spec + acceptance cases
  (AC-01..AC-04) updated first per STDD; live behavior covered by a new
  integration test.
- Scheduled directory-push: the **destination is the switch** (#403). Setting
  `export_dest` / `SIGNALS_EXPORT_DEST` now enables the per-cycle push on its
  own; `export_on_collect` becomes an explicit opt-OUT (`false` suppresses the
  push while keeping a dest configured). Pull via `GET /export` remains the
  default when no destination is set. On enable, Signals now writes the current
  latest snapshot per database **immediately** (no up-to-one-poll-interval blind
  window); semantics stay latest-per-target, not a backlog replay. The push
  path + the #385 retention knobs are now documented in the adoption guide.
- Neutralized historical AI-tool-name references ("Codex") in committed
  artifacts per the no-AI-attribution engineering standard (#392): renamed
  `tests/signals_codex_post_031_test.go` -> `tests/signals_post_031_test.go`
  and rewrote the `Codex post-0.3.1 <id>` review-finding comments to
  `post-0.3.1 <id>` across the tree. No behaviour change; no git-history
  rewrite.
- Completed the de-arq rename to zero (#416, replicating Elevarq/Analyzer#2568).
  Burned every remaining legacy standalone `arq` occurrence (44 files) out of
  code identifiers, comments, live docs, and archived docs — no runtime
  contract changed (the live env prefix `SIGNALS_*`, binaries `signals` /
  `signalsctl`, and snapshot format `signals-snapshot.v1` were already
  de-arq'd; only stale references to the old names remained). Stale references
  to the already-renamed sibling repos were updated to their current canonical
  names (`Elevarq/Arq` -> `Elevarq/Analyzer`, `Elevarq/Arq-Workbench` ->
  `Elevarq/Workbench`, `github.com/elevarq/arq` -> `github.com/elevarq/analyzer`,
  spec dir `arq-analyzer-v0.1` -> `elevarq-analyzer-v0.1`). The
  `check-no-legacy-arq.sh` guard was converted from a baseline ratchet to a
  **burn-to-zero gate** (fails on the first legacy-arq hit) and its scan engine
  was fixed to be honest on macOS: it now uses Python 3 (the authoritative
  regex engine) instead of `git grep -P`, which silently matches nothing where
  `git` lacks PCRE. The obsolete `scripts/de-arq-baseline.txt` was removed.

### Fixed

- Flaky `integration-pg` output-contract test: the `pg_stat_progress_*` family
  collectors share one family spec (`pg_stat_progress_family_v1.md`) that
  intentionally carries no `## Output columns` table (their columns are
  per-major, populated by `RegisterOverride`, documented inline at the
  registration site). The resolver derived a per-collector `<id>.md` path that
  does not exist and failed whenever a progress row was sampled — a flake,
  since a progress row only appears while the operation is in flight. The six
  progress collectors are now classified column-dynamic (row-presence only,
  consistent with the family spec), and a deterministic regression asserts
  every `pg_stat_progress_*` collector stays classified. (#383)

### Security
- Bumped the Alpine 3.21 runtime base image to the build shipping openssl
  `3.3.7-r1`, clearing **CVE-2026-45447** (HIGH — heap use-after-free in
  OpenSSL `PKCS7_verify()`), which affected the previously-pinned base
  (`3.3.7-r0`). The released image scans clean of fixable CRITICAL/HIGH
  vulnerabilities. (#430)

## [1.3.0] - 2026-08-17

### Added

- Object and default access-privilege collectors: `object_privileges_v1`
  (table/view/matview/sequence/foreign-table `relacl`, schema `nspacl`,
  function `proacl`) and `default_privileges_v1` (`pg_default_acl`). Both
  normalise the `aclitem[]` ACLs via `aclexplode()` into (grantee, privilege,
  grantable) rows, rendering the `PUBLIC` pseudo-role explicitly, so a
  downstream security-posture analysis can flag over-broad grants — grants to
  `PUBLIC` or broad privileges on the `public` schema. Category `security`,
  no extra grant beyond the default `pg_monitor` collection role, role names
  handled as the existing non-sensitive catalog data. Feeds the
  `broad-or-public-grants` finding in Analyzer #1757 (#363).

### Fixed

- Scheduled auto-export (`export_on_collect` / `export_dest`, #350) now writes
  **one export ZIP per database** instead of a single combined multi-target
  archive. A directory-sweeping consumer (e.g. the Analyzer snapshot inbox)
  identifies a database from the single snapshot in an archive, so a combined
  archive was read as one database — collapsing N collected databases into one.
  Each target is now exported separately (target-scoped, atomic temp+rename,
  unique flat `<instance>-t<targetID>-<timestamp>.zip` filename); a per-target
  failure is isolated and never disrupts collection. Spec: SIGNALS-R127
  (Elevarq/Signals#368).

### Security

- Bumped `golang.org/x/mod` to v0.40.0, clearing two HIGH advisories
  (GO-2026-6179 / GO-2026-6180 — GOPROXY/GOSUMDB module-integrity issues).
  `govulncheck` already reported the affected paths were not called; the
  module version is raised to clear the alerts (#371).

## [1.2.0] - 2026-08-13

### Added

- Scheduled auto-export: an optional scheduler exports a diagnostic
  snapshot to a configured file location after each collection cycle,
  writing an atomic `<instance>-<UTC-nanos>.zip` per run. Enabled via
  `SIGNALS_EXPORT_ON_COLLECT` + `SIGNALS_EXPORT_DEST`. Signals collects,
  stores, and can export on a fixed interval with no external consumer
  required (SE-R010..R013, SE-INV-01/02) (#350).
- `pg_constraints_v1` now emits `is_validated` (from
  `pg_constraint.convalidated`): `false` flags a `NOT VALID` FK/CHECK
  constraint — enforced for new writes but never validated against
  existing rows and not trusted by the planner — read from the clean
  catalog boolean instead of string-parsing `condef` (#342).
- Helm chart supports multiple PostgreSQL targets in a single release,
  rendering one collection configuration per target (#347).
- Examples: a repeatable one-command local snapshot and a
  constraint-rich seed so the collectors have representative data to
  report (#339).

### Fixed

- FC-05 false-clean export gap: a default-scope `GET /export` with no
  successful collection data no longer returns a clean, empty HTTP 200
  ZIP that a consumer cannot distinguish from a fresh system. The
  default scope is now **refused** with HTTP 422 and a `reason` that
  distinguishes `no_collection_yet` from `last_collection_failed`
  (naming the bounded failure category), emitting an `export_rejected`
  audit event. A collection cycle that fails entirely for an enabled
  target (`cycleStatus == "failed"`) now durably records its outcome
  (new `target_cycle_outcomes` table, migration 005) instead of being
  log-only, so the export can read it; a later successful cycle clears
  the marker. Every emitted export `metadata.json` (all scopes) now
  carries a `collection_status` marker (`ok` / `no_collection_yet` /
  `last_collection_failed`); the forensic `--all` / selector scopes
  stay permissive but are never a silent clean snapshot. New rules
  SIGNALS-R125 (export refusal) and SIGNALS-R126 (persisted last-cycle
  outcome); INV-SIGNALS-25. Composes with the consumer-side Analyzer
  hardening (Elevarq/Analyzer#1885, #1887) so a broken Signals
  collection surfaces as a detectable failure (#340).

## [1.1.0] - 2026-07-28

### Added

- `index_health_summary_v2` collector: decision-grade index health evidence
  (#295).
- Partitioned-index and relation-kind evidence in `index_health_summary_v2`
  (#298).
- Collector output-contract verification against a live PostgreSQL: an
  `integration`-tagged test seeds representative schema (parent + child
  with an unindexed FK), runs the full collection, exports a snapshot ZIP
  via the production export path, and asserts the per-collector output
  contract — internal-`"char"` columns serialize as single-char strings
  (the `contype == "f"` regression lock for #312), spec-declared columns
  are present, and the status↔payload invariant holds end-to-end. Runs in
  a new CI job matrixed across PG 14/15/16/17/18 (#314). Closes the STDD
  gap where a specification's declared output was never asserted in the
  exported ZIP end-to-end.
- Output-contract harness coverage for the remaining internal-`"char"`
  schema collectors #314 missed: the sweep now seeds a partitioned table,
  a trigger, and a SQL function and asserts
  `pg_partitions_v1.partition_strategy`,
  `pg_triggers_v1`/`pg_triggers_definitions_v1.tg_enabled`, and
  `pg_functions_v1`/`pg_functions_definitions_v1.volatility` decode as
  single-char strings (never JSON numbers), regression-locking #319's
  central OID-18 normalization across the whole char family. When a
  superuser DSN provisions the FDW capability the harness also seeds a
  foreign table and asserts `fdw_foreign_tables_v1.relkind == "f"`;
  without the capability that leg is a documented skip. Test-only — the
  production normalization already landed in #319 (#326).
- Output-contract harness now asserts spec-declared output columns for
  EVERY registered collector, not only the schema ones — closing the
  #314 fast-follow (#316). Declared columns are derived from each
  collector's spec `## Output columns` table at test time (never
  hand-copied, so they cannot drift from the spec); the seed gained a
  view, materialized view, enum + composite type, RLS policy, extended
  statistics, a SET-config function, and a user rule so the previously
  zero-row schema collectors now emit rows and are asserted. Collectors
  that legitimately emit no rows in the test environment (needing
  concurrent sessions, in-flight operations, replication, an
  uninstalled extension, a privilege the `pg_monitor` role lacks, or a
  rare catalog object) are enumerated in an explicit zero-row allowlist
  with per-collector reasons; a collector emitting no rows that is not
  allowlisted fails the harness, and a coverage report records the
  asserted count and the not-exercised allowlist (no silent coverage
  gaps). Test-only — no production SQL changed; a mutation spot-check
  (renaming `pg_indexes_v1.indexname`) confirms the sweep goes RED on a
  dropped/renamed declared column (#316).
- Type-contract audit locking the PostgreSQL type classes beyond
  internal-`"char"`: a sibling `integration`-tagged harness
  (`TestIntegration_CollectorTypeContractAgainstRealPG`) asserts, against
  the exported ZIP read back through the same `encoding/json` decode a
  consumer uses, that each audited class lands in the Analyzer-expected
  JSON form — `numeric`/`decimal` as a number (a `NaN` as the string
  `"NaN"`), `jsonb` as an object, arrays as arrays, timestamps as RFC3339
  strings, `oid` as a number, and `bool` as `true`/`false` — the general
  case of the `"char"` bug (#312) that fixed the FK-index miss
  (Elevarq/Analyzer#1871). Measured (not guessed) across PG 14–18 and
  cross-checked against the live Analyzer consumer: no class required a
  fix — the `"char"` class was uniquely broken (pgx's default codec
  returns an integer) while every other class already has a correct pgx
  codec, so this is test-only with no production SQL change. Two nuances
  measurement caught: the redacted FDW option columns
  (`fdw_options`/`server_options`/`foreign_table_options`) are
  deliberately rendered `text[]`→object by the redaction post-processor
  (a contract the Analyzer ingestion test pins) and are asserted as
  objects, and `pg_policies_v1.permissive` is correctly a `text` string.
  An explicit type-class coverage map records which type×collector
  combinations are exercised versus not (`bytea` has no collector column
  and is recorded not-exercised), so no class can silently drift; mutation
  spot-checks (a `bool` asserted as a number, and a vacuous no-null
  assertion) confirm the lock goes RED. Runs in the existing PG
  14/15/16/17/18 CI matrix (#320).

### Fixed

- The Helm chart can now deploy the shipped `mtls` (client-certificate)
  authentication method. Previously `deploy/helm/signals/values.schema.json`
  rejected `target.authMethod: mtls` and `templates/configmap.yaml`
  rendered no `sslcert` / `sslkey` / `sslkey_passphrase_file` fields, so a
  supported target could be hand-configured but not deployed through the
  chart. The schema now admits `mtls` and adds `target.sslCertFile`,
  `target.sslKeyFile`, and optional `target.sslKeyPassphraseFile`
  (conditionally requiring cert+key paths for `mtls`, mirroring
  config.go FC-MTLS-001); the ConfigMap renders those paths into
  `signals.yaml` only when set. Only filesystem PATHS reach the values
  and ConfigMap — certificate, key, and passphrase contents are mounted
  from a Kubernetes Secret via `extraVolumes` / `extraVolumeMounts`. The
  chart README authentication table and `docs/database-connections.md`
  document the mount (#330).
- Concurrent exports can no longer cross-contaminate each other's
  archives. The daemon shares one long-lived `export.Builder` across
  every `GET /export` request, and request-specific scope (resolved
  snapshots, resolved run set, snapshot-ID membership, run-scope label)
  was stored on that shared Builder — so two overlapping exports with
  different selectors raced on those fields and one archive could report
  the other's scope (a data race under `go test -race`). Request scope
  is now local and immutable for a single `WriteTo` call, carried in a
  per-call value threaded through every writer; the Builder holds only
  set-once construction-time config. Two concurrent exports with
  different `--snapshot-id`/`--target-id` vs `--all`/default selectors
  now each contain only their own data (#323, SIGNALS-R110).
- The per-collector export directory is now a strict regrouping of the
  export's already-resolved in-scope run set instead of a fresh, more
  permissive re-query. Previously `writePerCollectorFiles` re-queried by
  `target_id` + time range only, so a snapshot-scoped archive could
  carry a payload from another snapshot, the default scope could pull
  disabled-target and history runs absent from `query_runs.ndjson`, and
  an unscoped multi-target export grouped only by `query_id` — one
  target silently won and attribution was lost. Files are now grouped by
  `(target_id, query_id)` under `per-collector/<target_id>/`, so every
  per-collector run also appears in canonical `query_runs.ndjson` and
  target attribution is preserved. A missing or corrupt payload for a
  successful in-scope run now fails the export (same guard as
  `query_results.ndjson`) instead of emitting a zero-row success stub
  (#322, SIGNALS-R080).
- Budget exhaustion **during** a collector query now persists the partial
  cycle instead of discarding it (#329). When a target's per-cycle time
  budget elapsed while a collector query was running, the query returned a
  deadline error and the parent budget context was also expired — so the
  per-query `ROLLBACK TO SAVEPOINT` / `RELEASE SAVEPOINT` that recover the
  read transaction ran under that expired context, PostgreSQL rejected
  them, and `collectTarget` returned a hard error before it could append
  the remaining `budget_exhausted` runs or commit. The result was the exact
  completeness gap #8 / SIGNALS-R108 closed: no persisted partial snapshot
  and no status rows for the collectors that never got a turn. The savepoint
  recovery now runs under a bounded fresh context (mirroring the fresh-context
  commit), so the recovery succeeds on the still-open connection, every
  remaining due collector is recorded `skipped`/`budget_exhausted`, the
  attempted collector is `failed`/`timeout`, and the partial snapshot + the
  complete run inventory persist atomically as a `partial` cycle. Locked by a
  live-PostgreSQL, `-race` regression test that forces the budget to expire
  mid-query (`internal/collector/budget_exhaustion_live_test.go`,
  `integration`-tagged / `SIGNALS_TEST_PG_DSN`-gated).
- Retention cleanup now deletes a run's `query_results` payload and its
  `query_runs` row inside a single SQLite transaction, so both commit
  together or roll back together (#327). Previously the two deletes ran as
  separate autocommit statements: a crash, SQLite error, lock failure, or
  disk fault after the payload delete but before the run delete left a
  `status=success` run with no joinable payload — re-creating the #312
  orphaned-success integrity failure from the retention path. Both the
  legacy flat helper (`DeleteQueryRunsOlderThan`) and the per-class
  production helper (`DeleteQueryRunsOlderThanByClass`) get the same
  all-or-nothing guarantee (INV-SNAP-STATUS-PAYLOAD / FC-23).
- Config reload now closes a target's connection pool whenever **any**
  connection-affecting field changes, not only the
  host/port/database/user/sslmode/password-source subset. Previously a
  reload that changed only a TLS field (`sslrootcert_file`, `sslcert`,
  `sslkey`, `sslkey_passphrase_file`), a credential selector
  (`auth_method`, `region`, `azure_client_id`,
  `gcp_impersonate_service_account`, `secret_ref`, `secret_json_key`),
  or the credential cache TTL (`max_cache_ttl`) left the stale pool in
  place. Because the pool's `BeforeConnect` closure captured the old
  target config, even future connections kept resolving the old auth
  method / secret / cloud identity / cert / CA, so reload reported
  success while the requested configuration never took effect
  (SIGNALS-R100.1, security-relevant). The reload comparison now
  derives a connection identity from the exhaustive pool-affecting
  field set, guarded by a reflection test so a newly added credential
  field cannot be silently omitted. Profile-only changes still take
  effect without dropping the pool. (#328)
- Snapshot char-type columns (`contype`, `relkind`, `relpersistence`,
  `provolatile`, `prokind`) are now emitted as text via `::text` casts
  instead of the PostgreSQL internal `"char"` type, which pgx decodes as an
  integer byte value. Previously e.g. `contype` serialized as `102` rather
  than `"f"`, so a consumer reading the value as a string silently skipped
  every foreign-key constraint — the root cause of the Analyzer
  missing-FK-index miss (Elevarq/Analyzer#1871). A collector run is also
  never marked `success` before its payload is persisted, so
  `query_runs`/`collector_status` can no longer claim rows the export does
  not carry (#312, #313).
- `pg_class_storage_v1` emitted `relpersistence` uncast, so pgx scanned
  the internal `"char"` as a byte integer (`112`/`117`/`116`) instead of
  `p`/`u`/`t` — a residual of the #312 class the new #314 harness caught.
  Now cast `::text` like the other char columns (#314).
- Central char-type (OID 18) normalization at the connection boundary: an
  `AfterConnect` pool hook registers the PostgreSQL internal `"char"` type
  to decode as text on every pooled connection, so all collectors emit char
  codes as strings regardless of per-column casts. This fixes the residual
  raw `relkind` (`catalog_bloat`/`catalog_index_bloat`/`catalog_fdw`),
  `provolatile`/`volatility` (`catalog_schema` functions), and `attidentity`
  (`catalog_schema` identity columns) that the per-column `::text` sweep
  missed, and closes the class for all future queries (#319).
- AWS EC2 deploy paths now forward the whole `signals.env` to the collector,
  not a partial subset (#299).

### Changed

- Weekly security scan scheduled on the Monday-night cleanup window (#308).
- Corrected the scheduled-scan timezone to `America/Los_Angeles` (#311).
- Bump `google.golang.org/api` 0.288.0 -> 0.289.0 (#296).
- Dependency group bumps: go-minor and actions-minor updates (#309, #310).

### Security

- Bump `google.golang.org/grpc` v1.82.0 -> v1.82.1 to remediate
  GHSA-hrxh-6v49-42gf ("gRPC-Go: xDS RBAC and HTTP/2 Vulnerabilities", HIGH).
  grpc is an indirect dependency; patch release, no API change (#301).

## [1.0.3] - 2026-07-19

### Fixed

- Chart `values.schema.json` no longer sets top-level `additionalProperties:
  false`. AWS's Amazon EKS add-on ingestion renders the chart with Helm's
  reserved `global` value injected, and a closed top level made `helm template`
  fail (`additional properties 'global' not allowed`), so the add-on version
  failed ingestion with `INVALID_HELM_TEMPLATE`. The declared buyer-configurable
  properties (from #285) and enum validation are retained, so the derived add-on
  configuration schema is unchanged; only the top level is left open (#290).
  Buyer Helm/ECS installs were unaffected (pure-default render always passed).

## [1.0.2] - 2026-07-19

### Fixed

- Helm chart `values.schema.json` now declares the buyer-configurable surface
  (`target.*`, `persistence.storageClass`, `serviceAccount.annotations`, `api`,
  `env`, `extraVolumes`/`extraVolumeMounts`, alongside the existing `extraEnv`
  guard). AWS derives the Amazon EKS add-on configuration schema from this file,
  so the previous `extraEnv`-only schema left the add-on reporting "No
  configuration support" — a buyer could not point it at a database. The schema
  also adds enum validation for `target.sslmode`/`authMethod`, `env`, and
  `image.pullPolicy`. No change to rendered manifests for existing values
  (#285). Reaches the live EKS add-on only via a re-hosted, re-submitted release.

## [1.0.1] - 2026-07-17

### Security

- Go toolchain and container builder bumped 1.26.4 -> 1.26.5 (#253): remediates GO-2026-5856
  (Encrypted Client Hello privacy leak in `crypto/tls`, reachable via the
  connection pool, HTTP server, and cloud credential fetchers). No code
  changes. The release Dockerfile now pins the same fixed patch release as CI,
  so published binaries do not retain the vulnerable standard library.
- Documented risk acceptance for GO-2026-5932 (`.grype.yaml`, #256):
  `golang.org/x/crypto/openpgp` is unmaintained upstream with no fixed
  version; the package is not imported by this module (`go mod why`
  confirms), and the symbol-level govulncheck gate would flag any future
  import. Nightly grype SARIF uploads also hardened against
  SBOM-sourced results without artifact locations, which broke the
  code-scanning upload on the first real finding.

### Added

- Canonical collector inventory: `specifications/collectors/collector-inventory.json`
  is a committed, machine-readable list of every registered collector ID and
  category, regenerated with `go run ./cmd/gen-collector-inventory` and held
  in sync with the query registry by a CI gate (R119-R122, #252). Gives
  out-of-module consumers (the Workbench bundled-catalogue generator, the
  Analyzer's catalogue freshness checks) a mechanical view of the wire-name
  enum instead of the spec-filename walk that let the downstream catalogue
  go stale.

### Fixed

- Helm persistence now applies `fsGroup: 10001` with
  `fsGroupChangePolicy: OnRootMismatch`, allowing the hardened non-root process
  to initialize SQLite on a freshly provisioned EBS volume (#275).
- Helm now implements the documented, schema-validated `extraEnv` path for
  daemon TLS file settings and controlled non-secret overrides; secret-backed
  entries use `valueFrom`, and chart-managed environment names fail closed
  instead of rendering duplicates (#274).
- AWS Marketplace installation instructions now provision the EBS CSI driver
  and an explicit `gp3` StorageClass before enabling the default persistent
  volume, preventing clean EKS installs from waiting forever on an unbound PVC
  (#273).
- AWS Marketplace verification commands now target the chart's actual
  `<release>-signals` Deployment name instead of a non-existent `signals`
  Deployment (#276).
- Snapshot export: `query_runs.ndjson` rows now carry the persisted
  `status` and `reason` fields (R118, #250). Owner-only privilege skips
  (`skipped`/`privilege_owner_only`, R116) previously serialized as bare
  permission-denied errors, indistinguishable from genuine collector
  failures; ZIP consumers can now read the classification instead of
  re-deriving it from the SQLSTATE. Additive change — all pre-existing
  fields are unchanged.

## [1.0.0] - 2026-06-30

> **1.0 — first stable release.** Promotes `0.10.0-rc.1` to GA with **no
> functional changes** — the same bits, validated across a wide range of AWS
> tests, re-tagged `1.0.0`.
>
> **Highlights since the beta line.** AWS passwordless onboarding validated
> end-to-end across **all four credential methods** — `password`,
> `secret_store` (AWS Secrets Manager), `secret_store` (AWS SSM Parameter
> Store), and `aws_rds_iam`; runnable AWS / Azure / GCP onboarding templates;
> least-privilege owner-only collector degradation (`pg_statistic_ext_data`
> collectors skip rather than fail under a `pg_monitor` role); CI-validated
> Terraform modules; and a live-validated AWS `aws_rds_iam` deploy path
> (operator-gated smoke).
>
> **Scope.** GA support is the **AWS** deploy paths. The Azure (`azure_entra`)
> and GCP (`gcp_cloudsql_iam`) templates are runnable and unit/integration-
> tested; end-to-end live validation is in progress and tracked for 1.1.
>
> **Upgrade.** No config or behavior changes from `0.10.0-rc.1`. Pin the
> `1.0.0` image / chart.

## [0.10.0-rc.1] - 2026-06-25

> **Release candidate.** Closes the launch-readiness items found in the
> deploy/onboarding review: the AWS/Azure/GCP passwordless onboarding
> templates are runnable as documented, image tags are unified, the
> extended-statistics-data collectors degrade cleanly under a
> least-privilege role, the Terraform modules are validated in CI, and the
> AWS `aws_rds_iam` path is live-validated against an IAM-auth RDS.

### Added

- **CI: `terraform validate` for the cloud onboarding modules (#202).** A new
  `Terraform Validate` workflow runs `fmt -check` + `init -backend=false` +
  `terraform validate` across `deploy/{aws,azure,gcp}/terraform` on every PR
  that touches those modules. Backend-free, so no cloud credentials are used
  and nothing is provisioned. All three modules validate clean; the earlier
  failure was an environment-specific provider-plugin issue, not a template
  defect.
- **Operator-gated AWS `aws_rds_iam` live-smoke workflow + runbook (#201).**
  A `workflow_dispatch`-only `AWS RDS IAM Live Smoke` workflow does
  `terraform apply` against an IAM-auth RDS instance, transiently grants the
  collector role SSM to reach the loopback-only API, forces a collection,
  asserts a passwordless snapshot, then always `terraform destroy`s. It is
  **not** part of default CI — nothing runs and no cloud cost is incurred
  until an operator dispatches it with an `AWS_LIVE_SMOKE_ROLE_ARN` (GitHub→AWS
  OIDC, no long-lived keys). See `deploy/aws/LIVE-SMOKE.md`. Azure/GCP variants
  follow the same shape (follow-up).

### Changed

- **Swept all deploy assets to image tag `0.10.0-beta.7` (#199).** The Helm
  chart (`Chart.yaml` `version`/`appVersion`, `values.yaml` `image.tag`) had
  drifted to `beta.6` and the Azure/GCP Terraform + Azure Bicep to `beta.5`;
  all now pin the smoke-tested `beta.7`. (AWS templates are bumped in #198.)

### Fixed

- **AWS onboarding templates are now runnable as documented (#198).** The
  CloudFormation and Terraform templates ran the image as
  `${ImageUri} --config …`, which replaced the `signals` `CMD` so tini tried to
  exec `--config`; they now pass the `signals` subcommand explicitly. User-data
  mints a control-plane API token and passes it via `SIGNALS_API_TOKEN` (stored
  root-only at `/root/signals-api-token`, outside the bind mount) so the
  documented `signalsctl status` / `export` verification can authenticate, makes
  the bind-mounted config world-readable for the non-root container, and pins the
  AWS image-tag defaults to `0.10.0-beta.7`.
- **Azure and GCP onboarding templates are now runnable as documented (#205).**
  The Azure (Terraform + Bicep) and GCP (Terraform) templates carried the same
  defects fixed for AWS in #198: they ran the image as `${image} --config …`,
  which replaced the `signals` `CMD` so tini exec'd `--config`; they now pass
  the `signals` subcommand explicitly. Cloud-init mints a control-plane API
  token and passes it via `SIGNALS_API_TOKEN` (stored root-only at
  `/root/signals-api-token`, outside the bind mount) so the documented
  `signalsctl status` / `export` verification can authenticate, and makes the
  bind-mounted config world-readable for the non-root container.
- **Extended-statistics-data collectors degrade as skipped under a
  least-privilege role, and stop the repeated (incorrect) pg_monitor
  advisory (#200).** `pg_statistic_ext_data` has PUBLIC SELECT revoked, so
  `pg_statistic_ext_data_v1` / `pg_statistic_ext_data_mcv_v1` return
  SQLSTATE 42501 for a `pg_monitor` role (the `LEFT JOIN` does not rescue
  it; access needs superuser or an explicit GRANT). These collectors now
  record `status=skipped, reason=privilege_owner_only` instead of
  `failed`, so the cycle is no longer reported `partial` for an expected
  privilege boundary. The operator advisory is corrected (the missing
  privilege is not `pg_monitor`) and logged once per `(target, collector)`
  per daemon run instead of every poll. Spec:
  `specifications/owner_only_privilege_degradation.md` (R116, R117);
  corrects the prior `pg_statistic_ext_data_v1` FC-03 / AT-02, which
  wrongly assumed the `LEFT JOIN` yields `available=false` rows for a
  non-owner role.

## [0.10.0-beta.7] - 2026-06-19

> **Highlights.** Adds the AWS Systems Manager Parameter Store `secret_store`
> backend, completes the de-`arq` rename to Elevarq Signals, and closes a
> credential-redaction gap found during beta testing.
>
> **Breaking — first-party importers must update import paths.** The Go
> module path changed `github.com/elevarq/arq-signals` ->
> `github.com/elevarq/signals`, and the repository was renamed
> `Elevarq/Arq-Signals` -> `Elevarq/Signals` (old URLs redirect). The
> deprecated `arqctl` / `arq-signals` binary aliases were removed — use
> `signals` / `signalsctl`.
>
> **Security.** `pg_stat_statements` query text is now redacted of structured
> credential literals (role/user `PASSWORD`, libpq conninfo `password=`)
> before persistence and export (#188).
>
> **Upgrade notes.** No config changes required beyond the import-path /
> binary-name renames above. The committed `Chart.yaml` version is stamped
> from the release tag at package time, so it may lag the tag.

### Added

- **`secret_store`: AWS Systems Manager Parameter Store backend (#157).**
  A target's database password may now live in Parameter Store, referenced
  by ARN (`arn:aws:ssm:<region>:<acct>:parameter/<name>`). The parameter is
  fetched with `GetParameter` and `WithDecryption=true`, so a `SecureString`
  is returned decrypted and a plain `String` passes through. The region is
  taken authoritatively from the ARN, and the `ssm` vs `secretsmanager` ARN
  service segment selects the backend. Requires `ssm:GetParameter` (plus
  `kms:Decrypt` on the CMK for a `SecureString`). All other `secret_store`
  behaviour (verify-full floor, no inline password, never-log, per-target
  cache, `secret_json_key`) is unchanged.

### Changed

- **Completed the de-`arq` rename (#171, closes #62).** With the GitHub
  repository renamed to `Elevarq/Signals`, the last structural Arq names
  are gone: the **Go module path** is now `github.com/elevarq/signals`
  (first-party consumers must update imports), the spec tree moved
  `features/arq-signals/` → `features/signals/`, requirement IDs are
  `SIGNALS-*` (was `ARQ-SIGNALS-*`), and residual `Elevarq/Arq-Signals`
  repo URLs / issue links now point at `Elevarq/Signals`. The deprecated
  `arqctl` / `arq-signals` binary aliases were already removed (#168).
  References to the sibling **Arq analyzer** repo are unchanged — that is
  a separate product.
- **BREAKING — removed the residual `arq` branding from every user-facing
  interface (#137).** Beta intentionally froze these names (see the
  beta.4 note below); with adoption beginning, this is the last window to
  rename them without a compatibility shim. There are no aliases for the
  old names — update configs, environments, and provisioning before
  upgrading. Renames:
  - **Environment variables:** the `ARQ_SIGNALS_*` prefix becomes
    `SIGNALS_*` (e.g. `ARQ_SIGNALS_API_TOKEN` -> `SIGNALS_API_TOKEN`,
    `ARQ_SIGNALS_CONFIG` -> `SIGNALS_CONFIG`). The two non-prefixed vars
    follow: `ARQ_ENV` -> `SIGNALS_ENV`, `ARQ_ALLOW_INSECURE_PG_TLS` ->
    `SIGNALS_ALLOW_INSECURE_PG_TLS`.
  - **Default config directory:** `/etc/arq/` -> `/etc/signals/` (default
    search path `/etc/signals/signals.yaml`; control-plane token default
    `/etc/signals/control-plane.token`).
  - **Default SQLite store path:** `/data/arq-signals.db` -> `/data/signals.db`.
  - **PostgreSQL `application_name`:** every collector connection now
    identifies as `signals` (was `arq-signals`); the pg_stat_activity /
    pg_stat_statements self-filter matches the new value.
  - **Snapshot export schema:** `schema_version` is now `signals-snapshot.v1`
    (was `arq-snapshot.v1`); the export metadata key `arq_signals_version`
    becomes `signals_version`. **Downstream consumers of the export
    (Elevarq Analyzer/Insight) must accept the new identifier** — see #137
    for the cross-repo follow-up.
  - **Control-plane config:** `signals.mode: arq_managed` -> `managed`;
    keys `arq_control_plane_token_file` / `arq_control_plane_token_env` ->
    `control_plane_token_file` / `control_plane_token_env`.
  - **Audit-log reason value:** `scheduled_arq_cycle` -> `scheduled_cycle`.
  - **Documented DB monitoring role:** examples now use a single `signals`
    role (was the inconsistent `arq_signals` / `arq_monitor`); read-only
    example role `arq_signals_ro` -> `signals_ro`.
  - **Deploy/example names:** Docker volume `arq-data` -> `signals-data`;
    example Kubernetes secret names `arq-pg-password` / `arq-db-credentials`
    / `arq-api-token` -> `signals-*`.

  Unchanged (tracked separately): the Go module path
  `github.com/elevarq/arq-signals` and the repository URL stay until the
  repository rename (#62); internal `ARQ-SIGNALS-*` requirement IDs are an
  internal traceability scheme. Prometheus metric names are renamed in
  the companion change below (#139).

- **BREAKING — renamed the Prometheus metric prefix `arq_signal_*` ->
  `signals_*` (#139).** Completes the de-`arq` rename for the `/metrics`
  endpoint surface. There are no aliases — update dashboards, recording
  rules, and alert rules before upgrading. All 14 series rename, e.g.
  `arq_signal_collection_cycles_total` -> `signals_collection_cycles_total`,
  `arq_signal_circuit_state` -> `signals_circuit_state`,
  `arq_signal_export_requests_total` -> `signals_export_requests_total`.
  Label names, label-value enums, and metric semantics are unchanged.

- **Renamed the residual `arq` developer-facing identifiers left out of
  #137 (#150).** These are internal/cosmetic names with no operator-facing
  surface, so #137 correctly scoped them out; this completes the de-`arq`
  rename. No behaviour change, no aliases needed (none are read by CI or
  by operators):
  - **Live/integration test env vars:** `ARQ_TEST_*` -> `SIGNALS_TEST_*`
    and `ARQ_DOCTOR_TEST_*` -> `SIGNALS_DOCTOR_TEST_*` (e.g.
    `ARQ_TEST_PG_DSN` -> `SIGNALS_TEST_PG_DSN`,
    `ARQ_TEST_TSDB_DSN` -> `SIGNALS_TEST_TSDB_DSN`). Set only by developers
    running the build-tag-gated live tests manually. The naming spec
    acceptance docs and `features/arq-signals/traceability.md` were updated
    in lockstep.
  - **Transient SAVEPOINT name:** the per-query savepoint is now
    `signals_q_%d` (was `arq_q_%d`); observable in `pg_stat_activity` /
    server logs during a collection cycle.
  - **Guided-connect temp file prefix:** `.arqctl-connect-*.yaml` ->
    `.signalsctl-connect-*.yaml`.
  - **Sample DB usernames** in test fixtures and example DSNs use the
    brand-neutral `monitor` (was `arq`).
  - **Stale test names** carrying the old brand were renamed
    (`TestR083ArqManagedRequiresToken`,
    `TestR083ControlPlaneTokenSetsArqActor`,
    `TestHelm_ConfigMapIsMountedAtEtcArq`).

  These last Arq-prefixed identifiers (the module path, the `features/`
  spec tree, and the requirement-ID prefix) were completed once the
  repository was renamed — see the #171 entry above.

### Removed

- **Deprecated binary aliases `arqctl` and `arq-signals` (#168).** The old
  Arq-branded names introduced as a transitional courtesy in #62 are gone:
  the daemon and CLI no longer respond to (or warn under) those names, and
  the container image / `make build` no longer create the symlinks. Use
  `signals` and `signalsctl`. Brought forward from the originally planned
  post-launch removal ahead of the repository rename (#62).

### Fixed

- **Corrected the documented `signalsctl doctor` config path that pointed
  at a non-existent `/etc/signals-signals/` directory (#153).** The Helm
  chart mounts the ConfigMap at `/etc/signals` and the daemon's default
  config is `/etc/signals/signals.yaml`, but
  `docs/install/kubernetes-production.md` told operators to run
  `signalsctl doctor --config /etc/signals-signals/signals.yaml`, which
  fails on copy-paste — the path does not exist in the pod. The
  `specifications/doctor.md` example output had the same doubled directory
  (plus the wrong filename `config.yaml`). Both now reference
  `/etc/signals/signals.yaml`. The `signals-signals` *resource* names in
  the same doc are correct (Helm renders `{release}-signals` and the docs
  install with release name `signals`) and are unchanged. Documentation
  only.

- **Example DB monitoring roles renamed to the single `signals` role
  (#141).** #137's claim that the examples use a single `signals` role
  was incomplete — the role-creation SQL and the snapshot fixture were
  missed, leaving the bundled Docker quickstart and TimescaleDB demo
  broken (their Compose files target user `signals`, but `init.sql` /
  `roles.sql` created `arq_monitor`, so the collector could never
  authenticate). Renamed `arq_signals` / `arq_monitor` -> `signals` in
  `examples/init.sql`, `examples/local-safe-role/signals.yaml.example`,
  and `examples/snapshot-example/snapshots.ndjson`, and
  `arq_monitor` / `arq_monitor_owner` -> `signals` /
  `signals_monitor_owner` in the TimescaleDB demo
  (`examples/timescaledb-demo/roles.sql`, `seed.sql`) to match the
  names already wired in those demos' Compose files. Example-only
  change; no product behaviour is affected.

- **Cleared remaining hyphenated `arq-signals` references from the
  examples (#143).** Follow-up to #137/#127. Renamed the example SQLite
  store paths `./arq-signals.db` / `./arq-signals-test.db` ->
  `./signals.db` / `./signals-test.db`
  (`examples/local-safe-role/signals.yaml.example`,
  `examples/local-superuser-override/signals.yaml.example`) and the
  residual prose use of "arq-signals" as the product name ->
  "Elevarq Signals" in example comments and headers
  (`examples/README.md`, `examples/docker-compose.yml`,
  `examples/docker-compose.prod.yml`, `examples/signals.yaml`,
  `examples/init.sql`, `examples/timescaledb-demo/docker-compose.yml`).
  Service identifiers were already named `signals`; this is prose and
  example-path only, with no product behaviour impact.

- **Cleared residual `arq` names from the `deploy/` IaC templates
  (#145).** #137 renamed the config directory, store path, and Docker
  volume and its changelog already claimed `/etc/arq/` -> `/etc/signals/`,
  `/data/arq-signals.db` -> `/data/signals.db`, and `arq-data` ->
  `signals-data`, but the cloud provisioning templates under `deploy/`
  were outside its scope and still carried the old names, leaving the
  docs ahead of reality. The Azure Bicep cloud-init now writes config to
  `/etc/signals/`, stores the database at `/data/signals.db`, and mounts
  the `signals-data` volume (`deploy/azure/bicep/main.bicep`). The
  deployment-environment input variable `arq_env` / `ArqEnv` / `arqEnv`
  is renamed to `env` / `Env` across the AWS CloudFormation template,
  the AWS/Azure/GCP Terraform modules, and the Azure Bicep template
  (`deploy/aws/cloudformation/signals-rds-iam.yaml`,
  `deploy/{aws,azure,gcp}/terraform/`, `deploy/azure/bicep/main.bicep`).
  Provisioning-template only; the generated collector config and runtime
  behaviour are unchanged. Operators who set `arq_env` / `ArqEnv` in
  their tfvars or stack parameters must rename it to `env` / `Env`.

- **Updated the documented `control_plane_token_env` example value
  `ARQ_CONTROL_PLANE_TOKEN` -> `SIGNALS_CONTROL_PLANE_TOKEN` (#146).**
  This is the operator-chosen env-var name shown in the commented config
  examples — Signals never hard-codes or reads `ARQ_CONTROL_PLANE_TOKEN`;
  it reads whatever name the operator sets in `control_plane_token_env`,
  so this is a documentation example only, **not** a behaviour change and
  not a breaking change (the config key and the `SIGNALS_CONTROL_PLANE_TOKEN_ENV`
  override were already de-arq'd in #137). Updated in `README.md`,
  `docs/authentication.md`, and `features/arq-signals/specification.md`,
  plus the cosmetic internal variable `arqControlPlaneTokenFn` ->
  `signalsControlPlaneTokenFn` in `cmd/signals/main.go`.

- **Corrected docs/examples that still described the pre-#137 `arq`
  behaviour (#149).** #137 changed the shipped code but left several
  docs and one example describing the old names, so they actively
  misled operators. The collector identifies as
  `application_name = signals` (constant `collector.AppName`, used by
  the `pg_stat_statements_v1` self-filter), but `docs/faq.md`,
  `docs/postgres-role.md`, and `docs/collectors.md` still said
  `arq-signals` — an operator building their own self-filter from those
  docs would have matched the wrong value. The
  `examples/local-superuser-override/signals.yaml.example` comment told
  operators to set `ARQ_SIGNALS_ALLOW_UNSAFE_ROLE`, but the daemon reads
  `SIGNALS_ALLOW_UNSAFE_ROLE` (`internal/config/config.go`), so the
  override silently did nothing. Also corrected the stale identity/store
  paths `/var/lib/arq-signals` and `/var/lib/arq` -> `/var/lib/signals`
  in `specifications/doctor.md` and
  `docs/observability/operational-readiness.md`. Documentation/example
  only; the code already behaved correctly.

## [0.10.0-beta.6] - 2026-06-17

### Added

- **Secret-store credential provider (`auth_method: secret_store`, #93,
  #97).** Fetch a static database password from a cloud secret store using
  the collector's ambient cloud identity and apply it as the connection
  password - keeping the credential out of Signals' config and off disk
  while leaving rotation to the vault. The backend is inferred from the
  shape of `secret_ref`: an AWS Secrets Manager ARN, an Azure Key Vault
  secret URI, or a GCP Secret Manager resource name; a reference matching
  none is a hard startup error naming the three accepted forms. **The AWS
  Secrets Manager path is production-grade** (region taken authoritatively
  from the ARN, never `AWS_REGION` / the SDK default chain / IMDS). **Azure
  Key Vault and GCP Secret Manager are now production-wired as well (#108):**
  each `secret_ref` is routed to exactly its inferred backend's SDK - Azure
  via the `DefaultAzureCredential` chain + `azsecrets.GetSecret`, GCP via
  Application Default Credentials + `AccessSecretVersion` - and no other
  backend's SDK is ever invoked (INV005). A backend the collector's ambient
  identity cannot reach is a connect-time, target-scoped failure that does
  not stop collection for other targets.
  An optional `secret_json_key` extracts a named key from a JSON secret
  (raw value otherwise); extraction failures never echo the raw secret. The
  fetched secret is cached per target with a reuse bound of `min(vault TTL,
  max_cache_ttl)` - with neither set it is re-fetched on every reconnect so
  a rotated secret is picked up without a restart. Validation enforces the
  passwordless and `verify-full` TLS floors at startup; the secret is never
  stored, exported, or logged (metadata only). Reuses the shared
  credential-provider scaffolding from #94. Live behaviour covered by an
  env-gated smoke (`ARQ_SIGNALS_INTEGRATION_LIVE=1`).
- **GCP Cloud SQL IAM credential provider (`auth_method:
  gcp_cloudsql_iam`, #93, #96).** Connect passwordlessly to Cloud SQL for
  PostgreSQL using Cloud SQL IAM database authentication: a short-lived
  Google OAuth2 access token acquired from the collector's ambient Google
  identity (Application Default Credentials - environment / GKE workload
  identity / service-account key / `gcloud auth application-default
  login`). The token (scope fixed at
  `https://www.googleapis.com/auth/sqlservice.login`) is the connection
  password over a direct libpq `verify-full` channel - the token-as-
  password seam, not the Cloud SQL Go Connector; no secret is stored in
  Signals' config. Tokens are cached per target and re-acquired ~5 minutes
  before their ~60 minute expiry, never shared across targets, and never
  logged or exported (metadata only). Validation enforces the passwordless
  and `verify-full` TLS floors at startup; an optional
  `gcp_impersonate_service_account` lets the ambient identity impersonate a
  per-target service account, and an undiscoverable identity or denied
  impersonation is a connect-time, target-scoped failure that does not stop
  collection for other targets. The Google SDK is linked only on the
  `gcp_cloudsql_iam` path - password targets require no Google credentials.
  Reuses the shared credential-provider scaffolding from #94. Live
  behaviour covered by an env-gated smoke
  (`ARQ_SIGNALS_INTEGRATION_LIVE=1`).
- **Azure Entra ID credential provider (`auth_method: azure_entra`, #93,
  #95).** Connect passwordlessly to Azure Database for PostgreSQL -
  Flexible Server using a short-lived Microsoft Entra ID access token
  acquired from the collector's ambient Azure identity (the
  `DefaultAzureCredential` chain: environment / AKS workload identity /
  managed identity / Azure CLI). The token (scope fixed at
  `https://ossrdbms-aad.database.windows.net/.default`) is the connection
  password; no secret is stored in Signals' config. Tokens are cached per
  target and re-acquired ~5 minutes before their ~60-90 minute expiry,
  never shared across targets, and never logged or exported (metadata
  only). Validation enforces the passwordless and `verify-full` TLS
  floors at startup; a user-assigned managed identity is disambiguated by
  the optional `azure_client_id` (then `AZURE_CLIENT_ID`), and an
  undiscoverable or ambiguous identity is a connect-time, target-scoped
  failure that does not stop collection for other targets. The Azure SDK
  is linked only on the `azure_entra` path - password targets require no
  Azure credentials. Reuses the shared credential-provider scaffolding
  from #94. Live behaviour covered by an env-gated smoke
  (`ARQ_SIGNALS_INTEGRATION_LIVE=1`).
- **AWS RDS/Aurora IAM credential provider (`auth_method: aws_rds_iam`,
  #93, #94).** Connect passwordlessly to Amazon RDS / Aurora PostgreSQL
  using a short-lived RDS IAM auth token minted from the collector's
  ambient AWS identity (SDK default credential chain: env / shared
  config / EC2 instance profile / ECS task role / EKS IRSA / Pod
  Identity). The token is the connection password; no secret is stored
  in Signals' config. Tokens are cached per target and re-minted ~3
  minutes before their 15-minute expiry, never shared across targets,
  and never logged or exported (metadata only). Validation enforces the
  passwordless and `verify-full` TLS floors at startup; a missing region
  is a startup warning resolved from `AWS_REGION` /
  `AWS_DEFAULT_REGION` / instance metadata (IMDS) at connect time. The
  AWS SDK is linked only on the `aws_rds_iam` path - password targets
  require no AWS credentials. Introduces the shared credential-provider
  scaffolding (`auth_method` dispatch, per-target token cache,
  `BeforeConnect` wiring) that sibling providers reuse. Live behaviour
  covered by an env-gated smoke (`ARQ_SIGNALS_INTEGRATION_LIVE=1`).

### Changed

- **Public binaries renamed to `signals` (daemon) and `signalsctl`
  (CLI) (#125).** The open-source collector now ships under its own
  unbranded names so it can stand on its own, independent of the
  commercial Elevarq products. The container image moves to
  `ghcr.io/elevarq/signals` (Docker Hub mirror `elevarq/signals`), the
  Helm chart is renamed to `signals`, and the demo/quickstart surface
  (Dockerfiles, compose files, Helm install commands, Prometheus/Grafana
  examples, cloud deploy templates, and user-facing help text) now uses
  the new names throughout. The old names `arq-signals` and `arqctl` are
  retained as deprecation aliases: invoking either prints a one-line
  stderr warning and otherwise behaves identically. The aliases are
  removed one release after launch (tracked in #62). The Go module path
  (`github.com/elevarq/arq-signals`), the GitHub repository URL, the
  `ARQ_SIGNALS_*` environment variables, and the PostgreSQL
  `application_name = 'arq-signals'` collector identity are intentionally
  unchanged in this phase (config and integration interfaces, not binary
  branding).
- **Release signature verification is forward-compatible with the repo
  rename (#131).** The `cosign verify` `--certificate-identity-regexp` in
  the README, `SECURITY.md`, the release notes, and the release workflow
  now matches both the current `Elevarq/Arq-Signals` and the future
  `Elevarq/signals` workflow identity, so signature verification keeps
  working across the planned GitHub repository rename (#62) without a
  flag-day change.

## [0.10.0-beta.5] - 2026-06-11

Re-cut of v0.10.0-beta.4: that tag's publish job died at the Docker
Hub login (expired mirror token) before the GHCR image, chart, and
GitHub Release published (#82). Same data-collection layer as
beta.4 - only the release pipeline changed (Docker Hub login is now
non-fatal; GHCR-only on mirror-credential failure). beta.4 preserved
below for history.

## [0.10.0-beta.4] - 2026-06-11

First release carrying the TimescaleDB / Tiger Data collector family.

### Added

- **TimescaleDB detection and metadata collectors (#73, #75).** Twelve
  `timescaledb_*_v1` collectors (extension/license detection,
  hypertables, dimensions, chunk summary + recent chunks, compression
  settings + stats, continuous aggregates, policies, jobs + job
  stats, job errors) behind feature detection - safe no-ops on plain
  PostgreSQL, least-privilege (documented views only), bounded,
  redaction-aware, with `object_missing` accounting and
  extension-version gating (R114/R115).
- TimescaleDB demo fixture `examples/timescaledb-demo/` exercising
  the full collector family deterministically (#76, #79); consumed by
  the arq-timeseries-demo product-demo repository.

### Fixed

- Builder image pinned to golang 1.25.11-alpine, matching go.mod
  (#77, #78) - image builds were broken on main.

### Security

- Diagnostic DSN builder (`collector.BuildSafeDSN`, used by `arqctl
  doctor` C4 and `arqctl connect test`) now libpq-quotes every
  string-valued field, so a password or other field value containing
  whitespace or an embedded `key=value` sequence can no longer inject,
  override, or remove connection parameters (e.g. silently downgrading
  TLS or re-targeting the host). `RedactDSN` masks the quoted password
  form too. New rule ARQ-SIGNALS-R111 / INV-SIGNALS-21. (#69)
- API auth: a valid bearer token now authenticates before the per-IP
  invalid-attempt limiter is consulted, so the `429` lockout can no
  longer be weaponised. Previously a shared source IP (NAT, reverse
  proxy, or co-located pod) flooding invalid tokens could lock the
  legitimate operator or Arq control plane out of
  pause/resume/reload/export. The brute-force throttle on invalid
  attempts is unchanged. New rule ARQ-SIGNALS-R112 /
  INV-SIGNALS-22. (#68)
- API can now terminate TLS at the daemon (`api.tls_cert_file` /
  `api.tls_key_file`, env `ARQ_SIGNALS_API_TLS_CERT_FILE` /
  `ARQ_SIGNALS_API_TLS_KEY_FILE`). Set both to serve HTTPS (minimum
  TLS 1.2), neither for plain HTTP (loopback default); setting exactly
  one is a hard config error — no cleartext fallback. Closes the
  cleartext bearer-token / `/export` exposure when the listener is
  bound beyond loopback (the Helm `0.0.0.0` bind). The Helm chart adds
  an `api.tls` value, fails rendering when `networkPolicy.enabled` but
  `targetCIDRs` still holds the `0.0.0.0/0` placeholder, and warns at
  install time when the exposed API has neither TLS nor a
  NetworkPolicy. New rule ARQ-SIGNALS-R113 / INV-SIGNALS-23. (#67)

### Added

- TimescaleDB / Tiger Data collector family (R114): 12 new
  collectors under category `timescaledb` — extension detection with
  edition + feature-probed capability flags, hypertables, dimensions,
  chunks (newest-first, capped at 5000, with a complete
  per-hypertable summary making truncation detectable), approximate
  hypertable sizes, compression settings and before/after stats,
  continuous aggregates, and background jobs / job stats / job errors
  (capped at 1000). Reads only the documented PUBLIC-readable
  `timescaledb_information` views and the monitoring-priced
  `hypertable_approximate_detailed_size()` /
  `hypertable_compression_stats()` functions — no internal
  `_timescaledb_*` catalogs, no per-chunk-locking exact size
  functions. Inert on plain PostgreSQL (`extension_missing` skip,
  INV-SIGNALS-24); `view_definition` / `err_message` follow the R075
  redact path. Supported: TimescaleDB 2.17–2.27 on PG 14–18
  (best-effort 2.14–2.16, detection-only below). Docs:
  `docs/collectors.md`, `docs/postgres-role.md`,
  `docs/timescaledb-collectors-design.md`,
  `docs/timescaledb-analyzer-roadmap.md`. (#73)
- Extension-version gating (R115): discovery now captures
  `pg_extension.extversion`; collectors may declare
  `RequiresExtensionMinVersion` (gated as `version_unsupported`,
  fail-open on unknown/unparsable versions), and SQLSTATE
  42P01/42883 execution failures are classified as the new
  structured `object_missing` reason instead of a generic
  `execution_error`. (#73)
- OpenSSF Best Practices **passing** badge awarded
  ([bestpractices.dev/projects/13020](https://www.bestpractices.dev/projects/13020));
  badge added to README, SECURITY.md, and `docs/release-verification.md`.
  Clears the last Scorecard `CIIBestPracticesID` finding. (#31)

## [0.10.0-beta.3] - 2026-05-28

**Re-cut after release-pipeline fix.** `v0.10.0-beta.2`'s container
image and GitHub Release were published successfully, but the
`publish-chart` job failed to sign the Helm chart with cosign — the
job authenticated GHCR via `helm registry login` (helm's own config),
not the docker keychain cosign reads. The fix
(`docker/login-action` before `Sign chart`) is now on `main`. Same
data-collection layer as beta.2; this artifact's chart is signed.
Also fixes the `prerelease` flag on the GitHub Release page that beta.2
was missing (`action-gh-release@v3` no longer auto-detects from the
semver suffix). (#50)

## [0.10.0-beta.2] - 2026-05-28

**Beta cut after Scorecard hardening.** `v0.10.0-beta.1` was tagged but
its release pipeline run was cancelled (stuck on multi-arch GHCR
publish); the GitHub Release page was never created. This Beta cut is
the same data-collection layer (no user-observable daemon behaviour
change vs beta.1) but built and published from a `main` whose CI /
supply-chain posture has been hardened — see Security below. Consumers
should pin `0.10.0-beta.2`; `:latest` is unmoved (pre-release).

### Security

- All GitHub Actions and Docker base images in
  `ci.yml` / `release.yml` / `nightly-security.yml` / `Dockerfile` are
  pinned by 40-char content SHAs (#44). Defends against tag-rewriting
  / repo-takeover supply-chain attacks; Dependabot
  (`.github/dependabot.yml`, #34) keeps both the SHA and the
  human-readable version comment fresh.
- `release.yml` top-level workflow permissions reduced to
  `contents: read`. Writes (`packages: write`, `id-token: write`,
  `attestations: write`, `contents: write` on the release job) are
  declared per-job following the `nightly-security.yml` pattern (#39).
- `golang.org/x/sys` bumped past **CVE-2026-39824** (#30). The
  vulnerable `windows.NewNTUnicodeString` is not reachable in our
  `linux` / `darwin` builds, but the bump clears the indirect-vuln
  trail.
- `go install golang.org/x/vuln/cmd/govulncheck` pinned by SHA to the
  v1.3.0 commit (#47).
- Native Go fuzz targets added for `RedactDSN` and `DecodeNDJSON`
  (#43). >450k iterations across both targets find no panics or
  property violations at this commit.
- Branch protection applied to `main`: required status checks
  (`test`, `security-scan`, `Analyze (go)`, `Analyze (actions)`,
  `CodeQL`), `strict` (require branch up-to-date), linear history,
  no force pushes, no deletions.

### Changed (deps)

- Dependabot routine bumps: `hadolint/hadolint-action` ->
  `3.3.0` (#35), `azure/setup-helm` -> `v5` (#36),
  `actions/download-artifact` -> `v8` (#37),
  `softprops/action-gh-release` -> `v3` (#38),
  `actions/upload-artifact` -> `v7` (#40), and a gomod minor-group
  bundle across four modules (#41).

## [0.10.0-beta.1] - 2026-05-28

**First Beta release.** The data-collection layer has been cleared as
Beta-ready by external review (four passes, all P0/P1 findings
resolved); the operator-facing documentation has been swept to align
with the current behavior. This release contains significant
correctness and observability improvements to the default export, the
sensitivity model, and the collection lifecycle, plus a new
Helm-chart OCI publishing path.

Pre-release: the container `:latest` floating tag does **not** move
to this image — explicit pin to `0.10.0-beta.1` is required. The
GitHub release is marked `prerelease`. Analyzer-side ingest-contract
work tracking these producer changes lives in `Elevarq/Arq` (#906,
#907) and is not yet shipped.

### Added

- Release workflow now publishes the Helm chart as an OCI artifact to
  `oci://ghcr.io/elevarq/charts/arq-signals`, cosign-signed with the
  same keyless GitHub OIDC identity as the container image. The chart
  version is stamped from the release tag at package time. (#3)
- Collector freshness metadata in `collector_status.json`: each entry
  carries its `cadence` and a `freshness` classification
  (`fresh`/`stale`), and target-scoped exports enumerate
  eligible-but-never-run collectors as `never_run` so consumers can
  detect missing coverage. (R107, #5)

### Changed

- **Sensitivity policy: collect-everything default, privacy opt-out
  with per-collector redact/skip behavior.** High-sensitivity
  collectors run by default
  (`signals.high_sensitivity_collectors_enabled` defaults to `true`).
  The opt-out (`= false`, a one-time startup setting) behaves per
  collector based on whether the row carries non-sensitive diagnostic
  columns:
  - **Redact** path — the 4 live `pg_stat_activity` collectors
    (`long_running_txns_v1`, `blocking_locks_v1`,
    `idle_in_txn_offenders_v1`, `wraparound_blockers_v1`) keep running
    with their `query_snippet` / `blocked_query` / `blocking_query`
    columns set to `NULL`. Non-sensitive columns (`pid`, `wait_event`,
    `txn_age_seconds`, `waiting_seconds`, …) survive, so
    blocking-lock-chain shape and idle-in-txn / long-running-tx
    visibility remain.
  - **Skip** path — DDL-definition collectors and other
    whole-row-sensitive collectors are dropped as before (recorded
    `status=skipped, reason=config_disabled`).
  Each collector declares its branch via `QueryDef.SensitiveColumns`
  (non-empty → redact; empty/nil → skip).
  `metadata.json.high_sensitivity_collectors_enabled` records the
  effective state. (R075 revised v2, #6)

### Fixed

- Default export no longer drops lower-cadence collectors. The default
  scope now assembles the latest run of **each** collector per active
  target (`latest-per-collector`) instead of only the single most
  recent snapshot, which could omit 15m/1h/6h/24h evidence right after
  a 5m cycle. `metadata.json` gains a `run_scope` marker
  (`latest-per-collector` | `snapshot`). Selector exports (`--all`,
  `--snapshot-id`, `--since/--until`) are unchanged. (R084, #5)
- Collection cycles that exhaust a target's per-cycle time budget now
  record every remaining due collector as
  `skipped`/`reason=budget_exhausted` instead of leaving them with no
  row, so the status inventory is always complete (one run per due
  collector). Such cycles are reported as `partial`, and the
  bookkeeping commit/persistence no longer runs under the elapsed
  budget so an over-budget cycle still persists its full inventory.
  (R108, #8)
- Disabled or removed targets no longer linger as active. The daemon
  reconciles `targets.enabled` against config on startup and on every
  reload (soft-disable; snapshots retained), and the default export +
  `GET /status` now exclude disabled targets. `--all` still surfaces
  their history for forensics. (R109, #7)
- Exports no longer tear when retention cleanup runs concurrently. An
  export composes the ZIP from several sequential reads of the local
  store; if retention's `DeleteSnapshotsOlderThan` /
  `DeleteQueryRunsOlderThanByClass` committed between those reads, the
  export could end up referencing a row that had just been removed
  (most visibly the `missing result payload for successful run` hard
  error). Exports now take a shared read lock; the destructive
  retention writes take an exclusive write lock. Concurrent exports
  remain non-blocking; concurrent collection commits are not gated
  (additive only — no tear). (R110, #10)
- `GET /status.target_count` now matches the number of enabled targets
  surfaced in the response (was using the unfiltered `GetTargets()`
  count, so disabled targets still bumped it). Restores
  INV-SIGNALS-14 agreement with the default export's active-target
  set. (#16)
- `collector.Reload` now returns an `error` and propagates
  `ReconcileEnabledTargets` failures instead of logging-and-swallowing
  them. The reconcile runs **before** the in-memory target swap, so a
  reconcile failure aborts the reload cleanly without mutating
  in-memory state. `POST /reload` returns 500 on failure; the SIGHUP
  path audit-logs `config_reload_rejected` with
  `reason=reconcile_failed` (matching the load/validate-rejected
  pattern). (#16)
- `pg_stats_array_range_v1` no longer disappears silently when its
  per-collector opt-in (`collect_array_range_histograms`, default
  `false`) is off. The collector now appears in `collector_status.json`
  as `status=skipped, reason=config_disabled` — matching the EA-R001
  status-completeness guarantee already provided for
  `version_unsupported` / `extension_missing` / `config_disabled`. (#18)

### Documentation

- Operator-facing sensitivity docs aligned with R075 (revised v2):
  `appendix-b-configuration-schema.md` example, env-var table, and
  the "High-sensitivity collectors" section reflect the default-on /
  opt-out-redact-or-skip semantics.
  `specifications/sensitivity-profiles.md` step 2 distinguishes the
  redact-path (collectors stay eligible, sensitive columns nulled)
  from the skip-path (collector dropped), and notes the `restricted`
  per-target profile remains stricter than the daemon-wide opt-out
  (drops all `HighSensitivity=true` regardless of
  `SensitiveColumns`). (#18)
- Pre-Beta sweep of operator-facing docs to match R075 (revised v2):
  `README.md` "Off-by-default surfaces" rewritten as
  "Operator-controlled sensitivity"; `docs/postgres-role.md`
  "High-sensitivity collectors" section rewritten (default-on, two
  opt-out branches, skip vs redact); Grafana dashboard panel
  description for `arq_signal_high_sensitivity_collectors_enabled`
  updated; `features/arq-signals/traceability.md` R075/R070 rows
  rewritten; spec entries for the skip-path stats collectors
  (`pg_stats_array_range_v1.md`, `pg_statistic_ext_data_v1.md`)
  realigned with the redact-or-skip model. (#20)
- Final spec cleanup: `pg_stats_extended_v1.md` (+ acceptance) and
  `pg_policies_v1.md` Status/Invariants/Configuration/Mitigations
  sections rewritten for the default-on skip-path classification. No
  stale "opt-in / off-by-default" wording remains in operator-facing
  markdown. (#22)
- Snapshot inspection guide and reference example refreshed to the
  current export shape: `metadata.json` now shows `snapshot_count`,
  `ingest_mode`, `run_scope`, `high_sensitivity_collectors_enabled`,
  and `target_identity` (R086/R094); a `collector_status.json`
  example with `cadence`/`freshness` (R107) is included; the file
  table lists `snapshots.ndjson` and `collector_status.json`
  (INV-SIGNALS-11). (#23)

## [0.9.0] - 2026-05-27

### Added

- Broader read-only catalog coverage: additional collectors capture
  user-defined catalog objects and extended statistics so dependent
  tables and queries are fully represented in a snapshot for downstream
  analysis.
- Optional per-collector view in the export ZIP.
- Extra PG 14+ session counters in `pg_stat_database`; role `oid` in
  `login_roles` for stable role-name resolution; `pg_settings` context
  and value bounds.

Still read-only by design — three-layer enforcement, no write
operations, no telemetry, no AI.

## [0.8.0] - 2026-05-15

### Added

- **`pg_statistic_ext_data_v1` + `_mcv_v1` collectors** (#171):
  sampled-stats sibling of `pg_statistic_ext_v1` (#131). The
  metadata sibling emits "which CREATE STATISTICS objects
  exist"; these collectors emit the byte-encoded values used
  in downstream planner-cost analysis. Two-collector split keeps the MCV blob —
  the only multivariate-stats kind that may contain PII —
  behind the HighSensitivity floor:
  - `pg_statistic_ext_data_v1` (kinds `d` / `f` / `e`) — ships
    ungated; these kinds encode statistical models, not sampled
    values.
  - `pg_statistic_ext_data_mcv_v1` (kind `m`) — HighSensitivity-
    gated, same posture as `pg_stats_extended_v1`'s per-column
    MCV / histogram blob.
  Owner-only refusals on `pg_statistic_ext_data` (post-PG12
  visibility) surface as per-object availability rows
  (`kind_data=NULL`, `available=false`) rather than dropping
  the row or failing the snapshot.

### Fixed

- **Release pipeline: `cosign attest --type spdxjson`** (#180):
  v0.7.0's release used `--type spdx` (SPDX tag-value plaintext
  format) on a JSON SBOM file, causing cosign to embed the JSON
  as a JSON-encoded string in the predicate field of the in-toto
  Statement. The in-toto envelope was structurally valid and
  OIDC-bound (rekor tlog 1550874655 / 1550875004 for v0.7.0),
  but `cosign verify-attestation` rejected it with a proto
  syntax error. Switched both attest steps (GHCR + Docker Hub)
  to `--type spdxjson`. v0.8.0 verifies cleanly with stock
  `cosign verify-attestation --type spdxjson` per the command
  in `docs/release-verification.md`. v0.7.0 still requires the
  manual-decode fallback documented in section 5c.

## [0.7.0] - 2026-05-15

### Added

- **API bearer-token strength validation** (#135): operator-supplied
  `ARQ_SIGNALS_API_TOKEN` / `ARQ_SIGNALS_API_TOKEN_FILE` values are
  now rejected when below the minimum strength bar — 32 characters
  AND >= 8 distinct characters. In `env=prod` the rejection is a
  hard error (startup fails fast); in `env=dev`/`lab` it surfaces
  as a warning. Auto-generated tokens (the default when none is
  configured) are unaffected — `cmd/arq-signals/main.go` produces
  32 random bytes from `crypto/rand`. New exported helper:
  `config.WeakAPITokenReason(string) string` returns the closed
  human-readable rejection reason or `""` for strong tokens.
  Token values never appear in returned errors / warnings
  (closed-output discipline for log + audit pipelines).

- **Helm chart: API token Secret support** (#136): values gain
  `api.tokenSecretName` (was a documented stub before; now wired)
  and a new `api.tokenSecretKey` (default `token`). When set, the
  deployment injects the value as `ARQ_SIGNALS_API_TOKEN` via
  `secretKeyRef` — the token never lands in a ConfigMap or
  rendered manifest beyond the Secret reference name. Production-
  ready alternative to the dev-mode auto-generate path. Token
  rotation is now declarative: rotate the Secret + restart the pod.
  Generation recipe in the values comment.

### Security (DevSecOps baseline — #160 closed)

- **Local security preflight bundle** (#160 first slice): `scripts/
  preflight.sh` gains `secrets` (gitleaks staged + current-commit),
  `vuln` (govulncheck), and `security` subcommands; `all`
  appends `security` after the Go gates. Each gate emits an
  actionable `Install locally with: …` hint when its tool is
  missing and exits 127 so missing-tool skips are distinguishable
  from real findings.

- **Push/PR CI gate** (#161): the `security-scan` job in
  `.github/workflows/ci.yml` now runs
  `scripts/preflight.sh secrets` + `preflight.sh vuln` on every
  push/PR. Local pre-push hook and CI run identical commands so
  the two surfaces can't drift.

- **Nightly evidence workflow** (#162):
  `.github/workflows/nightly-security.yml` runs four
  scheduled-evidence jobs at 07:23 UTC daily — full-history
  Gitleaks, Anchore syft SBOM (SPDX-JSON), Anchore Grype against
  the SBOM, and OpenSSF Scorecard. Artefacts upload to the
  workflow run and (where supported) to the Security tab as
  SARIF.

- **Semgrep + OSV-Scanner gates** (#163): `preflight.sh semgrep`
  runs `p/golang` + `p/security-audit`; `preflight.sh osv` runs
  `osv-scanner --recursive .`. Both fold into `security` and
  the push/PR CI job. Two repo-side fixes the new gates
  surfaced: `go.mod` `go` directive bumped 1.25.0 → 1.25.10
  (OSV-Scanner stdlib-advisory hygiene) and an inline
  `// nosemgrep` carve-out for `math/rand`-as-ULID-entropy in
  `internal/collector/collector.go` (sortable-unique IDs, not
  security tokens — crypto/rand would slow ID generation for
  zero benefit).

- **KubeLinter + Conftest gate** (#164): `preflight.sh kube-lint`
  renders the Helm chart with `helm template
  deploy/helm/arq-signals` and runs kube-linter (CIS-aligned
  defaults) + conftest against the new `policy/security.rego`.
  Rego policy covers defence-in-depth requirements kube-linter
  doesn't enforce today: `automountServiceAccountToken=false`,
  privileged forbidden, allowPrivilegeEscalation forbidden,
  `capabilities.drop` includes `ALL`, runAsNonRoot, hostNetwork
  /hostPID/hostIPC forbidden.

- **Cosign-attested SBOM** (#165): the release pipeline already
  cosign-signed the published image (GHCR + Docker Hub) and
  produced the SBOM in two forms; #165 adds `cosign attest
  --type spdx --predicate sbom.spdx.json` so `cosign
  verify-attestation` succeeds against the same workflow OIDC
  identity. `docs/release-verification.md` gains a new "5c.
  cosign-signed SBOM attestation" section plus the verify
  command in the Quick-verify block.

- **golangci-lint baseline cleaned + CI-enforced** (#173):
  `.golangci.yml` pinned with errcheck carve-outs for idiomatic
  Close/Rollback/Encode patterns; the 50-finding baseline
  (errcheck 42 / staticcheck 7 / unused 1) was burned down so
  `preflight.sh lint` joined the push/PR gate alongside
  secrets/vuln/semgrep/osv/kube-lint.

### Fixed

- **`pg_statistic_ext_v1` stxkind comment** (#176): registration
  comment had `d`/`f`/`m` codes rotated. Corrected per PG's
  `include/statistics/statistics.h` (`d` = ndistinct, `f` =
  dependencies, `m` = MCV). SQL was emitting `stxkind` verbatim;
  only the source comment was wrong.

## [0.6.0] - 2026-05-14

### Added

- **`pgss_capacity_v1` collector** (#132): emits `pg_stat_statements_info.dealloc` plus the current `count(*)` from `pg_stat_statements`, so the analyzer can detect (a) the extension has already evicted tracked statements because `pg_stat_statements.max` was too low (`dealloc > 0`) and (b) near-cap state before eviction starts (`tracked_count / max ≥ 0.9`). Settings (`pg_stat_statements.max`, `.track`, `.track_utility`, `.track_planning`) are already collected by the existing `pg_settings_v1` collector — no amendment there. Gated on PG 14+ and the `pg_stat_statements` extension; graceful degradation when either is missing. Consumed by downstream eviction-pressure and track-top analysis. New spec: `specifications/collectors/pgss_capacity_v1.md`.

## [0.5.0] - 2026-05-13

### Fixed

- **`pg_stat_progress_vacuum_v1` column list** — the PG 17 / 18
  overrides referenced `indrelid`, which is not a column on
  `pg_stat_progress_vacuum` in any PG version. Caught during the
  cross-major smoke test (PG 14 / 15 / 16 / 17 / 18) before
  Beta. The overrides now populate the real PG-17 columns
  (`max_dead_tuple_bytes`, `dead_tuple_bytes`, `num_dead_item_ids`,
  `indexes_total`, `indexes_processed`) and the PG-18 addition
  `delay_time`. Two regression-guard tests added — one pins
  `indrelid` out of the resolved SQL on every supported major,
  the other pins the real column names INTO the PG 17 / 18
  resolved SQL so a missed override can't silently emit NULL
  stubs.

### Added

- **`pg_stat_statements_v1` self-filter + fixed `application_name`**
  (R106) — Signals' own probe queries no longer pollute customer
  workload analysis, and cross-database statistics no longer leak
  into snapshots. Every connection (collector pool, `arqctl
  doctor` probes, `arqctl connect test`) now sets
  `application_name = arq-signals` in its startup parameters,
  sourced from a single Go constant (`collector.AppName`). The
  `pg_stat_statements_v1` SQL scopes rows to the connected
  database (`pg_database.datname = current_database()`) and
  suppresses rows attributable to Signals' own sessions via a
  `NOT EXISTS` correlated subquery against `pg_stat_activity`
  (matched on `userid` / `dbid`). `SELECT s.*` preserves the
  R037 dynamic-column contract; ID, category, retention class,
  and `RequiresExtension` are unchanged. Operator caveat: if a
  non-Signals application sets its own `application_name` to
  `arq-signals`, its rows are also suppressed — flagged as
  misconfiguration in `docs/collectors.md`.
- **`index_bloat_estimate_v1`** collector (R105, closes #117) —
  sibling of `bloat_estimate_v1` for indexes. One row per
  non-system `relkind ∈ {i, I}` index with the canonical
  index-tuple statistical formula:
  `expected ≈ CEIL(reltuples × (Σ key_avg_width + 8 + 4) /
  GREATEST(block_size - 24, 1)) × block_size`. Width sum is
  bounded by `pg_index.indnkeyatts` so INCLUDE columns
  (PG 11+ covering indexes) are skipped, matching the PG-wiki
  convention. Expression-key indexes emit `stats_missing = TRUE`.
  Partitioned-index parents (`relkind = 'I'`) surface with
  `actual_size_bytes = 0`. No extension dependency. Category
  `indexes`, cadence 6h, retention medium, timeout 30s. Pairs
  with R103 / `index_health_summary_v1`: a bloated + unused
  index is the highest-priority drop candidate.
- **`bloat_estimate_v1`** collector (R104, closes #110).
  Statistical table-bloat estimate that runs on every PG —
  including managed services (RDS / Aurora / Cloud SQL / AlloyDB
  / Azure Flex) where `pgstattuple` isn't available. One row per
  non-system `relkind ∈ {r, m, p}` relation carrying actual vs
  expected size, floored `bloat_bytes`, `bloat_ratio` ∈ [0, 1]
  (NULL when stats missing), and the corroborating signals
  `n_live_tup` / `n_dead_tup` / `last_autovacuum`. Formula pinned
  to `current_setting('block_size')` so non-default 4K/16K
  configurations work. No extension dependency. Category
  `tables`, cadence 6h, retention medium, timeout 30s. Index-
  bloat sibling deferred to a follow-up issue.
- **`index_health_summary_v1`** collector (R103, closes #109).
  Centralises the canonical index-audit derivation that every
  analyzer was previously reinventing. One row per non-system
  index with: identity (`schemaname`/`tablename`/`indexname`/
  `index_oid`), size, scan counters, correctness flags
  (`is_unique`/`is_primary`/`is_valid`/`is_ready`), ordered
  `column_set`, and a `health_findings` text-array drawn from
  `{unused, large_unused, invalid, not_ready, redundant,
  duplicate}` plus `duplicate_of` / `redundant_with` pointers.
  Duplicate detection via lower-OID twin on the same table;
  redundant detection via strict-prefix match against a larger
  index on the same table. Category `indexes`, cadence 6h,
  retention medium, timeout 30s. System schemas excluded
  (INV-SIGNALS-12).
- **`pg_stat_progress_*` family** — six new collectors covering
  in-flight PostgreSQL operations (R102, closes #108):
  `pg_stat_progress_vacuum_v1`, `pg_stat_progress_analyze_v1`,
  `pg_stat_progress_create_index_v1`,
  `pg_stat_progress_cluster_v1`,
  `pg_stat_progress_basebackup_v1`,
  `pg_stat_progress_copy_v1`. Category `progress`, cadence 5m,
  retention short, PG 14+ only. Empty rowsets on quiet clusters
  are the success state. Column drift handled per-major via
  `RegisterOverride` for `pg_stat_progress_vacuum` (PG 17
  byte-denominated dead-tuple accounting) and
  `pg_stat_progress_copy` (PG 17 `tuples_skipped`); consumers see
  a stable canonical schema across majors.
- **`pg_stat_replication_slots_v1`** collector (R101, closes #111).
  One row per logical replication slot from
  `pg_stat_replication_slots`: spill counters
  (`spill_txns` / `spill_count` / `spill_bytes`), stream counters
  (`stream_txns` / `stream_count` / `stream_bytes`), and totals
  (`total_txns` / `total_bytes`, `stats_reset`). Surfaces the
  leading indicators of slot saturation, under-sized
  `logical_decoding_work_mem`, and downstream consumer
  back-pressure — complementing the existing
  `replication_slots_risk_v1` (which exposes slot identity and
  retained WAL). Category `replication`, cadence 5m, retention
  short, PG 14+ only; excluded with `reason=version_unsupported`
  via EA-R001 on PG 13 and below. Empty rowset on instances with
  no logical slots is the success state.

## [0.4.0] - 2026-05-12

Feature release adding operator-safety surfaces (circuit breaker
with manual pause/resume, config reload without restart),
classified connection diagnostics, doctor-level pre-flight
extensions, per-target sensitivity profiles, and per-class
retention. Closes the SOC 2 / ISO 27001-aligned review findings
from the post-0.3.2 audit.

No breaking changes. Every new surface is additive on top of the
0.3.x configuration shape. Existing configs continue to work
byte-for-byte.

### Added

#### Operator tooling
- **`arqctl connect test`** (R096): classified connection
  diagnostic. Categorises failures into `ok` / `dns` / `tcp` /
  `tls` / `auth` / `startup` / `role` / `password_resolve` /
  `config`. Supports single-target, multi-target, and ad-hoc
  `--dsn` modes. JSON output via `--json`.
- **`arqctl collect pause` / `resume`** (R097): operator-triggered
  per-target pause and resume. State is in-memory; daemon restart
  resets to closed. Audit-event trail survives restart in journald.

#### Operator-safety
- **Per-target circuit breaker** (R097): auto-disables a target
  after `fail_threshold` consecutive cycle errors (default 3) and
  auto-recovers after `open_cooldown` (default 5m). Manual pause
  takes priority over the auto state. `POST /collect/pause` /
  `/collect/resume` API endpoints. Audit events:
  `circuit_opened` / `_closed` / `_paused` / `_resumed` carry
  actor + reason on manual transitions.
- **Config reload via SIGHUP + `POST /reload`** (R100): re-reads
  the config file, validates, and (on success) swaps the target
  list in place. Pools for removed and connection-modified
  targets are closed so the next cycle re-dials with new params.
  v1 scope is targets only; retention / circuit thresholds /
  poll_interval remain set-at-construction.

#### Pre-flight diagnostics
- **`arqctl doctor` C5 collector_prerequisites** (R095 extended):
  classifies each enabled collector per target as
  `available` / `extension_missing` / `version_unsupported` /
  `config_disabled` via the same `pgqueries.GatedIDsByReason`
  logic the daemon runs at cycle start.
- **`arqctl doctor` C6 snapshot_freshness**: reads the daemon's
  SQLite store and reports per-target snapshot age against
  `2 × poll_interval`. Pre-daemon runs are WARN (informational),
  not FAIL.

#### Configuration
- **Per-target sensitivity profiles** (R098): each target may
  carry a `collectors.profile` of `default` / `restricted` /
  `custom`. `restricted` drops every HighSensitivity collector
  for that target only. `custom` supports `include` / `exclude`
  lists. Profiles NEVER widen eligibility beyond the daemon-wide
  R075 gate (INV-SENS-01).
- **Per-class retention** (R099): `signals.retention` structured
  block with `short_days` / `medium_days` / `long_days`. Honours
  the existing per-collector `RetentionClass` metadata. Flat
  `retention_days` (legacy) and structured retention are
  mutually exclusive (FC-21).

#### Observability
- **`arq_signal_circuit_state{target, state}` gauge** (R097):
  per-target circuit state, one row per (target, state). Active
  row has value 1; alert on `state="open"` or `state="paused"`.
- **`arq_signal_eligible_collectors{target}` gauge**: per-target
  collector-coverage gauge for drift alerting. Updated at the
  top of each cycle.
- **`docs/metrics-consumer-guide.md`**: operator-facing reference
  for every published metric with scrape config, label cardinality
  bounds, and recommended alerting rules. INV-SIGNALS-07
  reaffirmed (no SQL / dbname / hostname / secret material in any
  label).

### Spec rules
- R095 extended with C5 (collector_prerequisites) + C6 (snapshot_freshness)
- R096 `arqctl connect test` classified connection diagnostic
- R097 per-target circuit breaker + operator pause / resume
- R098 per-target sensitivity profiles
- R099 per-class retention
- R100 configuration reload (SIGHUP + POST /reload)
- FC-13..FC-24 covering the new failure conditions

### Fixed (audit / SOC 2 hardening)

Twelve findings from the post-0.4.0 review pass:

- `doctor.CheckRoleSafe` role-check error path now goes through
  `collector.RedactError`, closing the last unredacted operator-
  visible error channel in the doctor surface.
- `config_reload_rejected` audit + HTTP body now redact errors
  via `collector.RedactDSN` and cap at 512 chars to prevent
  config-file content leaking into the audit stream.
- `circuit_paused` / `circuit_resumed` carry the operator
  `actor` + `reason` directly. The supplemental `_request` events
  are gone — one state change = one audit event with full causal
  context.
- `ValidateStrict` rejects negative `signals.circuit.fail_threshold`
  and `signals.circuit.open_cooldown` (silently-rewritten typo
  trap closed).
- Field-by-field reload-immutability documented on the
  `Collector` struct so future reload-scope widenings see the
  invariant before introducing a data race.
- HTTP-level tests for `/collect/pause`, `/collect/resume`,
  `/reload` (bearer-auth enforcement + audit-event emission).
- Empty-fleet pause/resume responses serialise to `[]` not
  `null`.
- Pause-of-unknown-target emits a `circuit_pause_noop` audit event
  before the early return.
- Metrics consumer guide aligned with the actual
  `classifyCollectionFailure` enum (extracted to
  `metrics.CollectionFailureReasons` constant; new
  doc-alignment test guards against future drift).
- `SetCircuitState` writes the new active state first, then zeroes
  others (transient scrape window shows two states active
  rather than zero).
- `conntest.runParallel` honours parent context cancellation on
  the semaphore acquire.
- Cross-major catalog drift CI lint (R081 hardening): any future
  divergence in a collector's output column set across PG
  majors fails the build.

### Internal
- New packages: `internal/circuit`, `internal/conntest`,
  `internal/doctor`.
- `BuildSafeDSN` extracted from `internal/doctor` to
  `internal/collector/secrets.go` (shared by doctor C4 + conntest).
- `RedactError` exported from `internal/collector/secrets.go`.
- `db.GetTargetIdentity` returns value (not pointer) — sibling-
  consistent with `GetTargetName`.
- `db.DeleteQueryRunsOlderThanByClass` for per-class retention.

## [0.3.2] - 2026-04-25

Hardening release addressing the post-0.3.1 review. Thirteen
findings closed across collection safety, export integrity, API
error handling, and supply-chain hygiene. No breaking changes.

This release focuses on correctness, safety, and audit completeness
under failure conditions.

### Fixed
- Unsupported PostgreSQL versions now fail closed: targets running a
  PG major below the supported minimum (currently 14) are rejected
  immediately after discovery and surfaced with a bounded reason
  (`version_unsupported`).
- Skipped collector status completeness: `collector_status.json` now
  reports every gated collector with its precise reason
  (`version_unsupported`, `extension_missing`, `config_disabled`)
  instead of silently omitting them. Unscoped exports also synthesise
  the file from `query_runs` rather than emitting an empty list.
- Skipped/failed runs no longer advance cadence: only `status='success'`
  rows count toward the next-due time, so transient failures and
  gating misconfigurations are retried on the next cycle instead of
  being hidden behind a full cadence window.
- Timeout setup failures now fail collection safely: a `SET LOCAL`
  failure on `statement_timeout`, `lock_timeout`, or
  `idle_in_transaction_session_timeout` aborts the cycle rather than
  warning and continuing without timeout safety.
- Export integrity hardened: a successful `query_run` whose result is
  missing or whose payload fails to decode now fails the export with
  a bounded error instead of silently omitting it.
- `/status` surfaces database read errors with HTTP 500 instead of
  returning zero counts that can mask storage failures.
- `/export` validates `since`/`until` as RFC3339 and rejects inverted
  ranges with HTTP 400 and bounded JSON error bodies.
- `retention_days <= 0` documented as cleanup disabled: warning text,
  schema appendix, and validation behaviour now agree that
  non-positive values disable cleanup.
- Savepoint error handling improved: `SAVEPOINT`,
  `ROLLBACK TO SAVEPOINT`, and `RELEASE SAVEPOINT` failures now abort
  the cycle with explicit errors instead of being discarded.
- `sslmode` validation tightened: values outside the libpq enum
  (`disable`, `allow`, `prefer`, `require`, `verify-ca`,
  `verify-full`) are rejected at startup. Production TLS still treats
  only `verify-ca` and `verify-full` as strong.
- `/collect/now` body size limit added: a 64 KiB cap via
  `http.MaxBytesReader`. Oversize requests return HTTP 413 with an
  `error=body_too_large` audit event.
- Panic recovery now returns JSON: the recovery middleware emits
  `Content-Type: application/json` so clients that branch on the
  response content type no longer break on a 500.
- gitleaks release install now checksum-verified in CI and release
  workflows: the tarball SHA-256 is checked against the upstream
  `gitleaks_<version>_checksums.txt` file before extraction.

### Tests
- 19 new tests in `tests/signals_post_031_test.go` covering
  every fix above, plus an updated `TestCollectNowLargeBody` for the
  413 contract.

### Notes
- No breaking changes.
- No spec changes.
- API responses remain backward compatible; new validations only
  reject previously undefined/invalid input.
- Docker base image digest pinning remains deferred — `golang:1.25-alpine`
  and `alpine:3.21` continue to be tag-pinned. The remaining half of
  L-003 from the review is scheduled for a follow-up that
  updates the Dockerfile, Trivy baseline, and release-verification
  doc together.
- R080 (per-collector export view) is not included in this release.

---

## [0.3.1] - 2026-04-25

### Added
- Target narrowing for POST /collect/now (R082 Phase 1)
- request_id and reason support with end-to-end audit trace (R082 Phase 2)
- Managed mode with dual-token authentication and actor separation (R083)
- Control-plane documentation and audit model documentation

### Fixed
- Audit completeness: no silent request loss (overlap path now emits collect_now_dropped)
- Audit metadata allowlist for curated fields (mode_configured event preserved)
- Warning on empty control-plane token after rotation

### Tests
- Adversarial tests for malformed JSON, large payloads, and concurrent requests
- Race detector coverage for concurrent POST /collect/now

### Notes
- No breaking changes
- No spec changes
- R080 (per-collector export view) not included in this release

---

## [0.3.0] - 2026-04-25

### Added

- High-sensitivity collectors are now explicit opt-in (R075)
- Strict startup configuration validation with fail-fast behavior (R076)
- Atomic collection-cycle persistence (R077)
- Structured audit logging and export metadata for compliance visibility (R078)
- Optional Prometheus `/metrics` endpoint for Arq Signal health (R079)
- Version-aware query catalog with per-major PostgreSQL support (14–18, 19 placeholder) (R081)
- Multi-arch container release (linux/amd64 + linux/arm64) with SBOM, provenance, and cosign signing
- Release verification documentation

### Fixed

- PostgreSQL 18 compatibility issues in `pg_stat_io_v1` and `pg_stat_wal_v1`
- Concurrency issue in ULID generation during multi-target collection
- Connection string construction safety improvements
- Production-readiness fixes from April 2026 code review

---

## [0.2.1] - 2026-03-23

### Security

- Upgrade Go from 1.24 to 1.25 (resolves CVE-2026-25679 HIGH,
  CVE-2026-27142, CVE-2026-27139)
- Upgrade runtime base image from Alpine 3.20 to 3.21
- Add container securityContext: readOnlyRootFilesystem, drop ALL
  capabilities, disallow privilege escalation
- Add pod-level seccompProfile (RuntimeDefault) and runAsGroup
- Add Dockerfile HEALTHCHECK instruction

### Changed

- Helm chart version: 0.2.0 → 0.2.1
- Trivy config findings: 1 HIGH + 3 MEDIUM + 6 LOW → 0 HIGH + 1 MEDIUM (false positive) + 1 LOW (false positive)

---

## [0.2.0] - 2026-03-14

### Added

- **Diagnostic Pack 1** — 9 new collectors: server identity, extension
  inventory, checkpoint/bgwriter health, long-running transactions,
  blocking locks, login role inventory, connection utilization, planner
  statistics staleness, pg_stat_statements reset check
- **Server Survival Pack** — 8 new collectors: replication slot risk,
  replication status/lag, checkpointer stats (PG 17+), vacuum health,
  idle-in-transaction offenders, database sizes, largest relations,
  temp I/O pressure
- Dynamic pg_stat_statements capture (SELECT *) for cross-version
  compatibility across PostgreSQL 14–18
- Savepoint-based query isolation — single query failure no longer
  aborts the entire collection transaction
- STDD specification expanded to 56 requirements
- Smoke-tested against PostgreSQL 14, 15, 16, 17, and 18

### Fixed

- NULL payload on zero-row query results (EncodeNDJSON nil guard)
- pg_stat_bgwriter column compatibility on PG 17+ (uses SELECT *)
- Planner stats staleness query round() type compatibility
- Transaction commit error handling (commit failure now blocks
  downstream persistence)

### Changed

- Total collectors: 12 → 29
- Total tests: 94 → 135
- Total STDD requirements: 26 → 56
- Replication-related collectors return empty results gracefully
  when replication is not configured
- pg_stat_checkpointer collector skipped on PG < 17 via version filter

---

## [0.1.0] - 2026-03-14

### Added

- Initial open-source release of Arq Signals
- PostgreSQL diagnostic signal collector with 12 versioned SQL collectors
- Read-only enforcement at three independent layers (static linter, session-level, per-query transaction)
- Cadence-based scheduling (5m, 15m, 1h, 6h, 24h, 7d)
- Automatic PostgreSQL version and extension detection
- Query filtering by PostgreSQL version and available extensions
- NDJSON result format with automatic gzip compression for payloads exceeding 4KB
- Snapshot export as ZIP archive (`arq-snapshot.v1` format)
- SQLite local storage with WAL mode
- HTTP API with bearer token authentication (health, status, collect, export)
- CLI tool (`arqctl`) for collection and export operations
- Concurrent multi-target collection with configurable worker pool
- Per-query and per-target timeout budgets
- Credential management via file, environment variable, or pgpass (never cached or exported)
- Docker support with non-root runtime (UID 10001, Alpine 3.20)
- BSD-3-Clause license

### Security

- Three-layer read-only enforcement prevents any write operations
- Static SQL linter rejects DDL, DML, and dangerous functions at startup
- Credentials are never stored in SQLite or included in exports
- No outbound network connections except to configured PostgreSQL targets
- API binds to loopback by default
