#!/usr/bin/env bash
# helm-target-engine-render-test.sh — behavioural render guard for the #976
# Helm config-mapping defect: the chart dropped per-target `engine` (and other
# supported per-target fields), so a non-PostgreSQL / heterogeneous install was
# impossible via Helm and a MySQL target was silently collected as PostgreSQL.
#
# This is a LIGHT test: it only runs `helm template` (no containers, no kind, no
# cluster) and asserts the rendered signals.yaml carries the correct engine and
# every set field per target, and that an unsupported engine FAILS rendering.
# The live runtime acceptance (helm-install the heterogeneous config on kind and
# confirm all three targets collect with the right engines) is the separate
# CI-only job `helm-heterogeneous-runtime` (see .github/workflows/ci.yml).
#
# Run as CI job `helm-target-engine-render-selftest`.
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
chart="${here}/../../../deploy/helm/signals"

pass=0
fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

if ! command -v helm >/dev/null 2>&1; then
  echo "helm not found on PATH" >&2
  exit 1
fi
if [ ! -d "$chart" ]; then
  echo "chart not found at ${chart}" >&2
  exit 1
fi

tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT

# extract_targets <render-output-file> — print only the signals.yaml `targets:`
# block from a `helm template` render (the ConfigMap data value), de-indented.
extract_targets() {
  awk '/signals.yaml: \|/{f=1;next} f&&/^---/{exit} f{sub(/^    /,"");print}' "$1"
}

# ---------------------------------------------------------------------------
# (a) single non-PostgreSQL target: engine rendered + engine-aware port, and
#     NO PostgreSQL `postgres` dbname borrowed for a non-PG engine.
# ---------------------------------------------------------------------------
echo "== (a) single MySQL target =="
single="${tmp}/single.yaml"
if helm template t "$chart" \
  --set target.host=mysql.example.com \
  --set target.engine=mysql \
  --set target.sslmode=require \
  >"$single" 2>"${tmp}/single.err"; then
  body="$(extract_targets "$single")"
  if printf '%s' "$body" | grep -q 'engine: mysql'; then ok "single target renders engine: mysql"; else bad "single target is MISSING engine: mysql (the #976 defect)"; fi
  if printf '%s' "$body" | grep -q 'port: 3306'; then ok "single MySQL target defaults to port 3306"; else bad "single MySQL target did not default to port 3306"; fi
  if printf '%s' "$body" | grep -q 'dbname: postgres'; then bad "single MySQL target borrowed the PostgreSQL 'postgres' dbname (ECONN-R002)"; else ok "single MySQL target carries no implicit 'postgres' dbname"; fi
  if printf '%s' "$body" | grep -q 'name: default'; then ok "single target name is 'default'"; else bad "single target name is not 'default'"; fi
else
  bad "single MySQL target failed to render: $(cat "${tmp}/single.err")"
fi

# ---------------------------------------------------------------------------
# (b) heterogeneous 2x PostgreSQL + 1x MySQL targets[] list: each target
#     carries the correct engine and all set fields.
# ---------------------------------------------------------------------------
echo "== (b) heterogeneous 2 PostgreSQL + 1 MySQL =="
hetvals="${tmp}/het-values.yaml"
cat >"$hetvals" <<'YAML'
targets:
  - name: pg1
    host: pg1.example.com
    engine: postgresql
    dbname: postgres
    user: signals
    sslmode: verify-full
    sslRootCertFile: /etc/signals/ca.crt
  - name: pg2
    host: pg2.example.com
    dbname: postgres
    user: signals
    sslmode: require
  - name: my1
    host: mysql1.example.com
    engine: mysql
    user: signals
    sslmode: verify-full
    authMethod: secret_store
    secretRef: arn:aws:secretsmanager:us-east-1:123:secret:x
    secretJsonKey: password
    maxCacheTtl: 10m
    enabled: false
YAML
het="${tmp}/het.yaml"
if helm template t "$chart" -f "$hetvals" >"$het" 2>"${tmp}/het.err"; then
  body="$(extract_targets "$het")"
  # three targets rendered (de-indented list items carry a 2-space indent)
  n="$(printf '%s\n' "$body" | grep -c -- '- name: ')"
  if [ "$n" -eq 3 ]; then ok "heterogeneous list renders 3 targets"; else bad "expected 3 targets, rendered ${n}"; fi
  # pg1: explicit postgresql + its CA path
  pg1="$(printf '%s' "$body" | awk '/- name: pg1$/{f=1;next} /- name: /{f=0} f')"
  if printf '%s' "$pg1" | grep -q 'engine: postgresql'; then ok "pg1 renders engine: postgresql"; else bad "pg1 missing engine: postgresql"; fi
  if printf '%s' "$pg1" | grep -q 'port: 5432'; then ok "pg1 defaults to port 5432"; else bad "pg1 did not default to port 5432"; fi
  if printf '%s' "$pg1" | grep -q 'sslrootcert_file: /etc/signals/ca.crt'; then ok "pg1 renders sslrootcert_file"; else bad "pg1 missing sslrootcert_file"; fi
  # pg2: engine omitted -> no engine line (EffectiveEngine == postgresql), port 5432
  pg2="$(printf '%s' "$body" | awk '/- name: pg2$/{f=1;next} /- name: /{f=0} f')"
  if printf '%s' "$pg2" | grep -q 'engine:'; then bad "pg2 rendered an engine line (should be omitted = default postgresql)"; else ok "pg2 omits engine (default postgresql)"; fi
  if printf '%s' "$pg2" | grep -q 'port: 5432'; then ok "pg2 defaults to port 5432"; else bad "pg2 did not default to port 5432"; fi
  # my1: MySQL + all set fields, no implicit postgres dbname
  my1="$(printf '%s' "$body" | awk '/- name: my1$/{f=1;next} /- name: /{f=0} f')"
  if printf '%s' "$my1" | grep -q 'engine: mysql'; then ok "my1 renders engine: mysql"; else bad "my1 MISSING engine: mysql (the #976 defect)"; fi
  if printf '%s' "$my1" | grep -q 'port: 3306'; then ok "my1 defaults to port 3306"; else bad "my1 did not default to port 3306"; fi
  if printf '%s' "$my1" | grep -q 'dbname: postgres'; then bad "my1 borrowed the PostgreSQL 'postgres' dbname"; else ok "my1 carries no implicit 'postgres' dbname"; fi
  if printf '%s' "$my1" | grep -q 'auth_method: secret_store'; then ok "my1 renders auth_method: secret_store"; else bad "my1 missing auth_method"; fi
  if printf '%s' "$my1" | grep -q 'secret_ref: arn:aws:secretsmanager:us-east-1:123:secret:x'; then ok "my1 renders secret_ref"; else bad "my1 missing secret_ref"; fi
  if printf '%s' "$my1" | grep -q 'secret_json_key: password'; then ok "my1 renders secret_json_key"; else bad "my1 missing secret_json_key (was silently dropped pre-#976)"; fi
  if printf '%s' "$my1" | grep -q 'max_cache_ttl: 10m'; then ok "my1 renders max_cache_ttl"; else bad "my1 missing max_cache_ttl (was silently dropped pre-#976)"; fi
  if printf '%s' "$my1" | grep -q 'enabled: false'; then ok "my1 renders enabled: false"; else bad "my1 missing enabled: false (was silently dropped pre-#976)"; fi
