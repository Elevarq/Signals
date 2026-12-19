//go:build ase_freetds

package main

import (
	"bytes"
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
