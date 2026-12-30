package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"github.com/opencontainers/image-spec/schema"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type subject struct {
	Name   string  `json:"subject"`
	Digest string  `json:"digest"`
	Assets []asset `json:"assets"`
}

func verifyChecksums(data []byte, files map[string][]byte, prefix string) error {
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		sum, name, ok := strings.Cut(line, "  "+prefix)
		b, present := files[name]
		if !ok || !present || seen[name] || len(b) == 0 || sum != hexDigest(b) {
			return fmt.Errorf("unexpected or invalid checksum")
		}
		seen[name] = true
	}
	if len(seen) != len(files) {
		return fmt.Errorf("missing checksums")
	}
	return nil
}

func checkChart(manifest []byte, sum string, chart []byte) error {
	var m v1.Manifest
	if "sha256:"+hexDigest(manifest) != sum || decode(manifest, schema.ValidatorMediaTypeManifest, &m) != nil || m.SchemaVersion != 2 ||
		(m.MediaType != "" && m.MediaType != v1.MediaTypeImageManifest) || len(m.Layers) != 1 ||
		m.Config.MediaType != "application/vnd.cncf.helm.config.v1+json" ||
		m.Config.Size <= 0 || !sha.MatchString(m.Config.Digest.String()) {
		return fmt.Errorf("invalid Helm OCI manifest")
	}
	layer := m.Layers[0]
	if layer.MediaType != "application/vnd.cncf.helm.chart.content.v1.tar+gzip" || layer.Size != int64(len(chart)) || layer.Digest.String() != "sha256:"+hexDigest(chart) {
		return fmt.Errorf("packaged chart differs from OCI payload")
	}
	return nil
}

func members(b []byte, prefix string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := scanTar(bytes.NewReader(b), io.Discard, 64<<20, func(h *tar.Header, r io.Reader) error {
		key, ok := strings.CutPrefix(h.Name, prefix+"/")
		if !ok || h.Typeflag != tar.TypeReg || files[key] != nil || h.Size > 8<<20 || len(files) >= 128 {
			return fmt.Errorf("unexpected archive entry")
		}
		data, err := io.ReadAll(r)
		files[key] = data
		return err
	})
	return files, err
}

func (s schemas) bundle(dist string, r receipt, dir layout, surface sourceSurface, manifest []byte, chartDigest string) ([]byte, error) {
	read := func(name string) ([]byte, error) {
		filename := filepath.Join(dist, name)
		info, err := os.Lstat(filename)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected regular release file %s", name)
		}
		return os.ReadFile(filename)
	}
	spdx, err := read("sbom.spdx.json")
	if err != nil {
		return nil, err
	}
	if err := s.checkSPDX(spdx); err != nil {
		return nil, err
	}
	base := "signals-" + r.Version
	names := []string{base + ".tgz", base + ".tar.gz", "LICENSE", "THIRD-PARTY-NOTICES"}
	var subjects []subject
	for _, goos := range []string{"linux", "darwin"} {
		for _, arch := range []string{"amd64", "arm64"} {
			for _, cmd := range []string{"signals", "signalsctl"} {
				name := cmd + "-" + goos + "-" + arch
				names = append(names, name)
			}
		}
	}
	files := map[string][]byte{}
	for _, name := range names {
		b, err := read(name)
		if err != nil {
			return nil, err
		}
		files[name] = b
	}
	entries, err := os.ReadDir(dist)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		switch entry.Name() {
		case "SHA256SUMS", "sbom.spdx.json", "cbom.tar.gz", "inventory.json":
		default:
			if _, ok := files[entry.Name()]; !ok {
				return nil, fmt.Errorf("unexpected distribution artifact")
			}
		}
		if !entry.Type().IsRegular() {
			return nil, fmt.Errorf("unexpected distribution file type")
		}
	}
	sums, err := read("SHA256SUMS")
	if err != nil {
		return nil, err
	}
	if err := verifyChecksums(sums, files, "./"); err != nil {
		return nil, err
	}
	for _, name := range names[4:] {
		parts := strings.Split(name, "-")
		assets, err := binaryAssets(files[name], parts[0], parts[1], parts[2], r.Version, r.Revision)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		subjects = append(subjects, subject{name, "sha256:" + hexDigest(files[name]), assets})
	}
	chart := files[base+".tgz"]
	if err := checkChart(manifest, chartDigest, chart); err != nil {
		return nil, err
	}
	chartFiles, err := members(chart, "signals")
	if err != nil || !bytes.Contains(chartFiles["templates/NOTES.txt"], []byte(".Values.api.tls.enabled")) {
		return nil, fmt.Errorf("missing Helm TLS surface")
	}
	for _, key := range []string{"appVersion", "version"} {
		if !strings.Contains("\n"+string(chartFiles["Chart.yaml"])+"\n", "\n"+key+": "+r.Version+"\n") {
			return nil, fmt.Errorf("wrong packaged chart %s", key)
		}
	}
	tls := []asset{{"TLS", "protocol", "templates/NOTES.txt references api.tls.enabled", "Helm configuration surface only", ""}}
	subjects = append(subjects, subject{base + ".tgz", "sha256:" + hexDigest(chart), tls}, subject{"helm-oci", chartDigest, tls})
	kit := files[base+".tar.gz"]
	content, err := members(kit, base)
	if err != nil || len(content) != len(surface.kit)+1 {
		return nil, fmt.Errorf("unexpected kit contents")
	}
	for _, name := range surface.kit {
		if content[name] == nil {
			return nil, fmt.Errorf("missing kit member")
		}
	}
	checks := content["CHECKSUMS.txt"]
	delete(content, "CHECKSUMS.txt")
	if err := verifyChecksums(checks, content, ""); err != nil {
		return nil, err
	}
	found := false
	for _, line := range strings.Split(string(content[".env.example"]), "\n") {
		if ref, ok := strings.CutPrefix(line, "SIGNALS_IMAGE="); ok {
			repo, digest, _ := strings.Cut(ref, "@")
			if found || !validRepo.MatchString(repo) || digest != r.Digest {
				return nil, fmt.Errorf("unexpected kit image reference")
			}
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("kit image digest mismatch")
	}
	subjects = append(subjects, subject{base + ".tar.gz", "sha256:" + hexDigest(kit), []asset{{"SHA-256", "hash", "CHECKSUMS.txt verified for every MANIFEST member", "kit file integrity", ""}}})
	index := subject{Name: "image-index", Digest: r.Digest}
	for _, arch := range []string{"amd64", "arm64"} {
		img := r.Platforms["linux/"+arch]
		assets, err := dir.imageAssets(img, arch, r.Version, r.Revision)
		if err != nil {
			return nil, err
		}
		subjects = append(subjects, subject{"linux-" + arch, img.Manifest, assets})
		for _, a := range assets {
			a.Evidence = "linux/" + arch + " " + img.Manifest + " " + a.Evidence
			index.Assets = append(index.Assets, a)
		}
	}
	subjects = append(subjects, index)
	return s.archive(subjects, r, hexDigest(spdx))
}

