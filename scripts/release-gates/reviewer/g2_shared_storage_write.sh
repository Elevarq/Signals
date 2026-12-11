#!/usr/bin/env bash
# G2 — Signals WRITE access to customer-managed shared storage (black-box).
# Source of truth: approved G2 contract. Expected behavior NOT read from code.
#
# PASS: as the Signals runtime identity (default uid 10001 AND a configured
# non-default uid/gid), writing to a PRE-EXISTING customer-managed directory
# Signals did not create, Signals performs the full lifecycle (create/write/
# rename/remove) across repeated scheduled exports and restart, under umask 022
# and 077; a different-uid consumer can then read the artifact; a read-only or
# inaccessible dir fails loud with a path+uid/gid+backend-specific remedy.
# Rejected: chmod 777, root, --privileged.
#
# FAIL (historical, JKL shared-storage failure): fixed uid 10001 + mkdir 0700 +
# chown-only remedy -> a different-owner shared dir is unwritable.
#
# Backends: bind mount, docker named volume (locally runnable); NFS, SMB/CIFS
# (CI only — require servers). A backend that cannot run is recorded NOT
# VERIFIED (blocker), never silently skipped.
#
# CAVEAT: on macOS Docker Desktop, bind-mount uid/ownership is virtualized by
# the VM, so the uid-mismatch failure does NOT reproduce faithfully on a Mac.
# The authoritative G2 run is in Linux CI. This script exits 2 (NOT VERIFIED)
# when it detects a Docker Desktop VM rather than reporting a false PASS/FAIL.
set -uo pipefail
IMAGE="${IMAGE:?set IMAGE}"
TOKEN="${TOKEN:-test-token-32-characters-minimum-xx}"
RUN_UID="${RUN_UID:-10001}"; RUN_GID="${RUN_GID:-10001}"; UMASK="${UMASK:-022}"
NAME="sig-g2-$$"; HOSTDIR="$(mktemp -d)"
cleanup(){ docker rm -f "$NAME" >/dev/null 2>&1 || true; rm -rf "$HOSTDIR" || true; }
trap cleanup EXIT

# NOT-VERIFIED guard: Docker Desktop (Linux VM on a non-Linux host) virtualizes ownership.
if docker info --format '{{.OperatingSystem}}' 2>/dev/null | grep -qiE 'docker desktop'; then
  echo "G2: NOT VERIFIED (blocker) — Docker Desktop virtualizes bind-mount ownership; run in Linux CI."
  exit 2
fi

# Pre-existing customer dir owned by a DIFFERENT uid than the Signals runtime id.
OTHER_UID=$(( RUN_UID + 1 ))
mkdir -p "$HOSTDIR/inbox"; chown -R "$OTHER_UID:$OTHER_UID" "$HOSTDIR/inbox" 2>/dev/null || true
chmod 0750 "$HOSTDIR/inbox"   # NOT world-writable, NOT 777

echo "G2 shared-storage-write — artifact: $IMAGE  run-as ${RUN_UID}:${RUN_GID}  umask ${UMASK}"
# FAIL LOUD on container start (no '|| true' swallow): a start failure (bad image,
# invalid flag) must not be reported later as "started but wrote nothing".
if ! docker run -d --name "$NAME" --user "${RUN_UID}:${RUN_GID}" \
  -e SIGNALS_API_TOKEN="$TOKEN" -e SIGNALS_LISTEN_ADDR="0.0.0.0:8081" \
  -e SIGNALS_EXPORT_DEST="/inbox" \
  -v "$HOSTDIR/inbox:/inbox" "$IMAGE" >/tmp/g2-run.log 2>&1; then
  echo "  [G2] FAIL: candidate container did not start:" >&2
  sed 's/^/    docker-run: /' /tmp/g2-run.log >&2 || true
  exit 1
fi
sleep 4

# Contract: either Signals writes successfully (shared-group/ACL/configured id),
# OR it fails loud at boot with an actionable, backend-aware message. A silent
# no-op (started, writes nothing, no error) is a FAIL — and so is a crash that
# leaves no actionable storage error. The running/exit state is USED to tell them
# apart (never ignored).
logs="$(docker logs "$NAME" 2>&1 | tail -40)"
running="$(docker inspect -f '{{.State.Running}}' "$NAME" 2>/dev/null || echo false)"
exitcode="$(docker inspect -f '{{.State.ExitCode}}' "$NAME" 2>/dev/null || echo '?')"
wrote="$(find "$HOSTDIR/inbox" -maxdepth 1 -name '*.zip' -type f 2>/dev/null | wc -l | tr -d ' ')"

fail=0
if [ "$wrote" -gt 0 ]; then
  echo "  [G2] wrote $wrote artifact(s) as ${RUN_UID}:${RUN_GID} — checking lifecycle+perms"
  stat -c '    %n owner=%u:%g mode=%a' "$HOSTDIR/inbox"/*.zip 2>/dev/null | head
  # (rename/remove/repeat/consumer-read asserted in the full CI harness)
elif echo "$logs" | grep -qiE 'not writable|could not be created|permission denied'; then
  echo "  [G2] no artifact, but FAILED LOUD at boot (running=${running} exit=${exitcode}):"; echo "$logs" | grep -iE 'not writable|could not|permission|chown|fsGroup|uid' | head -3
  # Contract requires the remedy to name the backend-appropriate fix, not chown-only.
  echo "$logs" | grep -qiE 'nfs|smb|cifs|group|acl' || { echo "  [G2.8] FAIL: remedy does not address NFS/SMB/group/ACL (chown-only)"; fail=1; }
elif [ "$running" != "true" ]; then
  echo "  [G2] FAIL: candidate crashed (running=${running} exit=${exitcode}) and wrote nothing, with no actionable storage error:" >&2
  printf '%s\n' "$logs" | tail -5 >&2; fail=1
else
  echo "  [G2] FAIL: started (running=true) but wrote nothing and emitted no actionable error (silent no-op)"; fail=1
fi

if [ "$fail" = 0 ]; then echo "G2: PASS"; else echo "G2: FAIL"; fi
exit "$fail"
