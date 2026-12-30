package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"
)

// A read-only loopback fixture exercises the actual ORAS layout writer and
// crane's remote validation. No Docker daemon, external registry or login.
func loopback(t *testing.T, dir, sum string) string {
	for _, tool := range []string{"oras", "crane"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("install ORAS and crane for the additional transport test")
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DOCKER_CONFIG", home)
	t.Setenv("NO_PROXY", "localhost,127.0.0.1")
	t.Setenv("REGISTRY_AUTH_FILE", "")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			t.Errorf("unexpected write %s", r.Method)
			w.WriteHeader(405)
			return
		}
		if r.URL.Path == "/v2/" {
			w.WriteHeader(200)
			return
		}
		key := filepath.Base(r.URL.Path)
		if key == version {
			key = sum
		}
		if !sha.MatchString(key) {
			http.NotFound(w, r)
			return
		}
		data, err := os.ReadFile(filepath.Join(dir, "blobs/sha256", strings.TrimPrefix(key, "sha256:")))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		media := "application/octet-stream"
		if strings.Contains(r.URL.Path, "/manifests/") {
			var m v1.Descriptor
			if err := json.Unmarshal(data, &m); err != nil {
				t.Error(err)
			}
			media = m.MediaType
			if media == "" {
				// Helm can supply the type via HTTP only.
				media = v1.MediaTypeImageManifest
			}
		}
		w.Header().Set("Content-Type", media)
		w.Header().Set("Docker-Content-Digest", key)
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		w.WriteHeader(http.StatusOK)
		if r.Method == "GET" {
			_, _ = w.Write(data)
		}
	}))
	t.Cleanup(server.Close)
	return "localhost:" + strings.Split(server.URL, ":")[2] + "/elevarq/signals@"
}

func TestLoopback(t *testing.T) {
	dir, sum := fixture(t, "")
	ref := loopback(t, dir, sum) + sum
	result, err := checkChannel([]string{ref, version, revision, version}, execute)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Platforms) != 2 || result.Digest != sum {
		t.Fatal(result)
	}
}
