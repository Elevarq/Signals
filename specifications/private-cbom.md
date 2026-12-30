# Private release cryptographic inventory (#986, Elevarq Ops #73)

## Status

ACTIVE

## Requirements

- CBOM-R001. Before recording the private inventory, validate the actual
  Syft SPDX 2.3 JSON and every generated CycloneDX 1.6 JSON document against
  their respective upstream schemas. Pin schema files and dependencies by
  version and SHA-256, including external references. Reject download errors,
  cross-format validation, degenerate inventories and unexpected subjects.
- CBOM-R002. Establish an expected surface independently of scanner output.
  Verify the standard twelve checksummed files. Inspect both Go commands
  on Linux and Darwin for amd64 and arm64 and both commands in each of the
  two verified Linux image manifests. Match binary identity, platform and
  expected cryptographic implementations. Cover the index, the packaged
  chart and its OCI digest, and the standalone kit. Bind each subject to its
  SHA-256 and build revision. Check actual packaged evidence for the chart's
  TLS configuration surface and the kit's SHA-256 checksums.
- CBOM-R003. Emit per-subject and combined CycloneDX, human-readable inventory
  and machine-readable coverage. Record evidence, confidence, context and
  the seven discovery tiers per asset. Emit only allowlisted metadata.
  Never copy key bytes, environment values, SBOM text or arbitrary symbols.
  Treat filesystem evidence as distribution only and unknown runtime use
  as unknown. Fail when rechecking changed bytes, missing evidence, malformed
  documents or schema mismatches. Leave the original SBOM intact.

## Interface

Run the existing OCI guard from the build checkout after creating SHA256SUMS
and sbom.spdx.json. Use `--cbom DIST IMAGE@DIGEST VERSION SHA CHART@DIGEST [TAG]`
to create DIST/cbom.tar.gz. Use `--cbom-check` with the same arguments to
recompute and compare the complete private inventory without writing it.
Both modes emit the normal OCI guard receipt. Include the archive SHA-256
in the signed private asset inventory. A changed distribution digest needs
fresh binding.

## Boundaries

This is a selected static inventory. It does not establish runtime coverage,
policy compliance, complete discovery, or GA readiness. Existing signature,
SBOM, provenance and qualification controls remain in force. Independent
release-key trust, detached offline verification, promotion-entry negatives,
distribution-channel revalidation and portfolio consolidation remain separate
GA obligations under Ops #73.
