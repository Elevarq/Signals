# Canonical Collector Inventory — Behavioral Specification

## Status

ACTIVE

Spec version: 2.0
Status: ACTIVE
Issues: [Elevarq/Signals#252](https://github.com/Elevarq/Signals/issues/252)
(v1, PostgreSQL-only), [Elevarq/Signals#912](https://github.com/Elevarq/Signals/issues/912)
(v2, cross-engine authoritative inventory + conformance)

## Purpose

The wire contract for `collector_name` values is the set of engine collector
registries — `internal/pgqueries` (one `Register(QueryDef)` per PostgreSQL /
TimescaleDB collector), `internal/singlestore` (`CatalogFor(engine)` for the
MySQL-wire family: MySQL, MariaDB, SingleStore), and `internal/clickhouse`
(`Catalog()`) — not the `specifications/collectors/*.md` filenames. The two
diverged: family specs (`pg_stat_progress_family_v1.md` covers six registered
IDs, `timescaledb_family_v1.md` covers twelve) and a handful of spec-less IDs
mean a filename walk under-counts and mis-names the registries. Downstream
consumers that need the closed collector-name enum (the Workbench bundled
catalogue generator, the Analyzer's WPS-R008 producer-side gate and its
freshness checks, and the independent release reviewer's G3 verdict) cannot
import these packages cross-module, and had no mechanical view of the registries
at all — which is how the bundled catalogue silently went stale at 64 of 99
names ([Elevarq/Analyzer#1378](https://github.com/Elevarq/Analyzer/issues/1378),
[Elevarq/Workbench#765](https://github.com/Elevarq/Workbench/issues/765)).

This spec defines a canonical, machine-readable **collector inventory**: a
committed JSON artifact generated from every engine registry, kept in sync by a
CI gate, consumable by out-of-module tooling as a plain file at any git ref.

**v2 (cross-engine).** Version 1 covered only PostgreSQL and carried just
`name` + `category`. Version 2 covers **all** engines, adds the `engine`
applicability dimension (the same collector ID may be registered for more than
one engine — e.g. `server_identity_v1` for `postgresql`, `mysql` and
`mariadb` — so each `(engine, id)` is a distinct record), and carries each
collector's intrinsic, code-authoritative metadata: minimum server version,
required extension (+ floor version), sensitivity and the columns redacted on
opt-out, and the privilege / performance-schema degrade capabilities that
determine which skip reasons the collector may legitimately emit.

### Authority boundary — what this inventory does NOT own

This inventory owns the collector **set** and each collector's **intrinsic**
metadata. It deliberately does **not** restate per-leg release decisions —
which collectors are MANDATORY for a given engine/version leg, and which skips
are ALLOWED there. Those live once in the independent reviewer's
`scripts/release-gates/reviewer/g3-expected.json`. Duplicating them here would
create two sources that silently drift, which the Elevarq "no drift between docs
and reality" principle forbids. Consistency between the inventory and
`g3-expected.json` is asserted bidirectionally by the conformance tests (R125)
instead of by copying.

## Interfaces

### Inputs

- The process-global collector registries populated by `init()`-time
  registration in each engine package: each collector's `ID`, `Category`, and
  its intrinsic metadata fields (version/extension gating, sensitivity,
  privilege / perf-schema degrade capability).

### Outputs

- `specifications/collectors/collector-inventory.json`, committed to the
  repository:

```json
{
  "collectors": [
    {
      "category": "timescaledb",
      "engine": "postgresql",
      "min_server_version": 14,
      "name": "timescaledb_chunk_summary_v1",
      "requires_extension": "timescaledb",
      "requires_extension_min_version": "2.14"
    },
    {
      "category": "workload",
      "engine": "mariadb",
      "high_sensitivity": true,
      "name": "mariadb_statement_digests_v1",
      "perf_schema_gated": true,
      "sensitive_columns": ["DIGEST_TEXT"],
      "structural_column": "DIGEST_TEXT"
    }
  ],
  "contract_version": 2
}
```

  Per-entry fields: `engine` and `name` are always present; `category` is
  always present. All other fields are present only when non-zero
  (`omitempty`): `min_server_version` (PostgreSQL major), `requires_extension`,
  `requires_extension_min_version`, `high_sensitivity`, `sensitive_columns`,
  `owner_only_degrade`, `privileged_view_degrade`,
  `column_privilege_degrade_reason` (PostgreSQL privilege boundaries),
  `structural_column`, `elevated_privilege`, `perf_schema_gated` (MySQL-wire).

- A regeneration command: `go run ./cmd/gen-collector-inventory` (writes the
  file in place from the repo root), backed by the single cross-engine
  assembler `internal/collectorinv`.

## Rules

- **R119** — The committed inventory lists exactly the registered collectors of
  every engine: one entry per `(engine, collector-id)` registration, `name` =
  the collector ID, `category` = the collector's category, no additions, no
  omissions.
- **R120** — The encoding is canonical and byte-stable: entries sorted ascending
  by `(engine, name)`, JSON object keys sorted, two-space indentation, exactly
  one trailing newline, no volatile fields (no timestamps, no git refs — the
  enclosing commit already identifies the source). Regenerating from unchanged
  registries is a byte-identical no-op.
- **R121** — CI enforces registries↔inventory sync: a Go test regenerates the
  inventory in memory and fails when the committed file differs, naming the
  drifted `engine:name` records. Registering, renaming, or removing a collector
  in any engine without regenerating the inventory fails CI.
- **R122** — `contract_version` identifies the schema of this file (currently
  `2`). Adding fields or changing the encoding is a deliberate spec amendment
  that bumps it.
- **R123** — Each entry carries its collector's intrinsic, code-authoritative
  metadata exactly as registered: `engine` applicability, `category`,
  `min_server_version`, `requires_extension` (+ `requires_extension_min_version`
  floor), `high_sensitivity` and `sensitive_columns`, and the privilege /
  perf-schema degrade fields. These are the properties that determine
  eligibility and the legitimate skip reasons; they are copied verbatim from the
  registry, never hand-authored in the file.
- **R124** — The inventory is assembled by exactly one component,
  `internal/collectorinv`, which imports every engine registry (no engine
  registry imports it, so there is no cycle). There is no competing or
  engine-partial inventory generator.
- **R125** — The inventory is bidirectionally consistent with the independent
  reviewer's `scripts/release-gates/reviewer/g3-expected.json`: (A, no phantom)
  every collector referenced by any leg (mandatory ∪ allowed-skips ∪
  replication) exists in the inventory under that leg's engine; (B, no orphan)
  every inventory collector for an engine that has at least one leg is referenced
  by some leg of that engine. A TimescaleDB leg's extension is `timescaledb` and
  its TimescaleDB-only mandatory collectors carry
  `requires_extension=timescaledb` in the inventory. The inventory does not copy
  the mandatory/allowed-skip decisions — only consistency is asserted.
- **R126** — A collector ID registered under more than one engine is permitted
  only for IDs on an explicit shared-ID allowlist (currently
  `server_identity_v1`, the engine-agnostic identity row). Any other
  cross-engine ID reuse fails CI, because an ambiguous ID breaks per-engine
  downstream tooling.

## Invariants

- **INV-CINV-01** — Inventory `(engine, name)` records and the union of the
  engine registries are set-equal and equally sized at every commit that passes
  CI.
- **INV-CINV-02** — The artifact is generated offline: no database access, no
  network, no environment dependence.
- **INV-CINV-03** — The inventory is a derived view of the registries, never a
  source of truth for collector behaviour: if the inventory and a registry
  disagree, the registry is authoritative and the inventory is regenerated.

## Failure conditions

| Trigger | Response |
|---|---|
| A registry changed, inventory not regenerated | R121 sync test fails, listing the drifted `engine:name` records |
| Committed inventory malformed / hand-edited into non-canonical bytes | R121 sync test fails on byte comparison |
| An entry's metadata does not match the registry | R123 test fails for that `engine:name` |
| A leg in `g3-expected.json` names a collector no engine registers | R125 direction-A failure, naming the phantom collector + leg |
| A newly registered collector no leg accounts for | R125 direction-B failure, naming the orphan collectors per engine |
| A collector ID reused across engines without an allowlist entry | R126 test fails, naming the ID + engines |
| Generator run outside a repo checkout (output path missing) | Command exits non-zero with the attempted path |

## Non-functional requirements

- **Determinism** — byte-identical output for unchanged registries (R120); safe
  under `SOURCE_DATE_EPOCH`-style reproducible builds because no timestamp exists
  to vary.
- **Compatibility** — consumers parse a stable shape gated by `contract_version`
  (R122); the file is fetchable as a raw blob at any ref without building
  Signals. The v1→v2 schema change (added `engine` dimension and intrinsic
  metadata; expanded from PostgreSQL-only to all engines) is signalled by the
  `contract_version` bump to `2`; consumers pinned to v1 must update.
