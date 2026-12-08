# Kubernetes — production deployment profile

Tracking: [#140](https://github.com/Elevarq/Signals/issues/140).
Related: [`access-control.md`](../security/access-control.md),
[`operational-readiness.md`](../observability/operational-readiness.md),
[`support-matrix.md`](../compatibility/support-matrix.md).

This page documents how to deploy Elevarq Signals on Kubernetes with
the controls a platform team will want to see before approving
the workload. Pairs with the chart at
`deploy/helm/signals/`.

## TL;DR

```sh
helm install signals deploy/helm/signals/ \
  --namespace observability \
  --create-namespace \
  --values production.yaml
```

Where `production.yaml` flips the production-ready settings on:

```yaml
env: prod
target:
  host: postgres.prod.svc.cluster.local
  passwordSecretName: pg-credentials
  passwordSecretKey: password
  sslmode: verify-full
  sslRootCertFile: /etc/ssl/certs/ca-certificates.crt
api:
  tokenSecretName: signals-api
  tokenSecretKey: token
serviceAccount:
  create: true
networkPolicy:
  enabled: true
  ingressPodSelectors:
    - app.kubernetes.io/name: prometheus
  targetCIDRs:
    - 10.42.0.0/24    # the postgres-server subnet
  kubeDNS:
    - 10.96.0.10/32
podDisruptionBudget:
  enabled: true
  maxUnavailable: 0
persistence:
  enabled: true
  size: 10Gi
  storageClass: ssd-retain
resources:
  requests: { cpu: 100m, memory: 128Mi }
  limits:   { cpu: 500m, memory: 256Mi }
```

The bearer-token Secret is provisioned out-of-band:

```sh
kubectl -n observability create secret generic signals-api \
  --from-literal=token="$(openssl rand -base64 32)"
kubectl -n observability create secret generic pg-credentials \
  --from-literal=password="$(operator-pasted-value)"
```

## Production vs evaluation

Two values knobs control the production posture:

| Setting | Eval default | Production |
|---|---|---|
| `env` | `dev` | `prod` (hard-fails on weak API token) |
| `target.sslmode` | `prefer` (warns) | `verify-full` (target identity verified) |
| `api.tokenSecretName` | empty (auto-gen) | set (Secret-backed; survives restart) |
| `serviceAccount.create` | true | true |
| `networkPolicy.enabled` | false | **true** (locks egress + ingress) |
| `podDisruptionBudget.enabled` | false | true |
| `persistence.enabled` | true | true |
| `persistence.size` | 1Gi | sized for retention × snapshot rate |
| `persistence.storageClass` | "" (cluster default) | named storage class with retain policy |
| `resources.requests / limits` | low | sized for collection-batch peak |

`env=prod` is the load-bearing distinction — it triggers the
`config.ValidateStrict` rules that refuse to start with weak
tokens / missing security baselines.

## Least-privilege posture

Per-component summary for the platform team's review:

| Surface | Posture |
|---|---|
| User | `runAsNonRoot: true`, `runAsUser: 10001`, `runAsGroup: 10001` |
| Filesystem | `readOnlyRootFilesystem: true`; only the SQLite snapshot PVC is mounted writable |
| Capabilities | All dropped; `allowPrivilegeEscalation: false` |
| Seccomp | `RuntimeDefault` |
| ServiceAccount | Dedicated per release; `automountServiceAccountToken: false` (Signals never talks to the apiserver) |
| Network | Optional NetworkPolicy denies all ingress + egress except Postgres + DNS + named scrapers |
| Image | Multi-arch (`amd64` / `arm64`) distroless base; no shell, no package manager |
| API auth | Bearer token via Secret; `subtle.ConstantTimeCompare`; strong-token validation |
| Outbound network | None except Postgres + DNS (NetworkPolicy enforces) |
| Volumes | PVC for SQLite store; emptyDir for `/tmp` (read-only root) |
| Encryption at rest | Provide an **encrypted `StorageClass`** for the PVC (see below); Signals stores diagnostic data only — never credentials |

## Encryption at rest

The SQLite store holds collected diagnostic data and snapshot state — **never
credentials** (they are read at connect time and never written to disk). The
store is plaintext at the application layer; at-rest encryption is provided by
the volume, the standard KMS-backed control:

- Back the PVC with an **encrypted `StorageClass`**. With the AWS EBS CSI
  driver, for example:

  ```yaml
  apiVersion: storage.k8s.io/v1
  kind: StorageClass
  metadata:
    name: ssd-encrypted-retain
  provisioner: ebs.csi.aws.com
  parameters:
    type: gp3
    encrypted: "true"          # KMS-encrypted volume
    # kmsKeyId: <arn>          # optional: a customer-managed key
  reclaimPolicy: Retain
  ```

  then set `persistence.storageClass: ssd-encrypted-retain` in your Helm
  values. Other providers expose an equivalent encrypted-class option.

See [runtime-safety-model.md → Data at Rest](../runtime-safety-model.md#data-at-rest)
for the rationale (it keeps the airgapped, dependency-free binary intact while
satisfying encryption-at-rest requirements at the infrastructure layer).

### An encrypted volume is a production requirement (#864)

The snapshot store holds moderately-sensitive metadata — schema DDL, catalog
statistics, configuration, and (with high-sensitivity collectors enabled) some
literal-bearing SQL definition text. It holds **no customer rows and no
credential values**. Because the application layer does not encrypt the store,
volume encryption is the control that protects this metadata at rest.

- **Production: back the data directory with an encrypted volume** (an
  encrypted `StorageClass` as above). This is a requirement, not a
  recommendation.
- **An unencrypted volume — including an `emptyDir` (`persistence.enabled=false`)
  or an unencrypted host path — is NOT supported for production.** `emptyDir`
  is node-local, unencrypted scratch; it is acceptable only for throwaway
  evaluation, never for a production deployment handling real target metadata.

### Defense in depth at the file layer (#864)

Independent of volume encryption, Signals tightens the artifacts it writes so
the metadata is not casually readable by other processes sharing the volume:

- The SQLite database and its `-wal`/`-shm` sidecars, every export ZIP (the
  CLI `-o` output and the scheduled exporter's temp and final files), and the
  export-signing key are all created at mode **`0600`** (owner read/write only).
- Each export ZIP carries a **signed manifest**: `manifest.json` lists the
  SHA-256 of every other entry, and `manifest.json.sig` is a detached **Ed25519**
  signature over that manifest, with the verifying `public_key` embedded in the
  manifest. An export is therefore **tamper-evident** offline, and
  **origin-authenticatable** once a consumer pins the expected public key.
- The signing key is resolved from `SIGNALS_EXPORT_SIGNING_KEY` (a path to a
  64-hex-character Ed25519 seed) if set, otherwise persisted beside the database
  as `export-signing.key` (mode `0600`) so the `public_key` is stable across
  restarts. It is a filesystem key only; it implies **no** database role or
  privilege.

## Deployment topologies

### Single-replica (default)

Signals is a stateful collector that maintains a local SQLite
snapshot store. The store assumes single-writer semantics; the
chart ships `replicas: 1`. This is the supported topology at v1.

Survival expectations:

- **Pod restart**: snapshot store survives via PVC.
- **Node failure**: if the PVC's `accessModes: [ReadWriteOnce]`
  binds to a node-local volume, recovery requires node restoration
  OR a fresh-cluster install. Use a network-backed storage class
  for production.
- **Cluster upgrade**: PodDisruptionBudget with
  `maxUnavailable: 0` blocks voluntary eviction during drains;
  the platform team coordinates upgrades.

### Multi-replica (future v1.1)

Out of scope for v1.0. SQLite-on-network-FS has correctness
considerations (lock semantics across NFS / EFS / longhorn). The
roadmap is a per-target sharded collector pool; tracked in
[v1.1 milestone](https://github.com/Elevarq/Signals/milestone/2).

## Upgrade behavior

```sh
helm upgrade signals deploy/helm/signals/ \
  --namespace observability \
  --values production.yaml \
  --version 0.8.0
```

What happens:

1. Helm renders the new release; new ConfigMap + Deployment.
2. Deployment rollout uses the **`Recreate` strategy** (#718): the
   **old pod is terminated first**, then the replacement is
   scheduled and its readiness probe waits for `/readyz` → 200
   (store reachable + first collection cycle done). This is
   stop-before-start, not a rolling surge — the single-writer
   SQLite store on the ReadWriteOnce claim must have exactly one
   owner at a time, so there is a **brief, bounded collection
   downtime** between the old pod stopping and the new pod becoming
   ready. Collected history on the PVC is unaffected.
3. PVC unchanged; the new pod re-mounts the existing SQLite store
   on `/data/signals.db`. Schema migrations run on startup
   via `internal/db.Migrate()` — and because the old pod is already
   gone, no old binary writes the store the new binary just
   migrated.
4. Secrets unchanged; the bearer token survives.

**Config-only upgrades are applied automatically (#728).** The pod
template carries a `checksum/config` annotation derived from the
target ConfigMap, so a `helm upgrade` that changes only target /
connection values still changes the pod template and rolls the pod
(stop-before-start, per the Recreate strategy above) — the new
target configuration becomes active without a manual reload. An
upgrade that changes nothing in the ConfigMap (e.g. only the image
tag) does not trigger this restart. Confirm the effective
configuration after the roll with
`kubectl -n observability exec deploy/signals-signals -- signalsctl status`.

The SQLite migration path is forward-only and idempotent —
re-running the same version against an already-migrated store is
a no-op. Downgrading is NOT supported (schema may have evolved):
an older binary opening a store a newer binary already migrated
**fails closed** with a typed `*SchemaNewerError` rather than
operating blind against an unknown schema (see
[`store-schema-version.md`](../../specifications/store-schema-version.md),
#502). The supported "downgrade" is a restore from the pre-upgrade
PVC snapshot, never a reverse migration.

For the full cross-mode upgrade procedure (container, Helm/EKS,
AMI/EC2, air-gapped) with per-mode backup/verify/recovery, see
[`docs/upgrading.md`](../upgrading.md).

## Rollback

```sh
helm rollback signals 0 --namespace observability
```

What survives:

- PVC (the new pod re-mounts whatever schema the OLD version
  expects). If the OLD version's binary can't open the NEW
  schema, the readiness probe will fail and the rollback will be
  visible as a pod-crash-loop.

What does NOT survive:

- Configuration changes that were also rolled back (env vars,
  new collector toggles, etc.) revert to the previous values
  file's content.

**Safe-rollback recipe**: before a risky upgrade, snapshot the
PVC (volume-snapshot API or backup tool) so you can restore the
old schema if rollback fails.

## Uninstall

```sh
helm uninstall signals --namespace observability
```

Removed:

- Deployment, ConfigMap, Service, ServiceAccount, NetworkPolicy
  (if enabled), PodDisruptionBudget (if enabled).

> **Back up first.** Snapshot the data PV (volume-snapshot API or
> your backup tool) **before** any `helm uninstall` or
> storage-class migration. The steps below retain the claim, but a
> snapshot is the only recovery source if a claim is later deleted
> or a PV is reclaimed. See "Safe-rollback recipe" above.

**Retained (intentional — operator must explicitly clean up):**

- **PVC**: the chart annotates the data PVC with
  `helm.sh/resource-policy: keep` (`persistence.retain: true`, the
  default — R-DUR-11 / #712), so `helm uninstall` leaves the claim
  in place and the SQLite snapshot store survives. This is NOT
  Helm's default behaviour for a chart-owned PVC — an un-annotated
  PVC **is** deleted by uninstall; the annotation is what retains
  it here.
  - **Reinstall / adopt**: a later `helm install signals` in the
    **same namespace with the same release name** re-attaches the
    retained PVC (Helm adopts the existing resource) — collection
    identity, history and watermarks continue. Do not rename the
    release or namespace, or the deployment will bind a fresh,
    empty claim.
  - **Deliberately delete the store** (only when you intend to
    discard history):
    ```sh
    kubectl -n observability delete pvc signals-signals-data
    ```
    Whether deleting the PVC also destroys the underlying volume
    is governed by the bound PV's **`reclaimPolicy`** (set by the
    StorageClass), not by Helm: `Delete` reclaim destroys the
    bytes; `Retain` reclaim leaves an unbound PV you can re-bind.
  - **Disposable install**: set `persistence.retain: false` to drop
    the `keep` annotation so uninstall removes the claim with the
    release.
- **Secrets**: `signals-api` (API bearer token) and
  `pg-credentials` (Postgres password) were provisioned out-of-
  band and Helm does not manage them. Delete with:
  ```sh
  kubectl -n observability delete secret signals-api pg-credentials
  ```
- **Namespace**: not deleted by `helm uninstall`. If you want the
  namespace gone, `kubectl delete namespace observability` after
  the helm uninstall + PVC/Secret cleanup.

The PVC retention is deliberate: an operator who runs
`helm uninstall` for a reconfiguration round-trip MUST NOT lose
collected historical snapshots. Production-team review feedback
drove this choice, and R-DUR-11 (#712) makes it explicit in the
chart (the `keep` annotation) rather than relying on a Helm default
that does not exist.

## Validation

After install:

```sh
# Pod ready?
kubectl -n observability get pods -l app.kubernetes.io/name=signals

# Run the operator preflight from inside the pod
kubectl -n observability exec deploy/signals-signals -- \
  signalsctl doctor --config /etc/signals/signals.yaml --json

# Confirm the API token Secret is wired (no token in the rendered manifest):
helm template signals deploy/helm/signals --values production.yaml | \
  grep -A 5 SIGNALS_API_TOKEN
```

The `doctor --json` output is the suitable evidence artefact for
SOC 2 / ISO 27001 audits — closed schema, no secrets, deterministic.

## Test surface

The chart rendering rules above are pinned by:

| Control | Test file |
|---|---|
| API token Secret wiring | `tests/signals_helm_api_token_test.go` |
| Production-profile manifests render (PVC, SA, NetworkPolicy, PDB) | `tests/signals_helm_production_test.go` (this PR) |

## Threat model

In scope:

- Cluster-internal lateral movement (NetworkPolicy denies).
- Image-level privilege escalation (distroless, dropped caps,
  read-only root, non-root user, seccomp).
- Token leakage (Secret-backed + valueFrom + no manifest echo).
- Voluntary disruption during cluster maintenance (PDB).

Out of scope (separate controls):

- Cluster-level RBAC misconfiguration (operator's responsibility).
- Multi-tenant noisy-neighbour resource pressure (cluster's
  scheduling + LimitRange / ResourceQuota responsibility).
- Volume encryption at rest (storage-class responsibility; not
  application-layer).
