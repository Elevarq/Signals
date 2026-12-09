#!/usr/bin/env python3
# g3-sign-binding.py — emit the evidence-contract v2 SIGNED binding sidecar for
# one qualification leg (#916).
#
# The signed snapshot (manifest.json + manifest.json.sig + metadata.json + …) is
# left UNTOUCHED. This writes a SEPARATE binding.json carrying the execution
# facts that cannot live in the signed snapshot (candidate image digest, fixture
# identity, replica count, qualification run id) and signs it with the trusted
# QUALIFICATION key → binding.json.sig, which the independent verifier
# (g3-verify.py) checks under the pinned --qual-pubkey.
#
# The binding is cryptographically bound to THIS exact snapshot
# (snapshot_manifest_sha256 == sha256(manifest.json)) and THIS exact candidate
# (image_digest), and carries a qualification_run_id + execution_timestamp so a
# replayed binding against a different candidate/run is rejected. The trust root
# — the pinned qualification public key — is established out of band, independent
# of the evidence being verified.
#
# Usage: g3-sign-binding.py <legdir>
# Required env:
#   G3_QUAL_SIGNING_KEY       hex Ed25519 private seed (64 hex chars / 32 bytes).
#                             NEVER logged, never written to disk. Fail-closed if
#                             absent — an unsigned binding is never produced.
#   G3_QUALIFICATION_RUN_ID   the trusted qualification execution id (e.g. the CI
#                             run id). Fail-closed if absent.
#   G3_DIGEST                 the candidate artifact ref (…@sha256:<64hex>).
# Optional env (forensic / expectation binding):
#   G3_CFG_ENGINE G3_SERVER_VERSION G3_FIXTURE_IMAGE G3_SNAPSHOT_COUNT
#   G3_FIXTURE_ID G3_REPLICA_COUNT G3_TSDB_VERSION
#
# Exit 0 writes <legdir>/binding.json + <legdir>/binding.json.sig; non-zero on a
# missing key / run id / candidate digest / signed manifest.
import os
import sys
import json
import hashlib


def die(msg):
    print(f"g3-sign-binding: {msg}", file=sys.stderr)
    sys.exit(1)


def sha256_file(path):
    try:
        with open(path, "rb") as f:
            return hashlib.sha256(f.read()).hexdigest()
    except OSError:
        return ""


def main():
    if len(sys.argv) != 2:
        die("usage: g3-sign-binding.py <legdir>")
    legdir = sys.argv[1]

    key_hex = os.environ.get("G3_QUAL_SIGNING_KEY", "").strip()
    if not key_hex:
        die("G3_QUAL_SIGNING_KEY is not set — refusing to emit an unsigned binding (fail-closed)")
    run_id = os.environ.get("G3_QUALIFICATION_RUN_ID", "").strip()
    if not run_id:
        die("G3_QUALIFICATION_RUN_ID is not set — cannot bind to a trusted qualification execution")
    digest = os.environ.get("G3_DIGEST", "").strip()
    if "@sha256:" not in digest:
        die("G3_DIGEST must be a pinned <ref>@sha256:<digest>")

    # Import lazily so the usage/env errors above don't require the dependency.
    from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

    try:
        priv = Ed25519PrivateKey.from_private_bytes(bytes.fromhex(key_hex))
    except ValueError:
        die("G3_QUAL_SIGNING_KEY is not a valid 32-byte hex Ed25519 private seed")

    manifest_path = os.path.join(legdir, "manifest.json")
    sig_path = os.path.join(legdir, "manifest.json.sig")
    manifest_sha256 = sha256_file(manifest_path)
    sig_sha256 = sha256_file(sig_path)
    if not manifest_sha256 or not sig_sha256:
        die(f"signed snapshot manifest.json/.sig missing from {legdir} — cannot bind")

    exec_ts = os.environ.get("G3_EXECUTION_TIMESTAMP", "").strip()
    if not exec_ts:
        # Allow the caller to pin the timestamp (reproducibility); else stamp now.
        import datetime
        exec_ts = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")

    binding = {
        "contract_version": 2,
        "image_digest": digest,
        "snapshot_manifest_sha256": manifest_sha256,
        "snapshot_signature_sha256": sig_sha256,
        "execution_timestamp": exec_ts,
        "qualification_run_id": run_id,
    }
    # Forensic / expectation-binding fields (the verifier reads fixture_id and
    # replica_count when the expectation demands them; the rest are provenance).
    for env_key, out_key, cast in (
        ("G3_CFG_ENGINE", "engine", str),
        ("G3_SERVER_VERSION", "server_version", str),
        ("G3_FIXTURE_IMAGE", "fixture_image", str),
        ("G3_FIXTURE_ID", "fixture_id", str),
        ("G3_SNAPSHOT_COUNT", "snapshot_count", int),
        ("G3_REPLICA_COUNT", "replica_count", int),
    ):
        v = os.environ.get(env_key, "").strip()
        if v:
            binding[out_key] = cast(v)
    tsdb = os.environ.get("G3_TSDB_VERSION", "").strip()
    if tsdb:
        binding["extensions"] = {"timescaledb": tsdb}

    # Write the EXACT bytes we sign (canonical: sorted keys, 2-space indent), so
    # the verifier's signature check over the file bytes matches.
    binding_bytes = json.dumps(binding, indent=2, sort_keys=True).encode()
    with open(os.path.join(legdir, "binding.json"), "wb") as f:
        f.write(binding_bytes)
    signature = priv.sign(binding_bytes)
    with open(os.path.join(legdir, "binding.json.sig"), "w") as f:
        f.write(signature.hex())

    print(f"g3-sign-binding: wrote signed binding.json (contract_version 2) for {legdir}")


if __name__ == "__main__":
    main()
