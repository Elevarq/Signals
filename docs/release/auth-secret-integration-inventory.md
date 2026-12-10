# Authentication / identity / secret-integration inventory

Authoritative inventory of Signals' auth, identity, TLS and external
secret-management integrations, for the single-YAML configuration principle.
**Implemented vs proposed is explicit. Nothing here changes the Beta4 schema;
the named-provider architecture (§4) is a PROPOSAL for review — no parameter
names are invented or committed, and no breaking change is made, pending
approval.** All implemented integrations are already configured entirely in
`signals.yaml` (per target) today, governed by existing specs.

## 1. Implemented integrations (in Beta4, source-tested)

All configured per target in `signals.yaml` via `auth_method` + per-method
fields (schema: `features/signals/appendix-b-configuration-schema.md`). No
separate registration command and no mandatory env var is required to activate
any of them; external infra provisioning (IAM roles, IdP app registration, vault
access policy) is a prerequisite, not Signals configuration.

| Integration | `auth_method` | Config fields (existing) | Credential lifecycle | Spec |
|---|---|---|---|---|
| Password (file/env/pgpass) | `password` (default) | `password_file` \| `password_env` \| `pgpass_file` | static; re-read per connection | SIGNALS-R029 |
| AWS RDS/Aurora IAM | `aws_rds_iam` | `region` (+ instance/IRSA identity) | short-lived IAM token minted at connect; no stored password | `credential-provider-aws-rds-iam.md` (INV001–003) |
| Azure Entra (AD) | `azure_entra` | `azure_client_id` (workload identity) | Entra access token, refreshed; `verify-full` | `credential-provider-azure-entra.md` |
| GCP Cloud SQL IAM | `gcp_cloudsql_iam` | `gcp_impersonate_service_account` | GCP IAM token; ADC/workload identity | `credential-provider-gcp-cloudsql-iam.md` |
| External secret store | `secret_store` | `secret_ref` (URI → backend), `secret_json_key`, `max_cache_ttl` | fetched from the store, cached ≤ `max_cache_ttl`, renewed on TTL/lease | `credential-provider-secret-store.md` (FC-SECRET-001..007) |
| Mutual TLS | `mtls` | `sslcert`, `sslkey`, `sslrootcert_file`, `sslmode: verify-full` | client cert/key from mounted files | `credential-provider-mtls.md` |
| TLS (server verification) | any | `sslmode`, `sslrootcert_file` | CA file; `verify-full`/`verify-ca` | SAR / ValidateProdTLS |

**`secret_store` backends** (inferred from the `secret_ref` URI, `secretref.go`):
AWS Secrets Manager, AWS SSM Parameter Store, Azure Key Vault, GCP Secret
Manager. Workload/managed identity (IRSA, Azure workload identity, GCP ADC) is
the credential path for all of the above — preferred over embedded long-lived
credentials (SIGNALS-AUTH-SECRET-NFR00x).

Lifecycle behaviours already specified + source-tested (per the credential-provider
specs): provider initialization, config validation, credential retrieval,
rotation/renewal, token expiration, provider unavailability + recovery,
**per-target failure isolation** (one target's auth failure does not stop
others — SIGNALS-R033), secret redaction in all output, and restart behaviour.

## 2. NOT implemented — PROPOSED / future (MUST NOT enter Beta4)

- **HashiCorp Vault** — no backend exists (`secretref.go` has only AWS SM / AWS
  SSM / Azure KV / GCP SM). The word "vault" in `config.go` is generic for "the
  secret store," not HashiCorp Vault. PROPOSED.
- **OIDC / SAML / SSO for administration** — not implemented. External
  authenticated administration today is **API bearer token** (SIGNALS-R010/R011),
  not an IdP integration. PROPOSED.
- **Named reusable provider definitions** (§4) — not implemented; each target
  carries its own auth fields inline today. PROPOSED.

## 3. Air-gapped / local compatibility

Password (file/env/pgpass), mTLS, and TLS-with-CA-file require no external
network and work air-gapped. The cloud IAM / secret-store methods require
reachability to the respective cloud endpoint and are not air-gap-compatible by
nature — documented, not a defect.

## 4. PROPOSED architecture — named reusable providers (REVIEW REQUIRED)

Goal: let multiple targets reference one provider definition without repeating
its fields (e.g. three targets sharing one `secret_store` region/backend). This
is a **proposal**, not a Beta4 change. Concrete field/section names are
deliberately left open for the reviewer/owner to decide — this document does not
invent or commit any schema. Constraints the design must honour:

