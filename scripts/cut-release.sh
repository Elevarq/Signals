#!/usr/bin/env bash
#
# cut-release.sh — the canonical, gated way to cut an Elevarq Signals
# release tag (Elevarq/Signals#480).
#
# Signals releases are tag-driven: pushing `vX.Y.Z` fires release.yml
# (build -> scan -> SBOM -> cosign -> chart publish -> GitHub release).
# release.yml also supports prerelease tags `vX.Y.Z-PRERELEASE` cut from a
# qualified commit on `main` OR on the POC integration branch
# `poc/multi-engine` (it gates the tagged SHA on a green ci.yml run and,
# for a prerelease, never moves the floating `latest` tag).
# Hand-cranking that tag (`git tag` + `git push`) let avoidable defects
# reach main or only surface mid-build — the v1.5.1 cut hit three in a row:
#   - Chart.yaml version vs values.yaml image.tag drift (shipped to main);
#   - release.yml's CHANGELOG `## [X.Y.Z]` gate (only caught by the build);
#   - annotated-tag message required (`fatal: no tag message`).
#
# This script runs every pre-tag gate locally and only then creates and
# pushes the annotated tag, so a release can't ship broken.
#
# Usage:
#   scripts/cut-release.sh vX.Y.Z[-PRERELEASE] [--dry-run] [--yes]
#
#   --dry-run  run all gates, print the plan, do NOT tag or push
#   --yes      skip the interactive confirmation (for automation)
#
# Exit codes:
#   0 — all gates passed (and, unless --dry-run, the tag was pushed)
#   1 — a gate failed, or input was invalid
#
# Two release kinds share the same gates; only the required branch differs:
#
#   GA release  — tag `^v[0-9]+\.[0-9]+\.[0-9]+$` (no suffix); cut from
#                 `origin/main`. Behaviour is unchanged from #480.
#   Prerelease  — tag `^v[0-9]+\.[0-9]+\.[0-9]+-[0-9A-Za-z.]+$` (SemVer
#                 prerelease suffix, e.g. `v2.0.0-beta.1`); cut from the POC
#                 integration branch `origin/poc/multi-engine`. The
#                 `v2.0.0-poc.N` 2.0 prereleases were historically
#                 hand-tagged, bypassing this script; this path brings them
#                 under the same local gates.
#
# The version lockstep gate (gate 3) applies to BOTH kinds: every historical
# `v2.0.0-poc.N` tag carried Chart.yaml `version`/`appVersion` and
# the effective image tag bumped in lockstep to the prerelease version, so a
# prerelease is held to the same lockstep as a GA release — this is what
# prevents the v1.5.1-class chart/tag drift on the POC line too.
#
# Gates (in order):
#   1. tag format: GA `^v[0-9]+\.[0-9]+\.[0-9]+$`, or prerelease
#      `^v[0-9]+\.[0-9]+\.[0-9]+-[0-9A-Za-z.]+$`; VERSION = tag without `v`.
#   2. clean worktree + HEAD == the required branch (fetch first):
#      `origin/main` for a GA tag, `origin/poc/multi-engine` for a
#      prerelease tag.
#   3. version lockstep: Chart.yaml `version` == `appVersion`
#      == effective image tag == VERSION (both kinds).
#   4. CHANGELOG has a `## [VERSION]` section (mirrors release.yml).
#   5. tag does not already exist (local + remote).

set -euo pipefail

if [ -t 1 ]; then
  C_RED=$'\033[0;31m'; C_GREEN=$'\033[0;32m'; C_YELLOW=$'\033[0;33m'; C_RESET=$'\033[0m'
else
  C_RED=""; C_GREEN=""; C_YELLOW=""; C_RESET=""
fi
log_step() { printf "%s==> %s%s\n" "${C_YELLOW}" "$1" "${C_RESET}"; }
log_ok()   { printf "%s   ✓ %s%s\n" "${C_GREEN}" "$1" "${C_RESET}"; }
log_fail() { printf "%s   ✗ %s%s\n" "${C_RED}"   "$1" "${C_RESET}" >&2; }
die()      { log_fail "$1"; exit 1; }

