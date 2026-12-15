#!/usr/bin/env bash
#
# G5 shared-storage provisioning + ACTUAL Signals export operations (#2/#3/#4).
#
# For each backend (local bind, NFS, SMB/CIFS) this stands up a REAL server,
# mounts it, then runs the CANDIDATE Signals image (as the runtime uid, against a
# live PostgreSQL target) to perform an ACTUAL scheduled export onto the backend
# — not a generic `printf`. It asserts: Signals wrote a snapshot ZIP as the
# runtime uid under a hostile umask, the ZIP is group-read mode 0640 (revised
# SAR-R002 / RID-R003, #1036), and a DIFFERENT-uid
# consumer reads it (shared group + POSIX ACL). G5_NFS_SMB_WIRED is set by the
# caller ONLY after the NFS and SMB real-export assertions pass here.
#
# #4: if kernel nfsd is unavailable on the hosted runner, falls back to userspace
# nfs-ganesha. NFS is never silently skipped — if neither works it fails loud.
#
# Env: CANDIDATE_IMAGE_DIGEST (required), SIGNALS_UID (10001), CONSUMER_UID (1001).
# Exit 0 = bind + named volume + NFS + SMB all exercised a real Signals export with passing
#          assertions; non-zero otherwise.

set -euo pipefail

: "${CANDIDATE_IMAGE_DIGEST:?G5 requires CANDIDATE_IMAGE_DIGEST}"
bash "$(dirname "$0")/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image
SIGNALS_UID="${SIGNALS_UID:-10001}"
CONSUMER_UID="${CONSUMER_UID:-1001}"
SHARED_GID="${SHARED_GID:-20001}"
TOKEN="g5-local-only-token-abcdefghijklmnopqrstuv"
net="g5net"

sudo apt-get update -qq
sudo apt-get install -y -qq nfs-common cifs-utils acl samba >/dev/null

# #942: reuse the #934 shared DB-fixture readiness/provisioning helpers so the G5
# target is an authenticated, least-privilege role — never the postgres superuser
# (Signals hard-refuses rolsuper). pg_isready alone does not prove the role can
# log in, and the old target DSN used the superuser, which Signals rejects.
# shellcheck source=scripts/release-gates/ci-infra/jkl-db-readiness.sh
. "$(dirname "$0")/jkl-db-readiness.sh"

docker network create "${net}" >/dev/null 2>&1 || true
docker run -d --name g5-pg --network "${net}" -e POSTGRES_PASSWORD=pw postgres:17 >/dev/null
# Prove the real server is serving (authenticated TCP), provision the least-priv
# signals_ro monitoring role FAIL-LOUD, and prove it authenticates — BEFORE any
# add-target. Each fails closed (set -e).
pg_server_ready g5-pg postgres pw
pg_provision_ro g5-pg postgres pw signals_ro pw
pg_verify_ro    g5-pg signals_ro pw postgres

sudo groupadd -g "${SHARED_GID}" signalsshare 2>/dev/null || true
# #950: a REAL different-uid consumer that is a MEMBER of the shared group, so the
# mandatory cross-uid read is verified via the contract's "shared group" mechanism
# on EVERY backend regardless of whether that particular mount supports POSIX ACLs.
# POSIX-ACL support depends on the server/protocol/filesystem/mount (NOT a blanket
# property of NFS or CIFS): this runner's NFS mount returned setfacl "Operation not
# supported" (run 48845963412 G5[nfs]), but another server/mount may support it —
# so the harness DETECTS ACL capability at runtime and asserts the access OUTCOME.
# Let the system assign a FREE uid (forcing uid 1001 collided with an existing
# runner account -> useradd failed); FAIL LOUD if the consumer cannot be created
# (no silent swallow), then use its real uid for the ACL grant.
if ! id g5consumer >/dev/null 2>&1; then
  sudo useradd -M -N -g "${SHARED_GID}" g5consumer \
    || { echo "G5: FAIL — cannot create the cross-uid consumer account g5consumer" >&2; exit 1; }
