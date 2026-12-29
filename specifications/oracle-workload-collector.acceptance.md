# Acceptance — Oracle Workload Collector (#1081)

## AC-OWC-01 — capability state + usage evidence (B1, B2)

- Given the dev PDB (pack access DIAGNOSTIC+TUNING; fixture tables with
  tracked DML from scripts/dev/oracle-fixture-profile.sql)
- When CollectWorkload runs
- Then the capability block carries control_management_pack_access
  with a non-empty text value; the fixture scope contains an entry for
  PROFILE_KEYLESS with inserts >= 1 and a since-timestamp; entries are
  canonically ordered
- test: TestLive_OracleWorkload

## AC-OWC-02 — capability gap named, collection proceeds (B1, failure)

- Given a pack-parameter read failing (fault-injected at the seam; the
  usage collection stays live)
- When CollectWorkload runs
- Then the area detail names the gap, the capability entry is absent,
  and the fixture scope still carries its usage entries
- test: TestLive_OracleWorkloadCapabilityGap

## AC-OWC-03 — the licensing boundary holds (B3)

- Given the collector source
- When scanned
- Then it contains no V$ACTIVE_SESSION_HISTORY, DBA_HIST or V$SQL
  reference
- test: TestOracleWorkloadLicensingBoundary (source-level)

## AC-OWC-04 — emitter integration

- Given a live oracle-collect run
- When the document is emitted
- Then it carries a workload-usage area with schema_version
  workload-usage.v1, digest and item_count
- test: TestLive_OracleCollectCommand (extended)
