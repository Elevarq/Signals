# Customer Configuration Reference — Acceptance Cases

Spec: customer-config-reference.md

---

### TC-CCR-01: every facade field is documented, and only facade fields (normal)

**Rule:** CCR-R001

**Given:** the shipped facade structs in `internal/config/customer.go` and
`deploy/standalone/CONFIGURATION.md` with its `ccr:fields` marker-delimited
tables.

**When:** `TestCustomerReferenceFieldConsistency` reflects every `yaml` tag
reachable from `customerConfig` and extracts every field row between the
markers.

**Then:** the two sets match exactly in both directions; the test is
non-vacuous (it fatals if the markers, the structs, or the rows are missing).

**Expected Result:** Pass against the committed tree.

---

### TC-CCR-02: every example loads through the real strict loader (boundary)

**Rule:** CCR-R002

**Given:** every ````yaml` fenced block in the reference, including the
boundary-shaped ones (engine default ports omitted, `tls: false` opt-out,
multi-target, advanced auth passthrough).

**When:** each block is fed byte-for-byte to `loadCustomerConfig`.

**Then:** each returns zero errors; the guard additionally requires >=1
example per supported engine, >=1 multi-target example, and >=8 examples
total, so it cannot pass vacuously on an empty document.

**Expected Result:** Pass — all examples are real, loadable configurations.

---

### TC-CCR-03: an undocumented or phantom field reds the guard (invalid)

**Rule:** CCR-R001

**Given:** a facade struct field absent from the reference tables (simulating
a new field landing without documentation), or a table row naming a field the
structs do not define (simulating a stale doc).

**When:** the field-consistency check evaluates that state.

**Then:** it fails, naming the offending field and direction.

**Expected Result:** Fail — drift is loud in both directions (proven by the
guard's self-test against mutated inputs).

---

### TC-CCR-04: a non-loading example reds the guard (failure)

**Rule:** CCR-R002, CCR-R003, CCR-R004

**Given:** a reference example that the strict loader rejects (unknown field,
missing required field, `tls: false` + `ca_file` contradiction), or a
`password:` key, or a `docker compose` command line in the reference body.

**When:** the example/content guards evaluate that state.

**Then:** the example guard surfaces the loader's own fail-loud error; the
content guards fail on the banned tokens (proven by the guard's self-test
against mutated inputs).

**Expected Result:** Fail — the reference cannot ship content the product
rejects or content outside its domain.

---

### TC-CCR-05: advanced-schema keys stay inside the boundary (invalid)

**Rule:** CCR-R005

**Given:** reference content mentioning an advanced-schema top-level key
(`` `signals:` ``, `` `api:` ``, `` `targets:` ``, `` `database:` ``) outside
the `ccr:advanced` boundary markers, or content missing the markers entirely.

**When:** `advancedBoundaryViolations` evaluates it.

**Then:** it reports the leaked key (or the missing markers); the same keys
inside the boundary, and the bare filename `signals.yaml` anywhere, pass.

**Expected Result:** Fail outside the boundary, pass inside — the facade-first
boundary is mechanical, not editorial (proven by the guard's self-test).
