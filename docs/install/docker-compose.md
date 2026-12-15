# Install Elevarq Signals with Docker Compose

This is the canonical Docker installation for Elevarq Signals. It needs **only
Docker** — no source checkout, no compiler, no manual image changes, no root or
privileged containers, and no undocumented environment variables.

Signals runs as a non-root user (default uid 10001 — the identity is customer-selectable, never required) and connects to your existing
databases with least-privilege, read-only credentials.

## Prerequisites

- Docker Engine with the Compose plugin (`docker compose version`).
- Network reachability from the Signals host to each database.
- A monitoring role on each database (see the per-engine grant docs). Signals
  never needs a superuser.

## 1. Get the compose file and prepare secrets

```sh
mkdir -p signals/secrets && cd signals
curl -fsSLO https://raw.githubusercontent.com/Elevarq/Signals/v2.0.0-beta.4/examples/docker-compose.prod.yml

# Monitoring-role password (delivered as a Docker secret, never in env/logs):
printf '%s' 'YOUR_MONITOR_PASSWORD' > secrets/pg_password
# API token for signalsctl / curl:
openssl rand -hex 32 > secrets/api_token
chmod 600 secrets/pg_password secrets/api_token
```

## 2. Write the target config

Create `signals.prod.yaml` with one block per database — ONE Signals instance
collects from all of them. Copy the validated JKL example
([`examples/signals.jkl.yaml`](../../examples/signals.jkl.yaml) — two
PostgreSQL databases + one MySQL database in a single instance):

```yaml
targets:
  - name: pg-primary
    engine: postgresql
    host: pg1.internal
    port: 5432
    dbname: appdb
    user: signals_ro                    # schema field is `user`, not `username`
    sslmode: verify-full                 # all engines use `sslmode`
    sslrootcert_file: /etc/signals/ca.crt  # and `sslrootcert_file`
    password_file: /run/secrets/pg_primary_password
  - name: pg-reporting
    engine: postgresql
    host: pg2.internal
    port: 5432
    dbname: reporting
    user: signals_ro
    sslmode: verify-full
    sslrootcert_file: /etc/signals/ca.crt
    password_file: /run/secrets/pg_reporting_password
  - name: mysql-orders
    engine: mysql                        # heterogeneous: MySQL alongside PostgreSQL
    host: mysql1.internal
    port: 3306
    dbname: orders
    user: signals_ro
    sslmode: verify-full                 # MySQL uses sslmode/sslrootcert_file too,
    sslrootcert_file: /etc/signals/ca.crt  # NOT tls / tls_root_ca_file
    password_file: /run/secrets/mysql_orders_password
```

> Field names are strict: Signals rejects an unknown/misspelled key (e.g.
> `username`, `tls`, `tls_root_ca_file`) at startup with an error naming it —
> it will not silently start with a misconfigured target. The authoritative
> schema is [appendix-b-configuration-schema.md](../../features/signals/appendix-b-configuration-schema.md).

Mount it (and any CA bundle) in the compose `volumes:` section — the template
already references `./signals.prod.yaml` and an optional `./secrets/ca.crt`.

## 3. Start

```sh
docker compose -f docker-compose.prod.yml up -d
```

The container listens on `0.0.0.0:8081` **inside** the container (the image
default) and the compose publishes it to the host **loopback only**
(`127.0.0.1:8081`). The admin API is token-authenticated and is not exposed to
the network by default.

## 4. Verify connectivity (from the host AND from signalsctl)

```sh
TOKEN=$(cat secrets/api_token)

# Liveness/readiness (unauthenticated):
curl -fsS http://127.0.0.1:8081/livez  && echo " live"
curl -fsS http://127.0.0.1:8081/readyz && echo " ready"

# signalsctl against the running daemon:
docker compose -f docker-compose.prod.yml exec signals \
  signalsctl --api-addr http://127.0.0.1:8081 --api-token "$TOKEN" status
```