fi
CONSUMER_UID="$(id -u g5consumer)"
[ "${CONSUMER_UID}" != "${SIGNALS_UID}" ] \
  || { echo "G5: FAIL — consumer uid ${CONSUMER_UID} equals the signals uid; not a cross-uid test" >&2; exit 1; }
echo "G5: cross-uid consumer g5consumer uid=${CONSUMER_UID} primary-group=signalsshare(${SHARED_GID})"

volume_name=""
volume_view=""
cleanup() {
  if [ -n "$volume_name" ]; then
    docker rm -f g5sig-volume >/dev/null 2>&1 || true
    if mountpoint -q "$volume_view"; then sudo umount "$volume_view"; fi
    docker volume rm "$volume_name" >/dev/null
  fi
  docker rm -f g5-pg >/dev/null 2>&1 || true
  docker rm -f g5-ganesha >/dev/null 2>&1 || true
  sudo umount /mnt/g5-nfs /mnt/g5-smb 2>/dev/null || true
  if [ -n "${nfs_root:-}" ]; then sudo exportfs -u "localhost:${nfs_root}" 2>/dev/null || true; fi
  docker network rm "${net}" >/dev/null 2>&1 || true
  rm -f "${CFG:-}" 2>/dev/null || true
}
# shellcheck source=scripts/release-gates/ci-infra/capture-gate-diagnostics.sh
. "$(dirname "$0")/capture-gate-diagnostics.sh"
# Capture diagnostics (container logs/state, mounts, df) BEFORE teardown,
# preserving the original exit code (#923).
on_exit() { local rc=$?; capture_gate_diagnostics g5-storage || true; cleanup; exit "${rc}"; }
trap on_exit EXIT

