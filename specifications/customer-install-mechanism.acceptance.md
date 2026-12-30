# Acceptance Tests: customer-install-mechanism

## Feature

`specifications/customer-install-mechanism.md` — the non-root host installer
`signals-install.sh`. The decisive case is a REAL native-Linux Docker Engine run
(not macOS Docker Desktop, which masks bind-mount ownership), because that is the
environment the prior install acceptance falsely passed on.

## Test Cases

### TC-CIM-01: clean native-Linux install with no customer chown/chmod (normal)

**Rule:** CIM-R001, CIM-R003, CIM-R005, CIM-R007; INV-CIM-01

**Given:** a native-Linux Docker Engine, an install directory with a `config.yaml`
(2 TLS PostgreSQL + 1 TLS MySQL + 1 plaintext `tls: false` PostgreSQL —
CCF-R009 mixed TLS/non-TLS — least-privilege roles), a customer-owned CA file, a
customer-owned writable `export_directory`, and no provisioned credentials.
**When:** the customer runs `signals-install.sh up` and supplies each password at
the secure prompt — issuing NO chown and NO chmod. **Then:** credentials are
provisioned `0600` owned by the selected runtime identity (default uid 10001);
CA + export validation pass as that identity (with the share group); the
container runs as the selected identity; the deployment reaches Ready; the daemon log
carries the non-blocking security warning naming the `tls: false` target (and
only that target); the first collection covers all four targets. **Expected:**
Pass.

---

### TC-CIM-02: secure credential prompt leaks nothing (invariant)

**Rule:** CIM-R001, CIM-R003; INV-CIM-03

**Given:** `up` prompting for credentials. **When:** the password is entered.
**Then:** it is not echoed, not present in shell history, not in argv/process
listing, not in logs, and not in `config.yaml`; the only persistence is the
`0600` uid-10001 credential file. **Expected:** Pass.

---

### TC-CIM-03: installer never mutates customer-owned paths (invariant)

**Rule:** CIM-R004; INV-CIM-02

**Given:** a customer-owned `config.yaml`, CA file, and `export_directory` with
recorded owner/mode. **When:** `up` runs successfully. **Then:** the owner and mode
of those three customer paths are unchanged; only installer-created paths were
provisioned/owned. **Expected:** Pass.

---

### TC-CIM-04: unwritable export_directory stops with an actionable error (failure)

**Rule:** CIM-R005; INV-CIM-04

**Given:** an `export_directory` owned by root and not writable by uid 10001.
**When:** `up` validates. **Then:** it stops before starting, prints the path, uid
10001, and the administrative fix, and does NOT chown/chmod the directory; nothing
is started. **Expected:** Pass.

---

### TC-CIM-05: unreadable CA stops with an actionable error (failure)

**Rule:** CIM-R005

**Given:** a CA file not readable by uid 10001. **When:** `up` validates as the
runtime identity. **Then:** it stops with an actionable error naming the path and
uid; no container is started; the CA source is not modified. **Expected:** Pass.

---

### TC-CIM-06: idempotent re-run, config change, rotation, restart (normal/boundary)

**Rule:** CIM-R002, CIM-R006; INV-CIM-04

**Given:** a running deployment. **When:** (a) `up` is re-run with no change; (b)
`config.yaml` is edited and `up` re-run; (c) `set-credential <ref>` rotates one
credential; (d) the host/engine restarts. **Then:** (a) converges to the same
state; (b) applies the new config without touching unchanged credentials or
customer paths; (c) rewrites only that one `0600` uid-10001 credential file and the
next collection uses it; (d) the deployment returns with the same config, internal
store, and credentials, no manual repair. **Expected:** Pass.

---

### TC-CIM-11 — Protect existing installations (#1038)

**Rules** CIM-R002, CIM-R004, CIM-R005, CIM-R006, CIM-R007, INV-CIM-04.

Exercise the shipped installer with isolated Docker calls. Omit the
image and repeat a custom installation without its identity settings.
Both must stop before provisioning. Rotate `db` with an existing `db.tmp`
credential and run the write probe alongside an existing probe filename.
Check that both existing files survive with their original content, that
the intended credential changes privately, and that temporary files are
cleaned up.

Test coverage is in `TestInstallerStorageSafeguards`.

---

### TC-CIM-07: different-uid consumer reads exported snapshots (normal)

**Rule:** CIM-R005, CIM-R007 (+ SAR handoff mode)

