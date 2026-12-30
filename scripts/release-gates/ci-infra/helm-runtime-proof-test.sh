#!/usr/bin/env bash
# Local fixtures only. Exercise the production imageID -> config and policy checks.
set -euo pipefail
cd "$(dirname "$0")"
# shellcheck source=helm-runtime-proof.sh
source ./helm-runtime-proof.sh
hash() { printf 'sha256:%064d' "$1"; }
index="registry.example/signals@$(hash 1)"
ref="mirror.invalid/signals:1.0.0-rc.3"
pod_id="mirror.invalid/signals@$(hash 2)"
child=$(hash 3)
config=$(hash 4)
kubectl() {
  case "$*" in
    'get node worker -o jsonpath='*) echo amd64 ;;
    '-n ns get pod s -o json')
      jq -n --arg r "$ref" --arg id "$pod_id" '{spec:{nodeName:"worker",containers:[{name:"signals",image:$r}]},
        status:{containerStatuses:[{name:"signals",imageID:$id,ready:true,state:{running:{}}}]}}' ;;
    '-n ns get networkpolicy test-signals -o json') echo "$policy" ;;
    '-n ns exec other -c observer -- wget '*) echo "${control:-reachable}" ;;
    '-n ns exec s -c signals -- sh '*) return "${denied_rc:-0}" ;;
    *) return 1 ;;
  esac
}
docker() {
  case "$*" in
    "buildx imagetools inspect --raw $index")
      jq -n --arg d "$child" '{manifests:[{platform:{os:"linux",architecture:"amd64"},digest:$d}]}' ;;
    "buildx imagetools inspect --raw registry.example/signals@$child")
      jq -n --arg d "$config" '{config:{digest:$d}}' ;;
    "exec worker crictl inspecti $pod_id")
      jq -n --arg d "${actual:-$config}" '{status:{id:$d}}' ;;
    *) return 1 ;;
  esac
}
reject() {
  # Run with errexit, exactly like the live job.
  set +e
  (set -e; "$@") >/dev/null 2>&1
  local rc=$?
  set -e
  [[ $rc != 0 ]] || { echo "Accepted invalid fixture: $1"; exit 1; }
}
verify_running_image ns s "$ref" "$index"
actual=$(hash 5) reject verify_running_image ns s "$ref" "$index"
reject verify_running_image ns s "wrong:tag" "$index"
pod_id="" reject verify_running_image ns s "$ref" "$index"
policy='{"spec":{"policyTypes":["Ingress","Egress"],"podSelector":{"matchLabels":{"app.kubernetes.io/name":"signals","app.kubernetes.io/instance":"test"}},
 "egress":[{"to":[{"ipBlock":{"cidr":"db"}}],"ports":[{"protocol":"TCP","port":5432},{"protocol":"TCP","port":3306}]},
           {"to":[{"ipBlock":{"cidr":"dns"}}],"ports":[{"protocol":"UDP","port":53},{"protocol":"TCP","port":53}]}]}}'
verify_policy ns test db dns
policy=${policy/3306/null} reject verify_policy ns test db dns
verify_denial ns s other 10.1.2.3 15432
control=absent reject verify_denial ns s other 10.1.2.3 15432
denied_rc=1 reject verify_denial ns s other 10.1.2.3 15432
echo 'PASS running identity, live policy and paired control fixtures'

# Both checks must contact the intended URL. A second check of the first
# endpoint would leave destination restrictions untested.
kubectl() {
  [[ "${!#}" == "${expected_url:?}" ]] || return 1
  case "$*" in
    *' -c observer -- wget '*) echo reachable ;;
    *' -c signals -- sh '*) return 0 ;;
    *) return 1 ;;
  esac
}
expected_url=http://10.1.2.3:15432/ verify_denial ns s other 10.1.2.3 15432
expected_url=http://10.1.2.4:5432/ verify_denial ns s other 10.1.2.4 5432

helm() { echo "${helm_error:?}" >&2; return "${helm_rc:-1}"; }
helm_error='- target.engine: must be one of postgresql, mysql' verify_engine_rejection chart
helm_error="at '/target/engine': value must be one of" verify_engine_rejection chart
helm_error='chart not found' reject verify_engine_rejection chart
helm_rc=0 helm_error='target.engine' reject verify_engine_rejection chart

kubectl() {
  case "$*" in
    '-n ns create -f -')
      manifest=$(cat)
      for required in 'automountServiceAccountToken: false' 'restartPolicy: Never' 'runAsNonRoot: true'           'readOnlyRootFilesystem: true' 'allowPrivilegeEscalation: false' 'configMap: { name: fixture }'; do
        [[ "$manifest" == *"$required"* ]] || return 1
      done
      [[ "$manifest" != *persistentVolumeClaim* && "$manifest" != *secretKeyRef* ]] || return 1
      return "${create_rc:-0}" ;;
    '-n ns wait '*) return "${wait_rc:-0}" ;;
    '-n ns get pod '*)
      jq -n --arg ref "${image:-$ref}" --arg reason "${reason:-}" --arg phase "${phase:-Failed}" --argjson code "${code:-1}" '
        {spec:{containers:[{name:"signals",image:$ref}]},
         status:{phase:$phase,reason:$reason,containerStatuses:[{name:"signals",restartCount:0,
           state:{terminated:{exitCode:$code,reason:"Error"}}}]}}' ;;
    '-n ns logs '*) echo "$diagnostic"; return "${log_rc:-0}" ;;
    *) return 1 ;;
  esac
}
unknown='signals: load config: unknown target field "bogus_field"'
tls='target[0] (default): auth_method "secret_store" requires sslmode=verify-full (got "require")'
for case_name in neg-loader neg-auth; do
  diagnostic=$unknown
  if [[ $case_name == neg-auth ]]; then diagnostic=$tls; fi
  verify_loader_rejection ns "$case_name" "$ref" fixture
  create_rc=1 reject verify_loader_rejection ns "$case_name" "$ref" fixture
  wait_rc=1 reject verify_loader_rejection ns "$case_name" "$ref" fixture
  reason=DeadlineExceeded reject verify_loader_rejection ns "$case_name" "$ref" fixture
  phase=Unknown reject verify_loader_rejection ns "$case_name" "$ref" fixture
  phase=Succeeded reject verify_loader_rejection ns "$case_name" "$ref" fixture
  code=137 reject verify_loader_rejection ns "$case_name" "$ref" fixture
  image=wrong reject verify_loader_rejection ns "$case_name" "$ref" fixture
  log_rc=1 reject verify_loader_rejection ns "$case_name" "$ref" fixture
  diagnostic='unexpected API timeout' reject verify_loader_rejection ns "$case_name" "$ref" fixture
done
diagnostic=$unknown reject verify_loader_rejection ns neg-auth "$ref" fixture
diagnostic=$tls reject verify_loader_rejection ns neg-loader "$ref" fixture
echo 'PASS specific engine, strict loader and TLS rejection proofs'
