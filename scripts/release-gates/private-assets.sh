#!/usr/bin/env bash
# Public Actions receipts contain the inventory and digest only.
set -euo pipefail
repo=${CANDIDATE_REGISTRY}/elevarq/signals-candidate-assets
case "$1" in
  store)
    [[ $GITHUB_RUN_ID =~ ^[0-9]+$ && $GITHUB_RUN_ATTEMPT =~ ^[0-9]+$ ]]
    mkdir receipt
    cp dist/inventory.json receipt/
    (cd dist && oras push --export-manifest ../receipt/manifest "$repo:run-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT" ./*)
    digest="sha256:$(sha256sum receipt/manifest | cut -d' ' -f1)"
    printf '%s\n' "$digest" >receipt/assets.digest
    cosign sign --yes "$repo@$digest"
    ;;
  fetch)
    receipt=$2
    dest=$3
    run=$4
    [[ $run =~ ^[0-9]+$ ]]
    sha=$(jq -er '.source_sha' "$receipt/inventory.json")
    [[ $sha =~ ^[a-f0-9]{40}$ ]]
    gh api "repos/Elevarq/Signals/actions/runs/$run" | jq -e --arg sha "$sha" '
      .head_sha == $sha and .path == ".github/workflows/release-staged.yml" and
      .head_branch == "main" and .event == "workflow_dispatch" and .conclusion == "success"' >/dev/null
    digest=$(cat "$receipt/assets.digest")
    [[ $digest =~ ^sha256:[a-f0-9]{64}$ ]]
    cosign verify --certificate-identity 'https://github.com/Elevarq/Signals/.github/workflows/release-staged.yml@refs/heads/main' \
      --certificate-oidc-issuer https://token.actions.githubusercontent.com \
      --certificate-github-workflow-sha "$sha" "$repo@$digest" >/dev/null
    oras pull "$repo@$digest" -o "$dest"
    cmp "$receipt/inventory.json" "$dest/inventory.json"
    (cd "$dest" && sha256sum --strict -c SHA256SUMS)
    ;;
  *) exit 2 ;;
esac