const limits = "Selected Go implementations and packaging controls only. Base OS libraries, other dependencies, policy, runtime use and negotiated protocols are unverified. No GA trust or completeness claim."

func (s schemas) archive(subjects []subject, r receipt, sbom string) ([]byte, error) {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	w := tar.NewWriter(z)
	add := func(name string, data []byte) error {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data))}); err != nil {
			return err
		}
		_, err := w.Write(data)
		return err
	}
	document := func(name string, doc map[string]any) error {
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		if strings.HasSuffix(name, ".cdx.json") {
			var decoded any
			if json.Unmarshal(b, &decoded) != nil || s.cdx.Validate(decoded) != nil {
				return fmt.Errorf("invalid CycloneDX 1.6 document %s", name)
			}
		}
		return add(name, b)
	}
	var summary strings.Builder
	fmt.Fprintf(&summary, "Signals %s at %s\n%s\n", r.Version, r.Revision, limits)
	var all []any
	for _, sub := range subjects {
		if !sha.MatchString(sub.Digest) || len(sub.Assets) == 0 {
			return nil, fmt.Errorf("missing subject evidence")
		}
		fmt.Fprintf(&summary, "\n%s %s\n", sub.Name, sub.Digest)
		var components []any
		for i, a := range sub.Assets {
			props := map[string]string{"subject": sub.Name, "digest": sub.Digest, "context": a.Context, "evidence": a.Evidence, "confidence": "direct static observation", "source-discovered": "unknown", "dependency-available": "unknown", "compiled": "unknown", "distributed": "observed", "configured": "unknown", "runtime-loaded": "unknown", "runtime-negotiated": "unknown"}
			if a.Source != "" {
				props["source-discovered"] = a.Source
			}
			if strings.Contains(a.Evidence, " defines ") {
				props["compiled"] = "observed"
				props["dependency-available"] = "observed"
			}
			cp := map[string]any{"assetType": "algorithm", "algorithmProperties": map[string]any{"primitive": a.Primitive}}
			if a.Name == "TLS" {
				cp = map[string]any{"assetType": "protocol", "protocolProperties": map[string]any{"type": "tls"}}
			}
			components = append(components, map[string]any{"type": "cryptographic-asset", "name": a.Name, "bom-ref": fmt.Sprintf("%s-%d", sub.Name, i), "cryptoProperties": cp, "properties": properties(props)})
			fmt.Fprintf(&summary, "  %s (%s) — %s\n", a.Name, a.Context, a.Evidence)
		}
		all = append(all, components...)
		if err := document(sub.Name+".cdx.json", cycloneDX(r, sub.Name, sub.Digest, components)); err != nil {
			return nil, err
		}
	}
	if err := document("signals.cdx.json", cycloneDX(r, "signals", "", all)); err != nil {
		return nil, err
	}
	if err := document("coverage.json", map[string]any{"schema_validator": "github.com/santhosh-tekuri/jsonschema/v5@v5.3.1", "revision": r.Revision, "version": r.Version, "spdx_sha256": sbom, "subjects": subjects, "schemas": schemaPins, "limits": limits, "runtime-loaded": "unknown", "runtime-negotiated": "unknown", "ga_ready": false}); err != nil {
		return nil, err
	}
	if err := add("inventory.txt", []byte(summary.String())); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func properties(values map[string]string) []map[string]string {
	var out []map[string]string
	for _, key := range slices.Sorted(maps.Keys(values)) {
		out = append(out, map[string]string{"name": "elevarq:cbom:" + key, "value": values[key]})
	}
	return out
}

func cycloneDX(r receipt, name, digest string, components []any) map[string]any {
	component := map[string]any{"type": "application", "name": name, "version": r.Version}
	if digest != "" {
		component["type"] = "file"
		component["hashes"] = []any{map[string]string{"alg": "SHA-256", "content": strings.TrimPrefix(digest, "sha256:")}}
	}
	return map[string]any{"bomFormat": "CycloneDX", "specVersion": "1.6", "version": 1, "metadata": map[string]any{"component": component, "properties": properties(map[string]string{"revision": r.Revision, "limitations": limits})}, "components": components}
}

func writeBundle(dist string, b []byte, check bool) error {
	filename := filepath.Join(dist, "cbom.tar.gz")
	if check {
		got, err := os.ReadFile(filename)
		if err != nil || !bytes.Equal(got, b) {
			return fmt.Errorf("CBOM bundle differs from validated evidence")
		}
		return nil
	}
	f, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
