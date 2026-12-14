package main

import "testing"

// TestShellSingleQuote verifies the install-plan `--format sh` quoting is
// injection-safe so signals-install.sh can eval it (CIM-R008): the only
// dangerous character inside single quotes is the single quote itself.
func TestShellSingleQuote(t *testing.T) {
	cases := map[string]string{
		"/srv/shared/signals": `'/srv/shared/signals'`,
		"pg-primary":          `'pg-primary'`,
		"":                    `''`,
		"a b c":               `'a b c'`,
		"it's":                `'it'\''s'`,
		"x'; rm -rf /":        `'x'\''; rm -rf /'`,
	}
	for in, want := range cases {
		if got := shellSingleQuote(in); got != want {
			t.Errorf("shellSingleQuote(%q) = %s, want %s", in, got, want)
		}
	}
}
