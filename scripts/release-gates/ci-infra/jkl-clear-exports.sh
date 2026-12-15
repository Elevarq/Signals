#!/usr/bin/env bash
# jkl-clear-exports.sh — the PRODUCTION G4-JKL cleanup function (#932/#933).
# provision-jkl.sh sources this; the behavioural regression (jkl-clear-exports-test.sh)
# sources this — the SAME implementation, never a reimplemented equivalent.
#
# Why cleanup is necessary (even though freshness is proven by snapshot_id): with
# export_on_collect the daemon writes one export per target PER cycle and does not
# prune to exactly-one-per-target, so across phases multiple exports accumulate.
# Combined with the min_snapshot_interval throttle (a collect within the interval
# reuses the snapshot_id), the resolver's newest-wins can then resolve a target to
# a throttle-reused snapshot_id equal to the recorded baseline — making a HEALTHY
# target false-classify as STALE. Verified empirically against candidate #5: with
# no cleanup, all three targets reported stale (rc=6) in partial failure. Clearing
# the export dir at each phase boundary keeps the baseline->advance evaluation on a
# clean per-target set, so freshness is deterministic.
#
# Why sudo: provision-jkl.sh chowns the export dir to the signals uid so the
# collector container can write exports; the qualification runner (a different,
# unprivileged uid) therefore cannot delete the dir's contents, so a bare `rm`
# fails `Permission denied`. Deletion is privileged and MUST be fenced so it can
# never escape the provisioned qualification fixture:
#   - path non-empty, absolute, an existing directory, no `..`;
#   - not root / $HOME / a system path;
#   - basename must be `exports` (the provisioned fixture) ;
#   - scope strictly to `*.zip` in THAT dir — no recursion, no traversal.
set -uo pipefail

# G4DR-R012. The unprivileged runner is the actual metadata reader. Its
# group must be inherited by every archive before the first publication.
prepare_qualification_exports() {
  local dir="$1" writer="$2" gid
  gid="$(id -g)" || return 1
  if [[ "$(id -u)" = 0 || "$(id -u)" = "$writer" || "$gid" = 0 ||
        "$gid" = "$writer" || ! -d "$dir" || -L "$dir" || "${dir##*/}" != exports ]]; then
    echo "G4 JKL: expected a distinct non-root runner and exchange group" >&2
    return 1
  fi
  sudo chown "$writer:$gid" -- "$dir" && sudo chmod 2750 -- "$dir"
}

# clear_qualification_exports <exportdir> — remove *.zip from the fenced fixture.
# Returns 2 and deletes nothing if the path fails validation.
clear_qualification_exports() {
  local dir="${1:-}"
  if [ -z "${dir}" ]; then
    echo "clear-exports: refusing to clear an empty/unset path" >&2; return 2
  fi
  case "${dir}" in
    *..*) echo "clear-exports: refusing path containing '..': '${dir}'" >&2; return 2 ;;
    /*)   : ;;  # absolute — required
    *)    echo "clear-exports: refusing non-absolute path: '${dir}'" >&2; return 2 ;;
  esac
  case "${dir}" in
    / | /root | /root/ | /home | /home/ | /etc | /etc/ | /usr | /usr/ | /var | /var/ | "${HOME}" | "${HOME}/")
      echo "clear-exports: refusing unsafe system/home path: '${dir}'" >&2; return 2 ;;
  esac
  if [ ! -d "${dir}" ]; then
    echo "clear-exports: not a directory: '${dir}'" >&2; return 2
  fi
  if [ "$(basename "${dir}")" != "exports" ]; then
    echo "clear-exports: not a qualification export fixture (basename != 'exports'): '${dir}'" >&2; return 2
  fi
  # #933 symlink fence: the dir itself must not be a symlink, and NO parent
  # component may be a symlink — otherwise a privileged delete could be redirected
  # outside the provisioned fixture. Canonicalize and require it to equal the
  # non-symlink-resolved absolute path; then act ONLY on the canonical path.
  if [ -L "${dir}" ]; then
    echo "clear-exports: refusing symlinked export directory: '${dir}'" >&2; return 2
  fi
  local abspath canon
  abspath="$(python3 -c 'import os,sys; print(os.path.abspath(sys.argv[1]))' "${dir}" 2>/dev/null)" || true
  canon="$(python3 -c 'import os,sys; print(os.path.realpath(sys.argv[1]))' "${dir}" 2>/dev/null)" || true
  if [ -z "${abspath}" ] || [ -z "${canon}" ]; then
    echo "clear-exports: cannot canonicalize path: '${dir}'" >&2; return 2
  fi
  if [ "${abspath}" != "${canon}" ]; then
    echo "clear-exports: refusing path with symlinked component(s) (abspath='${abspath}' canonical='${canon}')" >&2; return 2
  fi
  # Re-validate the canonical path still satisfies the fixture fence.
  if [ ! -d "${canon}" ] || [ "$(basename "${canon}")" != "exports" ]; then
    echo "clear-exports: canonical path is not the exports fixture: '${canon}'" >&2; return 2
  fi
  # Privileged, but strictly scoped: only *.zip directly in the validated
  # canonical fixture dir (no recursion, no symlink indirection).
  sudo rm -f -- "${canon}"/*.zip
}

# Direct invocation support: jkl-clear-exports.sh <exportdir>
if [ "${BASH_SOURCE[0]}" = "${0}" ]; then
  clear_qualification_exports "$@"
fi
