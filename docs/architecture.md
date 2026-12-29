# Architecture

Elevarq Signals is a single, self-contained daemon that a customer runs **inside
their own environment**. It connects to one or more PostgreSQL instances with a
read-only role, runs a fixed catalog of diagnostic queries on a schedule, stores
the results in a local database, and packages them as portable ZIP snapshots.

The defining property is the **trust boundary**: everything runs in the
customer's account/cluster, the only outbound connections are to the customer's
own PostgreSQL targets, and **no data ever leaves that boundary** — no telemetry,
no analytics, no phone-home, no cloud uplink.

## Component & data-flow diagram

```mermaid
flowchart TB
    subgraph customer["Customer account / cluster — trust boundary (no egress to Elevarq)"]
        operator(["Operator / CI"])

        subgraph daemon["signals daemon (single container, non-root)"]
            api["HTTP API :8081<br/>bearer-token auth<br/>(/livez,/readyz,/health open)"]
            sched["Scheduler<br/>(per-target cadence)"]
            collector["Collector loop"]
            safety{{"Read-only safety layers<br/>1 SQL lint · 2 role check<br/>3 READ ONLY txn · 4 timeouts"}}
            catalog[["Query catalog<br/>(fixed, in-binary)"]]
            store[("Local SQLite store<br/>modernc, pure-Go<br/>diagnostic data only")]
            exporter["Exporter"]
        end

        cli(["signalsctl"])
        pg1[("Customer PostgreSQL<br/>read-only role, TLS verify-full")]
        snap["ZIP snapshot<br/>(local file / GET /export)"]
    end

    operator -->|"bearer token"| api
    cli -->|"bearer token"| api
    api --> collector
    sched --> collector
    collector --> catalog
    collector --> safety
    safety -->|"SELECT only, in READ ONLY txn"| pg1
    collector -->|"structured rows"| store
    store --> exporter
    exporter --> snap
    api -->|"GET /export"| exporter
```

## Components

