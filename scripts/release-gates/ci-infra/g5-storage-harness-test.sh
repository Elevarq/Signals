#!/usr/bin/env bash
# g5-storage-harness-test.sh — static regression for the #942 G5 harness defect.
# Guards the invariants of provision-storage.sh so the swallowed-failure /
# superuser-target / double-zero-count defect cannot silently return. (The live
# G5 behaviour — real NFS/SMB/ACL export — runs in CI's G5 job and the
# qualify-candidate g5 gate; this guards the harness contract everywhere.)
# Run as CI job `g5-storage-harness-selftest`.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
ps="${here}/provision-storage.sh"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

[ -f "$ps" ] || { echo "provision-storage.sh not found"; exit 1; }
code="$(grep -vE '^\s*#' "$ps")"   # executable lines only (ignore explanatory comments)

# 1) least-privilege target declared via CONFIG + password_env — never the
#    postgres superuser, never a DSN-embedded password (candidate add-target
#    rejects a DSN password, CONNECT-FC006/#950).
if grep -q 'user: signals_ro' <<< "$code"; then ok "G5 config target uses the least-priv signals_ro role"; else bad "G5 config target does not use signals_ro"; fi
if grep -q 'password_env: PGPW' <<< "$code"; then ok "G5 supplies credentials via password_env (product-supported source)"; else bad "G5 does not use password_env (config credential source)"; fi
if grep -q 'user: postgres' <<< "$code"; then bad "G5 config target is the postgres SUPERUSER (Signals refuses rolsuper)"; else ok "G5 config target is not the postgres superuser"; fi
if grep -qE 'postgres://[^@ ]*:[^@ ]*@' <<< "$code"; then bad "G5 uses a DSN with an embedded password (candidate add-target rejects it, #950)"; else ok "G5 uses no DSN with an embedded password"; fi
if grep -q 'signalsctl .*add-target' <<< "$code"; then bad "G5 still calls signalsctl add-target (use config + password_env, #950)"; else ok "G5 registers via config, not signalsctl add-target"; fi

# 2) authenticated readiness + least-priv provisioning via the shared #934 helpers
if grep -q 'jkl-db-readiness.sh' <<< "$code"; then ok "G5 sources the shared DB-readiness helpers"; else bad "G5 does not source jkl-db-readiness.sh"; fi
for fn in pg_server_ready pg_provision_ro pg_verify_ro; do
  if grep -q "$fn" <<< "$code"; then ok "G5 calls ${fn} (authenticated readiness/provisioning)"; else bad "G5 does not call ${fn}"; fi
done

# 3) collect must FAIL LOUD (no `|| true` swallow)
if grep -qE 'signalsctl .*collect.*[|][|] true' <<< "$code"; then
  bad "G5 collect still swallowed with '|| true'"
else
  ok "G5 collect is fail-loud (no '|| true' swallow)"
fi

# TC-RID-G5. Bare "collect" prints help and returns zero. Require a real
# command and match successful evidence with the actual delivered snapshot.
if grep -q 'signalsctl .*collect now --force' <<<"$code" && grep -q 'g5-current.py' <<<"$code" &&
   grep -q 'scheduled export written' <<<"$code"; then
  ok "G5 checks the requested collection against its delivered ZIP"
else
  bad "G5 accepts help output or a previous delivery"
fi

# 4) target registration verified before expecting an export
if grep -q 'signalsctl .*status' <<< "$code"; then ok "G5 verifies target registration (signalsctl status) before export"; else bad "G5 does not verify target registration"; fi

# 5) robust zip count — no `grep -c . || echo 0` double-zero bug
if grep -q 'grep -c . || echo 0' <<< "$code"; then
  bad "G5 still uses the 'grep -c . || echo 0' double-zero count (integer-expression bug)"
else
  ok "G5 rejects the ambiguous count fallback"
fi

# 6) candidate container START is FAIL-LOUD — the `docker run` of the candidate
#    image must not be suppressed with `|| true` (that hid a start failure behind
#    an opaque readiness timeout; reviewer finding on PR #946).
if grep -E 'CANDIDATE_IMAGE_DIGEST.*[|][|] true' <<< "$code" >/dev/null; then
  bad "G5 candidate container start is still suppressed with '|| true'"