# signals_export_onto: run the candidate Signals as the runtime uid, exporting a
# REAL snapshot onto $1 (a mounted backend dir), then assert a Signals-written
# ZIP appears (0640, share-group read) and the consumer uid can read it via
# shared-group membership. $2 = backend name,
# $3 = umask to impose.
signals_export_onto() {
  local dir="$1" name="$2" umsk="$3" cname="g5sig-${2}"
  local source="${4:-$dir}"
  sudo chown "${SIGNALS_UID}:${SHARED_GID}" "${dir}"
  sudo chmod 2770 "${dir}"                     # pre-existing, NOT world-writable, not 777
  docker rm -f "${cname}" >/dev/null 2>&1 || true
  echo "G5[${name}]: candidate Signals exports a REAL snapshot onto ${name} (uid ${SIGNALS_UID}, umask ${umsk})"
  # FAIL LOUD on container start (#942 class): the suppressed `|| true` hid an
  # image-pull / invalid-flag start failure and left only an opaque readiness
  # timeout. Surface the docker error instead of swallowing it.
  if ! docker run -d --name "${cname}" --network "${net}" --user "${SIGNALS_UID}:${SIGNALS_UID}" --group-add "${SHARED_GID}" \
      -e SIGNALS_API_TOKEN="${TOKEN}" -e SIGNALS_LISTEN_ADDR="0.0.0.0:8081" \
      -e SIGNALS_ENV=dev -e SIGNALS_LOG_JSON=true -e SIGNALS_ALLOW_INSECURE_PG_TLS=true \
      -e SIGNALS_EXPORT_DEST="/inbox" -e SIGNALS_EXPORT_ON_COLLECT=true \
      -e PGPW=pw \
      -v "${CFG}:/etc/signals/signals.yaml:ro" \
      -v "${source}:/inbox" "${CANDIDATE_IMAGE_DIGEST}" \
      sh -ec 'umask "$1"; exec signals' _ "${umsk}" >/tmp/g5-run.log 2>&1; then
    echo "G5[${name}]: FAIL — candidate container did not start:" >&2
    sed 's/^/  docker-run: /' /tmp/g5-run.log >&2 || true
    return 1
  fi
  # Wait for the candidate API to be ready (no blind sleep). A crash-looped
  # container never becomes ready — detect it (running=false) and surface its
  # logs + exit code loud rather than waiting out the full timeout silently.
  local ready=""
  for _ in $(seq 1 20); do
    if docker exec "${cname}" signalsctl status >/dev/null 2>&1; then ready=1; break; fi
    [ "$(docker inspect -f '{{.State.Running}}' "${cname}" 2>/dev/null)" = "true" ] || break
    sleep 2
  done
  if [ -z "${ready}" ]; then
    echo "G5[${name}]: FAIL — candidate API never became ready (running=$(docker inspect -f '{{.State.Running}}' "${cname}" 2>/dev/null) exit=$(docker inspect -f '{{.State.ExitCode}}' "${cname}" 2>/dev/null)):" >&2
    docker logs --tail 40 "${cname}" 2>&1 | sed 's/^/  signals: /' >&2 || true
    docker rm -f "${cname}" >/dev/null 2>&1 || true
    return 1
  fi
  # A zero CLI exit can also mean WARN (e.g. no destination). Require C7
  # to report OK for the actual runtime identity and exchange on each leg.
  if ! docker exec "$cname" sh -ec 'umask "$1"; exec signalsctl doctor --check C7 --json' _ "$umsk" |
       python3 "$(dirname "$0")/g5-current.py" --doctor "$SIGNALS_UID"; then
    echo "G5[$name]: export_dest_writable failed" >&2
    return 1
  fi
  echo "G5[$name]: C7 PASS /inbox uid=$SIGNALS_UID umask=$umsk"
  # API readiness can precede initial delivery. Wait for its completion
  # callback before forcing another cycle. In-flight deliveries coalesce.
  local baseline=""
  for _ in $(seq 1 20); do
    if docker logs "${cname}" 2>&1 | grep -F '"msg":"scheduled export written"' >/dev/null &&
       sudo -u g5consumer sh -ec 'set -- "$1"/*.zip; test -r "$1"' _ "$dir"; then
      baseline=1
      break
    fi
    sleep 2
  done
  [ -n "$baseline" ] || { echo "G5[$name]: no completed initial delivery" >&2; return 1; }
  # #950: the LEAST-PRIV signals_ro target is declared in the MOUNTED config with
  # password_env=PGPW — the product-supported credential source. candidate
  # add-target REJECTS a DSN-embedded password (CONNECT-FC006), so registration is
  # config-driven (the daemon registers the config target on collect), matching
  # provision-jkl.sh and the G3 producer. Trigger a collect FAIL-LOUD so Signals
  # produces a real export.
  if ! docker exec "${cname}" signalsctl collect now --force >/tmp/g5-collect.log 2>&1; then
    echo "G5[${name}]: FAIL — signalsctl collect failed:" >&2
    sed 's/^/  collect: /' /tmp/g5-collect.log >&2 || true
    docker rm -f "${cname}" >/dev/null 2>&1 || true
    return 1
  fi
  local request checker
  request="$(python3 -c 'import json,sys; print(json.load(sys.stdin)["request_id"])' </tmp/g5-collect.log)"
  [ -n "$request" ] && [ "$request" != None ] || { echo "G5: missing collect request ID" >&2; return 1; }
  checker="$(cat "$(dirname "$0")/g5-current.py")"
  # Verify the config-declared target actually registered (collection ran as it).
  if ! docker exec "${cname}" signalsctl status 2>/dev/null | grep -qiE 'g5-target|signals_ro|g5-pg'; then
    echo "G5[${name}]: FAIL — config target not registered after collect (signalsctl status)" >&2
    docker exec "${cname}" signalsctl status >&2 2>&1 || true
    docker rm -f "${cname}" >/dev/null 2>&1 || true
    return 1
  fi
  # A startup ZIP may appear first. Only the requested cycle counts.
  # Pass the checker over argv because g5consumer cannot traverse the CI
  # checkout. No database credentials or logs are command arguments.
  local zip=""
  for _ in $(seq 1 20); do
    zip="$(docker logs "${cname}" 2>&1 | sudo -u g5consumer python3 -c "$checker" "$request" "$dir")" ||
      { echo "G5[$name]: invalid requested collection or unreadable archive" >&2; return 1; }
    [ -n "$zip" ] && break
    sleep 2
  done
  if [ -z "$zip" ]; then
    echo "G5[$name]: no usable archive for collect request $request" >&2
    return 1
  fi
  local mode; mode="$(sudo stat -c '%a' "${zip}")"
  [ "${mode}" = "640" ] || { echo "G5[${name}]: FAIL — Signals export mode ${mode}, want 640 (revised SAR-R002: group-read, never world-read)" >&2; return 1; }
  # Read the unmodified artifact as the consumer. A post-export ACL
  # grant on the ZIP would hide a broken writer or mount.
  [ "$(sudo stat -c '%g' "${zip}")" = "${SHARED_GID}" ] || { echo "G5[$name]: wrong handoff group" >&2; return 1; }
  sudo -u g5consumer unzip -tq "${zip}" || { echo "G5[$name]: consumer could not read a valid ZIP" >&2; return 1; }
  # Probe ACL capability separately on disposable test data only.
  local acl_supported=yes probe
  probe="$(sudo mktemp "${dir}/.acl-probe.XXXXXX")"
  sudo setfacl -m "u:${CONSUMER_UID}:r--" "$probe" 2>/dev/null || acl_supported=no
  sudo rm -- "$probe"
  echo "G5[${name}]: POSIX ACL support on this mount = ${acl_supported}"
  docker rm -f "${cname}" >/dev/null 2>&1 || true
  echo "G5[${name}]: PASS — real Signals export written + consumer-read (uid ${SIGNALS_UID} umask ${umsk})"
}

