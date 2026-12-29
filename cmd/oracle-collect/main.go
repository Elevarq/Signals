// Command oracle-collect runs the Oracle structural collector and writes a
// migration-evidence snapshot document to stdout
// (specifications/oracle-structural-collector.md AC-OSC-06). The password is
// read exclusively from SIGNALS_ORACLE_PASSWORD (EMT-R003); no password flag
// exists.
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
	"github.com/elevarq/signals/internal/oracle"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("oracle-collect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "Oracle host")
	port := fs.Int("port", 1521, "Oracle listener port")
	service := fs.String("service", "", "service name")
	user := fs.String("user", "", "login")
	schemas := fs.String("schemas", "", "comma-separated schemas to collect")
	engineVersion := fs.String("engine-version", "", "operator-declared source version (the collected banner also lands in the manifest)")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	pwd := getenv("SIGNALS_ORACLE_PASSWORD")
	if pwd == "" {
		_, _ = fmt.Fprintln(stderr, "oracle-collect: SIGNALS_ORACLE_PASSWORD is required (passwords are never flags)")
		return 1
	}
	cfg := oracle.Config{Host: *host, Port: *port, Service: *service, User: *user, Password: pwd}
	for _, s := range strings.Split(*schemas, ",") {
		if s = strings.TrimSpace(s); s != "" {
			cfg.Schemas = append(cfg.Schemas, s)
		}
	}
	area, meta, err := oracle.Collect(cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	payload, digest, err := area.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	proc, err := oracle.CollectProcedural(cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	procPayload, procDigest, err := proc.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	sec, err := oracle.CollectSecurity(cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	secPayload, secDigest, err := sec.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	env, err := oracle.CollectConfiguration(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	envPayload, envDigest, err := env.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	dp, err := oracle.CollectDataProfile(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	dpPayload, dpDigest, err := dp.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	wl, err := oracle.CollectWorkload(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	wlPayload, wlDigest, err := wl.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	op, err := oracle.CollectOperational(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	opPayload, opDigest, err := op.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	ev := *engineVersion
	if ev == "" {
		ev = meta.ServerVersion
	}
	now := time.Now().UTC().Format(time.RFC3339)
	doc, err := migrationsnapshot.BuildDocument(migrationsnapshot.Manifest{
		CollectorVersion: version, CollectorCommit: commit, CollectedAt: now,
		Engine: "oracle", EngineVersion: ev, SourceCharset: meta.Charset, RunMode: "on-demand",
		ConsistencyPoint: migrationsnapshot.ConsistencyPoint{Mechanism: "none", Reference: "operator-declared", RecordedAt: now},
		Target:           migrationsnapshot.TargetRef{Name: *service, Host: *host, Port: *port},
	}, map[string]migrationsnapshot.AreaDoc{
		"structural-catalog":        {Status: string(area.Status), SchemaVersion: area.SchemaVersion, Digest: digest, ItemCount: area.ItemCount(), Payload: payload},
		"procedural-source":         {Status: string(proc.Status), SchemaVersion: proc.SchemaVersion, Digest: procDigest, ItemCount: proc.ItemCount(), Payload: procPayload},
		"security-ownership":        {Status: string(sec.Status), SchemaVersion: sec.SchemaVersion, Digest: secDigest, ItemCount: sec.ItemCount(), Payload: secPayload},
		"configuration-environment": {Status: string(env.Status), SchemaVersion: env.SchemaVersion, Digest: envDigest, ItemCount: env.ItemCount(), Payload: envPayload},
		"data-profile":              {Status: string(dp.Status), SchemaVersion: dp.SchemaVersion, Digest: dpDigest, ItemCount: dp.ItemCount(), Payload: dpPayload},
		"workload-usage":            {Status: string(wl.Status), SchemaVersion: wl.SchemaVersion, Digest: wlDigest, ItemCount: wl.ItemCount(), Payload: wlPayload},
		"operational-surface":       {Status: string(op.Status), SchemaVersion: op.SchemaVersion, Digest: opDigest, ItemCount: op.ItemCount(), Payload: opPayload},
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "oracle-collect: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, string(doc))
	return 0
}

var version, commit = "dev", "unknown"
