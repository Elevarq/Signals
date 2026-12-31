# Acceptance for OCI structural validation (#992)

Run `go -C scripts/release-gates/oci test -mod=readonly ./...`. Fixtures
are disposable OCI layouts containing real tar layers for both platforms.

| Case | Expected result | Test |
| --- | --- | --- |
| OCI-R001, OCI-R004 | Resolve the requested channel, copy by index digest and validate each manifest. Reject tag drift, unvalidated re-hosts and command errors. | TestChannel |
| OCI-R002 | Reject malformed JSON, invalid schema or descriptors, Docker media types, corruption, size mismatch, missing blobs, malformed layers and wrong or missing diff IDs. | TestLayout |
| OCI-R003 | Reject duplicate, missing, unsupported and mismatched platforms, unlinked attestations, missing labels and wrong release identity. | TestLayout |
| OCI-R003 | Accept legacy and OCI artifact BuildKit attestations on both platforms. Reject wrong artifact type, malformed empty config, inconsistent or missing subject, invalid layers, predicate mismatch and artifacts presented as runnable images. | TestBuildKitArtifact |
| OCI-R004 | Accept conformance wording. Block unsupported certification claims, unreadable files and empty input lists. | TestClaims |
