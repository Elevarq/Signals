# Helm Chart Multiple Targets — Specification

## Status

ACTIVE

## Purpose

The Signals Helm chart renders a single PostgreSQL target (`.Values.target`)
into the mounted `signals.yaml` ConfigMap. The collector engine already
supports monitoring many databases from one daemon (`signals.yaml`
`targets:` list; `max_concurrent_targets`), but the chart cannot express
it, so a Helm/EKS (including AWS Marketplace) install can point Signals at
only one database.

This specification adds an optional `.Values.targets` list so one chart
install can monitor multiple databases, without changing the behaviour of
existing single-target installs.

## Interfaces

Input: `.Values.targets` — an optional array. Each item mirrors the
`.Values.target` field surface:

| values key | rendered `signals.yaml` key | notes |
|------------|-----------------------------|-------|
| `name` | `name` | required, identifies the target |
| `host` | `host` | required, enables the entry |
| `engine` | `engine` | optional; empty = `postgresql`; one of `SupportedEngines` (#976) |
| `port` | `port` | engine-aware default (5432 PostgreSQL / 3306 MySQL-wire / 9000 ClickHouse) |
| `dbname` | `dbname` | default `postgres` for PostgreSQL only; omitted for non-PostgreSQL engines |
| `user` | `user` | default `signals` |
| `sslmode` | `sslmode` | default `prefer` |
| `sslRootCertFile` | `sslrootcert_file` | path only |
| `authMethod` | `auth_method` | `aws_rds_iam`/`azure_entra`/`gcp_cloudsql_iam`/`secret_store`/`mtls` |
| `region` | `region` | |
| `azureClientId` | `azure_client_id` | |
| `gcpImpersonateServiceAccount` | `gcp_impersonate_service_account` | |
| `secretRef` | `secret_ref` | reference, not a secret |
| `secretJsonKey` | `secret_json_key` | secret_store: JSON key holding the password |
| `maxCacheTtl` | `max_cache_ttl` | secret_store: secret-cache upper bound (duration) |
| `sslCertFile` | `sslcert` | mtls path |
| `sslKeyFile` | `sslkey` | mtls path (unencrypted; encrypted keys unsupported, #654) |
| `passwordFile` | `password_file` | path to a mounted password file |
| `passwordEnv` | `password_env` | name of an env var (user-provided via `extraEnv`) |
| `pgpassFile` | `pgpass_file` | path to a mounted pgpass-format file |
| `enabled` | `enabled` | render `enabled: false` to disable a target (default: enabled) |
| `collectors` | `collectors` | per-target sensitivity profile (`profile`/`include`/`exclude`, R098) |

Output: the `signals.yaml` ConfigMap `targets:` list.

## Rules

- HMT-R001: When `.Values.targets` is a non-empty list, the ConfigMap MUST
  render one `targets:` entry per item, in list order.
- HMT-R002: For each item, required fields (`name`, `host`, `port`,
  `dbname`, `user`, `sslmode`) MUST always render; every optional field
  above MUST render only when set, mapped to the `signals.yaml` key in the
  table.
- HMT-R003: When both `.Values.target.host` and `.Values.targets` are set,
  the single `default` target renders first, followed by the list entries.
- HMT-R006: Password authentication for list items uses `passwordFile` /
  `passwordEnv` only. The chart-managed `target.passwordSecretName` ->
  `PG_PASSWORD` Secret injection remains scoped to the single `.Values.target`
  block (one managed password env per install); multi-target password auth
  supplies its own env/volume via `extraEnv` / `extraVolumes`.
- HMT-R007: `values.schema.json` MUST declare `targets` as an array of typed
  target objects (`name` + `host` required per item; `mtls` requires
  `sslCertFile` + `sslKeyFile`) so the Amazon EKS add-on configuration schema
  exposes the multi-target surface (parity with
  [`marketplace-eks-addon-delivery`](marketplace-eks-addon-delivery.md)).
- HMT-R008 (#976): Both the single `.Values.target` block and every
  `.Values.targets[]` item MUST render the per-target `engine` when set,
  mapped to the `signals.yaml` `engine` key. An empty/omitted engine renders
  no `engine` key (the daemon's `EffectiveEngine` defaults it to
  `postgresql`, INV-HMT-03). The same shared render path serves both surfaces
  so no supported per-target field can be dropped from one but not the other.
- HMT-R009 (#976): When `port` is unset, the rendered port MUST be the
  engine-aware default from `DefaultPortForEngine` (5432 PostgreSQL / 3306
  mysql, mariadb, singlestore / 9000 clickhouse). When `dbname` is unset, the
  `postgres` default MUST render ONLY for PostgreSQL (empty/`postgresql`
  engine); a non-PostgreSQL target MUST render no `dbname` key (ECONN-R002 —
  it monitors server-wide and never borrows the PostgreSQL `postgres`
  database). An explicitly set `port`/`dbname` always wins.
- HMT-R010 (#976, false/0/empty preservation): An explicitly-set
  semantically-valid `false` / `0` / `""` MUST survive into the rendered
  `signals.yaml` verbatim and MUST NOT be dropped or overridden by a chart
  default or Helm truthiness. Concretely: `enabled: false` MUST render
  `enabled: false` (never omitted or defaulted to `true`); an explicit
  non-default `port` MUST render verbatim (not replaced by the engine default);
  an explicit `dbname: ""` on a PostgreSQL target MUST render `dbname: ""` and
  MUST NOT be overridden to the `postgres` default (it is the operator's
  opt-out of an implicit database); an explicit `user`/`sslmode` MUST render as
  set. The render path MUST branch on field PRESENCE (`hasKey`), not on
  truthiness, for every field whose valid value space includes a falsy value.
  A `port: 0` is schema-invalid (`minimum: 1`) and fails render — there is no
  valid-zero port case.
- HMT-R011 (#978, enforced acceptance — no hollow gate): the heterogeneous
  runtime acceptance (a real helm install of a 2× PostgreSQL + 1× MySQL config
  that proves all three targets collect with their configured engine) MUST be a
  MANDATORY gate at BOTH authorization points, and a failed, cancelled, skipped
  or missing result MUST block the operation:
  (a) **pre-merge** — the `helm-heterogeneous-runtime` job MUST be in
  `ci-gate.needs` AND its result MUST be aggregated by the terminal gate (the
  gate fails on any non-`success` result); more generally EVERY `ci-gate`
  dependency MUST be aggregated, so no acceptance job can run green yet fail to
  block a merge;
  (b) **release** — `qualify-candidate.yml` MUST list `G_HELM_HET` in
  `MANDATORY_GATES`, run it against the candidate image AND chart bound by their
  immutable digests (chart pulled by OCI digest), and the fail-closed aggregator
  MUST reject (`all_mandatory_satisfied=false`) when `G_HELM_HET` evidence is
  missing or failed, which the promotion consumer refuses. The release gate MUST
  reuse the same runtime harness as the pre-merge gate (no divergent
  implementation).
  For FC-HMT-ENGINE require a render error naming the engine field.
  For FC-HMT-UNKNOWN-FIELD and FC-HMT-AUTH-TLS, run the approved daemon
  in isolated one-shot pods. Require exit code 1 and the specific loader
  or TLS error from the terminated container. Infrastructure failure,
  an elapsed deadline or unrelated validation must fail the gate.
  `helm-runtime-proof-test.sh` exercises these checks offline.

- HMT-R012 (#477, Ops #94): The packaged chart version and appVersion
  must match the complete release version, including any prerelease suffix.
  An empty image.tag selects appVersion. Explicit image references remain
  supported. TestChartVersionLockstep and TestPackagedImage exercise source
  values and a newly versioned archive. The HMT-R011 release run must use
  the digest-pulled archive without a tag override. Verify the public default
  render and the running container identity against the approved image.
  Only private registry access may be supplied separately. Exercise the
  chart's documented restricted install under AC-NPE-05.

## Invariants

- INV-HMT-01: **Back-compat / byte stability.** When `.Values.targets` is
  empty or unset and `.Values.target.host` is set, the rendered `signals.yaml`
  is byte-for-byte identical to the pre-change single-target output (one
  `default` entry).
- INV-HMT-02: No credential contents ever enter values or the ConfigMap —
  only filesystem paths, cloud references, and env-var names (same guarantee
  as the single `target` block).
- INV-HMT-03 (#976): The chart NEVER silently downgrades an engine. A target's
  engine is rendered verbatim (or omitted when empty, meaning PostgreSQL); a
  value outside `SupportedEngines` fails rendering (see Failure conditions)
  rather than defaulting to PostgreSQL.

## Failure conditions

- A `targets` item missing `name` or `host`, or an `mtls` item missing
  `sslCertFile`/`sslKeyFile`, MUST fail `helm template` schema validation
  (fail-closed) rather than render an unusable target.
- FC-HMT-ENGINE (#976): A target `engine` value outside `SupportedEngines`
  (`postgresql`, `singlestore`, `mysql`, `mariadb`, `clickhouse`) MUST fail
  `helm template` — enforced by both the `values.schema.json` enum and a
  template `fail` guard — never silently defaulting to PostgreSQL (INV-HMT-03,
  EID-R002).
- FC-HMT-UNKNOWN-FIELD (#976): A target field name that is not in the
  authoritative loader key set (an unsupported/misspelled/denylisted key)
  reaching the rendered `signals.yaml` MUST be rejected by the daemon loader
  (`config.Load`, CFG-R001 strict `KnownFields`) with an error naming the
  offending key — never silently ignored. The chart templates emit only known
  keys; this guards the loader contract the chart relies on.
- FC-HMT-AUTH-TLS (#976): An incompatible auth/TLS combination — a
  token/secret auth method (`aws_rds_iam`/`azure_entra`/`gcp_cloudsql_iam`/
  `secret_store`/`mtls`) with an `sslmode` weaker than `verify-full` (FC006) —
  MUST be a hard `ValidateStrict` error, never silently accepted or downgraded.
  This is a runtime rejection (the chart renders the operator's values
  faithfully; the daemon validates them on load).

## Constraints

- HMT-R005: When neither `.Values.target.host` nor `.Values.targets` is set,
  no `targets:` key is emitted (unchanged).
- The list is additive to the existing chart surface; no existing value
  changes meaning.

## Backward compatibility

- Existing installs that set only `.Values.target` are unaffected
  (INV-HMT-01; HMT-R005 preserves the empty case). `.Values.targets` defaults
  to `[]`.

## Appendix A — Complete per-target field-by-field mapping (#976, inventory #908)

Authoritative per-target field inventory for BOTH the single `.Values.target`
block and every `.Values.targets[]` item. The authoritative source of supported
target fields is `internal/config/config.go` `TargetConfig` (its `yaml:` tags
are the loader's known-key set; the full configuration-parameter inventory is
`features/signals/appendix-b-configuration-schema.md`, drift-guarded by
`TestConfig_ParameterInventoryDocumented`). Every supported field is rendered by
the single shared `templates/_target.tpl` `signals.target.render` helper, so the
two surfaces cannot diverge. "Chart key" is the camelCase `values.yaml` key;
"signals.yaml key" is what the helper renders; "schema" is the
`values.schema.json` constraint; "test" is the render/seam assertion.

| Chart key (values) | signals.yaml key | Supported via chart | Default (when unset) | Schema / validation | Render assertion |
|--------------------|------------------|---------------------|----------------------|---------------------|------------------|
| `name` | `name` | yes | single target: `default`; list item: required | list: `required`, `minLength:1` | multi-target render tests; `- name: default` |
| `host` | `host` | yes | none (enables the entry) | list: `required`, `minLength:1`; single: enables render when set | all render tests |
| `engine` | `engine` | yes | omitted = `postgresql` (EffectiveEngine) | enum `["",postgresql,singlestore,mysql,mariadb,clickhouse]` + template `fail` | `TestHelm_*EngineRendered`, `*HeterogeneousEngines`, `*UnsupportedEngineFailsRender` |
| `port` | `port` | yes | engine-aware: 5432 PG / 3306 MySQL-wire / 9000 ClickHouse (`DefaultPortForEngine`) | integer `1..65535` | `TestHelm_Target_ExplicitPortPreserved`; render selftest port checks |
| `dbname` | `dbname` | yes | `postgres` for PostgreSQL only; omitted for non-PG | string | `TestHelm_Target_ExplicitEmptyDbnamePreservedOnPostgres`; ECONN-R002 checks |
| `user` | `user` | yes | `signals` | string | present in every rendered block |
| `sslmode` | `sslmode` | yes | `prefer` | enum (disable/allow/prefer/require/verify-ca/verify-full) | render tests |
| `sslRootCertFile` | `sslrootcert_file` | yes | omitted | string (path) | `*RendersEachEntry`; render selftest pg1 |
| `authMethod` | `auth_method` | yes | omitted = `password` | enum (""/aws_rds_iam/azure_entra/gcp_cloudsql_iam/secret_store/mtls) | `*RendersEachEntry`, `*HeterogeneousEngines` |
| `region` | `region` | yes | omitted | string | `*RendersEachEntry` |
| `azureClientId` | `azure_client_id` | yes | omitted | string | rendered via `with`; passwordless-auth tests |
| `gcpImpersonateServiceAccount` | `gcp_impersonate_service_account` | yes | omitted | string | rendered via `with`; passwordless-auth tests |
| `secretRef` | `secret_ref` | yes | omitted | string (reference, not a secret) | `*RendersEachEntry`, `*HeterogeneousEngines` |
| `secretJsonKey` | `secret_json_key` | yes | omitted | string | `*HeterogeneousEngines`; render selftest |
| `maxCacheTtl` | `max_cache_ttl` | yes | omitted | string (duration) | `*HeterogeneousEngines`; render selftest |
| `sslCertFile` | `sslcert` | yes | omitted | string (path); required+`minLength:1` when `authMethod:mtls` | mtls render tests |
| `sslKeyFile` | `sslkey` | yes | omitted | string (path, unencrypted #654); required when mtls | mtls render tests |
| `passwordFile` | `password_file` | yes | omitted | string (path) | `*PasswordFileAndEnv` |
| `passwordEnv` | `password_env` | yes | omitted (single target: `PG_PASSWORD` when `passwordSecretName` set) | string (env var name) | `*PasswordFileAndEnv` |
| `pgpassFile` | `pgpass_file` | yes | omitted | string (path) | render selftest / seam |
| `enabled` | `enabled` | yes | omitted = daemon default `true`; renders ONLY `enabled: false` | boolean | `TestHelm_Target_EnabledFalsePreserved`; seam round-trip |
| `collectors.profile` | `collectors.profile` | yes | omitted = inherit daemon-wide | enum (""/default/restricted/custom) | render path (`with`); R098 |
| `collectors.include` | `collectors.include` | yes | omitted | array of strings | render path |
| `collectors.exclude` | `collectors.exclude` | yes | omitted | array of strings | render path |

Single-target-ONLY chart conveniences (not `targets[]` fields; HMT-R006): the
chart-managed `passwordSecretName` + `passwordSecretKey` inject the password as
`PG_PASSWORD` for the single `target` and render `password_env: PG_PASSWORD`. A
`targets[]` entry supplies its own password via `passwordEnv`/`passwordFile`/
`pgpassFile` + `extraEnv`/`extraVolumes`.

### Intentional exclusions (per-target loader fields NOT surfaced as chart keys)

| Loader field (`config.go`) | Why excluded |
|----------------------------|--------------|
| none | Every `TargetConfig` YAML-tagged field is surfaced. The `MaxCacheTTL`/`Port`-style computed/`yaml:"-"` fields are env-only or derived and carry no YAML key, so they are not chart-mappable by construction. |

The reconciliation guarantee: the `values.schema.json` `target`/`targets[].items`
property sets, the `values.yaml` documented keys, this table, the `_target.tpl`
render path, and `config.go` `TargetConfig` all enumerate the SAME field set.
`TestConfig_ParameterInventoryDocumented` guards the loader-vs-inventory side;
the render/seam tests guard the chart-vs-loader side.
