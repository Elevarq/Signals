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


## AC-ODP-06 — cross-schema sizes under the grant (#1077 parity)

- Given the committed ceremony (DBA_SEGMENTS grant + the locked
  ELEVARQ_AUX fixture schema with one sized table visible to the
  collection user)
- When CollectDataProfile runs for ELEVARQ_AUX
- Then AUX_SIZED carries size_bytes > 0 — an observable only
  DBA_SEGMENTS can satisfy (USER_SEGMENTS cannot size another schema) —
  and the scope detail carries no fallback note
- test: TestLive_OracleDataProfileCrossSchema

## AC-ODP-07 — the sizing fallback is named, never silent (failure)

- Given a DBA_SEGMENTS read failing (fault-injected at the sizing seam)
- When CollectDataProfile runs for the connected schema
- Then own-schema sizes still come from USER_SEGMENTS and the scope
  detail NAMES the fallback
- test: TestLive_OracleDataProfileSizeFallback
