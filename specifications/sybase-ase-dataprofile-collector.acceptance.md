# Acceptance — Sybase ASE Data Profile Collector (#1090)

## AC-ADP-01 — exact counts and sizes (B1, B2)

- Given live pubs2
- When CollectDataProfile runs
- Then the titles entry carries row_count 18 (the fixture's exact
  count), reserved/used/data pages > 0, and avg_row_length > 0
- test: TestLive_ASEDataProfile

## AC-ADP-02 — keyless flag (B3)

- Given the committed fixture scripts/dev/ase-fixture-keyless.sql
  (meta_keyless: no PK, no unique index; meta_keyed: unique index only)
- When CollectDataProfile runs
- Then meta_keyless carries keyless true; meta_keyed and titles carry
  no keyless field
- test: TestLive_ASEDataProfile

## AC-ADP-03 — failure is a classified scope (failure)

- Given a database the login cannot open (privtest as lowpriv)
- When CollectDataProfile runs as lowpriv
- Then the privtest scope is insufficient-privileges with the server
  message and carries no table entries
- test: TestLive_ASEDataProfilePrivileges

## AC-ADP-04 — determinism (INV-ADP-02)

- Given a DataProfileArea with shuffled scopes/entries
- When MarshalDeterministic runs twice
- Then bytes and digest are identical
- test: TestDataProfileArea_Deterministic

## AC-ADP-05 — emitter integration

- Given a live ase-collect run
- When the document is emitted
- Then it carries a data-profile area with status, schema_version
  data-profile.v1, digest and item_count
- test: TestLive_ASECollectThreeAreas (extended with the data-profile area)

## AC-ADP-06 — next identity (increment 2, B4, #1098)

- Given pubs2's order_lines (identity column, empty table) and titles
  (no identity column)
- When CollectDataProfile runs
- Then order_lines carries next_identity >= 1 and titles carries no
  next_identity field
- test: TestLive_ASEDataProfileNextIdentity
