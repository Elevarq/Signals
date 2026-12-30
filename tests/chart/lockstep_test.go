// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package chart_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

const chart = "../../deploy/helm/signals"

func readYAML(t *testing.T, name string, dst any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(chart, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, dst); err != nil {
		t.Fatal(err)
	}
}

// #477. Compare the entire version, including prerelease identifiers.
// A literal default tag can survive release-time --app-version stamping.
func TestChartVersionLockstep(t *testing.T) {
	var meta struct {
		Version    string
		AppVersion string `yaml:"appVersion"`
	}
	var values struct {
		Image struct {
			Repository string
			Tag        *string
		}
	}
	readYAML(t, "Chart.yaml", &meta)
	readYAML(t, "values.yaml", &values)
	if meta.Version == "" || meta.Version != meta.AppVersion {
		t.Fatalf("version=%q appVersion=%q", meta.Version, meta.AppVersion)
	}
	if values.Image.Repository != "ghcr.io/elevarq/signals" || values.Image.Tag == nil || *values.Image.Tag != "" {
		t.Fatal("the public image must inherit appVersion through an empty image.tag")
	}
}

func TestPackagedImage(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm CLI unavailable")
	}
	helm := func(args ...string) []byte {
		t.Helper()
		data, err := exec.Command("helm", args...).Output()
		if err != nil {
			t.Fatalf("helm %v: %v", args, err)
		}
		return data
	}
	const version = "8.7.6-rc.123"
	dir := t.TempDir()
	helm("package", chart, "--destination", dir, "--version", version, "--app-version", version)
	archive := filepath.Join(dir, "signals-"+version+".tgz")
	for _, tag := range []string{"", "8.7.6-rc.124"} {
		args := []string{"template", "test", archive, "--show-only", "templates/deployment.yaml"}
		want := version
		if tag != "" {
			args = append(args, "--set-string", "image.tag="+tag)
			want = tag
		}
		var dep struct {
			Spec struct {
				Template struct {
					Spec struct {
						Containers []struct{ Name, Image string }
					}
				}
			}
		}
		if err := yaml.Unmarshal(helm(args...), &dep); err != nil {
			t.Fatal(err)
		}
		containers := dep.Spec.Template.Spec.Containers
		if len(containers) != 1 || containers[0].Name != "signals" || containers[0].Image != "ghcr.io/elevarq/signals:"+want {
			t.Fatalf("expected tag %q, got %+v", want, containers)
		}
	}
}
