# Optional host storage and day-two checks

The standard [installation](INSTALL.md) uses new Docker volumes. This page covers
a dedicated local Linux bind mount, an external consumer and maintenance.
Use a trusted administrator for host changes. Never grant access to the Docker
socket, SQLite, the signing key or the credential directory to a consumer.

## Use a local host directory instead of the exchange volume

Before starting the installation, choose an unused group number, here 2000.
Use that number for `ELEVARQ_SHARE_GID` and the consumer's supplementary group.
Avoid a group used by other accounts. These examples use a trusted parent
directory and a dedicated exchange with no unrelated files.

On the Docker host, select **one** procedure. For a new directory under an
existing trusted parent, stop if the path already exists or is a symlink.

```bash
exchange=/srv/elevarq/exchange
test -d /srv/elevarq && test ! -e "$exchange" && test ! -L "$exchange" &&
  sudo install -d -m 2770 -o "$(id -u)" -g 2000 "$exchange"
sudo stat -c '%u:%g %a' "$exchange"
```

Expect your numeric UID, group 2000 and mode 2770. Setgid makes new ZIPs
inherit the share group. Do not use this procedure for an existing directory.

For an existing dedicated directory, preserve the UID and GID. Use a filesystem
with POSIX ACL support and the host's `acl` tools. Inspect access and default
ACLs first. Stop for owner review if there is world access, any untrusted
entry or a restricted mask that would broaden other grants. This example
assumes an empty exchange with mode 0750 and no extended ACLs. The access ACL
allows new files and retirement. The default ACL grants access to new ZIPs.
Neither grant retrofits historical data.

```bash
exchange=/srv/elevarq/exchange
test "$(realpath -e "$exchange")" = "$exchange" && test "$exchange" != /
before=$(sudo stat -c '%u:%g' "$exchange")
sudo getfacl -n "$exchange"
```

After checking the entries, run the following as the host administrator.

```bash
sudo setfacl -m g:2000:rwx -dm g:2000:rwx "$exchange"
sudo getfacl -n "$exchange"
test "$(sudo stat -c '%u:%g' "$exchange")" = "$before"
```

Expect effective rwx on the new group entry and its default, with no access
for others. ACL masks can change the reported group mode. Leave ownership
alone. If clients lack access, stop and have the administrator inspect the ACL
and parent traversal rights. Never recursively change permissions.

In the kit, set the one absolute source path in `compose.bind.yaml` to that
real directory. Never use root, a symlink, a parent of the installation, or
a private mount. Add this line to the installation's `.env` before running
the configuration check in the standard guide.

```dotenv
COMPOSE_FILE=docker-compose.yml:compose.bind.yaml
```

Run `docker compose --profile init --profile check config`. Expect that exact
path on Signals and a read-only mount on the reader. The admin helper has
no customer exchange bind. For existing storage, set
`export_max_files: 0` in `config.yaml` unless the owner has chosen a pruning policy.

## Verify both identities before collecting

Run the guide through `exchange-init`. A bind reports `BIND-UNCHANGED`.
Before starting Signals, run these checks from the kit. The probe uses a
unique empty file. Failure means the handoff is not ready.

```bash
probe=$(docker compose run --rm --no-deps -T signals sh -ec '
  cd /srv/signals/exchange
  f=$(mktemp .access.XXXXXX)
  chmod 640 "$f"
  echo "$f"')
docker compose --profile check run --rm -T --entrypoint sh reader -ec 'id; cat "/in/$1" >/dev/null' _ "$probe"
docker compose run --rm --no-deps -T signals rm "/srv/signals/exchange/$probe"
```

Expect a distinct reader UID with group 2000 and no error. Resume the guide
at `docker compose up -d signals`. Validate actual ZIPs as described there.
For consumers that retire files, give only the designated service directory
write access and a writable mount. Verify a rename and restoration using a
disposable probe as that consumer before enabling automatic retirement.
For a named volume, use the actual project volume name shown by
`docker compose config` as an external volume in the consumer's project.
Recreate the consumer after a group change.

## Restart, recreation and maintenance

Keep the same project, UID, GID and share group. Record the current snapshot
IDs and a ZIP checksum. Run `docker compose restart signals` and repeat the
guide's verification. Then run `docker compose up -d --force-recreate signals`
and repeat it again. Allow the collection interval and the minimum snapshot
interval. Require a new ID per target each time, persistent history and an
unchanged checksum for any retained archive. Keep the volumes and credential
files on shutdown. Avoid `down -v`.

The sample `export_max_files: 168` applies per target to this instance's ZIPs.
Omitting it or setting zero disables count-based pruning. A positive limit
includes repeat deliveries. Reserve the `<instance>-t<target>-*.zip` names
for Signals. Set retention before collecting and recreate the container
after a change. Leave space for the local database, a staged archive and
an in-progress transfer.

## Remote filesystems

Keep SQLite local. A local ACL result cannot predict NFS identity mapping or
SMB credentials. On NFS, verify the server's numeric group mapping and squash
policy with separate accounts. On SMB, verify the actual share credentials and
server ACLs in addition to client mount modes. Check for distinct authorized
writer and consumer access and denial to an unrelated account on the intended
server. Require read, atomic publication, retirement where applicable and
restart evidence before using either backend. The local example provides no
remote-server qualification.
