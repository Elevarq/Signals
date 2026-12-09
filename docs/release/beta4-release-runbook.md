# Beta4 release runbook — staged build → qualify → promote

The ordered, gated sequence to cut `v2.0.0-beta.4` once **independent source
acceptance** of the exact PR #902 HEAD is available. Every step is owner-executed;
the assistant performs none of the merge/dispatch/publish actions.

## Pre-conditions (all true before step 1)
- [ ] Independent source acceptance recorded against the exact #902 HEAD SHA.
- [ ] Mandatory CI green on that SHA (`ci-gate` + required contexts, incl.
      `g3-verifier-negatives` and `g3-producer-verifier-compat`).
- [ ] Qualification infrastructure provisioned (done, #916): protected
      `qualification` environment (required reviewer `fheikens`), environment
      secrets `G3_QUAL_SIGNING_KEY` + `SIGNALS_SNAPSHOT_SIGNING_SEED`, repo
      variables `G3_QUAL_PUBKEY` + `SIGNALS_EXPECTED_SIGNING_PUBKEY` (provenance
      verified). See `g3-qualification-signing-key.md`.
- [ ] `Chart.yaml`/`values.yaml`/CHANGELOG at `2.0.0-beta.4` (consistency gate).

## Step 1 — merge #902 to `main` (owner-admin, Option B)
The release workflow + its G3 wiring (signing-key injection, independent per-leg
verdict, environment gating) must be on `main` before dispatch. Merge preserving
ancestry (merge commit, no squash/rebase):
```bash
REPO=Elevarq/Signals PR=902 SHA=<accepted-head-sha> \
ACCEPTANCE_URL=<reviewer verdict URL> AUTH="<owner authorization>" \
bash scripts/release-gates/owner-admin-merge.sh
```
See `single-maintainer-merge-authorization.md`. After merge, confirm the
source-complete issues auto-closed (#908/#912/#914/#915/#916) and **reopen any
artifact-dependent issue** that was closed before its acceptance
(#898/#899/#903/#904/#886/#888/#891/#895/#897 close only on real qualification).

## Step 2 — dispatch the staged release (owner)
```bash
gh workflow run release-staged.yml --repo Elevarq/Signals -f version=2.0.0-beta.4
```
This runs three stages, each with its own gate:
1. **build-stage** — builds ALL artifacts once (multi-arch image + SBOM + SLSA
   provenance + cosign-signed digest + chart to isolated staging), records the
   immutable inventory. No human gate.
2. **qualify** — `environment: qualification` ⇒ **pauses for `fheikens` approval**
   before the signing secrets are exposed. Then G1–G6 run against the EXACT built
   digest: G3 injects the pinned snapshot-signing seed into the candidate,
   produces per-leg signed evidence (snapshot + signed `binding.json`), and renders
   the INDEPENDENT per-leg verdict via `reviewer/g3-verify.py` with the pinned
   `--pubkey` + `--qual-pubkey` — fail-closed on any missing/rejected leg.
3. **promote** — `environment: production` ⇒ **pauses for owner approval**.
   Distribute-only (no rebuild); moves nothing customer-facing without the explicit
   go.

## Human gates (never automated)
- The `qualification` environment approval (step 2.2).
- The `production` environment approval (step 2.3) — the irreversible public
  moment; the owner's explicit go.
- The GA/visibility and any marketplace publication remain separate owner/counsel
  gates.

## Immutable candidate
The qualified artifacts are the immutable Beta4 candidate: the exact image digest
+ chart recorded in the build-stage inventory, qualified by the G1–G6 evidence
bound to that digest. No customer-facing publication or branch deletion occurs
until the owner approves `promote` (and branch retirement is the separate #888
sign-off).