TAG=""
DRY_RUN=0
ASSUME_YES=0
for arg in "$@"; do
  case "${arg}" in
    --dry-run) DRY_RUN=1 ;;
    --yes|-y)  ASSUME_YES=1 ;;
    -*)        die "unknown flag: ${arg} (usage: cut-release.sh vX.Y.Z [--dry-run] [--yes])" ;;
    *)
      [ -z "${TAG}" ] || die "unexpected extra argument: ${arg}"
      TAG="${arg}"
      ;;
  esac
done

[ -n "${TAG}" ] || die "usage: cut-release.sh vX.Y.Z [--dry-run] [--yes]"

# --- Gate 1: tag format ----------------------------------------------------
# A GA tag has no suffix (`vX.Y.Z`); a prerelease tag carries a SemVer
# prerelease suffix (`vX.Y.Z-<suffix>`, e.g. v2.0.0-beta.1). IS_PRERELEASE
# selects the required branch in gate 2; the rest of the gates are identical.
log_step "gate 1: tag format"
IS_PRERELEASE=0
if printf '%s' "${TAG}" | grep -qE '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
  IS_PRERELEASE=0
elif printf '%s' "${TAG}" | grep -qE '^v[0-9]+\.[0-9]+\.[0-9]+-[0-9A-Za-z.]+$'; then
  IS_PRERELEASE=1
else
  die "tag ${TAG} is not a release tag — expected GA ^v[0-9]+\\.[0-9]+\\.[0-9]+\$ or prerelease ^v[0-9]+\\.[0-9]+\\.[0-9]+-[0-9A-Za-z.]+\$"
fi
VERSION="${TAG#v}"
if [ "${IS_PRERELEASE}" -eq 1 ]; then
  log_ok "tag ${TAG} (VERSION=${VERSION}, prerelease)"
else
  log_ok "tag ${TAG} (VERSION=${VERSION}, GA)"
fi

# Resolve repo root from the current git worktree so the script works from
# any subdirectory (and is testable in a throwaway repo).
REPO_ROOT="$(git rev-parse --show-toplevel)" || die "not inside a git repository"
cd "${REPO_ROOT}"

CHART="deploy/helm/signals/Chart.yaml"
VALUES="deploy/helm/signals/values.yaml"
CHANGELOG="CHANGELOG.md"

# --- Gate 2: clean worktree + HEAD == the required release branch ----------
# Post-#888 consolidation (2026-12-13) main is the ONLY remote branch — the
# POC integration branch poc/multi-engine was retired, so GA and prerelease
# tags alike are cut from main. (The historical v2.0.0-poc.N/beta.N tags were
# cut from poc/multi-engine before the consolidation.)
RELEASE_BRANCH="main"
log_step "gate 2: clean worktree + HEAD == origin/${RELEASE_BRANCH}"
git fetch --quiet origin || die "git fetch origin failed"
if [ -n "$(git status --porcelain)" ]; then
  die "worktree is not clean — commit, stash, or discard changes before tagging"
fi
HEAD_SHA="$(git rev-parse HEAD)"
BRANCH_SHA="$(git rev-parse "origin/${RELEASE_BRANCH}")" \
  || die "cannot resolve origin/${RELEASE_BRANCH} — fetch failed or branch missing"
if [ "${HEAD_SHA}" != "${BRANCH_SHA}" ]; then
  die "HEAD (${HEAD_SHA:0:9}) != origin/${RELEASE_BRANCH} (${BRANCH_SHA:0:9}) — tag only the merged release commit on ${RELEASE_BRANCH}"
fi
log_ok "clean worktree, HEAD == origin/${RELEASE_BRANCH} (${HEAD_SHA:0:9})"

# --- Gate 3: version lockstep ----------------------------------------------
log_step "gate 3: version lockstep (Chart.yaml version/appVersion == effective image.tag == ${VERSION})"
[ -f "${CHART}" ]  || die "missing ${CHART}"
[ -f "${VALUES}" ] || die "missing ${VALUES}"

