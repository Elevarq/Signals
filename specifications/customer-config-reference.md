# Customer Configuration Reference

## Status

ACTIVE

## Purpose

`deploy/standalone/CONFIGURATION.md` is the authoritative customer-facing
configuration reference for Signals 2.0 (#1008, premise updated 2026-12-30;
parent #1006). It documents `config.yaml` — the complete customer surface per
the approved #1014 facade architecture (customer-config-facade.md) — so a
customer can author a correct configuration for every supported engine from
the reference alone, without understanding internal configuration
architecture. Verification baseline: v2.0.0-beta.7; re-verify against the
final Signals 2.0 release candidate before release acceptance.

This spec governs the *documentation contract*: the reference must stay
mechanically consistent with the shipped facade implementation so a config
change cannot silently invalidate it. It adds no product behavior and no
configuration architecture; the facade itself is governed by
customer-config-facade.md (CCF-R*), strict loading by config-strict-loading.md
(CFG-R001), engine defaults by engine-connection-defaults.md (ECONN-R*).

## Interfaces

- Input: `deploy/standalone/CONFIGURATION.md` (the reference) and the facade
  schema structs in `internal/config/customer.go` (`customerConfig`,
  `customerDefaults`, `customerDatabase`).
- Enforcement: `internal/config/customer_reference_test.go`, running in the
  ordinary `go test ./...` pyramid (CI `test` job — no new lane).

## Rules

- **CCR-R001 (two-way field consistency):** every `yaml` tag reachable from
  `customerConfig` (top-level, `defaults.*`, `databases[].*`) MUST be
  documented as a field row inside the reference's machine-checked,
  per-section marker-delimited tables
  (`<!-- ccr:fields:<top|defaults|databases>:start -->` /
  `<!-- ccr:fields:<top|defaults|databases>:end -->`), and every field row
  inside those markers MUST name a yaml tag
  that exists in the corresponding facade struct. A facade field added without
  documentation, or a documented field that no longer exists, reds the guard.
- **CCR-R002 (examples load through the real loader):** every ````yaml`
  fenced block in the reference, plus the shipped starter
  `deploy/standalone/config.yaml`, MUST parse and validate through the full
  daemon path — `loadCustomerConfig` (CFG-R001/CCF-R006 unknown-field
  rejection, required-field validation, mount-overlap and contradiction
  checks) followed by default resolution and `ValidateStrict` (engine
  membership, PostgreSQL database-required, auth-method coherence) — with
  zero hard errors. Non-example snippets (error-message illustrations,
  advanced-schema fragments) use non-`yaml` fences and are not loaded. The
  guard is non-vacuous: it requires at least one example per supported engine
  (`SupportedEngines`), at least one multi-target example, and at least eight
  examples total.
- **CCR-R003 (no secrets, structurally):** examples carry placeholder
  identifiers only. The facade has no password/secret field by design
  (INV-CCF-02); the reference MUST NOT document or exemplify a `password:`
  key, and credential material appears only as reference names
  (`credential:`), environment-variable names (`password_env:`), or secret
  manager references (`secret_ref:`).
- **CCR-R004 (separation of concerns):** the reference contains no
  installation steps (no `docker compose` command lines — INSTALL.md's
  domain, whose <=100-line budget `TestStandaloneInstallInputs` enforces and
  this deliverable must not break) and no GRANT/verification SQL — no
  `GRANT ` statement text (DATABASES.md's domain). It cross-references both.
- **CCR-R005 (facade-first boundary):** internal advanced-schema keys appear
  only inside the boundary section delimited by
  `<!-- ccr:advanced:start -->` / `<!-- ccr:advanced:end -->`. Mechanically:
  outside those markers the reference MUST NOT mention the advanced-schema
  top-level keys as config keys (`` `signals:` ``, `` `api:` ``,
  `` `targets:` ``, `` `database:` ``); mentioning the *filename*
  `signals.yaml` (discovery, boundary prose) is allowed anywhere. The
  boundary section states that manual `signals.yaml` editing is NOT normal
  customer behavior; supported advanced needs are expressed via documented
  environment variables. Scenarios that would force a customer to hand-edit
  internal fields are facade completeness gaps tracked as linked issues,
  never documented as routine procedure.

## Invariants

- **INV-CCR-01** — the reference and the facade implementation cannot drift
  silently: CCR-R001/R002 run in the mandatory test pyramid on every change.
- **INV-CCR-02** — no example in the reference contains secret material; all
  credentials are placeholders or indirections.

## Failure conditions

- Facade struct gains/renames/removes a field without a matching reference
  edit → `TestCustomerReferenceFieldConsistency` fails naming the field.
- A reference example stops loading (schema or validation change) →
  `TestCustomerReferenceExamplesLoad` fails with the loader's own error.
- A `password:` key or a `docker compose` command line enters the reference →
  the respective guard fails.

## Constraints

- Documentation-only deliverable: no new product functionality, no new
  configuration fields, no Signals 2.0 scope change (#1008 owner decision
  2026-12-30).
- INSTALL.md is not modified (it sits at its exact 100-line budget).

## Traceability

Acceptance cases: customer-config-reference.acceptance.md (TC-CCR-01..05).
Tests: `internal/config/customer_reference_test.go`.
