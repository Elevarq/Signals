package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Helm writes OCI manifests with an optional top-level media type.
func chartManifest(chart []byte) []byte {
	return []byte(fmt.Sprintf(`{"schemaVersion":2,"config":{"mediaType":"application/vnd.cncf.helm.config.v1+json","digest":"sha256:%s","size":2},"layers":[{"mediaType":"application/vnd.cncf.helm.chart.content.v1.tar+gzip","size":%d,"digest":"sha256:%s"}]}`, hexDigest([]byte("{}")), len(chart), hexDigest(chart)))
}

func TestHelmManifest(t *testing.T) {
	chart := []byte("archive")
	raw := string(chartManifest(chart))
	withType := func(s string) string { return `{"mediaType":"` + s + `",` + raw[1:] }
	for name, tc := range map[string]struct {
		input string
		want  bool
	}{
		"omitted":            {raw, true},
		"explicit":           {withType("application/vnd.oci.image.manifest.v1+json"), true},
		"wrong":              {withType("application/vnd.oci.image.index.v1+json"), false},
		"wrong config":       {strings.Replace(raw, "helm.config", "other.config", 1), false},
		"invalid descriptor": {strings.Replace(raw, `"size":2`, `"size":0`, 1), false},
		"wrong layer":        {strings.Replace(raw, "helm.chart", "other.chart", 1), false},
	} {
		b := []byte(tc.input)
		if got := checkChart(b, "sha256:"+hexDigest(b), chart) == nil; got != tc.want {
			t.Errorf("%s: accepted=%t", name, got)
		}
	}
}

func TestCBOMInputs(t *testing.T) {
	files := map[string][]byte{"config.yaml": []byte("test")}
	good := hexDigest(files["config.yaml"]) + "  config.yaml\n"
	for _, bad := range []string{"", good + good, good + "extra\n", good[:40], good + "\n", hexDigest(nil) + "  config.yaml\n"} {
		if verifyChecksums([]byte(bad), files, "") == nil {
			t.Fatal("accepted bad inventory")
		}
	}
	if err := verifyChecksums([]byte(good), files, ""); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"usr/local/bin/.wh.signals", "usr/local/.wh.bin", "usr/local/bin/.wh..wh..opq", ".wh.usr", "usr/local/bin"} {
		if !shadowsExecutable(&tar.Header{Name: name}, "usr/local/bin/signals") {
			t.Fatal("missed layer shadow", name)
		}
	}
	if shadowsExecutable(&tar.Header{Name: "usr/.wh.lib"}, "usr/local/bin/signals") {
		t.Fatal("unrelated file treated as layer shadow")
	}
	if _, err := binaryAssets([]byte("crypto/tls. crypto/sha256."), "signals", "linux", "amd64", version, revision); err == nil {
		t.Fatal("trusted arbitrary strings")
	}
}

