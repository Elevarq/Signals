# Onboarding guided flow — DSN add-target, print-grant, target-by-name (OGF)

## Status

ACTIVE

- **Prefix:** `OGF`
- **Issue:** [#870](https://github.com/Elevarq/Signals/issues/870)
- **Status:** ACTIVE

## Purpose

Getting Signals from "I have a database" to "snapshots reaching the analyzer"
was a hand-assembled, multi-step chore: hand-write the monitoring-role SQL per
engine, hand-author a `signals.yaml` target block (easy to get the engine or
port wrong), and map a target name to a numeric id before exporting. This
specification deletes those friction steps for the common case, reusing the
existing guided-connect engine (`SIGNALS-CONNECT-`) rather than reimplementing
connection/verification:

1. **`signalsctl add-target <dsn>`** — a single DSN string is parsed into a
   target: the **engine and default port are inferred** from the DSN, the
   connection is **validated** (and the role checked read-only) via the
   guided-connect path, and a verified, secret-free config block is emitted
   (and optionally appended to a config file). Deletes the hand-authored
   `signals.yaml` + engine/port-guessing steps.
2. **`signalsctl print-grant [--engine postgresql]`** — emits the exact
   least-privilege SQL to create the monitoring role, with **no superuser**,
   so an operator can copy-paste it once. Deletes the per-engine
   remember-the-grant step.
3. **`--target-id` accepts the target NAME** as well as the numeric id on
   `signalsctl export`, so an operator no longer has to run `status` to map
   name -> id first.

Reliable single-snapshot-per-DB auto-delivery to the analyzer inbox — the
fourth friction step in #870 — is delivered by #865 (SE-R017) and is a
dependency, not re-specified here.

## Interfaces

### `add-target <dsn>`

| Input | Type | Constraints |
|---|---|---|
| `<dsn>` | positional string | a PostgreSQL DSN, URL form (`postgres://user@host:port/dbname?sslmode=...`) or keyword form (`host=... port=... dbname=... user=...`). The scheme/keywords identify the engine; a missing port defaults to the engine default (5432 for PostgreSQL). |
| `--name` | string | optional target name for the emitted block; derived from the host when empty. |
| `--write <path>` | string | optional; append the verified block to this config file's `targets:` list (default: print only). |

Output: on a verified connection, a secret-free target config block (same shape
as `connect auto`) and exit 0; on a fixable gap, the exact remediation and exit
1; on a usage error (unparseable DSN, unsupported engine), exit 2.

### `print-grant`

| Input | Type | Constraints |
|---|---|---|
| `--engine` | string | `postgresql` (default and only supported Signals collection engine). An unsupported value is a usage error naming the supported set. |
| `--role` | string | the monitoring role name to create (default `signals`). |

Output: the least-privilege SQL on stdout; exit 0.

### `export --target-id <id-or-name>`

`--target-id` accepts either a positive integer (the numeric id, unchanged) or
a target **name**. A name is resolved to its id against the daemon's `/status`
targets before the export request; an unknown name is a usage error.

## Behaviors

- **B1 (Given** a well-formed PostgreSQL DSN with no port **When** `add-target`
  runs **Then** the engine is PostgreSQL and the port defaults to 5432, the
  connection is validated, and a verified target block is emitted.)
- **B2 (Given** `print-grant` with the default engine **When** it runs **Then**
  it prints `CREATE ROLE <role> ... ; GRANT pg_monitor TO <role>;` and names no
  superuser.)
- **B3 (Given** `export --target-id <name>` where `<name>` is a known target
  **When** the command runs **Then** the name is resolved to its numeric id and
  the export is scoped to that target.)
- **B4 (Given** `export --target-id <name>` where `<name>` is unknown **When**
  the command runs **Then** it fails with a usage error listing the known
  target names, without issuing the export.)

## Rules

- **OGF-R001** — `add-target <dsn>` MUST infer the engine from the DSN and
  default a missing port to the engine default (5432 for PostgreSQL). An
  unparseable DSN or a non-PostgreSQL scheme is a usage error (exit 2) naming
  the supported engine.
- **OGF-R002** — `add-target` MUST validate connectivity and the read-only role
  safety check through the existing guided-connect engine
  (`SIGNALS-CONNECT-`), NOT a reimplemented connection path (reuse, don't
  reinvent). It MUST NOT print any secret (inherits `SIGNALS-CONNECT-INV001`).
- **OGF-R003** — `print-grant` MUST emit the exact least-privilege PostgreSQL
  grant for a dedicated monitoring role and MUST NOT advise or require a
  superuser (`GRANT pg_monitor` only; the safety model forbids superuser).
- **OGF-R004** — `print-grant --engine <x>` for an unsupported engine is a
  usage error (exit 2) naming the supported set; the default engine is
  `postgresql`.
- **OGF-R005** — `export --target-id <v>` accepts `<v>` as a positive integer
  (used verbatim) OR a target name (resolved to its id via `/status`). A
  non-integer that matches no known target name is a usage error that names the
  known targets and does NOT issue the export.
- **OGF-R006** — Name resolution MUST be exact (case-sensitive, matching the
  configured `name`); an integer-looking value is always treated as the id, so
  a target literally named like a number is addressed by its id (documented).

## Invariants

- **INV-OGF-01** — No command here ever prints a credential value (inherits
  `SIGNALS-CONNECT-INV001`).
- **INV-OGF-02** — No command here advises or requires a PostgreSQL superuser;
  the only privilege granted is `pg_monitor` (plus documented optional targeted
  GRANTs).
- **INV-OGF-03** — `add-target` reuses the guided-connect engine for
  detection/resolution/verification; it adds only DSN parsing + engine/port
  inference on top (`SIGNALS-CONNECT-INV003`).

## Failure conditions

| Trigger | Response |
|---|---|
| DSN cannot be parsed | usage error (exit 2), message naming the DSN problem. |
| DSN scheme is a non-PostgreSQL engine | usage error (exit 2) naming the supported engine. |
| `print-grant --engine <unsupported>` | usage error (exit 2) naming supported engines. |
| `--target-id <name>` unknown | usage error listing known target names; no export issued. |
| connection/verification fails in `add-target` | the guided-connect gap outcome + exit 1 (inherited CONNECT-FC00x). |

## Constraints

- PostgreSQL is Signals' only collection engine; `add-target` and `print-grant`
  are PostgreSQL-scoped. Other engines are a documented usage error, not a
  silent wrong default.
- Pure reuse of guided-connect — no second connection/verification
  implementation.

## NFR overrides

None.

## Acceptance cases

See `onboarding-guided-flow.acceptance.md`.
