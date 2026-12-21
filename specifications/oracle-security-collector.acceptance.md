# Oracle Security Collector — Acceptance (Increment 1)

Spec: [oracle-security-collector.md](oracle-security-collector.md)
Issue: Elevarq/Signals#1079

Live cases gate on `SIGNALS_ORACLE_DSN` with both fixtures applied.

## AC-OSEC-01 — grants, ownership, principals (INV-OSEC-01)

- Given the security fixture (role `ELEVARQ_APP_ROLE`, locked user
  `ELEVARQ_READER`, grants on `PATIENTS`, `ADMISSIONS`, `WARD_CENSUS`)
- When the security collector runs for ELEVARQ_MIGRATION as the app user
- Then grants include select on `PATIENTS`, insert on `ADMISSIONS` and
  execute on `WARD_CENSUS` to `ELEVARQ_APP_ROLE` (state grant, grantor
  `ELEVARQ_MIGRATION`); ownership shows `PATIENTS` (table) and
  `WARD_CENSUS` (function) owned by `ELEVARQ_MIGRATION`; principals
  classify `ELEVARQ_MIGRATION` as user and `ELEVARQ_APP_ROLE` as role;
  two consecutive collections are byte-identical
- test: TestLive_OracleSecurityFixture

## AC-OSEC-02 — membership limitation recorded honestly

- Given the app user cannot read `DBA_ROLE_PRIVS`
- When the collector runs
- Then the scope is `collected`, memberships are absent, and the status
  detail names the limitation (never a silent omission)
- test: TestLive_OracleSecurityMembershipLimitation

## AC-OSEC-03 — emitter: three areas in one verified document

- Given a live run of `cmd/oracle-collect`
- When the document is emitted
- Then all three areas pass the digest gate
- test: TestLive_OracleCollectCommand (strengthened to demand the third area)