# #950: config-declared least-priv target with password_env=PGPW (the product-
# supported credential source; `engine:` omitted -> defaults to postgresql). The
# daemon registers + collects this target — candidate add-target rejects a DSN
# password (CONNECT-FC006). export_dest/on_collect drive the real export to /inbox.
CFG="$(mktemp)"
cat > "${CFG}" <<'YAML'
env: dev
database:
  path: /data/signals.db
api:
  listen_addr: 0.0.0.0:8081
signals:
  min_snapshot_interval: 1s
  export_on_collect: true
  export_dest: /inbox
targets:
  - name: g5-target
    host: g5-pg
    port: 5432
    dbname: postgres
    user: signals_ro
    sslmode: disable
    password_env: PGPW
    enabled: true
YAML
# mktemp creates the file mode 0600 (owner-only); the candidate runs as uid 10001
# and must READ the mounted config, so make it world-readable. No secret lives in
# it — the credential is supplied via the PGPW env (password_env), never the file.
chmod 0644 "${CFG}"

echo "=== G5.bind (umask 022 and 077) ==="
b="$(mktemp -d)"; signals_export_onto "${b}" bind 022
b2="$(mktemp -d)"; signals_export_onto "${b2}" bind 077

# The writer uses a real Docker-managed local volume. Project its mount
# onto a disposable host path for the same non-root consumer and ACL checks.
# Only this isolated Linux runner provisions mounts. Signals stays non-root.
volume_view="$(mktemp -d)"
volume_name="$(docker volume create "signals-g5-$(cat /proc/sys/kernel/random/uuid)")"
volume_dir="$(docker volume inspect --format '{{.Mountpoint}}' "$volume_name")"
sudo mount --bind "$volume_dir" "$volume_view"
signals_export_onto "$volume_view" volume 077 "$volume_name"
sudo umount "$volume_view"
docker volume rm "$volume_name" >/dev/null
volume_name=""
rmdir "$volume_view"

echo "=== G5.nfs (kernel nfsd, else userspace nfs-ganesha; #4) ==="
sudo apt-get install -y -qq nfs-kernel-server >/dev/null || true
nfs_root="$(mktemp -d)"; sudo chown "${SIGNALS_UID}:${SHARED_GID}" "${nfs_root}"; sudo mkdir -p /mnt/g5-nfs
nfs_ok=0
if sudo modprobe nfsd 2>/dev/null && sudo systemctl start nfs-kernel-server 2>/dev/null; then
  # /etc/exports.d is not guaranteed to exist on the runner (tee failed: "No such
  # file or directory"); create it before writing the export fragment.
  sudo mkdir -p /etc/exports.d
  echo "${nfs_root} localhost(rw,sync,no_subtree_check,all_squash,anonuid=${SIGNALS_UID},anongid=${SHARED_GID})" | sudo tee /etc/exports.d/g5.exports >/dev/null
  sudo exportfs -ra && sudo mount -t nfs -o vers=4 localhost:"${nfs_root}" /mnt/g5-nfs && nfs_ok=1
