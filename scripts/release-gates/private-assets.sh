#!/usr/bin/env bash
# Public Actions receipts contain the inventory and digest only.
set -euo pipefail
case "$1" in
  kit|unpack)
    # Only the image field is substituted. Verify the actual signed archive
    # against source before exposing its contents to the guide interpreter.
    python3 - "$@" <<'KIT'
import hashlib, io, re, sys, tarfile
from pathlib import Path

mode, archive, image, *destination = sys.argv[1:]
source = Path("deploy/standalone")
root = Path(archive).name.removesuffix(".tar.gz")
if not re.fullmatch(r"signals-[0-9A-Za-z.-]+", root) or not re.fullmatch(r"[\w./:@-]+", image):
    sys.exit("invalid kit name or image")
members = {}
for name in (source / "MANIFEST").read_text().splitlines():
    if not name or name.startswith("#"):
        continue
    if Path(name).name != name or name in members or name == "CHECKSUMS.txt":
        sys.exit("invalid kit manifest")
    data = (source / name).read_bytes()
    if name == ".env.example":
        if data.count(b"\nSIGNALS_IMAGE=\n") != 1:
            sys.exit("unexpected image template")
        data = data.replace(b"\nSIGNALS_IMAGE=\n", f"\nSIGNALS_IMAGE={image}\n".encode())
    members[name] = data
members["CHECKSUMS.txt"] = "".join(f"{hashlib.sha256(b).hexdigest()}  {n}\n"
                                   for n, b in members.items()).encode()
if mode == "kit":
    with tarfile.open(archive, "x:gz") as tar:
        for name, data in members.items():
            item = tarfile.TarInfo(f"{root}/{name}")
            item.size, item.mode = len(data), 0o600
            tar.addfile(item, io.BytesIO(data))
else:
    out = Path(destination[0])
    out.mkdir(mode=0o700)
    with tarfile.open(archive, "r:gz") as tar:
        if tar.getnames() != [f"{root}/{n}" for n in members]:
            sys.exit("archive inventory mismatch")
        for item in tar:
            name = Path(item.name).name
            if not item.isfile() or item.mode != 0o600 or item.size != len(members[name]):
                sys.exit("unsafe kit entry")
            data = tar.extractfile(item).read()
            if data != members[name]:
                sys.exit(f"kit differs from approved source or image: {name}")
            (out / name).write_bytes(data)
KIT
    exit 0
    ;;
esac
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
