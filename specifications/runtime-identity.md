# Runtime Identity and Shared-Group Storage (RID)

## Status

ACTIVE

- **Prefix:** `RID`
- **Issue:** [#1036](https://github.com/Elevarq/Signals/issues/1036)
  (epic [#1014](https://github.com/Elevarq/Signals/issues/1014) — the
  owner-approved identity + shared-group storage decision log, 2026-12-15)
- **Status:** ACTIVE

## Purpose

Standard installation supplies the identity automatically. Customers specify
connections and a destination without computing IDs or changing permissions.
Only infrastructure administrators may need overrides. The POSIX managed
volume profile uses a supplementary group. A private integrated deployment
can use a private exchange between compatible service accounts. Existing
storage uses its own authorization policy. Verify effective access.

## Interfaces

### Inputs

| Input | Type | Constraints |
|---|---|---|
| selected runtime identity | container `user: <uid>:<gid>` | any NON-root uid (uid != 0); image `signals` (1001:1001), standalone Compose and Helm default 10001:10001. |
| share group | supplementary GID via `group_add` | ONE group carries shared-storage access; default GID 2000 (`ELEVARQ_SHARE_GID` installer knob). Configurable — the default is a convenience, never load-bearing. |
| exchange directory | admin-provisioned path | Managed POSIX exchange uses `2770` and the share group. Existing grants must permit the documented operations. Provisioned by an administrator / the install-time one-shot init — never by the daemon, never by chowning a customer path. |
| internal store (`/data`) | named volume / mount | usable under ANY selected identity with appropriate initialization (RID-R005). |

### Outputs

| Output | Description |
|---|---|
| handoff ZIPs | mode `0640`, group inherited from the setgid exchange dir (SAR-R002). |
| self-provisioned export dir | mode `2770` (setgid, group-writable, no world access). |
| probe/diagnostic errors | name the ACTUAL runtime identity (`os.Getuid()`/`os.Getgid()`) and safe access guidance — never a literal uid. |

## Rules

- **RID-R001** — The image declares a DEFAULT non-root identity, uid/gid
  `1001:1001` (`USER signals`). The default is a convenience, never
  mandatory: no runtime behaviour, check, error message, or artifact may
  depend on the literal uid 10001. Runtime code derives identity from the
  process (`os.Getuid()` / `os.Getgid()`), never from a constant.
- **RID-R002** — Given accessible inputs and initialized private storage, any infrastructure-selected non-root `uid:gid`, set via the
  standard container `user:` mechanism, MUST be fully functional — collect,
  store under `/data`, scheduled export — with no image modification, no
  chown of customer storage, and no root assistance at runtime.
- **RID-R003** — Managed standalone POSIX exchange uses exactly
  ONE configurable share group (default GID 2000; installer knob
  `ELEVARQ_SHARE_GID`). The exchange directory is setgid group-writable mode
  `2770`, group = the share group. In this profile participants (the Signals runtime identity
  and consumers such as the Analyzer) join via supplementary group membership
  (`group_add`), never by uid matching and never via world-read/world-write.
  Group WRITE on the directory is part of the contract: the Analyzer
  rename-retires consumed ZIPs (proven: its inbox runner renames processed
  files), which requires directory write, not file write.
- **RID-R004** — Artifacts written into the exchange directory are mode
  `0640` with the group inherited from the setgid directory (SAR-R002).
  After applying protection, the exporter, Doctor and preflight check the
  open descriptor. Reject broader permissions than 0640, including mounts
  that acknowledge but ignore the requested protection. A more restrictive
  client presentation does not establish server or recipient access.
  Writers chmod the open temporary file EXPLICITLY before atomic rename, so a
  restrictive umask (022/077) can never strip the group-read bit; temp files
  are created inside the destination directory so setgid inheritance covers
  the temp→rename path. A directory the exporter must self-provision
  (destination missing at delivery) is created `2770` setgid — never `0755`,
  never world-anything.
- **RID-R005** — Fresh image-populated private data is owned by the non-root
  image account, mode 0700. Standalone uses explicit one-shot initialization
  and disables copy-up for initialized data. Private storage is never mounted
  into the consumer. Preserve the installed identity for existing private data.
- **RID-R006** — Probe using the real process identity. Explain the operation,
  path and safe recovery in ordinary language. Keep actual IDs as diagnostic
  detail only. Never prescribe changing ownership or broadening permissions.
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
  optional overrides flow into `user:` and `group_add:`. The one-shot
  reads config and CA inputs read-only and stages private copies so restrictive
  host defaults work. Re-run it on edits. The daemon mounts staged inputs
  and per-database credential files read-only; the exchange mounts at the `config.yaml` `export_directory`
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
  naming the actual uid/gid and safe access guidance; nothing is chowned
  and nothing self-heals as root.

## Failure conditions

| Trigger | Response |
|---|---|
| `/data` not writable by the selected identity | startup aborts at the DDW preflight with the actual identity and access guidance (never a silent chown, never a root fixup). |
| exchange dir not writable by the selected identity | startup aborts at the EDW preflight (or the installer stops pre-start, CIM-R005) with the same identity-aware remedy. |
| container started as uid 0 | the daemon refuses effective uid 0 before loading configuration or opening storage. Only the explicit administrative init runs as root. |

## Constraints

- Standard Docker/OCI mechanisms only: `user:`, `group_add:`, named-volume
  ownership copy, setgid directories. No custom entrypoint logic, no
  capabilities, no init daemons.
- Managed POSIX volumes use group permissions. On existing shares the
  infrastructure may grant access through groups, ACLs or a mapped account.

- **RID-R009** — Require actual candidate delivery to genuine NFS and SMB
  mounts. Use a current forced request and prove the exact archive, signature,
  server receipt, intended reader access and unrelated-account denial.
  Exercise identity translation separately from process overrides. Preserve
  0640 and inherited group on POSIX and the configured CIFS presentation.
  Assert server ownership where promised by policy. A displayed client ID
  cannot establish authentication or server rights. Preserve existing policy.
  Test boot denial separately from revocation during operation. Interrupt a
  real transfer, prove server unavailability, and require recovery on the
  original mount. Apply independent time limits and fail on missing evidence.
  The candidate runs non-root without elevated capabilities. See TC-RID-G5-Remote.

## Traceability

Acceptance: `specifications/runtime-identity.acceptance.md`. Unit coverage
landed with #1036 (mode/umask/guidance tests, plus the compose-artifact
contract tests `TestStandaloneCompose*`). The cross-identity end-to-end
matrix — wave 2 of epic #1014 (#1038/#1039) — is executed by
`scripts/release-gates/ci-infra/installer-e2e.sh`: TC-RID-E2E-PlainCompose
(RID-R008, shipped compose without the installer), TC-RID-E2E-CustomIdentity
(optional process and share overrides with prepared infrastructure), TC-RID-E2E-ExistingDir (pre-existing customer storage via
an administrator-controlled ACL grant; ownership unchanged), and
TC-RID-E2E-PersistenceCustom (container recreation + Docker engine restart
under the custom identity).
Related: `snapshot-at-rest-hardening.md` (SAR-R002 revised),
`customer-install-mechanism.md` (CIM-R003/R005/R007, INV-CIM-01/03),
`data-dir-writable-preflight.md` (probe semantics).
