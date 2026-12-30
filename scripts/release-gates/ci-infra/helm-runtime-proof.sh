#!/usr/bin/env bash
# G_HELM_HET, Ops #94. Read the kubelet's running imageID, never infer
# container identity from the desired Deployment or a locally assigned tag.
set -euo pipefail

verify_running_image() {
  local ns=$1 pod=$2 expected=$3 source=$4 node observed image_id arch manifest platform want got
  observed=$(kubectl -n "$ns" get pod "$pod" -o json)
  node=$(jq -er '.spec.nodeName | select(length>0)' <<<"$observed")
  image_id=$(jq -er --arg expected "$expected" '
    select([.spec.containers[] | select(.name=="signals") | .image] == [$expected])
    | [.status.containerStatuses[] | select(.name=="signals" and .ready and .state.running) | .imageID]
    | select(length==1) | .[0] | select(test("(^|@)sha256:[a-f0-9]{64}$"))' <<<"$observed")
  arch=$(kubectl get node "$node" -o jsonpath='{.status.nodeInfo.architecture}')
  [[ "$arch" == amd64 || "$arch" == arm64 ]]
  # The approved OCI index and node-local imageID can differ following
  # kind load. Compare the config digest, which binds the rootfs layers
  # and entrypoint and survives registry -> Docker -> containerd transfer.
  manifest=$(docker buildx imagetools inspect --raw "$source")
  if jq -e 'has("manifests")' <<<"$manifest" >/dev/null; then
    platform=$(jq -er --arg arch "$arch" '
      [.manifests[] | select(.platform.os=="linux" and .platform.architecture==$arch) | .digest]
      | select(length==1) | .[0] | select(test("^sha256:[0-9a-f]{64}$"))' <<<"$manifest")
    manifest=$(docker buildx imagetools inspect --raw "${source%@*}@$platform")
  fi
  want=$(jq -er '.config.digest | select(test("^sha256:[0-9a-f]{64}$"))' <<<"$manifest")
  got=$(docker exec "$node" crictl inspecti "${image_id#*://}" | jq -er '.status.id')
  [[ "$got" == "$want" ]] || { echo "running image config $got != approved $want" >&2; return 1; }
  echo "Verified pod=$pod imageID=$image_id linux/$arch config=$got source=$source"
}

verify_policy() {
  local ns=$1 release=$2 db=$3 dns=$4
  kubectl -n "$ns" get networkpolicy "$release-signals" -o json |
    jq -e --arg rel "$release" --arg db "$db" --arg dns "$dns" '
      .spec | .podSelector.matchLabels == {"app.kubernetes.io/name":"signals","app.kubernetes.io/instance":$rel}
      and (.policyTypes|sort)==["Egress","Ingress"] and (.egress|length)==2
      and ([.egress[0].to[].ipBlock.cidr]|sort)==($db|split(",")|sort)
      and (.egress[0].ports|sort_by(.port))==[{"protocol":"TCP","port":3306},{"protocol":"TCP","port":5432}]
      and ([.egress[1].to[].ipBlock.cidr]|sort)==($dns|split(",")|sort)
      and (.egress[1].ports|sort_by(.protocol))==[{"protocol":"TCP","port":53},{"protocol":"UDP","port":53}]'
}

verify_denial() {
  local ns=$1 pod=$2 observer=$3 url="http://$4:$5/"
  # Bracket the denial with successful fetches of the same endpoint from
  # a different pod. Check for a TCP timeout *inside* the Signals container.
  # An exec failure, invalid image, HTTP error, or absent server cannot pass.
  [[ $(kubectl -n "$ns" exec "$observer" -c observer -- wget -T 5 -qO- "$url") == reachable ]] || return 1
  # shellcheck disable=SC2016
  kubectl -n "$ns" exec "$pod" -c signals -- sh -ec '
    if result=$(wget -T 4 -O- "$1" 2>&1); then echo "unexpected egress to $1"; exit 1; fi
    echo "$result"
    echo "$result" | grep -Eiq "timed out|timeout"
  ' _ "$url" || return 1
  [[ $(kubectl -n "$ns" exec "$observer" -c observer -- wget -T 5 -qO- "$url") == reachable ]] || return 1
  echo "NetworkPolicy blocked the live control endpoint $url from $pod"
}

verify_engine_rejection() {
  local error
  if error=$(helm template neg "$1" --set target.host=x --set target.engine=cockroach 2>&1); then
    echo "unsupported engine rendered successfully" >&2
    return 1
  fi
  # Helm 3 and Helm 4 spell the schema field differently.
  grep -Eq 'target[./]engine|engine "cockroach" is not supported' <<<"$error" ||
    { echo "unexpected render failure: $error" >&2; return 1; }
  echo "Unsupported engine rejected at render time"
}

# A short-lived pod avoids ambiguity about which restart produced the logs.
# No data volume, API token, database credentials or service account token.
verify_loader_rejection() {
  local ns=$1 name=$2 image_ref=$3 configmap=$4 expected logs
  case "$name" in
    neg-loader) expected='unknown target field "bogus_field"' ;;
    neg-auth) expected='auth_method "secret_store" requires sslmode=verify-full (got "require")' ;;
    *) return 1 ;;
  esac
  kubectl -n "$ns" create -f - <<YAML || return 1
apiVersion: v1
kind: Pod
metadata:
  name: $name
  labels: { app: signals-negative }
spec:
  restartPolicy: Never
  activeDeadlineSeconds: 60
  automountServiceAccountToken: false
  securityContext:
    runAsNonRoot: true
    runAsUser: 10001
    seccompProfile: { type: RuntimeDefault }
  volumes:
    - name: config
      configMap: { name: $configmap }
  containers:
    - name: signals
      image: "$image_ref"
      imagePullPolicy: IfNotPresent
      command: ["/usr/local/bin/signals", "--config", "/etc/signals/signals.yaml"]
      securityContext:
        allowPrivilegeEscalation: false
        readOnlyRootFilesystem: true
        capabilities: { drop: ["ALL"] }
      volumeMounts:
        - { name: config, mountPath: /etc/signals, readOnly: true }
YAML
  kubectl -n "$ns" wait --for=jsonpath='{.status.phase}'=Failed "pod/$name" --timeout=75s || return 1
  kubectl -n "$ns" get pod "$name" -o json |
    jq -e --arg image "$image_ref" '
      .status.phase=="Failed" and .status.reason!="DeadlineExceeded"
      and [.spec.containers[] | select(.name=="signals") | .image]==[$image]
      and [.status.containerStatuses[] | select(.name=="signals" and .restartCount==0)
           | .state.terminated | select(.reason=="Error") | .exitCode]==[1]' >/dev/null || return 1
  logs=$(kubectl -n "$ns" logs "$name" -c signals) || return 1
  grep -Fq "$expected" <<<"$logs" ||
    { echo "$name failed without expected diagnostic: $expected" >&2; return 1; }
  echo "Verified rejection of $name: $expected"
}
