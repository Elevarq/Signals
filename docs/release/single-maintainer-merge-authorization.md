# Merge authorization procedure for a single-maintainer repo

STATUS: PREPARED (owner-authorized procedure) — nothing here is applied by the
assistant; every protection edit and the merge are **owner-admin** actions.
Branch protection is currently unchanged. This gives the owner two paths to merge
PR #902 (and future single-maintainer releases): **Option A** (add a second code
owner — the durable fix, no protection change ever) and **Option B** (a
controlled owner-admin merge via a temporary, immediately-reverted
`enforce_admins` toggle — no *permanent* weakening). The blocker: the sole code
owner (`@fheikens`) is also the PR author + last pusher and cannot satisfy
`require_code_owner_reviews` + `require_last_push_approval`, and `enforce_admins:
true` blocks a plain admin merge (see the verified protection snapshot below and
the #889/#902 merge-blocker note).

## Verified protection state (`repos/Elevarq/Signals/branches/main/protection`, 2026-12-09)
- `required_approving_review_count: 1`, `require_code_owner_reviews: true`,
  `require_last_push_approval: true`, `dismiss_stale_reviews: true`.
- **`enforce_admins: true`** — admins are NOT exempt. A plain `gh pr merge --admin`
  therefore does **not** bypass the unmet code-owner review; it is refused.
- `required_status_checks.strict: true`; contexts include `ci-gate` + the
  PostgreSQL matrix + `CodeQL`.
- `allow_force_pushes: false`.

Consequence: the sole code owner (`@fheikens`) is also #902's author + last
pusher and cannot self-approve, so `require_code_owner_reviews` can never be
satisfied by that identity; and `enforce_admins: true` means even an owner-admin
merge is blocked **without a temporary protection toggle**. (This corrects an
earlier draft that assumed an admin merge needed no rules change — it does, while
admins are enforced.)

## Constraints the procedure must preserve
- Mandatory CI green on the exact HEAD (`ci-gate` + all required checks).
- Independent **technical** acceptance recorded (the reviewer's verdict against
  the exact SHA).
- Auditability: who authorized, when, against which SHA + CI run + reviewer verdict.
- Release protections intact: no `:latest`/digest-binding bypass, no
  publication (promotion stays `environment: production` owner-gated).

## Option A (RECOMMENDED) — add a second authorized code-owner reviewer
Add one trusted reviewer identity to `CODEOWNERS` with `write` access (a second
maintainer, or the independent reviewer granted write). That reviewer approves
the current HEAD (and is not the last pusher). This satisfies the existing
protection **with no change to the protection rules** — the cleanest,
durable fix and the only one that keeps "independent approval" literally true.

## Option B — controlled owner-admin merge (temporary, scripted, immediately reverted, audited)
Only if Option A is not available for #902. Because `enforce_admins: true`, the
owner-admin merge requires a **temporary** toggle of exactly one protection
setting, reverted within the same scripted operation — the protection is **not
permanently weakened**. The owner (admin) runs this; the pre-conditions below MUST
all hold and be recorded on the PR first.

**Pre-conditions (record on #902 before touching protection):**
1. **CI evidence:** the green `ci-gate` + all required-check run on the exact HEAD SHA.
2. **Independent technical acceptance:** the reviewer's verdict comment accepting
   that exact SHA (the review is still performed — only the *GitHub approving-review
   click* is substituted, because the sole code owner cannot click it).
3. **Explicit authorization statement** naming the SHA, the reason
   (single-maintainer repo; author == only code owner; `enforce_admins: true`),
   and the scope (this one merge).

**Scripted operation — `scripts/release-gates/owner-admin-merge.sh`** (owner runs
it; it does capture → verify HEAD+CI → temporary toggle → **merge commit** →
always-restore → verify → audit):
```bash
REPO=Elevarq/Signals PR=902 SHA=<exact-accepted-head-sha> \
ACCEPT_ID=<independent acceptance artifact id> \
ACCEPT_TYPE=comment|review \
AUTH="<owner authorization: names the SHA, reason=single-maintainer/enforce_admins, scope=this merge only>" \
bash scripts/release-gates/owner-admin-merge.sh
```

`ACCEPT_TYPE=comment` (default) reads an issue-comment id; `ACCEPT_TYPE=review`
reads a PR-review id (`pulls/<PR>/reviews/<id>`). Either way the script
re-verifies at run time that the artifact references the exact accepted SHA and
records an ACCEPT. The script is the hardened canonical of #918 (D1-D8; spec
`specifications/owner-admin-merge.md`, regression selftest
`scripts/release-gates/owner-admin-merge-test.sh` in CI): it also asserts the
actor is a repo admin, the PR is OPEN on `main` at the accepted HEAD, every
REQUIRED context is present AND SUCCESS (an unreported required check aborts),
merges with `--merge --admin --match-head-commit`, traps INT/TERM, refuses to
be sourced, and verifies the COMPLETE restored protection configuration
byte-for-byte (normalized) — not just `enforce_admins`.
What the script guarantees (each a requirement):
- **Exact accepted HEAD** — aborts unless the live PR HEAD == `SHA`, and merges
  with `--match-head-commit "$SHA"`.
- **All mandatory CI satisfied** — aborts unless every required check is green on
  that SHA (`statusCheckRollup` all-SUCCESS).
- **Ancestry preserved** — `gh pr merge --merge` (a **merge commit**); never
  `--squash`, never `--rebase`.
- **Snapshot** — writes the full prior protection JSON before any change.
- **Temporary exemption, minimal** — toggles ONLY `enforce_admins`; every other
  setting (`require_code_owner_reviews`, `require_last_push_approval`,
  `dismiss_stale_reviews`, `strict`, required contexts, `allow_force_pushes:false`)
  is untouched.
- **Restore including on failure** — an `EXIT` trap re-enables `enforce_admins`
  even if the merge fails or the script is interrupted, and warns loudly with the
  manual restore command if the API call fails.
- **Verify via API** — re-reads the protection and asserts `enforce_admins ==
  true` after restore.
- **Audit trail** — a Markdown record (actor, SHA, acceptance URL, authorization
  statement, every timestamped step, before/after `enforce_admins`) for the PR.

The toggle window is seconds; GitHub's audit log independently records the
`protected_branch.policy_override` and both protection edits.

**No permanent weakening:** only `enforce_admins` is toggled off and immediately
back on around the single merge; nothing is left relaxed.
**Follow-up:** adopt Option A (second code owner) so this temporary toggle is
never needed again.

## Explicitly out of scope (prohibited)
- **Permanently** disabling/relaxing any protection setting. Option B's
  `enforce_admins` toggle is temporary and reverted in the same operation; a
  change left in place afterwards is prohibited.
- The author self-approving or approving as the last pusher.
- Any customer-facing publication or branch deletion (promotion remains
  separately `environment: production` owner-gated; #902's branch is retained
  until the #888 retirement sign-off).

## What I (Claude) will NOT do
I will not change `CODEOWNERS`, branch protection, perform the merge, toggle
`enforce_admins`, publish, or delete the branch. This documents the procedure for
the **owner** to execute; the protection edits and the merge are owner-admin
actions.
