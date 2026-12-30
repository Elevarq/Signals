package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/opencontainers/go-digest"
	"github.com/opencontainers/image-spec/schema"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
)

type image struct {
	descriptors []v1.Descriptor
	Manifest    string `json:"manifest"`
	Config      string `json:"config"`
	Layers      int    `json:"layers"`
}

type layout string

var sha = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

// Hash the actual bytes at every edge, including the root descriptor in
// ORAS's layout. Neither advertised sizes nor the blob filenames are proof.
func (dir layout) blob(d v1.Descriptor, media string) (*os.File, error) {
	if !sha.MatchString(d.Digest.String()) || d.MediaType != media || d.Size <= 0 || len(d.URLs) != 0 || d.Data != nil {
		return nil, fmt.Errorf("invalid descriptor for %s: %s %s (%d bytes)", media, d.MediaType, d.Digest, d.Size)
	}
	name := filepath.Join(string(dir), "blobs", "sha256", d.Digest.Encoded())
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil || n != d.Size || digest.NewDigest(digest.SHA256, h) != d.Digest {
		f.Close()
		return nil, fmt.Errorf("blob %s: read, size or digest mismatch (%d of %d bytes, err=%v)", d.Digest, n, d.Size, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func decode(b []byte, v schema.Validator, out any) error {
	if err := v.Validate(bytes.NewReader(b)); err != nil {
		return fmt.Errorf("%s: %w", v, err)
	}
	return json.Unmarshal(b, out)
}

func (dir layout) document(d v1.Descriptor, v schema.Validator, out any) error {
	f, err := dir.blob(d, string(v))
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	return decode(b, v, out)
}

// Consume the whole uncompressed stream, including tar end padding. Never
// extract layer contents. The gzip CRC is checked on the final read.
func (dir layout) layer(d v1.Descriptor, diff digest.Digest) error {
	f, err := dir.blob(d, v1.MediaTypeImageLayerGzip)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer z.Close()
	h := sha256.New()
	stream := io.TeeReader(z, h)
	tr := tar.NewReader(stream)
	for {
		_, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid tar: %w", err)
		}
	}
	if _, err := io.Copy(io.Discard, stream); err != nil {
		return err
	}
	if digest.NewDigest(digest.SHA256, h) != diff {
		return fmt.Errorf("diff ID mismatch for %s", d.Digest)
	}
	return nil
}

func checkLabels(labels map[string]string, version, revision string) error {
	const prefix = "org.opencontainers.image."
	for _, key := range strings.Fields("created source revision version title vendor licenses description url") {
		if strings.TrimSpace(labels[prefix+key]) == "" {
			return fmt.Errorf("missing image label %s", prefix+key)
		}
	}
	if labels[prefix+"version"] != version || labels[prefix+"revision"] != revision {
		return fmt.Errorf("image labels do not match release version and source SHA")
	}
	return nil
}

func (dir layout) manifest(d v1.Descriptor, version, revision string, attestation bool) (image, error) {
	var m v1.Manifest
	if err := dir.document(d, schema.ValidatorMediaTypeManifest, &m); err != nil {
		return image{}, err
	}
	if m.MediaType != v1.MediaTypeImageManifest || len(m.Layers) == 0 || m.Subject != nil || m.ArtifactType != "" {
		return image{}, fmt.Errorf("unexpected manifest type, subject or empty layer set")
	}
	var cfg v1.Image
	if err := dir.document(m.Config, schema.ValidatorMediaTypeImageConfig, &cfg); err != nil {
		return image{}, err
	}
	if cfg.OS != d.Platform.OS || cfg.Architecture != d.Platform.Architecture || (cfg.Variant != "" && d.Platform.Variant != "" && cfg.Variant != d.Platform.Variant) {
		return image{}, fmt.Errorf("manifest platform differs from config")
	}
	if len(cfg.RootFS.DiffIDs) != len(m.Layers) {
		return image{}, fmt.Errorf("diff ID count differs from layer count")
	}
	if !attestation {
		if err := checkLabels(cfg.Config.Labels, version, revision); err != nil {
			return image{}, err
		}
	}
	for i, layer := range m.Layers {
		diff := cfg.RootFS.DiffIDs[i]
		if attestation {
			// BuildKit's in-toto statements are uncompressed JSON, not tar files.
			f, err := dir.blob(layer, "application/vnd.in-toto+json")
			if err != nil {
				return image{}, err
			}
			b, err := io.ReadAll(f)
			f.Close()
			if err != nil || !json.Valid(b) || layer.Digest != diff {
				return image{}, fmt.Errorf("invalid attestation blob %s", layer.Digest)
			}
		} else if err := dir.layer(layer, diff); err != nil {
			return image{}, fmt.Errorf("layer %d: %w", i, err)
		}
	}
	return image{Manifest: d.Digest.String(), Config: m.Config.Digest.String(), Layers: len(m.Layers), descriptors: m.Layers}, nil
}

func checkLayout(path, sum, version, revision string) (map[string]image, error) {
	dir := layout(path)
	header, err := os.ReadFile(filepath.Join(path, "oci-layout"))
	if err != nil {
		return nil, err
	}
	if err := decode(header, schema.ValidatorMediaTypeLayoutHeader, &v1.ImageLayout{}); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(path, "index.json"))
	if err != nil {
		return nil, err
	}
	var outer, index v1.Index
	if err := decode(raw, schema.ValidatorMediaTypeImageIndex, &outer); err != nil {
		return nil, err
	}
	// ORAS may also list untagged children at the top level. Follow only
	// the unique verified ref, and traverse its actual content-addressed index.
	var roots []v1.Descriptor
	for _, entry := range outer.Manifests {
		if entry.Annotations[v1.AnnotationRefName] == "verified" {
			roots = append(roots, entry)
		}
	}
	if len(roots) != 1 || roots[0].Digest.String() != sum {
		return nil, fmt.Errorf("transfer did not yield the expected index %s", sum)
	}
	if err := dir.document(roots[0], schema.ValidatorMediaTypeImageIndex, &index); err != nil {
		return nil, err
	}
	if index.MediaType != v1.MediaTypeImageIndex || index.Subject != nil || index.ArtifactType != "" {
		return nil, fmt.Errorf("expected a runnable OCI image index")
	}
	images := map[string]image{}
	subjects := map[string]bool{}
	var links []string
	for _, d := range index.Manifests {
		p := d.Platform
		if p == nil {
			return nil, fmt.Errorf("missing platform for %s", d.Digest)
		}
		kind := d.Annotations["vnd.docker.reference.type"]
		att := kind == "attestation-manifest" && p.OS == "unknown" && p.Architecture == "unknown"
		if !att && (kind != "" || p.OS != "linux" || (p.Architecture != "amd64" && p.Architecture != "arm64")) {
			return nil, fmt.Errorf("unsupported platform %s/%s or descriptor type %q", p.OS, p.Architecture, kind)
		}
		img, err := dir.manifest(d, version, revision, att)
		if err != nil {
			return nil, fmt.Errorf("%s/%s %s: %w", p.OS, p.Architecture, d.Digest, err)
		}
		if att {
			links = append(links, d.Annotations["vnd.docker.reference.digest"])
			continue
		}
		key := p.OS + "/" + p.Architecture
		if _, duplicate := images[key]; duplicate {
			return nil, fmt.Errorf("duplicate %s", key)
		}
		images[key] = img
		subjects[img.Manifest] = true
	}
	if len(images) != 2 {
		return nil, fmt.Errorf("require linux/amd64 and linux/arm64")
	}
	for _, link := range links {
		if !subjects[link] {
			return nil, fmt.Errorf("unbound attestation for %q", link)
		}
	}
	return images, nil
}
