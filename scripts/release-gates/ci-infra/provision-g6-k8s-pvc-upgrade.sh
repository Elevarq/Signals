#!/usr/bin/env bash
#
# G6 populated-volume UPGRADE acceptance — KUBERNETES PVC variant (#961).
#
# This is acceptance-contract.md PROOF #3 (Kubernetes PVC, helm upgrade, Recreate
# strategy; specifications/singleton-store-upgrade.md STO-R001/R002). It is a
# SEPARATE, non-interchangeable acceptance from the #945 Docker named-volume variant
# (proof #2) and the offline data-layer test (proof #1): a Docker named-volume
# result MUST NOT be reported as a Kubernetes-PVC result, so this runner stands up a
# REAL kind cluster, installs the ACTUAL previously-distributed chart+image on a REAL
# PersistentVolumeClaim, and performs a REAL `helm upgrade` to the candidate image on
# the SAME PVC under the chart's hardcoded Recreate strategy.
#
# For each source version V (1.9.0, beta.1, beta.2, beta.3) + a clean candidate
# install: helm-install the era chart + the V image (digest-pinned, loaded into kind)
# against a live in-cluster PostgreSQL target with a least-privilege signals_ro role;
# let the daemon populate real state (instance identity + registered target +
# collection history/snapshots) on the PVC; QUIESCE the writer and capture a
# transactionally-consistent copy of /data/signals.db; `helm upgrade` to the CANDIDATE
# image on the SAME PVC (Recreate); assert migration completion, state preservation,
# collection after upgrade, restart idempotency, and no data loss. Fail loud; capture
# diagnostics before teardown (#923).
#
# The preservation ORACLE (assert_migrated/assert_preserved/assert_idempotent + the
# g6_* readers + G6_EMBEDDED_MIGRATIONS + the pinned G6_HISTORICAL digests) is REUSED
# verbatim from the Docker variant by sourcing provision-g6-upgrade.sh — ONE oracle,
# no reimplemented equivalent (#931 req 4).
#
# WRITER-QUIESCE + EXCLUSIVE-ACCESS discipline (the K8s-specific hazards):
#   * A capture is taken only AFTER the writer is quiesced (deployment scaled to 0),
#     never from a live pod — the SQLite store is WAL-mode and a live copy can tear.
#   * The terminated container's exit status is captured BEFORE the pod object is
#     removed; pod disappearance is NOT accepted as proof of a graceful stop, and a
#     non-graceful exit (SIGKILL/137) fails the leg.
#   * Before any reader mounts the PVC we assert NO pod still references the claim —
#     we do not assume ReadWriteOnce implies single-pod, nor rely on a detach event.
#   * The captured DB must pass PRAGMA integrity_check.
#
# Env: CANDIDATE_IMAGE_DIGEST (required, pinned <ref>@sha256:…). Exit 0 = every
# source-version upgrade + the clean install preserved state against the candidate on
# a real Kubernetes PVC.

set -euo pipefail
. "$(dirname "$0")/kind-create-retry.sh"  # #983: bounded kind-create retry

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# Reuse the #945 preservation oracle + pinned historical digests. provision-g6-
# upgrade.sh self-guards (returns before its Docker live runner when sourced), so this
# gives us ONLY the pure functions + G6_EMBEDDED_MIGRATIONS + G6_HISTORICAL.
# shellcheck source=scripts/release-gates/ci-infra/provision-g6-upgrade.sh
. "${here}/provision-g6-upgrade.sh"

: "${CANDIDATE_IMAGE_DIGEST:?G6 K8s-PVC upgrade requires CANDIDATE_IMAGE_DIGEST}"
bash "${here}/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image

for t in kind kubectl helm docker; do
  command -v "${t}" >/dev/null 2>&1 || { echo "G6-PVC: FAIL — required tool '${t}' not on PATH (install kind/kubectl/helm)" >&2; exit 1; }
done
command -v sqlite3 >/dev/null 2>&1 || { sudo apt-get update -qq && sudo apt-get install -y -qq sqlite3 >/dev/null; }

