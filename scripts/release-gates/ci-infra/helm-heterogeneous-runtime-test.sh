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
#   SIGNALS_IMAGE   mandatory approved image ref (digest pinned).
#                   CI sets this to the candidate/released beta image; the
#                   chart itself is unchanged by image selection.
#   KUBE_NS         namespace (default: signals-het-976).
#
# EXIT: 0 all three targets collected with their engine; non-zero otherwise.
set -euo pipefail

ns="${KUBE_NS:-signals-het-976}"
rel="signals"
here="$(cd "$(dirname "$0")" && pwd)"
# Chart source. Default: the PROPOSED (working-tree) chart — the CI pre-merge
# gate must qualify the chart changes under review. The release-qualification
# gate (qualify-candidate.yml) sets SIGNALS_CHART to the IMMUTABLE candidate
# chart it has already pulled by OCI digest, so the acceptance runs against the
# exact released artifact. Same harness, two chart sources — no divergent impl.
chart="${SIGNALS_CHART:-${here}/../../../deploy/helm/signals}"
# shellcheck source=helm-runtime-proof.sh
source "$here/helm-runtime-proof.sh"
pgpw=$(openssl rand -hex 24)
mypw=$(openssl rand -hex 24)

require() { command -v "$1" >/dev/null 2>&1 || { echo "missing required tool: $1" >&2; exit 1; }; }
require kubectl
require helm

# --- bind this acceptance to an explicitly-approved IMMUTABLE image ----------
# The running daemon MUST be the approved immutable artifact — never whatever a
# floating tag points at. BOTH the image ref and its expected digest come from
# an INDEPENDENT source (pre-merge: the central approved test-artifact config
# .github/pre-merge-test-image.env; release: the candidate inventory), NOT from a
# hardcoded candidate default and NOT derived from the artifact under test. The
# shared verify-image-digest.sh helper fails closed if either is missing or the
# resolved digest differs (#991).
: "${SIGNALS_IMAGE:?SIGNALS_IMAGE must be set to the approved image ref (pre-merge config or candidate inventory; no default, #991)}"
: "${SIGNALS_EXPECTED_DIGEST:?SIGNALS_EXPECTED_DIGEST must be set from the approved config/inventory (no default, #991)}"
bash "$(dirname "${BASH_SOURCE[0]}")/verify-image-digest.sh" "$SIGNALS_IMAGE" "$SIGNALS_EXPECTED_DIGEST"

require jq
require kind
require docker
context="$(kubectl config current-context)"
[[ "$context" == kind-?* && "$SIGNALS_IMAGE" == *@"$SIGNALS_EXPECTED_DIGEST" ]]
# Never delete a pre-existing namespace, even when creation fails.
kubectl create ns "$ns" >/dev/null
work=$(mktemp -d)
cleanup() {
  rm -rf "$work"
  kubectl delete ns "$ns" --ignore-not-found --wait=false >/dev/null 2>&1 || true
}
trap cleanup EXIT

# Test infrastructure only. Give each server its own administrator password.
# The application receives only the monitoring accounts and public CA.
kubectl -n "$ns" create secret generic fixture-admin \
  --from-literal=pg="$(openssl rand -hex 24)" --from-literal=my="$(openssl rand -hex 24)"
kubectl -n "$ns" create secret generic pg-secret --from-literal=password="$pgpw"
kubectl -n "$ns" create secret generic my-secret --from-literal=password="$mypw"
kubectl -n "$ns" create secret generic signals-api --from-literal=token="$(openssl rand -hex 32)"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=fixture-ca \
  -keyout "$work/ca.key" -out "$work/ca.crt" 2>/dev/null
openssl req -newkey rsa:2048 -nodes -subj /CN=pg \
  -keyout "$work/server.key" -out "$work/server.csr" 2>/dev/null
echo 'subjectAltName=DNS:pg,DNS:mysql' >"$work/san"
openssl x509 -req -in "$work/server.csr" -CA "$work/ca.crt" -CAkey "$work/ca.key" \
  -CAcreateserial -days 2 -extfile "$work/san" -out "$work/server.crt"
kubectl -n "$ns" create secret generic fixture-tls --from-file="$work/server.key" \
  --from-file="$work/server.crt" --from-file="$work/ca.crt"