else
  ok "G5 candidate container start is fail-loud (no '|| true' on the candidate docker run)"
fi

# 6b) zip resolution must not expand a `*.zip` glob in the UNPRIVILEGED shell on a
#     0750 signals-owned dir (that leaves a literal glob -> ls error under set -e);
#     match and open the ZIP inside the consumer process.
if grep -qE 'sudo ls .*\*\.zip' <<< "$code"; then
  bad "G5 resolves the zip via a pre-sudo glob ('sudo ls \${dir}/*.zip') — use sudo find"
else
  ok "G5 avoids pre-sudo expansion on the signals-owned directory"
fi

# 6c) NFS/SMB mount points under root-owned /mnt must be created with sudo
#     (a bare `mkdir -p /mnt/...` is Permission denied on the hosted runner).
if grep -qE '(^|[^o] )mkdir -p /mnt/' <<< "$code"; then
  bad "G5 creates a /mnt mount point without sudo (Permission denied on the runner)"
else
  ok "G5 creates /mnt mount points with sudo"
fi

# 7) a crash-looped candidate is detected (running-state check), not waited out.
if grep -q 'State.Running' <<< "$code"; then
  ok "G5 detects a non-running (crash-looped) candidate and surfaces its logs"
else
  bad "G5 does not detect a crash-looped candidate (no running-state check)"
fi

# 8) cross-uid consumer read must not HARD-depend on POSIX setfacl (NFS/CIFS return
#    "Operation not supported", #950) — it is verified via a shared-group consumer
#    (the contract's "shared groups"), with ACL best-effort off ext4.
if grep -qE 'useradd .*-g .*(SHARED_GID|signalsshare)|usermod .*-g .*SHARED_GID' <<< "$code" \
   && grep -q 'sudo -u g5consumer' <<< "$code"; then
  ok "G5 verifies cross-uid read via a shared-group consumer (ext4/NFS/CIFS)"
else
  bad "G5 does not use a shared-group consumer for the cross-uid read"
fi
if grep -q 'acl_supported' <<< "$code" && ! grep -qE '^\s*sudo setfacl[^|]*$' <<< "$code"; then
  ok "G5 DETECTS per-mount ACL capability (no filesystem-type assumption); access OUTCOME is the hard assertion"
else
  bad "G5 hard-depends on setfacl (should detect capability + assert the access outcome)"
fi

# RID-R009 (#1039): remote-storage identity / denial / interruption legs.
# Behavioral verdicts run in the qualification G5 job; these guards pin the
# legs' presence, their helper bodies' load-bearing assertions, and the
# bounded-execution contract — leg-scoped and body-scoped so a no-op helper
# or stray string elsewhere in the file cannot satisfy them.
fn_body() { awk "/^$1\(\)/,/^}/" "$ps"; }

# Custom identity: the FULL real-export assertion path runs under a remapped
# NON-default uid on both backends (exact invocations, not substrings).
if grep -q 'signals_export_onto /mnt/g5-nfs nfs-custom 077' "$ps" \
   && grep -q 'signals_export_onto /mnt/g5-smb smb-custom 077' "$ps"; then
  ok "G5 custom-identity legs run the full real-export path on NFS+SMB (RID-R009)"
else
  bad "G5 custom-identity legs missing or not using signals_export_onto (RID-R009)"
fi
# The candidate always runs as its IMAGE identity (candidate-runtime
# invariant: no --user); the SELECTED identity is exercised through the
# backend mapping, and the delivered artifact's ownership must prove it.
rbody="$(fn_body nfs_remap)"
if grep -q 'nfs_remap "${CUSTOM_UID}"' "$ps" && grep -q 'anonuid=${anonuid}' <<< "$rbody" \
   && grep -qE 'uid=\$\{CUSTOM_UID\},' "$ps" \
   && grep -qc "stat -c '%u'" "$ps" >/dev/null && [ "$(grep -c 'CUSTOM_UID' "$ps")" -ge 6 ] \
   && grep -q 'not owned by the selected identity' "$ps"; then
  ok "G5 custom legs remap the backend (NFS squash + CIFS uid=) and assert mapped artifact ownership == selected identity (RID-R009)"
else
  bad "G5 custom legs do not remap + assert the mapped identity outcome (RID-R009)"
fi

