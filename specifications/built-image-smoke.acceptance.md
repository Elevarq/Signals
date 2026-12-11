# Acceptance Tests: Built-Image Smoke

## Feature

`specifications/built-image-smoke.md`

## Test Cases

### TC-BIS-01: Normal — built image produces a snapshot against real PostgreSQL

**Rule:** BIS-R001, BIS-R002, BIS-R003, BIS-R004 — happy path

**Scenario:** The image built from the current source is run against a
freshly seeded ephemeral PostgreSQL and completes a real cycle.

**Given:**
- A built Signals image loaded locally and referenced via
  `SIGNALS_SMOKE_IMAGE`.
- An ephemeral `postgres:16-alpine` seeded from `examples/init.sql`
  (non-superuser `signals` role + representative schema/data), with
  `pg_stat_statements` preloaded.

**When:**
- `bash scripts/smoke-built-image.sh` is run.

**Then:**
- The collector API `/health` returns success from inside the container.
- `signalsctl collect now --force` exits 0.
- `signalsctl export --output /data/snapshot.zip` exits 0.
- `snapshot.zip` is non-empty and (where `unzip` is available) contains
  `metadata.json` and a `collector_status.json` payload.
- The harness exits 0 and prints `smoke: PASSED`.

---

### TC-BIS-02: Boundary — snapshot must be non-empty and well-formed

**Rule:** BIS-R004 / BIS-B3 — boundary on the artifact of the run

**Scenario:** The cycle runs but the produced snapshot is empty or is
missing the required entries.

**Given:**
- A run that reaches the export step but yields a zero-byte snapshot, or a
  ZIP lacking `metadata.json` / `collector_status.json`.

**When:**
- The harness performs its snapshot assertions.

**Then:**
- The harness exits 1 with a message naming the missing/empty artifact.
- No "PASSED" line is printed.

---

### TC-BIS-03: Invalid — no image reference supplied

**Rule:** BIS-R001 — misuse guard

**Scenario:** The harness is invoked without an image to smoke.

**Given:**
- Neither `$1` nor `$SIGNALS_SMOKE_IMAGE` is set.

**When:**
- `bash scripts/smoke-built-image.sh` is run.

**Then:**
- The harness exits 2 with a usage message; no containers are started.

---

### TC-BIS-04: Failure — broken artifact blocks publish

**Rule:** BIS-R006, BIS-INV1 / BIS-B2 — release gate

**Scenario:** The built image's entrypoint/binary/permissions are broken
so the API never becomes healthy or a collection cannot complete.

**Given:**
- An image under test whose runtime is broken (e.g. wrong entrypoint,
  missing binary, or `/data` not writable by the non-root user).

**When:**
- The smoke runs as the release `built-image-smoke` job.

**Then:**
- The harness exits 1 (container logs tailed for diagnosis).
- The `publish` job — which `needs: built-image-smoke` — does not run, so
  the broken image is not published.

---

### TC-BIS-05: Invariant — cleanup on every exit

**Rule:** BIS-R007

**Scenario:** The harness is run to completion or fails partway.

**Given:**
- Any run (success or failure).

**When:**
- The harness exits for any reason.

**Then:**
- The PostgreSQL and Signals containers, the smoke Docker network, and the
  temp working directory it created are removed.

---

### TC-BIS-06: Normal — built image reports its injected release version

**Rule:** BIS-R008, BIS-INV3 — release-identity gate (#951)

**Scenario:** The image is built with the `VERSION` build-arg set (as the
release and PR builds do), so the baked binary self-identifies correctly.

**Given:**
- An image built with `--build-arg VERSION=ci-smoke` (the ci.yml BIS build),
  run and healthy.
- `SIGNALS_SMOKE_EXPECT_VERSION=ci-smoke` in the harness environment.

**When:**
- The harness runs `signalsctl version` inside the container
  (format: `signalsctl <version> (<commit>) built <date>`), inspects the OCI
  image label, and (after export) reads the snapshot `metadata.json` and the
  signed `manifest.json`.

**Then:**
- Every in-image identity surface reports `ci-smoke` (and none reports `dev`
  or `unknown`): the CLI, the OCI label
  `org.opencontainers.image.version`, `metadata.json` `signals_version`, and
  the Ed25519-signed `manifest.json` `signals_version`.
- All surfaces agree with the CLI-reported value (no cross-surface drift).
- The harness proceeds to the collect → export assertions and exits 0.

---

### TC-BIS-07: Failure (negative) — built image reports the un-injected `dev` fallback

**Rule:** BIS-R008, BIS-INV3 — the exact candidate #7 defect

**Scenario:** The image is built WITHOUT the `VERSION` build-arg (the #951
regression: the staged build omitted `build-args`), so the baked binary
reports the compile-time `dev`/`unknown` fallback.

**Given:**
- An image built with no `VERSION` build-arg → `signalsctl version` reports
  `signalsctl dev (unknown) built unknown`.

**When:**
- The harness runs its release-identity assertion.

**Then:**
- The harness exits 1 naming the offending value
  (`un-injected version 'dev'`), before the collect/export steps.
- No "PASSED" line is printed; the `publish`/promotion path is blocked.
- Had this gate existed, candidate #7 (`signals_version:"dev"` baked and
  signed into every snapshot manifest) would have failed qualification.
