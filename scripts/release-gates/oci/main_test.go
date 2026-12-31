package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
)

const version = "2.0.0-rc.3"
const revision = "0123456789abcdef0123456789abcdef01234567"
const repo = "registry.invalid/elevarq/signals"

type object = map[string]any

func put(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

// Mutate before serializing each parent so every negative except deliberate
// digest corruption has a valid chain of enclosing hashes and sizes.
func fixture(t *testing.T, defect string) (string, string) {
	return fixtureWithBinaries(t, defect, nil, revision)
}

func fixtureWithBinaries(t *testing.T, defect string, bins map[string][]byte, revision string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	encode := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	blob := func(media string, b []byte) object {
		sum := digest.FromBytes(b)
		if defect != "missing "+media {
			put(t, dir, "blobs/sha256/"+sum.Encoded(), b)
		}
		return object{"mediaType": media, "size": len(b), "digest": sum.String()}
	}
	var tarbuf, zip bytes.Buffer
	tw := tar.NewWriter(&tarbuf)
	if err := tw.WriteHeader(&tar.Header{Name: "hello", Mode: 0644}); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if defect == "bad tar" {
		tarbuf.Reset()
		tarbuf.WriteString(strings.Repeat("z", 1024))
	}
	zw := gzip.NewWriter(&zip)
	if _, err := zw.Write(tarbuf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if defect == "bad gzip" {
		zip.Reset()
		zip.WriteString("no gzip")
	}
	var entries []object
	for _, arch := range []string{"amd64", "arm64"} {
		if bins != nil {
			tarbuf.Reset()
			tw = tar.NewWriter(&tarbuf)
			for _, name := range []string{"signals", "signalsctl"} {
				data := bins[name+"-linux-"+arch]
				if err := tw.WriteHeader(&tar.Header{Name: "usr/local/bin/" + name, Mode: 0755, Size: int64(len(data))}); err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Write(data); err != nil {
					t.Fatal(err)
				}
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
			zip.Reset()
			zw.Reset(&zip)
			if _, err := zw.Write(tarbuf.Bytes()); err != nil {
				t.Fatal(err)
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
		}
		layer := blob(v1.MediaTypeImageLayerGzip, zip.Bytes())
		diff := []digest.Digest{digest.FromBytes(tarbuf.Bytes())}
		labels := map[string]string{}
		for _, key := range strings.Fields("created source revision version title vendor licenses description url") {
			labels["org.opencontainers.image."+key] = "filled"
		}
		labels["org.opencontainers.image.version"] = version
		labels["org.opencontainers.image.revision"] = revision
		if arch == "arm64" {
			switch defect {
			case "bad size":
				layer["size"] = zip.Len() + 1
			case "docker layer":
				layer["mediaType"] = "application/vnd.docker.image.rootfs.diff.tar.gzip"
			case "corrupt":
				put(t, dir, "blobs/sha256/"+digest.FromBytes(zip.Bytes()).Encoded(), bytes.Repeat([]byte("x"), zip.Len()))
			case "diffid":
				diff[0] = digest.FromString("wrong")
			case "count":
				diff = diff[:0]
			case "label":
				delete(labels, "org.opencontainers.image.licenses")
			case "blank":
				labels["org.opencontainers.image.vendor"] = " "
			case "version", "revision":
				labels["org.opencontainers.image."+defect] = "wrong"
			case "size", "digest", "mediaType":
				delete(layer, defect)
			}
		}
		config := object{"os": "linux", "architecture": arch, "rootfs": object{"type": "layers", "diff_ids": diff}, "config": object{"Labels": labels}}
		if defect == "schema" {
			config["config"].(object)["Env"] = "invalid"
		}
		cd := blob(v1.MediaTypeImageConfig, encode(config))
		if defect == "docker config" {
			cd["mediaType"] = "application/vnd.docker.container.image.v1+json"
		}
		manifest := object{"mediaType": v1.MediaTypeImageManifest, "schemaVersion": 2, "config": cd, "layers": []object{layer}}
		if defect == "artifact runnable" {
			manifest["artifactType"] = "application/vnd.docker.attestation.manifest.v1+json"
		}
		b := encode(manifest)
		if defect == "malformed" {
			b = []byte("{")
		}
		if defect == "manifest version" {
			manifest["schemaVersion"] = 1
			b = encode(manifest)
		}
		m := blob(v1.MediaTypeImageManifest, b)
		if defect == "docker manifest" {
			m["mediaType"] = "application/vnd.docker.distribution.manifest.v2+json"
		}
		m["platform"] = object{"os": "linux", "architecture": arch}
		if arch == "arm64" {
			switch defect {
			case "unsupported":
				m["platform"] = object{"os": "windows", "architecture": "arm64"}
			case "mismatch":
				m["platform"] = object{"os": "linux", "architecture": "amd64"}
			case "missing arch":
				continue
			case "duplicate":
				entries = append(entries, m)
			case "platform":
				delete(m, "platform")
			}
		}
		entries = append(entries, m)
		if defect == "without attestation" {
			continue
		}
		att := blob("application/vnd.in-toto+json", []byte(`{"predicateType":"fixture"}`))
		cfg := blob(v1.MediaTypeImageConfig, encode(object{"os": "unknown", "architecture": "unknown", "rootfs": object{"type": "layers", "diff_ids": []any{att["digest"]}}}))
		ref := m["digest"]
		if defect == "orphan" {
			ref = digest.FromString("missing").String()
		}
		if defect == "wrong attestation layer" {
			att["mediaType"] = v1.MediaTypeImageLayerGzip
		}
		envelope := object{"mediaType": v1.MediaTypeImageManifest, "schemaVersion": 2, "config": cfg, "layers": []object{att}}
		if strings.HasPrefix(defect, "artifact") {
			subj := object{"mediaType": m["mediaType"], "size": m["size"], "digest": ref}
			empty := v1.DescriptorEmptyJSON
			envelope["artifactType"] = "application/vnd.docker.attestation.manifest.v1+json"
			envelope["subject"] = subj
			switch defect {
			case "artifact type":
				envelope["artifactType"] = "other"
			case "artifact missing type":
				delete(envelope, "artifactType")
			case "artifact missing subject":
				delete(envelope, "subject")
			case "artifact subject size":
				subj["size"] = m["size"].(int) + 1
			case "artifact subject digest":
				subj["digest"] = digest.FromString("different").String()
			case "artifact subject media":
				subj["mediaType"] = v1.MediaTypeImageIndex
			case "artifact config bytes":
				empty.Data = []byte("[]")
			case "artifact config size":
				empty.Size++
			case "artifact config digest":
				empty.Digest = digest.FromString("wrong")
			case "artifact config type":
				empty.MediaType = v1.MediaTypeImageConfig
			}
			envelope["config"] = empty
			var layers []object
			for _, typ := range []string{"https://spdx.dev/Document", "https://slsa.dev/provenance/v1"} {
				hash := strings.TrimPrefix(ref.(string), "sha256:")
				if defect == "artifact statement" && len(layers) == 1 {
					hash = digest.FromString("different").Encoded()
				}
				statement := object{"_type": "https://in-toto.io/Statement/v1", "predicateType": typ, "predicate": object{},
					"subject": []object{{"digest": object{"sha256": hash}}}}
				if defect == "artifact missing statement subject" {
					delete(statement, "subject")
				}
				b := blob("application/vnd.in-toto+json", encode(statement))
				if defect == "artifact predicate" {
					typ = "other"
				}
				if defect == "artifact layer" {
					b["mediaType"] = v1.MediaTypeImageLayerGzip
				}
				b["annotations"] = object{"in-toto.io/predicate-type": typ}
				if defect == "artifact missing predicate annotation" {
					delete(b, "annotations")
				}
				layers = append(layers, b)
			}
			envelope["layers"] = layers
		}
		a := blob(v1.MediaTypeImageManifest, encode(envelope))
		a["platform"] = object{"os": "unknown", "architecture": "unknown"}
		a["annotations"] = object{"vnd.docker.reference.digest": ref, "vnd.docker.reference.type": "attestation-manifest"}
		if defect == "artifact missing link" {
			delete(a["annotations"].(object), "vnd.docker.reference.digest")
		}
		entries = append(entries, a)
	}
	index := object{"schemaVersion": 2, "mediaType": v1.MediaTypeImageIndex, "manifests": entries}
	if defect == "docker index" {
		index["mediaType"] = "application/vnd.docker.distribution.manifest.list.v2+json"
	}
	root := blob(v1.MediaTypeImageIndex, encode(index))
	root["annotations"] = object{"org.opencontainers.image.ref.name": "verified"}
	put(t, dir, "index.json", encode(object{"schemaVersion": 2, "manifests": []object{root}}))
	put(t, dir, "oci-layout", []byte(`{"imageLayoutVersion":"1.0.0"}`))
	return dir, root["digest"].(string)
}

func TestLayout(t *testing.T) {
	for _, defect := range []string{"", "without attestation", "bad tar", "bad gzip", "bad size", "docker index", "docker manifest", "docker config", "docker layer", "corrupt", "diffid", "count", "label", "blank", "version", "revision", "size", "digest", "mediaType", "schema", "malformed", "manifest version", "unsupported", "mismatch", "missing arch", "duplicate", "platform", "orphan", "wrong attestation layer", "missing " + v1.MediaTypeImageLayerGzip, "missing " + v1.MediaTypeImageConfig, "missing application/vnd.in-toto+json"} {
		t.Run(defect, func(t *testing.T) {
			dir, sum := fixture(t, defect)
			images, err := checkLayout(dir, sum, version, revision)
			if defect == "" || defect == "without attestation" {
				if err != nil || len(images) != 2 {
					t.Fatalf("valid layout: %v %v", images, err)
				}
				if _, err := checkLayout(dir, digest.FromString("other").String(), version, revision); err == nil {
					t.Fatal("accepted wrong index")
				}
			} else if err == nil {
				t.Fatal("accepted invalid layout")
			}
		})
	}
}

func TestBuildKitArtifact(t *testing.T) {
	for _, defect := range []string{"", "type", "missing type", "missing subject", "subject size",
		"subject digest", "subject media", "config bytes", "config size", "config digest",
		"config type", "statement", "predicate", "layer", "runnable", "missing statement subject",
		"missing predicate annotation", "missing link"} {
		t.Run(defect, func(t *testing.T) {
			dir, sum := fixture(t, "artifact "+defect)
			got, err := checkLayout(dir, sum, version, revision)
			if defect == "" && (err != nil || len(got) != 2) {
				t.Fatalf("valid BuildKit OCI artifacts: %v", err)
			}
			if defect != "" && err == nil {
				t.Fatal("accepted invalid BuildKit artifact")
			}
		})
	}
}

func TestChannel(t *testing.T) {
	for _, fail := range []string{"", "before", "copy", "after", "crane", "wrong destination", "stale bytes"} {
		t.Run(fail, func(t *testing.T) {
			dir, sum := fixture(t, "")
			ref := repo + "@" + sum
			var calls []string
			run := func(name string, args ...string) (string, error) {
				calls = append(calls, name)
				switch name + " " + args[0] {
				case "oras resolve":
					if args[1] != repo+":"+version {
						t.Fatal(args)
					}
					if (fail == "before" && len(calls) == 1) || (fail == "after" && len(calls) > 1) {
						return digest.FromString("drift").String(), nil
					}
					return sum, nil
				case "oras cp":
					if args[1] != "--to-oci-layout" || args[2] != ref || !strings.HasSuffix(args[3], ":verified") {
						t.Fatal(args)
					}
					if fail == "copy" {
						return "", errors.New("copy failed")
					}
					if fail == "stale bytes" {
						dir, _ = fixture(t, "")
					}
					if fail == "wrong destination" {
						return "", nil
					}
					if fail == "stale bytes" {
						put(t, dir, "index.json", []byte("{}"))
					}
					return "", os.Rename(dir, strings.TrimSuffix(args[3], ":verified"))
				case "crane validate":
					if args[1] != "--remote" || !strings.HasPrefix(args[2], repo+"@sha256:") || args[2] == ref {
						t.Fatal(args)
					}
					if fail == "crane" {
						return "", errors.New("validator failed")
					}
					return "", nil
				}
				return "", fmt.Errorf("unexpected command %s", name)
			}
			result, err := checkChannel([]string{ref, version, revision, version}, run)
			if fail == "" {
				if err != nil || strings.Join(calls, " ") != "oras oras crane crane oras" || result.Repository != repo || result.Digest != sum {
					t.Fatal(err, calls, result)
				}
			} else if err == nil {
				t.Fatal("invalid channel passed")
			}
		})
	}
}

func TestClaims(t *testing.T) {
	dir := t.TempDir()
	if claims(nil) == nil || claims([]string{dir + "/missing"}) == nil {
		t.Fatal("missing copy accepted")
	}
	for _, text := range []string{"OCI image-spec v1.1 conformant", "OCI Certified", "OCI-certified", "certified by OCI", "Open Container Initiative certified"} {
		put(t, dir, "copy", []byte(text))
		if (claims([]string{dir + "/copy"}) == nil) != strings.Contains(text, "conformant") {
			t.Fatal(text)
		}
	}
}

func TestBadInput(t *testing.T) {
	ref := repo + "@" + digest.FromString("index").String()
	for _, args := range [][]string{{}, {ref, version}, {repo + ":tag", version, revision}, {ref, "", revision}, {ref, version, "123"}, {ref, version, revision, ""}} {
		if _, err := checkChannel(args, func(cmd string, args ...string) (string, error) {
			t.Fatal("unexpected registry access")
			return "", nil
		}); err == nil {
			t.Fatal(args)
		}
	}
}

func TestExpandedArchiveLimit(t *testing.T) {
	// End markers can be followed by more compressed data. Include it in
	// both the byte budget and the digest, even when tar stops early.
	raw := make([]byte, 4096)
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	if _, err := w.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	var hashed bytes.Buffer
	if err := scanTar(bytes.NewReader(z.Bytes()), &hashed, int64(len(raw)), nil); err != nil || !bytes.Equal(hashed.Bytes(), raw) {
		t.Fatalf("exact limit: %v, %d bytes", err, hashed.Len())
	}
	for _, limit := range []int64{512, 1024, 4095} {
		hashed.Reset()
		if err := scanTar(bytes.NewReader(z.Bytes()), &hashed, limit, nil); err == nil || int64(hashed.Len()) > limit+1 {
			t.Fatalf("excess at limit %d: %v, %d bytes", limit, err, hashed.Len())
		}
	}
	bad := append([]byte(nil), z.Bytes()...)
	bad[len(bad)-8] ^= 1
	if err := scanTar(bytes.NewReader(bad), &hashed, 4096, nil); err == nil {
		t.Fatal("accepted invalid checksum")
	}
}
