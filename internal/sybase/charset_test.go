//go:build ase_freetds

package sybase

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-ASC-13 — B10
func TestASE_Live_CharsetFidelity(t *testing.T) {
	cfg := liveConfig(t)
	cfg.Databases = []string{"interpubs"}
	area, err := CollectProcedural(context.Background(), cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Databases[0].Status != migrationsnapshot.StatusCollected {
		t.Fatalf("scope = %+v", area.Databases[0])
	}
	var src string
	for _, o := range area.Databases[0].Objects {
		if !utf8.ValidString(o.Source) || strings.ContainsRune(o.Source, '�') {
			t.Fatalf("%s: source not clean UTF-8", o.Name)
		}
		if o.Name == "resume_fr" {
			src = o.Source
		}
	}
	for _, want := range []string{"Résumé", "tempête", "reçue", "straße"} {
		if !strings.Contains(src, want) {
			t.Fatalf("resume_fr source missing %q:\n%s", want, src)
		}
	}
	st, err := Collect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("structural: %v", err)
	}
	for _, d := range st.Databases {
		for _, v := range d.Views {
			if !utf8.ValidString(v.Definition) {
				t.Fatalf("view %s definition not valid UTF-8", v.Name)
			}
		}
	}
	if got := transcoderFor("utf8"); got != nil {
		t.Fatalf("unsupported charsets must yield no transcoder (classified gap), got one for utf8-as-unknown")
	}
}
