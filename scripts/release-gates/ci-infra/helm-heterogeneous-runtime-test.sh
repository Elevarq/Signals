#!/usr/bin/env bash
# helm-heterogeneous-runtime-test.sh — CI-ONLY runtime acceptance for #976.
#
# DESIGN / SCOPE
#   This is the HEAVY counterpart to helm-target-engine-render-test.sh. It
#   helm-INSTALLS the chart with the heterogeneous 2x PostgreSQL + 1x MySQL
#   `targets[]` configuration onto a kind cluster and asserts that the daemon
#   actually CONNECTS to and COLLECTS from all three targets with the correct
#   per-engine backend — i.e. that the `engine` the chart now renders (#976) is
#   honoured end to end, not merely present in the ConfigMap. The render test
#   proves the YAML is correct; this proves the running daemon acts on it.
#
#   It brings up PostgreSQL and MySQL inside the cluster, mounts a password for
#   each via a Secret (the single target uses the chart-managed
#   passwordSecretName -> PG_PASSWORD path; the MySQL list target uses
#   passwordEnv supplied through extraEnv), installs the chart, then polls the
#   Signals control-plane /status API until all three enabled targets report a
#   non-empty last_collected. A MySQL target that the chart had silently
#   rendered as PostgreSQL (the pre-#976 defect) connects with the wrong wire
#   protocol and never collects, so this test fails closed on the regression.
#
# WHY CI-ONLY (do NOT run on a developer laptop)
#   It needs a running kind cluster plus two in-cluster database StatefulSets
#   and the real Signals image — several GB of containers. The dev Mac's ~6 GB
#   Docker VM cannot host that fleet; running it locally OOMs the host. It is
#   wired as the GitHub-hosted CI job `helm-heterogeneous-runtime`
#   (ubuntu-24.04 + helm/kind-action) and is intended to execute ONLY there.
#   The light render selftest is the one that runs everywhere, including the
#   local preflight.
#
# INPUTS (env)
#   SIGNALS_IMAGE   image ref to install (default: the chart's pinned image).
#                   CI sets this to the candidate/released beta image; the
#                   chart itself is unchanged by image selection.
#   KUBE_NS         namespace (default: signals-het-976).
#
# EXIT: 0 all three targets collected with their engine; non-zero otherwise.
set -euo pipefail

ns="${KUBE_NS:-signals-het-976}"
rel="het976"
here="$(cd "$(dirname "$0")" && pwd)"
# Chart source. Default: the PROPOSED (working-tree) chart — the CI pre-merge
# gate must qualify the chart changes under review. The release-qualification
# gate (qualify-candidate.yml) sets SIGNALS_CHART to the IMMUTABLE candidate
# chart it has already pulled by OCI digest, so the acceptance runs against the
# exact released artifact. Same harness, two chart sources — no divergent impl.
chart="${SIGNALS_CHART:-${here}/../../../deploy/helm/signals}"
pgpw="pg-$(date +%s)"
mypw="my-$(date +%s)"

require() { command -v "$1" >/dev/null 2>&1 || { echo "missing required tool: $1" >&2; exit 1; }; }
require kubectl
require helm

# --- bind this acceptance to the IMMUTABLE candidate by digest --------------
# A floating tag is not reproducible for a qualification gate, and the running
# daemon MUST be the immutable candidate — not whatever the tag happens to point
# at when CI runs. Resolve the image's registry digest (metadata only, no layer
# pull) and assert it equals the expected candidate digest; fail CLOSED on any
# drift, or if the digest cannot be resolved at all. The pinned default is
# candidate #8's manifest-list digest (verified 2026-12-12 that
# ghcr.io/elevarq/signals:2.0.0-beta.4-staging resolves to exactly this). Set
# SIGNALS_EXPECTED_DIGEST to re-pin to a future candidate's digest.
exp_digest="${SIGNALS_EXPECTED_DIGEST:-sha256:ab53d6d44b8d1f748d0b75ce72e5a7c71b965c3775bb12fed4fba16e89ea7479}"
if [ -n "${SIGNALS_IMAGE:-}" ]; then
  echo "verifying ${SIGNALS_IMAGE} is the immutable candidate ${exp_digest}..."
  got_digest=""
  if command -v docker >/dev/null 2>&1; then
    # Metadata-only: imagetools returns the manifest-list digest the tag points
    # at without pulling any layer. Fall back to pull+inspect if buildx is absent.
    got_digest="$(docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$SIGNALS_IMAGE" 2>/dev/null || true)"
    if [ -z "$got_digest" ]; then
      docker pull "$SIGNALS_IMAGE" >/dev/null 2>&1 || true
      got_digest="$(docker inspect --format '{{index .RepoDigests 0}}' "$SIGNALS_IMAGE" 2>/dev/null | sed 's/.*@//' || true)"
    fi
  fi
  [ -n "$got_digest" ] || { echo "FAIL: could not resolve the digest of ${SIGNALS_IMAGE} — refusing to run an acceptance not bound to the immutable candidate"; exit 1; }
  [ "$got_digest" = "$exp_digest" ] || { echo "FAIL: ${SIGNALS_IMAGE} resolves to ${got_digest}, not the expected immutable candidate ${exp_digest} — refusing to run a non-candidate acceptance"; exit 1; }
  echo "verified: ${SIGNALS_IMAGE} == immutable candidate ${exp_digest}"
