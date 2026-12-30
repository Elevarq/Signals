# Acceptance — Snapshot-at-rest hardening (#864)

Spec: `snapshot-at-rest-hardening.md`. Tests:
`internal/db/at_rest_perms_test.go` (file modes on Open),
`internal/export/manifest_test.go` (signed manifest build + verify + tamper),
`internal/export/scheduled_perms_test.go` (export file mode),
`internal/export/signkey_test.go` (key resolution + persistence).

```yaml
- id: AC-SAR-11
  ref: [SAR-R002, B2]
  given: a CLI export to a new, existing, linked or unsafe path
  when: the server delivers a complete or interrupted response
  then: publish only complete private files, preserve previous data on failure and refuse symlinks
  test: TestPrivateCLIExport

- id: AC-SAR-01            # normal — db + sidecars are 0600 after Open
  ref: [SAR-R001, B1]
  given: a fresh Signals store opened with WAL on
  when: Open returns
  then: the db file and any -wal/-shm sidecar are mode 0600
  test: TestOpen_DBAndSidecarsAre0600

- id: AC-SAR-02            # boundary — chmod failure on main db fails loud
  ref: [SAR-R001, FC]
  given: a path whose main db file cannot be chmod'd
  when: Open runs
  then: Open returns an error naming the path (no silent success)
  test: TestOpen_ChmodFailureFailsLoud

- id: AC-SAR-03            # normal — scheduled handoff file is 0640 (share-group pickup)
  ref: [SAR-R002, B2]
  given: a scheduled filesystem export of one target
  when: the final ZIP is written and renamed
  then: the final file is mode 0640 (group-read for share-group pickup, explicit pre-rename descriptor chmod) and no temp file remains
  test: TestScheduledExport_FinalFileIs0640

- id: AC-SAR-10            # boundary — hostile umask cannot weaken the handoff contract
  ref: [SAR-R002, B2]
  given: a restrictive process umask (0077) and a missing export destination
  when: the scheduled exporter self-provisions the directory and writes the ZIP
  then: the directory is setgid group-writable 2770 and the final ZIP is 0640 regardless of umask
  test: TestScheduledExport_DirAndFileSurviveRestrictiveUmask

- id: AC-SAR-04            # normal — signed manifest present and verifies
  ref: [SAR-R003, SAR-R004, B3, INV-SAR-02]
  given: an export ZIP built by the Builder
  when: the ZIP is read
  then: manifest.json digests every other entry and manifest.json.sig verifies under manifest.public_key
  test: TestExport_SignedManifestVerifies

- id: AC-SAR-05            # failure — a tampered entry fails verification
  ref: [SAR-R003, SAR-R004, B4]
  given: a signed export with one entry's bytes altered
  when: the manifest digest is checked against the entry
  then: the recomputed digest no longer matches the manifest
  test: TestExport_TamperedEntryFailsVerification

- id: AC-SAR-06            # failure — a tampered manifest fails signature check
  ref: [SAR-R004, B4]
  given: a signed export with manifest.json altered after signing
  when: the signature is verified over the altered manifest
  then: Ed25519 verification fails
  test: TestExport_TamperedManifestFailsSignature

- id: AC-SAR-07            # normal — stable key gives stable public_key
  ref: [SAR-R005, SAR-R004, B5]
  given: a persisted signing key reused across two Builder instances
  when: two exports are produced
  then: both manifests carry the same public_key
  test: TestSignKey_StableAcrossRestarts

- id: AC-SAR-08            # boundary — key file is created at mode 0600
  ref: [SAR-R005, SAR-R006]
  given: no existing key and no env override
  when: the signer is resolved
  then: <db-dir>/export-signing.key is created at mode 0600
  test: TestSignKey_PersistedFileIs0600

- id: AC-SAR-09            # failure — configured key unreadable fails loud
  ref: [SAR-R005, FC]
  given: SIGNALS_EXPORT_SIGNING_KEY points at a malformed/unreadable file
  when: the signer is resolved
  then: resolution returns an error naming the key source (no ephemeral fallback)
  test: TestSignKey_ConfiguredUnreadableFailsLoud
```
