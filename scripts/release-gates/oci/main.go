// Command oci checks the distributed Signals index. It never uploads or signs.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type receipt struct {
	Spec       string           `json:"image_spec"`
	Repository string           `json:"repository"`
	Digest     string           `json:"digest"`
	Tag        string           `json:"tag,omitempty"`
	Version    string           `json:"version"`
	Revision   string           `json:"revision"`
	Platforms  map[string]image `json:"platforms"`
}

type command func(string, ...string) (string, error)

func execute(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.Stderr = os.Stderr
	data, err := c.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, args[0], err)
	}
	return strings.TrimSpace(string(data)), nil
}

func checkChannel(args []string, run command) (receipt, error) {
	if len(args) != 3 && len(args) != 4 {
		return receipt{}, fmt.Errorf("usage: oci-guard repo@sha256:... VERSION SOURCE_SHA [TAG]")
	}
	ref, version, revision := args[0], args[1], args[2]
	repo, sum, _ := strings.Cut(ref, "@")
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(:[0-9]+)?(/[a-z0-9][a-z0-9_.-]*)+$`).MatchString(repo) || !sha.MatchString(sum) ||
		!regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9][a-zA-Z0-9.-]*)?$`).MatchString(version) ||
		!regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(revision) {
		return receipt{}, fmt.Errorf("expected a pinned repository, full release version and build SHA")
	}
	tag := ""
	if len(args) == 4 {
		tag = args[3]
		if !regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`).MatchString(tag) {
			return receipt{}, fmt.Errorf("invalid destination tag")
		}
	}
	verifyTag := func() error {
		if tag == "" {
			return nil
		}
		got, err := run("oras", "resolve", repo+":"+tag)
		if err != nil {
			return err
		}
		if got != sum {
			return fmt.Errorf("tag %s:%s resolved to %s, expected %s", repo, tag, got, sum)
		}
		return nil
	}
	if err := verifyTag(); err != nil {
		return receipt{}, err
	}
	work, err := os.MkdirTemp("", "signals-oci-")
	if err != nil {
		return receipt{}, err
	}
	defer os.RemoveAll(work)
	dir := work + "/image"
	if _, err := run("oras", "cp", "--to-oci-layout", ref, dir+":verified"); err != nil {
		return receipt{}, err
	}
	images, err := checkLayout(dir, sum, version, revision)
	if err != nil {
		return receipt{}, err
	}
	// crane validates filesystem layers. Only runnable children have those.
	for _, key := range []string{"linux/amd64", "linux/arm64"} {
		if _, err := run("crane", "validate", "--remote", repo+"@"+images[key].Manifest); err != nil {
			return receipt{}, fmt.Errorf("%s: %w", key, err)
		}
	}
	if err := verifyTag(); err != nil {
		return receipt{}, err
	}
	return receipt{"1.1.1", repo, sum, tag, version, revision, images}, nil
}

func claims(paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("no release copy provided")
	}
	const name = `(oci|open[\s-]+container[\s-]+initiative)`
	invalid := regexp.MustCompile(`(?i)\b(` + name + `[\W_]+(image[\W_]+)?certif(ied|ication)|certified[\W_]+(by[\W_]+)?` + name + `)\b`)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if invalid.Match(data) {
			return fmt.Errorf("unsupported image certification claim in %s", path)
		}
	}
	return nil
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "--claims" {
		return claims(args[1:])
	}
	result, err := checkChannel(args, execute)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "oci-guard:", err)
		os.Exit(1)
	}
}