CLUSTER="signals-g6pvc"
CHART_OCI="oci://ghcr.io/elevarq/charts/signals"
REPO_CHART="${PVC_CANDIDATE_CHART:-$(cd "${here}/../../../deploy/helm/signals" && pwd)}"
RELEASE="s"                 # helm release name -> Service s-signals, PVC s-signals-data
TOKEN="g6pvc-local-only-token-abcdefghijklmnop"
PGPW="pw"
LOCALPORT=38081             # host side of the API port-forward (never 8080/8443)
work="$(mktemp -d)"
PF_PID=""

# chart version for a historical label (1.9.0 -> 1.9.0; beta.N -> 2.0.0-beta.N).
chart_version_for() { case "$1" in 1.9.0) echo 1.9.0 ;; beta.*) echo "2.0.0-${1}" ;; *) echo "$1" ;; esac; }

kill_pf() { [ -n "${PF_PID}" ] && kill "${PF_PID}" >/dev/null 2>&1 || true; PF_PID=""; }

# wait_with_timeout PID SECONDS — wait for a background PID, but give up after
# SECONDS. Returns 0 if the process exited 0 within the window, non-zero otherwise
# (including on timeout). Bash `wait` has no built-in timeout, so poll `kill -0`
# sub-second and reap the PID's real status with a final `wait` once it is gone.
wait_with_timeout() {
  local pid="$1" secs="$2" i
  for ((i = 0; i < secs * 5; i++)); do
    if ! kill -0 "${pid}" 2>/dev/null; then
      wait "${pid}"
      return $?
    fi
    sleep 0.2
  done
  return 124   # timed out, caller kills + reaps
}

