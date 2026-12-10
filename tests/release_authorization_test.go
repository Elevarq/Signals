package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// #899 (RSR): the single fail-closed publication-authorization gate must refuse
// every way an unqualified or unauthorized artifact could reach a customer.
// These are the owner-mandated negative tests — unqualified artifact, a
// different/substituted digest, a source-only green CI run, and an unauthorized
// release attempt — plus a positive control and the prerelease-channel guard.
// They execute the real gate script, so they run in the mandatory `test` leg.

const authzDigest = "ghcr.io/elevarq/signals@sha256:" +
	"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" // 64 hex

type authzEnv map[string]string

// writeAuthzFixture writes a fully-valid evidence + inventory pair into dir and
// returns the base environment that AUTHORIZES publication. Each test mutates
// exactly one field to prove the gate fails closed on that one defect.
func writeAuthzFixture(t *testing.T, dir string) authzEnv {
	t.Helper()
	evidence := `{
  "source_sha": "abc123def456",
  "release_version": "2.0.0-beta.4",
  "image_digest": "` + authzDigest + `",
  "gates": {"G1":"success","G2":"success","G3":"success","G4":"success","G5":"success","G6":"success"},
  "artifacts": [
    {"name":"image","digest":"` + authzDigest + `"},
    {"name":"chart","digest":"sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"},
    {"name":"binary:linux-amd64","sha256":"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}
  ]
}`
	inventory := `{
  "artifacts": [
    {"name":"image","digest":"` + authzDigest + `"},
    {"name":"chart","digest":"sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"},
    {"name":"binary:linux-amd64","sha256":"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}
  ]
}`
	evPath := filepath.Join(dir, "evidence.json")
	invPath := filepath.Join(dir, "inventory.json")
	if err := os.WriteFile(evPath, []byte(evidence), 0o600); err != nil {
		t.Fatalf("write evidence: %v", err)
	}
	if err := os.WriteFile(invPath, []byte(inventory), 0o600); err != nil {
		t.Fatalf("write inventory: %v", err)
	}
	return authzEnv{
		"RELEASE_VERSION":        "2.0.0-beta.4",
		"SOURCE_SHA":             "abc123def456",
		"CANDIDATE_IMAGE_DIGEST": authzDigest,
		"PUBLISH_DIGEST":         authzDigest,
		"QUALIFICATION_EVIDENCE": evPath,
		"ARTIFACT_INVENTORY":     invPath,
		"OWNER_APPROVED":         "true",
		"CHANNEL":                "beta",
		"MOVE_LATEST":            "false",
	}
}

func runAuthz(t *testing.T, env authzEnv) (string, error) {
	t.Helper()
	script := filepath.Join(repoRoot(t), "scripts", "release-gates", "authorize-publication.sh")
	cmd := exec.Command("bash", script)
	// Start from a minimal real environment so PATH/python3 resolve, then layer the fixture.
	e := append([]string{}, os.Environ()...)
	for k, v := range env {
		e = append(e, k+"="+v)
	}
	cmd.Env = e
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestAuthorizePublication_PositiveControl(t *testing.T) {
	env := writeAuthzFixture(t, t.TempDir())
	out, err := runAuthz(t, env)
	if err != nil {
		t.Fatalf("a fully-qualified, owner-approved, digest-matched request must authorize; got error: %v\n%s", err, out)
	}
	if !strings.Contains(out, "AUTHORIZE: OK") {
		t.Errorf("expected AUTHORIZE: OK, got:\n%s", out)
	}
}

func TestAuthorizePublication_UnqualifiedArtifactRejected(t *testing.T) {
	dir := t.TempDir()
	env := writeAuthzFixture(t, dir)
	// No qualification evidence at all (an unqualified artifact).
	env["QUALIFICATION_EVIDENCE"] = filepath.Join(dir, "does-not-exist.json")
	if out, err := runAuthz(t, env); err == nil {
		t.Errorf("unqualified artifact (missing evidence) must be REJECTED; gate exited 0:\n%s", out)
	}
}

func TestAuthorizePublication_DifferentDigestRejected(t *testing.T) {
	env := writeAuthzFixture(t, t.TempDir())
	// A different digest than the one qualified (substitution / rebuild).
	env["PUBLISH_DIGEST"] = "ghcr.io/elevarq/signals@sha256:" +
		"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if out, err := runAuthz(t, env); err == nil {
		t.Errorf("a publish digest != the qualified digest must be REJECTED; gate exited 0:\n%s", out)
	}
}

func TestAuthorizePublication_SourceOnlyGreenRejected(t *testing.T) {
	dir := t.TempDir()
	env := writeAuthzFixture(t, dir)
	// Model a source-only green CI run: evidence exists for the SHA but does NOT
	// bind the artifact digest or the G-gates (no artifact qualification).
	srcOnly := `{"source_sha":"abc123def456","release_version":"2.0.0-beta.4","ci":"green"}`
	p := filepath.Join(dir, "source-only.json")
	if err := os.WriteFile(p, []byte(srcOnly), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	env["QUALIFICATION_EVIDENCE"] = p
	if out, err := runAuthz(t, env); err == nil {
		t.Errorf("a source-only green run (no digest/gate/artifact binding) must be REJECTED; gate exited 0:\n%s", out)
	}
}

func TestAuthorizePublication_UnauthorizedRejected(t *testing.T) {
	env := writeAuthzFixture(t, t.TempDir())
	env["OWNER_APPROVED"] = "false" // no explicit owner approval
	if out, err := runAuthz(t, env); err == nil {
		t.Errorf("a publication without explicit owner approval must be REJECTED; gate exited 0:\n%s", out)
	}
}

func TestAuthorizePublication_PrereleaseCannotMoveLatest(t *testing.T) {
	env := writeAuthzFixture(t, t.TempDir())
	env["CHANNEL"] = "beta"
	env["MOVE_LATEST"] = "true" // a beta must never move latest/stable
	if out, err := runAuthz(t, env); err == nil {
		t.Errorf("a prerelease channel moving latest/stable must be REJECTED; gate exited 0:\n%s", out)
	}
}

func TestAuthorizePublication_IncompleteInventoryRejected(t *testing.T) {
	dir := t.TempDir()
	env := writeAuthzFixture(t, dir)
	// An inventory artifact with no matching qualified evidence entry.
	inv := `{"artifacts":[{"name":"image","digest":"` + authzDigest + `"},{"name":"binary:windows-amd64","sha256":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"}]}`
	p := filepath.Join(dir, "inv2.json")
	if err := os.WriteFile(p, []byte(inv), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	env["ARTIFACT_INVENTORY"] = p
	if out, err := runAuthz(t, env); err == nil {
		t.Errorf("an inventory artifact without qualified evidence must be REJECTED; gate exited 0:\n%s", out)
	}
}
