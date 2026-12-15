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
  # Controlled labels model job-owned resources and an unrelated existing
  # installation. Never expose a real Docker daemon to these failure cases.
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
      run)
        [[ "$*" == *"--label org.elevarq.signals.g3=$g3_run_key "* ]] || exit 7
        touch "$TMPDIR/db"
        stop_leg ;;
      ps|"network")
        case "$1 ${2:-}" in
          "network create")
            [[ "$*" == *"--label org.elevarq.signals.g3=$g3_run_key "* ]] || exit 7
            touch "$TMPDIR/net"; return 0 ;;
          "network rm")
            [ "$3" = network-id ] || exit 7
            rm -f "$TMPDIR/net"; return 0 ;;
        esac
        if [ "$mode" = offline ] && [ -f "$TMPDIR/provisioned" ]; then return 2; fi
        case "$*" in
          *"label=org.elevarq.signals.g3=$g3_run_key")
            if [ "$1" = ps ]; then
              if [ -f "$TMPDIR/db" ]; then echo database-id; fi
            elif [ -f "$TMPDIR/net" ]; then echo network-id; fi ;;
          *"label=com.docker.compose.project=g3-cluster-$g3_run_key")
            if [ -f "$TMPDIR/cluster" ]; then echo cluster-id; fi ;;
          *) exit 7 ;;
        esac ;;
      rm)
        [ "$3" = database-id ] || exit 7
        if [ "$mode" != leftover ]; then rm -f "$TMPDIR/db"; fi
        # Exercise a failure independently of the leftover-resource check.
        [ "$mode" != remove-failure ] || return 2 ;;
      *) exit 7 ;;
    esac
  }
  bash() {
    case "${3:-$2}" in
      image) return 0 ;;
      up|down)
        echo "cluster $2 ${CH_CLUSTER_PREFIX} ${COMPOSE_PROJECT_NAME:-}" >> "$TRACE"
        if [ "$2" = up ]; then
          touch "$TMPDIR/cluster"
          stop_leg
        elif [ "$mode" != replica-leftover ]; then
          rm -f "$TMPDIR/cluster"
          [ "$mode" != replica-down-failure ] || return 3
        fi ;;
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
    reader)
      # shellcheck disable=SC2329  # invoked by prepare_g3_exchange
      id() { if [ "$1" = -g ]; then echo 1001; else echo "$reader_uid"; fi; }
      # shellcheck disable=SC2329  # invoked by prepare_g3_exchange
      chgrp() { echo prepared >> "$TRACE"; }
      # shellcheck disable=SC2329  # invoked by prepare_g3_exchange
      chmod() { return 0; }
      for reader_uid in 0 "$SIGNALS_UID"; do
        if prepare_g3_exchange "$TMPDIR"; then exit 7; fi
      done
      reader_uid=1001
      prepare_g3_exchange "$TMPDIR"
      [ "$(cat "$TRACE")" = prepared ]
      exit 0 ;;
    collision|replica-collision|offline|remove-failure|leftover|replica-down-failure|replica-leftover|success)
      kind=single
      if [[ "$mode" == replica-* ]]; then kind=replicated; fi
      if [ "$mode" = collision ]; then touch "$TMPDIR/db"; fi
      if [ "$mode" = replica-collision ]; then touch "$TMPDIR/cluster"; fi
      # shellcheck disable=SC2329  # invoked by g3_fixture
      successful_leg() {
        touch "$TMPDIR/provisioned"
        if [ "$kind" = replicated ]; then touch "$TMPDIR/cluster"
        else touch "$TMPDIR/db" "$TMPDIR/net"; fi
      }
      g3_fixture "$kind" successful_leg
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
for test_case in auth reader success collision replica-collision offline remove-failure leftover replica-down-failure replica-leftover \
    allocation allocation-empty single-fail single-exit single-term replica-fail replica-exit replica-term; do
  export TMPDIR="$root/$test_case" TRACE="$root/$test_case/trace"
  mkdir -p "$TMPDIR"
  touch "$TRACE" "$TMPDIR/unrelated"
  rc=0
  bash "$0" "$test_case" > "$TMPDIR/log" 2>&1 || rc=$?
  expected=1
  case "$test_case" in
    auth|reader|success) expected=0 ;;
    *-exit) expected=42 ;;
    *-term) expected=143 ;;
  esac
  valid=yes
  [ "$rc" -eq "$expected" ] && [ -f "$TMPDIR/unrelated" ] || valid=no
  case "$test_case" in
    auth) grep -q 'clickhouse-client' "$TRACE" || valid=no ;;
    reader) [ "$(cat "$TRACE")" = prepared ] || valid=no ;;
    collision|replica-collision)
      [ ! -f "$TMPDIR/provisioned" ] || valid=no
      if [ "$test_case" = collision ]; then
        [ -f "$TMPDIR/db" ] || valid=no
      else
        [ -f "$TMPDIR/cluster" ] || valid=no
      fi
      if grep -qE '^rm |^network rm |^cluster down ' "$TRACE"; then valid=no; fi ;;
    offline|remove-failure|leftover|replica-down-failure|replica-leftover)
      [ -f "$TMPDIR/provisioned" ] && grep -q '^sudo rm -rf -- ' "$TRACE" || valid=no ;;
    success)
      [ -f "$TMPDIR/provisioned" ] && [ ! -f "$TMPDIR/db" ] && [ ! -f "$TMPDIR/net" ] || valid=no ;;
    allocation*) [ ! -s "$TRACE" ] || valid=no ;;
    *)
      grep -q '^sudo rm -rf -- ' "$TRACE" || valid=no
      if [ -n "$(find "$TMPDIR" -mindepth 1 -maxdepth 1 -type d ! -name evidence -print)" ]; then valid=no; fi
      if [[ "$test_case" == single-* ]]; then
        grep -q '^network rm network-id' "$TRACE" && grep -q '^rm .*database-id' "$TRACE" || valid=no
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
