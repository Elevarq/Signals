# Acceptance — Migration-Evidence Snapshot Contract (#1092)

Spec: `migration-evidence-snapshot.md`. Status: DRAFT — tests below are planned
names, to be written failing with the implementation issues (#1077/#1078
Oracle, #1085/#1086 Sybase ASE, and the Migrator#66 consumer). The two
conformance fixtures (synthetic ASE, synthetic Oracle) are required before the
spec goes ACTIVE.

```yaml
- id: AC-MES-01            # normal — ASE fixture round-trips
  ref: [MES-R003, MES-R004, B2, INV-MES-02]
  given: the synthetic Sybase ASE conformance fixture
  when: a consumer parses it offline
  then: every area parses under its declared schema_version, all digests verify,
        and the manifest lists every contract-defined area with a status
  test: planned — lands failing with the producer (#1085/#1077) and consumer (Migrator#66) work

- id: AC-MES-02            # normal — Oracle fixture round-trips
  ref: [MES-R003, MES-R004, MES-R007, B2]
  given: the synthetic Oracle conformance fixture
  when: a consumer parses it offline
  then: schema-scoped objects parse, verbatim DDL text is present for every
        type/default/check/view, and dependency reliability markings survive
  test: planned — lands failing with the producer (#1085/#1077) and consumer (Migrator#66) work

- id: AC-MES-03            # boundary — operational snapshots unchanged
  ref: [B1, INV-MES-01]
  given: an existing PostgreSQL operational export
  when: marshaled under a build containing the migration-evidence types
  then: output is byte-identical to signals-snapshot.v1 (no kind, no areas)
  test: planned — lands failing with the producer (#1085/#1077) and consumer (Migrator#66) work

- id: AC-MES-04            # boundary — empty vs absent area
  ref: [INV-MES-03, MES-R004]
  given: a snapshot whose structural-catalog area is collected with zero items
         and another snapshot missing the area entry entirely
  when: both are validated
  then: the first is valid (empty), the second is rejected as malformed
  test: planned — lands failing with the producer (#1085/#1077) and consumer (Migrator#66) work

- id: AC-MES-05            # invalid — kind rejection at the Analyzer boundary
  ref: [MES-R001, B3]
  given: a snapshot with kind=migration-evidence
  when: the Analyzer-side import qualification evaluates it
  then: it is rejected with an unsupported-kind reason before content parsing
  test: planned — lands failing with the producer (#1085/#1077) and consumer (Migrator#66) work

- id: AC-MES-06            # failure — digest mismatch and privilege gaps
  ref: [MES-R003, INV-MES-04, B6]
  given: a fixture with a corrupted procedural-source digest and a
         security area marked insufficient-privileges
  when: a consumer validates it
  then: the corrupted area is invalid-evidence with a stated reason, the
        privilege gap is surfaced as a classified gap (never silence), and
        unaffected areas remain usable
  test: planned — lands failing with the producer (#1085/#1077) and consumer (Migrator#66) work

- id: AC-MES-07            # normal — nullability semantics per engine
  ref: [B6, MES-R002]
  given: fixture columns declared without explicit NULL/NOT NULL on both engines
  when: the structural catalog is read
  then: nullable_declared records the omission and nullable_effective is
        NOT NULL for ASE and NULL for Oracle, with verbatim declared_type intact
  test: planned — lands failing with the producer (#1085/#1077) and consumer (Migrator#66) work
```
