//go:build ase_freetds

// Command ase-collect runs the Sybase ASE structural collector and writes a
// migration-evidence snapshot document to stdout
// (specifications/migration-evidence-emitter.md). The password is read
// exclusively from SIGNALS_ASE_PASSWORD (EMT-R003); no password flag exists.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/elevarq/signals/internal/migrationsnapshot"
	"github.com/elevarq/signals/internal/sybase"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ase-collect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "ASE host")
	port := fs.Int("port", 5000, "ASE port")
	user := fs.String("user", "", "login")
	databases := fs.String("databases", "", "comma-separated databases to collect")
	engineVersion := fs.String("engine-version", "", "source ASE version string (operator-declared, e.g. \"16.0 SP02 PL02\")")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	pwd := getenv("SIGNALS_ASE_PASSWORD")
	if pwd == "" {
		_, _ = fmt.Fprintln(stderr, "ase-collect: SIGNALS_ASE_PASSWORD is required (passwords are never flags)")
		return 1
	}
	cfg := sybase.Config{Host: *host, Port: *port, User: *user, Password: pwd}
	for _, d := range strings.Split(*databases, ",") {
		if d = strings.TrimSpace(d); d != "" {
			cfg.Databases = append(cfg.Databases, d)
		}
	}
	charset, err := sybase.ServerCharsetForConfig(cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	area, err := sybase.Collect(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	payload, digest, err := area.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	proc, err := sybase.CollectProcedural(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	procPayload, procDigest, err := proc.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	sec, err := sybase.CollectSecurity(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	secPayload, secDigest, err := sec.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	wl, err := sybase.CollectWorkload(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	wlPayload, wlDigest, err := wl.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	dp, err := sybase.CollectDataProfile(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	dpPayload, dpDigest, err := dp.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	op, err := sybase.CollectOperational(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	opPayload, opDigest, err := op.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	env, err := sybase.CollectConfiguration(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	envPayload, envDigest, err := env.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	now := time.Now().UTC().Format(time.RFC3339)
	doc, err := migrationsnapshot.BuildDocument(migrationsnapshot.Manifest{
		CollectorVersion: version, CollectorCommit: commit, CollectedAt: now,
		Engine: "sybase-ase", EngineVersion: *engineVersion, SourceCharset: charset, RunMode: "on-demand",
		ConsistencyPoint: migrationsnapshot.ConsistencyPoint{Mechanism: "none", Reference: "operator-declared", RecordedAt: now},
		Target:           migrationsnapshot.TargetRef{Name: *host, Host: *host, Port: *port},
	}, map[string]migrationsnapshot.AreaDoc{
		"structural-catalog":        {Status: string(area.Status), SchemaVersion: area.SchemaVersion, Digest: digest, ItemCount: area.ItemCount(), Payload: payload},
		"procedural-source":         {Status: string(proc.Status), SchemaVersion: proc.SchemaVersion, Digest: procDigest, ItemCount: proc.ItemCount(), Payload: procPayload},
		"security-ownership":        {Status: string(sec.Status), SchemaVersion: sec.SchemaVersion, Digest: secDigest, ItemCount: sec.ItemCount(), Payload: secPayload},
		"configuration-environment": {Status: string(env.Status), SchemaVersion: env.SchemaVersion, Digest: envDigest, ItemCount: env.ItemCount(), Payload: envPayload},
		"workload-usage":            {Status: string(wl.Status), SchemaVersion: wl.SchemaVersion, Digest: wlDigest, ItemCount: wl.ItemCount(), Payload: wlPayload},
		"data-profile":              {Status: string(dp.Status), SchemaVersion: dp.SchemaVersion, Digest: dpDigest, ItemCount: dp.ItemCount(), Payload: dpPayload},
		"operational-surface":       {Status: string(op.Status), SchemaVersion: op.SchemaVersion, Digest: opDigest, ItemCount: op.ItemCount(), Payload: opPayload},
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ase-collect: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, string(doc))
	return 0
}

var version, commit = "dev", "unknown"
