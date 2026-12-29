# Acceptance — Oracle Data Profile Collector (#1082)

## AC-ODP-01 — exact counts + verbatim nullable statistics (B1)

- Given the fixture schema (patients analyzed; intake_scratch never
  analyzed)
- When CollectDataProfile runs
- Then patients carries row_count >= 1 with stat facts and a
  last_analyzed date; intake_scratch carries its exact count with
  ABSENT statistics
- test: TestLive_OracleDataProfile

## AC-ODP-02 — own-schema sizes (B2)

- Given the connected schema
- When CollectDataProfile runs
- Then patients carries size_bytes > 0
- test: TestLive_OracleDataProfile

## AC-ODP-03 — keyless flag (B3)

- Given scripts/dev/oracle-fixture-profile.sql (profile_keyless: no
  keys; profile_uqix: unique index only)
- When CollectDataProfile runs
- Then profile_keyless is keyless; profile_uqix and patients are not
- test: TestLive_OracleDataProfile

## AC-ODP-04 — scope classification (failure)

- Given a non-existent schema in the request
- When CollectDataProfile runs
- Then that scope is unavailable ("schema does not exist") and the
  fixture scope still collects
- test: TestLive_OracleDataProfileScopes

## AC-ODP-05 — emitter integration

- Given a live oracle-collect run
- When the document is emitted
- Then it carries a data-profile area with schema_version
  data-profile.v1, digest and item_count
- test: TestLive_OracleCollectCommand (extended)
