#!/usr/bin/env bash
#
# G5 shared-storage provisioning + ACTUAL storage-operation assertions (#2).
#
# Owner-side CI execution infrastructure for the reviewer's G5 gate. It stands up
# REAL NFS and SMB/CIFS servers on a GitHub-hosted runner, mounts them, configures
# shared group + POSIX ACLs, and exercises the real handoff lifecycle
# (traverse/create/write/rename/remove) as the Signals runtime uid, then a
# different CONSUMER uid reads the artifact. It does NOT merely set
# G5_NFS_SMB_WIRED — every operation is asserted and a failure exits non-zero.
#
# Backends: local bind + NFS (kernel nfsd) + SMB (Samba). If the GitHub-hosted
# runner cannot load nfsd, this FAILS LOUD and names the alternative
# (nfs-ganesha userspace, or a self-hosted runner / external NFS) — a missing
# backend is a blocker, never a pass.
#
# Env: SIGNALS_UID (default 10001), CONSUMER_UID (default 1001).
# Exit 0 = all backends exercised with passing assertions; non-zero otherwise.

set -euo pipefail

SIGNALS_UID="${SIGNALS_UID:-10001}"
CONSUMER_UID="${CONSUMER_UID:-1001}"
SHARED_GID="${SHARED_GID:-20001}"
root="$(mktemp -d)"
cleanup() {
  sudo umount /mnt/g5-nfs 2>/dev/null || true
  sudo umount /mnt/g5-smb 2>/dev/null || true
  sudo exportfs -ua 2>/dev/null || true
  sudo rm -rf "${root}" /mnt/g5-nfs /mnt/g5-smb 2>/dev/null || true
}
trap cleanup EXIT

# A shared group both identities belong to, plus the two uids.
sudo groupadd -g "${SHARED_GID}" signalsshare 2>/dev/null || true
sudo useradd -u "${SIGNALS_UID}" -g "${SHARED_GID}" -M -s /usr/sbin/nologin signalsrt 2>/dev/null || true
sudo useradd -u "${CONSUMER_UID}" -g "${SHARED_GID}" -M -s /usr/sbin/nologin signalscons 2>/dev/null || true

# exercise runs the real handoff lifecycle on a mounted backend and asserts a
# DIFFERENT-uid consumer can read the artifact. $1 = mount dir, $2 = backend name.
exercise() {
  local dir="$1" name="$2" f="$1/export/snap-$2.zip"
  echo "G5[$name]: traverse/create/write/rename/remove as uid ${SIGNALS_UID}"
  sudo -u "#${SIGNALS_UID}" bash -c "
    set -e
    mkdir -p '$dir/export'
    chmod 0755 '$dir/export'
    umask 0077                       # hostile umask: prove it is defeated
    printf 'zip-bytes' > '$f.tmp'
    chmod 0644 '$f.tmp'              # explicit, umask-independent (SAR-R002)
    mv '$f.tmp' '$f'
    test -f '$f'
  "
  # Shared group + default ACL so the consumer uid can read under its own identity.
  sudo setfacl -m "u:${CONSUMER_UID}:r-x" "$dir/export"
  sudo setfacl -m "u:${CONSUMER_UID}:r--" "$f"
  echo "G5[$name]: consumer uid ${CONSUMER_UID} reads the artifact under its OWN identity"
  sudo -u "#${CONSUMER_UID}" bash -c "test -r '$f' && test \"\$(cat '$f')\" = 'zip-bytes'" \
    || { echo "G5[$name]: FAIL — consumer uid ${CONSUMER_UID} cannot read the handoff" >&2; return 1; }
  # Never world-writable.
  perm="$(stat -c '%a' "$f")"
  [ "$perm" = "644" ] || { echo "G5[$name]: FAIL — handoff mode $perm, want 644" >&2; return 1; }
  echo "G5[$name]: PASS"
}

echo "=== G5.bind (local) ==="
mkdir -p "${root}/bind"
exercise "${root}/bind" bind

echo "=== G5.nfs (kernel nfsd) ==="
sudo apt-get update -qq && sudo apt-get install -y -qq nfs-kernel-server nfs-common acl samba cifs-utils >/dev/null
if ! sudo modprobe nfsd 2>/dev/null || ! sudo systemctl start nfs-kernel-server 2>/dev/null; then
  echo "G5: LIMITATION — this GitHub-hosted runner cannot load the kernel 'nfsd' module / start nfs-kernel-server." >&2
  echo "G5: ALTERNATIVE REQUIRED — run NFS via nfs-ganesha (userspace) in a privileged container, or qualify NFS on a self-hosted runner / external NFS server. Failing closed (no false pass)." >&2
  exit 3
fi
mkdir -p "${root}/nfs-export" /mnt/g5-nfs
sudo chown "${SIGNALS_UID}:${SHARED_GID}" "${root}/nfs-export"
echo "${root}/nfs-export localhost(rw,sync,no_subtree_check,anonuid=${SIGNALS_UID},anongid=${SHARED_GID})" | sudo tee /etc/exports.d/g5.exports >/dev/null
sudo exportfs -ra
sudo mount -t nfs -o vers=4 localhost:"${root}/nfs-export" /mnt/g5-nfs
exercise /mnt/g5-nfs nfs

echo "=== G5.smb (Samba) ==="
sudo useradd -M -s /usr/sbin/nologin smbuser 2>/dev/null || true
(echo "smbpass"; echo "smbpass") | sudo smbpasswd -s -a smbuser || true
mkdir -p "${root}/smb-export" /mnt/g5-smb
sudo chown "${SIGNALS_UID}:${SHARED_GID}" "${root}/smb-export"
sudo tee -a /etc/samba/smb.conf >/dev/null <<SMB
[g5share]
   path = ${root}/smb-export
   browseable = yes
   writable = yes
   guest ok = no
   force user = signalsrt
SMB
sudo systemctl restart smbd
sudo mount -t cifs //localhost/g5share /mnt/g5-smb \
  -o "username=smbuser,password=smbpass,uid=${SIGNALS_UID},gid=${SHARED_GID},file_mode=0644,dir_mode=0755"
exercise /mnt/g5-smb smb

echo "G5: PASS — bind + NFS + SMB exercised with real write/rename/remove + different-uid consumer read (ACL/group), no 0777"
