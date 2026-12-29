# Acceptance — PostgreSQL Collation Collector (#1129)

## AC-PCC-01 — database posture verbatim (B1)

- Given the dev target (libc provider, en_US.utf8, datcollversion
  recorded)
- When CollectCollation runs
- Then the posture carries datcollate/datctype en_US.utf8, provider
  libc, a non-empty datcollversion, and no ICU locale (libc provider)
- test: TestLive_PGCollation

## AC-PCC-02 — versioned collations + unversioned count (B2)

- Given pg_collation on the dev target (hundreds of versioned rows)
- When CollectCollation runs
- Then the versioned list is non-empty, canonically ordered, every
  entry carries a version, and the unversioned count is >= 1 (the C/
  POSIX family carries none)
- test: TestLive_PGCollation

## AC-PCC-03 — collation-dependent indexes (B3)

- Given the committed fixture (coll_fixture.name collated explicitly +
  coll_fixture_name_ix; scripts/dev/pg-fixture-collation.sql)
- When CollectCollation runs
- Then coll_fixture_name_ix appears depending on en_US.utf8 with its
  recorded version
- test: TestLive_PGCollation

## AC-PCC-04 — determinism (INV-PCC-02)

- Given a CollationArea with shuffled lists
- When MarshalDeterministic runs twice
- Then bytes and digest are identical
- test: TestCollationArea_Deterministic

## AC-PCC-05 — emitter integration

- Given a live pg-collect run
- When the document is emitted
- Then it carries a collation-locale area with schema_version
  collation-locale.v1, digest and item_count
- test: TestLive_PGCollectCommand (extended)