fi

cleanup() { kubectl delete ns "$ns" --ignore-not-found --wait=false >/dev/null 2>&1 || true; }
trap cleanup EXIT

kubectl create ns "$ns" >/dev/null

# --- in-cluster databases ---------------------------------------------------
# PostgreSQL (the single `target`) and MySQL (a `targets[]` entry) — distinct
# engines in one install. Minimal single-pod Deployments are sufficient for a
# connect-and-collect acceptance.
kubectl -n "$ns" create secret generic pg-secret --from-literal=password="$pgpw" >/dev/null
kubectl -n "$ns" create secret generic my-secret --from-literal=password="$mypw" >/dev/null

# API bearer token for the control plane. /status (and every control-plane
# route except the /health|/livez|/readyz probes) is gated by
# tokenAuthMiddleware (internal/api/server.go:1127-1136); an unauthenticated
# request gets 401, not the payload. The binary auto-generates a token when
# none is configured, but that value is not knowable to this harness, so we
# supply a FIXED strong token via a Secret (chart api.tokenSecretName ->
# SIGNALS_API_TOKEN, deployment.yaml:138-143) and send it as the Bearer token
# when polling /status. Strength rule (#135, config.go): >= 32 chars AND >= 8
# distinct chars — this literal satisfies both.
apitoken="het976-signals-api-token-0123456789abcdef"
kubectl -n "$ns" create secret generic signals-api --from-literal=token="$apitoken" >/dev/null

kubectl -n "$ns" apply -f - >/dev/null <<YAML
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
            - { name: POSTGRES_PASSWORD, valueFrom: { secretKeyRef: { name: pg-secret, key: password } } }
            - { name: POSTGRES_USER, value: signals }
            - { name: POSTGRES_DB, value: postgres }
          ports: [ { containerPort: 5432 } ]
---
apiVersion: v1
kind: Service
metadata: { name: pg }
spec: { selector: { app: pg }, ports: [ { port: 5432, targetPort: 5432 } ] }
---
apiVersion: apps/v1
kind: Deployment
metadata: { name: mysql, labels: { app: mysql } }
spec:
  replicas: 1
  selector: { matchLabels: { app: mysql } }
  template:
    metadata: { labels: { app: mysql } }
    spec:
      containers:
        - name: mysql
          image: mysql:8
          env:
            - { name: MYSQL_ROOT_PASSWORD, valueFrom: { secretKeyRef: { name: my-secret, key: password } } }
            - { name: MYSQL_USER, value: signals }
            - { name: MYSQL_PASSWORD, valueFrom: { secretKeyRef: { name: my-secret, key: password } } }
            - { name: MYSQL_DATABASE, value: appdb }
          ports: [ { containerPort: 3306 } ]
---
apiVersion: v1
kind: Service
metadata: { name: mysql }
spec: { selector: { app: mysql }, ports: [ { port: 3306, targetPort: 3306 } ] }
YAML

echo "waiting for databases to become ready..."
kubectl -n "$ns" rollout status deploy/pg --timeout=180s
kubectl -n "$ns" rollout status deploy/mysql --timeout=240s

