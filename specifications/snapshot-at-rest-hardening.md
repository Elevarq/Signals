# Snapshot-at-rest hardening (SAR)

## Status

ACTIVE

- **Prefix:** `SAR`
- **Issue:** [#864](https://github.com/Elevarq/Signals/issues/864)
- **Status:** ACTIVE
- **Revision:** SAR-R002 revised 2026-12 by #1036 (epic #1014): the scheduled
  handoff ZIP is now group-read `0640` under the shared-group storage contract
  (`runtime-identity.md`), superseding the world-read `0644` rule from #871.

## Purpose

Signals stores its snapshots in a plaintext SQLite database and emits export
ZIPs over which a consumer has, until now, only a per-entry SHA-256 checksum
to detect corruption — not tamper-evidence or authenticity. The snapshot
store holds moderately-sensitive metadata (schema DDL, catalog statistics,
configuration, and some literal-bearing SQL text from high-sensitivity
collectors) but **no customer rows and no credential values** (targets store
a `secret_ref` pointer, not a secret).

This specification hardens the data at rest without adding SQLCipher or any
cgo dependency, preserving Signals' pure-Go, air-gapped simplicity:

1. **Restrictive file permissions** on the SQLite database and its WAL/SHM
   sidecars and on every export artifact Signals writes, so the moderately
   sensitive metadata is not world- or group-readable even on a shared
   volume.
2. **A signed export manifest** so an export is tamper-evident and its origin
   is authenticatable, using a detached Ed25519 signature over a manifest
   that digests every other ZIP entry (`crypto/ed25519`, stdlib, pure Go).
3. **A documented production requirement** that the Signals data volume be
   encrypted at rest, and that an unencrypted `emptyDir` / local path is
   unsupported for production.

File permissions and the signed manifest are code-and-test scope here; the
encrypted-volume requirement is a documentation deliverable (customer docs
land in `elevarq-docs`; the in-repo operator docs state it too).

## Interfaces

### Inputs

| Input | Type | Constraints |
|---|---|---|
| database path | path | the SQLite db file; sidecars are `<path>-wal` / `<path>-shm`. |
| export signing key | 32-byte Ed25519 seed (hex, 64 chars) | optional; sourced from `SIGNALS_EXPORT_SIGNING_KEY` (a file path) or, absent that, a key persisted beside the database (`<db-dir>/export-signing.key`, mode 0600). Generated on first use if neither exists. |
| export ZIP | the already-defined export entries | the manifest digests every entry except the manifest and its signature. |

### Outputs

| Output | Description |
|---|---|
| db + sidecar files | mode `0600` after `Open`. |
| CLI `-o` export output | mode `0600` (private at-rest). |
| scheduled export temp + final ZIP (handoff artifact) | final ZIP mode `0640` — group-read via the managed POSIX profile’s configurable share group (default GID 2000, `runtime-identity.md` RID-R003), inherited from the setgid exchange directory; consumers join that group (`group_add`), never rely on world-read. The exporter applies an explicit pre-rename descriptor `chmod 0640` so a restrictive umask can never strip the group-read bit. |
| `manifest.json` (ZIP entry) | a JSON object: `manifest_version`, `signals_version`, `generated_at`, `public_key` (hex Ed25519 public key), and `files` — a map of every other ZIP entry name to its lowercase-hex SHA-256 digest. |
| `manifest.json.sig` (ZIP entry) | the detached Ed25519 signature (lowercase hex) over the exact bytes of `manifest.json`. |

## Behaviors

- **B1 (Given** a Signals daemon opens its SQLite store **When** `Open`
  returns **Then** the database file and any `-wal` / `-shm` sidecar it
  created are mode `0600`.)
- **B2 (Given** an export is written to a file **When** the write completes
  **Then** a CLI `-o` output is mode `0600`, a scheduled handoff ZIP is mode
  `0640` (group-read for share-group pickup, group inherited from the setgid
  exchange directory), and no temporary file is left behind.)
- **B3 (Given** any export ZIP **When** it is built **Then** it contains a
  `manifest.json` digesting every other entry and a `manifest.json.sig`
  detached Ed25519 signature over `manifest.json`, and the `public_key` in
  the manifest verifies that signature.)
- **B4 (Given** a signed export **When** a consumer verifies it **Then**
  verification succeeds iff no entry's bytes and no manifest byte have
  changed; any tamper (altered entry, altered manifest, altered signature)
  fails verification.)
- **B5 (Given** `SIGNALS_EXPORT_SIGNING_KEY` points at a readable 32-byte
  seed **When** two exports are produced across process restarts **Then**
  both carry the same `public_key`, so a consumer can pin Signals' identity.)

## Rules

- **SAR-R001** — `db.Open` MUST set the database file and any `-wal`/`-shm`
  sidecar it created to mode `0600`. Applying the mode is best-effort on the
  sidecars (they may not exist yet) but MUST succeed for the main db file or
  `Open` fails loud.
- **SAR-R002** *(REVISED 2026-12, #1036 / epic #1014 — supersedes the #871
  world-read rule)* — The CLI `-o` export output file MUST be created mode
  `0600` from the first byte, even on overwrite. In a directory controlled
  by the caller, stage privately and replace a regular file only after the
  complete response is closed successfully. Refuse symbolic links and special
  files. Never truncate the old inode. On failure preserve the old content,
  clean up staging and report failure. The scheduled exporter's final ZIP is a
  shared-storage HANDOFF artifact in the managed POSIX profile and MUST be **group**-readable, never
  world-readable: mode `0640`, with its group inherited from the setgid
  shared exchange directory (the managed POSIX profile’s configurable share group, default GID
  2000 — `runtime-identity.md` RID-R003/R004). Consumers gain access through
  membership of that share group (`group_add`), never through world-read and
  never through uid matching; the consumer side additionally needs group
  WRITE on the *directory* (2770) because the Analyzer rename-retires
  consumed ZIPs (proven in its inbox runner) — directory write comes from the
  setgid 2770 exchange dir, not from the file mode. Because `os.OpenFile`'s
  create mode is umask-masked, the exporter MUST apply an explicit
  `chmod 0640` on the open temporary file before the atomic rename (umask 022/077
  proof); the temp file is created inside the destination directory
  (temp-file + rename, SE-R012) so setgid group inheritance covers the
  temp→rename path. Rationale for superseding #871's world-read
  justification: the group contract now carries cross-identity pickup, so the
  "world-read eliminates all cross-uid ownership config" argument no longer
  applies; the snapshot still carries no secrets and its authenticity remains
  the signed manifest (SAR-R003/R004), but its moderately-sensitive metadata
  is no longer exposed to every uid on a shared volume.
- **SAR-R003** — Every export ZIP MUST include, as its final two entries, a
  `manifest.json` and a `manifest.json.sig`. `manifest.json.files` maps every
  other entry name to that entry's lowercase-hex SHA-256 digest. The manifest
  does NOT digest itself or its signature.
- **SAR-R004** — `manifest.json.sig` MUST be the detached Ed25519 signature
  over the exact serialized bytes of `manifest.json`, and `manifest.public_key`
  MUST be the hex-encoded Ed25519 public key that verifies it.
- **SAR-R005** — The signing key is resolved in this order: (a) the file at
  `SIGNALS_EXPORT_SIGNING_KEY` if set and readable; (b) `<db-dir>/export-signing.key`
  if it exists; (c) a freshly generated key, persisted to
  `<db-dir>/export-signing.key` at mode `0600`. A persisted/configured key
  gives a stable `public_key` across restarts (SAR-R004 authenticity).
- **SAR-R006** — The signing-key file MUST be created and kept at mode `0600`
  (it is a private key). It MUST NOT advise or require a PostgreSQL superuser
  or any database privilege — it is a filesystem key, unrelated to DB roles.

## Invariants

- **INV-SAR-01** — The export manifest never contains customer rows or
  credential values; it is digests and a public key only.
- **INV-SAR-02** — Verification is self-contained: the `public_key` embedded
  in `manifest.json` is sufficient to verify `manifest.json.sig` and, through
  it, every digested entry — no external key distribution is required for
  tamper-evidence (authenticity additionally requires the consumer to pin the
  expected `public_key`).
- **INV-SAR-03** — Hardening changes only file modes and adds two ZIP entries;
  it never changes which snapshots/runs are packaged or any existing entry's
  bytes.

## Failure conditions

| Trigger | Response |
|---|---|
| chmod of the main db file fails | `Open` returns an error naming the path (fail loud, SAR-R001). |
| signing key file unreadable / malformed when `SIGNALS_EXPORT_SIGNING_KEY` is set | export fails with an error naming the key source (never silently falls back to an ephemeral key, which would break authenticity). |
| manifest/signature cannot be written | `WriteTo` returns the error; the scheduled exporter removes the temp file and promotes nothing (SE-R012/R014). |

## Constraints

- Pure-Go only: `crypto/ed25519`, `crypto/sha256`, `archive/zip` — no cgo, no
  SQLCipher, no external signing tool. Air-gapped operation is preserved.
- The manifest + signature are appended as the LAST entries so the digest map
  covers every preceding entry deterministically.

## NFR overrides

None.

## Acceptance cases

See `snapshot-at-rest-hardening.acceptance.md`.
