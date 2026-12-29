# Runtime Identity and Shared-Group Storage (RID)

## Status

ACTIVE

- **Prefix:** `RID`
- **Issue:** [#1036](https://github.com/Elevarq/Signals/issues/1036)
  (epic [#1014](https://github.com/Elevarq/Signals/issues/1014) — the
  owner-approved identity + shared-group storage decision log, 2026-12-15)
- **Status:** ACTIVE

## Purpose

Define how a Signals deployment selects its runtime identity and how shared
storage is granted to that identity — replacing every mechanism that assumed
the literal uid 10001 or world-readable handoff artifacts.

Two principles, approved on epic #1014:

1. **The runtime identity is CUSTOMER-SELECTED.** uid/gid `10001:10001`
   remains the image DEFAULT, never a requirement. Any non-root `uid:gid`
   selected via the standard container `user:` mechanism must be fully
   functional.
2. **Shared-storage access rides on ONE configurable share group** (default
   GID 2000), carried as a supplementary group (`group_add`) — never on uid
   matching, never on world-read/world-write, never on chowning customer
   storage, and never via a root daemon or root entrypoint.

This specification governs the image, the daemon's filesystem behaviour, and
the identity knobs the installer exposes. The handoff artifact mode itself is
SAR-R002 (`snapshot-at-rest-hardening.md`, revised by this change); the
installer verbs are `customer-install-mechanism.md` (CIM), which inherits the
identity model defined here.

## Interfaces

### Inputs

| Input | Type | Constraints |
|---|---|---|
| selected runtime identity | container `user: <uid>:<gid>` | any NON-root uid (uid != 0); default `10001:10001` from the image `USER`. |
| share group | supplementary GID via `group_add` | ONE group carries shared-storage access; default GID 2000 (`ELEVARQ_SHARE_GID` installer knob). Configurable — the default is a convenience, never load-bearing. |
| exchange directory | admin-provisioned path | setgid group-writable `2770`, group = the share group. Provisioned by an administrator / the install-time one-shot init — never by the daemon, never by chowning a customer path. |
| internal store (`/data`) | named volume / mount | usable under ANY selected identity via the same share-group model (RID-R005). |

### Outputs

| Output | Description |
|---|---|
| handoff ZIPs | mode `0640`, group inherited from the setgid exchange dir (SAR-R002). |
| self-provisioned export dir | mode `2770` (setgid, group-writable, no world access). |
| probe/diagnostic errors | name the ACTUAL runtime identity (`os.Getuid()`/`os.Getgid()`) and the share-group remedy — never a literal uid. |

## Rules

- **RID-R001** — The image declares a DEFAULT non-root identity, uid/gid
  `10001:10001` (`USER signals`). The default is a convenience, never
  mandatory: no runtime behaviour, check, error message, or artifact may
  depend on the literal uid 10001. Runtime code derives identity from the
  process (`os.Getuid()` / `os.Getgid()`), never from a constant.
- **RID-R002** — Any customer-selected non-root `uid:gid`, set via the
  standard container `user:` mechanism, MUST be fully functional — collect,
  store under `/data`, scheduled export — with no image modification, no
  chown of customer storage, and no root assistance at runtime.
- **RID-R003** — Shared-storage (exchange-directory) access rides on exactly
  ONE configurable share group (default GID 2000; installer knob
  `ELEVARQ_SHARE_GID`). The exchange directory is setgid group-writable mode
  `2770`, group = the share group. Participants (the Signals runtime identity
  and consumers such as the Analyzer) join via supplementary group membership
  (`group_add`), never by uid matching and never via world-read/world-write.
  Group WRITE on the directory is part of the contract: the Analyzer
  rename-retires consumed ZIPs (proven: its inbox runner renames processed
  files), which requires directory write, not file write.
- **RID-R004** — Artifacts written into the exchange directory are mode
  `0640` with the group inherited from the setgid directory (SAR-R002).
  Writers chmod the open temporary file EXPLICITLY before atomic rename, so a
  restrictive umask (022/077) can never strip the group-read bit; temp files
  are created inside the destination directory so setgid inheritance covers
  the temp→rename path. A directory the exporter must self-provision
  (destination missing at delivery) is created `2770` setgid — never `0755`,
  never world-anything.
- **RID-R005** — *(DECISION — `/data` joins the share-group model; see
  Decision record below)* The internal store directory is group-usable under
  the SAME single share group: the image ships `/data` owned
  `10001:<default share GID 2000>`, mode `2770` (setgid), and the default
  `signals` user is a member of the share group. A fresh named volume copies
  that image ownership, so the default identity works with zero
  configuration; ANY selected identity works by joining the share group
  (`group_add`). When a non-default share GID or identity is selected, the
  SAME one-shot admin init that provisions the exchange directory
  re-provisions the data volume (`chgrp <share-gid>` + `chmod 2770`) — one
  mechanism for both. There is NO root entrypoint and NO runtime self-heal:
  wrong provisioning fails loud at the data-dir writability preflight
  (RULE-DDW-*, `data-dir-writable-preflight.md`).
- **RID-R006** — Every permission/writability check, probe, and diagnostic
  runs AS the actual selected runtime identity and reports THAT identity;
  remediation guidance references the selected identity and the share-group
  fix (`chgrp` + `chmod 2770` setgid / `group_add` / K8s `fsGroup`), never a
  literal uid and never a blanket `chown 10001`.
- **RID-R007** — Installer binding (`customer-install-mechanism.md`): the
  installer exposes `SIGNALS_UID` / `SIGNALS_GID` (default `10001:10001`) and
  `ELEVARQ_SHARE_GID` (default `2000`). These flow into the generated Compose
  `user:` + `group_add:`, into credential-file ownership (CIM-R003), into the
  one-shot volume provisioning, and into the preflight probes (CIM-R005,
  which run `-u <uid>:<gid> --group-add <share-gid>`). Credential files are
  owned by the SELECTED identity, mode `0600`, and are NEVER share-group
  readable — the share group carries snapshot exchange, not secrets.
- **RID-R008** — *(wave 2, #1038)* No-installer path: the kit ships a
  standard Docker Compose deployment (`deploy/standalone/docker-compose.yml`
  + `.env.example`) with the SAME identity model and no installer. The same
  three knobs flow from `.env` into `user:` + `group_add:`; customer inputs
  (`config.yaml`, CA, the per-database credential files) are mounted
  read-only; the exchange mounts at the `config.yaml` `export_directory`
  path (host bind directory and named volume are both supported). Storage
  provisioning is an EXPLICITLY ADMINISTRATIVE one-shot `exchange-init`
  service: profile-gated (never started by a plain `up`), pinned to the SAME
  release image, idempotent and non-destructive (test-before-set — a re-run
  changes nothing already correct and never touches data), converging the
  exchange and `/data` to `<share-gid>` mode `2770` and the credentials to
  the selected identity (dir `0700`, files `0600`). The daemon service never
  runs as root and never overrides the image entrypoint (INV-RID-03).

The project README, examples index and Docker Compose
installation page must point new deployments to the same standalone guide.
Advanced Compose examples keep an explicit digest override for qualification
and default to a verified published image index. Never pair an earlier
single-database template with the kit's multi-target settings.
Advanced preflight requires readable, nonempty regular inputs. Demo startup
and teardown must use a separate project and store even under an inherited
project name. Demo ports are restricted to loopback.

### Provisioning safeguards (#1037, #1038, #1048, #1049)

Both Compose paths disable image copy-up for the initialized data volume.
The base Compose file uses distinct fixed volumes. An explicit bind overlay
mounts only the dedicated existing directory without creating host paths or
passing it to the administrator job. CI must refuse existing fixture resources
before arming teardown. Helm keeps its existing PVC defaults and accepts
positive runAsUser, runAsGroup and fsGroup with runAsNonRoot enabled.
An empty provisioned volume must keep its group and mode on first mount.
The installer uses the selected identity for config and credential probes.
The optional installer checks both global volume owners before provisioning.
New volumes carry the installation directory and runtime IDs. Existing
unlabelled volumes require matching generated installation state.
Init validates IDs as data before mutations. The standalone Compose service
uses the fixed internal exchange path /srv/signals/exchange. A bind source
must be a dedicated absolute host directory. A private named volume cannot
be the exchange source. The operator verifies binds as the selected user. Existing customer bind mounts
retain their UID, GID and mode. Only a dedicated exchange volume is
automatically provisioned. For nested destinations every component created
by Signals must be 2770 even under umask 077. Pre-existing parents retain
their modes. Mode errors abort delivery before publication.

## Invariants

- **INV-RID-01** — Signals never chowns or chmods customer-owned storage
  (reaffirms INV-CIM-02); provisioning of shared or internal storage is an
  explicit admin/install-time action.
- **INV-RID-02** — Nothing Signals creates is ever world-writable (no 777,
  ever), and no handoff artifact is world-readable.
- **INV-RID-03** — The daemon never runs as root; there is no root entrypoint
  and no privileged runtime helper. (Install-time one-shot provisioning
  containers are an administrator action, not the daemon.)
- **INV-RID-04** — Secrets (credential files, the export signing key, the
  SQLite store files) remain mode `0600` owner-only under EVERY selected
  identity — share-group access never extends to secrets (SAR-R001/R006,
  CIM-R003).

## Behaviors

- **Given** the default image identity and a fresh named `/data` volume,
  **when** the container starts with no `user:` override, **then** the store
  opens and collection/export work with zero identity configuration.
- **Given** a custom `user: <uid>:<gid>` plus `group_add: [<share-gid>]`,
  **when** the container starts against a share-group-provisioned `/data`
  and exchange directory, **then** collect/store/export work identically and
  every produced ZIP is `0640` group `<share-gid>`.
- **Given** a consumer process that is a member of the share group (any uid),
  **when** it reads the exchange directory, **then** it can list, read, and
  rename-retire `0640` handoff ZIPs.
- **Given** an exchange or data directory NOT writable by the selected
  identity, **when** the daemon preflights, **then** startup fails loud
  naming the actual uid/gid and the share-group remedy; nothing is chowned
  and nothing self-heals as root.

## Failure conditions

| Trigger | Response |
|---|---|
| `/data` not writable by the selected identity | startup aborts at the DDW preflight with the actual uid/gid + share-group remedy (never a silent chown, never a root fixup). |
| exchange dir not writable by the selected identity | startup aborts at the EDW preflight (or the installer stops pre-start, CIM-R005) with the same identity-aware remedy. |
| container started as uid 0 | the daemon refuses effective uid 0 before loading configuration or opening storage. Only the explicit administrative init runs as root. |

## Constraints

- Standard Docker/OCI mechanisms only: `user:`, `group_add:`, named-volume
  ownership copy, setgid directories. No custom entrypoint logic, no
  capabilities, no init daemons.
- POSIX group semantics are the contract; ACLs MAY additionally be granted by
  an administrator but are never required by Signals.

- **RID-R009** — *(#1039, remote shared storage)* The G5 storage
  qualification exercises the ACTUAL candidate export path (real daemon,
  live target, forced collect, requested-cycle ZIP validation — never a
  bare filesystem write probe) on NFS and SMB/CIFS in three leg classes
  beyond the default-identity export:
  - **Identity:** a CUSTOM selected `uid:gid` (non-default, with the share
    group) is exercised through the backend's identity mapping — NFS squash
    (`anonuid`/`anongid`) and the CIFS forced `uid=`/`gid=` mount mapping —
    while the candidate runs as its image identity (the harness never
    overrides it); the same 0640/share-group/consumer-read assertions as
    the default legs must pass and the delivered artifact must be OWNED by
    the selected identity (the mapping proven end to end).
  - **Denial:** when the backend's mapping/permissions exclude the selected
    runtime identity, the C7 diagnostic reports the denial FOR THAT
    identity (RID-R006) and NO requested-cycle ZIP is published; the
    failure is the documented loud outcome, never a silent skip or a
    false success.
  - **Interruption:** with the storage server stopped mid-operation, no new
    valid `*.zip` for the in-flight/forced request may appear (enforced by
    the exporter's temp-file + atomic-rename contract,
    `internal/export/scheduled.go` — a `*.zip` name exists only after a
    complete write); the daemon survives; after the server returns, a
    SUBSEQUENT forced cycle publishes a valid ZIP passing the full
    default-leg assertions. Harness execution is BOUNDED: interruption
    legs mount NFS/CIFS with soft/timeout options and wrap every probe in
    `timeout`, so NFS hard-mount D-state blocking and CIFS reconnection
    stalls can never hang the gate; outage-window assertions read the
    SERVER-SIDE export root (always reachable) rather than the possibly
    blocked client mount.
  The existing default-identity legs and their assertions are unchanged;
  new legs extend, never replace, the recorded G5 evidence backends.

## Decision record — the `/data` mechanism (RID-R005)

**Chosen:** `/data` joins the share-group model — image default
`10001:2000 2770` (setgid) + the same one-shot admin init as the exchange
directory for non-default identities (option (i) of #1036).

Inventory facts the decision rests on:

1. The installer already uses root ONE-SHOT provisioning containers for its
   own storage (`signals-install.sh provision_credential` runs `-u 0` against
   the credentials volume) — the mechanism exists; no new machinery and no
   root daemon.
2. The data-dir writability preflight (`db.PreflightWritable`) already fails
   loud at the config-validate phase with an actionable, identity-aware error
   — wrong provisioning surfaces at boot, so no silent self-heal is needed
   (self-heal via a root entrypoint is FORBIDDEN).
3. `db.Open` chmods the SQLite db + WAL/SHM sidecars to `0600` (SAR-R001) and
   the signing key is `0600` (SAR-R006) — share-group members can traverse
   `/data` but can never READ store contents or secrets, so group access to
   the directory does not widen data exposure.
4. Docker copies image ownership into a FRESH named volume on first use — the
   `10001:2000 2770` image default makes the zero-config default deployment
   work with no init step at all.

Rejected alternatives:

- **root-group (gid-0) pattern** (`chown 10001:0` + `g=u`): forces customer
  workloads to carry supplementary gid 0, conflates the admin group with data
  access, and creates a SECOND access mechanism beside the share group — the
  contract is ONE group.
- **root entrypoint self-heal**: FORBIDDEN (INV-RID-03); a root entrypoint is
  exactly the posture #1014 rules out.
- **world-read/world-write modes**: violate INV-RID-02 and the revised
  SAR-R002.

## Traceability

Acceptance: `specifications/runtime-identity.acceptance.md`. Unit coverage
landed with #1036 (mode/umask/guidance tests, plus the compose-artifact
contract tests `TestStandaloneCompose*`). The cross-identity end-to-end
matrix — wave 2 of epic #1014 (#1038/#1039) — is executed by
`scripts/release-gates/ci-infra/installer-e2e.sh`: TC-RID-E2E-PlainCompose
(RID-R008, shipped compose without the installer), TC-RID-E2E-CustomIdentity
(custom uid:gid + custom share GID from UNPREPARED storage via the documented
procedure only), TC-RID-E2E-ExistingDir (pre-existing customer storage via
the documented zero-ownership-touch ACL grant; ownership unchanged), and
TC-RID-E2E-PersistenceCustom (container recreation + Docker engine restart
under the custom identity).
Related: `snapshot-at-rest-hardening.md` (SAR-R002 revised),
`customer-install-mechanism.md` (CIM-R003/R005/R007, INV-CIM-01/03),
`data-dir-writable-preflight.md` (probe semantics).
