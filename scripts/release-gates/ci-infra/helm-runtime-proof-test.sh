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
verify_denial ns s other 10.1.2.3
control=absent reject verify_denial ns s other 10.1.2.3
denied_rc=1 reject verify_denial ns s other 10.1.2.3
echo 'PASS running identity, live policy and paired control fixtures'