**Given:** the running deployment from TC-CIM-01 after a scheduled export.
**When:** a non-root consumer process with a different uid that is a member of
the share group (RID-R003) reads `export_directory`. **Then:** it can open and
read the exported `0640` snapshot ZIP(s) (revised SAR-R002 handoff mode) via its
share-group membership, confirming the shared-storage handoff works end-to-end.
**Expected:** Pass.

---

### TC-CIM-08: installer plan is derived from the facade loader, not shell (normal)

**Rule:** CIM-R008

**Given:** a `config.yaml` with default, explicit, and advanced-auth credentials,
a global CA plus a per-target CA override, and an `export_directory`. **When:**
`signalsctl print-install-plan` parses it (the same loader the daemon uses).
**Then:** the plan lists the correct credential references (credential defaults to
the database name; advanced-auth targets excluded), the distinct CA files, and the
`export_directory`; a malformed `config.yaml` surfaces the facade's fail-loud error
instead of a partial plan; the `sh` output is safely single-quoted for `eval`.
**Expected:** Pass (TestCustomerInstallPlan_*, TestShellSingleQuote). The
native-Linux end-to-end provisioning/validation (TC-CIM-01..07) runs in CI against
the built Beta5 image.

---

### TC-CIM-09: plan-time input validation blocks injection and mis-mount (invalid/failure)

**Rule:** CIM-R009

**Given:** customer configs whose `export_directory` or `ca_file` contains (a) a
newline-bearing value attempting to inject a Compose service directive (e.g.
`"/data/exports\n    user: \"0:0\"\n    privileged: true"`), (b) a colon or space
(silent short-syntax mis-mount), (c) a relative or `..`-bearing path; and targets
whose `name`/`credential` contains (d) a space (shell word-splitting) or (e) a
path separator / traversal shape. **When:** `CustomerInstallPlan` parses each.
**Then:** every case is a hard error naming the offending field/target; no plan is
returned; valid inputs (absolute `[A-Za-z0-9._/-]` paths, `[A-Za-z0-9._-]+` refs)
pass unchanged. **Expected:** Pass (TestCustomerInstallPlan_RejectsUnsafePaths,
TestCustomerInstallPlan_RejectsUnsafeRefs).

---

### TC-CIM-10 — Validate before provisioning

**Rules** CIM-R005, CIM-R008, CIM-R009, INV-CIM-04.

Run the CLI in JSON and shell modes with an unsupported engine, out-of-range port, malformed or
nonpositive interval, invalid provider, misspelled key, missing host, missing
PostgreSQL database, unsafe path, second document or invalid field type.
Expect nonzero status, empty stdout and a diagnostic on stderr that identifies
the field or location without disclosing the submitted value. A valid mixed
TLS policy must plan without credential files or database access.
Run the installer against invalid configuration, unsafe installation paths
and a directory as CA. Verify no provisioning, prompts or deployment changes.

test: TestInstallPlanCLI, TestInstallerRejectsBeforeProvisioning

---

### TC-CIM-11 — Keep the exchange separate from private mounts

**Rules** CCF-R007, CIM-R009, INV-CIM-04.

Reject exchange paths equal to, inside or above `/data`, `/etc/signals`,
`/run/signals/credentials` or a configured CA. Also reject CA paths that
would replace a private mount or either configuration file. Test aliases,
including repeated separators, dot components and `/var/run`. Check both
the daemon loader and the plan. Accept distinct sibling paths and the
standard CA directory with an exchange under `/srv`.

test: TestCustomerMountSeparation, TestInstallPlanCLI

---

### TC-CIM-12: the kit manifest is canonical, two-way, and integrity-covered (normal/invalid)

**Rule:** CIM-R010

**Given:** `deploy/standalone/MANIFEST` and the kit directory.

**When:** the manifest guard runs in the ordinary test pyramid.

**Then:** every MANIFEST entry exists in the kit directory; every
customer-facing kit file (everything except `MANIFEST` itself and the
allowlisted `signals-install.sh`) is a MANIFEST entry; the required customer
documents (INSTALL.md, DATABASES.md, CONFIGURATION.md, STORAGE.md,
config.yaml) are present; and the installer-e2e bundle assembly READS the
MANIFEST (redirect construct, not a comment mention) with no restated file
list anywhere — neither the copy step's brace enumeration nor the
`sha256sum` argv, so `CHECKSUMS.txt` covers every MANIFEST member. A kit
file missing from the MANIFEST — the beta.7 defect shape — reds CI naming
the file.

**Expected Result:** Pass on the committed tree; fail loudly on any one-way
drift.
