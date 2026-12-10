# API Health, Readiness & Collection-Health — Acceptance Cases

Derived from `specifications/api-health-endpoints.md` (#442 refined by #922).

---

### TC-HLTH-01: fresh install, zero targets → Ready (normal)

**Rule:** HLTH-R002, INV-HLTH-01

**Given:** a freshly-initialized daemon (store operational, instance identity
established, collector subsystem wired) with **zero configured targets**.

**When:** `GET /readyz`.

**Then:** `200` ready.

  test: TestReadyz_ZeroTargetsReady

**Expected Result:** Pass when a target-less operational daemon is Ready.

---

### TC-HLTH-02: configured targets, before the first collection → Ready (boundary)

**Rule:** HLTH-R002, INV-HLTH-01

**Given:** an operational daemon with ≥1 configured target and **no collection
cycle persisted yet**.

**When:** `GET /readyz`.

**Then:** `200` ready — readiness does not wait for a first collection.

  test: TestReadyz_ConfiguredTargetsPreCollectionReady

**Expected Result:** Pass when a pending first collection does not block Ready.

---

### TC-HLTH-03: unreachable target database → Ready (readiness independent of target reachability)

**Rule:** HLTH-R002, INV-HLTH-01, HLTH-R004

**Given:** an operational daemon whose configured target database is unreachable.

**When:** `GET /readyz`.

**Then:** `200` ready (the daemon itself is operational); the unreachable
target's failing status is observable via `/status`, not `/readyz`.

  test: TestReadyz_ConfiguredTargetsPreCollectionReady

**Expected Result:** Pass when target unreachability never affects `/readyz`; the
per-target failure surfaces in `/status` / G3 evidence.

---

### TC-HLTH-04: mixed healthy + unhealthy targets → Ready; per-target health in /status (normal)

**Rule:** HLTH-R002, HLTH-R004

**Given:** an operational daemon with one healthy and one failing target.

**When:** `GET /readyz` and `GET /status`.

**Then:** `/readyz` is `200`; `/status` lists each enabled target with its
`last_collected` / last error — one unhealthy target does not mark the whole
daemon not-ready.

  test: TestStatus_ReflectsPerTargetCollectionHealth

**Expected Result:** Pass when readiness stays 200 and collection health is
per-target in `/status`.

---

### TC-HLTH-05: successful collection → still Ready; /status shows the snapshot (normal)

**Rule:** HLTH-R004, HLTH-R005, INV-HLTH-03

**Given:** an operational daemon that has persisted ≥1 snapshot from a target.

**When:** `GET /readyz` and `GET /status`.

**Then:** `/readyz` is `200` (as it was before the collection too); `/status`
reports the persisted snapshot count > 0. Collection success is evidenced by
`/status` (and the signed G3 evidence), distinct from readiness.

  test: TestStatus_ReflectsSuccessfulCollection

**Expected Result:** Pass when collection success is observable separately from
readiness.

---

### TC-HLTH-06: internal store failure → Not Ready (failure)

**Rule:** HLTH-R003, INV-HLTH-02

**Given:** an operational daemon whose internal store then becomes unreachable
(wedged/closed).

**When:** `GET /readyz`.

**Then:** `503` with `reason: store_unreachable`.

  test: TestReadyz_StoreFailureNotReady

**Expected Result:** Pass when a broken store keeps the daemon out of readiness.

---

### TC-HLTH-07: restart with persistent state → Ready after re-init (normal)

**Rule:** HLTH-R002, INV-HLTH-02

**Given:** a daemon restarted against an existing persistent store (instance
identity already established, zero or more targets).

**When:** the store is reopened and `GET /readyz`.

**Then:** `200` ready — persistent state is honoured and the instance is Ready
without needing a fresh collection.

  test: TestReadyz_RestartPersistentStateReady

**Expected Result:** Pass when a restarted instance with persistent state is
Ready.

---

### TC-HLTH-08: incomplete initialization → Not Ready (boundary)

**Rule:** HLTH-R003, INV-HLTH-02

**Given:** a store that is reachable but whose instance identity has not yet been
established (initialization incomplete).

**When:** `GET /readyz`.

**Then:** `503` with `reason: initializing`.

  test: TestReadyz_InitializingNotReady

**Expected Result:** Pass when incomplete init keeps the daemon not-ready.

---

### TC-HLTH-09: real Helm install becomes Ready — with and without preconfigured targets (integration)

**Rule:** HLTH-R002, INV-HLTH-01

**Given:** the candidate chart installed into a real cluster (G4), once with no
target configured and once with a preconfigured target.

**When:** the readiness probe is evaluated.

**Then:** the pod becomes Ready in **both** cases (readiness does not require a
target or a collection).

**Verified by:** the G4 real-Helm-install qualification gate
(`scripts/release-gates/ci-infra/provision-k8s.sh`), exercised both target-less
and with a target.

**Expected Result:** Pass when both installs reach Ready.

---

### TC-HLTH-10: collection acceptance is asserted separately from readiness (integration)

**Rule:** HLTH-R005, INV-HLTH-03

**Given:** the candidate under G1–G6 qualification.

**When:** qualification evaluates collection.

**Then:** successful collection (≥1 persisted snapshot from a real target,
mandatory collectors `success`) is asserted **explicitly** via the signed G3
evidence — a green readiness probe is never accepted as collection evidence.

**Verified by:** the G3 independent per-leg verdict (mandatory collectors +
snapshot_count) + the G4 collection assertion.

**Expected Result:** Pass when collection is proven independently of readiness.