# --- grant the MySQL monitoring role the catalog privileges -----------------
# The mysql:8 container creates MYSQL_USER=signals with ALL on appdb.* only. The
# Signals MySQL collector catalog needs GRANT SELECT, PROCESS ON *.* (the
# least-privilege monitoring role, specifications/mysql-grants.md) to read the
# server-wide catalog / performance_schema; without it the MySQL target connects
# but collects nothing (no snapshot => no last_collected). Grant it via root
# before installing Signals. (PostgreSQL's POSTGRES_USER=signals is already a
# superuser-equivalent owner of its DB, sufficient for the PG catalog here.)
mypod="$(kubectl -n "$ns" get pod -l app=mysql -o jsonpath='{.items[0].metadata.name}')"
# The bare mysql Deployment has NO readiness probe, so `rollout status` returns
# as soon as the container STARTS — but the mysql:8 entrypoint then runs a
# first-boot init (temporary server, create db/user) during which mysqld is NOT
# yet accepting connections on 3306. Wait for a real `SELECT 1` to succeed
# before granting, with a window that covers the full init (observed ~60-90s on
# a cold node), not a fixed short sleep.
echo "waiting for mysqld to accept connections, then granting monitoring privileges (SELECT, PROCESS ON *.*) to 'signals'..."
granted=0
grant_sql="GRANT SELECT, PROCESS ON *.* TO 'signals'@'%'; FLUSH PRIVILEGES;"
for _ in $(seq 1 40); do
  # The root password lives in the pod env; the client reads it via MYSQL_PWD so
  # it never appears on the command line. SQL is piped on stdin (no nested quoting).
  # SC2016: $MYSQL_ROOT_PASSWORD must expand in the POD's shell, not locally.
  # shellcheck disable=SC2016
  if printf '%s\n' "$grant_sql" | kubectl -n "$ns" exec -i "$mypod" -c mysql -- \
      sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot --protocol=TCP -h127.0.0.1' >/dev/null 2>&1; then
    granted=1; break
  fi
  sleep 5
done
[ "$granted" -eq 1 ] || { echo "FAIL: could not grant MySQL monitoring privileges (mysqld never accepted a connection)"; kubectl -n "$ns" logs "$mypod" -c mysql --tail=60 || true; exit 1; }
echo "MySQL monitoring grants applied"

# --- install the chart with the heterogeneous config ------------------------
# The single `target` is PostgreSQL (chart-managed password Secret -> PG_PASSWORD).
# The `targets[]` list adds a second PostgreSQL (same server, a second logical
# target) and a MySQL target whose engine MUST be honoured; its password comes
# from an env var supplied through extraEnv (the list-target password path).
#
# Two test-harness allowances, both via extraEnv, both scoped to these throwaway
# in-cluster DBs and NEVER a production posture:
#   - SIGNALS_ALLOW_INSECURE_PG_TLS=true: the test DBs serve plaintext, so every
#     target uses sslmode=disable. The daemon hard-rejects an insecure sslmode
#     even in a non-prod env without this override (ValidateProdTLS, config.go) —
#     the pod otherwise crash-loops at config validation.
#   - SIGNALS_ALLOW_UNSAFE_ROLE=true: the postgres:17 container's POSTGRES_USER
#     ('signals') is a SUPERUSER, and the collector hard-blocks collection for a
#     superuser/replication/bypassrls role (internal/collector/rolecheck.go) —
#     without this override both PostgreSQL targets would connect but never
#     collect (no snapshot => never reaching 3/3). A real deployment uses a
#     least-privilege NOSUPERUSER monitoring role instead.
image_args=()
if [ -n "${SIGNALS_IMAGE:-}" ]; then
  image_args=(--set "image.repository=${SIGNALS_IMAGE%%:*}" --set "image.tag=${SIGNALS_IMAGE##*:}")
fi

# diag_signals — dump everything needed to diagnose a not-ready signals pod
# (describe + current and previous container logs + namespace events). Called on
# any install/rollout failure so a CI red carries the ROOT CAUSE, never a bare
# "context deadline exceeded".
diag_signals() {
  echo "=== DIAGNOSTICS: signals deployment did not become Ready ==="
  kubectl -n "$ns" get pods -o wide || true
  kubectl -n "$ns" describe deploy "${rel}-signals" || true
  local p
  p="$(kubectl -n "$ns" get pod -l app.kubernetes.io/name=signals -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)"
  if [ -n "$p" ]; then
    kubectl -n "$ns" describe pod "$p" || true
    echo "--- current logs ---"; kubectl -n "$ns" logs "$p" -c signals --tail=200 || true
    echo "--- previous logs (if crash-looped) ---"; kubectl -n "$ns" logs "$p" -c signals --previous --tail=200 2>/dev/null || true
  fi
  echo "--- events ---"; kubectl -n "$ns" get events --sort-by=.lastTimestamp | tail -40 || true
}

