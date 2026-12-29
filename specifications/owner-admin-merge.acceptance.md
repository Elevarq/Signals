# Acceptance cases — owner-admin merge procedure (hardened canonical)

## Status

ACTIVE

Spec: `specifications/owner-admin-merge.md` (OAM-R001..R008, #918/#995).
Test: `scripts/release-gates/owner-admin-merge-test.sh` (stub `gh`; the real
script runs unmodified; every case asserts observable behavior — recorded gh
calls, exit codes, audit content — never script internals).

```yaml
- id: AC-OAM-01            # normal — happy path, comment acceptance
  ref: [OAM-R001, OAM-R002, OAM-R007]
  given: an OPEN main-based PR at the accepted SHA, admin actor, all required checks SUCCESS, a comment acceptance referencing the SHA with ACCEPT
  when: the script runs
  then: enforce_admins is deleted then restored (exactly one DELETE, one POST, in that order), the merge runs with --merge --admin --match-head-commit <SHA>, restored protection verifies equal, exit 0; the audit record exists non-empty under $HOME
  test: owner-admin-merge-test.sh case happy-comment

- id: AC-OAM-02            # normal — D8 review acceptance artifact
  ref: [OAM-R008]
  given: the same happy state with ACCEPT_TYPE=review and a PR-review acceptance artifact
  when: the script runs
  then: the acceptance is read from pulls/<PR>/reviews/<id>, verified for SHA + ACCEPT, and the merge proceeds as in AC-OAM-01
  test: owner-admin-merge-test.sh case happy-review

- id: AC-OAM-03            # failure — D6 non-admin actor
  ref: [OAM-R006]
  given: the actor's repo permissions.admin is false
  when: the script runs
  then: abort non-zero BEFORE any protection mutation (no DELETE recorded); the audit record exists non-empty under $HOME (INV-OAM-03 holds on aborts too)
  test: owner-admin-merge-test.sh case non-admin

- id: AC-OAM-04            # invalid — D7 PR not OPEN
  ref: [OAM-R007]
  given: the PR state is MERGED
  when: the script runs
  then: abort non-zero, protection untouched
  test: owner-admin-merge-test.sh case closed-pr

- id: AC-OAM-05            # invalid — D7 wrong base
  ref: [OAM-R007]
  given: the PR base is not main
  when: the script runs
  then: abort non-zero, protection untouched
  test: owner-admin-merge-test.sh case wrong-base

- id: AC-OAM-06            # invalid — D7 HEAD moved
  ref: [OAM-R007]
  given: the live PR HEAD differs from the accepted SHA
  when: the script runs
  then: abort non-zero, protection untouched
  test: owner-admin-merge-test.sh case head-moved

- id: AC-OAM-07            # failure — D7 acceptance does not bind the SHA / no ACCEPT
  ref: [OAM-R007, OAM-R008]
  given: an acceptance artifact missing the exact SHA, or missing an ACCEPT verdict
  when: the script runs
  then: abort non-zero, protection untouched (both sub-cases)
  test: owner-admin-merge-test.sh cases accept-no-sha, accept-no-verdict

- id: AC-OAM-08            # failure — D3 required context missing or not SUCCESS
  ref: [OAM-R003]
  given: a context in required_status_checks.contexts absent from the HEAD rollup (or present but FAILURE)
  when: the script runs
  then: abort non-zero AFTER the snapshot but BEFORE the exemption (no DELETE recorded)
  test: owner-admin-merge-test.sh cases required-missing, required-failed

- id: AC-OAM-09            # failure — D2 restored config differs
  ref: [OAM-R002]
  given: a happy-path run where the post-restore protection re-read returns a config differing from the snapshot
  when: the script finishes
  then: the audit logs CRITICAL naming the mismatch; the difference is never silent
  test: owner-admin-merge-test.sh case restore-drift

- id: AC-OAM-10            # failure — D4 TERM during the exempt window
  ref: [OAM-R004]
  given: a run interrupted by SIGTERM while the exemption is open (stub merge hangs)
  when: the signal is delivered
  then: the script exits 143 and the EXIT trap restores enforce_admins exactly once (exactly one POST recorded)
  test: owner-admin-merge-test.sh case term-restores

- id: AC-OAM-11            # invalid — D5 sourced invocation refused
  ref: [OAM-R005]
  given: the script is sourced instead of executed
  when: sourcing returns
  then: it refuses with an error and performs no gh calls
  test: owner-admin-merge-test.sh case source-guard

- id: AC-OAM-12            # invalid — D8 unknown ACCEPT_TYPE
  ref: [OAM-R008]
  given: ACCEPT_TYPE=signedletter
  when: the script runs
  then: abort non-zero, protection untouched
  test: owner-admin-merge-test.sh case bad-accept-type

- id: AC-OAM-13            # invalid — D7 unexpected starting state
  ref: [OAM-R007]
  given: pre-change protection with enforce_admins.enabled == false
  when: the script runs
  then: abort non-zero, no DELETE recorded (never "restore" a state it did not create)
  test: owner-admin-merge-test.sh case enforce-already-off

- id: AC-OAM-14            # boundary — D3 empty required-contexts set
  ref: [OAM-R003]
  given: captured protection whose required_status_checks.contexts is empty
  when: the script runs
  then: abort non-zero before the exemption (fail closed; an empty gate set is never a pass)
  test: owner-admin-merge-test.sh case required-empty

- id: AC-OAM-15            # boundary — D2 normalization tolerates volatile URL churn
  ref: [OAM-R002]
  given: a happy-path run where the post-restore re-read differs ONLY in url/contexts_url field values
  when: the script finishes
  then: exit 0 with the restore verified equal and NO CRITICAL logged (volatile fields are stripped before compare)
  test: owner-admin-merge-test.sh case restore-url-churn
```
