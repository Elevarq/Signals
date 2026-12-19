# Acceptance — Sybase ASE Structural Collector, Increment 1 (#1085)

Spec: `sybase-ase-structural-collector.md`. Untagged tests run in CI; tests in
`internal/sybase` build only with `-tags ase_freetds` and the live ones skip
without `SIGNALS_ASE_DSN`.

```yaml
- id: AC-ASC-01            # normal — live pubs2 structural collection
  ref: [ASC-R001, ASC-R002, ASC-R003, B1]
  given: a reachable ASE server with pubs2 (SIGNALS_ASE_DSN set)
  when: Collect runs for database pubs2
  then: 11 user tables are listed with columns in colid order and verbatim
        declared type text; no system tables appear
  test: TestASECollector_Live_Pubs2Structural

- id: AC-ASC-02            # normal — effective nullability per ASE rule
  ref: [B2]
  given: pubs2 columns with and without explicit NULL declarations
  when: Collect runs
  then: nullable_declared records the declaration form and nullable_effective
        applies the ASE implicit NOT NULL rule
  test: TestASECollector_Live_EffectiveNullability

- id: AC-ASC-03            # boundary — deterministic serialization and digest
  ref: [B3, INV-ASC-01]
  given: a structural area value built twice from identical content
  when: MarshalDeterministic runs on both
  then: bytes are identical and the digest is stable
  test: TestStructuralArea_DeterministicSerialization

- id: AC-ASC-04            # boundary — empty is not absent
  ref: [B4]
  given: a collected area with zero tables and an uncollected area
  when: both are inspected
  then: the first is status collected with item_count 0, the second carries
        its classification; they are not equal
  test: TestStructuralArea_EmptyVsAbsent

- id: AC-ASC-05            # failure — unreachable server yields ErrConnect, no area
  ref: [ASC-R005, B5]
  given: a DSN pointing at a closed port
  when: Collect runs
  then: the error satisfies errors.Is(err, ErrConnect) and no area is emitted
  test: TestASECollector_ConnectFailure

- id: AC-ASC-06            # invalid — config validation precedes connection
  ref: [ASC-R005]
  given: configs with no host, no databases, or nothing at all
  when: Collect runs
  then: each returns ErrInvalidConfig without attempting a connection
  test: TestASECollector_InvalidConfig

- id: AC-ASC-07            # failure — permission classifies, never errors or leaks partials
  ref: [ASC-R005, B5]
  given: the lowpriv login that exists but has no user in privtest, a database
         without a guest user (live; pubs2 is unsuitable because its guest
         user admits any login)
  when: Collect runs for privtest
  then: the privtest scope is insufficient-privileges with the server message,
        carries zero tables, and Collect returns no error — distinguishable
        from the ErrConnect class
  test: TestASECollector_Live_InsufficientPrivileges
```
