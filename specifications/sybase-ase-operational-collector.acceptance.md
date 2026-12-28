# Acceptance — Sybase ASE Operational Surface Collector (#1091)

## AC-AOP-01 — remote servers verbatim (B1)

- Given the dev server (SYB_BACKUP + self-reference in sysservers)
- When CollectOperational runs
- Then both entries appear with their names and net names, in canonical
  order, and the payload contains no password/credential fields
- test: TestLive_ASEOperational

## AC-AOP-02 — absent Job Scheduler is a named gap (B2, failure)

- Given the dev server without sybmgmtdb
- When CollectOperational runs
- Then the jobs scope is unavailable and its detail names the Job
  Scheduler component; the remote-servers part is still collected
- test: TestLive_ASEOperational

## AC-AOP-03 — determinism (INV-AOP-02)

- Given an OperationalArea with shuffled entries
- When MarshalDeterministic runs twice
- Then bytes and digest are identical
- test: TestOperationalArea_Deterministic

## AC-AOP-04 — emitter integration

- Given a live ase-collect run
- When the document is emitted
- Then it carries an operational-surface area with status,
  schema_version operational-surface.v1, digest and item_count
- test: TestLive_ASECollectThreeAreas (extended with the
  operational-surface area)
