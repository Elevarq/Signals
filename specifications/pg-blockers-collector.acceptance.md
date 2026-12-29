# Acceptance — PostgreSQL Upgrade-Blocker Collector (#1132)

## AC-PBC-01 — honest zero + enumerations (B1, B4)

- Given the dev target (0 prepared xacts; 1 fixture large object)
- When CollectUpgradeBlockers runs
- Then prepared count 0 with empty list, and large-object count 1
- test: TestLive_PGBlockers

## AC-PBC-02 — tablespaces (B2)

- Given the built-ins
- When collected
- Then pg_default and pg_global appear with empty locations, ordered
- test: TestLive_PGBlockers

## AC-PBC-03 — reg column, ACL, event trigger, matview (B3, B5, B6, B7)

- Given scripts/dev/pg-fixture-blockers.sql
- When collected
- Then blocker_reg.target appears as a regclass column; the public ACL
  carries pg_database_owner (PG15+ shape); blocker_evt appears on
  ddl_command_end; blocker_mv appears populated
- test: TestLive_PGBlockers

## AC-PBC-04 — determinism (INV-PBC-02)

- Given a BlockerArea with shuffled lists
- When MarshalDeterministic runs twice
- Then bytes and digest are identical
- test: TestBlockerArea_Deterministic

## AC-PBC-05 — emitter integration

- Given a live pg-collect run
- When the document is emitted
- Then it carries an upgrade-blockers area with schema_version
  upgrade-blockers.v1, digest and item_count
- test: TestLive_PGCollectCommand (extended)
