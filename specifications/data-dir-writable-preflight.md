# Data-Directory and Export-Directory Writability Preflight

## Status

ACTIVE

## Purpose

When Signals runs in its shipped non-root posture (uid 10001,
`readOnlyRootFilesystem`) and the `/data` volume is not writable by that
user, startup previously died with a misleading message:

```
signals: open database: enable WAL: unable to open database file
```

The underlying SQLite error is `(14)` = `SQLITE_CANTOPEN`: the database at
`database.path` (`/data/signals.db`) cannot be created because its directory
is not writable. Blaming **WAL** — merely the operation in progress — sends
operators to the wrong place. In the Helm chart `fsGroup: 10001` masks this;
it bites raw `docker run` / ECS deployments with a root-owned or
mis-permissioned bind mount — exactly what customers do
(Elevarq/Signals#473).

This specification defines an **early writability preflight** on the data
directory and a **clearer wrapped open error**, so a non-writable data
directory fails fast at the config-validate phase with the real cause and
the fix.

This is a **behavioral** specification; tests are mandatory (STDD v2).

## Interfaces

### `db.PreflightWritable(path string) error`

| Input | Type | Constraints |
|-------|------|-------------|
| `path` | `string` | the configured `database.path` (SQLite file path) |

| Output | Meaning |
|--------|---------|
| `nil` | `filepath.Dir(path)` exists and is writable by the current uid |
| non-nil error | the directory is missing, not a directory, or not writable |

Called from `cmd/signals` immediately after `config.ValidateStrict` succeeds
and before `db.Open`.

### `db.PreflightExportDirWritable(dest string) error`

Mirrors the data-directory preflight for the **scheduled-export local
destination** (Elevarq/Signals#882). The scheduled exporter writes each
per-database ZIP by creating a temp file in `dest` and renaming it into place
(SE-R012). Over a root-owned bind mount Signals (uid 10001) cannot create that
temp file, so the export otherwise fails LATE — at the first delivery — with
`create temp: ... permission denied` and no startup signal.

| Input | Type | Constraints |
|-------|------|-------------|
| `dest` | `string` | the configured local `export_dest` directory (never an `s3://` URI) |

| Output | Meaning |
|--------|---------|
| `nil` | `dest` exists (self-provisioned if absent) and is writable by the current uid |
| non-nil error | `dest` could not be created or is not writable |

Called from `cmd/signals` at the config-validate phase (alongside the
data-directory preflight) **only when** scheduled export is enabled AND the
destination is a **local directory** (`!ExportDestIsS3()`). It is **never**
called for an `s3://` destination — there is no local directory to provision
or probe, and the AWS credential/permission path is exercised at delivery.

Unlike `PreflightWritable` (which only probes an existing data directory),
`PreflightExportDirWritable` first `mkdir -p`s `dest`: the export destination
is a plain output directory Signals owns, so self-provisioning a missing path
is the expected convenience.

## Behaviors

- **Given** a writable data directory, **when** preflight runs, **then** it
  returns `nil` and startup proceeds.
- **Given** a data directory that does not exist, **when** preflight runs,
  **then** it returns an error naming the missing directory and the fix.
- **Given** a data directory not writable by the current uid, **when**
  preflight runs, **then** it returns an error that says the directory is
  **not writable**, names the **uid**, and does **not** mention WAL.
- **Given** scheduled export enabled with a writable local `export_dest`,
  **when** the export preflight runs, **then** it returns `nil` and startup
  proceeds.
- **Given** scheduled export enabled with a MISSING local `export_dest`,
  **when** the export preflight runs, **then** it creates the directory
  (`mkdir -p`, setgid group-writable `2770` per RID-R004) and returns `nil`.
- **Given** scheduled export enabled with a non-writable local `export_dest`,
  **when** the export preflight runs, **then** it returns an error that says
  the directory is **not writable**, names the **actual runtime uid**, and
  names a concrete remedy (share-group `chgrp` + `chmod 2770` setgid / chown
  to the selected runtime uid / named volume / K8s `fsGroup` — never a
  literal uid, RID-R006).
- **Given** scheduled export enabled with an `s3://` `export_dest`, **when**
  startup runs, **then** the export-directory preflight is **skipped** (no
  local directory is created or probed).

## Rules

- **RULE-DDW-01** — Writability is probed by creating and removing a temp
  file in `filepath.Dir(path)`, not by inspecting mode bits (unreliable under
  mounts / ACLs / root-owned bind mounts).
- **RULE-DDW-02** — The preflight runs at the config-validate phase, before
  the store is opened or the collector starts.
- **RULE-DDW-03** — When the SQLite open path itself still surfaces
  `unable to open database file`, the wrapped error names the path, the uid,
  and the directory as the cause — never "enable WAL" alone.
- **RULE-EDW-01 (#882, revised #1036)** — When scheduled export is enabled and
  the destination is a **local directory**, `cmd/signals` runs
  `PreflightExportDirWritable(export_dest)` at the config-validate phase,
  before the collector/exporter starts. The preflight first `mkdir -p`s the
  destination — a directory it SELF-PROVISIONS is set to setgid
  group-writable `2770` (RID-R004; never `0755`, no world bits; a
  pre-existing operator directory keeps its mode) — then probes writability by
  creating and removing a temp file in it (not by inspecting mode bits).
- **RULE-EDW-02 (#882)** — The export-directory preflight MUST NOT run for an
  `s3://` destination (`ExportDestIsS3()`): there is no local directory to
  provision or probe.
- **RULE-EDW-03 (#882, revised #1036)** — A failing export-directory preflight
  aborts startup with an error naming the ACTUAL runtime uid and a concrete
  remedy, leading with the share-group fix (`chgrp <share-gid>` +
  `chmod 2770` setgid + join the group via `group_add`), alternatively chown
  to the selected runtime uid, a named docker volume, or K8s `fsGroup`
  (RID-R006: never a literal uid).

## Invariants

- The data-directory preflight never creates the database file or the data
  directory; it only probes writability.
- The export-directory preflight self-provisions only the configured
  `export_dest` directory (`mkdir -p`); it writes no export content and leaves
  no probe file behind on success or failure.

## Failure conditions

| Trigger | System response |
|---------|-----------------|
| Data directory missing | actionable error naming the directory + mount/chown fix; startup aborts |
| Data directory not writable by current uid | actionable error naming the uid + mount/chown fix; startup aborts |
| Local `export_dest` not creatable / not writable by current uid | actionable error naming the uid + chown/volume/fsGroup fix; startup aborts |

## Constraints

- No new runtime dependencies; standard library only (`os`, `path/filepath`).
