#!/usr/bin/env bash
# Match literal shell variable references in source wiring assertions.
# shellcheck disable=SC2016
# RQ-R004, RID-R003 and HMT-R011. Exercise the qualification boundary offline.
set -euo pipefail
cd "$(dirname "$0")"
export CANDIDATE_REGISTRY=123456789012.dkr.ecr.us-east-1.amazonaws.com
pin="sha256:$(printf 'a%.0s' {1..64})"
export CANDIDATE_IMAGE_DIGEST="$CANDIDATE_REGISTRY/elevarq/signals-candidates@$pin"
runtime() { bash ./candidate-runtime.sh "$@"; }
reject() { if runtime "$@" >/dev/null 2>&1; then echo "accepted invalid $1" >&2; exit 1; fi; }
runtime private "$CANDIDATE_IMAGE_DIGEST"
reject private "other/$CANDIDATE_IMAGE_DIGEST"
reject private "${CANDIDATE_IMAGE_DIGEST%?}b"
for ref in "$CANDIDATE_REGISTRY/elevarq/signals-candidates:latest" "$CANDIDATE_REGISTRY/elevarq/workbench-candidates@$pin" "other.dkr.ecr.us-east-1.amazonaws.com/elevarq/signals-candidates@$pin"; do
  CANDIDATE_IMAGE_DIGEST="$ref" reject private "$ref"
done
CANDIDATE_REGISTRY="" reject private "$CANDIDATE_IMAGE_DIGEST"

temp="$(mktemp -d)"
trap 'rm -rf "$temp"' EXIT
export PATH="$temp:$PATH"
cat > "$temp/docker" <<'END'
#!/usr/bin/env bash
[[ "$*" == "run --rm --network none --entrypoint sh $CANDIDATE_IMAGE_DIGEST "* ]] || exit 1
echo "$PROBE_UID"
END
chmod +x "$temp/docker"
[[ "$(PROBE_UID=1001 runtime uid)" == 1001 ]]
for uid in 0 '' abc; do PROBE_UID="$uid" reject uid; done
cat > "$temp/helm" <<'END'
#!/usr/bin/env bash
[[ "$1 $2" == "show chart" ]] && cat "$3"
END
chmod +x "$temp/helm"
archive="$temp/signals@sha256-deadbeef.tgz"
reject chart "$temp" 1.2.3
printf 'name: signals\nversion: 1.2.3\nappVersion: "1.2.3"\n' >"$archive"
[[ "$(runtime chart "$temp" 1.2.3)" == "$archive" ]]
reject chart "$temp" 1.2.4
for bad in 'name: wrong' 'appVersion: 1.2.4'; do
  { grep -v "^${bad%%:*}:" "$archive"; echo "$bad"; } > "$temp/change"
  mv "$archive" "$temp/orig"; mv "$temp/change" "$archive"
  reject chart "$temp" 1.2.3
  mv "$temp/orig" "$archive"
done
cp "$archive" "$temp/other.tgz"
reject chart "$temp" 1.2.3
grep -Fq 'kind load docker-image "$runtime_image"' helm-heterogeneous-runtime-test.sh
grep -Fq 'verify_running_image "$ns" "$pod"' helm-heterogeneous-runtime-test.sh
grep -Fq 'verify_policy "$ns" "$rel"' helm-heterogeneous-runtime-test.sh
grep -Fq 'verify_denial "$ns" "$pod"' helm-heterogeneous-runtime-test.sh
bash ./helm-runtime-proof-test.sh
grep -Fq 'img="${runtime_image}"' helm-heterogeneous-runtime-test.sh
grep -Fq 'run_signals g6-clean "${CANDIDATE_IMAGE_DIGEST}" 38103 "${clean_vol}" fresh' provision-g6-upgrade.sh
grep -Fq 'SIGNALS_UID=10001' provision-g6-upgrade.sh
if grep -q -- '--user ' provision-storage.sh; then exit 1; fi
echo 'PASS candidate staging identity, chart metadata, fresh vs historical storage and kind image binding'
