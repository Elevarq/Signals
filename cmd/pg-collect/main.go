// Command pg-collect runs the PostgreSQL migration-evidence collector and
// writes a snapshot document to stdout
// (specifications/postgres-structural-collector.md AC-PGC-05). The password
// is read exclusively from SIGNALS_PG_PASSWORD; no password flag exists.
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
	"github.com/elevarq/signals/internal/postgres"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pg-collect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", "", "PostgreSQL host")
	port := fs.Int("port", 5432, "PostgreSQL port")
	dbname := fs.String("dbname", "", "database name")
	user := fs.String("user", "", "login")
	schemas := fs.String("schemas", "", "comma-separated schemas to collect")
	engineVersion := fs.String("engine-version", "", "operator-declared source version (the collected server_version also lands in the manifest)")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	pwd := getenv("SIGNALS_PG_PASSWORD")
	if pwd == "" {
		_, _ = fmt.Fprintln(stderr, "pg-collect: SIGNALS_PG_PASSWORD is required (passwords are never flags)")
		return 1
	}
	cfg := postgres.Config{Host: *host, Port: *port, DBName: *dbname, User: *user, Password: pwd}
	for _, s := range strings.Split(*schemas, ",") {
		if s = strings.TrimSpace(s); s != "" {
			cfg.Schemas = append(cfg.Schemas, s)
		}
	}
	st, pr, meta, err := postgres.Collect(cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	stPayload, stDigest, err := st.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	prPayload, prDigest, err := pr.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	sec, err := postgres.CollectSecurity(cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	secPayload, secDigest, err := sec.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	coll, err := postgres.CollectCollation(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	collPayload, collDigest, err := coll.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	ext, err := postgres.CollectExtensions(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	extPayload, extDigest, err := ext.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	cs, err := postgres.CollectConfigSurface(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	csPayload, csDigest, err := cs.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	bl, err := postgres.CollectUpgradeBlockers(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	blPayload, blDigest, err := bl.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	rp, err := postgres.CollectReplication(context.Background(), cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	rpPayload, rpDigest, err := rp.MarshalDeterministic()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	ev := *engineVersion
	if ev == "" {
		ev = meta.ServerVersion
	}
	now := time.Now().UTC().Format(time.RFC3339)
	doc, err := migrationsnapshot.BuildDocument(migrationsnapshot.Manifest{
		CollectorVersion: version, CollectorCommit: commit, CollectedAt: now,
		Engine: "postgresql", EngineVersion: ev, SourceCharset: meta.Encoding, RunMode: "on-demand",
		ConsistencyPoint: migrationsnapshot.ConsistencyPoint{Mechanism: "none", Reference: "operator-declared", RecordedAt: now},
		Target:           migrationsnapshot.TargetRef{Name: *dbname, Host: *host, Port: *port, DBName: *dbname},
	}, map[string]migrationsnapshot.AreaDoc{
		"structural-catalog":  {Status: string(st.Status), SchemaVersion: st.SchemaVersion, Digest: stDigest, ItemCount: st.ItemCount(), Payload: stPayload},
		"procedural-source":   {Status: string(pr.Status), SchemaVersion: pr.SchemaVersion, Digest: prDigest, ItemCount: pr.ItemCount(), Payload: prPayload},
		"security-ownership":  {Status: string(sec.Status), SchemaVersion: sec.SchemaVersion, Digest: secDigest, ItemCount: sec.ItemCount(), Payload: secPayload},
		"collation-locale":    {Status: string(coll.Status), SchemaVersion: coll.SchemaVersion, Digest: collDigest, ItemCount: coll.ItemCount(), Payload: collPayload},
		"extension-inventory": {Status: string(ext.Status), SchemaVersion: ext.SchemaVersion, Digest: extDigest, ItemCount: ext.ItemCount(), Payload: extPayload},
		"config-surface":      {Status: string(cs.Status), SchemaVersion: cs.SchemaVersion, Digest: csDigest, ItemCount: cs.ItemCount(), Payload: csPayload},
		"upgrade-blockers":    {Status: string(bl.Status), SchemaVersion: bl.SchemaVersion, Digest: blDigest, ItemCount: bl.ItemCount(), Payload: blPayload},
		"replication-posture": {Status: string(rp.Status), SchemaVersion: rp.SchemaVersion, Digest: rpDigest, ItemCount: rp.ItemCount(), Payload: rpPayload},
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pg-collect: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, string(doc))
	return 0
}

var version, commit = "dev", "unknown"
