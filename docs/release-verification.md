# Release verification

[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/13020/badge)](https://www.bestpractices.dev/projects/13020)

Use Bash and Cosign 3 for the checks below. They apply to staged Signals
releases built and promoted from `main`, including `v2.0.0-beta.5`. Verify
the signatures **before** installing. Stop if a digest, identity, attestation
or expected release record is missing or disagrees.

## Choose the release and digests

1. Open the [official release](https://github.com/Elevarq/Signals/releases)
   approved for your installation. Check the version, source commit and
   published channels. Only use a mirror confirmed for that release.
2. Compare the image digest in the release record with the digest in the
   matching standalone bundle or your independently approved deployment
   record. Use the full multi-platform index digest, including `sha256:`.
   A version tag or a single platform's digest cannot substitute for it.
3. For Helm, obtain the **separate chart OCI manifest digest**. The archive
   checksum in `SHA256SUMS` identifies the packaged file.

The [build](https://github.com/Elevarq/Signals/actions/workflows/release-staged.yml)
signs the image and attests the SPDX document.
[Qualification](https://github.com/Elevarq/Signals/actions/workflows/qualify-candidate.yml)
tests the recorded digests.
[Promotion](https://github.com/Elevarq/Signals/actions/workflows/promote-candidate.yml)
publishes the approved artifacts and signs the public chart. When auditing
a release, match these runs to the original build commit and digests.
Qualification may use a later test harness. A valid build signature alone
does not establish release approval.

## Verify the image

Set `IMAGE_DIGEST` in your shell to the approved index digest. The following
commands check the GHCR image signature and its signed SPDX attestation.
Both checks must exit successfully. Use the same digest when installing.

```bash
(
  set -eu
  [[ ${IMAGE_DIGEST:-} =~ ^sha256:[0-9a-f]{64}$ ]] || { echo 'Invalid IMAGE_DIGEST' >&2; exit 1; }
  image="ghcr.io/elevarq/signals@$IMAGE_DIGEST"
  signer='https://github.com/Elevarq/Signals/.github/workflows/release-staged.yml@refs/heads/main'
  issuer='https://token.actions.githubusercontent.com'
  cosign verify --certificate-identity "$signer" --certificate-oidc-issuer "$issuer" "$image"
  cosign verify-attestation --type spdxjson \
    --certificate-identity "$signer" --certificate-oidc-issuer "$issuer" "$image"
)
```

Cosign checks the signed payload against the supplied digest. The SPDX
statement's subject SHA-256 must match that image index. To inspect its
contents, decode the successful verification's JSON envelope with
`jq '.payload | @base64d | fromjson | {subject, predicate}'`. Keep the
verification exit status when processing output. The legacy `cosign download
sbom` command looks for a different attachment format.

If you deploy from a mirror, confirm its version resolves to the approved
index digest and verify the signature **at that destination**. For a Docker
Hub mirror confirmed by the promotion run, use `docker.io/elevarq/signals`
with the same digest and the promotion identity shown below. Check the SPDX
attestation on GHCR. A successful GHCR check cannot establish mirror availability.

## Verify the public Helm chart

Set `CHART_DIGEST` to the approved OCI chart manifest digest. Cosign takes
a registry reference without Helm's `oci://` prefix.

```bash
(
  set -eu
  [[ ${CHART_DIGEST:-} =~ ^sha256:[0-9a-f]{64}$ ]] || { echo 'Invalid CHART_DIGEST' >&2; exit 1; }
  chart="ghcr.io/elevarq/charts/signals@$CHART_DIGEST"
  signer='https://github.com/Elevarq/Signals/.github/workflows/promote-candidate.yml@refs/heads/main'
  cosign verify --certificate-identity "$signer" \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com "$chart"
)
```

The internal staging chart lives in a different repository. Verify the
public chart you actually install. Check the selected container image
separately using the image commands above.

## Inspect the image and provenance

Use Docker with Buildx for these additional checks after verification.

```bash
image="ghcr.io/elevarq/signals@${IMAGE_DIGEST:?Set the approved image digest}"
docker buildx imagetools inspect "$image"
docker buildx imagetools inspect "$image" --format '{{json .Provenance}}'
docker buildx imagetools inspect "$image" --format '{{json .SBOM}}'
docker pull "$image"
docker image inspect "$image" --format '{{json .Config.Labels}}'
```

- Confirm `linux/amd64` and `linux/arm64`. Additional attestation manifests
  may appear in the index.
- Inspect BuildKit's per-platform SLSA provenance (`mode=max`) and SBOM.
  Check the source revision and each platform's package inventory. BuildKit
  embeds these manifests in the index separately from the Cosign SPDX
  attestation. `cosign verify-attestation --type slsaprovenance` cannot read them.
- Check `org.opencontainers.image.version` and `org.opencontainers.image.revision`
  against the release version and build commit.
- To repeat the vulnerability scan with an updated database, run
  `trivy image --severity CRITICAL,HIGH --ignore-unfixed --exit-code 1 "$image"`.
  Investigate any findings before deployment.

## Check downloadable files

The GitHub release includes `sbom.spdx.json` and `SHA256SUMS`. For a staged
release the checksum list covers the native `signals` and `signalsctl` binaries
and the packaged chart. It does not sign the binaries or cover the later
SBOM file. In a fresh directory, set `VERSION` to the approved version without
the leading `v`. With GitHub CLI and GNU coreutils, download the assets and
check them together.

```bash
gh release download "v${VERSION:?Set VERSION}" --repo Elevarq/Signals \
  --pattern 'signals-*' --pattern 'signalsctl-*' \
  --pattern 'SHA256SUMS' --pattern 'sbom.spdx.json' &&
  sha256sum --check SHA256SUMS
```

For the signed SBOM, use the verified image attestation above. Separate
bundle checksums and installation instructions belong to the matching bundle.

## Historical releases

For a release whose original run **used the retired tag workflow** (for
example `v1.9.0`), verify the exact tag and repository spelling in its
release record. Its signing identity follows
`https://github.com/Elevarq/Signals/.github/workflows/release.yml@refs/tags/v<VERSION>`
with the same GitHub issuer. Replace `<VERSION>` with the unprefixed version.
Use this identity only for artifacts signed by that historical run. Never
retry a failed staging or promotion check with a different identity.

The `v0.7.0` SBOM used the wrong predicate type for JSON. Its SPDX JSON
verification is unreliable. Treat that evidence as unavailable if validation
fails. Inspecting a document cannot substitute for verifying its signature.
