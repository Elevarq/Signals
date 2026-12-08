# Acceptance — Onboarding guided flow (#870)

Spec: `onboarding-guided-flow.md`. Tests:
`cmd/signalsctl/add_target_test.go` (DSN parse + engine/port inference),
`cmd/signalsctl/print_grant_test.go` (grant SQL + no superuser),
`cmd/signalsctl/target_id_resolve_test.go` (name -> id resolution).

```yaml
- id: AC-OGF-01            # normal — URL DSN, default port inferred
  ref: [OGF-R001, B1]
  given: a postgres:// URL DSN with no explicit port
  when: add-target parses it
  then: engine is PostgreSQL and port defaults to 5432; host/dbname/user parsed
  test: TestAddTarget_URLDSNInfersEngineAndDefaultPort

- id: AC-OGF-02            # normal — keyword DSN parsed
  ref: [OGF-R001, B1]
  given: a keyword DSN "host=db dbname=app user=mon"
  when: add-target parses it
  then: fields map to the guided-connect options; port defaults to 5432
  test: TestAddTarget_KeywordDSNParsed

- id: AC-OGF-03            # invalid — unparseable / non-PG DSN is a usage error
  ref: [OGF-R001, FC]
  given: a DSN with a non-postgres scheme (e.g. mysql://...)
  when: add-target parses it
  then: a usage error naming the supported engine; no connection attempted
  test: TestAddTarget_NonPostgresSchemeIsUsageError

- id: AC-OGF-04            # normal — grant SQL, least-priv, no superuser
  ref: [OGF-R003, B2, INV-OGF-02]
  given: print-grant with the default engine and role
  when: it runs
  then: output contains CREATE ROLE + GRANT pg_monitor and never SUPERUSER
  test: TestPrintGrant_PostgresLeastPrivNoSuperuser

- id: AC-OGF-05            # boundary — custom role name flows through
  ref: [OGF-R003]
  given: print-grant --role observer
  when: it runs
  then: the emitted SQL names role "observer"
  test: TestPrintGrant_CustomRoleName

- id: AC-OGF-06            # invalid — unsupported engine is a usage error
  ref: [OGF-R004, FC]
  given: print-grant --engine mysql
  when: it runs
  then: a usage error naming the supported engine set (postgresql)
  test: TestPrintGrant_UnsupportedEngineIsUsageError

- id: AC-OGF-07            # normal — --target-id resolves a name to its id
  ref: [OGF-R005, OGF-R006, B3]
  given: targets {1: localdb, 2: other} from /status
  when: resolving --target-id "localdb"
  then: it resolves to id 1
  test: TestResolveTargetID_NameResolvesToID

- id: AC-OGF-08            # normal — numeric --target-id used verbatim
  ref: [OGF-R005, OGF-R006]
  given: --target-id "2"
  when: resolving
  then: it is used as id 2 without a name lookup
  test: TestResolveTargetID_NumericUsedVerbatim

- id: AC-OGF-09            # invalid — unknown name is a usage error listing names
  ref: [OGF-R005, B4, FC]
  given: --target-id "nope" with targets {localdb, other}
  when: resolving
  then: a usage error listing the known names; no export issued
  test: TestResolveTargetID_UnknownNameIsUsageError
```
