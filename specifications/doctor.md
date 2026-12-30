# `signalsctl doctor` — Pre-flight Verification

## Status

ACTIVE

## Purpose

A read-only CLI subcommand that runs operator-facing pre-flight
verification on an signals deployment, before the daemon is started
or after a config change. Surfaces problems with exit code 0 (all OK) or
non-zero (one or more checks failed), so the command is shell-friendly
for CI gates and operator runbooks.

Promotes the manually-encoded "before editing signals" feedback
rule into engineering work (issue #43, parent #39).

## Scope

`signalsctl doctor` runs the following checks against the loaded config and
the targets it declares. Each check is independent — one check failing
does not short-circuit the others; all checks run and the union of
findings is reported.

| ID | Name | Description |
|----|------|-------------|
| C1 | config_valid | Config file resolved (explicit `--config`/`SIGNALS_CONFIG`, else the daemon's CCF-R001 discovery: `config.yaml` then `signals.yaml` in `/etc/signals` then `.`), present, parseable, and `ValidateStrict` returns no error. |
| C2 | store_writable | The configured SQLite store directory exists and is writable by the running user. |
| C3 | target_reachable | For each enabled target, the configured `host:port` accepts a TCP connection within 3 seconds. |
| C4 | role_safe | For each reachable target, `collector.ValidateRoleSafety` confirms the role does not hold superuser / replication / bypassrls (R013, R018–R020). |
| C5 | collector_prerequisites | For each reachable target, classifies every enabled collector as `available` / `extension_missing` / `version_unsupported` / `config_disabled`. Uses the same `pgqueries.GatedIDsByReason` logic the daemon runs at cycle start (EA-R001), surfaced earlier so operators see the gating before deployment. Depends on C3 + C4. On non-PostgreSQL engines report the PostgreSQL-only scope of C5 even if C4 was skipped. |
| C6 | snapshot_freshness | For each enabled target, reads the daemon's local SQLite store and reports staleness against the configured `poll_interval`. OK when freshness < 2× interval; WARN when ≥ 2× interval; FAIL when the target is enabled but has zero completed snapshots and the daemon has been running long enough that one cycle should have completed. Does NOT depend on C1..C4. |
| C7 | export_dest_writable | Daemon-level (not per-target). Diagnoses the scheduled-export destination under the daemon's ACTUAL runtime identity: reports the effective `uid`/`gid` and a best-effort mount hint, then exercises the full handoff lifecycle (traverse, create, write, rename, remove). OK when it succeeds; WARN when no local `export_dest` is configured (pull-only) or it is an `s3://` URI; FAIL with a backend-specific remedy (share group chgrp+chmod 2770 first — RID-R006 — then local chown, NFS uid-mapping/anonuid+anongid, SMB uid=/gid=<share-gid>/file_mode=0640 mount options, ACLs via setfacl, or K8s fsGroup; never 0777) when not writable. Only a self-provisioned directory is chmod'd setgid group-writable `2770` (RID-R004, #1036); a pre-existing operator directory is never widened. Writes a fixed non-secret probe and removes it (INV-DOC-02/03). Does NOT depend on C1..C6. |

All checks are read-only. The command opens connections but performs no
writes; the only persistence is the doctor's own report (to stdout).

## Inputs

| Flag / arg | Type | Default | Description |
|------------|------|---------|-------------|
| `--config` | path | discovered (CCF-R001) | Config file location. When omitted (and `SIGNALS_CONFIG` is unset) the doctor resolves the file exactly as the daemon does: `/etc/signals/config.yaml`, `./config.yaml`, then the advanced `/etc/signals/signals.yaml`, `./signals.yaml`. A bare `signalsctl doctor` therefore works against a standard installation with no path argument (#1178). |
| `--json` | bool | `false` | Emit a single JSON object instead of human-readable text. |
| `--check` | string (repeatable) | empty (all checks) | Run only the named checks (e.g. `--check=C1,C3`). Unknown names → exit 2 with diagnostic. |

## Outputs

### Text mode (default)

One line per check, with `OK` / `WARN` / `FAIL` status, the check ID
and name, and a short detail. Failures may add a hint line. Final line
summarises pass/fail counts.

Example:

```
OK   C1 config_valid              loaded /etc/signals/config.yaml
OK   C2 store_writable            /var/lib/signals
FAIL C3 target_reachable prod-db  dial tcp 10.0.0.7:5432: connect: connection refused
OK   C3 target_reachable staging  reached staging.example.com:5432 in 14ms
WARN C4 role_safe       prod-db   skipped (target_reachable failed)
OK   C4 role_safe       staging   role signals_ro has no unsafe attributes

Summary: 3 OK, 1 WARN, 1 FAIL
```

### JSON mode (`--json`)

```json
{
  "schema_version": "1",
  "generated_at": "<RFC3339 timestamp>",
  "checks": [
    {
      "id": "C1",
      "name": "config_valid",
      "target": "",
      "status": "ok" | "warn" | "fail",
      "detail": "<string>",
      "duration_ms": <integer>
    }
  ],
  "summary": {
    "ok": <integer>,
    "warn": <integer>,
    "fail": <integer>
  }
}
```

### Exit codes

| Code | Meaning |
|------|---------|
| 0 | All checks passed (no FAIL, no WARN). |
| 1 | One or more checks emitted FAIL. |
| 2 | Usage error (argument parsing only — e.g. an unknown `--check` name). An undiscoverable or invalid config is NOT a usage error: it is `C1=FAIL`, exit 1 (FC-DOC-09). |

WARN does not by itself trigger non-zero exit; only FAIL does. A WARN
exists for situations where a downstream check is unrunnable but the
upstream cause is already reported as FAIL — surfacing the dependency
without double-counting.

## Invariants

- **INV-DOC-01**: No writes to PostgreSQL targets. Doctor opens a
  read-only transaction for any target query.
- **INV-DOC-02**: No writes to the SQLite store. The `store_writable`
  check creates and immediately deletes a probe file; no doctor output
  persists to the store.
- **INV-DOC-03**: Credentials never appear in any output (text or JSON),
  including in error messages.
- **INV-DOC-04**: All checks run independently. A failure in one check
  does not skip others — except where a downstream check has an
  upstream dependency (`role_safe` depends on `target_reachable`), in
  which case the downstream emits WARN, not FAIL.

## Failure Conditions

- **FC-DOC-01**: Config file does not exist or cannot be parsed →
  `C1=FAIL`, exit 1. Subsequent target-scoped checks (C2, C3, C4)
  emit WARN with detail "skipped (config_valid failed)".
- **FC-DOC-02**: Store directory does not exist or is not writable →
  `C2=FAIL`. Other checks continue.
- **FC-DOC-03**: TCP dial times out (3s) or refuses → `C3=FAIL` for
  that target. Other targets continue. `role_safe` for the same
  target emits WARN.
- **FC-DOC-04**: Role validation returns an unsafe-role finding →
  `C4=FAIL` for that target. Other targets continue.
- **FC-DOC-05**: `--check` names an unknown check ID → exit 2 with a
  diagnostic listing the supported IDs.
- **FC-DOC-06**: C5 cannot open a connection to the target (any
  pgxpool failure that would surface as C4 FAIL) → C5 emits WARN with
  detail "skipped (target_reachable / role_safe failed)". C5 does
  NOT FAIL on connection problems — C3 / C4 already do.
- **FC-DOC-07**: C6 cannot open the daemon's SQLite store
  (e.g. doctor running before the daemon has ever booted) → C6
  emits WARN with detail "store unreadable: <cause>". This is
  informational, not a FAIL — pre-daemon doctor runs are a valid
  use case.
- **FC-DOC-09**: No configuration file is discoverable (no explicit path,
  no `SIGNALS_CONFIG`, and none of the CCF-R001 locations exist) →
  `C1=FAIL` with a detail naming every searched location and the remedy
  (`--config <path>` or `SIGNALS_CONFIG`). Never a silent fall-through to
  built-in defaults: a doctor run that validates nothing must say so.
- **FC-DOC-10**: Discovery is ambiguous (`config.yaml` and `signals.yaml`
  in the same directory, CCF-R001) → `C1=FAIL` carrying the loader's own
  ambiguity message ("keep exactly one, or select with --config").
- **FC-DOC-08**: A configured local `export_dest` cannot be traversed,
  created, written, renamed, or cleaned up under the runtime identity →
  `C7=FAIL` with a backend-specific remedy (chown/group, NFS uid-mapping, SMB mount options, ACLs, or K8s `fsGroup`; never 0777). An
  unconfigured or `s3://` destination is WARN, not FAIL.

## Configuration

The doctor command consumes the same config file as the daemon and
locates it with the daemon's CCF-R001 discovery. signalsctl resolution
order: an explicit `--config` wins, then the signalsctl-level
`SIGNALS_CONFIG` environment variable (the daemon itself reads only its
`--config` flag), then the shared discovery
(`/etc/signals/config.yaml`, `./config.yaml`, `/etc/signals/signals.yaml`,
`./signals.yaml`). The resolved path is reported in C1's detail. It
does not introduce a new config surface. The doctor honors:

- `database.path` (for C2)
- `signals.targets` (for C3, C4)
- TLS / sslmode / secret resolution (for C4, mirrors the daemon's
  connection path)

## Sensitivity

Low. Doctor reads the config and probes connectivity; it does not
read user data, schema, or query results. Credentials are resolved
in memory and never appear in output.

## Out of scope

- Workspace-policy / canonical-sibling checks (the original "before
  editing signals" feedback rule). Those are developer-workflow
  concerns better served by a `make preflight` target or a separate
  `scripts/dev-doctor.sh`. Doctor v1 targets operator pre-flight.
- Extension-presence checks beyond what `ValidateRoleSafety` covers.
  The gated-collector framework (EA-R001) already reports
  `extension_missing` after the daemon runs a cycle; doctor's job is
  to confirm reachability + role safety, not to enumerate the future
  collector_status.json.
- Auto-remediation. Doctor reports; the operator fixes.

## Analyzer requirements unblocked

None directly. Doctor is an operator tool, not an analyzer input.
Indirectly, doctor improves the share of healthy daemons in
production, raising the fraction of analyzer-bound exports that
arrive with full collector_status coverage.