> **Reaching Signals from another authorized machine.** Keep the loopback
> publish and tunnel: `ssh -L 8081:127.0.0.1:8081 signals-host`, then point
> `signalsctl --api-addr http://127.0.0.1:8081` at the tunnel. Only publish on a
> routable interface (e.g. `"10.0.0.5:8081:8081"` in `ports:`) if that network
> is trusted; the API token is still required.

## 5. Shared-storage export (the snapshot handoff)

Signals writes one snapshot ZIP per database per cycle to its export
destination, which a consuming service (e.g. the Analyzer) reads. Point it at a
directory and mount that directory into the container:

```yaml
    environment:
      SIGNALS_EXPORT_DEST: /exports
    volumes:
      - /srv/signals/exports:/exports
```

Requirements and behaviour:

- **Access rides on one shared group** (default GID 2000, the image's
  `elevarq-share`): provision the export directory setgid group-writable
  (`chgrp <share-gid> /srv/signals/exports && chmod 2770 /srv/signals/exports`)
  and run both Signals and the consumer with that group (compose `group_add:`;
  the image's default user already carries it). Signals writes each handoff
  ZIP **group-read 0640 regardless of the process umask**, with the group
  inherited from the setgid directory, so a consumer under a **different UID**
  reads it via its group membership — never via world-read. If Signals has to
  self-provision a missing export directory it creates it setgid `2770` (no
  world access). The ZIP carries no secrets; its authenticity is the signed
  manifest.
- An **existing, operator-managed** export directory keeps its own mode —
  Signals does not widen it. It must be writable by the Signals runtime
  identity; Signals probes writability at startup and **fails loud** with the
  remedy if it is not.
- **Configurable runtime identity.** The default uid/gid is 10001. To match an
  existing directory owner or a shared group, run the container under that
  identity — e.g. compose `user: "1500:1500"` (Docker) or `securityContext`
  `runAsUser`/`fsGroup` (Kubernetes). Signals does not require a fixed uid.
- Works with Docker named volumes, local bind mounts, and shared
  (NFS / SMB-CIFS) mounts. For NFS/SMB, ensure the export mount is writable by
  the Signals runtime uid/gid (NFS: matching uid or `all_squash`/`anonuid` +
  `anongid=<share-gid>`; SMB: `uid=`/`gid=<share-gid>`/`file_mode=0640`,
  `dir_mode=0770` mount options) and that the consumer can read under its own
  identity via the shared group.

## 6. Diagnose installation problems

Signals surfaces actionable, secret-free errors for the common failure modes.

```sh
# Connectivity, auth, database reachability, credentials, grants, and the store:
docker compose -f docker-compose.prod.yml exec signals \
  signalsctl --api-token "$TOKEN" doctor
```

`doctor` reports: config validity (C1), store writability (C2), and — per
target, over the SAME credential path collection uses — database reachability
(C3), read-only role safety (C4), collector prerequisites / insufficient
privileges (C5), and snapshot freshness (C6). Diagnostic output never prints
passwords or tokens.

The **export destination** is validated separately at daemon startup: when a
local `SIGNALS_EXPORT_DEST` is configured, Signals probes it under its actual
runtime identity — create/traverse and a write probe — and **fails loud at boot
with the remedy** (naming the runtime uid and the chown/fsGroup fix) rather than
silently at the first delivery. Check the container logs on startup:

```sh
docker compose -f docker-compose.prod.yml logs signals | grep -i export
```

If the daemon starts but is unreachable from the host, the cause is almost
always a listener bound to loopback inside the container. This image defaults to
`SIGNALS_LISTEN_ADDR=0.0.0.0:8081`; do not override it back to `127.0.0.1`
inside a container.

## Upgrades and restarts

Configuration and all collection state live in the `signals-data` volume and
persist across restarts and image upgrades. Pull a new pinned tag and
`docker compose up -d`; the schema migrates in place with no data loss. See
[upgrading.md](../upgrading.md).
