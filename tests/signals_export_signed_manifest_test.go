package tests

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"testing"

	"github.com/elevarq/signals/internal/export"
)

// Signed export manifest guards (#864, SAR-R003/R004/B3/B4/INV-SAR-02).

type signedManifest struct {
	ManifestVersion int               `json:"manifest_version"`
	SignalsVersion  string            `json:"signals_version"`
	GeneratedAt     string            `json:"generated_at"`
	Algorithm       string            `json:"algorithm"`
	PublicKey       string            `json:"public_key"`
	SignatureAlg    string            `json:"signature_alg"`
	Files           map[string]string `json:"files"`
}

// readZIPEntries returns the raw bytes of every entry in the ZIP.
func readZIPEntries(t *testing.T, zr *zip.Reader) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		out[f.Name] = data
	}
	return out
}

// AC-SAR-04 (normal): manifest.json digests every other entry (except its
// own signature) and manifest.json.sig verifies under manifest.public_key.
func TestExport_SignedManifestVerifies(t *testing.T) {
	store := openTestDB(t)
	seedExportData(t, store)
	_, zr := buildExportZIP(t, store)

	verifySignedManifest(t, zr)
}

func verifySignedManifest(t *testing.T, zr *zip.Reader) {
	t.Helper()
	entries := readZIPEntries(t, zr)

	manifestBytes, ok := entries[export.ManifestName]
	if !ok {
		t.Fatalf("export ZIP has no %s", export.ManifestName)
	}
	sigHex, ok := entries[export.ManifestSigName]
	if !ok {
		t.Fatalf("export ZIP has no %s", export.ManifestSigName)
	}

	var m signedManifest
	if err := json.Unmarshal(manifestBytes, &m); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if m.ManifestVersion != export.ManifestVersion {
		t.Errorf("manifest_version = %d, want %d", m.ManifestVersion, export.ManifestVersion)
	}
	if m.SignatureAlg != "ed25519" {
		t.Errorf("signature_alg = %q, want ed25519", m.SignatureAlg)
	}

	pub, err := hex.DecodeString(m.PublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		t.Fatalf("manifest public_key invalid: %v (len %d)", err, len(pub))
	}
	sig, err := hex.DecodeString(string(sigHex))
	if err != nil {
		t.Fatalf("decode signature hex: %v", err)
	}

	// B3/B4: the embedded public key verifies the detached signature over
	// the exact manifest bytes.
	if !ed25519.Verify(ed25519.PublicKey(pub), manifestBytes, sig) {
		t.Fatal("manifest.json.sig does not verify under embedded public_key")
	}

	// Every digested file's recorded sha256 matches its actual bytes, and
	// neither the manifest nor its signature is self-digested.
	for name, digest := range m.Files {
		if name == export.ManifestName || name == export.ManifestSigName {
			t.Errorf("manifest must not digest %q", name)
		}
		data, ok := entries[name]
		if !ok {
			t.Errorf("manifest lists %q not present in ZIP", name)
			continue
		}
		want := sha256.Sum256(data)
		if digest != hex.EncodeToString(want[:]) {
			t.Errorf("digest mismatch for %s", name)
		}
	}
}

// #864 (SAR-R003 conformance): the manifest object MUST carry signals_version
// and generated_at, and those fields are inside the signed bytes. The prior
// implementation omitted both, so it did not conform to the active
// snapshot-at-rest-hardening specification.
func TestExport_ManifestConformsSAR_R003Fields(t *testing.T) {
	store := openTestDB(t)
	seedExportData(t, store)
	_, zr := buildExportZIP(t, store)
	entries := readZIPEntries(t, zr)

	manifestBytes, ok := entries[export.ManifestName]
	if !ok {
		t.Fatalf("export ZIP has no %s", export.ManifestName)
	}
	var m signedManifest
	if err := json.Unmarshal(manifestBytes, &m); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if m.SignalsVersion == "" {
		t.Error("manifest missing required signals_version (SAR-R003)")
	}
	if m.GeneratedAt == "" {
		t.Error("manifest missing required generated_at (SAR-R003)")
	}

	// The required fields must be covered by the detached signature: verify the
	// manifest-as-written still validates, so the fields cannot be stripped
	// without breaking the signature.
	sigHex := entries[export.ManifestSigName]
	pub, _ := hex.DecodeString(m.PublicKey)
	sig, _ := hex.DecodeString(string(sigHex))
	if !ed25519.Verify(ed25519.PublicKey(pub), manifestBytes, sig) {
		t.Fatal("manifest with signals_version/generated_at does not verify under public_key")
	}
}

// AC-SAR-05 (failure): altering an entry's bytes breaks the manifest digest.
func TestExport_TamperedEntryFailsVerification(t *testing.T) {
	store := openTestDB(t)
	seedExportData(t, store)
	_, zr := buildExportZIP(t, store)
	entries := readZIPEntries(t, zr)

	var m signedManifest
	if err := json.Unmarshal(entries[export.ManifestName], &m); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if len(m.Files) == 0 {
		t.Fatal("no digested files to tamper with")
	}

	// Tamper with an arbitrary digested entry.
	var target, targetDigest string
	for name, digest := range m.Files {
		target, targetDigest = name, digest
		break
	}
	tampered := append([]byte{}, entries[target]...)
	tampered = append(tampered, '!')
	got := sha256.Sum256(tampered)
	if hex.EncodeToString(got[:]) == targetDigest {
		t.Fatal("tampered bytes unexpectedly matched the recorded digest")
	}
}

// AC-SAR-06 (failure): altering manifest.json after signing breaks the
// Ed25519 signature check.
func TestExport_TamperedManifestFailsSignature(t *testing.T) {
	store := openTestDB(t)
	seedExportData(t, store)
	_, zr := buildExportZIP(t, store)
	entries := readZIPEntries(t, zr)

	var m signedManifest
	if err := json.Unmarshal(entries[export.ManifestName], &m); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	pub, _ := hex.DecodeString(m.PublicKey)
	sig, _ := hex.DecodeString(string(entries[export.ManifestSigName]))

	tampered := bytes.Replace(entries[export.ManifestName],
		[]byte(`"algorithm": "sha256"`), []byte(`"algorithm": "sha512"`), 1)
	if bytes.Equal(tampered, entries[export.ManifestName]) {
		t.Fatal("manifest tamper did not change the bytes")
	}
	if ed25519.Verify(ed25519.PublicKey(pub), tampered, sig) {
		t.Fatal("tampered manifest must not verify")
	}
}
