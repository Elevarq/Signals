# Appendix B — Advanced Signals configuration

Use a single `signals.yaml` for advanced collection settings. For the
standard Compose installation, follow the [standalone guide](../../deploy/standalone/INSTALL.md).
Its customer format uses `databases`, `username` and `tls`. The advanced
format below uses `targets`, `user` and `sslmode`.

## Choosing a file

An explicit `signals --config /etc/signals/signals.yaml` selects that file.
Otherwise Signals first checks for ambiguity. Having both filenames in
either directory below stops automatic selection. If unambiguous, the
first existing file wins in this order.

1. `/etc/signals/config.yaml`
2. `./config.yaml`
3. `/etc/signals/signals.yaml`
4. `./signals.yaml`

Files are never merged. A top-level `databases` key selects the customer
format regardless of filename. With no discovered file, the daemon uses
defaults and environment settings. With no targets it warns and collects
nothing.

## One file for multiple engines

Copy this example and keep the entries you need. Replace hostnames, ports,
database names and logins. Use a monitoring account on each server. Supply
each named password variable to the **daemon process** from your secret
manager, or replace that target’s `password_env` with `password_file`
pointing to a protected, read-only mount. Use only one source per target.
To trust a private issuer add `sslrootcert_file: /etc/signals/ca/db-ca.pem`
beside `sslmode` on each affected target and mount that public PEM there.

```yaml
env: prod
signals:
  poll_interval: 5m
targets:
  - name: pg-primary
    engine: postgresql
    host: pg.example.com
    dbname: appdb
    user: signals_ro
    password_env: PG_MONITOR_PASSWORD
    sslmode: verify-full
  - name: mysql-orders
    engine: mysql
    host: mysql.example.com
    user: signals_ro
    password_env: MYSQL_MONITOR_PASSWORD
    sslmode: verify-full
  - name: maria-reporting
    engine: mariadb
    host: mariadb.example.com
    user: signals_ro
    password_env: MARIA_MONITOR_PASSWORD
    sslmode: verify-full
  - name: singlestore-analytics
    engine: singlestore
    host: singlestore.example.com
    user: signals_ro
    password_env: SINGLESTORE_MONITOR_PASSWORD
    sslmode: verify-full
  - name: clickhouse-events
    engine: clickhouse
    host: clickhouse.example.com
    port: 9440
    user: signals_ro
    password_env: CLICKHOUSE_MONITOR_PASSWORD
    sslmode: verify-full
```

The example uses local SQLite storage at `/data/signals.db`. Give the
non-root daemon a private writable data directory. For automatic ZIPs,
add `export_dest: /srv/signals/exchange` under `signals` and mount a separate
writable exchange. Use `export_max_files` under the same mapping to limit
per-target history. Without a limit, reserve space for continuing growth.

## Field reference

Use nested YAML mappings, as in the example. Dots indicate nesting and
`[]` identifies one list entry. The optional root sections are `signals`,
`api`, `database` (mappings) and `targets` (a list of mappings).
`signals.retention`, `signals.circuit` and `targets[].collectors` are
optional mappings. All fields are optional unless marked required or a
condition below applies. Defaults show the initial values before resolving
engine defaults, credential references and environment overrides.
Use YAML booleans `true` and `false`, integers for counts and strings such
as `30s`, `5m`, `1h`, `1d` or `1w` for durations.

### Environment and collection