| Component | Responsibility |
|---|---|
| **HTTP API** (`internal/api`) | Local control plane on `:8081`. Bearer-token-authenticated for every endpoint (`/status`, `/collect/*`, `/reload`, `/export`, `/metrics`); the unauthenticated probes `GET /livez` (process liveness), `GET /readyz` (service readiness: store operational + initialization complete + collector subsystem ready — independent of targets/collection, #922), and the back-compat `GET /health` are open. Token compared in constant time. |
| **Scheduler + Collector loop** (`internal/collector`) | Drives per-target collection at the configured cadence, resolves the connection credential just-in-time, opens the read-only connection, runs the catalog, and writes results. A per-target circuit breaker isolates a failing target without affecting others. |
| **Query catalog** (`internal/pgqueries`) | The fixed, in-binary set of read-only diagnostic queries (the only SQL the daemon ever runs). Auditable from source. |
| **Read-only safety layers** (`internal/safety`, `internal/collector`) | Four independent layers — static SQL linting at startup, per-target role-attribute validation (blocks superuser / replication / bypassrls), a session `READ ONLY` transaction, and transaction-scoped statement/lock/idle timeouts. Detailed in [runtime-safety-model.md](runtime-safety-model.md). |
| **Local store** (`internal/db`) | An embedded SQLite database (`modernc.org/sqlite`, pure-Go, `CGO_ENABLED=0`) holding collected diagnostic rows and snapshot state. Holds **diagnostic data only** — credentials are never persisted. |
| **Exporter** (`internal/export`) | Packages collected data into portable ZIP snapshots (structured JSON/NDJSON) for download via `GET /export` or local file. Each ZIP carries a `manifest.json` with a `sha256` per file so a consumer can verify integrity (#455). |
| **signalsctl** (`cmd/signalsctl`) | Operator CLI — a thin client over the same authenticated HTTP API (status, collect, export, doctor, connect). |

## Collection cycle

1. The scheduler selects a due target.
2. The collector resolves the credential at connect time — from a mounted file / env var, a cloud-IAM token (AWS RDS IAM, Azure Entra, GCP Cloud SQL IAM), or a cloud secret store reference. **Nothing is stored in config or persisted.** See [database-connections.md](database-connections.md).
3. It opens a TLS connection (`verify-full` in production) and validates the role is safe (no superuser / replication / bypassrls).
4. It runs the catalog inside a single `READ ONLY` transaction with defensive timeouts.
5. Structured results are written to the local store; a per-cycle audit event is emitted (metadata only — never credentials or row payloads with secrets).
6. On demand, the exporter assembles the latest results into a ZIP snapshot.

## Trust boundary, data handling & egress

- **Runs entirely in the customer's account/cluster.** Elevarq operates nothing on the customer's behalf and receives no customer data — so there is no Elevarq-side data-processing surface.
- **Outbound connections:** only to the customer's configured PostgreSQL targets. No other network egress.
- **No telemetry / no phone-home / no auto-update.** The Prometheus `/metrics` endpoint is off by default and, when enabled, is local-only.
- **Credentials:** read at connect time, used for a single connection, never cached, never written to the store, logs, metrics, audit events, or exports.
- **Data at rest:** the local store holds diagnostic data only and is plaintext at the application layer; at-rest encryption is provided by the customer's encrypted volume (encrypted EBS / PVC `storageClass` / host FDE). See [runtime-safety-model.md](runtime-safety-model.md).

## Deployment topology

A single non-root container (digest-pinned, multi-arch amd64/arm64, read-only root filesystem, all capabilities dropped). Deployed via the Helm chart (`oci://ghcr.io/elevarq/charts/signals`) with a liveness probe on `/livez` and a readiness probe on `/readyz`, resource limits, an optional NetworkPolicy (deny-all except DNS + the Postgres targets), and a dedicated ServiceAccount with no Kubernetes API access. The connection password and API token are injected from Kubernetes Secrets; collector configuration is mounted read-only from a ConfigMap. See [install/kubernetes-production.md](install/kubernetes-production.md) and [container.md](container.md).

## Collection modes & evidence storage (current + Signals 2.1)

Signals has two collection modes. Everything in the left column below is
**shipped behavior**; the right column is the **proposed Signals 2.1**
documentation mode per the DRAFT decision record
[`specifications/documentation-evidence-storage.md`](../specifications/documentation-evidence-storage.md)
— nothing there changes 2.0 behavior, formats, or Analyzer consumption.

| | Observation (shipped, 1.x/2.0) | Documentation/migration (2.1 proposal) |
|---|---|---|
| Trigger | Scheduler (per-target cadence) | Explicit, authorized, on-demand only |
| Collected | Operational metrics, configuration, catalog observations | Structures, DDL, procedural source, dependencies, permissions |
| Interim store | Local SQLite (`/data/signals.db`) | None required — single-document collection |
| Document | `signals-snapshot.v1` (operational) | `signals-snapshot.v1`, `kind: migration-evidence`, versioned `areas` (**shipped**: `ase-collect`/`oracle-collect`/`pg-collect` emit this to stdout today) |
| Package | Signed ZIP (7 members, `manifest.json` + Ed25519 `.sig`) | Signed ZIP (document + same manifest/signing path) — **2.1 addition** |
| Destination | `export_dest` (dir / NFS / SMB / `s3://`) | `<export_dest>/migration-evidence/` namespace, separately permissioned — **2.1 addition** |
| Retention | `export_max_files` / `export_retention_days` / S3 lifecycle | Exempt from observation pruning; Signals copy is a transfer artifact |
| Consumer | Analyzer (polls, verifies manifest+signature) | Migrator (imports, verifies digests+signature, retains its own immutable copy in its registry + hash-chained audit — shipped on the Migrator side) |
| Consumer boundary | Analyzer accepts operational kind only | Analyzer **rejects** `kind: migration-evidence` before parsing (shipped) |

```mermaid
flowchart LR
    subgraph customer["Customer environment (trust boundary)"]
        subgraph signals["Signals"]
            sched["Scheduler"] --> obs["Observation collection<br/>(shipped)"]
            obs --> store[("SQLite store")]
            store --> exp["Exporter: signed ZIP"]
            op(["Operator / Migrator request<br/>(explicitly authorized)"]) -.-> docm["Documentation collection<br/>kind: migration-evidence<br/>(collectors shipped; packaging = 2.1)"]
            docm -.-> pack["Signed ZIP package<br/>(2.1 proposal)"]
        end
        exp --> dest["export_dest<br/>dir / NFS / SMB / S3"]
        pack -.-> mdest["export_dest/migration-evidence/<br/>separately permissioned (2.1)"]
        dest --> analyzer["Analyzer<br/>(rejects migration-evidence kind)"]
        mdest -.-> migrator["Migrator<br/>imports + verifies + retains<br/>immutable copy (registry + audit chain)"]
    end
    style docm stroke-dasharray: 5 5
    style pack stroke-dasharray: 5 5
    style mdest stroke-dasharray: 5 5
```

Solid arrows = current behavior; dashed = proposed 2.1. Ownership rule:
the Migrator-imported copy is authoritative for a project — removing
Signals never strands a migration, long-running projects keep their
original baselines by digest, and separate projects hold independent
copies. Details, alternatives considered, lifecycle, security boundaries
and open decisions: the decision record above.
