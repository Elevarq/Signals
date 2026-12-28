# Sybase ASE Security Collector — Acceptance (Increment 1)

Spec: [sybase-ase-security-collector.md](sybase-ase-security-collector.md)
Issue: Elevarq/Signals#1087

Live cases gate on `SIGNALS_ASE_DSN` with
`scripts/dev/ase-fixture-security.sql` applied to pubs2.

## AC-SEC-01 — principals, memberships, grants, ownership (INV-SEC-01)

- Given pubs2 with the security fixture (group `accounting`; grants on
  `titles`, `sales`, `byroyalty`)
- When the security collector runs
- Then principals include `dbo` (user), `public` (group) and `accounting`
  (group); grants include update on `titles` to `accounting` (a right `public` does not already hold — ASE absorbs redundant grants) and execute on
  `byroyalty` to `public`, each with state `grant` and a resolved grantor;
  ownership shows `titles` (table) and `byroyalty` (procedure) owned by
  `dbo`; two consecutive collections are byte-identical
- test: TestLive_ASESecurityFixture

## AC-SEC-02 — unknown action codes preserved (INV-SEC-02)

- Given pubs2's installed guest grants (action codes beyond the named set,
  e.g. decrypt/transfer)
- When the collector runs
- Then those rows appear with privilege `action-<n>` — present and
  attributable, never dropped
- test: TestLive_ASESecurityUnknownActions

## AC-SEC-03 — emitter: three areas in one document

- Given a live run of `cmd/ase-collect`
- When the document is emitted
- Then structural-catalog, procedural-source and security-ownership all
  pass the digest gate
- test: TestLive_ASECollectThreeAreas

## AC-SEC-04 — aliases (increment 2, #1098)

- Given the committed fixture scripts/dev/ase-fixture-parity2.sql
  (lowpriv aliased to dbo in pubs2)
- When CollectSecurity runs
- Then the pubs2 scope carries alias {lowpriv, dbo}; privtest carries
  none
- test: TestLive_ASEUserMessagesAndParity
