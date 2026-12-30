# Acceptance Tests: Data-Directory Writability Preflight

## Feature

`specifications/data-dir-writable-preflight.md`

## Test Cases

### TC-DDW-01: Writable directory passes

**Rule:** RULE-DDW-01 / RULE-DDW-02 — Normal

**Scenario:** The data directory exists and is writable by the current user.

**Given:**
- A writable directory `dir`.

**When:**
- `PreflightWritable(filepath.Join(dir, "signals.db"))` is called.

**Then:**
- It returns `nil`.

**Test:** `TestPreflightWritable_WritableDir`

---

### TC-DDW-02: Missing directory fails clearly

**Rule:** Failure condition — Boundary

**Scenario:** The parent directory of `database.path` does not exist.

**Given:**
- A path whose parent directory is absent.

**When:**
- `PreflightWritable(path)` is called.

**Then:**
- It returns a non-nil error naming that the directory "does not exist".

**Test:** `TestPreflightWritable_MissingDir`

---

### TC-DDW-03: Non-writable directory fails without blaming WAL

**Rule:** Failure condition / RULE-DDW-03 — Invalid

**Scenario:** The data directory exists but is not writable by the current
uid (the shipped non-root posture over a root-owned bind mount).

**Given:**
- A directory created mode `0o500` (not writable), run as non-root.

**When:**
- `PreflightWritable(filepath.Join(dir, "signals.db"))` is called.

**Then:**
- It returns a non-nil error.
- The message contains "not writable" and names the "uid".
- The message does **not** contain "wal".

**Test:** `TestPreflightWritable_NotWritable`

---

### TC-EDW-01: Writable export directory passes

**Rule:** RULE-EDW-01 — Normal

**Scenario:** Scheduled export targets a local directory that exists and is
writable by the current user.

**Given:**
- A writable directory `dir`.

**When:**
- `PreflightExportDirWritable(dir)` is called.

**Then:**
- It returns `nil`.

**Test:** `TestPreflightExportDirWritable_WritableDir`

---

### TC-EDW-02: Missing export directory is self-provisioned

**Rule:** RULE-EDW-01 — Boundary

**Scenario:** The configured local `export_dest` does not yet exist; Signals
owns the output directory and creates it.

**Given:**
- A path `dir/nested/out` whose parent segments do not exist.

**When:**
- `PreflightExportDirWritable(dir/nested/out)` is called.

**Then:**
- It returns `nil`.
- The directory now exists and is a directory.

**Test:** `TestPreflightExportDirWritable_SelfProvisionsMissingDir`

---

### TC-EDW-03: Non-writable export directory fails with the remedy

**Rule:** RULE-EDW-03 — Invalid / Failure

**Scenario:** The local `export_dest` exists but is not writable by the
current uid (the shipped non-root posture over a root-owned bind mount).

**Given:**
- A directory created mode `0o500` (not writable), run as non-root.

**When:**
- `PreflightExportDirWritable(dir)` is called.

**Then:**
- It returns a non-nil error.
- The message contains "not writable", names the "uid", and describes the storage access
  check without permission commands.
- No `.signals-export-writecheck-*` probe file is left behind.

**Test:** `TestPreflightExportDirWritable_NotWritable`
