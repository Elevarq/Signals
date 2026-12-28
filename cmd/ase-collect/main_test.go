//go:build ase_freetds

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// AC-EMT-04 — EMT-R003
func TestASECollectCmd_RequiresEnvPassword(t *testing.T) {
	var out, errb bytes.Buffer
	code := run([]string{"-host", "localhost", "-port", "5100", "-user", "sa", "-databases", "pubs2"},
		func(string) string { return "" }, &out, &errb)
	if code == 0 || out.Len() != 0 || !strings.Contains(errb.String(), "SIGNALS_ASE_PASSWORD") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errb.String())
	}
}

// AC-EMT-05 — EMT-R001 failure row
func TestASECollectCmd_CollectorFailure(t *testing.T) {
	var out, errb bytes.Buffer
	code := run([]string{"-host", "127.0.0.1", "-port", "1", "-user", "sa", "-databases", "pubs2"},
		func(k string) string {
			if k == "SIGNALS_ASE_PASSWORD" {
				return "x"
			}
			return ""
		}, &out, &errb)
	if code == 0 || out.Len() != 0 || errb.Len() == 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errb.String())
	}
}

// AC-SEC-03 / AC-ACC-07 / AC-ADP-05 — every collected area in one
// verified document. Gated on SIGNALS_ASE_DSN.
func TestLive_ASECollectThreeAreas(t *testing.T) {
	dsn := os.Getenv("SIGNALS_ASE_DSN")
	if dsn == "" {
		t.Skip("SIGNALS_ASE_DSN not set; live ase-collect test skipped")
	}
	parts := map[string]string{}
	for _, kv := range strings.Split(dsn, ";") {
		k, v, _ := strings.Cut(kv, "=")
		parts[k] = v
	}
	var stdout, stderr bytes.Buffer
	code := run(
		[]string{"-host", parts["host"], "-port", parts["port"], "-user", parts["user"],
			"-databases", "pubs2", "-engine-version", "16.0 SP02"},
		func(k string) string {
			if k == "SIGNALS_ASE_PASSWORD" {
				return parts["pwd"]
			}
			return ""
		}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	var doc struct {
		Areas map[string]struct {
			SchemaVersion string          `json:"schema_version"`
			Digest        string          `json:"digest"`
			Payload       json.RawMessage `json:"payload"`
		} `json:"areas"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatalf("document: %v", err)
	}
	for name, version := range map[string]string{
		"structural-catalog":        "structural-catalog.v1",
		"procedural-source":         "procedural-source.v1",
		"security-ownership":        "security-ownership.v1",
		"configuration-environment": "configuration-environment.v1",
		"workload-usage":            "workload-usage.v1",
		"data-profile":              "data-profile.v1",
		"operational-surface":       "operational-surface.v1",
	} {
		area, ok := doc.Areas[name]
		if !ok || area.SchemaVersion != version {
			t.Fatalf("area %s missing/wrong (have: %d areas)", name, len(doc.Areas))
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, area.Payload); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(compact.Bytes())
		if hex.EncodeToString(sum[:]) != area.Digest {
			t.Fatalf("%s digest mismatch", name)
		}
	}
}
