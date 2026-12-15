# Release workflow action pinning acceptance

## TC-RAP-01 — Workflow parsing and immutable references

**Rule** RAP-R001

Run the guard on the committed workflows with a local GitHub CLI stand-in.
Cover both file extensions, quoted and inline mappings, local references,
reusable workflows, subdirectory actions and misleading shell text.
Reject a mutable tag or branch, absent or abbreviated SHA, malformed path,
invalid YAML or empty scan. An invalid scan makes no API calls.

test: TestWorkflowActionsPinnedToFullSHA

## TC-RAP-02 — Resolution and diagnostics

**Rule** RAP-R002

Run the guard against temporary fixtures. Require one lookup per
repository and SHA. Simulate a missing commit, failed authentication,
an empty response and a different SHA. Require nonzero exit without
disclosing sensitive output. In CI, resolve the actual inventory with
GitHub and require every returned commit to match.

test: TestActionPinResolution

## TC-RAP-03 — Mandatory terminal result

**Rule** RAP-R003

Read the actual workflow and check the guard runs unconditionally.
Execute the aggregation step with all other job results successful.
Success passes. Failure, skipped, cancelled or absent results fail.

test: TestActionPinGate
