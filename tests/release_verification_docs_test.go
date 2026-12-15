package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TC-RQ-08 (#1046). Exercise the exact published commands without reaching
// any registry or relying on a developer's credentials or cosign installation.
func TestOperatorReleaseVerification(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(repoRoot(t), name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, file := range []string{"README.md", "SECURITY.md", "docs/upgrading.md", "examples/helm/README.md"} {
		s := read(file)
		if !strings.Contains(s, "release-verification.md") || strings.Contains(s, "workflows/release.yml@") || strings.Contains(s, "cosign download sbom") {
			t.Errorf("%s does not direct current users to the staged release checks", file)
		}
	}
	guide := read("docs/release-verification.md")
	const base = "https://github.com/Elevarq/Signals/.github/workflows/"
	const flags = " --certificate-identity " + base
	const issuer = "@refs/heads/main --certificate-oidc-issuer https://token.actions.githubusercontent.com "
	image := "sha256:" + strings.Repeat("a", 64)
	chart := "sha256:" + strings.Repeat("b", 64)
	imgArgs := flags + "release-staged.yml" + issuer + "ghcr.io/elevarq/signals@" + image
	chartArgs := flags + "promote-candidate.yml" + issuer + "ghcr.io/elevarq/charts/signals@" + chart
	for _, tc := range []struct {
		heading, key, digest string
		want                 []string
	}{
		{"Verify the image", "IMAGE_DIGEST", image, []string{"verify" + imgArgs, "verify-attestation --type spdxjson" + imgArgs}},
		{"Verify the public Helm chart", "CHART_DIGEST", chart, []string{"verify" + chartArgs}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			_, section, ok := strings.Cut(guide, "## "+tc.heading+"\n")
			if !ok {
				t.Fatal("missing section", tc.heading)
			}
			_, rest, ok := strings.Cut(section, "```bash\n")
			script, _, end := strings.Cut(rest, "```")
			if !ok || !end {
				t.Fatal("missing shell example")
			}
			run := func(digest, fail string, want []string, success bool) {
				t.Helper()
				dir := t.TempDir()
				stub := "#!/bin/sh\nprintf '%s\\n' \"$*\" >>calls\n[ \"$1\" != \"$FAIL\" ]\n"
				if err := os.WriteFile(filepath.Join(dir, "cosign"), []byte(stub), 0700); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command("bash", "-c", script)
				cmd.Dir = dir
				cmd.Env = []string{"PATH=" + dir, tc.key + "=" + digest, "FAIL=" + fail}
				output, err := cmd.CombinedOutput()
				if (err == nil) != success {
					t.Fatalf("digest=%q fail=%q err=%v output=%s", digest, fail, err, output)
				}
				calls, err := os.ReadFile(filepath.Join(dir, "calls"))
				if err != nil && !(len(want) == 0 && os.IsNotExist(err)) {
					t.Fatal(err)
				}
				if strings.TrimSpace(string(calls)) != strings.Join(want, "\n") {
					t.Fatalf("wrong verification calls: %s", calls)
				}
			}
			run(tc.digest, "", tc.want, true)
			for i, invocation := range tc.want {
				run(tc.digest, strings.Fields(invocation)[0], tc.want[:i+1], false)
			}
			for _, bad := range []string{"", "latest", "sha256:abc", tc.digest + "0"} {
				run(bad, "", nil, false)
			}
		})
	}
}