| Field | Type | Default | Use |
|---|---|---|---|
| `env` | string | `dev` | Environment policy. Choose `prod` for production. Other values in normal use are `dev` and `lab`. |
| `signals.poll_interval` | string | `5m` | Positive duration between collections in interval mode. |
| `signals.schedule` | string | `""` | Five-field cron expression such as `0 2 * * *`. Replaces polling and waits for the next match. |
| `signals.schedule_timezone` | string | `""` | IANA time zone for cron. Empty uses UTC. |
| `signals.schedule_jitter` | string | `""` | Optional nonnegative delay bound for cron, a duration. Zero disables jitter. |
| `signals.retention_days` | int | `30` | Days of local diagnostic history. Zero disables flat cleanup. Set to **0** before setting any positive class limit below, even if you never specified the flat limit. |
| `signals.retention.short_days` | int | `0` | Days for short-lived classes. Set all three class limits explicitly for predictable cleanup. |
| `signals.retention.medium_days` | int | `0` | Days for medium-lived classes. |
| `signals.retention.long_days` | int | `0` | Days for long-lived classes. |
| `signals.audit_retention_days` | int | `90` | Days of local audit events. Zero retains them indefinitely. |
| `signals.log_level` | string | `info` | Choose `debug`, `info`, `warn` or `error`. |
| `signals.log_json` | bool | `false` | Emit structured JSON logs. |
| `signals.max_concurrent_targets` | int | `4` | Maximum number of targets collected in parallel. |
| `signals.max_concurrent_exports` | int | `2` | Concurrent full-history exports. Excess requests receive HTTP 429. Zero disables this limit. |
| `signals.target_timeout` | string | `60s` | Positive time budget per target. |
| `signals.query_timeout` | string | `10s` | Positive time budget per query. |
| `signals.query_timeout_grace` | string | `5s` | Extra client-side timeout margin. Zero uses 5s. |
| `signals.high_sensitivity_collectors_enabled` | bool | `true` | Allow additional sensitive diagnostics subject to grants. See the opt-out behavior below. |
| `signals.collect_array_range_histograms` | bool | `false` | Include PostgreSQL array and range histograms when high-sensitivity collection is also enabled. |
| `signals.collect_normalized_query_text` | bool | `false` | Separately allow bounded normalized MySQL-family digest text. |
| `signals.metrics_enabled` | bool | `false` | Expose Prometheus metrics. |
| `signals.metrics_path` | string | `/metrics` | HTTP path for metrics. Must start with `/` and avoid reserved API paths when enabled. |
| `signals.min_snapshot_interval` | string | `60s` | Positive minimum duration between completed snapshots for one target. |
| `signals.max_query_result_bytes` | int | `33554432` | Maximum bytes for one encoded result. Over-limit results are skipped. Zero disables the limit. Negative values fail validation. |
| `signals.mode` | string | `standalone` | `standalone` or `managed`. Managed mode requires exactly one control-plane token source below. |
| `signals.control_plane_token_file` | string | `""` | Path to the control-plane token file. Use a separate strong token of at least 32 characters. |
| `signals.control_plane_token_env` | string | `""` | Name of the environment variable containing the control-plane token. Mutually exclusive with the file. |
| `signals.circuit.fail_threshold` | int | `0` | Consecutive failures before pausing a target. Zero uses 3. |
| `signals.circuit.open_cooldown` | string | `""` | Initial pause duration. Empty or zero uses 5m. |
| `signals.circuit.max_open_cooldown` | string | `""` | Maximum backoff duration. Empty or zero uses 1h. |
| `signals.export_per_collector_files` | bool | `false` | Include a separate JSON file per collector in each ZIP. |
| `signals.export_on_collect` | bool | `unset` | With a destination, omitting this field or using `true` enables scheduled exports. Explicit `false` suppresses them. |
| `signals.export_dest` | string | `""` | Writable directory or `s3://bucket/prefix`. Empty means pull only, even with the previous flag set. |
| `signals.export_s3_region` | string | `""` | Region for S3 export. Empty uses AWS configuration. |
| `signals.export_s3_kms_key_id` | string | `""` | Optional KMS key ID for S3 encryption. |
| `signals.export_s3_date_partition` | bool | `false` | Partition S3 object keys by date. |
| `signals.export_retention_days` | int | `0` | Remove this instance’s older local ZIPs after this many days. Zero disables age pruning. |
| `signals.export_max_files` | int | `0` | Keep the newest N local ZIPs per target, including repeat deliveries. Zero disables count pruning. S3 uses bucket lifecycle rules instead. |

### Database targets

