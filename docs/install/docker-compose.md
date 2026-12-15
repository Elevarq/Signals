# Install Signals with Docker Compose

Start with the [standalone installation guide](../../deploy/standalone/INSTALL.md)
in the verified bundle for your release. It includes the steps for two
PostgreSQL targets and one MySQL target, monitoring grants, TLS verification,
private credentials, storage setup and a reader that checks the exports.
The shell installer is optional.

Use the Compose file, image digest and configuration from the same bundle.
If the release has no matching bundle, stop. Source templates lack the
approved digest and checksums. Keep separate installations in separate projects.

## Storage and access

For a customer-managed directory, follow the [optional storage
instructions](../../deploy/standalone/STORAGE.md) before starting. Keep SQLite
and signing keys private. Give the consumer access only to the exchange.
Review exported diagnostics as sensitive data. Check the newest snapshot ID
for every target after a restart or container recreation.

The host publishes the admin API on loopback. For access from another
authorized machine, keep that binding and use a tunnel to the Docker host.

```sh
ssh -L 127.0.0.1:18081:127.0.0.1:8081 signals-host
```

From a second terminal on the client, check readiness with
`curl -fsS http://127.0.0.1:18081/readyz`. Readiness alone cannot verify
a collection. Use the guide's reader for that.

## Existing advanced deployments

The [single PostgreSQL example](../../examples/docker-compose.prod.yml)
is for operators maintaining a raw `signals.prod.yaml` deployment. Its
paths are relative to the Compose file. It mounts one database secret at
`/run/secrets/pg_password` and a separate API token at `/run/secrets/api_token`.
Its persistent volume is `signals-data`. Preserve the original project name,
volume and secrets when upgrading. Never mix its inputs with the standalone kit.

The administrator must provision the two host files in a private `secrets/`
directory with mode 0600 on each file, readable by the container user.
Use a unique random API token of at least 32 bytes. File-backed Compose secrets
can retain the host UID on Linux. Confirm access before starting. Set the
database password source to `password_file: /run/secrets/pg_password` and
`sslmode: verify-full`. For a private CA, enable the read-only CA mount
shown in the example and set `sslrootcert_file: /etc/signals/ca.crt`.
Keep the CA private key off the host.

Set `SIGNALS_IMAGE` to the exact approved registry reference including
`@sha256:` and the full digest for qualification. Without an override, the
advanced example uses the prior published image. Check the rendered image
from the directory containing `docker-compose.prod.yml`. Stop if the image
differs from the approved digest. The second command checks permissions
without displaying secrets.

```sh
docker compose -f docker-compose.prod.yml config --images
test -f ./signals.prod.yaml && docker compose -f docker-compose.prod.yml run --rm --no-deps signals sh -ec '
  test "$(id -u)" != 0
  test -f /etc/signals/signals.yaml
  test -s /etc/signals/signals.yaml
  test -r /etc/signals/signals.yaml
  test -f /run/secrets/pg_password
  test -s /run/secrets/pg_password
  test -r /run/secrets/pg_password
  test -f /run/secrets/api_token
  test -s /run/secrets/api_token
  test -r /run/secrets/api_token
  test -w /data'
```

Follow the [upgrade instructions](../upgrading.md) for backup and migration.
