# Secret-provider acceptance — required test infrastructure (#910)

The staged qualification runs the live secret-provider acceptance with
`SIGNALS_REQUIRE_SECRET_STORE=1`, so a provider whose backend is unreachable is
**NOT VERIFIED** (fatal), never a silent skip-as-pass
(`internal/collector/credprovider_secret_live_test.go`). This records the exact,
least-privilege infrastructure each of the four implemented providers needs so
that acceptance can reach VERIFIED, and what is reusable vs. must be provisioned.

## Security rules (mandatory for all four)
- **Dedicated least-privilege test identity** per provider — read access to the
  ONE synthetic secret only; never an administrative or broadly-scoped identity.
- **Synthetic secret only** — a throwaway value (e.g. a monitoring-role password
  for a disposable test database). **Never a production credential.**
- **Workload identity, no static keys** — GitHub Actions OIDC → cloud role
  assumption (AWS IRSA/OIDC, Azure workload identity/OIDC, GCP WIF). No long-lived
  keys in secrets, logs, issues, or test artifacts.
- **No secret exposure** — the collector redacts resolved secrets
  (`SecretStoreGuidance` / redaction tests); the acceptance asserts the resolved
  value never appears in daemon logs, export evidence, or CI output.

## Per-provider requirements
| Provider | Backend ref (`SIGNALS_TEST_SECRET_REF`) | Least-priv identity grant (scoped to the one secret) | Synthetic secret | Infra |
|---|---|---|---|---|
| **AWS Secrets Manager** | `arn:aws:secretsmanager:<region>:<acct>:secret:signals-qual/monitor-*` | `secretsmanager:GetSecretValue` on that ARN only (+ `kms:Decrypt` on its CMK if customer-managed) | monitoring-role password for a disposable RDS/pg | **Existing Elevarq AWS** — add a scoped policy + synthetic secret; assume role via GitHub OIDC |
| **AWS SSM Parameter Store** | `arn:aws:ssm:<region>:<acct>:parameter/signals-qual/monitor` | `ssm:GetParameter` on that parameter + `kms:Decrypt` on the SecureString CMK | SecureString monitoring password | **Existing Elevarq AWS** — same account; scoped policy + synthetic SecureString |
| **Azure Key Vault** | `https://<vault>.vault.azure.net/secrets/signals-qual-monitor` | Key Vault RBAC `Key Vault Secrets User` scoped to the one secret (or an access policy: `get` only) | synthetic monitoring password | **Provision** a minimal test Key Vault (Elevarq Azure tenant — `deploy/azure` indicates presence) + a federated workload identity for GitHub OIDC |
| **GCP Secret Manager** | `projects/<proj>/secrets/signals-qual-monitor/versions/latest` | `roles/secretmanager.secretAccessor` on that secret only | synthetic monitoring password | **Provision** a secret in an Elevarq GCP test project (`deploy/gcp` indicates presence) + Workload Identity Federation for GitHub OIDC |

## Reusable vs. provision
- **Reusable now (existing Elevarq AWS):** AWS Secrets Manager + AWS SSM — one
  synthetic secret each + a scoped read-only policy + a GitHub-OIDC role.
- **Requires provisioning:** Azure Key Vault + GCP Secret Manager — a minimal
  test vault/secret + a federated workload identity each (Elevarq already has
  Azure/GCP deploy paths, so tenant/project exist; the test vault/secret + WIF are
  the net-new, minimal, least-priv additions).

## Staged-run wiring
The `release-staged.yml` qualify job sets `SIGNALS_REQUIRE_SECRET_STORE=1` and,
per provider, `SIGNALS_INTEGRATION_LIVE=1` + `SIGNALS_TEST_SECRET_REF` (the ARN/URI
above) + the target host/dbname/user/sslrootcert of the disposable DB. Absent any
provider's infra, that provider's leg is **NOT VERIFIED** (fatal) — the acceptance
never reports a provider PASS it did not actually exercise. Provider live infra is
an owner/infra decision to provision; until then the four providers are
SOURCE-VERIFIED (unit: `TestInferSecretBackendShapes` + the credprovider tests)
but NOT artifact-VERIFIED.
