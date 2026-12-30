# Signals configuration reference — `config.yaml`

This is the authoritative configuration reference for Signals 2.0. One file —
`config.yaml` — is the entire customer configuration surface: what to monitor,
how to reach it, and where exports go. You never need to understand or edit
Signals' internal configuration.

This reference only configures. Installation steps live in [INSTALL.md](INSTALL.md);
creating the monitoring account on each database and verifying its login lives
in [DATABASES.md](DATABASES.md); after editing, validate with `signalsctl doctor`
(see [Validating your configuration](#validating-your-configuration)).

## Where the file lives

Signals looks for `/etc/signals/config.yaml`, then `./config.yaml` (an explicit
`--config <path>` overrides discovery). Keeping a `config.yaml` and a
`signals.yaml` in the same directory is rejected as ambiguous — keep exactly
one configuration file. The standard installation (INSTALL.md) places the file
at `/etc/signals/config.yaml`; the shipped starter file uses the legacy
`name:` spelling for what this reference calls `label:` — both remain valid,
they are the same setting.

## The complete shape

```yaml
# Replace the example hostnames and database names. Keep passwords out of YAML.
defaults:
  collection_interval: 1h
  # ca_file: /etc/signals/ca/db-ca.pem
export_directory: /srv/signals/exchange
export_max_files: 168  # Keep the newest ZIPs per target. Set 0 to keep all.
databases:
  - label: pg-primary
    engine: postgresql
    host: pg1.example.com
    port: 5432
    database: appdb
    username: signals_ro

  - label: pg-reporting
    engine: postgresql
    host: pg2.example.com
    database: reporting
    username: signals_ro

  - label: mysql-orders
    engine: mysql
    host: mysql.example.com
    username: signals_ro
```

Unset optional fields take the documented defaults (`port` falls back to the
engine default, TLS defaults to full verification). Credentials are provisioned
at install time and referenced by name — a password never appears in this file.

## Field reference

### Top level

<!-- ccr:fields:top:start -->
| Field | Required | Default | Meaning |
|---|---|---|---|
| `defaults` | no | — | Shared settings applied to every database entry (see below). |
| `export_directory` | yes | — | Directory where signed snapshot ZIPs are written, one set per target. A local directory or a host-mounted shared-storage path (NFS/SMB — the mount itself is set up during installation, see INSTALL.md). Must be a separate directory such as `/srv/signals/exchange`; paths overlapping Signals' private storage, credentials or configuration are rejected. |
| `export_max_files` | no | `0` | Keep only the newest N export ZIPs per target; `0` keeps all. Must be a nonnegative integer. |
| `databases` | yes | — | The list of databases to monitor; at least one entry. |
<!-- ccr:fields:top:end -->

### `defaults`

<!-- ccr:fields:defaults:start -->
| Field | Required | Default | Meaning |
|---|---|---|---|
| `ca_file` | no | system trust store | Path to a PEM CA bundle used to verify every database's TLS certificate. Set it when your databases use a private CA. A per-database `ca_file` overrides it. |
| `collection_interval` | no | `1h` | How often Signals collects from each database. A duration such as `30m`, `1h`, `4h`. |
<!-- ccr:fields:defaults:end -->

### `databases[]` entries

The first seven fields are the common configuration every entry uses. The
fields from `auth_method` down are advanced authentication — only needed when
the standard installer-provisioned credential does not fit (see
[Credentials and authentication](#credentials-and-authentication)).

<!-- ccr:fields:databases:start -->
| Field | Required | Default | Meaning |
|---|---|---|---|
| `label` | yes | — | This target's name: shown in reports, used as the export subdirectory and the default credential reference. Letters, digits, `._-`; never `.` alone or containing `..`; unique across all entries. |
| `name` | legacy | — | Legacy alias for `label` — same setting, kept for existing packages. Set exactly one of the two. |
| `engine` | yes | — | One of `postgresql`, `mysql`, `mariadb`, `singlestore`, `clickhouse`. |
| `host` | yes | — | Hostname or IP of the database server. With TLS on (the default), it must match the server certificate. |
| `port` | no | engine default | TCP port as a decimal integer (1–65535); omit (or `0`) for the engine default — see [Engines](#engines). |
| `database` | PostgreSQL: yes | — | The database to connect to. Required for PostgreSQL; the other engines are monitored server-wide, so omit it there. Not the display name — that is `label`. |
| `username` | yes | — | The read-only monitoring login created per [DATABASES.md](DATABASES.md). |
| `credential` | no | the `label` | Name of the installer-provisioned credential for this target. Only a reference — never the secret itself. Set it when several targets share one credential. |
| `ca_file` | no | `defaults.ca_file` | Per-target PEM CA bundle, overriding the global one. Contradicts `tls: false` on the same entry (rejected). |
| `tls` | no | `true` | `true` (default): TLS with full certificate and hostname verification. An explicit `false` opts this target out of TLS entirely — the connection is unencrypted and Signals logs a security warning. Nothing in between is expressible. |
| `auth_method` | no | `password` | Advanced: `aws_rds_iam`, `azure_entra`, `gcp_cloudsql_iam` (cloud IAM token auth, PostgreSQL targets), `secret_store` (fetch the credential from a cloud secret manager), or `mtls` (client-certificate auth). |
| `password_env` | no | — | Advanced: name of an environment variable holding the credential — the variable's name, never its value. |
| `secret_ref` | with `secret_store` | — | Advanced: the secret's reference — an AWS Secrets Manager or Parameter Store ARN, an Azure Key Vault secret URI, or a GCP Secret Manager resource name. The backend is inferred from the form. |
| `secret_json_key` | no | — | Advanced: when the fetched secret is a JSON object, the key holding the credential; omit when the secret is the raw value. |
| `max_cache_ttl` | no | — | Advanced: how long a fetched secret may be cached, e.g. `15m`. |
| `region` | no | from environment | Advanced, `aws_rds_iam`: AWS region for token minting when not resolvable from the environment. |
| `azure_client_id` | no | from environment | Advanced, `azure_entra`: managed-identity client ID (a public GUID, not a secret). |
| `gcp_impersonate_service_account` | no | ambient identity | Advanced, `gcp_cloudsql_iam`: service-account email to impersonate. |
| `sslcert` | with `mtls` | — | Advanced: path to the PEM client certificate presented to the database. |
| `sslkey` | with `mtls` | — | Advanced: path to the PEM client key. Never logged or exported. |
<!-- ccr:fields:databases:end -->

## Validation is fail-loud

Signals rejects a configuration it does not fully understand, naming the
problem — it never silently ignores a setting:

- A misspelled or unsupported field: `config.yaml line 7: unknown field "exprt_directory"`.
- A missing required field: `config.yaml: database "pg-primary" is missing the required field 'username'`.
- A non-integer port or non-boolean `tls`: the error names the entry and line.
- `label` and `name` both set, or two entries with the same label: rejected
  with the duplicate named.
- `tls: false` together with a per-target `ca_file`: contradictory, rejected.
- An `export_directory` overlapping private storage: rejected with a
  suggestion (`choose a separate directory such as /srv/signals/exchange`).

Fix the named field and re-run `signalsctl doctor` until it reports green.

## Engines

Common configuration (everything above except `database`) is identical across
engines. Engine-specific details:

| Engine | Default port | `database` field | Notes |
|---|---|---|---|
| `postgresql` | 5432 | required | TimescaleDB is detected automatically on PostgreSQL targets. |
| `mysql` | 3306 | omit (server-wide) | |
| `mariadb` | 3306 | omit (server-wide) | |
| `singlestore` | 3306 | omit (server-wide) | |
| `clickhouse` | 9000 | omit (server-wide) | Native protocol port. |

Minimal entry per engine:

```yaml
export_directory: /srv/signals/exchange
databases:
  - label: pg-main
    engine: postgresql
    host: pg.example.com
    database: appdb
    username: signals_ro
```

```yaml
export_directory: /srv/signals/exchange
databases:
  - label: mysql-main
    engine: mysql
    host: mysql.example.com
    username: signals_ro
```

```yaml
export_directory: /srv/signals/exchange
databases:
  - label: mariadb-main
    engine: mariadb
    host: mariadb.example.com
    username: signals_ro
```

```yaml
export_directory: /srv/signals/exchange
databases:
  - label: s2-main
    engine: singlestore
    host: singlestore.example.com
    username: signals_ro
```

```yaml
export_directory: /srv/signals/exchange
databases:
  - label: ch-main
    engine: clickhouse
    host: clickhouse.example.com
    username: signals_ro
```

## TLS

Every connection uses TLS with full certificate and hostname verification by
default — there is no weaker TLS mode to configure. The CA is resolved in
order: the entry's `ca_file`, else `defaults.ca_file`, else the host system
trust store (public CAs work with no configuration).

An explicit `tls: false` opts a single target out of TLS entirely. The
connection is then unencrypted; Signals permits it (some networks terminate
TLS elsewhere) but logs a security warning at every start. It cannot be
combined with a per-target `ca_file`.

```yaml
defaults:
  ca_file: /etc/signals/ca/corp-ca.pem   # private CA for most targets
export_directory: /srv/signals/exchange
databases:
  - label: pg-internal
    engine: postgresql
    host: pg-internal.corp.example.com
    database: appdb
    username: signals_ro

  - label: pg-public-cert
    engine: postgresql
    host: pg-managed.provider.example.com
    database: appdb
    username: signals_ro
    ca_file: /etc/signals/ca/provider-ca.pem   # overrides the corp CA

  - label: legacy-plaintext
    engine: mariadb
    host: legacy.corp.example.com
    username: signals_ro
    tls: false   # explicit opt-out; unencrypted; logged as a warning
```

## Credentials and authentication

The standard path needs no configuration: during installation (INSTALL.md)
you provision one credential per target, named after its `label`, and Signals
reads it from its private credential store at connection time. The YAML holds
only names and references — never a secret (that is a structural guarantee:
there is no field that could hold one).

When the standard path does not fit, each entry can select an advanced method:

```yaml
export_directory: /srv/signals/exchange
databases:
  - label: pg-rds
    engine: postgresql
    host: mydb.abc123.eu-west-1.rds.amazonaws.com
    database: appdb
    username: signals_ro
    auth_method: aws_rds_iam        # IAM token auth; no stored credential at all
    region: eu-west-1

  - label: mysql-vault
    engine: mysql
    host: mysql.example.com
    username: signals_ro
    auth_method: secret_store       # fetched from the secret manager
    secret_ref: arn:aws:secretsmanager:eu-west-1:111122223333:secret:signals-mysql-EXAMPLE
    secret_json_key: monitoring_pw  # key inside the secret's JSON object
    max_cache_ttl: 15m

  - label: ch-env
    engine: clickhouse
    host: clickhouse.example.com
    username: signals_ro
    password_env: SIGNALS_CH_CREDENTIAL   # the variable's NAME, set at deploy time
```

Cloud IAM methods (`aws_rds_iam`, `azure_entra`, `gcp_cloudsql_iam`) apply to
PostgreSQL targets; `secret_store`, `password_env` and `mtls` work with every
engine.

## Scheduling and export rotation

`defaults.collection_interval` sets the cadence for all targets (default
`1h`). Each collection produces a signed snapshot ZIP per target under
`export_directory`; `export_max_files` keeps the newest N per target.

```yaml
defaults:
  collection_interval: 30m
export_directory: /srv/signals/exchange
export_max_files: 0   # keep every export; prune externally
databases:
  - label: pg-main
    engine: postgresql
    host: pg.example.com
    database: appdb
    username: signals_ro
```

## Validating your configuration

Run `signalsctl doctor` after every configuration change. Point it at your
configuration file — it does not search for one:

```
signalsctl doctor --config /etc/signals/config.yaml
```

(or set the `SIGNALS_CONFIG` environment variable to the same path; how to
reach `signalsctl` in your deployment is covered by INSTALL.md). It checks,
in order: C1 the configuration parses and passes strict and production TLS
validation, C2 the store is writable, C3 each target accepts connections,
C4 each monitoring role is safe (not superuser), C5 collector prerequisites
per target, C6 snapshot freshness. `--check C1,C3` runs a subset, `--json`
emits machine-readable output; exit code 0 means all checks passed, 1 means
at least one failed, 2 means the command itself was invoked incorrectly.
`signalsctl doctor` names the failing target and check — fix, re-run, repeat
until green.

<!-- ccr:advanced:start -->

## The advanced schema boundary

Signals also understands an internal, full-surface schema (`signals.yaml`,
top-level sections `signals:`, `api:`, `targets:`, `database:`). It exists
for Elevarq-guided operations and is not part of the customer surface:
editing it by hand is not a supported customer procedure, and nothing in
normal installation or operation requires it. Supported advanced needs
(deployment-specific tuning) are expressed through environment variables
documented with the deployment method, not by editing internal files.

If you believe a scenario forces you to edit internal configuration, treat
that as a gap in `config.yaml` and contact support — it is our bug to fix,
not your file to maintain.

<!-- ccr:advanced:end -->
