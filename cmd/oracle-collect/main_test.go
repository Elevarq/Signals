package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
)

// AC-OSC-06 — the emitted snapshot document verifies against the contract
// gates and carries the Oracle manifest facts. Gated on SIGNALS_ORACLE_DSN.
func TestLive_OracleCollectCommand(t *testing.T) {
	dsn := os.Getenv("SIGNALS_ORACLE_DSN")
	if dsn == "" {
		t.Skip("SIGNALS_ORACLE_DSN not set; live Oracle emitter test skipped")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	pass, _ := u.User.Password()

	var stdout, stderr bytes.Buffer
	code := run(
		[]string{"-host", u.Hostname(), "-port", u.Port(), "-service", strings.TrimPrefix(u.Path, "/"),
			"-user", u.User.Username(), "-schemas", "ELEVARQ_MIGRATION", "-engine-version", "23ai Free"},
		func(k string) string {
			if k == "SIGNALS_ORACLE_PASSWORD" {
				return pass
			}
			return ""
		}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}

	var doc struct {
		Metadata struct {
			Engine        string `json:"engine"`
			EngineVersion string `json:"engine_version"`
			SourceCharset string `json:"source_charset"`
		} `json:"metadata"`
		Areas map[string]struct {
			SchemaVersion string          `json:"schema_version"`
			Digest        string          `json:"digest"`
			Payload       json.RawMessage `json:"payload"`
		} `json:"areas"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatalf("document: %v", err)
	}
	if doc.Metadata.Engine != "oracle" || doc.Metadata.SourceCharset == "" || doc.Metadata.EngineVersion == "" {
		t.Fatalf("manifest metadata = %+v", doc.Metadata)
	}
	// Every area in one document (AC-OPC-05 / AC-OSEC-03 / AC-OCC-06),
	// each passing the digest gate.
	for name, version := range map[string]string{
		"structural-catalog":        "structural-catalog.v1",
		"procedural-source":         "procedural-source.v1",
		"security-ownership":        "security-ownership.v1",
		"configuration-environment": "configuration-environment.v1",
		"data-profile":              "data-profile.v1",
		"workload-usage":            "workload-usage.v1",
		"operational-surface":       "operational-surface.v1",
	} {
		area, ok := doc.Areas[name]
		if !ok || area.SchemaVersion != version {
			t.Fatalf("area %s = %+v", name, doc.Areas)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, area.Payload); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(compact.Bytes())
		if hex.EncodeToString(sum[:]) != area.Digest {
			t.Fatalf("%s payload digest mismatch — the consumer gate would refuse this document", name)
		}
	}
}