fi
if [ "${nfs_ok}" = 0 ]; then
  echo "G5: kernel nfsd unavailable on this runner — falling back to userspace nfs-ganesha (#4)"
  # nfs-ganesha is a USERSPACE NFS server (no kernel nfsd module), installed from
  # the distro package — so it works where kernel nfsd cannot load. VFS FSAL
  # exports the local dir; the client mounts localhost:2049.
  if sudo apt-get install -y -qq nfs-ganesha nfs-ganesha-vfs >/dev/null 2>&1; then
    sudo mkdir -p /etc/ganesha
    sudo tee /etc/ganesha/ganesha.conf >/dev/null <<GANESHA
NFS_CORE_PARAM { Protocols = 4; }
EXPORT {
  Export_Id = 1;
  Path = ${nfs_root};
  Pseudo = /export;
  Access_Type = RW;
  Squash = All_Squash;
  Anonymous_Uid = ${SIGNALS_UID};
  Anonymous_Gid = ${SHARED_GID};
  FSAL { Name = VFS; }
}
GANESHA
    sudo ganesha.nfsd -f /etc/ganesha/ganesha.conf -L /tmp/ganesha.log 2>/dev/null || true
    sleep 5
    sudo mount -t nfs -o vers=4,port=2049 127.0.0.1:/export /mnt/g5-nfs && nfs_ok=1 || true
  fi
fi
[ "${nfs_ok}" = 1 ] || { echo "G5: FAIL — neither kernel NFS nor nfs-ganesha could serve NFS on this runner; a self-hosted runner / external NFS is required. NFS is NOT skipped." >&2; exit 3; }
signals_export_onto /mnt/g5-nfs nfs 077

echo "=== G5.smb (Samba) ==="
smb_root="$(mktemp -d)"; sudo chown "${SIGNALS_UID}:${SHARED_GID}" "${smb_root}"; sudo mkdir -p /mnt/g5-smb
(echo "smbpass"; echo "smbpass") | sudo smbpasswd -s -a root >/dev/null 2>&1 || true
sudo tee -a /etc/samba/smb.conf >/dev/null <<SMB
[g5share]
   path = ${smb_root}
   writable = yes
   guest ok = no
SMB
sudo systemctl restart smbd
sudo mount -t cifs //localhost/g5share /mnt/g5-smb \
  -o "username=root,password=smbpass,uid=${SIGNALS_UID},gid=${SHARED_GID},file_mode=0640,dir_mode=0770"
signals_export_onto /mnt/g5-smb smb 077

echo "G5: PASS — real Signals exports on bind + named volume + NFS + SMB, umask 022/077, different local UID read via the share group (server identity isolation untested), no 0777/root/privileged-container-for-signals"

# #944: record REAL-execution evidence (digest-bound), replacing the bare
# G5_NFS_SMB_WIRED env flag. Reaching this line means signals_export_onto
# succeeded fail-loud for EVERY backend (bind umask 022/077 + named volume + NFS + SMB), each
# with a real Signals export (0640, share-group read — revised SAR-R002) read
# by a different consumer uid in the shared group. The
# reviewer entrypoint verifies this file (digest + nfs/smb backends present).
python3 "$(dirname "$0")/emit-provision-evidence.py" \
  --out "${GATE_DIAG_DIR:-$(pwd)/gate-diagnostics}/g5-storage/g5-storage-evidence.json" \
  --digest "${CANDIDATE_IMAGE_DIGEST}" --gate G5.storage \
  --assertions real_export_written,mode_0640,consumer_read_ok,no_root_no_0777,doctor_c7_ok \
  --backends bind-022,bind-077,volume,nfs,smb
