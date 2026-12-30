# Customer Installation Mechanism (non-root host installer)

## Status

ACTIVE

## Purpose

Define `signals-install.sh`, the host-side installer that turns the customer's
single `config.yaml` (`customer-config-facade.md`, #1015) into a running Signals
deployment, **without the customer ever touching Docker Compose, container paths,
uids, secret mounts, chown, or chmod** (Elevarq/Signals #1014, #1016). It resolves
the native-Linux permission reality (a non-root container uid cannot read a
root/customer-owned `0600` bind mount, nor write a root-owned directory) by
provisioning Signals' *own* files and dedicated storage with the correct
ownership, while never modifying the customer's own files or directories.

The container runtime stays **strictly non-root** — it runs as the
**customer-selected runtime identity** (`runtime-identity.md`, #1036/#1014):
uid/gid default `10001:10001` via the installer knobs `SIGNALS_UID` /
`SIGNALS_GID`, plus the configurable share group (`ELEVARQ_SHARE_GID`,
default 2000) as a supplementary group for shared-storage access. There is no
root entrypoint and no privilege escalation inside the container (permission
model 2a).

## Scope

- The `signals-install.sh` verbs: `up`, `set-credential`, `down`, `status`.
- Secure credential provisioning into Signals-owned, mode-`0600` password files
  owned by the selected runtime identity (default uid 10001), keyed by the
  facade's `credential:` reference (default = target `name`).
- Generation of the internal runtime wiring (Compose project + internal mounts)
  from `config.yaml`, owned by the installer's dedicated install directory.
- Shared-storage (`export_directory`) and CA readability validation performed as
  the actual selected runtime identity (default uid 10001) carrying the share
  group.
- Idempotent, repeatable operation across first install, config change, credential
  rotation, and restart.

Out of scope: the `config.yaml` schema and its parse/translate (that is #1015);
the published image contents; marketplace/registry distribution.

## Optional installer safeguards (#1038)

Provisioning requires an explicit `SIGNALS_IMAGE` or a frozen kit image
digest. A source checkout must never silently select an older release.
On re-entry, reject a changed UID, GID or share group before modifying
storage. An unchanged selection supports both `up` and credential rotation.
The probe and credential writer must create exclusive, unique temporary
files. Probing must leave existing customer content intact. Rotating a
credential must preserve every other reference, including names ending
in `.tmp`. Clean temporary files on failure.

## Locations (documented, deterministic)

- The customer authors and keeps `config.yaml` in the **install directory** (the
  directory containing `signals-install.sh`). All installer verbs are run from
  that directory.
- Signals-managed state lives under a dedicated, installer-owned subtree of the
  install directory (e.g. `./.signals/` for generated Compose + provisioned
  credential files, and a named Docker volume for the internal store). The
  customer never edits anything under it.

## Rules

- **CIM-R001** | `signals-install.sh up` reads `config.yaml`, and for every target
  whose credential is **missing** (defaulted or explicit reference with no
  provisioned credential, and no advanced auth) it **prompts securely** (no echo,
  no shell history, no argv), provisions the credential, then starts the
  deployment. The customer does not run a separate provisioning command per
  database.
- **CIM-R002** | `signals-install.sh set-credential <reference>` provisions or
  **rotates** a single named credential non-interactively-safe (secure prompt),
  independent of `up`, for explicit credential management.
- **CIM-R003** *(REVISED by #1036 / RID-R007)* | A provisioned credential is
  written as a **persisted** password file, mode `0600`, owned by the
  **selected runtime identity** (`SIGNALS_UID:SIGNALS_GID`, default
  `10001:10001`), under the installer-owned subtree, and is mounted to the
  container as that target's `password_file`. Credentials are read ONLY by
  Signals: they are **never** share-group readable (the share group carries
  snapshot exchange, not secrets — a consumer app must never be able to read a
  DB password). Credentials are persisted secrets by this mechanism — they are
  never placed in `config.yaml`, never written to the snapshot store, never
  logged, and never emitted in diagnostics.
- **CIM-R004** | The installer manages ownership and permissions of **only** its
  own generated files and its dedicated storage. It **never** changes the
  ownership or permissions of the customer's `config.yaml`, the customer's CA
  source file(s), or an existing customer-owned `export_directory`.
- **CIM-R005** *(REVISED by #1036 / RID-R006)* | Before starting, the installer
  validates — **as the actual selected runtime identity**, i.e. a probe
  container run `-u ${SIGNALS_UID}:${SIGNALS_GID} --group-add
  ${ELEVARQ_SHARE_GID}` — that each referenced CA file is readable and that
  `export_directory` is writable by the container. Validation uses an actual
  access probe (create/remove a temp entry for the directory), not mode-bit
  inspection, and never a literal uid. On failure it prints an **actionable**
  error naming the path, the selected runtime uid, and the administrative fix
  (preferring the share-group remedy: add the directory to the share group,
  `chgrp <share-gid>` + `chmod 2770`, or add the identity/consumer to the
  group) — it does not silently chown/chmod the customer resource.
- **CIM-R006** | The installer is idempotent. Re-running `up` after no change
  converges to the same running state; after a `config.yaml` edit it applies the
  new configuration; after `set-credential` it uses the rotated credential; across
  a host restart the deployment comes back with the same configuration, internal
  store, and provisioned credentials, with no manual repair.
- **CIM-R007** *(REVISED by #1036 / RID-R007)* | The generated Compose/runtime
  wiring runs the Signals container as the selected non-root runtime identity
  (`user: "${SIGNALS_UID}:${SIGNALS_GID}"`, default `10001:10001`) with the
  share group as a supplementary group (`group_add: ["${ELEVARQ_SHARE_GID}"]`,
  default 2000), no added capabilities, and no root entrypoint. The internal
  store is a Docker-managed volume provisioned for the selected identity under
  the share-group model (RID-R005: image default `10001:2000 2770`; the
  installer's one-shot init re-provisions it for non-default knobs).
  Customer-provided inputs (`config.yaml`, CA) are mounted read-only.
- **CIM-R008** | The installer never parses `config.yaml` in shell. It derives its
  plan — the credential references to provision (credential defaults to the
  database name, CCF-R004), the CA files to validate, and the `export_directory`
  — from the SAME facade loader the daemon uses, via
  `signalsctl print-install-plan` run inside the published image. The plan output
  is machine-consumable and carries no secret value, so installer and daemon can
  never disagree about what a `config.yaml` means. Before emitting either
  output format, apply the daemon's engine port defaults, duration parsing,
  strict validation and production TLS policy to the file. Do not load ambient
  overrides, credentials or CA files. An invalid setting produces a nonzero
  exit, empty stdout and an actionable diagnostic on stderr without scalar
  values. Neither installation nor credential rotation may provision volumes,
  prompt for passwords or change a deployment after a failed plan.
- **CIM-R009** | Plan-time input validation. Because plan strings are consumed by
  generated Compose mount lines and become file names in the credentials volume,
  the plan fails loud — naming the offending target — on any input outside a
  conservative charset: `export_directory` and every `ca_file` must be absolute
  paths matching `[A-Za-z0-9._/-]` (no colons, whitespace, control characters, or
  `..`); every credential reference must match `[A-Za-z0-9._-]+` (no separators,
  no whitespace). A facade-resolved credential file not directly under the
  credential mount is likewise a hard error, never silently skipped. No
  unvalidated customer string ever reaches Compose generation or a volume
  filename, so a crafted value cannot inject a service directive (e.g.
  `user: "0:0"`), corrupt the generated YAML, silently mis-mount, or escape the
  credentials volume.
  Apply this path alphabet to the installer directory too. Reject aliases of
  the root directory as bind sources. Apply the CCF-R007 mount separation
  rule before returning the plan. Overlapping mount targets can replace
  private volumes in Compose. Validate raw names and references before
  path normalization per CCF-R004. A CA must be a readable regular file.
- **CIM-R010** | The customer compose-kit inventory is canonical in ONE
  place: `deploy/standalone/MANIFEST`. A kit bundle contains exactly the
  MANIFEST members plus a generated `CHECKSUMS.txt` carrying a SHA-256 for
  EVERY member (integrity coverage). The MANIFEST lists every
  customer-facing file in `deploy/standalone/`, enforced two-way by the
  test pyramid: a file added to the kit directory without a MANIFEST entry,
  or an entry without a file, fails CI — a customer document can never
  again be silently omitted from a bundle (#1182: v2.0.0-beta.7 shipped
  without DATABASES.md and CONFIGURATION.md because each assembler
  enumerated files ad hoc). `signals-install.sh` is the native-install
  artifact distributed through the release-binaries path, not a compose-kit
  member; it is the single allowlisted exception. Assemblers READ the
  MANIFEST — they never restate the list, for the copy step or for
  `CHECKSUMS.txt`. This repo's pyramid enforces the in-repo assembler
  (installer-e2e); the published `signals-<version>.tar.gz` is assembled
  outside this repo, where the obligation is enforced at the release
  publication gate: the owner's bundle byte-parity verification and the
  independent-operator checklist both compare the shipped tar's member list
  against this MANIFEST (#1182 tracks the cross-repo assembly obligation
  until the website repo carries its own manifest check).

## Invariants

- **INV-CIM-01** *(REVISED by #1036)* | The container runtime process is always
  the selected NON-ROOT runtime identity (default uid 10001); the installer
  never runs the container as root and adds no root entrypoint.
- **INV-CIM-02** | The installer never mutates ownership/permissions of any path it
  did not create (customer `config.yaml`, customer CA sources, pre-existing
  `export_directory`).
- **INV-CIM-03** *(REVISED by #1036)* | A secret value never appears in
  `config.yaml`, in argv, in shell history, in logs, or in diagnostics;
  provisioned credential files are mode `0600`, owned by the selected non-root
  runtime identity (default 10001), and never share-group readable.
- **INV-CIM-04** | Re-running any verb is safe (no destructive surprise); a failed
  validation stops before starting and changes nothing.

## Behaviors

- **Given** a fresh install directory with a `config.yaml` and no provisioned
  credentials, **when** the customer runs `signals-install.sh up`, **then** it
  securely prompts once per target for the missing credential, provisions each as a
  `0600` file owned by the selected runtime identity, validates CA readability +
  `export_directory` writability as that identity (with the share group), and
  starts the deployment reaching Ready.
- **Given** a running deployment, **when** the customer edits `config.yaml` and
  re-runs `up`, **then** the new configuration is applied without touching
  unchanged credentials and without modifying customer-owned paths.
- **Given** a need to rotate one database password, **when** the customer runs
  `set-credential <reference>`, **then** only that credential file is rewritten
  (0600, selected identity) and the next collection uses it.
- **Given** a root-owned `export_directory` the container cannot write, **when**
  `up` validates, **then** it stops before starting and prints the path, the
  selected runtime uid, and the admin fix (share-group remedy) — it does not
  chown the directory.

## Failure conditions

| Trigger | Response |
|---------|----------|
| Referenced CA file unreadable by the selected identity | Stop before start; actionable error naming path + uid + fix; no mutation of the CA source. |
| `export_directory` not writable by the selected identity | Stop before start; actionable error naming path + uid + share-group admin fix; never silently chowned. |
| Credential prompt empty / cancelled | Abort the verb; nothing started; no partial credential written. |
| `config.yaml` invalid (per #1015) | Surface the facade's fail-loud error; nothing started. |
| Docker/Compose unavailable | Clear prerequisite error; nothing started. |

## Constraints

- Shell is POSIX `sh`-compatible and must pass the repo shellcheck gate (no
  `A && B || C`; explicit `if`).
- No capability requiring root inside the container; host-side ownership changes
  are confined to installer-created paths and run with the customer's own host
  privileges.

## Traceability

Acceptance: `specifications/customer-install-mechanism.acceptance.md`, including a
REAL native-Linux Docker Engine run (not macOS) where the customer issues no
chown/chmod, all targets collect, and a different-uid consumer in the share group
reads the exported snapshots. Depends on `customer-config-facade.md` (#1015) for
the `config.yaml` contract, on `runtime-identity.md` (#1036) for the selected
identity + share-group model, and on `data-dir-writable-preflight.md` (DDW/EDW)
for the writability probe semantics. Inherits all cross-cutting decisions from
epic #1014.
