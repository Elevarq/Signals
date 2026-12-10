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
```
