# G3 qualification signing identity (#916)

The G3 live verdict is rendered by the independent verifier
`scripts/release-gates/reviewer/g3-verify.py`, which trusts **no** producer
boolean. It verifies two separately-signed inputs per leg under two **pinned**
trusted public keys:

1. the **SIGNALS snapshot-signing key** (`--pubkey`) over `manifest.json` — the
   export's own signing identity (SAR-R005), and
2. the **QUALIFICATION key** (`--qual-pubkey`) over the `binding.json` sidecar —
   the identity of the CI run that executed the qualification matrix.

The qualification key is a **dedicated identity, separate from the snapshot
signing key and from release-artifact signing** (cosign). Its trust root (the
pinned public key) is established out of band — committed in the repo and passed
to the verifier as `--qual-pubkey` — so it is **independent of the evidence being
verified**. A binding is accepted only if it is signed by the qualification key,
is bound to the exact candidate (`image_digest`), the exact snapshot
(`snapshot_manifest_sha256`), the declared fixture (`fixture_id`), and a trusted
execution (`qualification_run_id` + `execution_timestamp`).

## Keys and where they live

| Key | Form | Where | Secret? |
|-----|------|-------|---------|
| Qualification **private** (binding sidecar) | Ed25519 32-byte seed, hex | `qualification` environment **secret** `G3_QUAL_SIGNING_KEY` | YES — never committed, never logged |
| Qualification **public** | Ed25519 public, hex | repo **variable** `G3_QUAL_PUBKEY` (pinned) | No (public) |
| SIGNALS snapshot-signing **private** (seed) | Ed25519 32-byte seed, hex | `qualification` environment **secret** `SIGNALS_SNAPSHOT_SIGNING_SEED` | YES — never committed, never logged |
| SIGNALS snapshot-signing **public** | Ed25519 public, hex | repo **variable** `SIGNALS_EXPECTED_SIGNING_PUBKEY` (pinned) | No (public) |

Two signing identities, deliberately separate: the **qualification** key signs
the `binding.json` sidecar (`--qual-pubkey`); the **snapshot-signing** seed is
injected into the candidate (`SIGNALS_EXPORT_SIGNING_KEY`, SAR-R005) so it signs
`manifest.json` with a KNOWN key whose public half is the pinned
`--pubkey` — without a known injected seed the candidate would mint an ephemeral
key per run and the manifest `public_key` could not be pre-pinned (the producer
fails closed if `SIGNALS_SNAPSHOT_SIGNING_SEED` is absent). Both differ from the
release-artifact (cosign) signing identity.

The public keys are repository **variables** (not secrets): they are the pinned
trust roots the verifier compares against, and must be visible/auditable. The two
private seeds are the only secrets, and are **environment** secrets on the
protected `qualification` environment (not repo secrets), so they are exposed only
to the `qualify` job after its environment reviewer approves — closing
unauthorized-dispatch access.

### Provenance of the two pinned public keys
Each pinned public **must** be the Ed25519 public half of the corresponding
private seed held in the environment secret — never an arbitrary or
candidate-self-reported value. Derive and verify it from the seed at provisioning
time: `G3_QUAL_PUBKEY` from `G3_QUAL_SIGNING_KEY`, and
`SIGNALS_EXPECTED_SIGNING_PUBKEY` from `SIGNALS_SNAPSHOT_SIGNING_SEED`. The
verifier independently re-checks provenance at run time: it rejects a snapshot
whose embedded `public_key` ≠ the pinned `--pubkey`, and a binding not signed by
the pinned `--qual-pubkey`.

## Provisioning (one-time)

Generate the keypair off any CI host, store the private half as the secret, and
pin the public half as the variable:

```bash
# Generate an Ed25519 keypair; print the private seed (hex) and public (hex).
python3 - <<'PY'
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
k = Ed25519PrivateKey.generate()
print("PRIVATE (hex, -> secret G3_QUAL_SIGNING_KEY):", k.private_bytes_raw().hex())
print("PUBLIC  (hex, -> variable G3_QUAL_PUBKEY):   ", k.public_key().public_bytes_raw().hex())
PY

gh secret set  G3_QUAL_SIGNING_KEY --repo Elevarq/Signals   # paste the PRIVATE hex
gh variable set G3_QUAL_PUBKEY      --repo Elevarq/Signals --body "<PUBLIC hex>"
# SIGNALS_EXPECTED_SIGNING_PUBKEY is the export signing key's public half (SAR-R005).
```

Do the private-key generation on a trusted workstation; never echo the private
hex into a workflow log or commit it.

## Permissions / access boundary

- `release-staged.yml` is **`workflow_dispatch`-only** (manual, versioned). A fork
  or untrusted pull-request **cannot trigger it**, so it can never read
  `G3_QUAL_SIGNING_KEY`. No PR/CI workflow references the secret.
- The producer step (`g3-produce-evidence.sh` → `g3-sign-binding.py`) is the only
  consumer of the private key, and it reads it from the environment only; it is
  never written to disk or logged.
- Hardening (recommended): scope `G3_QUAL_SIGNING_KEY` to a protected GitHub
  **Environment** (e.g. `production`) with required reviewers, so even a
  maintainer dispatch pauses for approval before the key is exposed.

## Trusted public-key distribution

The verifier receives the pinned public keys as `--qual-pubkey` /`--pubkey` from
the repo variables above (set in `release-staged.yml`'s G3 step). Because they are
repository variables under change control (and CODEOWNERS review on any workflow
edit that wires them), a substituted key is an auditable change, not a silent one.
The verifier additionally rejects a snapshot manifest whose embedded `public_key`
≠ the pinned `--pubkey` (self-certified signer), so pinning is enforced, not
advisory.

## Rotation

1. Generate a new keypair (above).
2. Update the variable `G3_QUAL_PUBKEY` and the secret `G3_QUAL_SIGNING_KEY`
   together, in the same change window.
3. Any evidence produced before the switch verifies only under the old public
   key; re-run qualification after rotation so the new binding signatures verify
   under the new pinned key. Evidence is per-run and short-lived, so no
   migration of historical bindings is required.

## Revocation

- Compromise of the private key: delete the secret immediately
  (`gh secret delete G3_QUAL_SIGNING_KEY`), rotate to a fresh keypair, and treat
  any qualification evidence signed in the exposure window as untrusted — re-run
  qualification. Because the pinned public key is what the verifier trusts,
  revocation is effected by replacing `G3_QUAL_PUBKEY`; bindings signed by the
  revoked key no longer verify.

## Audit

- Every qualification binding carries `qualification_run_id`
  (`<run_id>-<run_attempt>`) + `execution_timestamp`, tying the evidence to a
  specific, logged GitHub Actions run.
- Workflow edits that wire the keys are CODEOWNERS-reviewed; secret/variable
  changes are recorded in the repository's audit log.
- The producer↔verifier contract is continuously proven in CI by
  `g3-producer-verifier-compat` (a real signed binding is accepted; an
  unsigned/tampered one is rejected), so a regression in the signing path fails
  the build.
