# Acceptance — Migration-Evidence Snapshot Emitter (#1085)

Spec: `migration-evidence-emitter.md`. Builder tests are untagged and run in CI.

```yaml
- id: AC-EMT-01            # normal — deterministic complete document
  ref: [EMT-R001, EMT-R002, B1]
  given: a manifest and a structural area built from sample content
  when: BuildDocument runs twice
  then: byte-identical output; the area entry carries status, schema version,
        digest, item count and payload; metadata.kind is migration-evidence
  test: TestBuildDocument_DeterministicComplete

- id: AC-EMT-02            # invalid — missing engine or empty areas refused
  ref: [EMT-R001, B2]
  given: a manifest without engine, and separately an empty area map
  when: BuildDocument runs
  then: both return errors and no document
  test: TestBuildDocument_InvalidInput

- id: AC-EMT-03            # boundary — kind is builder-owned
  ref: [EMT-R001, B3]
  given: a manifest with kind set to operational
  when: BuildDocument runs
  then: the emitted document's kind is migration-evidence
  test: TestBuildDocument_KindOwned
```

```yaml
- id: AC-EMT-04            # invalid — password only from the environment
  ref: [EMT-R003]
  given: ase-collect invoked without SIGNALS_ASE_PASSWORD set (and no password flag exists)
  when: run executes
  then: non-zero exit, stderr names the required variable, stdout stays empty,
        and no connection is attempted
  test: TestASECollectCmd_RequiresEnvPassword

- id: AC-EMT-05            # failure — collector error exit contract
  ref: [EMT-R001]
  given: SIGNALS_ASE_PASSWORD set but the server unreachable (closed port)
  when: run executes
  then: non-zero exit, connection reason on stderr, no document on stdout
  test: TestASECollectCmd_CollectorFailure
```
