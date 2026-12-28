# Acceptance — Sybase ASE Procedural Source Collector, Increment 1 (#1086)

Spec: `sybase-ase-procedural-collector.md`. Untagged tests run in CI; live
tests gate on `SIGNALS_ASE_DSN`.

```yaml
- id: AC-APC-01            # normal — verbatim source, digests, counts
  ref: [APC-R001, APC-R002, B1]
  given: live pubs2
  when: CollectProcedural runs
  then: procedures and triggers carry verbatim source and digests; byroyalty
        contains its titleauthor query text
  test: TestASEProcedural_Live_SourceAndDigests

- id: AC-APC-02            # normal — procedure groups and trigger bindings
  ref: [B2, B3]
  given: live pubs2 (demo_group;1/;2 fixture group; multi-chunk history_proc;
         totalsales_trig, deltitle)
  when: CollectProcedural runs
  then: demo_group appears with ordinals 1 and 2; multi-chunk history_proc is
        ONE object with ordinal 0; totalsales_trig binds salesdetail with
        insert+update+delete; deltitle binds titles with delete
  test: TestASEProcedural_Live_GroupsAndTriggers

- id: AC-APC-03            # normal — declared dependencies
  ref: [APC-R004, B4]
  given: live pubs2
  when: CollectProcedural runs
  then: a declared edge byroyalty -> titleauthor exists with database+owner on
        both endpoints
  test: TestASEProcedural_Live_Dependencies

- id: AC-APC-04            # boundary — deterministic marshaling
  ref: [APC-R002]
  given: a procedural area built twice with scrambled input order
  when: MarshalDeterministic runs
  then: identical bytes and stable digest
  test: TestProceduralArea_DeterministicSerialization

- id: AC-APC-05            # failure — permission classifies per scope
  ref: [APC-R003]
  given: the lowpriv login against privtest (live)
  when: CollectProcedural runs
  then: the scope is insufficient-privileges with the server message and no
        partial objects
  test: TestASEProcedural_Live_InsufficientPrivileges
```

```yaml
- id: AC-APC-06            # failure — hidden source is a classified gap (B5)
  ref: [APC-R002, B5]
  given: live pubs2 with hidden_demo_proc hidden via sp_hidetext
  when: CollectProcedural runs
  then: the object appears with hidden true, a reason, empty source and no
        digest — never fabricated or partial source
  test: TestASEProcedural_Live_HiddenSource

- id: AC-APC-07            # invalid — config validation precedes connection
  ref: [APC-R001]
  given: configs with no host or no databases
  when: CollectProcedural runs
  then: ErrInvalidConfig without a connection attempt
  test: TestASEProceduralCollector_InvalidConfig
```

## AC-APC-08 — functions collected verbatim (increment 2, #1086)

- Given pubs2 with the scalar function `full_title` (reads `titles`)
- When the procedural collector runs
- Then `full_title` appears once with object type `function`, verbatim
  source containing its RETURN logic, a source digest, and a declared
  dependency edge `full_title -> titles`; procedures and triggers are
  unchanged
- test: TestLive_ASEFunctions

## AC-APC-09 — rules and defaults verbatim (increment 3, B6)

- Given pubs2's shipped standalone rule/default objects (title_idrule,
  pub_idrule, datedflt, phonedflt, typedflt) and its chk_qty_positive
  CHECK-constraint artifact (type R, source `CONSTRAINT ... CHECK`,
  live-verified)
- When CollectProcedural runs
- Then the five standalone objects appear with object_type rule/default,
  verbatim source containing their create statements and 64-hex digests;
  chk_qty_positive does NOT appear as a procedural object (it is the
  structural check constraint)
- test: TestLive_ASERulesDefaults

## AC-APC-10 — bindings both ways (increment 3, B7)

- Given titles.title_id bound to title_idrule (column rule via domain),
  titles.type bound to typedflt and titles.pubdate bound to datedflt
  (column defaults via cdefault), and the committed fixture
  scripts/dev/ase-fixture-rulebind.sql (user type meta_code with
  meta_code_rule and meta_code_dflt bound)
- When CollectProcedural runs
- Then title_idrule carries a column binding {titles, title_id},
  typedflt and datedflt carry their column bindings, meta_code_rule and
  meta_code_dflt each carry a user_type binding {meta_code}, phonedflt
  carries its live-verified column binding {authors, phone}, and
  bindings are deterministically ordered; the fixture's unbound
  meta_unbound_dflt carries none
- test: TestLive_ASERulesDefaults
