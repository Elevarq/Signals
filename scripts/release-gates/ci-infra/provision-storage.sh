#!/usr/bin/env bash
# RID-R009. Only on disposable hosted Linux. Never run on a customer or shared host.
set -Eeuo pipefail
trap 'echo "G5 failure at ${BASH_SOURCE[0]}:$LINENO (exit $?)" >&2' ERR
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted ]]
here=$(cd "$(dirname "$0")" && pwd)
bash "$here/../validate-digest.sh" "$CANDIDATE_IMAGE_DIGEST" image
SIGNALS_UID=$(bash "$here/candidate-runtime.sh" uid)
SHARED_GID=20001
CUSTOM_UID=23105
net=g5net
TOKEN=g5-local-only-token-abcdefghijklmnopqrstuv
out="$GATE_DIAG_DIR/g5-storage"
mkdir -p "$out"
[[ ! -e "$out/receipts.jsonl" && ! -e "$out/g5-storage-evidence.json" ]]
work=$(mktemp -d)
CFG="$work/config"
cname=""
service=""
volume=""
# Limit every potentially blocking Docker call and restore the server before
# diagnostics. The workflow also bounds the whole process and its teardown.
docker() { timeout -k 5 90 docker "$@"; }
source "$here/capture-gate-diagnostics.sh"
source "$here/jkl-db-readiness.sh"
restore() {
  if [[ -n $service ]]; then sudo timeout 90 systemctl start "$service"; fi
  if [[ -n $cname ]]; then
    docker kill -s CONT "$cname" >/dev/null 2>&1
    logs | redact_secrets | grep -v '"msg":"http request"' | tail -20
  fi
}
cleanup() {
  if [[ -n $cname ]]; then docker rm -fv "$cname"; fi
  docker rm -f g5-pg >/dev/null
  docker network rm "$net" >/dev/null
  for d in /mnt/g5-{reader,nfs,smb,volume}; do
    mountpoint -q "$d" && sudo timeout 30 umount "$d"
  done
  if [[ -n $volume ]]; then docker volume rm "$volume"; fi
  sudo rm -f "$work/seed"
}
on_exit() { local rc=$?; trap - ERR; set +e; restore; capture_gate_diagnostics g5-storage; cleanup; exit "${rc}"; }
# A rejected setup must never tear down an earlier fixture.
containers=$(docker ps -a --format '{{.Names}}')
networks=$(docker network ls --format '{{.Name}}')
if grep -Eq '^(g5-pg$|g5sig-)' <<<"$containers" || grep -Fxq "$net" <<<"$networks"; then exit 1; fi
for d in /mnt/g5-{reader,nfs,smb,volume} /etc/exports.d/g5.exports; do
  [[ ! -e $d && ! -L $d ]]