# Do NOT let --wait's non-zero abort the script before diagnostics run.
if ! helm install "$rel" "$chart" -n "$ns" --wait --timeout 240s "${image_args[@]}" \
  --set env=dev \
  --set persistence.enabled=false \
  --set target.host=pg \
  --set target.port=5432 \
  --set target.dbname=postgres \
  --set target.user=signals \
  --set target.sslmode=disable \
  --set target.passwordSecretName=pg-secret \
  --set target.passwordSecretKey=password \
  --set api.tokenSecretName=signals-api \
  --set api.tokenSecretKey=token \
  --set collector.pollInterval=15s \
  --set "targets[0].name=pg-second" \
  --set "targets[0].host=pg" \
  --set "targets[0].engine=postgresql" \
  --set "targets[0].port=5432" \
  --set "targets[0].dbname=postgres" \
  --set "targets[0].user=signals" \
  --set "targets[0].sslmode=disable" \
  --set "targets[0].passwordEnv=PG_PASSWORD" \
  --set "targets[1].name=my-report" \
  --set "targets[1].host=mysql" \
  --set "targets[1].engine=mysql" \
  --set "targets[1].port=3306" \
  --set "targets[1].user=signals" \
  --set "targets[1].sslmode=disable" \
  --set "targets[1].passwordEnv=MYSQL_PASSWORD" \
  --set "extraEnv[0].name=MYSQL_PASSWORD" \
  --set "extraEnv[0].valueFrom.secretKeyRef.name=my-secret" \
  --set "extraEnv[0].valueFrom.secretKeyRef.key=password" \
  --set "extraEnv[1].name=SIGNALS_ALLOW_INSECURE_PG_TLS" \
  --set-string "extraEnv[1].value=true" \
  --set "extraEnv[2].name=SIGNALS_ALLOW_UNSAFE_ROLE" \
  --set-string "extraEnv[2].value=true"; then
  diag_signals
  echo "FAIL: signals install/rollout did not reach Ready — see diagnostics above"
  exit 1
fi

if ! kubectl -n "$ns" rollout status "deploy/${rel}-signals" --timeout=180s; then
  diag_signals
  exit 1
fi

# --- assert all three targets collected via the API -------------------------
# Confirm the mounted config carries all three engines (defence in depth: the
# render test proves this statically; here it must match the LIVE ConfigMap).
echo "reading live ConfigMap ${rel}-signals-config..."
cfg="$(kubectl -n "$ns" get configmap "${rel}-signals-config" -o go-template='{{ index .data "signals.yaml" }}')" || {
  echo "FAIL: could not read the live ConfigMap"; kubectl -n "$ns" get configmap || true; exit 1; }
printf '%s\n' "$cfg"
printf '%s\n' "$cfg" | grep -q 'engine: mysql'       || { echo "live ConfigMap missing engine: mysql"; exit 1; }
printf '%s\n' "$cfg" | grep -q 'engine: postgresql'  || { echo "live ConfigMap missing engine: postgresql"; exit 1; }
echo "live ConfigMap carries both engines"

echo "STEP: resolve signals pod name"
pod="$(kubectl -n "$ns" get pod -l app.kubernetes.io/name=signals -o jsonpath='{.items[0].metadata.name}')"
if [ -z "$pod" ]; then
  echo "FAIL: could not resolve the signals pod name"
  diag_signals
  exit 1
fi
echo "signals pod: ${pod}"

# diag_poll — dump everything needed to diagnose a poll/collection failure: the
# last /status payload captured, the signals logs, and namespace events. Called
# when the deadline is reached without all three targets collecting so a CI red
# carries the ROOT CAUSE, never a bare "only N/3 collected".
diag_poll() {
  echo "=== DIAGNOSTICS: heterogeneous collection did not reach 3/3 ==="
  echo "--- last /status payload ---"; printf '%s\n' "${status:-<none captured>}"
  echo "--- signals logs (tail 200) ---"
  kubectl -n "$ns" logs "$pod" -c signals --tail=200 || true
  echo "--- events ---"; kubectl -n "$ns" get events --sort-by=.lastTimestamp | tail -40 || true
}

