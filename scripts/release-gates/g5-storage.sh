#!/usr/bin/env bash
#
# G5 shared-storage & permission-matrix gate (docs/release/acceptance-contract.md).
#
# Verifies actual snapshot export across Docker named volume, local bind mount,
# an existing customer-managed directory, NFS, and SMB/CIFS; across different
# host/container UID/GID, shared groups, ACLs, and restrictive umasks; with the
# final snapshot readable by the intended consumer under ITS own identity. No
# root, no privileged container, no 0777 workaround.
#
# Overlaps the independent reviewer's storage tests. When the reviewer-owned
# entrypoint is present it is executed; otherwise this gate FAILS CLOSED — a
# not-yet-wired mandatory gate is a failure, NEVER a pass. It must not be made
# to exit 0 until the real backend matrix runs against the candidate image.
#
# Inputs (env): CANDIDATE_IMAGE_DIGEST.
# Exit 0 = pass; non-zero = gate failure / not yet wired.

set -euo pipefail

REVIEWER_ENTRY="${G5_REVIEWER_ENTRYPOINT:-}"

if [ -n "$REVIEWER_ENTRY" ] && [ -x "$REVIEWER_ENTRY" ]; then
  echo "G5: running reviewer-owned storage-matrix acceptance: $REVIEWER_ENTRY"
  exec "$REVIEWER_ENTRY"
fi

echo "G5: NOT WIRED — reviewer storage-matrix entrypoint absent." >&2
echo "G5 is a MANDATORY gate; a not-yet-wired mandatory gate fails closed." >&2
echo "Required backends: named-volume, bind-mount, existing-dir, NFS, SMB/CIFS" >&2
echo "x {differing UID/GID, shared group, ACL, restrictive umask}, consumer-read." >&2
echo "Set G5_REVIEWER_ENTRYPOINT to the reviewer's storage runner against" >&2
echo "CANDIDATE_IMAGE_DIGEST." >&2
exit 1