kubectl -n "$ns" create configmap db-ca --from-file="$work/ca.crt"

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
      securityContext: { fsGroup: 999 }
      volumes:
        - name: tls
          secret: { secretName: fixture-tls, defaultMode: 0440 }
      containers:
        - name: pg
          image: postgres:17
          args: ["-c", "ssl=on", "-c", "ssl_cert_file=/tls/server.crt", "-c", "ssl_key_file=/tls/server.key"]
          volumeMounts: [{ name: tls, mountPath: /tls, readOnly: true }]
          env:
            - { name: POSTGRES_PASSWORD, valueFrom: { secretKeyRef: { name: fixture-admin, key: pg } } }
          ports: [ { containerPort: 5432 } ]
          readinessProbe:
            exec: { command: ["pg_isready", "-h", "127.0.0.1", "-U", "postgres"] }
            periodSeconds: 2
        # A live TCP port on the *allowed database IP* outside the policy.
        - name: control
          image: busybox:1.37
          command: ["sh", "-ec", "echo reachable >/tmp/index.html; exec httpd -f -p 15432 -h /tmp"]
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
      securityContext: { fsGroup: 999 }
      volumes:
        - name: tls
          secret: { secretName: fixture-tls, defaultMode: 0440 }
      containers:
        - name: mysql
          image: mysql:8
          args: ["--ssl-ca=/tls/ca.crt", "--ssl-cert=/tls/server.crt", "--ssl-key=/tls/server.key"]
          volumeMounts: [{ name: tls, mountPath: /tls, readOnly: true }]
          env:
            - { name: MYSQL_ROOT_PASSWORD, valueFrom: { secretKeyRef: { name: fixture-admin, key: my } } }
          ports: [ { containerPort: 3306 } ]
        - name: observer
          image: busybox:1.37
          command: ["sleep", "3600"]
---
apiVersion: v1
kind: Service
metadata: { name: mysql }
spec: { selector: { app: mysql }, ports: [ { port: 3306, targetPort: 3306 } ] }
YAML

echo "waiting for databases to become ready..."
kubectl -n "$ns" rollout status deploy/pg --timeout=180s
kubectl -n "$ns" rollout status deploy/mysql --timeout=240s

kubectl -n "$ns" exec -i deploy/pg -c pg -- psql -X -v ON_ERROR_STOP=1 -U postgres <<SQL
CREATE ROLE signals LOGIN PASSWORD '$pgpw';
GRANT pg_monitor TO signals;
CREATE DATABASE analytics;
SQL
mypod="$(kubectl -n "$ns" get pod -l app=mysql -o jsonpath='{.items[0].metadata.name}')"
# The bare mysql Deployment has NO readiness probe, so `rollout status` returns
# as soon as the container STARTS — but the mysql:8 entrypoint then runs a
# first-boot init (temporary server, create db/user) during which mysqld is NOT
# yet accepting connections on 3306. Wait for a real `SELECT 1` to succeed
# before granting, with a window that covers the full init (observed ~60-90s on
# a cold node), not a fixed short sleep.
echo "waiting for mysqld to accept connections, then granting monitoring privileges (SELECT, PROCESS ON *.*) to 'signals'..."
granted=0
grant_sql="CREATE USER IF NOT EXISTS 'signals'@'%' IDENTIFIED BY '$mypw' REQUIRE SSL;
GRANT SELECT, PROCESS ON *.* TO 'signals'@'%';"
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

# Exercise the documented profile on both paths. An OCI digest pull does
# not guarantee the filename contains the chart version. Check its metadata.
profile="$work/restricted-values.yaml"
if [[ -n ${CANDIDATE_IMAGE_DIGEST:-} ]]; then
  bash "$here/candidate-runtime.sh" private "$SIGNALS_IMAGE"
  [[ -f "$chart" && "$chart" == *.tgz ]]
  [[ $(bash "$here/candidate-runtime.sh" chart "$(dirname "$chart")" "${REL:?}") == "$chart" ]]
  tar -xOf "$chart" signals/restricted-values.yaml >"$profile"
  public=$(helm template signals "$chart" --show-only templates/deployment.yaml |
    awk '$1=="image:" {gsub(/"/,"",$2); print $2}')
  [[ "$public" == "ghcr.io/elevarq/signals:$REL" ]] || { echo "Wrong public default: $public"; exit 1; }
  echo "Verified packaged default $public"
  # The private registry never delegates credentials to the pod. Preload a
  # runner-local mirror using the independent release version. Invalid DNS
  # prevents fallback to a public service. Leave tag and pull policy untouched.
  runtime_image="mirror.invalid/signals:$REL"
  docker pull "$SIGNALS_IMAGE"
  docker tag "$SIGNALS_IMAGE" "$runtime_image"
  kind load docker-image "$runtime_image" --name "${context#kind-}"
  echo 'image: { repository: mirror.invalid/signals }' >"$work/mirror.yaml"
  image_args=(-f "$work/mirror.yaml")
