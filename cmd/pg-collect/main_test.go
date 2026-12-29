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

// AC-PGC-05 — both areas in one verified document. Gated on SIGNALS_PG_DSN.
func TestLive_PGCollectCommand(t *testing.T) {
	dsn := os.Getenv("SIGNALS_PG_DSN")
	if dsn == "" {
		t.Skip("SIGNALS_PG_DSN not set; live pg-collect test skipped")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	pass, _ := u.User.Password()

	var stdout, stderr bytes.Buffer
	code := run(
		[]string{"-host", u.Hostname(), "-port", u.Port(), "-dbname", strings.TrimPrefix(u.Path, "/"),
			"-user", u.User.Username(), "-schemas", "elevarq_fixture"},
		func(k string) string {
			if k == "SIGNALS_PG_PASSWORD" {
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
	if doc.Metadata.Engine != "postgresql" || doc.Metadata.SourceCharset == "" || doc.Metadata.EngineVersion == "" {
		t.Fatalf("manifest metadata = %+v", doc.Metadata)
	}
	for name, version := range map[string]string{
		"structural-catalog":  "structural-catalog.v1",
		"procedural-source":   "procedural-source.v1",
		"security-ownership":  "security-ownership.v1",
		"collation-locale":    "collation-locale.v1",
		"extension-inventory": "extension-inventory.v1",
		"config-surface":      "config-surface.v1",
		"upgrade-blockers":    "upgrade-blockers.v1",
		"replication-posture": "replication-posture.v1",
	} {
		area, ok := doc.Areas[name]
		if !ok || area.SchemaVersion != version {
			t.Fatalf("area %s missing/wrong: %+v", name, doc.Areas)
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
