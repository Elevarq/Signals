# Acceptance Tests: customer-config-facade

## Feature

`specifications/customer-config-facade.md` — the single customer `config.yaml`
facade parsed into the in-memory `Config`. Pure configuration cases need no live
server; they assert the resolved `Config` / `TargetConfig` and the load error
behavior. The native-Linux end-to-end collection proof lives with the installer
feature (`customer-install-mechanism.acceptance.md`, #1016).

## Test Cases

### TC-CCF-01: Kent scenario resolves three targets (normal)

**Rule:** CCF-R002, CCF-R003, CCF-R004, CCF-R005

**Given:** a `config.yaml` with `defaults.ca_file`, `export_directory`, and three
`databases[]` — two `postgresql` and one `mysql`, each with `host`, `username`,
no `credential`. **When:** the facade loads it. **Then:** `Config` has three
`TargetConfig`s; ports resolve 5432/5432/3306; each target's credential reference
defaults to its `name`; each target's `SSLRootCertFile` equals `defaults.ca_file`;
the effective export destination equals `export_directory`; no file is written to
disk. **Expected:** Pass.

---

### TC-CCF-02: omitted collection_interval and omitted MySQL database (boundary)

**Rule:** CCF-R003, ECONN-R003, defaults

**Given:** a `config.yaml` with `defaults.collection_interval` omitted and a
`mysql` target with no `database`. **When:** the facade loads and validates.
**Then:** the effective interval is 1h; the MySQL target is accepted with empty
`DBName` (server-wide), never defaulted to `postgres`. **Expected:** Pass.

---

### TC-CCF-03: unknown field fails loud (invalid)

**Rule:** CCF-R006 (extends CFG-R001)

**Given:** a `config.yaml` with a misspelled key (`databases[].passwrod`, or a
stray top-level `exports:`). **When:** the facade loads. **Then:** loading returns
a hard error naming the offending key; no partial `Config` is used. **Expected:**
Pass.

---

### TC-CCF-04: missing required target field names the target (failure)

**Rule:** CCF-R006, failure-conditions

**Given:** a `databases[]` entry missing `host`. **When:** the facade loads.
**Then:** a hard error naming the target (`name`) and the missing field `host`.
**Expected:** Pass.

---

TestCustomerEndpointScalars and TestInstallPlanCLI cover omitted ports,
zero and the 1–65535 boundaries. Reject fractional ports of either sign and
ambiguous TLS scalars at both boundaries. Print no plan or supplied value
on rejection. Explicit true and false retain their documented behavior.

### TC-CCF-05: all five engines resolve correct default ports; explicit port wins (normal)

**Rule:** CCF-R003, ECONN-R001, ECONN-R004

**Given:** five `config.yaml` targets, engines postgresql / mysql / mariadb /
singlestore / clickhouse, no `port`; plus a sixth `clickhouse` target with explicit
`port: 9440`. **When:** the facade loads. **Then:** resolved ports are
5432/3306/3306/3306/9000 and the sixth is 9440 (never substituted to 9000); an
unsupported engine value is a hard error, never downgraded to PostgreSQL.
**Expected:** Pass.

---

### TC-CCF-06: CA precedence — global default + per-target override (normal)

**Rule:** CCF-R005, INV-CCF-04

**Given:** a `config.yaml` with `defaults.ca_file` and one target overriding
`ca_file`. **When:** the facade loads. **Then:** the overriding target uses its own
CA (`SSLRootCertFile`) and every other target uses the global default; every
target's `SSLMode` is `verify-full`; no weak `sslmode` is set and verification is
never disabled. **Expected:** Pass.

---

### TC-CCF-06b: system-trust fallback (normal)

**Rule:** CCF-R008, INV-CCF-04

**Given:** a `config.yaml` with no `ca_file` anywhere. **When:** the facade loads
and validates (including `env=prod`). **Then:** every target resolves
`sslmode=verify-full` with an empty `SSLRootCertFile` (= system trust store) and
validation accepts it; each engine connect path builds a verifying TLS
configuration rooted in the system pool with hostname verification and
`InsecureSkipVerify` false; a server certificate NOT signed by a system-trusted
CA is refused at the handshake; an explicitly configured CA is byte-identical to
before (private CA honored, unreadable CA fails closed); the production
weak-`sslmode` rejection still fires.
test: TestCustomerFacadeSystemTrustFallback,
TestBuildConnConfig_SystemTrustVerifyFull, TestBuildSafeDSN_SystemTrust,
TestSingleStoreConnConfig_SystemTrustMapping,
TestBuildTLSConfig_SystemTrustVerifyFullShape,
TestBuildTLSConfig_SystemTrustRefusesPrivateCA,
TestBuildVerified_SystemTrustVerifyFullShape,
TestBuildVerified_SystemTrustRefusesPrivateCA,
TestResolveTLS_SystemTrustVerifyModes, TestValidateProdTLSRejectsWeakSSLMode.
**Expected:** Pass.

---

### TC-CCF-11: explicit per-target TLS opt-out (normal + invalid + failure)

**Rule:** CCF-R009, INV-CCF-04

**Given:** (a) a `config.yaml` with `defaults.ca_file` and three targets — one
`tls: false`, one `tls` omitted, one `tls: true`; (b) a target combining
`tls: false` with its own `ca_file`, and a target combining `tls: false` with
mTLS client-certificate auth; (c) a `tls: false` target's live connection
and a default (TLS) target pointed at a plaintext-only server, per engine
family; (d) an advanced `signals.yaml` trying to express the opt-out; (e) a
running daemon whose config.yaml is edited to add `tls: false` and reloaded
(POST /reload / SIGHUP).
**When:** the facade loads/validates (a, b, d) and the engines connect (c).
**Then:** (a) the opted-out target resolves `sslmode=disable`, empty
`SSLRootCertFile`, marker set; the others resolve `verify-full` with the global
CA; `ValidateStrict`/`ValidateProdTLS`/`ValidateEffective` accept the config in
every environment including `env=prod` with NO environment-variable override,
and exactly one non-blocking security warning names the opted-out target —
default-on (`tls` omitted or `true`) emits no opt-out warning. (b) a hard load
error names the target, `tls: false`, and the contradiction (ca_file and mTLS
alike). (c) plaintext is genuine — the
PostgreSQL path sends a plaintext StartupMessage (never an SSLRequest), the
MySQL-wire driver key is `false` (never opportunistic, never a registered TLS
config), the ClickHouse native path gets a nil `tls.Config` and sends a
plaintext hello; and no-downgrade holds — verify-full against a plaintext-only
server fails loud on the pgx, MySQL-wire, and ClickHouse paths. (d) the marker
is rejected as an unknown field and an advanced `sslmode: disable` without the
marker is still rejected in prod. (e) the security warning surfaces on the
reload path too — the reload succeeds and its response/log carries the warning
naming the opted-out target (never a silent plaintext switch until restart).
test: TestCustomerFacadeTLSOptOutMixed, TestCustomerFacadeTLSOptOutContradiction,
TestCustomerFacadeTLSOptOutMTLSContradiction, TestReloadSurfacesTLSOptOutWarning,
TestCustomerFacadeTLSDefaultOn, TestAdvancedSchemaRejectsTLSOptOutMarker,
TestValidateProdTLS_ExplicitOptOutPermittedWithWarning,
TestBuildConnConfig_TLSDisabledPlaintext, TestPGDisableSendsPlaintextStartup,
TestPGVerifyFullRefusesPlaintextServer, TestSingleStoreConnConfig_DisablePlaintext,
TestOpen_TLSRequiredRefusesPlaintextServer, TestOpen_TLSFalseNeverNegotiatesTLS,
TestOpen_VerifyFullRefusesPlaintextServer, TestOpen_DisableSendsPlaintextHello.
The mixed-config end-to-end proof (a plaintext `tls: false` target collected
alongside three verify-full targets, the startup warning in the daemon log, and
the verify-full-vs-plaintext-server failed collection) runs in the
installer-e2e harness (`scripts/release-gates/ci-infra/installer-e2e.sh`).
**Expected:** Pass.

---

### TC-CCF-07: credential reference mapping and advanced-auth passthrough (normal)

**Rule:** CCF-R004

**Given:** (a) a target with no auth fields and no `credential:`; (b) a target
with an explicit `credential: shared-ro`; (c) a target with `password_env`.
**When:** the facade loads. **Then:** (a) `PasswordFile` =
`CredentialMountDir/<name>`; (b) `PasswordFile` = `CredentialMountDir/shared-ro`;
(c) `PasswordFile` is empty and `PasswordEnv` is set (the credential default does
not apply). Whether the referenced credential file is actually provisioned is an
installer/connect-time concern (#1016), not a facade-load check. **Expected:**
Pass.

---

### TC-CCF-08: config.yaml and signals.yaml collision is deterministic (failure)

**Rule:** CCF-R001, INV-CCF-05

**Given:** both `config.yaml` and `signals.yaml` present in the same discovery
directory with no explicit `--config`. **When:** discovery runs. **Then:** a hard
error naming both files (no silent pick). **And** with only `signals.yaml` present,
the advanced path loads unchanged. **Expected:** Pass.

---

### TC-CCF-13 — Per-target export count

**Rule:** CCF-R010

**Given** the supplied sample, both load and plan accept its explicit 168-file
limit. **When** the limit is set to two and each target delivers three times,
**then** retain the newest two ZIPs per target, counting repeat deliveries.
Preserve unrelated files and another instance's exports. Check omitted, zero
and explicit environment overrides. Reject negative and noninteger file
counts before provisioning.

test: TestCustomerExportMaxFiles, TestCustomerExportRetention

---

### TC-CCF-09: no customer field names a container internal (invariant)

**Rule:** CCF-R007, INV-CCF-01

**Given:** a `config.yaml` attempting to set an internal (e.g. a top-level
`data_dir:` or a `listen_addr:`). **When:** the facade loads. **Then:** it is
rejected as an unknown field (the facade schema exposes no internal knobs).
**Expected:** Pass.

---

### TC-CCF-10: no persisted resolved config or credential (invariant)

**Rule:** CCF-R002, INV-CCF-02, INV-CCF-03

**Given:** any valid `config.yaml` load. **When:** the facade completes.
**Then:** no generated `signals.yaml` or resolved-config file exists on disk, and
no secret value appears in the loaded `config.yaml` representation, logs, or any
written artifact. **Expected:** Pass.

---

### TC-CCF-12 — Reject ambiguous files and unsafe raw names

**Rules** CCF-R004, CCF-R006.

Load configurations with a second document, mixed schemas or path-shaped
target names and credentials. Loading and planning must reject them before
path normalization, even with explicit advanced authentication. Verify that
a safe explicit reference plus advanced authentication uses the advanced
provider and requests no password file.

test: TestCustomerFacadeRejectsAmbiguity, TestCustomerFacadeRawRefs,
TestCustomerFacadeAdvancedAuthOverridesExplicitRef

---

### TC-CCF-14 — label is the preferred identity spelling (alias of name)

**Rules** CCF-R011, CCF-R003, CCF-R004.

Load a config using `label:` for an entry (no `name:`): the target's
`Name`, default credential reference (`password_file` path), and plan are
BYTE-IDENTICAL to the same config spelled with `name:` — changing only the
key preserves the same target, saved default credential reference, explicit
`credential:` override, and install plan. Two entries on different hosts
with the SAME `database` but distinct labels both load; duplicate effective
identities are rejected regardless of spelling mix (one `label`, one `name`,
same value → duplicate error).

test: TestCustomerFacadeLabelAliasesName, TestCustomerFacadeLabelDistinctSameDatabase

---

### TC-CCF-15 — both keys together rejected; neither still missing-identity (failure)

**Rules** CCF-R011, CCF-R006.

An entry with BOTH `label:` and `name:` is a hard load error whose message
names both keys and the correction (set `label`, drop `name`), identifying
the label as the Workbench identity distinct from `database`. An entry with
neither key still fails with the existing missing-identity error. Unknown
keys stay rejected (strict decoding unchanged); `label` values are validated
with the same token rules as `name`.

test: TestCustomerFacadeLabelAndNameConflict, TestCustomerFacadeLabelValidation
