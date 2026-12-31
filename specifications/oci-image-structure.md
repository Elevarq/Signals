# Signals image structural validation (#992)

## Status

ACTIVE

This implements the Signals checks in Elevarq Ops #82 for the current
multi-platform distribution profile. The validator is release tooling.
It does not change the collector or replace signatures, SBOM, provenance,
vulnerability scans, release authorization or the immutable inventory.

## Rules

- OCI-R001. Validate the pushed image **index** at its approved SHA-256.
  For each destination resolve the published tag independently and validate
  its complete graph from that registry, even when digests agree. Fail on a
  different digest for a copy expected to preserve bytes. A source receipt
  cannot establish destination conformance.
- OCI-R002. Check the transferred layout, index, manifests and configs with
  the embedded OCI image-spec v1.1.1 schemas. Require OCI media types, actual
  descriptor sizes and SHA-256 hashes. The current Signals release profile
  uses gzip-compressed tar layers. Check the entire uncompressed byte stream
  against the corresponding ordered diff ID. Run crane validate on each
  runnable manifest pinned at its own digest.
- OCI-R003. Require exactly one Linux image for each of amd64 and arm64,
  with matching platform configs. Check the required Ops #82 image labels
  on both, including the approved version and build revision. Distinguish
  BuildKit attestation manifests by their explicit type, unknown platform,
  in-toto layers and link to an actual image. Validate all of their bytes.
  For legacy attestations require the matching image config and diff IDs.
  For BuildKit OCI artifacts require the Docker attestation artifact type,
  a canonical inline OCI empty JSON config and a subject matching the linked
  runnable manifest by media type, digest and size. Each in-toto statement
  must name that subject digest and match its predicate annotation.
  Reject mixed encodings and artifact fields on runnable manifests.
  This structural check makes no statement about attestation authenticity.
- OCI-R004. Reject unsupported certification claims in release copy. A
  successful result records the repository, digest, version, revision, tag
  when supplied, and the manifest and config identities by architecture.
  A missing tool, invalid input, failed read or failed validator stops the gate.

## Interface

Build the isolated verification tool with
`go -C scripts/release-gates/oci build -mod=readonly -o "$RUNNER_TEMP/oci-guard" .`.
Invoke it with a digest-pinned reference, version without v, full build SHA
and the destination tag. Omit the tag only for an immutable source recheck.
Use `--claims` followed by the customer-facing text files for copy checks.
The build and publication jobs provide the existing pinned ORAS and crane
tools and registry credentials. The guard only reads registries.
