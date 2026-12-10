#!/usr/bin/env bash
# G5_REVIEWER_ENTRYPOINT — independent-reviewer storage-matrix entrypoint.
# Conforms to docs/release/acceptance-contract.md reviewer interface:
#   input env: CANDIDATE_IMAGE_DIGEST
#   exit 0 = storage matrix passed against the digest; non-zero = fail.
#
# Digest-bound by construction: FAILS CLOSED when CANDIDATE_IMAGE_DIGEST is
# unset — a storage qualification with no pinned artifact is never a pass
# (independent guard against the gate-summary missing-digest gap).
set -uo pipefail
DIGEST="${CANDIDATE_IMAGE_DIGEST:-}"
if [ -z "$DIGEST" ]; then
  echo "G5: REJECT — CANDIDATE_IMAGE_DIGEST is empty; storage qualification requires a pinned artifact digest." >&2
  exit 1
fi
case "$DIGEST" in *@sha256:*) : ;; *) echo "G5: REJECT — digest must be <ref>@sha256:… (got $DIGEST)" >&2; exit 1;; esac
export IMAGE="$DIGEST"
here="$(cd "$(dirname "$0")" && pwd)"
# Runnable now: bind mount + named volume on Linux CI (g2 self-skips on Docker Desktop).
"$here/g2_shared_storage_write.sh"; rc=$?
if [ "$rc" = 2 ]; then
  echo "G5: REJECT — storage matrix NOT VERIFIED in this environment (Docker Desktop). Run on Linux CI." >&2
  exit 1   # NOT VERIFIED is a blocker, never a pass (acceptance-contract rule)
fi
# NFS/SMB legs require servers; until wired they are a blocker, not a pass.
if [ -z "${G5_NFS_SMB_WIRED:-}" ]; then
  echo "G5: REJECT — NFS and SMB/CIFS backends not yet exercised against the digest (mandatory per contract)." >&2
  exit 1
fi
[ "$rc" = 0 ] && echo "G5: PASS (digest $DIGEST)" || echo "G5: FAIL"
exit "$rc"
