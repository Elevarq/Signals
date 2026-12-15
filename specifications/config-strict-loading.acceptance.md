# Acceptance Tests: Strict Configuration Loading

## Feature

`specifications/config-strict-loading.md`

```yaml
- id: AC-CFG-01            # invariant — every example parses under the real loader
  ref: [CFG-R001, INV-CFG-01]
  given: every customer-facing configuration example under examples/
  when: loaded through the production config.Load
  then: it parses with strict field checking and each target has a supported engine + host
  test: TestConfigExamples_ParseUnderProductionLoader

- id: AC-CFG-02            # failure — a misspelled field is rejected, not ignored
  ref: [CFG-R001]
  given: a config whose target uses `username` (schema is `user`)
  when: config.Load runs
  then: it returns an error (the field is not silently dropped)
  test: TestConfigLoader_RejectsUnknownField

- id: AC-CFG-03            # failure — wrong non-PostgreSQL TLS keys are rejected
  ref: [CFG-R001]
  given: a MySQL target using `tls` / `tls_root_ca_file` (schema is `sslmode` / `sslrootcert_file`)
  when: config.Load runs
  then: it returns an error naming the unsupported field
  test: TestConfigLoader_RejectsWrongTLSFields

- id: AC-CFG-04
  ref: [CFG-R001, INV-CFG-02]
  given: the advanced reference example, annotated signals.yaml and field inventory
  when: loaded and validated in production mode with synthetic secrets
  then: all engines validate, credential references resolve, environment settings override or append as documented and fields match the loader
  test: TestAdvancedReferenceExample, TestAdvancedReferenceInventory

- id: AC-CFG-05
  ref: [INV-CFG-02]
  given: snapshots collected before and after disabling high-sensitivity collectors
  when: exported together with the current flag disabled
  then: the documented metadata matches the ZIP with a boolean current flag and string values for uniform and mixed historical policy
  test: TestAdvancedReferenceExportPolicy
```
