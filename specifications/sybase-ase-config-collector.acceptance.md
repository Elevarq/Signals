# Acceptance — Sybase ASE Configuration and Environment Collector (#1088)

## AC-ACC-01 — server identity and charset/sort-order facts (B1, B2)

- Given the live dev server (ASE 16.0 SP02, iso_1, bin_iso_1, 16K pages)
- When CollectConfiguration runs
- Then the area carries the verbatim `@@version` string (contains
  "Adaptive Server Enterprise"), page_size 16384, charset `iso_1`, sort
  order `bin_iso_1` with its verbatim description, and
  `case_sensitive: true` (binary ordering)
- test: TestLive_ASEConfiguration

## AC-ACC-02 — allow-listed parameters only (B3)

- Given the live server
- When CollectConfiguration runs
- Then every emitted parameter name is from the spec allow-list, and
  `default sortorder id` is present with run value 50
- test: TestLive_ASEConfiguration

## AC-ACC-03 — per-database options decoded with raw bits (B4)

- Given the committed fixture `scripts/dev/ase-fixture-config.sql`
  (privtest: `select into` and `ddl in tran` true, trunc log false) and
  pubs2 (ships with `trunc log on chkpt` true)
- When CollectConfiguration runs for privtest and pubs2
- Then privtest decodes select_into true, ddl_in_tran true,
  trunc_log_on_chkpt false; pubs2 decodes trunc_log_on_chkpt true; both
  carry raw status bits and a nonzero size_pages with size_bytes =
  size_pages x 16384
- test: TestLive_ASEConfiguration

## AC-ACC-04 — devices (B5)

- Given the dev server's physical devices
- When CollectConfiguration runs
- Then the device list includes `master` with its physical path, and
  every entry carries a raw status with bit 2 set
- test: TestLive_ASEConfiguration

## AC-ACC-05 — determinism (INV-ACC-01)

- Given any collected area
- When MarshalDeterministic runs twice (databases and parameters
  deliberately shuffled between runs)
- Then bytes and digest are identical
- test: TestConfigArea_Deterministic

## AC-ACC-06 — tri-state case sensitivity (INV-ACC-04)

- Given sort order names `bin_iso_1`, `dictionary`, `nocase_iso1`, and
  an unknown `altnoacc`
- When the derivation runs
- Then they yield true, true, false, and absent respectively
- test: TestCaseSensitivityDerivation

## AC-ACC-07 — emitter integration

- Given a live ase-collect run
- When the document is emitted
- Then it carries a `configuration-environment` area with status,
  schema_version `configuration-environment.v1`, digest and item_count
- test: TestLive_ASECollectThreeAreas (extended to four areas)
