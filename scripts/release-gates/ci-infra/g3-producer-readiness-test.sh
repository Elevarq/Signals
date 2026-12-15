#!/usr/bin/env bash
# g3-producer-readiness-test.sh — regression for the #943 G3-producer harness
# defects (the one live-DB gate harness not covered by #934/#942). Guards the
# invariants of g3-produce-evidence.sh so the #934-class socket-ping readiness
# race and the #942-class on-argv DB password cannot silently return. Analogous
# to jkl-db-readiness-test.sh's static guard. Run as CI job
# `g3-producer-readiness-selftest`.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
ps="${here}/g3-produce-evidence.sh"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

[ -f "$ps" ] || { echo "g3-produce-evidence.sh not found"; exit 1; }
code="$(grep -vE '^\s*#' "$ps")"   # executable lines only (ignore explanatory comments)

# 1) #942 class — NO DB auth password on the argv (`-p'...'`). MYSQL_PWD carries it.
if printf '%s' "$code" | grep -q -- "-p'"; then
  bad "G3 producer still passes a DB password on the argv (-p'...') — use MYSQL_PWD"
else
  ok "G3 producer passes no DB auth password on the argv (-p'...')"
fi
if printf '%s' "$code" | grep -q 'MYSQL_PWD'; then ok "G3 producer authenticates the MySQL family via MYSQL_PWD"; else bad "G3 producer does not use MYSQL_PWD for MySQL-family auth"; fi

# 2) #934 class — NO bare socket `*-admin ping` readiness; it must be an
#    authenticated TCP handshake (the init server answers the socket early).
if printf '%s' "$code" | grep -qE '(mariadb-admin|mysqladmin) ping'; then
  bad "G3 producer still gates readiness on a bare socket '*-admin ping' (#934 race)"
else
  ok "G3 producer does not gate readiness on a bare socket '*-admin ping'"
fi
if printf '%s' "$code" | grep -q -- '--protocol=TCP -h127.0.0.1 -P3306'; then
  ok "G3 producer MySQL readiness uses an authenticated TCP handshake (127.0.0.1:3306)"
else
  bad "G3 producer MySQL readiness is not over authenticated TCP"
fi
# the readiness must also prove an authenticated SELECT 1 (not just a ping)
if printf '%s' "$code" | grep -qE 'protocol=TCP.*SELECT 1|SELECT 1.*protocol=TCP' \
   || printf '%s' "$code" | grep -q 'SELECT 1'; then
  ok "G3 producer MySQL readiness proves an authenticated SELECT 1"
else
  bad "G3 producer MySQL readiness does not prove an authenticated SELECT 1"
fi

# 3) PostgreSQL readiness uses the shared authenticated helper (not pg_isready alone).
if printf '%s' "$code" | grep -q 'jkl-db-readiness.sh'; then ok "G3 producer sources the shared #934 DB-readiness helpers"; else bad "G3 producer does not source jkl-db-readiness.sh"; fi
if printf '%s' "$code" | grep -q 'pg_server_ready'; then ok "G3 producer PG readiness uses pg_server_ready (authenticated)"; else bad "G3 producer PG readiness does not use pg_server_ready"; fi

# 4) config-permissions across CONSECUTIVE legs (#943/#950 class): the restrictive
#    umask for the secret seed must be SCOPED (subshell) so it does not leak and
#    make later legs' configs 0600; and the per-leg config must be made readable by
#    the candidate uid. A bare 'umask 077' not in a subshell is the defect.
if printf '%s' "$code" | grep -qE '\(\s*umask 077\s*;'; then
  ok "G3 producer scopes 'umask 077' to the seed file (subshell) — no leak to later legs"
else
  bad "G3 producer sets a bare 'umask 077' that leaks process-wide to later legs' configs"
fi
# shellcheck disable=SC2016  # deliberate: grep the LITERAL ${work} string in $code
if printf '%s' "$code" | grep -q 'chmod 0644 "${work}/signals.yaml"'; then
  ok "G3 producer makes the per-leg config readable by the candidate uid (chmod 0644)"
else
  bad "G3 producer does not ensure the per-leg config is candidate-readable"
fi

# 4b) BEHAVIOURAL: reproduce the exact write-then-chmod pattern under a restrictive
#     umask and assert the config ends up OTHER-readable (what uid 10001 needs),
#     while a 0600 seed written under the same umask is NOT other-readable.
tdir="$(mktemp -d)"; ( umask 077
  printf 'seed\n' > "${tdir}/export-signing.key"     # (scoped) secret stays 0600
)
umask 077                                            # simulate the leaked ambient umask of a later leg
cat > "${tdir}/signals.yaml" <<'YML'
signals: {}
YML
chmod 0644 "${tdir}/signals.yaml"                    # the producer's remedy
cfg_mode="$(stat -c '%a' "${tdir}/signals.yaml" 2>/dev/null || stat -f '%Lp' "${tdir}/signals.yaml")"
key_mode="$(stat -c '%a' "${tdir}/export-signing.key" 2>/dev/null || stat -f '%Lp' "${tdir}/export-signing.key")"
umask 022
if [ "${cfg_mode}" = 644 ]; then ok "behavioural: config is candidate-readable (0644) even under a 077 umask"; else bad "behavioural: config mode ${cfg_mode} not candidate-readable under 077 umask"; fi
if [ "${key_mode}" = 600 ]; then ok "behavioural: secret seed stays 0600 (not other-readable)"; else bad "behavioural: seed mode ${key_mode} exposes the secret"; fi
rm -rf "${tdir}"

