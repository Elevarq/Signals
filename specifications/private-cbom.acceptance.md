# Private CBOM acceptance

## Status

ACTIVE

Use `go -C scripts/release-gates/oci test -mod=readonly ./...`. Set
`CBOM_INTEGRATION=1` for the pinned upstream schema and synthetic
cross-platform executable checks. These fixtures require no cloud access,
artifact publication, production credentials or customer data.

| Rule | Check | Expected outcome |
| --- | --- | --- |
| CBOM-R001 | TestCBOMSchemas | Enforce schema digests, SPDX and CycloneDX types, required fields, non-empty packages and asset coverage. |
| CBOM-R002 | TestCBOMInputs, TestCBOMIntegration | Reject checksum drift, missing or extra inventory, changed chart binding, stripped expected surface and absent or wrong-platform binaries. |
| CBOM-R003 | TestCBOMIntegration | Generate and verify a complete archive deterministically. Preserve the SBOM, exclude synthetic secret markers and reject changed evidence. |
