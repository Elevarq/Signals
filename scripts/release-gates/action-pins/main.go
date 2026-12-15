// Command action-pins lists the distinct external GitHub repositories and
// full commit hashes used by workflows. No requests occur during parsing.
package main

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

var external = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9-]*/[a-zA-Z0-9_.-]+)(/[a-zA-Z0-9_.-]+)*@([0-9a-fA-F]{40})$`)

type step struct {
	Uses yaml.Node
	Run  yaml.Node
}

type workflow struct {
	Jobs map[string]struct {
		Uses  yaml.Node
		Steps []step
	}
}

func collect(path string, pins map[string]bool) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var wf workflow
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if dec.Decode(&wf) != nil || len(wf.Jobs) == 0 || dec.Decode(new(yaml.Node)) != io.EOF {
		return fmt.Errorf("%s: expected one workflow with jobs", filepath.Base(path))
	}
	for name, job := range wf.Jobs {
		// Reusable workflows have job-level uses. An ordinary job must
		// supply steps. Only inspect action references, never steps' inputs
		// or shell text that happens to contain "uses:".
		if job.Uses.Kind == 0 && len(job.Steps) == 0 {
			return fmt.Errorf("%s: job %q has no steps or uses", filepath.Base(path), name)
		}
		if job.Uses.Kind != 0 {
			if err := addPin(path, job.Uses, pins); err != nil {
				return err
			}
		}
		for _, s := range job.Steps {
			if s.Run.Kind != 0 && s.Uses.Kind == 0 {
				continue
			}
			if err := addPin(path, s.Uses, pins); err != nil {
				return err
			}
		}
	}
	return nil
}

func addPin(path string, n yaml.Node, pins map[string]bool) error {
	if n.Kind == yaml.AliasNode {
		n = *n.Alias
	}
	if n.Kind == yaml.ScalarNode && (strings.HasPrefix(n.Value, "./") || strings.HasPrefix(n.Value, "docker://")) {
		return nil
	}
	action, _, _ := strings.Cut(n.Value, "@")
	match := external.FindStringSubmatch(n.Value)
	if n.Kind != yaml.ScalarNode || match == nil || !fs.ValidPath(action) {
		return fmt.Errorf("%s:%d: uses must pin owner/repo[/path] to a full 40-hex commit SHA", filepath.Base(path), n.Line)
	}
	pins[strings.ToLower(match[1]+"@"+match[3])] = true
	return nil
}

func list(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	pins := map[string]bool{}
	for _, entry := range entries {
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".yaml", ".yml":
			if !entry.Type().IsRegular() {
				return fmt.Errorf("expected a regular workflow file: %s", entry.Name())
			}
			if err := collect(filepath.Join(dir, entry.Name()), pins); err != nil {
				return err
			}
		}
	}
	if len(pins) == 0 {
		return fmt.Errorf("no external GitHub action pins found")
	}
	for _, line := range slices.Sorted(maps.Keys(pins)) {
		fmt.Println(line)
	}
	return nil
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "expected a workflow directory")
		os.Exit(2)
	}
	if err := list(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "verify-action-pins:", err)
		os.Exit(1)
	}
}
