#!/usr/bin/env bash
# TC-QC-08. Use the real producer with observable, disposable I/O boundaries.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=scripts/release-gates/ci-infra/g3-produce-evidence.sh
. "$here/g3-produce-evidence.sh"

# Child processes allow actual exit/TERM handling without signalling the test.
if [ "$#" -gt 0 ]; then
  mode="$1"
  G3_EVIDENCE_DIR="$TMPDIR/evidence"
  CANDIDATE_IMAGE_DIGEST=fixture
  MATRIX=("clickhouse|24.8|fixture|9000")
  case "$mode" in replica-*) produce_leg() { return 0; } ;; esac
  stop_leg() {
    case "$mode" in
      *-term) kill -TERM "$$" ;;
      *-exit) exit 42 ;;
      *) return 1 ;;
    esac
  }
  docker() {
    printf '%s\n' "$*" >> "$TRACE"
    case "$1" in
      exec)
        [[ "$*" == *"--env CLICKHOUSE_PASSWORD "* || "$*" == *"-e CLICKHOUSE_PASSWORD "* ]] || return 5
        if [ "$CLICKHOUSE_PASSWORD" != "$good" ]; then
          printf 'rejected %s\n' "$CLICKHOUSE_PASSWORD" >&2
          return 4
        fi
        echo signals_ro ;;
      run) stop_leg ;;
    esac
  }
  bash() {
    case "${3:-$2}" in
      image) return 0 ;;
      up|down)
        echo "cluster $2 ${CH_CLUSTER_PREFIX} ${COMPOSE_PROJECT_NAME:-}" >> "$TRACE"
        if [ "$2" = up ]; then stop_leg; fi ;;
      *) return 1 ;;
    esac
  }
  # shellcheck disable=SC2329  # called by sourced producer
  sudo() {
    printf 'sudo %s\n' "$*" >> "$TRACE"
    [ "$1 $2 $3" = 'rm -rf --' ] && [ "$#" = 4 ] && [ "${4%/*}" = "$TMPDIR" ] &&
      [[ "$4" == "$TMPDIR"/signals-g3.* ]] && rm -rf -- "${4:?}"
  }
  case "$mode" in
    auth)
      good='fixture*password/972'
      for engine in clickhouse clickhouse-replicated; do
        [ "$(admin_sql "$engine" fixture "$good" 'SELECT currentUser()')" = signals_ro ]
        rc=0
        admin_sql "$engine" fixture 'wrong*fixture/972' 'SELECT 1' 2>"$TMPDIR/error" || rc=$?
        [ "$rc" = 4 ] && grep -q 'rejected .*REDACTED' "$TMPDIR/error" || exit 1
        ! grep -Fq 'fixture/972' "$TMPDIR/error" || exit 1
      done
      ! grep -Eq 'password|fixture/972' "$TRACE" || exit 1
      exit 0 ;;
    allocation|allocation-empty)
      # shellcheck disable=SC2329  # called by sourced producer
      mktemp() { [ "$mode" = allocation-empty ]; } ;;
  esac
  main
  exit 0
fi

root="$(mktemp -d)"
trap 'rm -rf -- "${root:?}"' EXIT
fail=0
for test_case in auth allocation allocation-empty single-fail single-exit single-term replica-fail replica-exit replica-term; do
  export TMPDIR="$root/$test_case" TRACE="$root/$test_case/trace"
  mkdir -p "$TMPDIR"
  touch "$TRACE" "$TMPDIR/unrelated"
  rc=0
  bash "$0" "$test_case" > "$TMPDIR/log" 2>&1 || rc=$?
  expected=1
  case "$test_case" in
    auth) expected=0 ;;
    *-exit) expected=42 ;;
    *-term) expected=143 ;;
  esac
  valid=yes
  [ "$rc" -eq "$expected" ] && [ -f "$TMPDIR/unrelated" ] || valid=no
  case "$test_case" in
    auth) grep -q 'clickhouse-client' "$TRACE" || valid=no ;;
    allocation*) [ ! -s "$TRACE" ] || valid=no ;;
    *)
      grep -q '^sudo rm -rf -- ' "$TRACE" && grep -q '^rm .*g3sig-' "$TRACE" || valid=no
      if [ -n "$(find "$TMPDIR" -mindepth 1 -maxdepth 1 -type d ! -name evidence -print)" ]; then valid=no; fi
      if [[ "$test_case" == single-* ]]; then
        grep -q '^network rm ' "$TRACE" && grep -q '^rm .*g3db-' "$TRACE" || valid=no
      fi
      if [[ "$test_case" == replica-* || "$test_case" == single-fail ]]; then
        up="$(awk '/^cluster up / { print $3, $4 }' "$TRACE")"
        down="$(awk '/^cluster down / { print $3, $4 }' "$TRACE")"
        [[ "$up" == g3-*' 'g3-* && "$down" == "$up" ]] || valid=no
      fi ;;
  esac
  if [ "$valid" = no ]; then
    echo "FAIL G3 fixture $test_case (rc=$rc, expected $expected)" >&2
    fail=1
  else
    echo "OK G3 fixture $test_case"
  fi
done
exit "$fail"