| Field | Type | Default | Use |
|---|---|---|---|
| `targets[].name` | string | `""` | Required. Unique across the entire target list. |
| `targets[].host` | string | `""` | Required. Database hostname or IP matching its certificate. |
| `targets[].port` | int | `0` | Zero or omitted selects 5432 for PostgreSQL, 3306 for MySQL, MariaDB and SingleStore, or 9000 for ClickHouse native protocol. Set the actual TLS listener port. |
| `targets[].dbname` | string | `""` | Required only for PostgreSQL. Other engines may monitor server-wide. |
| `targets[].user` | string | `""` | Required. Monitoring login. |
| `targets[].sslmode` | string | `""` | Set `verify-full` on every enabled target. Empty is evaluated as `prefer` and fails production validation. See TLS policy below. |
| `targets[].sslrootcert_file` | string | `""` | Public PEM CA bundle for a private issuer. Omit for system trust. |
| `targets[].password_file` | string | `""` | Read the password from this file inside the container. |
| `targets[].password_env` | string | `""` | Name of the variable holding the password. |
| `targets[].pgpass_file` | string | `""` | Path to a PostgreSQL password file. |
| `targets[].enabled` | bool | `true` | Set false to stop collecting from this target. Structural validation still applies. |
| `targets[].engine` | string | `""` | One of the five engine values shown above. Empty selects `postgresql` regardless of port. |
| `targets[].auth_method` | string | `""` | Empty selects `password`. Other methods are `aws_rds_iam`, `azure_entra`, `gcp_cloudsql_iam`, `secret_store` and `mtls`. |
| `targets[].region` | string | `""` | AWS region for RDS IAM authentication. |
| `targets[].azure_client_id` | string | `""` | Managed identity client ID for Azure Entra. |
| `targets[].gcp_impersonate_service_account` | string | `""` | Service account to impersonate for Google Cloud SQL IAM. |
| `targets[].secret_ref` | string | `""` | Required for `secret_store`. Provider-specific secret identifier. |
| `targets[].secret_json_key` | string | `""` | Extract this string field from a stored JSON secret. Omit for a raw password. |
| `targets[].max_cache_ttl` | string | `""` | Secret-store cache lifetime. Omit or set zero to fetch again on reconnect. |
| `targets[].sslcert` | string | `""` | Required for `mtls`. PEM client certificate path. |
| `targets[].sslkey` | string | `""` | Required for `mtls`. PEM client key path. Mount read-only and protect as a secret. |
| `targets[].collectors.profile` | string | `""` | Collector selection profile. Empty uses `default`. Other options are `restricted` and `custom`. |
| `targets[].collectors.include` | string list | `[]` | Collector IDs to include, subject to engine and version checks. |
| `targets[].collectors.exclude` | string list | `[]` | Collector IDs to exclude. An ID cannot appear in both lists. |
| `api.listen_addr` | string | `127.0.0.1:8081` | HTTP API address. Keep access private. The address cannot be empty. |

### HTTP API and local storage

| Field | Type | Default | Use |
|---|---|---|---|
| `api.read_timeout` | string | `30s` | HTTP read timeout. |
| `api.write_timeout` | string | `180s` | HTTP write timeout. |
| `api.token` | string | `""` | Literal bearer token accepted for compatibility. Use a protected file instead. |
| `api.token_file` | string | `""` | Path to the API bearer token. Supply either token field or neither. No token source means automatic generation. |
| `api.tls_cert_file` | string | `""` | PEM server certificate path for HTTPS. Requires the key. |
| `api.tls_key_file` | string | `""` | Private key path for HTTPS. Requires the certificate. Omitting both leaves plain HTTP. |
| `database.path` | string | `/data/signals.db` | SQLite file in a private writable directory. Cannot be empty. |
| `database.wal` | bool | `true` | Use write-ahead logging for SQLite. |

## Environment variable overrides

The loader starts with defaults, decodes one file, resolves its API token,
then applies nonempty environment settings. Each supported scalar override
wins over that file setting. Empty values leave the file setting in place.
An unreadable YAML token file still fails before overrides run. An environment
variable referenced by a target supplies a credential separately at connection
time. There is no general interpolation of variables inside YAML.

For boolean overrides use `true`, `false`, `1` or `0`. Use decimal integers
for counts. File-only fields have no corresponding override.