else
  bad "heterogeneous render failed: $(cat "${tmp}/het.err")"
fi

# ---------------------------------------------------------------------------
# (c) an unsupported engine must FAIL rendering (never silently default to
#     PostgreSQL). Guarded by both values.schema.json and a template `fail`.
# ---------------------------------------------------------------------------
echo "== (c) unsupported engine fails rendering =="
if helm template t "$chart" --set target.host=x --set target.engine=cockroach >/dev/null 2>"${tmp}/bad.err"; then
  bad "an unsupported engine (cockroach) rendered successfully — it must fail"
else
  if grep -qiE 'cockroach|engine|must be one of' "${tmp}/bad.err"; then ok "unsupported engine (cockroach) fails rendering with an actionable error"; else bad "unsupported engine failed but the error did not mention the engine: $(cat "${tmp}/bad.err")"; fi
fi

# ---------------------------------------------------------------------------
# (d) FALSE/0/EMPTY PRESERVATION (#976, HMT-R010): an explicitly-set
#     semantically-valid false / "" value must SURVIVE the render verbatim, not
#     be dropped or overridden by a chart default/Helm truthiness.
# ---------------------------------------------------------------------------
echo "== (d) false/0/empty preservation =="
fevals="${tmp}/fe-values.yaml"
cat >"$fevals" <<'YAML'
targets:
  - name: pgnodb
    host: pg.example.com
    engine: postgresql
    dbname: ""
  - name: disabled
    host: d.example.com
    enabled: false
  - name: explicitport
    host: p.example.com
    engine: postgresql
    port: 15432
YAML
fe="${tmp}/fe.yaml"
if helm template t "$chart" -f "$fevals" >"$fe" 2>"${tmp}/fe.err"; then
  body="$(extract_targets "$fe")"
  pgnodb="$(printf '%s' "$body" | awk '/- name: pgnodb$/{f=1;next} /- name: /{f=0} f')"
  if printf '%s' "$pgnodb" | grep -q 'dbname: ""'; then ok "explicit empty dbname renders dbname: \"\""; else bad "explicit empty dbname was dropped"; fi
  if printf '%s' "$pgnodb" | grep -q 'dbname: postgres'; then bad "explicit empty dbname was overridden to postgres (false-preservation footgun)"; else ok "explicit empty dbname NOT overridden to postgres"; fi
  dis="$(printf '%s' "$body" | awk '/- name: disabled$/{f=1;next} /- name: /{f=0} f')"
  if printf '%s' "$dis" | grep -q 'enabled: false'; then ok "explicit enabled: false survives render"; else bad "explicit enabled: false was dropped/defaulted"; fi
  ep="$(printf '%s' "$body" | awk '/- name: explicitport$/{f=1;next} /- name: /{f=0} f')"
  if printf '%s' "$ep" | grep -q 'port: 15432'; then ok "explicit non-default port survives render"; else bad "explicit port overridden by the engine default"; fi
else
  bad "false/0/empty render failed: $(cat "${tmp}/fe.err")"
fi

# ---------------------------------------------------------------------------
# (e) port: 0 is schema-invalid (minimum 1) and MUST fail render — there is no
#     valid-zero port; the fail-closed guard proves 0 is not silently accepted.
# ---------------------------------------------------------------------------
echo "== (e) invalid port 0 fails rendering =="
if helm template t "$chart" --set target.host=x --set target.port=0 >/dev/null 2>"${tmp}/p0.err"; then
  bad "port 0 rendered successfully — it must fail the schema minimum"
else
  if grep -qiE 'minimum|port' "${tmp}/p0.err"; then ok "port 0 fails rendering (schema minimum)"; else bad "port 0 failed but the error did not mention the port: $(cat "${tmp}/p0.err")"; fi
fi

echo
echo "helm-target-engine-render-test: ${pass} passed, ${fail} failed"
if [ "$fail" -ne 0 ]; then
  exit 1
fi
