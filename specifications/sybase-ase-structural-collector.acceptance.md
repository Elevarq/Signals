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

```yaml
- id: AC-ASC-08            # normal — PK + secondary index with columns (B6)
  ref: [ASC-R002, B6]
  given: live pubs2 titles (declarative PK) and authors.aunmind (nonunique, 3 cols)
  when: Collect runs
  then: titles carries a primary key on title_id; aunmind appears nonunique with
        its three columns in index order; raw status bits are preserved
  test: TestASEStructural2_Live_KeysAndIndexes

- id: AC-ASC-09            # normal — FKs resolved (B7)
  ref: [ASC-R003, B7]
  given: live pubs3 (12 declarative FKs)
  when: Collect runs
  then: titles carries a foreign key to publishers on pub_id with resolved
        local and referenced column names
  test: TestASEStructural2_Live_ForeignKeys

- id: AC-ASC-10            # normal — checks and default expressions verbatim (B8)
  ref: [ASC-R002, B8]
  given: live pubs2 parity_demo (chk_qty_positive) and authors.phone (phonedflt)
  when: Collect runs
  then: the check expression contains qty > 0 verbatim; authors.phone carries
        the phonedflt source text as its default expression
  test: TestASEStructural2_Live_ChecksAndDefaults

- id: AC-ASC-11            # normal — views and user types (B9)
  ref: [B9]
  given: live pubs2 (parity_view fixture; user types id and tid)
  when: Collect runs
  then: parity_view carries its verbatim definition and digest; tid carries
        base type varchar, length 6, and any bound rule/default with source
  test: TestASEStructural2_Live_ViewsAndUserTypes

- id: AC-ASC-12            # boundary — increment-1 content keeps canonical bytes
  ref: [ASC-R002]
  given: an area containing only increment-1 fields
  when: MarshalDeterministic runs under the increment-2 types
  then: bytes are identical to the increment-1 marshaling (omitempty evolution)
  test: TestStructuralArea_Increment1BytesStable
```

```yaml
- id: AC-ASC-13            # normal+failure — charset fidelity (B10)
  ref: [ASC-R002, B10]
  given: live interpubs (iso_1, French/German accents) with the resume_fr
         fixture proc whose comment carries e-acute, e-circumflex, c-cedilla
         and sharp-s
  when: Collect and CollectProcedural run
  then: all collected text is valid UTF-8; resume_fr's source contains the
        UTF-8 forms of the accented words (no U+FFFD anywhere); the unsupported
        -charset path classifies scopes unavailable with the charset named
  test: TestASE_Live_CharsetFidelity

## AC-ASC-14 — computed columns (increment 3, #1085)

- Given pubs2 with the committed fixture table `order_lines`
  (`scripts/dev/ase-fixture-computed.sql`: one materialized and one virtual
  computed column)
- When the structural collector runs
- Then `line_total` and `descr_upper` carry `virtual: true` and their
  verbatim expressions (`qty * unit_price materialized`, `upper(descr)`)
  in `default_expression`; ordinary columns are unchanged
- test: TestLive_ASEComputedColumns

## AC-ASC-15 — lock scheme and identity gap (increment 4, B11)

- Given pubs2 with the committed fixture `scripts/dev/ase-fixture-metadata.sql`
  (`meta_locked`: datarows lock scheme, identity column, identity_gap 250)
- When the structural collector runs
- Then `meta_locked` carries `lock_scheme: "datarows"` and
  `identity_gap: 250`; an ordinary pubs2 table (e.g. `titles`) carries
  `lock_scheme: "allpages"` and NO identity_gap field (omitempty)
- test: TestLive_ASEStructuralMetadata

## AC-ASC-16 — ignore_dup_key (increment 4, B12)

- Given the fixture's unique index `ix_meta_dup` created `with
  ignore_dup_key` and its plain index `ix_meta_plain`
- When the structural collector runs
- Then `ix_meta_dup` carries `ignore_dup_key: true` (and `unique: true`);
  `ix_meta_plain` carries neither
- test: TestLive_ASEStructuralMetadata

## AC-ASC-17 — FK referential action restrict (increment 4, B13)

- Given the fixture's declarative foreign key `meta_child -> meta_parent`
- When the structural collector runs
- Then the foreign key carries `referential_action: "restrict"`
- test: TestLive_ASEStructuralMetadata

## AC-ASC-18 — increment-2 bytes stable under increment-4 types (boundary)

- Given an area containing no increment-4 facts (no identity gap, no
  ignore_dup_key, lock scheme unset, no referential action)
- When MarshalDeterministic runs under the increment-4 types
- Then bytes are identical to the increment-2/3 marshaling (omitempty
  evolution)
- test: TestStructuralArea_Increment2BytesStable

## AC-ASC-19 — per-database identity (increment 5, B14, #1096)

- Given the live dev server
- When the structural collector runs for pubs2
- Then the pubs2 scope carries identity with engine_db_id > 0, a
  non-empty created timestamp, and server_name "MYSYBASE"; two
  collections yield byte-identical identity blocks (crdate is stable)
- test: TestLive_ASESourceIdentity

## AC-ASC-20 — identity bytes are additive (boundary)

- Given an area without identity blocks
- When MarshalDeterministic runs under the increment-5 types
- Then bytes are identical to the increment-4 marshaling (omitempty)
- test: TestStructuralArea_Increment2BytesStable (extended with engine_db_id)

## AC-ASC-21 — identity read failure is a named gap (increment 5, B14, failure)

- Given a live collection where the identity read fails (fault-injected
  at the identity query seam; the rest of the collection is real)
- When the structural collector runs for pubs2
- Then the pubs2 scope carries NO identity block, its status is still
  collected (tables present), and status_detail names the identity gap
- test: TestLive_ASESourceIdentityGap

## AC-ASC-22 — user messages (increment 6, B15, #1098)

- Given the committed fixture scripts/dev/ase-fixture-parity2.sql
  (message 20001 in pubs2)
- When the structural collector runs
- Then pubs2 carries a user_messages entry {20001, "test message for
  parity"} and entries are ordered by (error, langid)
- test: TestLive_ASEUserMessagesAndParity
