# Migration-Evidence Snapshot Emitter

## Status

DRAFT

## Issue

Elevarq/Signals#1085 (emitter increment). Assembles collector output into the
document defined by the [snapshot contract](migration-evidence-snapshot.md);
consumed by Elevarq/Migrator's inventory CLI.

## Purpose

Turn a collected area set into a complete migration-evidence snapshot
document: manifest plus per-area entries with digests. The envelope assembly
is pure Go (no engine driver); the ASE collection command wires the tagged
collector to it.

## Scope

In scope: the envelope builder in `internal/migrationsnapshot`
(`BuildDocument`), and the tagged command `cmd/ase-collect` (build tag
`ase_freetds`) that runs the structural collector and writes the document to
stdout. Out of scope: further areas, scheduling, transport.

## Interfaces

- `migrationsnapshot.Manifest`: schema version (fixed `signals-snapshot.v1`),
  collector version/commit, collected-at, engine + engine version, kind
  (always `migration-evidence`), run mode, consistency point, target
  reference.
- `migrationsnapshot.BuildDocument(m Manifest, areas map[string]AreaDoc)
  ([]byte, error)` where AreaDoc carries status, area schema version, digest,
  item count and canonical payload.
- `cmd/ase-collect -host -port -user -databases a,b -engine-version <v>` with
  the password read ONLY from `SIGNALS_ASE_PASSWORD` — credentials never
  appear in argv. The engine version is operator-declared until a later
  increment collects it; omitting it is refused by the builder (B2).

## Behaviors

### B1 — Complete, deterministic document

Given a manifest and one or more areas, When BuildDocument runs twice, Then
the bytes are identical, every area entry carries status/schema
version/digest/item count/payload, and metadata.kind is
`migration-evidence`.

### B2 — Invalid input refused

Given a manifest missing the engine, or an empty area map, When BuildDocument
runs, Then it returns an error and no document.

### B3 — Kind cannot be overridden

Given a manifest whose kind field is set to anything else, When BuildDocument
runs, Then the emitted kind is still `migration-evidence` (the builder owns
the contract constant).

## Rules

- EMT-R001: the builder emits only contract-valid documents (kind, snapshot
  schema version fixed; every provided area fully entried).
- EMT-R002: deterministic output (map keys sorted by encoding/json; payloads
  are the canonical bytes supplied by the area marshaler).
- EMT-R003: the command takes the password exclusively from the environment.

## Failure conditions

| Trigger | Response |
|---|---|
| Missing engine / engine version | BuildDocument error, no document |
| Empty areas map | BuildDocument error, no document |
| Collector error in cmd | Non-zero exit, reason on stderr, no document on stdout |

## Constraints

Pure-Go builder; the command exists only under the `ase_freetds` tag; no
secrets in argv or in the document.
