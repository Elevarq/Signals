package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateCLIExport(t *testing.T) {
	t.Setenv("SIGNALS_API_TOKEN", "")
	for _, tc := range []string{"new", "replace", "interrupted", "symlink", "directory"} {
		t.Run(tc, func(t *testing.T) {
			dir := t.TempDir()
			dst := filepath.Join(dir, "sample.zip")
			original := filepath.Join(dir, "old")
			if err := os.WriteFile(original, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(original, 0644); err != nil {
				t.Fatal(err)
			}
			var err error
			switch tc {
			case "replace", "interrupted":
				err = os.Link(original, dst)
			case "symlink":
				err = os.Symlink(original, dst)
			case "directory":
				err = os.Mkdir(dst, 0700)
			}
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/export" {
					http.NotFound(w, r)
					return
				}
				if tc == "interrupted" {
					w.Header().Set("Content-Length", "100")
				}
				_, _ = io.WriteString(w, "private evidence")
			}))
			defer srv.Close()
			c := newRootCmd()
			c.SilenceUsage = true
			c.SilenceErrors = true
			c.SetArgs([]string{"--api-addr", srv.URL, "export", "-o", dst})
			err = c.Execute()
			success := tc == "new" || tc == "replace"
			if (err == nil) != success {
				t.Errorf("unexpected outcome: %v", err)
			}
			if data, readErr := os.ReadFile(original); readErr != nil || string(data) != "original" {
				t.Error("original inode modified")
			}
			if success {
				info, statErr := os.Lstat(dst)
				if statErr != nil {
					t.Fatal(statErr)
				}
				if info.Mode() != 0600 {
					t.Errorf("got %v, want private regular output", info.Mode())
				}
				if data, readErr := os.ReadFile(dst); readErr != nil || string(data) != "private evidence" {
					t.Error("missing complete output")
				}
			} else if tc == "symlink" {
				if link, linkErr := os.Readlink(dst); linkErr != nil || link != original {
					t.Error("symlink changed")
				}
			} else if tc == "interrupted" {
				if data, readErr := os.ReadFile(dst); readErr != nil || string(data) != "original" {
					t.Error("interrupted response replaced output")
				}
			}
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 2 {
				t.Errorf("unexpected directory after export: %v, %v", files, err)
			}
		})
	}
}
