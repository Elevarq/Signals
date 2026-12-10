# API Health, Readiness & Collection-Health Endpoints — Behavioral Specification

## Status

ACTIVE

Spec version: 1.0
Issues: [Elevarq/Signals#442](https://github.com/Elevarq/Signals/issues/442)
(original `/livez`+`/readyz` split), [Elevarq/Signals#922](https://github.com/Elevarq/Signals/issues/922)
(this refinement: separate service readiness from collection health)

## Purpose

The Signals daemon exposes three distinct, auth-exempt probe surfaces plus an
authenticated collection-health surface. #442 introduced `/livez` + `/readyz` but
tied `/readyz` to collection (200 only after ≥1 persisted snapshot). That
conflated **service readiness** with **collection health**: a correctly-running
daemon with zero configured targets (the chart default), a pending first
collection, or temporarily-unreachable target databases could never become Ready,
so a default `helm install --wait` timed out and a healthy instance looked broken
(#922).

This spec separates the two concerns:

- **`/livez`** — process liveness. The process is up.
- **`/readyz`** — **service readiness**: the daemon finished initialization, its
  internal store is operational, and its API + collector subsystems are ready to
  operate. It is NOT a function of targets, collection progress, or external
  database reachability.
- **Collection health** — independently observable, per target: whether targets
  are configured, when each last collected, the most recent per-target error, and
  how many snapshots exist. Surfaced by the existing authenticated **`/status`**
  endpoint (and the Prometheus `/metrics` gauges) — no new endpoint is added.

Readiness answers "can this instance serve and operate?"; collection health
answers "is it successfully collecting from its targets?". The release
qualification asserts the latter **explicitly and separately** — readiness alone
never satisfies collection acceptance.

## Interfaces

- `GET /livez` — auth-exempt; always `200` while the process serves.
- `GET /readyz` — auth-exempt; `200` when ready, `503` with a machine-readable
  `reason` when not.
- `GET /health` — auth-exempt back-compat alias of `/livez` (always `200`).
- `GET /status` — authenticated; per-target collection health (enabled targets,
  `last_collected`, last error, snapshot count, instance id).

## Rules

- **HLTH-R001** — `/livez` (and the `/health` alias) report process liveness:
  `200` whenever the HTTP server is serving. They do not reflect store, target,
  or collection state.
- **HLTH-R002** — `/readyz` returns `200` **iff** all service-readiness
  conditions hold: (a) the internal store is operational (a store query
  succeeds); (b) initialization is complete (the instance identity has been
  established); (c) the collector subsystem is wired and ready to operate. It is
  evaluated **independently of**: the number of configured targets (including
  zero), whether any collection cycle has run yet, and whether any target
  database is currently reachable.
- **HLTH-R003** — `/readyz` returns `503` with a specific `reason` when a
  service-readiness condition fails: `store_unreachable` (store query errors),
  `initializing` (instance identity not yet established), or
  `collector_unavailable` (collector subsystem not wired). A failed internal
  subsystem, a wedged store, or incomplete initialization MUST keep the instance
  out of readiness.
- **HLTH-R004** — Collection health is observable independently of `/readyz` via
  `/status`: it lists enabled targets, each target's `last_collected` and most
  recent error (present only when the latest cycle failed), and the snapshot
  count. Zero targets, a pending first collection, and unreachable targets are
  reflected here, never in `/readyz`. (Reuses the existing endpoint — no API
  expansion.)
- **HLTH-R005** — Release qualification (G1–G6) MUST assert **successful
  collection** explicitly (≥1 persisted snapshot from a real target, verified via
  the signed G3 evidence / `/status`), as a check distinct from the readiness
  probe. A green readiness probe MUST NOT be accepted as evidence of collection.

## Invariants

- **INV-HLTH-01** — `/readyz` never depends on target count, collection progress,
  or external-database reachability; only on the daemon's own operability
  (store + initialization + subsystems).
- **INV-HLTH-02** — A broken store, incomplete initialization, or an unwired
  collector subsystem always yields a non-200 `/readyz`.
- **INV-HLTH-03** — Readiness and collection acceptance are distinct gates;
  neither substitutes for the other.

## Failure conditions

| Trigger | `/readyz` |
|---|---|
| Store query errors (wedged/closed store) | `503 store_unreachable` |
| Instance identity not yet established | `503 initializing` |
| Collector subsystem not wired | `503 collector_unavailable` |
| Zero configured targets | `200` (ready — not a failure) |
| Targets configured, no collection yet | `200` (ready — collection pending, see `/status`) |
| Target database unreachable | `200` (ready — target health in `/status`) |

## Non-functional requirements

- **Cheap + auth-exempt** — the probes perform a single store query at most; no
  external connections; no authentication (loopback + the probe paths).
- **Deterministic** — `/readyz` depends only on local daemon state, so it is
  stable regardless of target availability.

## Traceability

See `features/signals/traceability.md` (HLTH-R001..R005).
