#!/usr/bin/env bash
# Candidate-only checks shared by independent release gates. Never change the image or its volumes.
set -euo pipefail
case "${1:?expected private, uid or chart}" in
  private)
    [[ "${CANDIDATE_REGISTRY:-}" =~ ^[0-9]{12}\.dkr\.ecr\.us-east-1\.amazonaws\.com$ ]] || exit 1
    [[ "$2" == "${CANDIDATE_IMAGE_DIGEST:?missing inventory image}" ]] || exit 1
    [[ "${2%@*}" == "$CANDIDATE_REGISTRY/elevarq/signals-candidates" ]] || exit 1
    [[ "${2#*@}" =~ ^sha256:[0-9a-f]{64}$ ]] || exit 1
    ;;
  uid)
    # Inspect the default user and Docker population on a disposable private volume.
    uid="$(docker run --rm --network none --entrypoint sh "${CANDIDATE_IMAGE_DIGEST:?}" -ec '
      test "$(id -un)" = signals
      test "$(id -u)" = "$(id -g)"
      test "$(stat -c %u:%g:%a /data)" = "$(id -u):$(id -g):700"
      test -w /data
      id -u')"
    [[ "$uid" =~ ^[1-9][0-9]*$ ]] || exit 1
    echo "$uid"
    ;;
  chart)
    # A digest pull may yield signals@sha256-….tgz. Check content, not the filename.
    files=("$2"/*.tgz)
    [[ ${#files[@]} == 1 && -f "${files[0]}" && -n "$3" ]] || exit 1
    metadata="$(helm show chart "${files[0]}")"
    grep -Fxq 'name: signals' <<< "$metadata" || exit 1
    for key in version appVersion; do
      grep -Fxq -e "$key: $3" -e "$key: \"$3\"" <<< "$metadata" || exit 1
    done
    echo "${files[0]}"
    ;;
  *) exit 2 ;;
esac
