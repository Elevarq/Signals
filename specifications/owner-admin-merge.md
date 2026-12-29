# Owner-admin merge procedure (hardened canonical)

## Status

ACTIVE

## Purpose

`scripts/release-gates/owner-admin-merge.sh` is the ONE authoritative,
owner-executed procedure for merging a single-maintainer PR that branch
protection cannot admit normally (the sole code owner is also the PR author +
last pusher, so `require_code_owner_reviews` / `require_last_push_approval` are
unsatisfiable, and `enforce_admins` is true). It temporarily exempts admins,
merges the EXACT independently-accepted HEAD with a merge commit, and always
restores and verifies the complete protection configuration.

This spec folds the hardening of the twice-independently-accepted, successfully
executed standalone owner-merge script (the procedure of record for the Beta4
merges of #973/#977/#978/#980/#985; baseline sha256
`d1044a57c3a70b3e2f23a1c9b32823fd4db26ae6bfaf775873e484148763da72`) back into
the committed canonical, closing defects D1–D8 of #918 (D8 consolidated from
#995). The owner runs it; automation never does.

## Interfaces

Inputs (environment, all required unless noted):

| Parameter | Type | Constraints |
|-----------|------|-------------|
| `REPO` | string | `owner/name` |
| `PR` | string | PR number; the PR must be OPEN and based on `main` |
| `SHA` | string | the exact independently-accepted HEAD SHA |
| `ACCEPT_ID` | string | id of the independent acceptance artifact |
| `ACCEPT_TYPE` | string (optional) | `comment` (default; issue-comment id) or `review` (PR-review id) |
| `AUTH` | string | owner authorization statement naming SHA, reason, scope |

Output: exit 0 only after a successful merge with protection restored and
verified; a markdown audit record (every step timestamped) copied to
`$HOME/owner-admin-merge-audit-pr<PR>-<short-sha>.md`; non-zero exit on any
precondition or execution failure.

## Behaviors

- **Given** an OPEN PR on `main` whose HEAD equals the accepted SHA, every
  required check present + SUCCESS, an admin actor, and an acceptance artifact
  referencing the SHA with an ACCEPT verdict, **when** the owner runs the
  script, **then** it snapshots full protection, disables `enforce_admins`,
  merges with `--merge --admin --match-head-commit <SHA>`, restores
  `enforce_admins`, verifies the restored configuration equals the snapshot
  byte-for-byte (normalized), and exits 0.
- **Given** any precondition failure (non-admin actor, wrong PR state/base/HEAD,
  acceptance artifact not referencing the SHA or not recording ACCEPT, a
  required check missing or not SUCCESS), **when** the script runs, **then** it
  aborts BEFORE disabling `enforce_admins` — protection is never touched.
- **Given** an interrupt (INT/TERM) or any failure after the exemption opened,
  **when** the script exits, **then** the EXIT trap restores `enforce_admins`
  exactly once and verifies the complete restored configuration.

## Rules

- **OAM-R001 (D1 — admin merge):** the merge command is exactly
  `gh pr merge <PR> --repo <REPO> --merge --admin --match-head-commit <SHA>`.
  Without `--admin`, a BLOCKED PR (unsatisfiable code-owner review) is refused
  by `gh pr merge` and the merge never happens. Never `--squash`/`--rebase`
  (ancestry preserved). The accepted-HEAD binding (`--match-head-commit`) is
  mandatory.
- **OAM-R002 (D2 — complete restore verification):** the script snapshots the
  FULL protection object before any change; after restore it re-reads
  protection and compares it byte-for-byte to the snapshot (JSON normalized,
  volatile `url`/`contexts_url` fields stripped). Any difference logs
  `CRITICAL` with the snapshot paths. Verifying only `enforce_admins.enabled`
  is insufficient.
- **OAM-R003 (D3 — required contexts present AND green):** immediately before
  the exemption, every context in the captured
  `required_status_checks.contexts` MUST be PRESENT in the HEAD's status
  rollup AND be SUCCESS. A required context that never reported is an abort,
  not a pass. An empty required-contexts set is an abort (fail closed).
- **OAM-R004 (D4 — interrupt safety):** INT and TERM are trapped to exit
  (130/143), which fires the EXIT trap; the exemption window can never be left
  open on interrupt, and restore runs exactly once.
- **OAM-R005 (D5 — source-guard):** the script refuses to run when sourced
  (before any `set -euo pipefail` or trap can leak into the caller's shell).
- **OAM-R006 (D6 — admin precondition):** before touching protection the
  script asserts `repos/{REPO}.permissions.admin == true` for the
  authenticated actor; a non-admin actor aborts with protection untouched.
- **OAM-R007 (D7 — PR + acceptance preconditions):** before the exemption the
  script asserts: PR `state == OPEN`; `baseRefName == main`; live PR HEAD ==
  `SHA`; the acceptance artifact's body contains the exact `SHA` AND records
  an `ACCEPT` verdict; and the pre-change protection has
  `enforce_admins.enabled == true` (an unexpected starting state aborts).
- **OAM-R008 (D8 — acceptance-artifact type):** the acceptance artifact is
  read from `repos/{REPO}/issues/comments/{ACCEPT_ID}` when
  `ACCEPT_TYPE=comment` (default) or `repos/{REPO}/pulls/{PR}/reviews/{ACCEPT_ID}`
  when `ACCEPT_TYPE=review`; both paths verify the body per OAM-R007. Any
  other `ACCEPT_TYPE` value aborts.

## Invariants

- **INV-OAM-01:** `enforce_admins` is the ONLY protection setting the script
  ever mutates; everything else is read-only.
- **INV-OAM-02:** no mutation of protection happens before ALL preconditions
  (OAM-R003/R006/R007/R008) pass; every abort path leaves protection
  untouched.
- **INV-OAM-03:** every run emits a timestamped audit record regardless of
  outcome.

## Failure conditions

- Missing/empty required env parameter → immediate abort (set -u / `:?`).
- Non-admin actor, wrong PR state/base/HEAD, failed acceptance verification,
  missing/non-SUCCESS required context, unexpected `enforce_admins` starting
  state → abort BEFORE the exemption; protection untouched.
- Restore POST failure or post-restore configuration mismatch → loud
  WARNING/CRITICAL in the audit with the exact manual-restore command; never
  silent.

## Constraints

- Owner-executed only; never invoked by CI or automation.
- Requires `gh` (authenticated) and `python3`.
- The regression selftest (`scripts/release-gates/owner-admin-merge-test.sh`)
  drives the real script against a stub `gh`, so every rule is proven without
  touching a live repo.

## Traceability

Rules OAM-R001..R008 map to acceptance cases AC-OAM-01..AC-OAM-15 in
`specifications/owner-admin-merge.acceptance.md` and to
`scripts/release-gates/owner-admin-merge-test.sh`.
Matrix: `features/signals/traceability.md`.
