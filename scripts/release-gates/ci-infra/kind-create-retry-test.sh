#!/usr/bin/env bash
# Selftest for kind_create_with_retry (#983): against stubbed kind/
# kubectl binaries — (a) a first-attempt etcd failure recovers via one
# recreate; (b) persistent failure stays bounded and propagates rc 1;
# (c) a first-handshake failure also triggers the recreate.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT
export PATH="${tmp}:${PATH}"
log="${tmp}/calls.log"

mk_stubs() { # $1 = create failures before success, $2 = handshake failures before success
  cat > "${tmp}/kind" <<STUB
#!/usr/bin/env bash
echo "kind \$*" >> "${log}"
if [ "\$1" = "create" ]; then
  n=\$(grep -c '^kind create' "${log}")
  [ "\${n}" -le "$1" ] && { echo 'Error from server: etcdserver: request timed out' >&2; exit 1; }
fi
exit 0
STUB
  cat > "${tmp}/kubectl" <<STUB
#!/usr/bin/env bash
echo "kubectl \$*" >> "${log}"
n=\$(grep -c '^kubectl' "${log}")
[ "\${n}" -le "$2" ] && exit 1
exit 0
STUB
  chmod +x "${tmp}/kind" "${tmp}/kubectl"
  : > "${log}"
}

. "${here}/kind-create-retry.sh"

# (a) first create fails, retry succeeds.
mk_stubs 1 0
kind_create_with_retry flaky 10s
grep -c '^kind create' "${log}" | grep -qx 2
grep -q '^kind delete' "${log}"
echo "selftest a: recreate-on-create-failure OK"

# (b) persistent failure is bounded: exactly 2 creates, rc 1.
mk_stubs 9 0
rc=0; kind_create_with_retry dead 10s || rc=$?
[ "${rc}" = "1" ]
grep -c '^kind create' "${log}" | grep -qx 2
echo "selftest b: bounded-failure OK"

# (c) handshake failure triggers the recreate path.
mk_stubs 0 1
kind_create_with_retry handshake 10s
grep -c '^kind create' "${log}" | grep -qx 2
echo "selftest c: handshake-retry OK"
echo "kind-create-retry selftest passed"
