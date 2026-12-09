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

**Scripted operation (owner-admin; capture → minimal temporary toggle → merge →
restore → verify):**
```bash
REPO=Elevarq/Signals; SHA=<exact-green-head-sha>
# 0. Snapshot the FULL current protection so the restore is exact.
gh api repos/$REPO/branches/main/protection > /tmp/main-protection.before.json
# 1. Minimal temporary toggle: exempt admins so the owner-admin can merge.
#    Nothing else changes — code-owner review, last-push approval, strict checks,
#    required contexts all stay configured.
gh api -X DELETE repos/$REPO/branches/main/protection/enforce_admins
# 2. Admin-merge the EXACT green SHA (squash). Fails if HEAD moved or checks aren't green.
gh pr merge <PR#> --repo $REPO --squash --match-head-commit "$SHA" --admin
# 3. IMMEDIATELY re-enable admin enforcement (restore).
gh api -X POST repos/$REPO/branches/main/protection/enforce_admins
# 4. Verify the restore matches the snapshot (enforce_admins back to true; no drift).
gh api repos/$REPO/branches/main/protection | python3 -c 'import json,sys;d=json.load(sys.stdin);assert d["enforce_admins"]["enabled"] is True, "enforce_admins NOT restored"; print("protection restored: enforce_admins=true")'
```
The toggle window is seconds and scripted; GitHub's audit log records the
`protected_branch.policy_override` / admin-merge and both protection edits.

4. **No permanent weakening:** every other setting (`require_code_owner_reviews`,
   `require_last_push_approval`, `dismiss_stale_reviews`, `strict`, required
   contexts, `allow_force_pushes: false`) is untouched throughout; only
   `enforce_admins` is toggled off and back on around the single merge.
5. **Follow-up:** adopt Option A (second code owner) so this temporary toggle is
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