- Backward compatible: existing per-target inline auth keeps working (no breaking
  change). A target may either inline its auth or reference a named provider.
- Reusable: a provider is defined once and referenced by ≥1 targets.
- No new activation step: referencing a provider is pure YAML; no registration
  command, no mandatory env var.
- Strict (CFG-R001): unknown provider fields / dangling provider references fail
  loud.
- Prefer credential references + workload identity over embedded secrets.

Define + test (as part of the approved design): provider initialization, config
validation, credential retrieval, rotation/renewal, token expiration, provider
unavailability + recovery, per-target failure isolation, secret redaction,
restart/upgrade behaviour, and air-gap compatibility — reusing the existing
credential-provider acceptance suite where it already covers the behaviour.

## 4a. TLS transport (`sslmode`) semantics across engines

TLS **transport** is configured per target with `sslmode` + `sslrootcert_file`
(PostgreSQL-style), independent of the `auth_method` (identity) axis above. The
sslmode vocabulary and effective verification differ by engine driver:

| sslmode | PostgreSQL (pgx / libpq) | MySQL / MariaDB / SingleStore (mysql-wire) | ClickHouse (native) |
|---|---|---|---|
| `disable` / empty | plaintext (libpq default is `prefer`) | plaintext | plaintext (nil `*tls.Config`) |
| `allow` / `prefer` | opportunistic, no verification | n/a (mapped to skip-verify) | n/a (unknown → hard error) |
| `require` | encrypt, **no** server-identity verification | encrypt, **no** verification (driver `skip-verify`) | encrypt, **no** verification (`InsecureSkipVerify`; see **SEC-EX-001**) |
| `verify-ca` | chain verified, hostname not checked | chain verified via `dbtls` `VerifyPeerCertificate`, hostname skipped | chain verified via `dbtls`, hostname skipped (CCH-R002) |
| `verify-full` | chain + hostname verified | chain + hostname verified (`dbtls`) | chain + hostname verified (CCH-R001) |
| unknown value | libpq error | hard error | hard error (CCH-R003) |

Cross-engine invariants:

- **`require` encrypts but does not authenticate the server** — it is
  MITM-susceptible on every engine, by design (PostgreSQL parity). For
  production use **`verify-full`** (or `verify-ca`) with a CA bundle in
  `sslrootcert_file`.
- **Production TLS floor is engine-agnostic.** `config.ValidateProdTLS` rejects
  `disable`/`allow`/`prefer`/`require` for **every** enabled target in `prod`
  and does not permit `SIGNALS_ALLOW_INSECURE_PG_TLS`; only `verify-ca` /
  `verify-full` (with a CA) are accepted. Weaker modes are reachable only in
  `dev`/`lab` behind the explicit `SIGNALS_ALLOW_INSECURE_PG_TLS=true` override.
- **No silent downgrade** (INV-CCH-01 / SCH / PG path): a TLS-required mode
  never falls back to plaintext or to an unverified connection; a verify mode
  with unusable CA material fails closed.
- The ClickHouse `require` branch is recorded as the narrowly-scoped,
  owner-accepted security exception **SEC-EX-001** in
  `docs/release/security-exceptions.md` (CodeQL `go/disabled-certificate-check`,
  dismissed by-design, rule still enabled repo-wide).

Mutual-TLS *client* identity (`auth_method: mtls`, with `sslcert`/`sslkey`) is a
separate, identity-axis integration (§1) and composes with the `verify-*`
transport modes above.

## 5. Deploy-path artifact audit (#4) — advertised vs historical

- **Canonical, beta.4-correct:** `examples/docker-compose*.yml` + `deploy/helm/signals` (`2.0.0-beta.4`).
- **Alternate cloud IaC (functional, NOT linked from the beta.4 install docs):**
  `deploy/aws|azure|gcp` (terraform/CloudFormation/bicep) pin a **stale default
  image** (`1.0.2` / `1.5.1`). These install an obsolete artifact for anyone who
  does not override `image_uri`. **Owner/release decision required:** whether
  these cloud IaC defaults should track the latest GA or the beta.4 prerelease
  (defaulting cloud IaC to a prerelease is a release-strategy choice) — not
  changed unilaterally.
- **Historical (leave as-is):** `deploy/controlplane/signals/versions/1.0.0/`
  is a version-pinned snapshot of the 1.0.0 control-plane chart (`1.3.0` image);
  a historical artifact, not a current install path — do not rewrite.
