#!/usr/bin/env bash
# TC-QC-08. Run inside the disposable Linux fixture. Exercise the actual
# producer directory setup with a reader distinct from the candidate.
set -euo pipefail
cd "$(dirname "$0")"
reader=(setpriv --reuid 1001 --regid 1001 --clear-groups)
writer=(setpriv --reuid 10001 --regid 10001 --groups 1001)
outsider=(setpriv --reuid 10002 --regid 10002 --clear-groups)
"${reader[@]}" bash -ec '
  source ./g3-produce-evidence.sh
  umask 077
  mkdir /tmp/exports
  prepare_g3_exchange /tmp/exports
'
"${writer[@]}" bash -ec 'umask 077; echo fixture >/tmp/exports/test.zip; chmod 0640 /tmp/exports/test.zip'
[ "$(stat -c '%u:%g:%a' /tmp/exports/test.zip)" = 10001:1001:640 ]
"${reader[@]}" cp /tmp/exports/test.zip /tmp/test.zip
[ "$(cat /tmp/test.zip)" = fixture ]
"${outsider[@]}" test ! -r /tmp/exports/test.zip
echo 'OK G3 runner read the original 0640 file via the shared group'
