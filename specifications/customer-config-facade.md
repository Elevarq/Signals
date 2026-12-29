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
- The explicit per-target `tls: false` opt-out (#1028): plaintext as a deliberate,
  warned, per-target customer decision — never a fallback, never a default.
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
export_max_files: 168                  # optional; per target, 0 or omitted keeps all ZIPs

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
    # tls: true                 # optional; default true (verify-full). An EXPLICIT
    #                           # `tls: false` makes this one target's connection
    #                           # UNENCRYPTED (permitted in every environment,
    #                           # logged as a security warning). Contradicts
    #                           # ca_file on the same target (hard error). There
    #                           # is no in-between mode (CCF-R009).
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
  loud (EID-R002). Engine is never inferred (ECONN-R004).
  Accept a decimal integer TCP port in 1–65535 or zero for the engine
  default. Reject fractions before integer conversion in planning and loading.
  Only an explicit YAML boolean false may select plaintext. Reject legacy
  string spellings such as `no` and `off` instead of coercing them to false.
- **CCF-R004** | When a target sets no advanced auth field, its credential
  reference defaults to its `name`; an explicit `credential:` overrides the
  default. The facade maps the reference to the installer-provisioned
  `password_file` for that reference (path owned by #1016); it never embeds a
  secret value. When any advanced auth field is present, that auth method is used
  even if an explicit reference is also present. Validate each raw target name
  and credential reference before joining paths, including unused references.
  Both are single filename tokens matching `[A-Za-z0-9._-]+`. Reject `.` and
  any occurrence of `..`. Report the field and target name or index on error.
- **CCF-R011** | `label` is the preferred spelling of the per-entry identity
  key (#1146): `databases[].label` and `databases[].name` are aliases for the
  SAME value — the Workbench-visible target identity (`TargetConfig.Name`) and
  the CCF-R004 default credential reference. Exactly one of the two MUST be
  set per entry: both together is a hard load error with a correction naming
  both keys ("set label, drop name"); neither is the existing missing-identity
  error. Existing `name:` configs keep loading unchanged (pinned packages stay
  compatible). The effective value is validated and deduplicated exactly as
  `name` (CCF-R003/R004 token rules; uniqueness across entries applies to the
  effective values regardless of which spelling each entry uses). Messages
  refer to the identity as the label, distinct from `database` (the connection
  database). NOTE: changing a label value changes the CCF-R004 default
  credential reference — an explicit `credential:` pins it.
- **CCF-R005** | TLS resolution: `defaults.ca_file`, when set, is applied as every
  target's CA (`SSLRootCertFile`) unless the target supplies its own `ca_file`,
  which overrides it for that target. The facade always sets `sslmode: verify-full`
  and never sets a weak `sslmode` or disables certificate or hostname verification.
- **CCF-R008** | System-trust fallback. When neither a global nor a per-target
  `ca_file` is supplied (`SSLRootCertFile` empty), the connection uses the host
  **system trust store** as the certificate root pool while still enforcing the
  configured verification mode in full — `verify-full`: chain AND hostname;
  `verify-ca`: chain — on every engine connect path (PostgreSQL via pgx,
  MySQL/MariaDB/SingleStore via the MySQL wire, ClickHouse native) and for the
  advanced `signals.yaml` schema alike. Only the SOURCE of the trust roots
  changes (explicit PEM file → system pool): no verification step is removed or
  weakened, `InsecureSkipVerify` is never set for the no-CA verify modes, and an
  explicitly configured CA keeps its existing behavior byte-identically,
  including fail-closed on a missing/unreadable/unparseable CA file. The
  production strong-TLS policy continues to reject every weak `sslmode` in
  `env=prod`; it accepts `verify-ca`/`verify-full` with no CA file as
  system-trust, in every environment.
- **CCF-R009** | Per-target TLS opt-out (#1028, owner decision 2026-12-14). Each
  `databases[]` entry accepts an optional boolean `tls`. Omitted or `true` is
  exactly the default posture (CCF-R005/CCF-R008: `sslmode=verify-full`, explicit
  CA or system trust). An explicit `tls: false` maps that one target to
  `sslmode=disable` — a genuinely unencrypted, non-TLS-negotiating connection on
  every engine — and is permitted in EVERY environment, including `env=prod`. The
  opt-out is carried on an internal marker set EXCLUSIVELY by the facade parser:
  the advanced `signals.yaml` schema cannot express it (strict decoding rejects
  the marker as an unknown field) and no environment variable sets it, so the
  facade `tls: false` alone is sufficient and the production rejection of weak
  modes for all non-opted-out configurations is unchanged. Every `tls: false`
  target produces a clear, NON-BLOCKING security warning (the ValidateStrict
  warning channel, logged by the daemon at startup and on every reload path).
  `tls: false` combined with a per-target `ca_file` OR with mTLS
  client-certificate auth (`auth_method: mtls` / `sslcert` / `sslkey` — the
  client certificate is presented inside the TLS handshake) on the SAME target
  is a fail-loud load error naming the target and `tls: false` (contradiction);
  a global `defaults.ca_file` is NOT a contradiction — it simply does not apply
  to the opted-out target, so mixed TLS and non-TLS targets coexist in one
  `config.yaml`. There is NO automatic fallback in either direction: a
  `tls: false` target never negotiates or upgrades to TLS, and a default
  (TLS) target pointed at a plaintext-only server FAILS loud — and no
  encrypted-but-unverified mode is expressible in `config.yaml` (`tls` is
  true → verify-full or false → plaintext; nothing in between exists).
- **CCF-R010** | Optional top-level `export_max_files` is a nonnegative decimal
  integer. Reject malformed or negative counts during planning and loading.
  Zero or omission leaves existing installations unlimited. The standalone
  sample selects 168 files. After each successful delivery keep the newest N
  ZIPs per target for this instance, counting repeat deliveries (#385).
  The standalone Compose file leaves this choice to the customer file.
  Explicit daemon environment overrides still take precedence (#1034).
- **CCF-R006** | Strict, fail-loud parsing (extends CFG-R001): any unknown or
  misspelled field at any level of `config.yaml` is a hard error naming the
  offending key. Accept exactly one YAML document and reject a second document,
  malformed trailing input or advanced schema keys in the facade.
  Do not echo invalid scalar values from the YAML decoder.
  A missing required field (`export_directory`, or a
  database's `name`/`engine`/`host`/`username`) is a hard load error naming the
  target. Whether a `credential:` reference actually has a provisioned credential
  is verified by the installer (#1016) at provision time and fails loud at connect
  time if the credential file is unreadable (existing behavior) — the facade load
  itself only records the reference.
- **CCF-R007** | Opacity: no field in `config.yaml` names any container-internal
  path, port, uid/gid, volume, or the internal store. Those are managed by Signals
  and the installer, never by the customer. The writable exchange must remain
  separate from the private store, credentials, configuration tree and CA
  inputs. A CA may live in the configuration tree but must not shadow either
  configuration file, the store or credentials. Check equal, ancestor and
  descendant paths after lexical cleanup, including the image's `/var/run`
  alias for `/run`. The advanced schema is unaffected.

## Invariants

- **INV-CCF-01** | No customer-facing field references a container internal
  (internal store path, `/data`, `/exports`, `/run/secrets`, listener address,
  uid/gid).
- **INV-CCF-02** | `config.yaml` never contains a secret value (no password, no
  key material).
- **INV-CCF-03** | The facade never writes a persistent file containing resolved
  configuration or resolved credentials.
- **INV-CCF-04** | Secure by default: every facade target resolves
  `sslmode=verify-full` with full certificate-chain AND hostname verification
  (explicit CA per CCF-R005 or system trust per CCF-R008). The ONLY expressible
  departure is the explicit per-target `tls: false` opt-out (CCF-R009), which
  yields a plaintext connection accompanied by a logged security warning. No
  automatic fallback exists between TLS and plaintext in either direction, and
  no encrypted-but-unverified mode (no `require`/`verify-ca`-style setting, no
  disabled hostname check) is expressible in `config.yaml`.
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
- **Given** neither a global nor a per-target `ca_file`, **when** the config loads
  and validates (including `env=prod`), **then** every target resolves
  `sslmode=verify-full` with an empty `SSLRootCertFile`, validation accepts it,
  and the connection verifies the full chain against the host system trust store
  plus the hostname — `InsecureSkipVerify` is never set (CCF-R008).
- **Given** a `clickhouse` target intended for native TLS, **when** the customer
  sets `port: 9440`, **then** the resolved port is 9440 (the facade honors it and
  does not substitute 9000).
- **Given** a `config.yaml` with an unknown field (e.g. `databases[].passwrod`),
  **when** the config loads, **then** loading fails loud naming the key.
- **Given** a `config.yaml` with `defaults.ca_file` and three targets — one with
  `tls: false`, one with `tls` omitted, one with `tls: true` — **when** the config
  loads and validates (including `env=prod`), **then** the opted-out target
  resolves `sslmode=disable` with an empty `SSLRootCertFile` and the internal
  opt-out marker set, the other two resolve `sslmode=verify-full` with the global
  CA, validation ACCEPTS the config in every environment, and exactly one
  non-blocking security warning names the opted-out target (CCF-R009).
- **Given** a target with `tls: false` AND its own `ca_file`, **when** the config
  loads, **then** loading fails loud naming the target and the contradiction
  (CCF-R009).
- **Given** a `tls: false` target, **when** the connection is opened, **then** the
  engine path is genuinely plaintext — no TLS negotiation is attempted and no
  opportunistic upgrade occurs; **and given** a default (TLS) target pointed at a
  plaintext-only server, **when** the connection is opened, **then** it fails
  loud — never a silent downgrade (CCF-R009, INV-CCF-04).
- **Given** an advanced `signals.yaml` attempting to set the opt-out marker
  (`tls_explicitly_disabled:` on a target), **when** the config loads, **then**
  strict decoding rejects it as an unknown field, and an advanced-schema
  `sslmode: disable` target without the facade marker is still rejected in
  `env=prod` (CCF-R009 scope; the prod weak-TLS policy is unchanged).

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
| `tls: false` and `ca_file` on the same target | Hard load error naming the target — contradictory intent (CCF-R009). |
| Default (TLS) target against a plaintext-only server | Connect-time failure recorded as a failed collection — never a plaintext downgrade (CCF-R009). |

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
