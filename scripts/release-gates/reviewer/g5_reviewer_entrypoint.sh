#!/usr/bin/env bash
# G5_REVIEWER_ENTRYPOINT — independent-reviewer storage-matrix entrypoint.
# Conforms to docs/release/acceptance-contract.md reviewer interface:
#   input env: CANDIDATE_IMAGE_DIGEST
#   exit 0 = storage matrix passed against the digest; non-zero = fail.
#
# Digest-bound by construction: FAILS CLOSED when CANDIDATE_IMAGE_DIGEST is
# unset — a storage qualification with no pinned artifact is never a pass
# (independent guard against the gate-summary missing-digest gap).
#
# #944: the NFS + SMB/CIFS legs are proven by VERIFYING the digest-bound evidence
# that provision-storage.sh writes ONLY on its real success path (a real Signals
# export onto each backend, 0640 share-group read, different-uid consumer read
# via the shared group — revised SAR-R002, #1036) — NOT by trusting
# the bare G5_NFS_SMB_WIRED env flag. A missing/mismatched evidence file, or one
# that did not exercise nfs+smb, fails closed. The reviewer-owned bind/named-volume
# black box (g2_shared_storage_write.sh) still runs here independently.
set -uo pipefail
DIGEST="${CANDIDATE_IMAGE_DIGEST:-}"
if [ -z "$DIGEST" ]; then
  echo "G5: REJECT — CANDIDATE_IMAGE_DIGEST is empty; storage qualification requires a pinned artifact digest." >&2
  exit 1
fi
case "$DIGEST" in *@sha256:*) : ;; *) echo "G5: REJECT — digest must be <ref>@sha256:… (got $DIGEST)" >&2; exit 1;; esac
export IMAGE="$DIGEST"
here="$(cd "$(dirname "$0")" && pwd)"
DIAG="${GATE_DIAG_DIR:-$(pwd)/gate-diagnostics}"
# Runnable now: bind mount + named volume on Linux CI (g2 self-skips on Docker Desktop).
"$here/g2_shared_storage_write.sh"; rc=$?
if [ "$rc" = 2 ]; then
  echo "G5: REJECT — storage matrix NOT VERIFIED in this environment (Docker Desktop). Run on Linux CI." >&2
  exit 1   # NOT VERIFIED is a blocker, never a pass (acceptance-contract rule)
fi
# NFS + SMB/CIFS: verify provision-storage.sh's real-execution evidence (a real
# Signals export onto the NFS and SMB backends, digest-bound). Absent/mismatched
# evidence, or evidence that did not exercise nfs+smb, is a blocker — never a pass.
if ! python3 "$here/verify-provision-evidence.py" --label "G5.storage(NFS+SMB)" \
      --expect-digest "$DIGEST" \
      --evidence "${DIAG}/g5-storage/g5-storage-evidence.json" \
      --require-assertions real_export_written,mode_0640,consumer_read_ok,no_root_no_0777 \
      --require-backends bind-022,bind-077,nfs,smb; then
  echo "G5: REJECT — NFS and SMB/CIFS backends not verified against the digest (mandatory per contract)." >&2
  rc=1
fi
if [ "$rc" = 0 ]; then echo "G5: PASS (digest $DIGEST)"; else echo "G5: FAIL"; fi
exit "$rc"
