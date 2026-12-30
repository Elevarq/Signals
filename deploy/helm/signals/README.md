# signals Helm chart

Deploys the signals collector. The collector reads its database targets
from the mounted `signals.yaml` ConfigMap. Set `target.host` to render a
single target; leave it empty and no target block is emitted. To monitor
**several databases** from one install, add a `targets:` list (see below) —
it renders in addition to the single `target`.

Each target has an `engine` (default `postgresql`; also `mysql`, `mariadb`,
`singlestore`, `clickhouse`). A single install can collect from a
**heterogeneous** mix of engines (#976) — e.g. two PostgreSQL databases and a
MySQL database in one `targets:` list. `engine` drives the default connection
port (5432 PostgreSQL / 3306 MySQL-wire / 9000 ClickHouse) and, for PostgreSQL
only, the default `postgres` dbname; a non-PostgreSQL target monitors
server-wide and carries no implicit database. An unsupported `engine` value
fails `helm template` rather than silently defaulting to PostgreSQL.

> Cloud-side setup (DB roles, IAM bindings, CA bundles) lives in
> [`docs/database-connections.md`](../../../docs/database-connections.md).
> This README covers only the Helm wiring.

## Restricted installation with PostgreSQL and MySQL

The packaged chart uses its full `appVersion` as the image tag. Leave
`image.tag` empty to follow the release. Changing `image.repository` for
a private mirror preserves this default. An explicit tag takes precedence.

The supplied `restricted-values.yaml` example uses a cluster with a default
storage class and a CNI that enforces NetworkPolicy. In the chosen namespace
provide PostgreSQL service `pg` (databases `postgres` and `analytics`) and
MySQL service `mysql`, both with TLS certificates for these DNS names and
read-only monitoring accounts named `signals`. Create Secrets `pg-secret`
and `my-secret` with key `password`, a strong `signals-api` Secret with key
`token`, and a `db-ca` ConfigMap containing the trusted CA bundle as `ca.crt`.

Set `chart` to the verified chart archive and `ns` to the namespace. Set
`db_cidrs` and `dns_cidrs` to comma-separated lists of the database and DNS
destinations seen by your CNI. Include the relevant service and backend
addresses if the cluster translates service IPs. Use stable, narrow ranges
for rescheduled pods. For a private mirror, put only `image.repository`
in a separate values file and append `-f mirror.yaml` to the install.

```bash
tar -xOf "$chart" signals/restricted-values.yaml > restricted-values.yaml
helm install signals "$chart" -n "$ns" --wait --timeout 240s \
  -f restricted-values.yaml \
  --set "networkPolicy.targetCIDRs={$db_cidrs}" \
  --set "networkPolicy.kubeDNS={$dns_cidrs}"
```

The policy allows database TCP ports 5432 and 3306 for this example.
Explicit target ports replace the corresponding engine defaults. Disabled
targets and a primary target without a host add no ports. With no active
targets, the database rule is omitted. DNS and additional operator rules
remain independent. The example allows no inbound API clients. Check
collection from the pod with `kubectl -n "$ns" exec deploy/signals-signals
-- signalsctl status`.

## Multiple databases (`targets:` list)

`target` (singular) configures one database. To monitor more than one
from a single Signals install, add a `targets:` list; every entry is
rendered into `signals.yaml` alongside the single `target` (if set).
Each item mirrors the `target` fields — `name` and `host` are required;
`engine` defaults to `postgresql`, `user`/`sslmode` default to
`signals`/`prefer`, and `port`/`dbname` take engine-aware defaults when
unset (see above).

A chart default fills a field only when you leave it UNSET. An explicitly
set value always wins and is rendered verbatim — including the falsy ones:
`enabled: false` renders `enabled: false` (the target is defined but not
collected), and an explicit `dbname: ""` on a PostgreSQL target keeps it
server-wide (it is NOT replaced by the `postgres` default). The complete,
authoritative per-field mapping (chart key -> `signals.yaml` key, default,
validation) is in `specifications/helm_multi_target.md`, Appendix A.

```yaml
# One install, three databases — a heterogeneous mix (#976).
target:
  host: primary.example.com        # the single "default" target (optional, PostgreSQL)
  authMethod: aws_rds_iam
  sslmode: verify-full
  region: us-east-1
  sslRootCertFile: /etc/signals/server-ca.crt

targets:
  - name: replica                  # PostgreSQL (engine omitted = postgresql)
    host: replica.example.com
    authMethod: aws_rds_iam
    sslmode: verify-full
    region: us-east-1
    sslRootCertFile: /etc/signals/server-ca.crt
  - name: reporting                # MySQL in the SAME install
    host: mysql.example.com
    engine: mysql                  # port defaults to 3306; no implicit dbname
    sslmode: require
    passwordEnv: MYSQL_PASSWORD    # supply the value via extraEnv
  - name: analytics
    host: analytics.example.com
    authMethod: secret_store
    sslmode: verify-full
    secretRef: arn:aws:secretsmanager:us-east-1:123456789012:secret:signals-analytics
    secretJsonKey: password        # extract the password from the secret's JSON
```

Only paths, cloud references, and env-var names ever reach values or
the ConfigMap — never credential contents. Passwordless methods
(`aws_rds_iam`, `azure_entra`, `gcp_cloudsql_iam`, `secret_store`) and
`mtls` need no password source. For the **password** method on a list
entry, use `passwordFile` (a mounted file path) or `passwordEnv` (an
env-var name you supply via `extraEnv`); the chart-managed
`target.passwordSecretName` → `PG_PASSWORD` injection stays scoped to
the single `target` block.

## Persistent volume prerequisites

Persistence is enabled by default. Set `persistence.storageClass` to a class
whose CSI provisioner is installed and Ready before running Helm. On EKS, use
the Amazon EBS CSI add-on and an encrypted `gp3` class; the complete Marketplace
procedure is in
[`docs/marketplace/install-from-aws-marketplace.md`](../../../docs/marketplace/install-from-aws-marketplace.md).

Use the supplied defaults for a new managed volume. Keep the same service
account for retained private files. Only infrastructure administrators need
to override `securityContext.runAsUser`, `runAsGroup` or `fsGroup`. Check
the storage driver before attaching existing shares. Do not attach an
existing share if the driver would change its policy or ownership. By default
the pod runs as UID/GID 10001 and applies `fsGroup: 10001` with
`fsGroupChangePolicy: OnRootMismatch`, so a freshly provisioned volume is
writable without running the application container as root. Disabling
`persistence.enabled` uses `emptyDir` and loses the database and snapshots when
the pod is replaced; use it only for disposable evaluation.

## Additional environment variables

Use `extraEnv` for supported non-secret daemon settings such as TLS certificate
file paths. Use `valueFrom.secretKeyRef` for secret-backed values; never place a
credential literal in Helm values or release history. Environment variables
managed directly by the chart cannot be overridden through `extraEnv`.

```yaml
extraEnv:
  - name: SIGNALS_API_TLS_CERT_FILE
    value: /etc/ssl/signals/tls.crt
  - name: SIGNALS_API_TLS_KEY_FILE
    value: /etc/ssl/signals/tls.key
  - name: EXTERNAL_SERVICE_TOKEN
    valueFrom:
      secretKeyRef:
        name: external-service
        key: token
```

## Authentication methods

`target.authMethod` selects how the collector authenticates. The
default (empty) is the password method; the rest are **passwordless** —
the pod's ambient cloud identity mints the credential at connect time
(`aws_rds_iam` / `azure_entra` / `gcp_cloudsql_iam` / `secret_store`),
or the pod presents a client certificate (`mtls`).

| `authMethod` | Credential source | Password? |
|---|---|---|
| `""` (default) | Kubernetes Secret → `PG_PASSWORD` | yes |
| `aws_rds_iam` | RDS IAM token from the pod's AWS identity | no |
| `azure_entra` | Entra OAuth2 token from the pod's Azure identity | no |
| `gcp_cloudsql_iam` | Google OAuth2 token from the pod's GCP identity | no |
| `secret_store` | Password fetched from a cloud vault | no |
| `mtls` | Client X.509 certificate presented from mounted PEM files | no |

Invariants enforced by the chart and the collector:

- **FC005** — passwordless methods carry no password source. Setting
  `target.passwordSecretName` together with a non-empty `authMethod` is
  ignored: neither `password_env` nor the `PG_PASSWORD` secret mount is
  rendered.
- **FC006** — cloud methods require `sslmode: verify-full`. In `prod`,
  `verify-ca`/`verify-full` also hard-require `target.sslRootCertFile`
  pointing at a mounted CA bundle (see `extraVolumes` below).

## Password method (default)

```yaml
target:
  host: db.internal
  dbname: appdb
  user: signals
  sslmode: verify-full
  sslRootCertFile: /etc/ssl/db/ca.pem
  passwordSecretName: pg-cred     # Secret holding the password
  passwordSecretKey: password
```

The password is injected as `PG_PASSWORD` via `secretKeyRef`; it never
lands in the ConfigMap or any rendered manifest beyond the Secret name.

## Per-platform passwordless wiring

### AWS — EKS IRSA (`aws_rds_iam`)

Bind the IAM role through the ServiceAccount annotation. IRSA injects
the web-identity token automatically.

```yaml
serviceAccount:
  create: true
  annotations:
    eks.amazonaws.com/role-arn: arn:aws:iam::<account>:role/signals-irsa

target:
  host: mydb.abc123.us-east-1.rds.amazonaws.com
  dbname: appdb
  user: signals
  authMethod: aws_rds_iam
  region: us-east-1                 # optional; inferred from AWS_REGION / IMDS
  sslmode: verify-full
  sslRootCertFile: /etc/ssl/db/rds-global-bundle.pem

extraVolumes:
  - name: db-ca
    secret:
      secretName: rds-ca-bundle
extraVolumeMounts:
  - name: db-ca
    mountPath: /etc/ssl/db
    readOnly: true
```

### AWS — EKS Pod Identity (`aws_rds_iam`)

Pod Identity needs **no** ServiceAccount annotation — the association
between the SA and the IAM role is created out-of-band
(`aws eks create-pod-identity-association`). Keep `serviceAccount.create:
true` so there is a stable SA to associate.

```yaml
serviceAccount:
  create: true
  annotations: {}                   # association is created out-of-band

target:
  host: mydb.abc123.us-east-1.rds.amazonaws.com
  dbname: appdb
  user: signals
  authMethod: aws_rds_iam
  sslmode: verify-full
  sslRootCertFile: /etc/ssl/db/rds-global-bundle.pem
# ... extraVolumes / extraVolumeMounts as above
```

### GCP — GKE Workload Identity (`gcp_cloudsql_iam`)

Bind the Google service account through the ServiceAccount annotation.

```yaml
serviceAccount:
  create: true
  annotations:
    iam.gke.io/gcp-service-account: signals-collector@<project>.iam.gserviceaccount.com

target:
  host: 10.0.0.5                    # private IP or Cloud SQL proxy endpoint
  dbname: appdb
  user: "signals-collector@<project>.iam"   # SA email without .gserviceaccount.com
  authMethod: gcp_cloudsql_iam
  sslmode: verify-full
  sslRootCertFile: /etc/ssl/db/server-ca.pem

extraVolumes:
  - name: db-ca
    secret:
      secretName: cloudsql-ca
extraVolumeMounts:
  - name: db-ca
    mountPath: /etc/ssl/db
    readOnly: true
```

### Azure — AKS Workload Identity (`azure_entra`)

AKS workload identity needs **both** the ServiceAccount annotation and
a pod label so the webhook injects the projected federated token.

```yaml
serviceAccount:
  create: true
  annotations:
    azure.workload.identity/client-id: <client-id>

podLabels:
  azure.workload.identity/use: "true"

target:
  host: myserver.postgres.database.azure.com
  dbname: appdb
  user: signals                 # must equal the Entra principal name
  authMethod: azure_entra
  azureClientId: <client-id>        # optional; user-assigned MI disambiguation
  sslmode: verify-full
  sslRootCertFile: /etc/ssl/db/DigiCertGlobalRootCA.crt.pem

extraVolumes:
  - name: db-ca
    secret:
      secretName: azure-db-ca
extraVolumeMounts:
  - name: db-ca
    mountPath: /etc/ssl/db
    readOnly: true
```

### `secret_store` — password in a cloud vault

Use any of the platform identity bindings above (IRSA / Pod Identity /
GKE WI / AKS WI) to authorize the vault read, then point `secretRef` at
the secret. The backend is inferred from the `secretRef` shape.

```yaml
serviceAccount:
  create: true
  annotations:
    eks.amazonaws.com/role-arn: arn:aws:iam::<account>:role/signals-vault

target:
  host: db.internal
  dbname: appdb
  user: signals
  authMethod: secret_store
  secretRef: arn:aws:secretsmanager:us-east-1:123456789012:secret:prod/signals-AbCdEf
  sslmode: verify-full
  sslRootCertFile: /etc/ssl/db/ca.pem
# ... extraVolumes / extraVolumeMounts for the CA bundle
```

### `mtls` — client-certificate auth (self-managed / on-prem)

For self-managed PostgreSQL that mandates mutual TLS, the collector
presents a client X.509 certificate instead of a password or token
(`pg_hba.conf` `cert clientcert=verify-full`). The chart takes only the
**paths** of the PEM files — never their contents. Mount the client
certificate and private key from a Kubernetes Secret via `extraVolumes`
/ `extraVolumeMounts`, then point `sslCertFile` / `sslKeyFile` at the
mount paths.

`mtls` requires **both** `sslCertFile` and `sslKeyFile`, and
`sslmode: verify-full` in every environment — a client certificate is
only presented to a fully verified server. The private key must be
**unencrypted** — encrypted keys are unsupported (#654); protect it with
the Secret and filesystem permissions.

```yaml
target:
  host: db.internal
  dbname: appdb
  user: signals                       # must match the cert CN / pg_ident mapping
  authMethod: mtls
  sslmode: verify-full
  sslCertFile: /etc/signals/mtls/client.crt   # PATH only — mounted below
  sslKeyFile: /etc/signals/mtls/client.key    # PATH only — unencrypted, mounted below
  sslRootCertFile: /etc/ssl/db/ca.pem         # verifies the server

extraVolumes:
  - name: db-mtls
    secret:
      secretName: signals-mtls        # holds client.crt, client.key (+ key.pass)
extraVolumeMounts:
  - name: db-mtls
    mountPath: /etc/signals/mtls
    readOnly: true
```

Create the Secret out-of-band so no key material lands in Helm values or
release history:

```bash
kubectl create secret generic signals-mtls \
  --from-file=client.crt=./client.crt \
  --from-file=client.key=./client.key
  # --from-file=key.pass=./key.pass   # only if the key is encrypted
```

The private key is read at connect time and never logged or exported; a
rotated cert/key is picked up on the next reconnect.

## CA bundles for `verify-full`

`verify-full` needs a CA bundle on disk. Mount it with `extraVolumes` /
`extraVolumeMounts` (from a Secret or ConfigMap — never inline secrets
in values) and set `target.sslRootCertFile` to the mount path. In
`prod`, a cloud method without `sslRootCertFile` fails at startup.
