# Acceptance — Sybase ASE Workload Collector (#1089)

## AC-AWC-01 — usage evidence under full capability (B1, B2)

- Given the dev server with all three monitoring options enabled and a
  warmed pubs2 (reads against titles)
- When CollectWorkload runs for pubs2
- Then the area is collected; the capability block carries all three
  options with run value 1; the pubs2 scope contains a row for titles
  with non-negative counters; rows are canonically ordered
- test: TestLive_ASEWorkloadUsage

## AC-AWC-02 — capability gap named, mon tables untouched (B3, failure)

- Given 'per object statistics active' set to 0 (test fixture toggles it
  and restores it)
- When CollectWorkload runs
- Then the area is unavailable, the detail names 'per object statistics
  active', the capability block records the 0, and no mon-table error
  appears (the gate refused before any mon query)
- test: TestLive_ASEWorkloadCapabilityGap

## AC-AWC-03 — determinism of shape (INV under volatile counters)

- Given a collected WorkloadArea with shuffled scopes/rows
- When MarshalDeterministic runs twice
- Then bytes and digest are identical (ordering canonical; counter
  values are whatever they are)
- test: TestWorkloadArea_Deterministic

## AC-AWC-04 — emitter integration

- Given a live ase-collect run
- When the document is emitted
- Then it carries a workload-usage area with status, schema_version
  workload-usage.v1, digest and item_count
- test: TestLive_ASECollectThreeAreas (extended to five areas)
