package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestCBOMSchemas(t *testing.T) {
	if _, err := pinnedSchema(schemaPins[0], []byte("{}")); err == nil {
		t.Fatal("accepted different schema bytes")
	}
	if os.Getenv("CBOM_INTEGRATION") != "1" {
		t.Skip("set CBOM_INTEGRATION=1 to fetch verified upstream schemas")
	}
	s, err := loadSchemas()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("syft"); err == nil {
		t.Setenv("SYFT_CHECK_FOR_APP_UPDATE", "false")
		b, err := exec.Command("syft", "dir:.", "-o", "spdx-json").Output()
		if err != nil || s.checkSPDX(b) != nil {
			t.Fatal("real Syft SPDX rejected", err)
		}
	}
	if err = s.checkSPDX([]byte(validSPDX)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"{}",
		strings.Replace(validSPDX, `"packages"`, `"unused"`, 1),
		strings.Replace(validSPDX, `"downloadLocation":"NOASSERTION"`, `"downloadLocation":false`, 1),
		strings.Replace(validSPDX, "SPDX-2.3", "SPDX-2.2", 1),
		strings.Replace(validSPDX, "CC0-1.0", "invalid", 1),
		`{"bomFormat":"CycloneDX","specVersion":"1.6"}`,
	} {
		if s.checkSPDX([]byte(bad)) == nil {
			t.Fatal("accepted bad SPDX")
		}
	}
	if s.cdx.Validate(map[string]any{"bomFormat": "CycloneDX", "specVersion": "1.6", "components": []any{map[string]any{"type": "invalid"}}}) == nil {
		t.Fatal("accepted malformed CDX")
	}
}

const validSPDX = `{"SPDXID":"SPDXRef-DOCUMENT","spdxVersion":"SPDX-2.3","dataLicense":"CC0-1.0","name":"synthetic marker PRIVATE_VALUE","documentNamespace":"https://example.org/spdx","creationInfo":{"created":"2026-01-01T01:01:01Z","creators":["Tool: fixture"]},"packages":[{"SPDXID":"SPDXRef-stdlib","name":"stdlib","downloadLocation":"NOASSERTION"}]}`
