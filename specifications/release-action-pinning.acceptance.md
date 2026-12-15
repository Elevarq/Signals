# Release workflow action pinning acceptance

## TC-RAP-01 — Workflow parsing and immutable references

**Rule** RAP-R001

Run the guard on the committed workflows with a local Git stand-in.
Cover both file extensions, quoted and inline mappings, local references,
reusable workflows, subdirectory actions and misleading shell text.
Reject a mutable tag or branch, absent or abbreviated SHA, malformed path,
invalid YAML or empty scan. An invalid scan makes no Git fetches.

test: TestWorkflowActionsPinnedToFullSHA

## TC-RAP-02 — Resolution and diagnostics

**Rule** RAP-R002

Deny cross-repository API access and inject credential canaries in the
environment. Require one anonymous HTTPS Git fetch per repository and SHA.
Reject missing objects, redirects, access or transport failures, rate limits,
empty responses, non-commits, a different SHA and unexpected extra output.
Require nonzero exit with a safe reason. In CI, resolve the actual inventory
with GitHub and require every returned commit to match.

test: TestActionPinResolution

## TC-RAP-03 — Mandatory terminal result

**Rule** RAP-R003

Read the actual workflow and check the guard runs unconditionally without a token.
Execute the aggregation step with all other job results successful.
Success passes. Failure, skipped, cancelled or absent results fail.

test: TestActionPinGate
