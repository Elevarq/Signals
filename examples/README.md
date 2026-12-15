# Elevarq Signals — Examples

Deployment templates and reference configurations.

## Which one do I want?

| Pattern | File | Use when |
|---|---|---|
| One-command snapshot | [`local-snapshot.sh`](local-snapshot.sh) | You just want a real, inspectable snapshot ZIP from the current code — repeatably. Brings the dev stack up, runs a collection, **waits for it to finish**, exports, and verifies the constraint output. |
| Dev quickstart | [`docker-compose.yml`](docker-compose.yml) | Trying Elevarq Signals on a self-contained local PostgreSQL. Bootstraps PG 16 + monitoring role + sample data. |
| Existing databases | [Standard Compose installation](../deploy/standalone/INSTALL.md) | Monitor existing targets and verify the exported snapshots. |
| Kubernetes | [`helm/`](helm/) | Helm-based deployment on a K8s cluster. |

---

Keep trials on a disposable host. Reserve the `signals-demo` project for
these examples. They use public development credentials and local ports
5432 and 8081. Teardown removes the demo volumes. An older trial may still
share the `examples` project with a real deployment. Protect that project
and its volumes before migrating anything.

## One-command snapshot (repeatable)

The fastest way to get a real snapshot from the current code and eyeball
it — idempotent, so run it as many times as you like:

    examples/local-snapshot.sh                    # -> ./signals-snapshot.zip
    OUT=~/Downloads/snap.zip examples/local-snapshot.sh
    examples/local-snapshot.sh --down             # tear the stack down

It builds + starts the stack, seeds a representative schema (via
[`init.sql`](init.sql): PK/FK/UNIQUE/CHECK constraints + an intentionally
unindexed FK), forces a collection, **waits for it to complete** (polling,
not a blind sleep — an early export would be empty), exports the ZIP, and
prints the `pg_constraints_v1` output so you can confirm `contype` is a
single-char string (`"f"`/`"p"`/`"u"`/`"c"`), not a byte integer. Then
inspect it with [`snapshot-inspection/`](snapshot-inspection/README.md).

---

## Dev quickstart

Self-contained. PG password is in the compose file, database lives in a
volume. Good for "does it work on my machine" validation.

    docker compose -p signals-demo -f examples/docker-compose.yml up -d

    # Trigger a collection:
    curl -X POST http://localhost:8081/collect/now \
      -H "Authorization: Bearer dev-local-only-replace-in-prod-32chars"

    # Export:
    curl -o snapshot.zip http://localhost:8081/export \
      -H "Authorization: Bearer dev-local-only-replace-in-prod-32chars"

Teardown and wipe:

    docker compose -p signals-demo -f examples/docker-compose.yml down -v

---

## Existing databases

Use the [standalone guide](../deploy/standalone/INSTALL.md) with the matching
release bundle. The standard deployment reads one password file for each
database and provisions volumes through a one-time Compose job.

Already using a raw `signals.yaml` configuration? See the
[advanced Compose notes](../docs/install/docker-compose.md#existing-advanced-deployments)
before changing any mount, credential or image.

---

## Credential sources

`signals.yaml` supports three password sources per target. Pick whichever
matches your deployment:

| Source | YAML field | Good for |
|---|---|---|
| File | `password_file: /path/to/file` | Docker secrets, Kubernetes secret mounts, bind-mounted files. Trailing newline is stripped. |
| Env var | `password_env: VAR_NAME` | Dev/test, CI, managed-secret injection that only exposes env. |
| pgpass | `pgpass_file: /path/to/.pgpass` | Multi-target deployments that share a standard `.pgpass`. Supports `*` wildcards. |

All three are re-read on every new PostgreSQL connection. Credential
rotation therefore does not require a restart.

## Safety defaults

- Collection runs in a read-only transaction
  (`default_transaction_read_only=on`).
- The monitoring role must be a member of `pg_monitor` unless
  `SIGNALS_ALLOW_UNSAFE_ROLE=true` is explicitly set (dev only).
- Superuser roles are blocked by default.
- SQL queries pass a static linter that rejects any non-SELECT statement,
  embedded semicolons, and a denylist of side-effect functions
  (`pg_sleep`, `pg_terminate_backend`, `dblink`, etc.).
- Passwords never appear in error messages — a redaction layer ensures
  credential-handling failures log as "credential resolution failed
  (details redacted)".

See [`local-safe-role/`](local-safe-role/) for the recommended
monitoring-role setup on your own PostgreSQL.

## Environment-variable reference

For single-target deployments without a YAML file, see
[`docker/README.md`](docker/README.md).

## Kubernetes

See [`helm/`](helm/) for the Helm chart and sample values, including
how to point `password_file` at a Kubernetes Secret mount.
