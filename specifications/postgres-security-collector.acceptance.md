# PostgreSQL Security Collector — Acceptance (Increment 1)

Spec: [postgres-security-collector.md](postgres-security-collector.md)
Issue: Elevarq/Signals#1109

Live cases gate on `SIGNALS_PG_DSN` with the fixture applied.

## AC-PGS-01 — grants, ownership, principals, membership (INV-PGS-01)

- Given the fixture (roles `elevarq_app`/`elevarq_reader`, grants on
  `patients`, `admissions`, `ward_census`)
- When the security collector runs for `elevarq_fixture`
- Then grants include select on `patients` and insert on `admissions` to
  `elevarq_app` (state grant, grantor resolved) and execute on
  `ward_census`; ownership shows `patients` (table) and `ward_census`
  (function) owned by `postgres`; principals include `elevarq_app` (role)
  and `elevarq_reader` (login); the membership edge
  `elevarq_reader -> elevarq_app` is present; two consecutive collections
  are byte-identical
- test: TestLive_PGSecurityFixture

## AC-PGS-02 — emitter: three areas in one verified document

- Given a live run of `cmd/pg-collect`
- When the document is emitted
- Then structural-catalog, procedural-source and security-ownership all
  pass the digest gate
- test: TestLive_PGCollectCommand (strengthened to demand the third area)