cleanup() {
  kill_pf
  kind delete cluster --name "${CLUSTER}" >/dev/null 2>&1 || true
  rm -rf "${work}" 2>/dev/null || true
}
# shellcheck source=scripts/release-gates/ci-infra/capture-gate-diagnostics.sh
. "${here}/capture-gate-diagnostics.sh"
on_exit() {
  local rc=$?
  if [ "${rc}" != 0 ]; then
    echo "=== G6-PVC: capturing cluster diagnostics before teardown (#923) ===" >&2
    kubectl get pods,pvc,events -A >&2 2>&1 || true
    # #961: a cluster-wide snapshot alone is not enough to diagnose a crash-looping
    # daemon — capture, per signals namespace, the pod description + the current AND
    # previous container logs (a crash-looped container's fatal reason is only in the
    # PREVIOUS logs). Without this a boot-time config failure reads as an opaque
    # "install did not become ready".
    local dns
    for dns in $(kubectl get ns -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{end}' 2>/dev/null | grep -E '^g6-'); do
      echo "--- diagnostics for namespace ${dns} ---" >&2
      kubectl -n "${dns}" describe pods -l app.kubernetes.io/name=signals >&2 2>&1 || true
      kubectl -n "${dns}" logs -l app.kubernetes.io/name=signals --all-containers --tail=120 >&2 2>&1 || true
      echo "--- previous (pre-restart) container logs for ${dns} ---" >&2
      kubectl -n "${dns}" logs -l app.kubernetes.io/name=signals --all-containers --previous --tail=120 >&2 2>&1 || true
    done
  fi
  capture_gate_diagnostics g6-k8s-pvc || true
  cleanup
  exit "${rc}"
}
trap on_exit EXIT

echo "###### G6 KUBERNETES-PVC populated-upgrade acceptance vs ${CANDIDATE_IMAGE_DIGEST} ######"
kind_create_with_retry "${CLUSTER}" 120s

# load_image REF@DIGEST LOCALTAG — pull a digest-pinned image on the host and load it
# into the kind node under a stable local tag (so the chart can reference it with
# pullPolicy=Never — an air-gapped, immutable, exact-digest install).
load_image() {
  local ref="$1" localtag="$2"
  docker pull "${ref}" >/dev/null || { echo "G6-PVC: FAIL — cannot pull ${ref}" >&2; return 1; }
  docker tag "${ref}" "${localtag}"
  kind load docker-image "${localtag}" --name "${CLUSTER}" >/dev/null || { echo "G6-PVC: FAIL — kind load ${localtag} failed" >&2; return 1; }
}

# pg_up NS — a live PostgreSQL target + Service "pg" in NS, with a least-privilege
# signals_ro role (pg_monitor only), authenticated.
pg_up() {
  local ns="$1"
  kubectl -n "${ns}" apply -f - >/dev/null <<YAML
apiVersion: apps/v1
kind: Deployment
metadata: { name: pg, labels: { app: pg } }
spec:
  replicas: 1
  selector: { matchLabels: { app: pg } }
  template:
    metadata: { labels: { app: pg } }
    spec:
      containers:
        - name: pg
          image: postgres:17
          env:
            - { name: POSTGRES_PASSWORD, value: "${PGPW}" }
          ports: [ { containerPort: 5432 } ]
          readinessProbe:
            exec: { command: ["pg_isready","-U","postgres"] }
            initialDelaySeconds: 3
            periodSeconds: 3
---
apiVersion: v1
kind: Service
metadata: { name: pg }
spec:
  selector: { app: pg }
  ports: [ { port: 5432, targetPort: 5432 } ]
YAML
  kubectl -n "${ns}" rollout status deploy/pg --timeout=180s >/dev/null \
    || { echo "G6-PVC[${ns}]: FAIL — postgres target not ready" >&2; return 1; }
  # least-privilege monitoring role (pg_monitor only), over the local socket as postgres.
  kubectl -n "${ns}" exec deploy/pg -- psql -U postgres -v ON_ERROR_STOP=1 \
    -c "CREATE ROLE signals_ro LOGIN PASSWORD '${PGPW}'; GRANT pg_monitor TO signals_ro;" >/dev/null \
    || { echo "G6-PVC[${ns}]: FAIL — could not create least-priv signals_ro" >&2; return 1; }
}

# helm_install_or_upgrade MODE NS CHART IMAGE_REPO IMAGE_TAG [CHART_VERSION]
#   MODE=install|upgrade. Drives the one value interface verified identical across
#   1.9.0 / beta.* / candidate charts. Recreate strategy is hardcoded in the chart.
#   The in-cluster PostgreSQL target has no TLS, so the target uses sslmode=disable;
#   in the chart's default non-prod env the daemon hard-fails config validation on a
#   weak sslmode unless SIGNALS_ALLOW_INSECURE_PG_TLS=true (internal/config/config.go)
#   — injected via extraEnv (NOT in the chart's managed-env denylist; `--set-string`
#   so the boolean is not dropped). This mirrors the proven Docker G6 runner.
helm_release() {
  local mode="$1" ns="$2" chart="$3" repo="$4" tag="$5" cver="${6:-}"
  local verarg=(); [ -n "${cver}" ] && verarg=(--version "${cver}")
  helm "${mode}" "${RELEASE}" "${chart}" "${verarg[@]}" -n "${ns}" \
    --set image.repository="${repo}" --set image.tag="${tag}" --set image.pullPolicy=Never \
    --set target.host=pg --set target.port=5432 --set target.dbname=postgres \
    --set target.user=signals_ro --set target.sslmode=disable \
    --set target.passwordSecretName=pg-pw --set target.passwordSecretKey=password \
    --set 'extraEnv[0].name=SIGNALS_ALLOW_INSECURE_PG_TLS' --set-string 'extraEnv[0].value=true' \
    --set api.tokenSecretName=api-token --set api.tokenSecretKey=token \
    --set collector.pollInterval=5s \
    --set export.onCollect=true --set export.dest=/data/exports \
    --set persistence.enabled=true --set persistence.retain=false \
    --wait --timeout 300s
}

start_pf() { # NS — port-forward svc/s-signals LOCALPORT:8081 (background); wait reachable
  local ns="$1"
  kill_pf
  kubectl -n "${ns}" port-forward "svc/${RELEASE}-signals" "${LOCALPORT}:8081" >/dev/null 2>&1 &
  PF_PID=$!
  for _ in $(seq 1 30); do
    curl -fsS -o /dev/null "http://127.0.0.1:${LOCALPORT}/readyz" 2>/dev/null && return 0
    kill -0 "${PF_PID}" 2>/dev/null || break
    sleep 1
  done
  echo "G6-PVC[${ns}]: FAIL — API port-forward never became reachable" >&2; return 1
}

api() { curl -fsS -H "Authorization: Bearer ${TOKEN}" "$@"; }  # authenticated API

# capture_consistent NS LABEL DSTFILE — quiesce the daemon (scale deploy to 0),
# capture the terminated container's exit status BEFORE pod removal (reject a
# non-graceful stop / a pod that vanished without a confirmed graceful exit), verify
# NO pod still holds the PVC, then read /data/signals.db via a short-lived reader pod
# and gate on PRAGMA integrity_check. This is the K8s equivalent of the Docker
# variant's db_capture_consistent (graceful-stop → consistent copy).
capture_consistent() {
  local ns="$1" label="$2" dst="$3" pod ec reason cid0 rc0
  pod="$(kubectl -n "${ns}" get pod -l app.kubernetes.io/name=signals -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)"
  [ -n "${pod}" ] || { echo "G6-PVC[${label}]: FAIL — no signals pod to quiesce" >&2; return 1; }
  # Record the EXACT running container instance (containerID) + restartCount BEFORE
  # stopping it, so the terminated status we later read is unambiguously THIS
  # instance's shutdown — never an earlier restart's. A running containerID must
  # exist up front.
  cid0="$(kubectl -n "${ns}" get pod "${pod}" -o jsonpath='{.status.containerStatuses[0].containerID}' 2>/dev/null || true)"
  rc0="$(kubectl -n "${ns}" get pod "${pod}" -o jsonpath='{.status.containerStatuses[0].restartCount}' 2>/dev/null || true)"
  [ -n "${cid0}" ] || { echo "G6-PVC[${label}]: FAIL — could not identify the running container instance to quiesce" >&2; return 1; }
  # Capture the terminated exit status of THAT EXACT instance (containerID match)
  # BEFORE the pod is garbage-collected, using an EVENT-DRIVEN watch rather than
  # sampling. A Deployment scale-to-0 deletes a fast-exiting pod in well under a
  # second, and the kubelet sets state.terminated only in the brief pre-GC window; a
  # `kubectl get` poll (even sub-second) raced that window and lost it (run
  # 49003464113). A `kubectl get --watch` stream is established BEFORE the scale, so
  # the API server delivers every intermediate status update — including the
  # terminated-state update for this instance — even though the pod object is removed
  # microseconds later. The consumer reads ONLY state.terminated of the matching
  # containerID (never lastState, which would be a previous restart), so the evidence
  # is the exact instance's own graceful shutdown and nothing else. It exits on the
  # first match; a watch that never sees a terminated state for THIS containerID (pod
  # vanished with no observed graceful exit) fails CLOSED via the 90s timeout — pod
  # disappearance and an earlier restart's exit are NOT proof of a graceful stop.
  local termout="${work}/.term-${label}.$$"
  rm -f "${termout}" 2>/dev/null || true
  # Watch the exact pod; a python consumer reads the watch stream and writes
  # "exitCode reason" to ${termout} the instant it observes state.terminated on the
  # matching containerID, then exits. `kubectl get --watch -o json` emits the full
  # object (concatenated JSON documents) per event; the parser streams them with
  # raw_decode. python drives the whole watch itself (it spawns kubectl as a child and
  # terminates it on the first match), so there is no lingering-kubectl / SIGPIPE-lag
  # problem — the process group dies deterministically the moment the match is found.
  G6_CID="${cid0}" G6_NS="${ns}" G6_POD="${pod}" G6_OUT="${termout}" python3 -u -c '
import json,os,signal,subprocess,sys
cid=os.environ["G6_CID"]
p=subprocess.Popen(["kubectl","-n",os.environ["G6_NS"],"get","pod",os.environ["G6_POD"],
                    "--watch","--output-watch-events=false","-o","json"],
                   stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True)
dec=json.JSONDecoder(); buf=""
def finish(line):
    with open(os.environ["G6_OUT"],"w") as f: f.write(line)
    try: p.send_signal(signal.SIGTERM)
    except Exception: pass
    try: p.wait(timeout=5)
    except Exception:
        try: p.kill()
        except Exception: pass
    sys.exit(0)
for chunk in iter(lambda: p.stdout.read(4096), ""):
    buf+=chunk
    while buf:
        buf=buf.lstrip()
        if not buf: break
        try: obj,idx=dec.raw_decode(buf)
        except ValueError: break
        buf=buf[idx:]
        cs=(obj.get("status",{}).get("containerStatuses") or [{}])[0]
        if cs.get("containerID")!=cid: continue          # exact instance only
        t=cs.get("state",{}).get("terminated") or {}     # current state only, never an earlier restart
        ec=t.get("exitCode")
        if ec is None: continue
        finish("%s %s" % (ec, t.get("reason","") or "-"))
sys.exit(3)   # stream ended with no terminated state observed for this instance
' &
  local watch_pid=$!
  # Give the watch a moment to establish, then quiesce the writer (scale to 0).
  sleep 1
  kubectl -n "${ns}" scale deploy/"${RELEASE}-signals" --replicas=0 >/dev/null
  # Bound the observation: the chart's terminationGracePeriod is the K8s default 30s
  # and the daemon drains in <=20s, so 90s is a wide safety margin.
  ec=""; reason=""
  if wait_with_timeout "${watch_pid}" 90; then
    read -r ec reason < "${termout}" 2>/dev/null || true
  else
    kill "${watch_pid}" >/dev/null 2>&1 || true
    wait "${watch_pid}" 2>/dev/null || true
  fi
  rm -f "${termout}" 2>/dev/null || true
  [ -n "${ec}" ] || { echo "G6-PVC[${label}]: FAIL — did not observe a terminated exit status for the exact running instance (${pod} container ${cid0##*/}, restartCount=${rc0}) before pod removal — pod disappearance / an earlier restart's state is not proof of a graceful stop" >&2; return 1; }
  [ "${ec}" = "0" ] || { echo "G6-PVC[${label}]: FAIL — the quiesced instance did not shut down gracefully (exit=${ec} reason=${reason}; 137=SIGKILL) — not a writer-quiesced capture" >&2; return 1; }
  echo "G6-PVC[${label}]: graceful stop confirmed for the exact instance (container ${cid0##*/} exit=0 reason=${reason}) before pod removal" >&2
  # Pod fully gone + NO remaining writer references the claim (do NOT assume RWO => single-pod).
  kubectl -n "${ns}" wait --for=delete "pod/${pod}" --timeout=90s >/dev/null 2>&1 || true
  local holders
  holders="$(kubectl -n "${ns}" get pods -o json 2>/dev/null \
    | python3 -c 'import json,sys;
pods=json.load(sys.stdin).get("items",[])
h=[p["metadata"]["name"] for p in pods
   for v in (p.get("spec",{}).get("volumes") or [])
   if (v.get("persistentVolumeClaim") or {}).get("claimName")=="'"${RELEASE}"'-signals-data"
   and p.get("metadata",{}).get("name")!="g6-reader"]
print(" ".join(h))' 2>/dev/null || true)"
  [ -z "${holders}" ] || { echo "G6-PVC[${label}]: FAIL — PVC ${RELEASE}-signals-data still referenced by writer pod(s): ${holders} — refusing to mount a reader on a possibly-active volume" >&2; return 1; }
  # Short-lived reader mounts the SAME claim read-only; copy the quiesced DB out.
  kubectl -n "${ns}" delete pod g6-reader --ignore-not-found >/dev/null 2>&1 || true
  kubectl -n "${ns}" apply -f - >/dev/null <<YAML
apiVersion: v1
kind: Pod
metadata: { name: g6-reader }
spec:
  restartPolicy: Never
  # The writer pod runs with fsGroup 10001 (chart securityContext), so the local-path
  # PV's /data is group 10001 (and may be 0700/0750 on the directory). The reader
  # mounts the claim READ-ONLY, so kubelet performs NO fsGroup chown that could
  # disturb the quiesced store; we declare runAsUser 0 + fsGroup 10001 so the reader
  # can read /data regardless of the writer's directory mode (root reads any group,
  # and the supplemental group matches 10001). Without this an ownership/mode mismatch
  # would surface as an opaque "could not copy /data/signals.db".
  securityContext:
    runAsUser: 0
    fsGroup: 10001
  containers:
    - name: r
      image: busybox:1.36
      command: ["sh","-c","sleep 600"]
      volumeMounts: [ { name: data, mountPath: /data, readOnly: true } ]
  volumes:
    - name: data
      persistentVolumeClaim: { claimName: ${RELEASE}-signals-data, readOnly: true }
YAML
  kubectl -n "${ns}" wait --for=condition=Ready pod/g6-reader --timeout=120s >/dev/null \
    || { echo "G6-PVC[${label}]: FAIL — reader pod could not mount the PVC (volume may not have been released)" >&2; return 1; }
  rm -f "${dst}" "${dst}-wal" "${dst}-shm" 2>/dev/null || true
  kubectl cp "${ns}/g6-reader:/data/signals.db" "${dst}" >/dev/null 2>&1 \
    || { echo "G6-PVC[${label}]: FAIL — could not copy /data/signals.db from the reader" >&2; return 1; }
  # fold any residual WAL sidecar, then integrity_check is the hard gate.
  if kubectl cp "${ns}/g6-reader:/data/signals.db-wal" "${dst}-wal" >/dev/null 2>&1; then
    sqlite3 "${dst}" "PRAGMA wal_checkpoint(TRUNCATE);" >/dev/null 2>&1 || true
  fi
  kubectl -n "${ns}" delete pod g6-reader --ignore-not-found >/dev/null 2>&1 || true
  local ic; ic="$(sqlite3 "${dst}" 'PRAGMA integrity_check;' 2>/dev/null | tail -1)"
  [ "${ic}" = "ok" ] || { echo "G6-PVC[${label}]: FAIL — captured DB failed PRAGMA integrity_check (got '${ic}')" >&2; return 1; }
  rm -f "${dst}-wal" "${dst}-shm" 2>/dev/null || true
}

scale_up_ready() { # NS LABEL — restart (scale to 1) + wait ready via a fresh port-forward
  local ns="$1" label="$2"
  kubectl -n "${ns}" scale deploy/"${RELEASE}-signals" --replicas=1 >/dev/null
  kubectl -n "${ns}" rollout status deploy/"${RELEASE}-signals" --timeout=180s >/dev/null \
    || { echo "G6-PVC[${label}]: FAIL — candidate not ready after restart on the same PVC" >&2; return 1; }
  start_pf "${ns}" || return 1
}

upgrade_leg() { # label old_image_ref
  local label="$1" old="$2"
  local ns="g6-${label//./-}"
  local cver; cver="$(chart_version_for "${label}")"
  local pre="${work}/pre-${label}.db" post="${work}/post-${label}.db" post2="${work}/post2-${label}.db"
  echo "=== G6-PVC[${label}]: install chart ${cver} + image ${old} on a real PVC ==="
  kubectl create namespace "${ns}" >/dev/null
  kubectl -n "${ns}" create secret generic pg-pw --from-literal=password="${PGPW}" >/dev/null
  kubectl -n "${ns}" create secret generic api-token --from-literal=token="${TOKEN}" >/dev/null
  pg_up "${ns}" || return 1
  load_image "${old}" "g6src:${label}" || return 1
  helm_release install "${ns}" "${CHART_OCI}" "g6src" "${label}" "${cver}" \
    || { echo "G6-PVC[${label}]: FAIL — historical install (chart ${cver}) did not become ready" >&2; return 1; }
  start_pf "${ns}" || return 1

  echo "G6-PVC[${label}]: populate — force a collection on the historical install"
  api -X POST "http://127.0.0.1:${LOCALPORT}/collect/now" >/dev/null 2>&1 || true
  sleep 8   # poll_interval=5s + export_on_collect — let the daemon persist a snapshot

  echo "=== G6-PVC[${label}]: QUIESCE historical (graceful, writer-quiesced consistent capture) ==="
  capture_consistent "${ns}" "${label}" "${pre}" || return 1
  { [ -n "$(g6_instance_id "${pre}")" ] && [ "$(g6_snapshot_count "${pre}")" -ge 1 ]; } \
    || { echo "G6-PVC[${label}]: FAIL — historical install not populated (instance_id/snapshots absent in the consistent pre-state)" >&2; return 1; }
  echo "G6-PVC[${label}]: pre-upgrade state — instance=$(g6_instance_id "${pre}") targets=$(g6_target_fp "${pre}" | tr '\n' ';') snapshots=$(g6_snapshot_count "${pre}")"

  echo "=== G6-PVC[${label}]: helm upgrade to the CANDIDATE image on the SAME PVC (Recreate) ==="
  helm_release upgrade "${ns}" "${REPO_CHART}" "g6cand" "cand" \
    || { echo "G6-PVC[${label}]: FAIL — helm upgrade to candidate did not become ready (migration/startup failure)" >&2; return 1; }
  start_pf "${ns}" || return 1
  curl -fsS -o /dev/null "http://127.0.0.1:${LOCALPORT}/readyz" || { echo "G6-PVC[${label}]: FAIL — candidate /readyz not ready post-upgrade" >&2; return 1; }
  api -o /dev/null "http://127.0.0.1:${LOCALPORT}/status" || { echo "G6-PVC[${label}]: FAIL — candidate authenticated API not reachable post-upgrade" >&2; return 1; }

  echo "G6-PVC[${label}]: candidate collects post-upgrade (new snapshot on the migrated store)"
  api -X POST "http://127.0.0.1:${LOCALPORT}/collect/now" >/dev/null 2>&1 || true
  sleep 8
  capture_consistent "${ns}" "${label}" "${post}" || return 1
  assert_migrated   "${label}" "${post}" || return 1
  assert_preserved  "${label}" "${pre}" "${post}" || return 1
  [ "$(g6_snapshot_count "${post}")" -gt "$(g6_snapshot_count "${pre}")" ] \
    || { echo "G6-PVC[${label}]: FAIL — candidate produced no NEW snapshot after upgrade (collection broken post-migration)" >&2; return 1; }

  echo "G6-PVC[${label}]: restart candidate on the SAME PVC — migration idempotent, no state loss"
  scale_up_ready "${ns}" "${label}" || return 1
  capture_consistent "${ns}" "${label}" "${post2}" || return 1
  assert_idempotent "${label}" "${post}" "${post2}" || return 1
  assert_preserved  "${label}" "${pre}" "${post2}" || return 1

  kill_pf
  helm uninstall "${RELEASE}" -n "${ns}" >/dev/null 2>&1 || true
  kubectl delete namespace "${ns}" --wait=false >/dev/null 2>&1 || true
  echo "G6-PVC[${label}]: PASS — ${old} -> candidate on a real PVC: migrated, state preserved, collect works, restart idempotent"
}

# Load the candidate image into kind ONCE, up front — BEFORE the historical upgrade
# legs, because each leg's `helm upgrade` to g6cand:cand runs with pullPolicy=Never
# and would otherwise ErrImageNeverPull (the image must already be on the node). It
# is reused by every upgrade leg + the clean-install leg.
load_image "${CANDIDATE_IMAGE_DIGEST}" "g6cand:cand" || exit 1

# Historical upgrade matrix (shared pinned digests).
# G6_SINGLE_LABEL (optional, branch-scoped fast-iteration only): when set to one
# historical label (e.g. 1.9.0) the runner validates ONLY that leg and skips the rest
# of the matrix + the clean install, so a single leg's full upgrade path can be
# iterated in ~2 min instead of the ~7-min 5-leg gate. It is NEVER the final gate —
# the mandatory gate runs with G6_SINGLE_LABEL unset (full 4-leg + clean matrix).
: "${G6_SINGLE_LABEL:=}"
while IFS='|' read -r label old; do
  [ -n "${label}" ] || continue
  [ -z "${G6_SINGLE_LABEL}" ] || [ "${label}" = "${G6_SINGLE_LABEL}" ] || continue
  upgrade_leg "${label}" "${old}" || { echo "G6-PVC: FATAL — ${label} -> candidate K8s-PVC upgrade failed" >&2; exit 1; }
done <<EOF
${G6_HISTORICAL}
EOF

if [ -n "${G6_SINGLE_LABEL}" ]; then
  echo "G6-PVC: SINGLE-LEG fast-iteration (${G6_SINGLE_LABEL}) complete — clean install + remaining legs skipped. This is NOT the final gate; run with G6_SINGLE_LABEL unset for the full matrix."
  exit 0
fi

# Clean candidate install leg on a fresh PVC.
echo "=== G6-PVC[clean]: clean candidate install on a fresh PVC ==="
ns="g6-clean"
kubectl create namespace "${ns}" >/dev/null
kubectl -n "${ns}" create secret generic pg-pw --from-literal=password="${PGPW}" >/dev/null
kubectl -n "${ns}" create secret generic api-token --from-literal=token="${TOKEN}" >/dev/null
pg_up "${ns}" || exit 1
# g6cand:cand was loaded into kind up front (before the historical legs).
helm_release install "${ns}" "${REPO_CHART}" "g6cand" "cand" || { echo "G6-PVC[clean]: FAIL — clean candidate install not ready" >&2; exit 1; }
start_pf "${ns}" || exit 1
curl -fsS -o /dev/null "http://127.0.0.1:${LOCALPORT}/readyz" || { echo "G6-PVC[clean]: FAIL — clean /readyz" >&2; exit 1; }
api -X POST "http://127.0.0.1:${LOCALPORT}/collect/now" >/dev/null 2>&1 || true
sleep 8
capture_consistent "${ns}" clean "${work}/clean.db" || exit 1
assert_migrated clean "${work}/clean.db" || exit 1
{ [ -n "$(g6_instance_id "${work}/clean.db")" ] && [ "$(g6_snapshot_count "${work}/clean.db")" -ge 1 ]; } \
  || { echo "G6-PVC[clean]: FAIL — clean install did not populate a snapshot" >&2; exit 1; }
scale_up_ready "${ns}" clean || exit 1
capture_consistent "${ns}" clean "${work}/clean2.db" || exit 1
assert_idempotent clean "${work}/clean.db" "${work}/clean2.db" || exit 1
kill_pf
echo "G6-PVC[clean]: PASS — clean candidate install on a real PVC: migrate + collect + idempotent restart"

# Note: the candidate image is loaded once (g6cand:cand) and reused across every
# upgrade leg's `helm upgrade` + the clean install; only the historical source images
# differ per leg.

# Digest-bound real-execution evidence (#944 pattern). variant explicitly records
# kubernetes-pvc so this can NEVER be confused with the Docker named-volume proof.
python3 "${here}/emit-provision-evidence.py" \
  --out "${GATE_DIAG_DIR:-$(pwd)/gate-diagnostics}/g6-k8s-pvc/g6-k8s-pvc-evidence.json" \
  --digest "${CANDIDATE_IMAGE_DIGEST}" --gate G6.upgrade.kubernetes-pvc \
  --assertions migrated,instance_identity_preserved,targets_preserved,credential_refs_preserved,collection_history_preserved,snapshot_metadata_preserved,collect_after_upgrade,restart_idempotent,clean_install,writer_quiesced_graceful_capture,exclusive_pvc_access,integrity_check \
  --targets "1.9.0,beta.1,beta.2,beta.3,clean" \
  --observed "variant=kubernetes-pvc,strategy=Recreate,access_mode=ReadWriteOnce"

echo "G6-PVC: PASS — populated KUBERNETES-PVC upgrade from 1.9.0/beta.1/beta.2/beta.3 + clean install, all preserved against ${CANDIDATE_IMAGE_DIGEST} (helm upgrade, Recreate strategy, real PersistentVolumeClaim)."
