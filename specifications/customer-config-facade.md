# Customer Configuration Facade

## Status

ACTIVE

## Purpose

Define the single customer-facing configuration file, `config.yaml`, as the
*entire* configuration surface a standalone Signals operator authors (Elevarq/Signals
#1014, #1015). The customer configures **their** infrastructure (which databases,
where, which CA, which shared-storage directory); Signals manages **its**
infrastructure (internal store path, container ports, the runtime uid, secret
mounts) invisibly.

The facade is a **front-end loader**: it parses `config.yaml` directly into the
existing in-memory `config.Config` / `config.TargetConfig` model. It introduces
**no second persistent configuration layer** — no generated `signals.yaml` is
written to disk. The raw `signals.yaml` advanced path (Appendix B) is unchanged
and remains available for advanced operators.

## Scope

- A new customer schema `config.yaml` and its parse/validate/translate into the
  in-memory `Config`.
- Discovery and deterministic precedence relative to the advanced `signals.yaml`.
- `credential:` reference defaulting to the database target `name`.
- Global default CA (`defaults.ca_file`) fan-out, per-target `ca_file` override,
  and system-trust-store fallback when no CA is supplied — never weakening
  verify-full or hostname verification.
- Mapping `databases[]` onto engine-aware `TargetConfig` for all supported engines.

