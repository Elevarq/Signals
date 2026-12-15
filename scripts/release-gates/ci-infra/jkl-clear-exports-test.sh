#!/usr/bin/env bash
# jkl-clear-exports-test.sh — BEHAVIOURAL regression for the G4-JKL export-dir
# cleanup (#932/#933). It exercises the ACTUAL production function
# clear_qualification_exports (jkl-clear-exports.sh) — the same code provision-jkl.sh
# invokes — not a reimplemented equivalent and not merely a static guard.
#
# Part A (fence validation) runs anywhere: empty / non-absolute / '..' / unsafe
# system path / wrong-basename / non-directory are all refused (exit 2) and delete
# nothing. Part B (the permission defect + fix) requires hosted Linux with
# passwordless sudo (to make a dir owned by a different, unprivileged uid); it is
# SKIPPED with an explicit message elsewhere. Run as CI job `jkl-clear-exports-selftest`.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=scripts/release-gates/ci-infra/jkl-clear-exports.sh
. "${here}/jkl-clear-exports.sh"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }
work="$(mktemp -d)"; trap 'rm -rf "${work}" 2>/dev/null || sudo rm -rf "${work}" 2>/dev/null || true' EXIT

# --- Part A: fence validation (no privilege needed; function returns before sudo) ---
refused() { clear_qualification_exports "$1" >/dev/null 2>&1; [ "$?" = 2 ]; }

if refused ""; then ok "refuses empty path (exit 2)"; else bad "empty path not refused"; fi
if refused "relative/exports"; then ok "refuses non-absolute path"; else bad "non-absolute not refused"; fi
if refused "/tmp/../tmp/exports"; then ok "refuses path containing '..'"; else bad "'..' not refused"; fi
if refused "/"; then ok "refuses '/'"; else bad "'/' not refused"; fi
if refused "${HOME}"; then ok "refuses \$HOME"; else bad "\$HOME not refused"; fi
if refused "/tmp/definitely/missing/exports"; then ok "refuses a non-existent directory"; else bad "missing dir not refused"; fi
# wrong basename, real dir with a sentinel file that must survive the refusal
mkdir -p "${work}/notexports"; : > "${work}/notexports/keep.zip"
if refused "${work}/notexports" && [ -f "${work}/notexports/keep.zip" ]; then ok "refuses wrong-basename dir and deletes nothing"; else bad "wrong-basename not refused / deleted"; fi

# --- Part A (cont.): symlink fence (#933) — no privilege needed; function rejects pre-sudo ---
base="$(cd "${work}" && pwd -P)"   # physical base so ONLY the explicit symlinks below matter
# (i) the export directory itself is a symlink -> reject; the real target's file survives
mkdir -p "${base}/sl-target"; : > "${base}/sl-target/outside.zip"
ln -s "${base}/sl-target" "${base}/exports"     # a symlink NAMED 'exports' (passes basename)
if refused "${base}/exports" && [ -f "${base}/sl-target/outside.zip" ]; then ok "refuses a symlinked export directory; file outside the fixture untouched"; else bad "symlinked export dir not refused / outside file deleted"; fi
rm -f "${base}/exports"
# (ii) a symlinked PARENT component -> reject; the real target's file survives
mkdir -p "${base}/realparent/exports"; : > "${base}/realparent/exports/keep.zip"
ln -s "${base}/realparent" "${base}/linkparent"
if refused "${base}/linkparent/exports" && [ -f "${base}/realparent/exports/keep.zip" ]; then ok "refuses a symlinked PARENT component; file outside the fixture untouched"; else bad "symlinked parent not refused / file deleted"; fi

# --- Part B: the permission defect + corrected fix (hosted Linux + passwordless sudo) ---
if [ "$(uname -s)" = "Linux" ] && sudo -n true 2>/dev/null; then
  SIGUID=10001
  d="${work}/exports"; mkdir -p "$d"; chmod 0755 "$d"
  : > "$d/inst-t1-x.zip"; : > "$d/inst-t2-x.zip"
  sudo chown -R "${SIGUID}:${SIGUID}" "$d"          # signals-uid-owned, like provision-jkl.sh
  # The qualification runner (current, non-owner uid) cannot delete the contents:
  rm -f "$d"/*.zip 2>/dev/null || true
  if [ -n "$(ls "$d"/*.zip 2>/dev/null)" ]; then ok "bare 'rm' by the non-owner runner FAILS (zips remain) — the #932 defect"; else bad "bare rm unexpectedly deleted uid-owned zips"; fi
  # The corrected shared function (fenced sudo) succeeds:
  if clear_qualification_exports "$d" && [ -z "$(ls "$d"/*.zip 2>/dev/null)" ]; then ok "clear_qualification_exports (fenced sudo) removes the signals-uid-owned zips"; else bad "corrected cleanup did not clear the zips"; fi
  # TC-G4DR-15. Publish with the same final mode as the real writer.
  publish() {
    sudo setpriv --reuid="$SIGUID" --regid="$SIGUID" --clear-groups bash -ec \
      'umask 077; printf readable > "$1"; chmod 0640 "$1"' _ "$d/fixture.zip"
  }
  # The private parent stays private. Give only the test writer traversal.
  sudo chgrp "$SIGUID" "$work" && chmod 0710 "$work" || exit 1
  if publish && [ ! -r "$d/fixture.zip" ]; then
    ok "the old producer group prevents the runner from reading 0640"
    python3 "$here/jkl_resolve_export.py" "$d" pg-primary >/dev/null 2>"$work/denied"
    if [ "$?" = 8 ] && grep -qi "permission denied" "$work/denied"; then
      ok "access denied is distinct from no matching export"
    else
      bad "unreadable archive classified as missing"
    fi
  else
    bad "the old unshared fixture must deny the reader"
  fi
  clear_qualification_exports "$d" || exit 1
  if prepare_qualification_exports "$d" "$SIGUID"; then
    for phase in initial replacement; do
      if publish && [ "$(cat "$d/fixture.zip")" = readable ] && [ ! -w "$d/fixture.zip" ] &&
         [ "$(stat -c %u:%g:%a "$d/fixture.zip")" = "${SIGUID}:$(id -g):640" ]; then
        ok "$phase 0640 file inherits the reader group without repair"
      else
        bad "$phase cross-UID publication"
      fi
      clear_qualification_exports "$d" || exit 1
    done
  else
    bad "prepare the JKL reader before publication"
  fi
else
  echo "  SKIP permission defect/fix scenario — requires hosted Linux + passwordless sudo (a dir owned by a different unprivileged uid). Covered by CI job jkl-clear-exports-selftest and the canonical AMD64 G4-JKL run."
fi

echo "JKL-CLEAR-EXPORTS SELFTEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