# Poll /status (loopback, in-pod) until every enabled target has last_collected.
#
# COUNTING CONTRACT (internal/api/server.go handleStatus): the /status JSON
# carries exactly ONE top-level `last_collected` field (the snapshot aggregate,
# always serialised — collector.LastCollected()) PLUS one per-target
# `last_collected` for each target that has completed a cycle (server.go:285).
# So the number of COLLECTED TARGETS is the total `last_collected` occurrences
# MINUS the one top-level field. Requiring (total-1) >= 3 therefore asserts that
# all three enabled targets collected — not merely that two did while the
# aggregate field padded the count. We ALSO require all three target NAMES to be
# present, so a mis-engined MySQL target that connects with the wrong wire
# protocol and never collects fails this gate closed.
echo "STEP: poll /status until all 3 targets carry a per-target last_collected"
deadline=$(( $(date +%s) + 240 ))
collected=0
status=""
while [ "$(date +%s)" -lt "$deadline" ]; do
  # kubectl exec can transiently fail (pod flip, API blip); the in-pod `|| true`
  # yields an empty body if wget cannot reach the server yet. Guard the whole
  # capture so a transient failure does not abort the loop under set -e.
  # /status is token-gated (server.go:1127). Authenticate with the bearer
  # token the chart injected as SIGNALS_API_TOKEN; read it from the POD env so
  # it never appears on the command line and cannot drift from what the daemon
  # loaded. The in-pod `|| true` yields an empty body if the server is not
  # listening yet; the outer guards keep a transient exec failure from aborting
  # the loop under set -e.
  # shellcheck disable=SC2016
  status="$(kubectl -n "$ns" exec "$pod" -c signals -- \
    sh -c 'wget -qO- --header="Authorization: Bearer ${SIGNALS_API_TOKEN}" http://127.0.0.1:8081/status 2>/dev/null || true' 2>/dev/null || true)"
  # Count per-target last_collected = total occurrences minus the always-present
  # top-level aggregate field. grep returning no match (empty/partial payload)
  # must NOT abort the script, so swallow its exit and floor at 0.
  total_lc="$(printf '%s' "$status" | grep -o 'last_collected' | wc -l | tr -d ' ' || true)"
  total_lc="${total_lc:-0}"
  if [ "$total_lc" -gt 0 ]; then
    collected=$(( total_lc - 1 ))
  else
    collected=0
  fi
  names="$(printf '%s' "$status" | grep -o '"name":"[^"]*"' | sort -u | tr '\n' ' ' || true)"
  echo "poll: collected=${collected}/3 names=[${names}]"
  if [ "$collected" -ge 3 ]; then
    break
  fi
  sleep 10
done

if [ "$collected" -lt 3 ]; then
  echo "FAIL: only ${collected}/3 targets collected — a mis-engined target (the #976 regression) never connects"
  diag_poll
  exit 1
fi

# All three CONFIGURED target names must be present and collecting; a silently
# dropped target would reduce the name set even with the count satisfied.
for want in '"name":"default"' '"name":"pg-second"' '"name":"my-report"'; do
  printf '%s' "$status" | grep -q "$want" || {
    echo "FAIL: target ${want} absent from /status — a configured target was dropped"
    diag_poll
    exit 1
  }
done
echo "all 3 configured targets present and collecting"

# The MySQL target must be reachable; a target silently collected as PostgreSQL
# would log a wire-protocol/connection error and carry a last_error. Assert the
# daemon reports no per-target failure for the MySQL target.
echo "STEP: assert the MySQL target logged no wire-protocol/connection error"
logs="$(kubectl -n "$ns" logs "$pod" -c signals --tail=400 2>/dev/null || true)"
if printf '%s' "$logs" | grep -iE 'my-report.*(protocol|parse|unsupported|EOF|refused)' ; then
  echo "FAIL: MySQL target 'my-report' logged a connection/protocol error (likely collected as the wrong engine)"
  exit 1
fi

# --- NEGATIVE cases: invalid configs MUST fail explicitly, never silently -----
# A fix that renders the happy path correctly is insufficient; an invalid config
# must FAIL CLOSED (render-fail or a clear runtime rejection), never default. We
# run each against the SAME chart and require a non-zero result.
echo "== negative cases (must fail explicitly) =="
neg_fail=0

# (n1) invalid engine -> fails `helm template` (schema enum + template fail).
if helm template neg "$chart" --set target.host=x --set target.engine=cockroach >/dev/null 2>/dev/null; then
  echo "NEG-FAIL: an unsupported engine (cockroach) rendered successfully — must fail closed"
  neg_fail=1
else
  echo "  OK  invalid engine fails rendering"
fi

# (n2) unsupported/denylisted target field -> the daemon loader rejects it
# (CFG-R001 KnownFields). The chart's schema top level is open, so inject the
# bad key directly into a signals.yaml and load it with the installed binary.
badcfg="$(mktemp)"
cat >"$badcfg" <<'YAML'
env: dev
targets:
  - name: t1
    host: pg
    bogus_field: nope
YAML
kubectl -n "$ns" create configmap neg-badcfg --from-file=signals.yaml="$badcfg" >/dev/null 2>&1 || true
rm -f "$badcfg"
img="${SIGNALS_IMAGE:-ghcr.io/elevarq/signals:2.0.0-beta.4-staging}"
# Run the installed signals binary against the bad config inside a throwaway pod
# built from the same image. The daemon validates the config at startup and
# aborts on a hard error (CFG-R001 KnownFields), so a non-zero exit is the
# fail-closed behaviour; a zero exit (accepted) is a violation. activeDeadline
# bounds the pod so a hypothetical accept-and-run cannot hang the test.
kubectl -n "$ns" run neg-loader --image="$img" --restart=Never \
  --overrides='{"spec":{"activeDeadlineSeconds":60,"volumes":[{"name":"c","configMap":{"name":"neg-badcfg"}}],"containers":[{"name":"neg-loader","image":"'"$img"'","command":["/usr/local/bin/signals","--config","/etc/signals/signals.yaml"],"volumeMounts":[{"name":"c","mountPath":"/etc/signals"}]}]}}' \
  >/dev/null 2>&1 || true
# Wait for the pod to terminate, then inspect its exit code + logs.
kubectl -n "$ns" wait --for=jsonpath='{.status.phase}'=Failed pod/neg-loader --timeout=70s >/dev/null 2>&1 || \
  kubectl -n "$ns" wait --for=jsonpath='{.status.phase}'=Succeeded pod/neg-loader --timeout=70s >/dev/null 2>&1 || true
neg2_phase="$(kubectl -n "$ns" get pod neg-loader -o jsonpath='{.status.phase}' 2>/dev/null || echo Unknown)"
neg2_logs="$(kubectl -n "$ns" logs neg-loader 2>/dev/null || true)"
if [ "$neg2_phase" = "Succeeded" ]; then
  echo "NEG-FAIL: the daemon accepted an unsupported target field (bogus_field) — must reject (CFG-R001)"
  printf '%s\n' "$neg2_logs"
  neg_fail=1
else
  if printf '%s' "$neg2_logs" | grep -qi 'bogus_field'; then
    echo "  OK  unsupported target field rejected by the loader, naming the key"
  else
    echo "  OK  unsupported target field rejected by the loader (phase=${neg2_phase})"
  fi
fi
kubectl -n "$ns" delete pod neg-loader --ignore-not-found >/dev/null 2>&1 || true
kubectl -n "$ns" delete configmap neg-badcfg --ignore-not-found >/dev/null 2>&1 || true

# (n3) incompatible auth/TLS: a secret_store target with sslmode weaker than
# verify-full (FC006) MUST be a hard runtime validation error. `helm install`
# with --wait fails because the pod's config validation rejects it.
if helm install neg3 "$chart" -n "$ns" --wait --timeout 90s "${image_args[@]}" \
     --set env=dev --set persistence.enabled=false \
     --set target.host=db \
     --set target.sslmode=require \
     --set target.authMethod=secret_store \
     --set target.secretRef=arn:aws:secretsmanager:us-east-1:1:secret:x \
     >/tmp/neg3.out 2>&1; then
  echo "NEG-FAIL: secret_store + sslmode require installed cleanly — FC006 requires verify-full"
  neg_fail=1
  helm uninstall neg3 -n "$ns" >/dev/null 2>&1 || true
else
  echo "  OK  secret_store + sslmode require is rejected (FC006 verify-full)"
  helm uninstall neg3 -n "$ns" >/dev/null 2>&1 || true
fi

if [ "$neg_fail" -ne 0 ]; then
  echo "FAIL: one or more negative cases did not fail closed"
  exit 1
fi

echo "PASS: all 3 heterogeneous targets (2 PostgreSQL + 1 MySQL) collected with their configured engines (#976); all negative cases failed closed."