done
trap on_exit EXIT
trap 'exit 124' TERM INT
sudo apt-get update -qq
sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq nfs-common nfs-kernel-server cifs-utils acl samba python3-cryptography inotify-tools >/dev/null
sudo groupadd -g "$SHARED_GID" signalsshare
sudo useradd -M -N -g "$SHARED_GID" g5consumer
sudo useradd -M -N -g "$SHARED_GID" g5writer
reader=$(id -u g5consumer)
smb_owner=$(id -u g5writer)
[[ $reader != "$SIGNALS_UID" && $reader != "$CUSTOM_UID" ]]
sudo mkdir -p /mnt/g5-{reader,nfs,smb,volume}
docker network create "$net" >/dev/null
docker run -d --name g5-pg --network "$net" -e POSTGRES_PASSWORD=pw postgres:17 >/dev/null
pg_server_ready g5-pg postgres pw
pg_provision_ro g5-pg postgres pw signals_ro pw
pg_verify_ro g5-pg signals_ro pw postgres
# Pin a throwaway signing key outside the share. No release secrets.
pub=$(/usr/bin/python3 - "$work/seed" <<'PY'
import sys, os
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives.serialization import Encoding,PrivateFormat,PublicFormat,NoEncryption
key = Ed25519PrivateKey.generate()
os.umask(0o077)
with open(sys.argv[1],"x") as f:
    f.write(key.private_bytes(Encoding.Raw,PrivateFormat.Raw,NoEncryption()).hex())
print(key.public_key().public_bytes(Encoding.Raw,PublicFormat.Raw).hex())
PY
)
sudo chown "$SIGNALS_UID" "$work/seed"
cat > "$CFG" <<'YAML'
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
chmod 0644 "$CFG"
checker=$(cat "$here/g5-current.py")
consume() { sudo -u g5consumer timeout -k 5 30 "$@"; }
logs() { docker logs "$cname" 2>&1; }
# Candidate default identity on fresh /data. No ownership changes in launch.
start() {
  docker run -d --name "$cname" --network "$net" --group-add "$SHARED_GID" \
    -e SIGNALS_API_TOKEN="$TOKEN" -e SIGNALS_LISTEN_ADDR=0.0.0.0:8081 \
    -e SIGNALS_ENV=dev -e SIGNALS_LOG_JSON=true -e SIGNALS_ALLOW_INSECURE_PG_TLS=true \
    -e SIGNALS_EXPORT_DEST=/inbox -e SIGNALS_EXPORT_ON_COLLECT=true -e PGPW=pw \
    -e SIGNALS_EXPORT_SIGNING_KEY=/test-seed -v "$work/seed:/test-seed:ro" \
    -v "$CFG:/etc/signals/signals.yaml:ro" -v "$source_dir:/inbox" \
    "$CANDIDATE_IMAGE_DIGEST" sh -ec 'umask "$1"; exec signals' _ "$mask" >/dev/null
}
ready() {
  for _ in {1..40}; do
    [[ $(docker inspect -f '{{.State.Running}}' "$cname") == true ]] || return 1
    if docker exec "$cname" signalsctl status 2>/dev/null | grep -E 'g5-target|signals_ro|g5-pg' >/dev/null &&
        logs | grep -F '"msg":"scheduled export written"' >/dev/null; then return; fi
    sleep 1
  done
  return 1
}
c7() {
  local rc=0
  docker exec "$cname" sh -ec 'umask "$1"; exec signalsctl doctor --check C7 --json' _ "$mask" >"$out/$name-c7${1:-}.json" || rc=$?
  if [[ $# == 0 ]]; then [[ $rc == 0 ]]; else [[ $rc == 1 ]]; fi
  python3 "$here/g5-current.py" --doctor "$SIGNALS_UID" "$gid" "$@" <"$out/$name-c7${1:-}.json"
}
dispatch() {
  request=$(docker exec "$cname" signalsctl collect now --force | python3 -c '
import json,sys
r=json.load(sys.stdin)["request_id"]
if not isinstance(r,str) or not r.strip(): raise ValueError("missing request")
print(r)')
}
completed() {
  for _ in {1..45}; do
    snapshot=$(logs | python3 "$here/g5-current.py" "$request")
    if [[ -n $snapshot ]]; then return; fi
    sleep 1
  done
  return 1
}
policy() { sudo timeout 15 getfacl -np "$root"; }
host_mounts() {
  awk -v writer="$source_dir" -v reader="$read_dir" -v fs="$fs" '
    ($5==writer || $5==reader) && index($0," - "fs" ") {print $1,$3,$4,$5; n++}
    END {exit n!=2}' /proc/self/mountinfo
}
mount_id() {
  local pid device
  # Compare raw kernel fields. findmnt's aligned MAJ:MIN output is padded.
  device=$(awk -v writer="$source_dir" '$4==writer {print $2; ok=1} END {exit !ok}' <<<"$original_mounts")
  pid=$(docker inspect -f '{{.State.Pid}}' "$cname")
  sudo awk -v fs="$fs" -v device="$device" '
    $5=="/inbox" {
      if ($3==device && index($0," - "fs" ")) {print $1,$2,$3,$4,$5,fs; ok=1}
      else print "expected",device,fs,"for /inbox, got",$3 > "/dev/stderr"
    }
    END {exit !ok}' "/proc/$pid/mountinfo"
}
# Verify as the intended recipient via its own mount, then examine that exact
# server file. No post-publication grants, timestamp selection or fallback ZIP.
g5_collect_assert() {
  local result="" file path actual attempt
  c7
  dispatch
  completed
  echo "G5 $name requires request=$request snapshot=$snapshot"
  for attempt in {1..120}; do
    result=$(logs | consume /usr/bin/python3 -c "$checker" "$request" "$read_dir" "$pub")
    [[ -n $result ]] && break
    if (( attempt == 10 || attempt == 120 )); then
      echo "G5 $name waiting for current ZIP. Server hashes and recipient names:"
      inventory
      consume ls -la "$read_dir"
      logs | sudo timeout 20 /usr/bin/python3 -c "$checker" "$request" "$root" "$pub"
    fi
    sleep 1
  done
  [[ -n $result ]]
  read -r snapshot file <<<"$result"
  [[ $file == *.zip && $file != */* ]]
  path="$read_dir/$file"
  consume unzip -tq "$path"
  sum=$(consume sha256sum "$path" | cut -d' ' -f1)
  server_sum=$(sudo timeout 20 sha256sum "$root/$file" | cut -d' ' -f1)
  [[ $sum == "$server_sum" ]]
  actual=$(sudo stat -c '%u %g %a' "$root/$file")
  read -r owner group mode <<<"$actual"
  [[ $mode == 640 && $group == "$SHARED_GID" && $owner == "$expected_owner" ]]
  presented=$(docker exec "$cname" stat -c %u "/inbox/$file")
  [[ $presented == "$expected_uid" ]]
  [[ $(docker exec "$cname" stat -c %a:%g "/inbox/$file") == "640:$SHARED_GID" ]]
  reader_view=$(consume stat -c %u "$path")
  if [[ $fs == cifs ]]; then
    [[ $reader_view == "$view" ]]
  else
    [[ $reader_view == "$owner" ]]
  fi
  [[ $(consume stat -c %a:%g "$path") == "640:$SHARED_GID" ]]
  # Reject observer failure as well as unauthorized success.
  sudo -u nobody timeout 20 python3 - "$root/$file" "$path" <<'PY'
import sys
for p in sys.argv[1:]:
    try:
        open(p,"rb").close()
    except PermissionError:
        continue
    raise SystemExit("unrelated account could read evidence")
PY
  consume python3 - "$path" <<'PY'
import os,sys
p=sys.argv[1]
try:
    os.close(os.open(p,os.O_WRONLY))
except PermissionError:
    pass
else:
    raise SystemExit("consumer can overwrite evidence")
os.rename(p,p+".processed")
os.rename(p+".processed",p)
PY
  [[ $(policy) == "$before" ]]
  if [[ $fs != local ]]; then
    [[ $(host_mounts) == "$original_mounts" && $(mount_id) == "$mounted" ]]
  fi
  checks="c7 signature read retire excluded policy"
}
# Snapshot server-side names and hashes. A read error must propagate.
inventory() { sudo timeout 20 find "$root" -maxdepth 1 -type f -name '*.zip' -exec sha256sum {} + | sort; }
assert_unpublished() {
  local actual count
  actual=$(inventory)
  count=$(logs | grep -c '"msg":"scheduled export written"')
  [[ $actual == "$baseline" && $count == 1 ]]
}
denial() {
  local baseline rc actual
  baseline=$(inventory)
  [[ -n $baseline ]]
  sudo chmod 0550 "$root"
  c7 denied
  dispatch
  completed
  fault_request=$request
  fault_snapshot=$snapshot
  for _ in {1..30}; do
    if logs | grep 'scheduled export failed.*permission denied' >/dev/null; then break; fi
    sleep 1
  done
  logs | grep 'scheduled export failed.*permission denied' >/dev/null
  docker exec "$cname" signalsctl status >/dev/null
  assert_unpublished
  docker rm -fv "$cname" >/dev/null
  start
  rc=$(timeout 40 docker wait "$cname")
  [[ $rc == 1 ]]
  logs | grep 'export_dest directory /inbox is not writable' >/dev/null
  actual=$(inventory)
  [[ $actual == "$baseline" ]]
  docker rm -fv "$cname" >/dev/null
  sudo chmod 2770 "$root"
  start
  ready
  # New namespace IDs on restart. Verify the same host mounts and
  # replacement bind device before recording the new namespace.
  [[ $(host_mounts) == "$original_mounts" ]]
  mounted=$(mount_id)
  printf '%s\n' "$mounted" >> "$out/$name.mount"
  extra="boot denied_c7 revoked absent"
}
interrupt() {
  local pid watcher baseline stop port active listeners received actual settled=no
  if [[ $fs == nfs4 ]]; then stop=nfs-kernel-server; port=2049; else stop=smbd; port=445; fi
  baseline=$(inventory)
  [[ -n $baseline ]]
  pid=$(docker top "$cname" -eo pid,comm | awk '$2=="signals"{print $1}')
  [[ $pid =~ ^[0-9]+$ ]]
  # Freeze at temp creation, before publication. Synchronize with the event,
  # never infer an interrupted transfer from a preexisting ZIP.
  sudo timeout 60 bash -ec '
    inotifywait -e create --include "\.tmp$" --format "%f" "$1" > "$3/temp" 2>"$3/watch"
    kill -STOP "$2"
    test -f "$1/$(cat "$3/temp")"
  ' _ "$root" "$pid" "$work" &
  watcher=$!
  for _ in {1..50}; do
    if grep -q 'Watches established' "$work/watch" 2>/dev/null; then break; fi
    sleep .1
  done
  grep -q 'Watches established' "$work/watch"
  dispatch
  wait "$watcher"
  active=$(cat "$work/temp")
  [[ $active == .*.tmp ]]
  assert_unpublished
  service=$stop
  sudo timeout 60 systemctl stop "$stop"
  [[ $(systemctl is-active "$stop" || :) == inactive ]]
  listeners=$(ss -Hlnt "sport = :$port")
  [[ -z $listeners ]]
  sudo kill -CONT "$pid"
  completed
  fault_request=$request
  fault_snapshot=$snapshot
  # A second actual collection must complete while the storage is offline.
  dispatch
  completed
  [[ $snapshot != "$fault_snapshot" && $request != "$fault_request" ]]
  offline_request=$request
  offline_snapshot=$snapshot
  for _ in {1..6}; do
    sleep 5
    docker exec "$cname" signalsctl status >/dev/null
    assert_unpublished
  done
  sudo timeout 90 systemctl start "$stop"
  service=""
  # Reconnect on the original mount. Settle prior I/O before requiring a
  # distinct new delivery. The mount must remain present in both namespaces.
  for _ in {1..160}; do
    # Expect three observations: startup, interruption and offline request.
    # A coalesced trigger precedes the interrupted operation's terminal log.
    if logs | awk '/"msg":"scheduled export written"/ {start=1}
        start && /"msg":"scheduled export (written|failed)/ {n++}
        start && /"msg":"scheduled export: delivery already/ {n++}
        END {exit n<3}' &&
       consume test -d "$read_dir" && docker exec "$cname" test -w /inbox; then
      settled=yes
      break
    fi
    sleep 1
  done
  [[ $settled == yes && $(mount_id) == "$mounted" ]]
  received=$(logs | consume /usr/bin/python3 -c "$checker" --recovery "$read_dir" "$pub" "$baseline" "$fault_snapshot" "$offline_snapshot")
  actual=$(inventory | awk '{print $1, $2}' | sed "s|$root/||")
  [[ $actual == "$received" ]]
  actual=$(sudo timeout 20 find "$root" -maxdepth 1 -name '*.tmp' -print)
  if [[ -n $actual ]]; then echo "Incomplete transfer remains: $actual" >&2; exit 1; fi
  rm -f "$work/watch" "$work/temp"
  extra="transfer offline alive reconnected clean"
}
reject_unprotected() {
  local rc action args
  for action in doctor startup; do
    rc=0
    args=(signalsctl doctor --check C7)
    if [[ $action == startup ]]; then args=(signals); fi
    docker run --rm --network none --group-add "$SHARED_GID" \
    -e SIGNALS_API_TOKEN="$TOKEN" -e SIGNALS_EXPORT_ON_COLLECT=true -e SIGNALS_EXPORT_DEST=/inbox \
    -v "$1:/inbox" "$CANDIDATE_IMAGE_DIGEST" "${args[@]}" >"$out/smb-protect-$2-$action.log" 2>&1 || rc=$?
    [[ $rc == 1 ]]
    grep -F "Signals cannot protect new files in /inbox" "$out/smb-protect-$2-$action.log"
  done
}
run_case() {
  local name=$1 mask=$2 root=$3 source_dir=$4 read_dir=$5 fs=$6 expected_owner=$7 expected_uid=$8
  local request snapshot sum server_sum presented reader_view mode group owner checks before mounted original_mounts gid
  local extra="" fault_request="" fault_snapshot="" offline_request="" offline_snapshot=""
  cname=g5sig-$name
  echo "=== G5 $name ==="
  before=$(policy)
  start
  ready
  gid=$(docker exec "$cname" id -g)
  [[ $(docker exec "$cname" id -u) == "$SIGNALS_UID" ]]
  docker exec "$cname" id -G | tr ' ' '\n' | grep -Fx "$SHARED_GID" >/dev/null
  docker exec "$cname" sh -c 'grep "^Umask:" /proc/$(pidof signals)/status' | grep '0077' >/dev/null
  if [[ $fs != local ]]; then
    [[ $(findmnt -n -M "$source_dir" -o FSTYPE) == "$fs" ]]
    original_mounts=$(host_mounts)
    mounted=$(mount_id)
    printf '%s\n' "$mounted" > "$out/$name.mount"
  fi
  c7
  # Probe capabilities only on disposable data. Check actual access separately.
  local acl_supported=yes probe
  probe=$(docker exec "$cname" mktemp /inbox/.acl.XXXXXX)
  sudo setfacl -m "u:$reader:r--" "$root/${probe##*/}" || acl_supported=no
  docker exec "$cname" rm "$probe"
  echo "server ACL capability $acl_supported"
  case "$name" in
    *-denial) denial ;;
    *-interrupt) interrupt ;;
  esac
  g5_collect_assert
  if [[ $name == smb-interrupt ]]; then
    # On the recipient mount our process can create but is not the
    # presented owner. Both probes must catch the protection failure.
    reject_unprotected "$read_dir" owner
    # A second client presents an excessively broad fixed file mode.
    # Keep the server policy intact and the mount private to the writer.
    sudo timeout 45 mount -t cifs //localhost/g5share /mnt/g5-volume \
      -o "credentials=$work/$account,uid=$SIGNALS_UID,${opts/file_mode=0640,dir_mode=0770/file_mode=0660,dir_mode=0700}"
    reject_unprotected /mnt/g5-volume mode
    sudo timeout 45 umount /mnt/g5-volume
    extra+=" protect_denial"
  fi
  python3 - "$name" "$fs" "$request" "$snapshot" "$sum" "$server_sum" "$mode" "$fault_request" "$fault_snapshot" \
      "$SIGNALS_UID" "$reader" "$owner" "$presented" "$group" "$checks $extra" "$offline_request" "$offline_snapshot" "$smb_owner" "$reader_view" <<'PY' | tee -a "$out/receipts.jsonl"
import json,sys
row=dict(zip("case fs request snapshot sha256 server_sha256 mode fault_request fault_snapshot".split(),sys.argv[1:10]))
row.update(zip("writer reader owner presented group".split(),map(int,sys.argv[10:15])))
row.update(reader_view=int(sys.argv[19]), checks=sys.argv[15].split(), offline_request=sys.argv[16], offline_snapshot=sys.argv[17])
if row["fs"] == "cifs":
    row["account"] = int(sys.argv[18])
print(json.dumps(row))
PY
  docker rm -fv "$cname" >/dev/null
  cname=""
  echo "G5[$name] PASS"
}
# Only provision disposable backing directories. The writer never owns the
# existing directory. One bind uses an actual named ACL under a restrictive mask.
for mask in 022 077; do
  b=$(mktemp -d)
  sudo chown root:"$SHARED_GID" "$b"
  sudo chmod 2770 "$b"
  if [[ $mask == 077 ]]; then
    sudo setfacl -m "g::---,g:$SHARED_GID:rwx,d:g:$SHARED_GID:rwx" "$b" || exit 1
  fi
  run_case "bind-$mask" "$mask" "$b" "$b" "$b" local "$SIGNALS_UID" "$SIGNALS_UID"
done
volume=$(docker volume create "signals-g5-$(cat /proc/sys/kernel/random/uuid)")
sudo mount --bind "$(docker volume inspect --format '{{.Mountpoint}}' "$volume")" /mnt/g5-volume
sudo chgrp "$SHARED_GID" /mnt/g5-volume
sudo chmod 2770 /mnt/g5-volume
run_case volume 077 /mnt/g5-volume "$volume" /mnt/g5-volume local "$SIGNALS_UID" "$SIGNALS_UID"
sudo umount /mnt/g5-volume
docker volume rm "$volume" >/dev/null
volume=""
# Two AUTH_SYS identities use the same export. Only the all-squash case
# needs a distinct export to preserve the reader's actual identity.
sudo modprobe nfsd
sudo mkdir -p /etc/exports.d
sudo systemctl start nfs-kernel-server
for leg in nfs nfs-custom nfs-denial nfs-interrupt; do
  backing=$(mktemp -d)
  sudo chown root:"$SHARED_GID" "$backing"
  sudo chmod 2770 "$backing"
  expected=$SIGNALS_UID
  mapping=root_squash
  opts=vers=4,actimeo=0
  if [[ $leg == nfs-custom ]]; then
    expected=$CUSTOM_UID
    mapping="all_squash,anonuid=$CUSTOM_UID,anongid=$SHARED_GID"
  fi
  if [[ $leg == nfs-interrupt ]]; then opts+=,soft,timeo=30,retrans=2; fi
  # AUTH_SYS servers can resolve supplemental groups from their own
  # user database. Grant the mapped writer explicitly on the fixture.
  sudo setfacl -m "u:$expected:rwx" "$backing" || exit 1
  alias_dir=$backing
  if [[ $leg == nfs-custom ]]; then
    alias_dir=$(mktemp -d)
    sudo mount --bind "$backing" "$alias_dir"
  fi
  {
    printf '%s localhost(rw,sync,no_subtree_check,fsid=51,%s)\n' "$backing" "$mapping"
    if [[ $alias_dir != "$backing" ]]; then
      printf '%s localhost(rw,sync,no_subtree_check,fsid=52,root_squash)\n' "$alias_dir"
    fi
  } | sudo tee /etc/exports.d/g5.exports >/dev/null
  sudo timeout 30 exportfs -ra
  sudo exportfs -v
  sudo timeout 60 mount -t nfs -o "$opts" "localhost:$backing" /mnt/g5-nfs
  sudo timeout 60 mount -t nfs -o "$opts" "localhost:$alias_dir" /mnt/g5-reader
  run_case "$leg" 077 "$backing" /mnt/g5-nfs /mnt/g5-reader nfs4 "$expected" "$expected"
  sudo timeout 45 umount /mnt/g5-nfs /mnt/g5-reader
  sudo rm /etc/exports.d/g5.exports
  sudo timeout 30 exportfs -ra
  if [[ $alias_dir != "$backing" ]]; then sudo umount "$alias_dir"; fi
done
# Distinct local Samba accounts. Never authenticate as root or permit guests.
sudo useradd -M -N -u "$CUSTOM_UID" -g "$SHARED_GID" g5mapped
for account in g5writer g5consumer g5mapped; do
  password=$(openssl rand -hex 24)
  printf '%s\n%s\n' "$password" "$password" | sudo smbpasswd -s -a "$account" >/dev/null
  (umask 077; printf 'username=%s\npassword=%s\n' "$account" "$password" >"$work/$account")
done
for leg in smb smb-custom smb-denial smb-interrupt; do
  backing=$(mktemp -d)
  sudo chown root:"$SHARED_GID" "$backing"
  sudo chmod 2770 "$backing"
  account=g5writer
  view=$reader
  if [[ $leg == smb-custom ]]; then
    account=g5mapped
    view=$CUSTOM_UID
  fi
  smb_owner=$(id -u "$account")
  sudo tee /etc/samba/smb.conf >/dev/null <<EOF
[global]
   interfaces = lo
   bind interfaces only = yes
   map to guest = Never
[g5share]
   path = $backing
   writable = yes
   guest ok = no
   valid users = $account g5consumer
   create mask = 0640
   force create mode = 0640
   store dos attributes = yes
EOF
  sudo timeout 60 systemctl restart smbd
  opts="vers=3.1.1,gid=$SHARED_GID,forceuid,forcegid,file_mode=0640,dir_mode=0770,nounix,nosharesock,actimeo=0,soft,echo_interval=5"
  sudo timeout 45 mount -t cifs //localhost/g5share /mnt/g5-smb -o "credentials=$work/$account,uid=$SIGNALS_UID,$opts"
  sudo timeout 45 mount -t cifs //localhost/g5share /mnt/g5-reader -o "credentials=$work/g5consumer,uid=$view,$opts"
  run_case "$leg" 077 "$backing" /mnt/g5-smb /mnt/g5-reader cifs "$smb_owner" "$SIGNALS_UID"
  sudo timeout 45 umount /mnt/g5-smb /mnt/g5-reader
done
python3 "$here/emit-provision-evidence.py" \
  --out "$out/g5-storage-evidence.json" --digest "$CANDIDATE_IMAGE_DIGEST" --gate G5.storage \
  --assertions real_export_written,mode_0640,consumer_read_ok,no_root_no_0777,doctor_c7_ok \
  --backends bind-022,bind-077,volume,nfs,smb,nfs-custom,nfs-denial,nfs-interrupt,smb-custom,smb-denial,smb-interrupt
echo "G5 provision PASS"
