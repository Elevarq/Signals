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

### TC-CCF-06b: system-trust fallback (CCF-R008 follow-up; PLANNED)

**Rule:** CCF-R008

**Given:** a `config.yaml` with no `ca_file` anywhere. **When:** the facade loads.
**Then (end state):** every target resolves to the host system trust store with
`verify-full` + hostname verification. **Until the reviewed follow-up lands:** the
load fails loud via the existing verify-full-requires-CA validation (never silently
insecure). **Expected:** Pass once CCF-R008 ships.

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