// Cross-compile synthetic programs only. Their encrypted-transport and
// signing calls keep the fixture symbols reachable through the linker.
func TestCBOMIntegration(t *testing.T) {
	if os.Getenv("CBOM_INTEGRATION") != "1" {
		t.Skip("opt-in synthetic builds and schema download")
	}
	revision, err := execute("git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	surface, err := expectedSource(revision)
	if err != nil {
		t.Fatal(err)
	}
	s, err := loadSchemas()
	if err != nil {
		t.Fatal(err)
	}
	dir, dist := t.TempDir(), t.TempDir()
	put(t, dir, "go.mod", []byte("module github.com/elevarq/signals\n\ngo 1.23\n"))
	inputs := map[string][]byte{"LICENSE": []byte("test"), "THIRD-PARTY-NOTICES": []byte("test")}
	for _, name := range []string{"signals", "signalsctl"} {
		put(t, dir, "cmd/"+name+"/main.go", []byte(`package main
import ("crypto/tls";"crypto/ed25519";"crypto/sha256";"fmt")
func main(){fmt.Println(tls.CipherSuites(),ed25519.Sign(nil,nil),sha256.Sum256(nil))}`))
		for _, osname := range []string{"linux", "darwin"} {
			for _, arch := range []string{"amd64", "arm64"} {
				key := name + "-" + osname + "-" + arch
				build := exec.Command("go", "build", "-ldflags", "-X github.com/elevarq/signals/internal/safety.Version="+version+" -X github.com/elevarq/signals/internal/safety.Commit="+revision, "-o", filepath.Join(dist, key), "./cmd/"+name)
				build.Dir = dir
				build.Env = append(os.Environ(), "GOOS="+osname, "GOARCH="+arch, "CGO_ENABLED=0", "GOWORK=off", "GOPROXY=off")
				if b, err := build.CombinedOutput(); err != nil {
					t.Fatal(err, string(b))
				}
				inputs[key], err = os.ReadFile(filepath.Join(dist, key))
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	// Preserve the metadata but omit the required cryptographic surface.
	put(t, dir, "cmd/signals/main.go", []byte("package main\nfunc main(){}\n"))
	empty := exec.Command("go", "build", "-ldflags", "-X github.com/elevarq/signals/internal/safety.Version="+version+" -X github.com/elevarq/signals/internal/safety.Commit="+revision[:8], "-o", filepath.Join(dir, "empty"), "./cmd/signals")
	empty.Dir = dir
	empty.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOWORK=off", "GOPROXY=off")
	if out, err := empty.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	stripped, err := os.ReadFile(filepath.Join(dir, "empty"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := binaryAssets(stripped, "signals", "linux", "amd64", version, revision); err == nil || !strings.Contains(err.Error(), "symbols missing") {
		t.Fatal("missing seed surface", err)
	}
	if _, err := binaryAssets(inputs["signals-linux-arm64"], "signals", "linux", "amd64", version, revision); err == nil {
		t.Fatal("wrong architecture passed")
	}
	root, sum := fixtureWithBinaries(t, "", inputs, revision)
	images, err := checkLayout(root, sum, version, revision)
	if err != nil {
		t.Fatal(err)
	}
	r := receipt{"1.1.1", repo, sum, version, version, revision, images}
	kit := map[string][]byte{".env.example": []byte("SIGNALS_IMAGE=" + repo + "@" + sum + "\n"), "config.yaml": []byte("PRIVATE_VALUE")}
	for _, entry := range surface.kit {
		if kit[entry] == nil {
			kit[entry] = []byte("fixture")
		}
	}
	var checks string
	for key, b := range kit {
		checks += hexDigest(b) + "  " + key + "\n"
	}
	kit["CHECKSUMS.txt"] = []byte(checks)
	pack := func(prefix string, members map[string][]byte) []byte {
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		w := tar.NewWriter(z)
		for k, b := range members {
			if err := w.WriteHeader(&tar.Header{Name: prefix + "/" + k, Mode: 0600, Size: int64(len(b))}); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(b); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	inputs["signals-"+version+".tar.gz"] = pack("signals-"+version, kit)
	chart := pack("signals", map[string][]byte{"Chart.yaml": []byte("version: " + version + "\nappVersion: " + version + "\n"), "templates/NOTES.txt": []byte(".Values.api.tls.enabled")})
	inputs["signals-"+version+".tgz"] = chart
	var sums strings.Builder
	for k, b := range inputs {
		put(t, dist, k, b)
		fmt.Fprintf(&sums, "%s  ./%s\n", hexDigest(b), k)
	}
	put(t, dist, "SHA256SUMS", []byte(sums.String()))
	put(t, dist, "sbom.spdx.json", []byte(validSPDX))
	manifest := chartManifest(chart)
	chartDigest := "sha256:" + hexDigest(manifest)
	if checkChart(manifest, chartDigest, []byte("drift")) == nil {
		t.Fatal("wrong chart payload")
	}
	if err := checkChart(manifest, chartDigest, chart); err != nil {
		t.Fatal(err)
	}

	gen := func() ([]byte, error) { return s.bundle(dist, r, layout(root), surface, manifest, chartDigest) }
	b, err := gen()
	if err != nil {
		t.Fatal(err)
	}
	b2, err := gen()
	if err != nil || !bytes.Equal(b, b2) {
		t.Fatal("unstable output", err)
	}
	if err := writeBundle(dist, b, false); err != nil {
		t.Fatal(err)
	}
	if err := writeBundle(dist, b2, true); err != nil {
		t.Fatal(err)
	}
	if err := writeBundle(dist, b2[:len(b2)-1], true); err == nil {
		t.Fatal("changed evidence accepted")
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("PRIVATE_VALUE")) || bytes.Count(raw, []byte(".cdx.json")) < 15 || !bytes.Contains(raw, []byte("runtime-negotiated")) {
		t.Fatal("bad inventory")
	}
	old, err := os.ReadFile(filepath.Join(dist, "sbom.spdx.json"))
	if err != nil || string(old) != validSPDX {
		t.Fatal("SBOM changed")
	}
	t.Run("CLI", func(t *testing.T) {
		put(t, root, "blobs/sha256/"+hexDigest(manifest), manifest)
		ref := loopback(t, root, sum)
		args := []string{"--cbom", dist, ref + sum, version, revision, ref + chartDigest, version}
		if err := os.Remove(filepath.Join(dist, "cbom.tar.gz")); err != nil {
			t.Fatal(err)
		}
		if err := run(args); err != nil {
			t.Fatal(err)
		}
		args[0] = "--cbom-check"
		if err := run(args); err != nil {
			t.Fatal(err)
		}
		put(t, dist, "cbom.tar.gz", []byte("tampered"))
		if err := run(args); err == nil || !strings.Contains(err.Error(), "bundle differs") {
			t.Fatal("wrong or missing rejection", err)
		}
	})
	put(t, dist, "unexpected-binary", []byte("drift"))
	if _, err := gen(); err == nil {
		t.Fatal("unexpected artifact accepted")
	}
	if err := os.Remove(filepath.Join(dist, "unexpected-binary")); err != nil {
		t.Fatal(err)
	}
	put(t, dist, "signals-linux-amd64", []byte("changed"))
	if _, err := gen(); err == nil {
		t.Fatal("accepted changed binary")
	}
}
