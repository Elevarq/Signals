# PROPOSAL (for owner approval) — merge authorization for a single-maintainer repo

STATUS: DRAFT — awaiting owner decision. Nothing here is applied; branch
protection is unchanged. This proposes how PR #902 (and future single-maintainer
releases) can obtain the required approving review **without weakening** any
protection, after the review discovered that the sole code owner (`@fheikens`)
is also the PR author + last pusher and therefore cannot satisfy
`require_code_owner_reviews` + `require_last_push_approval` (see #889/#902
merge-blocker note).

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

## Option B — documented, auditable owner emergency authorization (if no second identity exists)
Only if Option A is not possible. The owner performs an **admin merge** of the
exact HEAD, gated by a written, auditable authorization — protection rules stay
configured (they are not disabled); the admin-merge is the single, logged
exception GitHub records. Required record BEFORE the admin merge, posted on the PR:

1. **CI evidence:** link to the green required-checks run on the exact HEAD SHA.
2. **Independent technical acceptance:** link to the reviewer's verdict comment
   accepting that exact SHA (the review is still performed — only the *GitHub
   approving-review click* is substituted, because the sole code owner cannot
   click it).
3. **Explicit authorization statement** naming the SHA, the reason
   (single-maintainer repo; author == only code owner), and the scope
   (this merge only).
4. **No protection weakening:** `require_code_owner_reviews`,
   `require_last_push_approval`, `strict`, and required checks remain configured;
   the admin merge is used, not a rules change.
5. **Follow-up:** file an issue to adopt Option A so the exception is not repeated.

## Explicitly out of scope (prohibited)
- Disabling/relaxing branch protection (even temporarily).
- The author self-approving or approving as the last pusher.
- Any customer-facing publication (promotion remains separately owner-gated).

## What I will NOT do
I will not change `CODEOWNERS`, branch protection, or perform any merge. This is
presented for the owner's decision between Option A and Option B.