# 5) #955 signature-ENCODING regression (BEHAVIOURAL): manifest.json.sig is a
#    hex-encoded 64-byte Ed25519 signature; openssl -sigfile expects RAW bytes, so
#    the verifier MUST hex-decode first. Reproduce the defect + prove the fix with a
#    throwaway key: hex fed raw -> FAIL (the bug); hex-decoded -> PASS (the fix).
if command -v openssl >/dev/null 2>&1; then
  sdir="$(mktemp -d)"
  openssl genpkey -algorithm ed25519 -out "${sdir}/k.pem" 2>/dev/null
  printf 'manifest-bytes-under-test' > "${sdir}/msg"
  openssl pkeyutl -sign -inkey "${sdir}/k.pem" -rawin -in "${sdir}/msg" -out "${sdir}/sig.raw" 2>/dev/null
  xxd -p -c256 "${sdir}/sig.raw" | tr -d '\n' > "${sdir}/sig.hex"   # hex-encode, as the daemon writes it
  openssl pkey -in "${sdir}/k.pem" -pubout -out "${sdir}/pub.pem" 2>/dev/null
  if openssl pkeyutl -verify -pubin -inkey "${sdir}/pub.pem" -rawin -in "${sdir}/msg" -sigfile "${sdir}/sig.hex" >/dev/null 2>&1; then
    bad "#955 repro: hex sig fed raw unexpectedly verified (cannot reproduce the defect)"
  else
    ok "#955 repro: hex .sig fed raw to openssl -sigfile FAILS (reproduces the producer defect)"
  fi
  if openssl pkeyutl -verify -pubin -inkey "${sdir}/pub.pem" -rawin -in "${sdir}/msg" -sigfile "${sdir}/sig.raw" >/dev/null 2>&1; then
    ok "#955 fix: the hex-DECODED (raw 64-byte) sig verifies — the correction is sound"
  else
    bad "#955 fix: raw sig did not verify (openssl/environment issue)"
  fi
  rm -rf "${sdir}"
fi
# static: verify_manifest must hex-decode manifest.json.sig before openssl.
if printf '%s' "$code" | grep -q 'bytes.fromhex(open(sigp)'; then
  ok "G3 producer verify_manifest hex-decodes manifest.json.sig before openssl (#955)"
else
  bad "G3 producer verify_manifest does not hex-decode the sig (would feed hex raw to openssl)"
fi

# 6) #956 per-leg PINNED-KEY guard: the ORIGINAL PG14 failure had embedded==pinned
#    (hex-vs-raw, fixed above); the reviewer's "unpinned key" mode (signer uses an
#    instance key != pinned) is a DISTINCT class. Guard it: verify_manifest must
#    reject a manifest whose public_key != the pinned SIGNALS_EXPECTED_SIGNING_PUBKEY
#    (so an instance-key signature is caught), and the candidate's SAR-R005 fail-loud
#    (signkey.go) prevents a silent instance-key fallback when the seed is set.
if printf '%s' "$code" | grep -q 'SIGNALS_EXPECTED_SIGNING_PUBKEY' && printf '%s' "$code" | grep -qE 'pub != exp|public_key.*!=.*trusted|!= trusted'; then
  ok "G3 producer verify_manifest pins public_key == SIGNALS_EXPECTED_SIGNING_PUBKEY (rejects an unpinned/instance-key signer, #956)"
else
  bad "G3 producer does not pin the manifest public_key to the expected key (#956 unpinned-key mode unguarded)"
fi

# 7) #962/#970 CENTRALIZED client selection. admin_sql is the single engine->client
#    resolver used by readiness, role creation, server_version AND privilege
#    verification, so no step can independently pick a client incompatible with the
#    engine's image. The #962/#970 defect: verify_least_priv keyed on FAMILY and ran
#    `mysql||mariadb` for the singlestore leg, whose image ships NEITHER client ->
#    exit 127 -> FATAL before the candidate ran.
if printf '%s' "$code" | grep -q 'admin_sql()'; then
  ok "G3 producer defines admin_sql — the single engine->client resolver (#970)"
else
  bad "G3 producer has no admin_sql resolver — client selection is not centralized (#970)"
fi
# SingleStore resolves to the `singlestore` client with MYSQL_PWD (no -p on argv).
if printf '%s' "$code" | grep -qE 'singlestore -u root -N -e'; then
  ok "G3 producer admin_sql drives SingleStore via the singlestore client, MYSQL_PWD (#970)"
else
  bad "G3 producer admin_sql does not drive SingleStore via the singlestore client (#970)"