| Variable | Config field | Default | Notes |
|----------|-------------|---------|-------|
| `SIGNALS_ENV` | `env` | `dev` | |
| `SIGNALS_ALLOW_INSECURE_PG_TLS` | (env-only) | `false` | Allows weak sslmode in non-prod |
| `SIGNALS_ALLOW_UNSAFE_ROLE` | (env-only) | `false` | Allows unsafe role attributes |
| `SIGNALS_POLL_INTERVAL` | `signals.poll_interval` | `5m` | |
| `SIGNALS_SCHEDULE` | `signals.schedule` | `""` | Cron expression; replaces poll_interval when set (#491) |
| `SIGNALS_SCHEDULE_TIMEZONE` | `signals.schedule_timezone` | `""` (UTC) | IANA timezone for the cron schedule (#491) |
| `SIGNALS_SCHEDULE_JITTER` | `signals.schedule_jitter` | `""` | Per-fire jitter `[0, jitter)` for the schedule (#491) |
| `SIGNALS_RETENTION_DAYS` | `signals.retention_days` | `30` | |
| — | `signals.audit_retention_days` | `90` | Audit `events` retention (#726); distinct from diagnostic retention; 0 = keep forever |
| `SIGNALS_LOG_LEVEL` | `signals.log_level` | `info` | |
| `SIGNALS_LOG_JSON` | `signals.log_json` | `false` | |
| `SIGNALS_MAX_CONCURRENT_TARGETS` | `signals.max_concurrent_targets` | `4` | |
| — | `signals.max_concurrent_exports` | `2` | Max concurrent exports (#730); excess -> HTTP 429; 0 = unlimited |
| `SIGNALS_TARGET_TIMEOUT` | `signals.target_timeout` | `60s` | |
| `SIGNALS_QUERY_TIMEOUT` | `signals.query_timeout` | `10s` | |
| `SIGNALS_MIN_SNAPSHOT_INTERVAL` | `signals.min_snapshot_interval` | `60s` | Minimum spacing per target |
| `SIGNALS_COLLECT_ARRAY_RANGE_HISTOGRAMS` | `signals.collect_array_range_histograms` | `false` | Additional PostgreSQL histograms |
| `SIGNALS_COLLECT_NORMALIZED_QUERY_TEXT` | `signals.collect_normalized_query_text` | `false` | MySQL-family digest text |
| `SIGNALS_MODE` | `signals.mode` | `standalone` | Collection mode |
| `SIGNALS_CONTROL_PLANE_TOKEN_FILE` | `signals.control_plane_token_file` | — | File path |
| `SIGNALS_CONTROL_PLANE_TOKEN_ENV` | `signals.control_plane_token_env` | — | Variable name |
| `SIGNALS_HIGH_SENSITIVITY_COLLECTORS_ENABLED` | `signals.high_sensitivity_collectors_enabled` | `true` | Default-on (collect-everything default, R075 revised). Set to `false` to opt out — redact-path collectors run with `SensitiveColumns` nulled, skip-path collectors are skipped. |
| `SIGNALS_METRICS_ENABLED` | `signals.metrics_enabled` | `false` | Enable the Prometheus `/metrics` endpoint (R079) |
| `SIGNALS_METRICS_PATH` | `signals.metrics_path` | `/metrics` | Path for the metrics endpoint when enabled |
| `SIGNALS_EXPORT_PER_COLLECTOR_FILES` | `signals.export_per_collector_files` | `false` | Add `per-collector/<target_id>/<query_id>.json` files to export ZIPs (R080) |
| `SIGNALS_EXPORT_ON_COLLECT` | `signals.export_on_collect` | unset | Follows the destination unless explicitly disabled |
| `SIGNALS_EXPORT_DEST` | `signals.export_dest` | `""` | Destination directory (or `s3://bucket/prefix` URI) for the scheduled per-database export (R127) |
| `SIGNALS_EXPORT_S3_REGION` | `signals.export_s3_region` | — | AWS region |
| `SIGNALS_EXPORT_S3_KMS_KEY_ID` | `signals.export_s3_kms_key_id` | — | Encryption key ID |
| `SIGNALS_EXPORT_RETENTION_DAYS` | `signals.export_retention_days` | `0` | Local ZIP age limit |
| `SIGNALS_EXPORT_MAX_FILES` | `signals.export_max_files` | `0` | Local ZIP count limit per target |
| `SIGNALS_EXPORT_S3_DATE_PARTITION` | `signals.export_s3_date_partition` | `false` | S3 only: upload under `<prefix>/YYYY/MM/DD/<file>` instead of flat (#494) |
| `SIGNALS_LISTEN_ADDR` | `api.listen_addr` | `127.0.0.1:8081` | |
| `SIGNALS_WRITE_TIMEOUT` | `api.write_timeout` | `180s` | |
| `SIGNALS_DB_PATH` | `database.path` | `/data/signals.db` | |
| `SIGNALS_API_TOKEN` | `api.token` | auto-generated | Bearer token for the local HTTP API. |
| `SIGNALS_API_TOKEN_FILE` | `api.token_file` | — | Path to a file containing the bearer token. Beats `SIGNALS_API_TOKEN` when both are set. |
| `SIGNALS_API_TLS_CERT_FILE` | `api.tls_cert_file` | — | PEM certificate for daemon TLS (R113). Must be set together with the key. |
| `SIGNALS_API_TLS_KEY_FILE` | `api.tls_key_file` | — | PEM private key for daemon TLS (R113). Must be set together with the cert. |

Precedence for the resolved API token (low → high, later wins):
`api.token` → `api.token_file` → `SIGNALS_API_TOKEN` →
`SIGNALS_API_TOKEN_FILE`. `api.token` and `api.token_file`
are mutually exclusive in YAML — setting both is a hard error.
If none of the four are supplied, the daemon generates a 32-byte
random token at startup and logs the SHA-256 fingerprint (not the
value).

## Single-target container mode

A nonempty `SIGNALS_TARGET_HOST` adds **one more target** after all YAML
targets. It never changes an existing target. Choose a unique name or
startup will reject the duplicate. Without that host the following
variables have no effect. This path uses password authentication.

| Variable | Default | Required |
|----------|---------|----------|
| `SIGNALS_TARGET_HOST` | — | Yes (activates container mode) |
| `SIGNALS_TARGET_ENGINE` | `postgresql` | No |
| `SIGNALS_TARGET_PORT` | 5432, 3306 or 9000 by engine | No |
| `SIGNALS_TARGET_DBNAME` | `postgres` for PostgreSQL, empty otherwise | No |
| `SIGNALS_TARGET_USER` | — | Yes |
| `SIGNALS_TARGET_NAME` | `default` | No |
| `SIGNALS_TARGET_SSLMODE` | evaluated as `prefer` | Set `verify-full` for production |
| `SIGNALS_TARGET_SSLROOTCERT_FILE` | system trust | For a private CA |
| `SIGNALS_TARGET_PASSWORD_FILE` | — | No |
| `SIGNALS_TARGET_PASSWORD_ENV` | — | No |
| `SIGNALS_TARGET_PGPASS_FILE` | — | No |

## Credential sources

With the default password method each target supports at most one source.
Use `password_env: PG_MONITOR_PASSWORD` to look up that exact variable
at connection time. A missing variable or unreadable file fails that
connection. Mount password files read-only with mode 0600 for the selected
runtime UID. Avoid secrets in YAML, command arguments and shell history.
The environment form can expose values to users allowed to inspect the
container. Prefer mounted files for sensitive deployments.

| Source | Behavior |
|--------|----------|
| `password_file` | Read file contents, trim trailing newline |
| `password_env` | Read the value of the named environment variable |
| `pgpass_file` | Parse pgpass-format file, match by host:port:dbname:user |
| (none) | Attempt connection without password (peer/trust auth) |

Specifying more than one source for the same target is a validation
error.

Password sources are read on new connections. A running process cannot
see a change to its parent shell’s environment. Recreate the container to
change its environment. Only the PostgreSQL driver presents a client
certificate for mutual TLS. Set `auth_method: mtls` with both certificate
and key paths, no password source and `sslmode: verify-full`.

### `auth_method: aws_rds_iam` (#94)

Selects passwordless authentication to Amazon RDS / Aurora PostgreSQL.
A short-lived (15-minute) RDS IAM auth token is minted from the
collector's ambient AWS identity (SDK default credential chain: env /
shared config / EC2 instance profile / ECS task role / EKS IRSA / Pod
Identity) and used as the connection password. The token is cached
per target and re-minted ~3 minutes before expiry; it is never stored,
exported, or logged (only its metadata). Validation rules:

| Rule | Behavior |
|------|----------|
| Passwordless | `password_file` / `password_env` / `pgpass_file` MUST be empty — combining them is a hard startup error (FC-AWS-003). |
| TLS floor | `sslmode` MUST be `verify-full` in every environment — weaker modes are a hard startup error (FC-AWS-004 / INV003). |
| Region | Resolved from `region` → `AWS_REGION` / `AWS_DEFAULT_REGION` → instance metadata (IMDS). A missing config+env region is a startup **warning** only; if it still cannot be resolved at connect time the target fails (FC-AWS-005), without stopping collection for other targets. |
| DB role | `user` must be a role granted `rds_iam`; the IAM principal must allow `rds-db:connect`. `signalsctl` surfaces the exact `GRANT` + IAM action on auth failure (AC-AWS-009). |

The AWS SDK is invoked only on the `aws_rds_iam` path; targets using
password auth never require AWS credentials at runtime.

### `auth_method: azure_entra` (#95)

Selects passwordless authentication to Azure Database for PostgreSQL —
Flexible Server. A short-lived Microsoft Entra ID access token (scope
fixed at `https://ossrdbms-aad.database.windows.net/.default`, typically
valid 60–90 minutes) is acquired from the collector's ambient Azure
identity (the `DefaultAzureCredential` chain: environment / AKS workload
identity / managed identity / Azure CLI) and used as the connection
password. The token is cached per target and re-acquired ~5 minutes
before expiry; it is never stored, exported, or logged (only its
metadata). Validation rules:

| Rule | Behavior |
|------|----------|
| Passwordless | `password_file` / `password_env` / `pgpass_file` MUST be empty — combining them is a hard startup error (FC-AZURE-003). |
| TLS floor | `sslmode` MUST be `verify-full` in every environment — weaker modes are a hard startup error (FC-AZURE-004 / INV003). |
| Identity | The managed identity is selected by `azure_client_id` → `AZURE_CLIENT_ID` → the chain default. A missing client id is **not** a startup warning (single / system-assigned identity is the common case); an undiscoverable or ambiguous identity is a connect-time, target-scoped failure (FC-AZURE-005) that does not stop collection for other targets. |
| DB role | `user` must be a role mapped to the Entra principal via `pgaadauth_create_principal`, and the role name must match the principal's display name. `signalsctl` surfaces the exact snippet on auth failure (AC-AZURE-009). |

The Azure SDK is invoked only on the `azure_entra` path; targets using
password auth never require Azure credentials at runtime.

### `auth_method: gcp_cloudsql_iam` (#96)

Selects passwordless authentication to Cloud SQL for PostgreSQL using
Cloud SQL IAM database authentication. A short-lived Google OAuth2 access
token (scope fixed at `https://www.googleapis.com/auth/sqlservice.login`,
typically valid ~60 minutes) is acquired from the collector's ambient
Google identity (Application Default Credentials — environment / GKE
workload identity / service-account key / `gcloud auth
application-default login`) and used as the connection password. The
connection itself is plain direct libpq over `verify-full` TLS (the
token-as-password seam, not the Cloud SQL Go Connector). The token is
cached per target and re-acquired ~5 minutes before expiry; it is never
stored, exported, or logged (only its metadata). Validation rules:

| Rule | Behavior |
|------|----------|
| Passwordless | `password_file` / `password_env` / `pgpass_file` MUST be empty — combining them is a hard startup error (FC-GCP-003). |
| TLS floor | `sslmode` MUST be `verify-full` in every environment — weaker modes are a hard startup error (FC-GCP-004 / INV003). |
| Identity | The minting identity is the ambient ADC identity, or the service account named by `gcp_impersonate_service_account` (which the ADC identity must hold the Token Creator role on). A missing impersonation account is **not** a startup warning (ambient ADC is the common case); an undiscoverable identity or a denied impersonation is a connect-time, target-scoped failure (FC-GCP-005) that does not stop collection for other targets. |
| DB role | `user` must be a Cloud SQL IAM database user registered via `gcloud sql users create` (the role name is the IAM principal with the trailing domain stripped). `signalsctl` surfaces the exact snippet on auth failure (AC-GCP-009). |

The Google SDK is invoked only on the `gcp_cloudsql_iam` path; targets
using password auth never require Google credentials at runtime.

### `auth_method: secret_store` (#97)

Fetches a **static database password** from a cloud secret store using
the collector's ambient cloud identity and applies it as the connection
password. Unlike the token methods (`aws_rds_iam` / `azure_entra` /
`gcp_cloudsql_iam`), the credential is a long-lived password the operator
already manages in a vault — `secret_store` keeps it out of config and
disk while leaving rotation to the vault. The backend is **inferred from
the shape of `secret_ref`**:

| `secret_ref` shape | Backend | Region source |
|--------------------|---------|---------------|
| `arn:aws:secretsmanager:<region>:<acct>:secret:<name>` | AWS Secrets Manager | the ARN's region field, authoritatively — never `AWS_REGION` / the SDK default chain / IMDS |
| `arn:aws:ssm:<region>:<acct>:parameter/<name>` | AWS Systems Manager Parameter Store | the ARN's region field, authoritatively — never `AWS_REGION` / the SDK default chain / IMDS |
| `https://<vault>.vault.azure.net/secrets/<name>[/<version>]` | Azure Key Vault | n/a |
| `projects/<p>/secrets/<s>/versions/<v|latest>` | GCP Secret Manager | n/a |

A reference matching none of these is a hard startup error naming the
four accepted forms (FC-SECRET-007). The two AWS forms are distinguished by
their ARN service segment (`secretsmanager` vs `ssm`), so they never
collide.

**AWS Systems Manager Parameter Store** (`arn:aws:ssm:…:parameter/…`) is
fetched with `GetParameter` and `WithDecryption=true`: a `SecureString`
parameter is returned decrypted and a plain `String` passes through. The
fetching identity needs `ssm:GetParameter` (and `kms:Decrypt` on the CMK for
a `SecureString`). Like Secrets Manager it supplies no TTL, so reuse is
bounded by `max_cache_ttl`.

**Backend availability:** all four `secret_store` backends — **AWS Secrets
Manager**, **AWS Systems Manager Parameter Store**, **Azure Key Vault**, and
**GCP Secret Manager** — are production-wired (Azure Key Vault and GCP Secret
Manager shipped in #108). A target using any of them fetches its secret from
the inferred backend at connect time; for a given target only that backend's
SDK is invoked (INV005).

The fetched secret is cached per target. The reuse bound is
`min(vault-supplied TTL if any, max_cache_ttl if set)`; AWS Secrets Manager
and Parameter Store supply no TTL, so for AWS the bound is whatever
`max_cache_ttl` sets. With
neither set the secret is re-fetched on every reconnect, so a rotated secret
is picked up without a restart (INV003). The secret is never stored,
exported, or logged — only its metadata. Validation rules:

| Rule | Behavior |
|------|----------|
| Passwordless from config | `password_file` / `password_env` / `pgpass_file` MUST be empty — the password comes from the vault, never inline; combining them is a hard startup error (FC-SECRET-005 / INV001). |
| TLS floor | `sslmode` MUST be `verify-full` in every environment — weaker modes are a hard startup error (FC-SECRET-006 / INV004). |
| Reference required | `secret_ref` MUST be set and match a recognised backend shape; absent or unrecognised is a hard startup error (FC-SECRET-007). |
| JSON extraction | When `secret_json_key` is set the fetched value MUST be a JSON object containing that key with a non-empty string value; a non-JSON / missing-key / non-string / empty value is a connect-time failure whose error never echoes the raw secret (FC-SECRET-003 / FC-SECRET-004 / INV002). |
| Identity / permission | The fetching identity is the collector's ambient cloud identity (AWS: instance profile / IRSA / Pod Identity). A fetch denial or undiscoverable identity is a connect-time, target-scoped failure with an actionable IAM hint (FC-SECRET-001 / FC-SECRET-002) that does not stop collection for other targets. |

Only the inferred backend's SDK is invoked for a given target (INV005);
targets using password or token auth never require secret-store
credentials at runtime.

## High-sensitivity collectors

A subset of collectors emit application-authored SQL text — view
definitions, materialized view definitions, trigger source, and
stored procedure bodies — or live `pg_stat_activity` query text. These
can include proprietary business logic, embedded literals, or
commentary the operator may not want in every snapshot, even when the
snapshot stays inside the operator's own environment.

These collectors are **enabled by default** (collect-everything
default, R075 revised 2026-05). Operators opt **out** by setting:

- `signals.high_sensitivity_collectors_enabled: false` in the YAML
  config, or
- `SIGNALS_HIGH_SENSITIVITY_COLLECTORS_ENABLED=false` env var

The opt-out behaves per collector based on whether the row carries
non-sensitive diagnostic columns alongside the sensitive ones:

| Collector | Opt-out branch | Emits |
|---|---|---|
| `pg_views_definitions_v1` | **skip** | Full view SQL via `pg_get_viewdef()` |
| `pg_matviews_definitions_v1` | **skip** | Full materialized-view SQL |
| `pg_triggers_definitions_v1` | **skip** | Full `CREATE TRIGGER` via `pg_get_triggerdef()` |
| `pg_functions_definitions_v1` | **skip** | Function/procedure body (`pg_proc.prosrc`) |
| `long_running_txns_v1` | **redact** `query_snippet` | Live txn metadata (pid, wait_event, txn_age) + query text |
| `blocking_locks_v1` | **redact** `blocked_query`, `blocking_query` | Blocking-lock chain (pid, wait_event, waiting_seconds) + query text |
| `idle_in_txn_offenders_v1` | **redact** `query_snippet` | Idle-in-txn metadata + query text |
| `wraparound_blockers_v1` | **redact** `query_snippet` | XID-blocker metadata + query text |

**Skip path** (collectors whose row IS the sensitive payload): the
collector is dropped from the eligible set and recorded
`status=skipped, reason=config_disabled` in `collector_status.json`.

**Redact path** (collectors with mixed sensitive / non-sensitive
columns): the collector still runs; the listed columns are set to
`NULL` in persisted output. Non-sensitive diagnostic columns survive.

**Opting out affects future collections only.** Existing snapshots and ZIPs
retain their original data. Restrict access to SQLite and each export
destination, including shared storage and any configured S3 bucket.

In `metadata.json`, the top-level flag describes the exporter’s current
setting. A ZIP spanning an opt-out can still include sensitive history,
as this excerpt shows.

```json
{
  "high_sensitivity_collectors_enabled": false,
  "collection_policy": {"high_sensitivity_collectors_enabled": "mixed"}
}
```

Check `collection_policy.high_sensitivity_collectors_enabled` for the
packaged snapshots. The aggregate is a JSON string. Values `"true"` and
`"false"` mean all snapshots share that setting. Treat `"true"`, `"mixed"`
and `"unknown"` as potentially containing these diagnostics. The top-level
boolean describes the exporter at packaging time. For each snapshot, inspect
`collect_high_sensitivity` in `snapshots.ndjson`. A missing or null value
means the policy is unknown. Even `"false"` covers only these collectors.
Review the ZIP before sharing it.

## TLS validation

| Environment | Behavior |
|-------------|----------|
| `prod` | Weak sslmode (disable, allow, prefer, require) is rejected. Only verify-ca and verify-full are allowed — with an explicit `sslrootcert_file` (pinned CA) or without one (host system trust store, CCF-R008). The single exception is the customer facade's explicit per-target `tls: false` opt-out (CCF-R009), which is permitted with a logged security warning. `SIGNALS_ALLOW_INSECURE_PG_TLS` is not permitted. |
| `dev`, `lab` | Weak sslmode is allowed only if `SIGNALS_ALLOW_INSECURE_PG_TLS=true` is set. Otherwise the system rejects weak modes with an actionable error message. |

## Validation rules

The strict loader (CFG-R001) rejects unknown root and direct target keys,
including `username`, `tls` and `tls_root_ca_file` in advanced targets.
Check the named field and its indentation against the table. A dangling
value such as `port:` may decode as unset and select a default. Provide
an explicit value or remove the key. Do not mix the two schemas.

See also the [annotated PostgreSQL example](../../examples/signals.yaml).

At startup, the system shall validate the loaded configuration before
starting any collection. Validation produces two outcomes:

### Hard errors (abort startup)

- Unparseable duration strings (`poll_interval`, `target_timeout`,
  `query_timeout`, `read_timeout`, `write_timeout`).
- Missing `name`, `host` or `user`, or missing `dbname` for PostgreSQL.
- Multiple credential sources specified for the same target
  (`password_file`, `password_env`, `pgpass_file` are mutually
  exclusive).
- Duplicate target `name` across the targets list.
- Non-positive `poll_interval` in interval mode, `target_timeout`, or `query_timeout`.
  (`retention_days` <= 0 is allowed and disables cleanup — see
  warnings below.)
- Empty `database.path`.
- Empty `api.listen_addr`.
- Invalid integer or boolean value in any `SIGNALS_*` environment
  variable. Silent parse failures are no longer accepted; a malformed
  override is treated as operator intent that the system cannot honor.
- A weak or omitted `sslmode` on any enabled advanced target in production.
  Use `verify-full` with system trust or an explicit private CA.
- When metrics are enabled, the path lacks a leading `/`, is `/health`, `/livez` or `/readyz`,
  or collides with an existing API path (`/status`, `/collect/now`,
  `/export`).

### Warnings (log, continue startup)

- `sslmode=prefer` on a target outside `prod` (recommend `verify-ca`
  or `verify-full`).
- `poll_interval` < 30 seconds (very frequent collection).
- `retention_days` <= 0 with no active class limits (snapshots and query runs
  retained indefinitely; the daemon does not delete on its own).
- No targets configured (collector starts but does nothing).

The daemon logs warnings and proceeds. Hard errors abort with a
clear actionable message naming the offending config field or env
variable.
