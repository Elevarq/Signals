# Strict Configuration Loading

## Status

ACTIVE

## Purpose

The YAML configuration loader rejects unknown or misspelled fields instead of
silently ignoring them. A silently-dropped field produced a configuration that
looked valid but did not behave as written — the JKL installation failure class
(a `username:` that the schema calls `user:`, a `tls:` that the schema calls
`sslmode:`). The authoritative schema is
`features/signals/appendix-b-configuration-schema.md`; this spec makes the
loader enforce it.

## Rules

- **CFG-R001 (strict fields):** `config.Load` MUST reject any configuration that
  contains a field not defined in the schema — at the top level, inside
  `signals`/`api`/`database`, and inside each `targets[]` entry — with a
  fail-loud error that names the offending key. An unknown/misspelled field MUST
  NOT be silently ignored. (Enforced via a `KnownFields(true)` decoder plus a
  per-target known-key check, because a target's custom `UnmarshalYAML` bypasses
  the top-level decoder's strictness.)

## Invariants

- **INV-CFG-01:** every customer-facing configuration EXAMPLE under `examples/`
  parses through the production `config.Load` with strict field checking and
  carries a supported engine + host per target.

- **INV-CFG-02** (#1008) The advanced reference lists every YAML field
  with its type, initial value and required conditions. Its single-file
  example must pass the daemon's production validation for every supported
  engine. Document the actual discovery and override order, including the
  additional environment target and indirect password references. Explain
  how to audit collection-time sensitivity across an opt-out using the
  actual ZIP metadata (CTP-R003, CTP-R005) and protect each destination.

## Failure conditions

- A misspelled or unsupported field (e.g. `username`, `tls`, `tls_root_ca_file`,
  `store_path`) → `config.Load` returns an error naming the field; the daemon
  does not start with a misleading "valid" config.
