# Optional host storage and day-two checks

The standard [installation](INSTALL.md) uses new Docker volumes. This page covers
a dedicated local Linux bind mount, an external consumer and maintenance.
Use a trusted administrator for host changes. Never grant access to the Docker
socket, SQLite, the signing key or the credential directory to a consumer.

## Use an existing export folder

Ask your storage administrator for a dedicated folder already accessible to
Signals and the intended recipient. For remote storage, mount it on the
Docker host first and verify the server and filesystem with `findmnt -T PATH`.
Confirm the expected source again after reboot, before starting Signals.
Never use a local folder left underneath an unavailable network mount.

In `compose.bind.yaml` replace the example source with the absolute host path.
Keep the container destination in `config.yaml` unchanged. Unless the owner
has chosen pruning, use `export_max_files: 0`. Add this line to `.env`.

```dotenv
COMPOSE_FILE=docker-compose.yml:compose.bind.yaml
```

Run step 4. Expect `BIND-UNCHANGED`. The administrator job has no mount of
this folder. Doctor checks write access. The reader in step 5 must also
open the resulting files. Verify the actual recipient can read them and,
when required, retire them by rename. If either check fails, confirm the
mount and ask the administrator to check the storage policy. Never transfer
ownership or widen access to resolve an error.

### Optional infrastructure overrides

Standalone Compose and the optional shell installer support `SIGNALS_UID`,
`SIGNALS_GID` and `ELEVARQ_SHARE_GID` for a site's existing policy. Compose
also supports `SIGNALS_READER_UID`. Set overrides before initialization
in the project `.env` for Compose or the installer environment. Use distinct
non-root reader and writer accounts. Keep overrides stable on upgrades.
On a POSIX server check directory traversal, inherited group or default
ACLs, effective masks and access for new files. Never mount the private
store or credentials into a consumer.

## Restart, recreation and maintenance

Keep the same project and settings. Record the current snapshot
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