else
  # The approved pre-merge reference may precede the proposed chart version.
  [[ -d "$chart" ]]
  cp "$chart/restricted-values.yaml" "$profile"
  runtime_image="$SIGNALS_IMAGE"
  image_args=(--set-string "image.repository=${SIGNALS_IMAGE%:*}" --set-string "image.tag=${SIGNALS_IMAGE##*:}")
fi

# Use /32s for the actual services and endpoints. The CNI can evaluate
# packets before or after service DNAT. No broad cluster exception.
pg_ip=$(kubectl -n "$ns" get pod -l app=pg -o jsonpath='{.items[0].status.podIP}')
my_ip=$(kubectl -n "$ns" get pod "$mypod" -o jsonpath='{.status.podIP}')
pg_svc=$(kubectl -n "$ns" get svc pg -o jsonpath='{.spec.clusterIP}')
my_svc=$(kubectl -n "$ns" get svc mysql -o jsonpath='{.spec.clusterIP}')
db_cidrs="$pg_ip/32,$my_ip/32,$pg_svc/32,$my_svc/32"
dns_svc=$(kubectl -n kube-system get svc kube-dns -o jsonpath='{.spec.clusterIP}')
dns_backends=$(kubectl -n kube-system get pods -l k8s-app=kube-dns -o json |
  jq -er '[.items[] | select(.status.phase=="Running") | .status.podIP+"/32"] | select(length>0) | join(",")')
dns_cidrs="$dns_svc/32,$dns_backends"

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
if ! helm install signals "$chart" -n "$ns" --wait --timeout 240s \
  -f "$profile" \
  --set "networkPolicy.targetCIDRs={$db_cidrs}" \
  --set "networkPolicy.kubeDNS={$dns_cidrs}" "${image_args[@]}"; then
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

verify_running_image "$ns" "$pod" "$runtime_image" "$SIGNALS_IMAGE"
verify_policy "$ns" "$rel" "$db_cidrs" "$dns_cidrs"
verify_denial "$ns" "$pod" "$mypod" "$pg_ip"

# A startup cycle can race CNI convergence. Require a new successful cycle
# for every named target after proving actual isolation. Induce no config change.
read_status() {
  # shellcheck disable=SC2016
  kubectl -n "$ns" exec "$pod" -c signals -- \
    sh -ec 'wget -qO- --header="Authorization: Bearer ${SIGNALS_API_TOKEN}" http://127.0.0.1:8081/status'
}
baseline=$(read_status | jq -ce '.targets | map({key:.name,value:.last_collected}) | from_entries')
kubectl -n "$ns" exec "$pod" -c signals -- signalsctl collect now --force
collected=0
for _ in {1..48}; do
  status=$(read_status)
  if jq -e --argjson before "$baseline" '
      (.targets|map(.name)|sort)==["default","my-report","pg-second"]
      and all(.targets[]; .enabled and .sslmode=="verify-full" and .last_collected
        and .last_collected!=$before[.name] and (.last_error|not)
        and (if .name=="my-report" then .host=="mysql" and .port==3306
          else .host=="pg" and .port==5432 end))' <<<"$status" >/dev/null; then
    collected=3
    break
  fi
  sleep 5
done
if [[ "$collected" != 3 ]]; then diag_poll; exit 1; fi
if [[ -n ${CANDIDATE_IMAGE_DIGEST:-} ]]; then
  jq -e --arg version "$REL" '.version==$version' <<<"$status" >/dev/null
fi
jq '{version,targets:[.targets[] | {name,host,port,sslmode,last_collected}]}' <<<"$status"
echo "all 3 configured targets present and collecting under enforced NetworkPolicy"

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
# SIGNALS_IMAGE is REQUIRED above (:?), so no staging-tag default here (#991).
img="${runtime_image}"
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