fi
if printf '%s' "$code" | grep -qE 'singlestore .* -p'; then
  bad "G3 producer passes -p on the argv to the singlestore client — use MYSQL_PWD (#970/#942)"
else
  ok "G3 producer passes no -p argv to the singlestore client (MYSQL_PWD) (#970/#942)"
fi
# verify_least_priv keys on ENGINE and routes through admin_sql — it must NOT pick a
# mysql/mariadb client directly (that is exactly what FATAL'd the singlestore leg).
vlp="$(awk '/^verify_least_priv\(\)/{f=1} f{print} /^}/{if(f)exit}' "$ps")"
if printf '%s' "$vlp" | grep -q 'admin_sql' \
   && ! printf '%s' "$vlp" | grep -qE 'mysql --protocol|mariadb --protocol'; then
  ok "G3 producer verify_least_priv routes through admin_sql (engine-keyed) — no hardcoded mysql/mariadb client (#970)"
else
  bad "G3 producer verify_least_priv still selects a mysql/mariadb client directly (singlestore image lacks it -> FATAL) (#970)"
fi

# 8) #963 ClickHouse query-log warm-up: the single-node ch leg MUST warm
#    system.query_log/query_thread_log (SYSTEM FLUSH LOGS) so the candidate's
#    query-log collectors do not hit UNKNOWN_TABLE on a fresh server.
if printf '%s' "$code" | grep -q 'SYSTEM FLUSH LOGS'; then
  ok "G3 producer warms ClickHouse system.query_log via SYSTEM FLUSH LOGS before collect (#963)"
else
  bad "G3 producer does not warm ClickHouse query_log (single-node query-log collectors fail UNKNOWN_TABLE, #963)"
fi

# 9) cleanup of the container-owned fixture temp dir must be a scoped sudo rm of the
#    mktemp dir (the candidate writes signals.db as uid 10001), never a broad chmod.
# shellcheck disable=SC2016  # require the literal nonempty-path guard
if printf '%s' "$code" | grep -Fq 'sudo rm -rf -- "${work:?}"' \
   && ! printf '%s' "$code" | grep -qE 'chmod -R 0?777|chmod -R a\+rwx'; then
  ok "G3 producer cleans the fixture temp dir with scoped 'sudo rm -rf \${work}' (no broad chmod)"
else
  bad "G3 producer fixture cleanup is not a scoped sudo rm (or uses a broad chmod)"
fi

# 10) #975 COLLECT-VERB guard (STRUCTURAL): run_candidate_collect must trigger an
#     EXPLICIT manual collection with `signalsctl ... collect now`, NOT the bare
#     `signalsctl ... collect` cobra command-group (no Run -> prints help, exits 0 ->
#     silent no-op; the leg then only passed because the daemon's autonomous
#     scheduler collected). Assert (a) the explicit trigger IS `collect now` and
#     (b) the bare form never returns as the trigger — i.e. no `collect` is
#     immediately followed by a redirection / `;` / `|| …` / end-of-line WITHOUT a
#     following `now`. We scan the signalsctl invocation lines (ignoring comments,
#     already stripped from $code) for a `collect` token whose next non-space token
#     is anything other than `now`.
#     We examine only the ACTUAL signalsctl INVOCATION lines — the `docker run …
#     signalsctl …` trigger — never the diagnostic `echo "… 'signalsctl collect
#     now' failed"` strings (those carry the verb in prose, not as a command), so a
#     reverted bare trigger cannot be masked by a prose echo.
sctl_invoke="$(printf '%s\n' "$code" | grep -E 'signalsctl' | grep -vE '^\s*echo ')"
sctl_collect="$(printf '%s\n' "${sctl_invoke}" | grep -E '\bcollect\b')"
# (a) the explicit trigger is invoked as `collect now`.
if printf '%s\n' "${sctl_collect}" | grep -qE 'signalsctl .*\bcollect[[:space:]][[:space:]]*now\b'; then
  ok "G3 producer triggers manual collection with 'signalsctl ... collect now' (#975)"
else
  bad "G3 producer does not trigger 'signalsctl ... collect now' — the bare 'collect' group is a silent no-op (#975)"
fi
# (b) NO bare 'collect' used as the trigger. On the invocation lines, strip the
#     legitimate `collect now`, then fail if a residual bare `collect` survives as a
#     command (immediately followed by `>` / `;` / `|` / `&` / `\` / EOL).
residual_bare="$(printf '%s\n' "${sctl_collect}" | sed 's/collect[[:space:]][[:space:]]*now//g' \
  | grep -E '\bcollect[[:space:]]*(>|;|\||&|\\|$)')"
if [ -n "${residual_bare}" ]; then
  bad "G3 producer still invokes the bare 'signalsctl ... collect' as the trigger (silent no-op) (#975)"
else
  ok "G3 producer does not invoke the bare 'signalsctl ... collect' as the trigger (#975)"
fi

bash "${here}/g3-fixture-safety-test.sh" || bad "G3 fixture lifecycle or ClickHouse credentials"

echo "G3-PRODUCER-READINESS TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
