# Acceptance — PostgreSQL Replication Posture Collector (#1133)

## AC-PRC-01 — GUCs verbatim (B1)

- Given the dev target (wal_level replica, 10 slots/senders, empty
  synchronous_standby_names)
- When CollectReplication runs
- Then exactly those values appear
- test: TestLive_PGReplication

## AC-PRC-02 — slots and standbys honest-zero (B2, B4)

- Given the dev target (no slots, no standbys)
- When CollectReplication runs
- Then the slots list is empty and the standby count 0 with the area
  collected
- test: TestLive_PGReplication

## AC-PRC-03 — publications (B3)

- Given the fixture publication blocker_pub (table publication;
  scripts/dev/pg-fixture-replication.sql)
- When CollectReplication runs
- Then blocker_pub appears with alltables false; subscriptions are
  empty
- test: TestLive_PGReplication

## AC-PRC-04 — size inputs (B5)

- Given the dev database
- When CollectReplication runs
- Then database_size_bytes > 0 and the top-relations list is non-empty
  with positive sizes, ordered by size descending then name
- test: TestLive_PGReplication

## AC-PRC-05 — determinism (INV-PRC-02)

- Given a ReplicationArea with shuffled lists
- When MarshalDeterministic runs twice
- Then bytes and digest are identical
- test: TestReplicationArea_Deterministic

## AC-PRC-06 — emitter integration

- Given a live pg-collect run
- When the document is emitted
- Then it carries a replication-posture area with schema_version
  replication-posture.v1, digest and item_count
- test: TestLive_PGCollectCommand (extended)
