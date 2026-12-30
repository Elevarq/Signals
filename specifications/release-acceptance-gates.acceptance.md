# Acceptance Tests: Release Acceptance Gates

## Feature

`specifications/release-acceptance-gates.md`

```yaml
- id: AC-RAG-01            # normal — lineage accepts a baseline descendant
  ref: [RAG-R001]
  given: a candidate commit descended from the recovery baseline db45491
  when: check-lineage.sh runs against it
  then: it exits 0 (accepted)
  test: TestReleaseGate_LineageAcceptsDescendant

- id: AC-RAG-02            # failure — lineage rejects a pre-baseline commit
  ref: [RAG-R001]
  given: a commit strictly before the recovery baseline (0ab1d4a)
  when: check-lineage.sh runs against it
  then: it exits non-zero (rejected)
  test: TestReleaseGate_LineageRejectsPreBaseline

- id: AC-RAG-03            # normal — digest validator accepts a pinned digest
  ref: [RAG-R002]
  given: a pinned <ref>@sha256:<64-hex> artifact digest
  when: validate-digest.sh runs
  then: it exits 0 (bound)
  test: TestReleaseGate_DigestAcceptsPinned

- id: AC-RAG-04            # failure — empty/tag/malformed digests are rejected
  ref: [RAG-R002, RAG-R004]
  given: an empty, floating-tag, or truncated/malformed digest
  when: validate-digest.sh runs
  then: it exits non-zero (immediate rejection)
  test: TestReleaseGate_DigestRejectsInvalid

- id: AC-RAG-05            # failure — install/storage gates fail closed
  ref: [RAG-R003]
  given: no candidate digest and no reviewer runner
  when: the G4 install and G5 storage gates run
  then: each exits non-zero (fail closed, never a pass)
  test: TestReleaseGate_InstallStorageFailClosed

- id: AC-RAG-06            # normal — canonical inventory anchored in the spec
  ref: [RAG-R007]
  given: the gate-inventory block in release-acceptance-gates.md and the real workflows
  when: the enforcement audit derives both canonical sets from the spec block
  then: spec == MANDATORY_GATES and every merge acceptance is a ci.yml job + ci-gate dependency
  test: TestGateInventoryDeclaredInSpec, TestReleaseEnforcementContract

- id: AC-RAG-07            # failure — missing/malformed/empty inventory fails closed
  ref: [RAG-R007, RAG-R003]
  given: a spec with no gate-inventory block, an unterminated block, a missing or empty key, an unknown key, or a duplicate key
  when: the inventory is parsed
  then: parsing errors (never a silently-empty canonical set) and the enforcement audit fails loudly
  test: TestGateInventoryParserFailsClosed

- id: AC-RAG-08            # invalid — one-sided drift in either direction reds the audit
  ref: [RAG-R007, RAG-R005]
  given: a gate removed from the spec block but not MANDATORY_GATES, or vice versa
  when: the enforcement audit runs
  then: the audit fails (unexpected gate / missing required gate); a two-sided deletion requires a visible spec edit
  test: TestReleaseEnforcementContract (mutation-verified both directions, #982)
```

### Release inputs and shipped assets

- AC-RAG-09. Exercise the owner check with a disposable fixture key. Require
  rejection on wrong branch, unexpected descendant, mismatch with checkout
  or main, missing/expired signature, wrong key, operation, run, attempt,
  version or build, and absent or unsuccessful CI. Reject private approval
  for promotion. Verify the original signed staging run independently.
- AC-RAG-10. Run the packaged guide against the pulled image. Reject a
  replaced kit member, wrong running image, absent archive or unrecognized
  historical failure. Reuse the two-identity guide and storage assertions.
- AC-RAG-11. Compare the shipped module names and versions, licenses and
  attribution texts. Reject missing notices and upstream version drift.