chart_version="$(grep -E '^version:'    "${CHART}" | head -1 | sed -E 's/^version:[[:space:]]*"?([^"[:space:]]+)"?.*/\1/')"
app_version="$(grep -E '^appVersion:'    "${CHART}" | head -1 | sed -E 's/^appVersion:[[:space:]]*"?([^"[:space:]]+)"?.*/\1/')"
# Empty image.tag inherits the chart appVersion, including prerelease suffixes.
# Read only the image mapping. Fail closed for missing or malformed tag fields.
image_tag="$(awk '
  /^[^[:space:]#]/ { in_image = ($0 ~ /^image:[[:space:]]*$/) }
  in_image && /^  tag:/ {
    sub(/^  tag:[[:space:]]*/, "")
    sub(/[[:space:]]+#.*/, "")
    sub(/[[:space:]]*$/, "")
    if ($0 ~ /^"[^"]*"$/) $0 = substr($0, 2, length($0)-2)
    else if ($0 == "") exit 1
    print
    count++
  }
  END { if (count != 1) exit 1 }
' "${VALUES}")" || die "version lockstep failed — missing or invalid values.yaml image.tag"
image_tag="${image_tag:-$app_version}"

lockstep_ok=1
[ "${chart_version}" = "${VERSION}" ] || { log_fail "Chart.yaml version=${chart_version} != ${VERSION}"; lockstep_ok=0; }
[ "${app_version}"   = "${VERSION}" ] || { log_fail "Chart.yaml appVersion=${app_version} != ${VERSION}"; lockstep_ok=0; }
[ "${image_tag}"     = "${VERSION}" ] || { log_fail "values.yaml image.tag=${image_tag} != ${VERSION}"; lockstep_ok=0; }
[ "${lockstep_ok}" -eq 1 ] || die "version lockstep failed — set Chart.yaml version/appVersion to ${VERSION} and leave image.tag empty"
log_ok "version lockstep: ${VERSION}"

# --- Gate 4: CHANGELOG entry (mirrors release.yml) -------------------------
log_step "gate 4: CHANGELOG has a [${VERSION}] section"
[ -f "${CHANGELOG}" ] || die "missing ${CHANGELOG}"
if ! grep -qE "^## \[${VERSION}\]" "${CHANGELOG}"; then
  die "${CHANGELOG} has no '## [${VERSION}]' section — release.yml's CHANGELOG gate would STOP the build"
fi
log_ok "CHANGELOG entry found for ${VERSION}"

# --- Gate 5: tag does not already exist ------------------------------------
log_step "gate 5: tag ${TAG} is new (local + remote)"
if git rev-parse -q --verify "refs/tags/${TAG}" >/dev/null 2>&1; then
  die "tag ${TAG} already exists locally"
fi
if [ -n "$(git ls-remote --tags origin "refs/tags/${TAG}")" ]; then
  die "tag ${TAG} already exists on origin"
fi
log_ok "tag ${TAG} is new"

printf "\n%sAll pre-tag gates passed for %s.%s\n" "${C_GREEN}" "${TAG}" "${C_RESET}"

if [ "${DRY_RUN}" -eq 1 ]; then
  printf "%s--dry-run: would create annotated tag %s at %s and push it to origin.%s\n" \
    "${C_YELLOW}" "${TAG}" "${HEAD_SHA:0:9}" "${C_RESET}"
  exit 0
fi

if [ "${ASSUME_YES}" -ne 1 ]; then
  printf "Create and push annotated tag %s at %s? [y/N] " "${TAG}" "${HEAD_SHA:0:9}"
  read -r reply
  case "${reply}" in
    y|Y|yes|YES) ;;
    *) die "aborted by user — no tag created" ;;
  esac
fi

log_step "tagging"
git tag -a "${TAG}" -m "Release ${TAG}"
git push origin "${TAG}"
log_ok "pushed ${TAG} — release.yml is now running"