# Denial: exact invocations on both backends; helper body must run the real
# container as the selected identity, assert C7 reports the denial, and
# assert NO ZIP publishes on the backend.
if grep -q 'signals_export_denied /mnt/g5-nfs nfs-denial' "$ps" \
   && grep -q 'signals_export_denied /mnt/g5-smb smb-denial' "$ps"; then
  ok "G5 denial legs invoked on NFS+SMB (RID-R009)"
else
  bad "G5 denial legs missing (RID-R009)"
fi
dbody="$(fn_body signals_export_denied)"
if grep -q 'doctor --check C7' <<< "$dbody" && grep -q 'SIGNALS_UID' <<< "$dbody" \
   && grep -qE "name ['\"]?[*]\.zip" <<< "$dbody" && grep -qi 'publish' <<< "$dbody" \
   && grep -q 'docker run' <<< "$dbody"; then
  ok "G5 denial helper asserts C7-for-the-identity + no published ZIP via a real container (RID-R009)"
else
  bad "G5 denial helper body lacks the C7/identity/no-ZIP/container assertions (RID-R009)"
fi

# Interruption: exact invocations; body must bound every probe with timeout,
# assert on the SERVER-SIDE export root, check daemon liveness, forbid a new
# valid ZIP during the outage, and re-run the FULL collect assertions after
# the server returns.
if grep -q 'signals_export_interrupted' "$ps" \
   && grep -qE 'signals_export_interrupted .*nfs-interrupt' "$ps" \
   && grep -qE 'signals_export_interrupted .*smb-interrupt' "$ps"; then
  ok "G5 interruption legs invoked on NFS+SMB (RID-R009)"
else
  bad "G5 interruption legs missing (RID-R009)"
fi
ibody="$(fn_body signals_export_interrupted)"
if grep -qE 'timeout [0-9]+' <<< "$ibody" && grep -q 'srv_root' <<< "$ibody" \
   && grep -qE "name ['\"]?[*]\.zip" <<< "$ibody" && grep -q 'State.Running' <<< "$ibody" \
   && grep -q 'g5_collect_assert' <<< "$ibody"; then
  ok "G5 interruption helper: bounded probes, server-side outage assertions, liveness, full recovery assertions (RID-R009)"
else
  bad "G5 interruption helper body lacks bounded/server-side/liveness/recovery assertions (RID-R009)"
fi
# The interruption mounts themselves must be bounded (no hard-mount D-state).
if grep -qE 'nfs_remap [^|]*soft,timeo' "$ps" && grep -qE ',soft,echo_interval' "$ps"; then
  ok "G5 interruption legs use soft/timeout mount options (bounded; no hard-mount hang) (RID-R009)"
else
  bad "G5 interruption legs lack soft/timeout mount options (hard-mount D-state hang risk) (RID-R009)"
fi
# The shared full-assertion helper must exist and be used by the DEFAULT path
# too (recovery runs the same assertions, not a weaker copy).
obody="$(fn_body signals_export_onto)"
if grep -q 'g5_collect_assert' <<< "$obody" && [ -n "$(fn_body g5_collect_assert)" ]; then
  ok "G5 recovery reuses the default legs' full collect assertions (g5_collect_assert) (RID-R009)"
else
  bad "G5 recovery does not share the default full-assertion path (RID-R009)"
fi

# Evidence must record the extended backend list.
if grep -q 'nfs-custom,nfs-denial,nfs-interrupt,smb-custom,smb-denial,smb-interrupt' "$ps"; then
  ok "G5 evidence records the remote identity/denial/interruption backends (RID-R009)"
else
  bad "G5 evidence does not record the new remote legs (RID-R009)"
fi
# Never weaken: the original default legs must remain intact.
if grep -q 'signals_export_onto /mnt/g5-nfs nfs 077' "$ps" && grep -q 'signals_export_onto /mnt/g5-smb smb 077' "$ps"; then
  ok "G5 default NFS/SMB export legs unchanged (no weakening)"
else
  bad "G5 default NFS/SMB export legs were altered (RID-R009 forbids weakening)"
fi

bash "$here/candidate-runtime-test.sh" || bad "private candidate runtime checks failed"
python3 "$here/g5-current-test.py" || bad "G5 request-to-ZIP rejection checks failed"

echo "G5-STORAGE-HARNESS SELFTEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