Out of scope: the host installer mechanics and credential provisioning
(`specifications/customer-install-mechanism.md`, #1016); credential *resolution*
and caching (existing credential-provider specs); the internal `signals.yaml`
schema and the deferred #909 internal re-architecture; collector catalogs.

## Customer schema (authoritative)

```yaml
defaults:                       # optional block of cross-target defaults
  ca_file: /etc/ssl/db-ca.pem   # optional global CA; per-target ca_file overrides it;
                                # omit entirely to use the host system trust store
  collection_interval: 1h       # optional; default 1h

export_directory: /srv/shared/signals   # required; customer shared storage for snapshots

databases:                      # required; 1..N targets
  - name: pg-primary            # required; unique; the customer label (reports/exports)
    engine: postgresql          # required; postgresql | mysql | mariadb | singlestore | clickhouse
    host: pg1.internal          # required; must match the TLS server certificate name
    port: 5432                  # optional; engine default when omitted (see table)
    database: appdb             # required for postgresql; optional for the others
    username: signals_ro        # required; the least-privilege monitoring role
    # credential:               # optional; defaults to `name`; names an installer-provisioned
    #                           # credential. Advanced auth (see below) may replace it.
    # ca_file:                  # optional; per-target CA, overrides defaults.ca_file
```

There is **no password field** in `config.yaml`. Credentials are provisioned
out-of-band by the installer (#1016) and referenced only by name.

Advanced authentication (optional, per target) passes through to the existing
in-memory model unchanged: `password_env`, `secret_store` + `secret_ref`
(+`secret_json_key`, `max_cache_ttl`), `aws_rds_iam` (+`region`), `azure_entra`
(+`azure_client_id`), `gcp_cloudsql_iam` (+`gcp_impersonate_service_account`), or
`mtls` (+`sslcert`, `sslkey`). When any advanced auth field is present on a
target, it takes precedence over the `credential:` default.

## Engine defaults

Inherited from `engine-connection-defaults.md` (ECONN); the facade sets no new
port/database policy:

| `engine:` value | default port | `database:` |
|-----------------|--------------|-------------|
| `postgresql` (also TimescaleDB, detected at runtime) | 5432 | required |
| `mysql` / `mariadb` / `singlestore` | 3306 | optional (server-wide) |
| `clickhouse` | 9000 (native, plaintext convention) | optional (server-wide) |

For MySQL / MariaDB / SingleStore / ClickHouse, `database` is only a scoped
connection default schema; collection is **server-wide** (information_schema /
performance_schema / system.* reads). The facade never implies per-database
collection isolation. For ClickHouse native TLS (conventionally port 9440), the
customer sets `port:` explicitly — the facade never auto-switches the port and
never silently downgrades to plaintext.

## Rules

- **CCF-R001** | Discovery is deterministic. `--config <path>` selects the file
  explicitly. Otherwise discovery prefers `/etc/signals/config.yaml` then
  `./config.yaml`, then falls back to `/etc/signals/signals.yaml` then
  `./signals.yaml`. If both a `config.yaml` and a `signals.yaml` exist in the same
  discovery directory, loading fails loud naming both files (never a silent pick).
  Whether a loaded file is the facade or the advanced schema is decided by
  **content, not file name**: a document carrying a top-level `databases:` key is
  the facade; otherwise it is the advanced schema. The two schemas have disjoint
  top-level keys (facade `databases:` vs advanced `targets:`/`signals:`), so an
  advanced config that happens to be named `config.yaml` still loads correctly.
- **CCF-R002** | The facade parses `config.yaml` into the in-memory `Config`
  directly. No generated `signals.yaml` (or any resolved-config file) is written
  to disk at any point.
- **CCF-R003** | Each `databases[]` entry maps to one `TargetConfig`:
  `name→Name`, `engine→Engine`, `host→Host`, `port→Port` (engine default via
  ECONN-R001 when omitted), `database→DBName` (engine-aware per ECONN-R003),
  `username→User`. Engine must be a member of `SupportedEngines` or loading fails
  loud (EID-R002); engine is never inferred (ECONN-R004).
- **CCF-R004** | When a target sets no advanced auth field, its credential
  reference defaults to its `name`; an explicit `credential:` overrides the
  default. The facade maps the reference to the installer-provisioned
  `password_file` for that reference (path owned by #1016); it never embeds a
  secret value. When any advanced auth field is present, that auth method is used
  and the `credential:` default does not apply.
- **CCF-R005** | TLS resolution: `defaults.ca_file`, when set, is applied as every
  target's CA (`SSLRootCertFile`) unless the target supplies its own `ca_file`,
  which overrides it for that target. The facade always sets `sslmode: verify-full`
  and never sets a weak `sslmode` or disables certificate or hostname verification.
- **CCF-R008** | System-trust fallback (security-sensitive; delivered as a reviewed
  follow-up, see Traceability). When neither a global nor a per-target `ca_file` is
  supplied, the connection uses the host **system trust store** while still
  enforcing `verify-full` and hostname verification. Until that follow-up lands, a
  facade target with no resolvable CA fails loud via the existing
  `verify-full`-requires-CA validation (never silently insecure).
- **CCF-R006** | Strict, fail-loud parsing (extends CFG-R001): any unknown or
  misspelled field at any level of `config.yaml` is a hard error naming the
  offending key, and a missing required field (`export_directory`, or a
  database's `name`/`engine`/`host`/`username`) is a hard load error naming the
  target. Whether a `credential:` reference actually has a provisioned credential
  is verified by the installer (#1016) at provision time and fails loud at connect
  time if the credential file is unreadable (existing behavior) — the facade load
  itself only records the reference.
- **CCF-R007** | Opacity: no field in `config.yaml` names any container-internal
  path, port, uid/gid, volume, or the internal store. Those are managed by Signals
  and the installer, never by the customer.

## Invariants

- **INV-CCF-01** | No customer-facing field references a container internal
  (internal store path, `/data`, `/exports`, `/run/secrets`, listener address,
  uid/gid).
- **INV-CCF-02** | `config.yaml` never contains a secret value (no password, no
  key material).
- **INV-CCF-03** | The facade never writes a persistent file containing resolved
  configuration or resolved credentials.
- **INV-CCF-04** | The facade never weakens TLS below `verify-full` with hostname
  verification for any target (holds under CCF-R005 and the CCF-R008 follow-up
  alike).
- **INV-CCF-05** | The advanced `signals.yaml` path and its behavior are unchanged
  when no `config.yaml` is used.

## Behaviors

- **Given** a `config.yaml` with two `postgresql` targets and one `mysql` target,
  **when** the config loads, **then** three `TargetConfig`s resolve with ports
  5432/5432/3306, the MySQL target's `DBName` honored or empty (server-wide), each
  target's credential reference defaulting to its `name`, and each target's CA set
  from `defaults.ca_file`.
- **Given** `defaults.collection_interval` omitted, **when** the config loads,
  **then** the effective interval is 1h.
- **Given** a `mysql` target with no `database`, **when** the config loads and
  validates, **then** it is accepted (server-wide), `DBName` empty, never
  defaulted to `postgres`.
- **Given** a target with its own `ca_file` and a different `defaults.ca_file`,
  **when** the config loads, **then** that target uses its own CA and the others
  use the global default.
- **Given** neither a global nor a per-target `ca_file`, **when** the config loads,
  **then** the target connects using the system trust store with `verify-full`.
- **Given** a `clickhouse` target intended for native TLS, **when** the customer
  sets `port: 9440`, **then** the resolved port is 9440 (the facade honors it and
  does not substitute 9000).
- **Given** a `config.yaml` with an unknown field (e.g. `databases[].passwrod`),
  **when** the config loads, **then** loading fails loud naming the key.

## Failure conditions

| Trigger | Response |
|---------|----------|
| Unknown/misspelled field anywhere in `config.yaml` | Hard load error naming the key (CFG-R001 / CCF-R006). |
| `databases[]` entry missing `name`, `engine`, `host`, or `username` | Hard error naming the target and missing field. |
| PostgreSQL target with empty `database` | Hard error (ECONN-R003). |
| Unsupported `engine` value | Hard error (EID-R002); never downgraded to PostgreSQL. |
| Credential reference with no provisioned credential and no advanced auth | Hard error naming the target and the reference (CCF-R006). |
| Both `config.yaml` and `signals.yaml` present in the same discovery directory | Hard error naming both files (CCF-R001). |
| `export_directory` missing | Hard error (required). |

## Constraints

- The facade adds parse/translate only; it does not change connectors, collectors,
  or the persistence model.
- Resolved credentials and key material are never logged, exported, or persisted
  (reaffirms the existing credential invariants and SAR manifest invariants).

## Traceability

Acceptance: `specifications/customer-config-facade.acceptance.md`. Builds on
`engine-connection-defaults.md` (ECONN-R001/R003/R004), `config-strict-loading.md`
(CFG-R001), `engine-identity.md` (EID-R002), and Appendix B. The customer-facing
credential provisioning and the shared-storage permission model are specified in
`specifications/customer-install-mechanism.md` (#1016). Inherits all cross-cutting
decisions from epic #1014; does not restate them.
