# Release workflow action pinning

## Status

ACTIVE

## Purpose

A nonexistent action commit interrupted the staged build in #919. Detect
that error and mutable Git references in every workflow before merge (#921).

## Interface

Run `bash scripts/release-gates/verify-action-pins.sh [workflow-dir]`
from the checkout using Bash, the project Go toolchain and Git.
Direct HTTPS access to public GitHub repositories is required. The default is the repository's `.github/workflows`.
The guard only reads workflow files and public commits on github.com.
It reports the distinct repository and commit count on success.
No release, settings change or repository secret is required.

## Rules

- **RAP-R001** — Parse YAML job and step `uses` fields in all workflow
  `.yml` and `.yaml` files, including reusable workflows, quoted values
  and flow mappings. Every external Git reference must have the form
  `owner/repository[/path]@<40 hex digits>`. Local actions and
  `docker://` images are outside the Git commit check. Ignore comments
  and shell text. Reject invalid YAML, an empty inventory and malformed
  references before making any network lookups.
- **RAP-R002** — Verify each distinct repository and SHA once, using the
  first two path components as the repository even for subdirectory
  actions. Fetch only the pinned revision anonymously over HTTPS
  from github.com in a fresh bare Git repository without a checkout.
  Require the resulting commit object to match the full SHA exactly.
  Never use a cross-repository token, prompts, inherited Git configuration
  or redirects. Fail on missing or incorrect commits, denied access,
  timeouts, rate limits, missing tools or malformed responses. Report the
  failure category without printing credentials or raw remote output.
- **RAP-R003** — The mandatory `verify-action-pins` job runs the guard
  with read-only access. The always-running `ci-gate` depends on that
  job and must reject every result other than success, including skipped
  and cancelled. Local format and guard regression tests run offline.

## Traceability

See `specifications/release-action-pinning.acceptance.md` and
`features/signals/traceability.md` for RAP-R001 through RAP-R003.
