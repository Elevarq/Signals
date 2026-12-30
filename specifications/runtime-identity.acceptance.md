# Acceptance — Runtime identity and shared-group storage (#1036, epic #1014)

Spec: `runtime-identity.md`. Wave 1 (#1036) covers the unit-testable surface:
handoff mode/umask behaviour (`internal/export/scheduled_perms_test.go`),
self-provisioned directory mode (`internal/db/export_preflight_test.go`), and
identity-aware guidance (`internal/db/preflight_guidance_test.go`). Wave 2
(#1038/#1039, epic #1014) adds the cross-identity END-TO-END matrix on a
native-Linux engine — the TC-RID-E2E-* legs of
`scripts/release-gates/ci-infra/installer-e2e.sh` (CI job `installer-e2e`) —
and the shipped no-installer compose artifact with its contract tests.

```yaml
- id: AC-RID-01            # normal — custom uid:gid collects and exports
  ref: [RID-R002, RID-R007]
  given: a deployment started with a custom non-root `user: <uid>:<gid>` and `group_add: [<share-gid>]`
  when: a collection cycle and a scheduled export run
  then: collection succeeds, /data is written, and the handoff ZIP lands in the exchange dir
  test: installer-e2e.sh TC-RID-E2E-CustomIdentity (uid 4242:4250, share GID 7700, anchored clean collections + delivered ZIPs)

- id: AC-RID-02            # normal — exchange access via supplementary group only
  ref: [RID-R003, RID-R004]
  given: an exchange directory setgid 2770 owned by the share group, and a Signals identity whose ONLY route to it is supplementary membership of that group
  when: the scheduled exporter delivers
  then: the ZIP is written, group = the share group, mode 0640
  test: installer-e2e.sh TC-RID-E2E-CustomIdentity (exchange owner != the runtime identity; ZIP asserted exactly 0640 group 7700)

- id: AC-RID-03            # normal — consumer in the share group reads the 0640 snapshot
  ref: [RID-R003, SAR-R002]
  given: a consumer process at a DIFFERENT uid that is a member of the share group
  when: it opens the 0640 handoff ZIP from the exchange directory
  then: the read succeeds via group membership (and rename-retire works via the 2770 directory)
  test: installer-e2e.sh TC-CIM-07 + TC-RID-E2E-CustomIdentity (consumer uid 12345 reads, unzips AND rename-retires via group_add only; unit mode contract is TestScheduledExport_FinalFileIs0640)

- id: AC-RID-04            # normal — /data usable under a custom identity
  ref: [RID-R005, RID-R002]
  given: a /data volume provisioned per RID-R005 (share group, 2770) and a custom non-root identity in the share group
  when: the daemon opens its store
  then: the DDW preflight passes and the store opens; db + sidecars remain 0600
  test: installer-e2e.sh TC-RID-E2E-CustomIdentity (/data asserted 2770 group 7700; collections + persistence legs prove the store works)

- id: AC-RID-05            # boundary — hostile umask cannot weaken the exchange contract
  ref: [RID-R004]
  given: a restrictive umask (0077) and a missing export destination
  when: the exporter self-provisions and delivers
  then: the directory is 2770 setgid and the ZIP is 0640 regardless of umask
  test: TestScheduledExport_DirAndFileSurviveRestrictiveUmask

- id: AC-RID-06            # boundary — self-provisioned export dir is never world-accessible
  ref: [RID-R004]
  given: a missing export destination at the config-validate phase
  when: the EDW preflight self-provisions it
  then: the directory is created setgid group-writable 2770 (no world bits)
  test: TestPreflightExportDirWritable_SelfProvisionsMissingDir

- id: AC-RID-07            # invalid — guidance names the ACTUAL identity, never a literal uid
  ref: [RID-R001, RID-R006]
  given: a data or export directory not writable by the current process identity
  when: the preflight fails
  then: the error names the actual runtime uid and safe access guidance, and no Signals runtime error text hardcodes uid 10001
  test: TestPreflightGuidance_NamesRuntimeIdentityAndShareGroup

- id: AC-RID-08            # failure — wrong provisioning fails loud, no root self-heal
  ref: [RID-R005, INV-RID-03]
  given: a /data or exchange directory the selected identity cannot write
  when: the daemon starts
  then: startup aborts at the preflight with the remedy; nothing is chowned and no root process runs
  test: TestPreflightExportDirWritable_NotWritable

- id: AC-RID-09            # normal — the shipped no-installer compose path works end to end
  ref: [RID-R008, RID-R002, RID-R003]
  given: the shipped deploy/standalone/docker-compose.yml + .env, an UNPREPARED exchange directory, and ONLY the documented customer commands (credential one-shots + the `--profile init` exchange-init one-shot)
  when: the admin runs the documented init one-shot and `docker compose up -d signals`
  then: init reports EXCHANGE-READY and is idempotent/non-destructive on re-run; the daemon runs non-root with the share group; all targets collect; the ZIP is 0640 group <share-gid>; a cross-uid consumer reads via group membership
  test: TestStandaloneComposePinsNonRootIdentity, TestStandaloneComposeInitIsProfileGatedOneShot, TestStandaloneComposeMountsAndPorts (artifact contract) + installer-e2e.sh TC-RID-E2E-PlainCompose (live)

- id: AC-RID-10            # normal — existing customer storage granted with ownership untouched
  ref: [RID-R003, INV-RID-01]
  given: a pre-existing customer directory owned by a different service account (no world access) and the documented zero-ownership-touch ACL grant (setfacl -m/-dm g:<share-gid>:rwx)
  when: Signals delivers scheduled exports there and a consumer in the share group reads them
  then: collection, export, and the consumer read all succeed and the directory's owner uid:gid is byte-identical before and after
  test: installer-e2e.sh TC-RID-E2E-ExistingDir

- id: AC-RID-11            # normal — persistence across recreation and engine restart under a custom identity
  ref: [RID-R002, RID-R005]
  given: a running custom-identity deployment with stored credentials, snapshots, and delivered exports
  when: the container is force-recreated and the Docker engine is restarted
  then: the deployment returns unattended as the same identity, collections resume cleanly, the instance identity and prior exports persist, and no credential is re-prompted
  test: installer-e2e.sh TC-RID-E2E-PersistenceCustom

- id: AC-RID-12
  ref: [RID-R004, RID-R005, INV-RID-03]
  given: a fresh volume and a restrictive umask
  when: first starting a selected identity and publishing under a nested destination
  then: empty volume ownership survives mounting, each new parent is 2770, existing parents are untouched and running the daemon as root fails before loading config
  test: TestStandaloneComposeVolumeInit, TestPreflightNestedUmask, TestScheduledExport_DirAndFileSurviveRestrictiveUmask, installer-e2e.sh
```

### Literal standalone installation (#1040, #1034)

Standard setup must require no numeric identity selection or manual permission changes. Run Doctor as the service. Test infrastructure overrides separately.
Use only the shipped guide, config, image, Compose file and environment example.
With empty local volumes and umask 077, execute the documented commands on a
clean Linux Docker host. Exercise the default identity and a distinct UID,
primary GID and supplementary GID. Two PostgreSQL targets with pg_monitor
and one MySQL target with SELECT and PROCESS must each produce a fresh,
successful collection and a readable signed archive. Verify the identities,
credential and store modes, consumer read access, restart, recreation and
bounded export history. Never change an existing installation's retention
unless its operator explicitly chooses a limit.

For the initial check, use the shipped hourly poll interval. Wait through the
first minute after startup before verifying the latest completion for each
target. A short poll can retry only optional permission skips while all
successful PostgreSQL queries are still inside their minimum five-minute
cadence. Keep rejecting zero-success attempts, stale archives and empty IDs.
Exercise restart and recreation after the minimum snapshot interval.

TestStandaloneProjectIsolation exercises the documented new-install setup
under an inherited Compose project name. Fresh directories with the same
basename must never select the same volumes. Repeating the setup must
preserve the first project's settings.

### TC-RID-G5 (#1039, #1042)

With a real target and an existing autonomous delivery, explicitly request
a collection in the disposable storage fixture. Require a successful event
with a positive collector count for that exact request. A different UID
must read the published ZIP containing that snapshot and joined results.
Reject a command that prints usage, dropped requests, only skipped queries,
a previous archive and mismatched payloads. The local cross-UID check alone
does not qualify NFS or SMB server-side identity isolation.

For bind (022 and 077), a Docker named volume, NFS and SMB, run the C7
diagnostic under the writer identity with the same umask and destination.
Reject warnings, missing or duplicate results and the wrong check, path or
identity. Verify each requested ZIP as a distinct consumer on that backend.

### Compose entry points (#1031, RID-R008)

TestStandaloneComposeEntryPoints checks the three repository entry points for
the standalone guide, obsolete secret instructions and stale references.
Render the two separate advanced examples with the existing published index
and a qualification override. Preserve the independent G4 advanced Compose
exercise. Run the unchanged customer guide on clean Linux with all three
targets and verify fresh exports after recreation.

TestComposeTrialIsolation protects the separate local trial. With a customer
Compose project name in the environment, render the documented demo and
confirm its project and data volume differ from the customer's. Check that
both ports bind only to loopback. Use a mock Docker command to check teardown.
Replace each advanced input with a directory and an empty file in isolation.
Every substitution must fail the documented preflight.

### TC-RID-G5-Remote (#1039, RID-R009)

On both NFS and SMB/CIFS, beyond the default-identity export leg:

**Mapping.** Keep the image identity. Check NFS squash on the exact server
file. Verify CIFS client presentation independently of the authenticated
non-root SMB writer and reader sessions. For the mapped case, change the
authenticated server writer, retain effective access to protect the file on
the writer mount and independently check the reader mount's forced owner.
On a CIFS client able to create but unable to protect new files, require
specific rejection by Doctor and startup. Repeat with a fixed client
mode allowing excessive group access. Check backing file protection,
unauthorized denial, real consumer read and retirement. Never repair the mount.

**Denial.** Verify C7 failure for the writer, path and permission cause.
Reject boot at export preflight. Separately revoke an active writer's access.
Prove current collection, delivery failure, server absence and API health.
A failed observer, wrong phase, stale archive or dropped request fails the case.

**Interruption.** Observe the requested temporary transfer before preventing
publication. Stop the server, confirm outage, resume the writer and check
service health and collection. Monitor the server independently. No partial
final, no publication during outage, no false success. A complete hidden temp
is legal before rename. After reconnect, account for the interrupted operation
including the outcome of the second offline request. A logged coalescence
allows one terminal delivery. Creation of the temporary file precedes the
latest-snapshot read (SE-R016). If the transfer resumes successfully, the
final name must match that observed temporary file and contain exactly one
of the two current forced snapshots. Without coalescence match each outcome
to its own request. Reject unexpected files and preserve the entire baseline.
Then require a fresh forced delivery on the same mount with all default checks.
Require removal of the observed temporary file after recovery.
Use bounded probes, a watchdog and guaranteed restore on failure. SE-R016
allows kernel calls to outlive cancellation. Never count a timeout as success.

Require live Linux pre-merge execution and fresh contract 3 evidence per case
against the release digest. Structural checks alone cannot certify this rule.

test: g5-storage-harness-test.sh (structural, ci-gate);
provision-storage.sh legs nfs-custom/nfs-denial/nfs-interrupt +
smb-custom/smb-denial/smb-interrupt (behavioral, qualification)
