# Install Signals with Docker Compose

Use Linux with Docker Engine, Compose v2, Bash, free loopback port 8081
and local storage. Allow access to both PostgreSQL servers and MySQL 8.0.18+ or 8.4.
Have database admin access and the issuing CA if your servers use private TLS.

## 1. Prepare a new installation
Extract the trusted standalone bundle into a new private directory. Use a fresh
Bash session there. Stop on any error or unexpected image or project setting.

```bash
set -eC -o pipefail
unset COMPOSE_PROJECT_NAME COMPOSE_FILE COMPOSE_PROFILES
for setting in "${!SIGNALS_@}" "${!ELEVARQ_@}"; do unset "$setting"; done
sha256sum -c CHECKSUMS.txt
umask 077
mkdir ca credentials
project=$(od -An -N16 -tx1 /dev/urandom | tr -d ' ')
{ cat .env.example; echo "COMPOSE_PROJECT_NAME=signals-$project"; } > .env
```

Check that `.env` names the approved distribution image by digest. Stop if the image
is missing or differs from your build. New storage is prepared automatically.
In `config.yaml`, `export_max_files: 168` keeps the newest 168 ZIPs per target.
Use 0 to keep all files. For bind mounts see [optional storage](STORAGE.md).

## 2. Create monitoring logins
In an admin **psql** session on each new PostgreSQL cluster, run the following.
Use a unique generated password per cluster. Reuse the role within a cluster.
Verify every login created below as the monitoring user per [DATABASES.md](DATABASES.md).

```sql
CREATE ROLE signals_ro LOGIN;
GRANT pg_monitor TO signals_ro;
\password signals_ro
```

In the **MySQL admin client**, replace `192.0.2.10` with the source address
MySQL sees from the Docker host. Store the returned random password securely.
SELECT permits reading all schemas and PROCESS exposes session activity.

```sql
CREATE USER 'signals_ro'@'192.0.2.10' IDENTIFIED BY RANDOM PASSWORD REQUIRE SSL;
GRANT SELECT, PROCESS ON *.* TO 'signals_ro'@'192.0.2.10';
```

## 3. Configure connections and passwords
Keep `collection_interval: 1h`. Signals collects immediately on first start.
Edit `config.yaml` to set hosts, ports and database names. Keep the three target
labels below. Use hostnames on the certificates. TLS verifies certificates
and names by default. For a private CA, put its public PEM in `ca/db-ca.pem`
and uncomment `defaults.ca_file`. Never copy a CA private key. Only if you
accept plaintext, set `tls: false` on that target and omit its own CA setting.
A login requiring SSL cannot use plaintext. Signals never downgrades on error.

```bash
test "$(docker compose --profile init --profile check config --images | sort -u)" = "$(sed -n 's/^SIGNALS_IMAGE=//p' .env)"
set +x; unset secret
for name in pg-primary pg-reporting mysql-orders; do
  IFS= read -rs -p "Password for $name: " secret && echo && test -n "$secret" &&
    printf '%s' "$secret" > "credentials/$name" || { unset secret; echo "Password required" >&2; false; }
  unset secret
done
```

## 4. Provision storage and start
The one-time administrator job sets private credential ownership and prepares
the database and exchange volumes. Expect `EXCHANGE-READY`.
Check all configured targets and require both Doctor checks to report OK.
Stop on any warning or failure. For an existing folder see [storage](STORAGE.md).

```bash
docker compose --profile init run --rm exchange-init
docker compose run --rm --no-deps signals signalsctl print-install-plan --config /etc/signals/config.yaml
docker compose run --rm --no-deps signals signalsctl doctor --check C1,C7
docker compose up -d signals
docker compose ps
```

## 5. Verify collection and export
Repeat `docker compose ps` until healthy. Allow a minute for the first exports.

```bash
started=$(docker inspect -f '{{.State.StartedAt}}' "$(docker compose ps -q signals)")
docker compose logs --since "$started" signals 2>&1 | grep collection_completed
docker compose --profile check run --rm reader
```

For **each** target, require `success` on its **latest** completion, after the
start captured above, positive `collectors_success`, zero failures, and
`collection_status` of `ok`. Match `snapshot_id` to the ZIP `id`, time, name,
engine — a healthy process or redelivered ZIP is not fresh ([DATABASES.md](DATABASES.md)).
Optional skips are normal; missing or stale results fail. Inspect `docker compose logs signals`.
After configuration or CA edits, repeat step 4 using `docker compose up -d --force-recreate signals`
as the start command. Keep the volumes and the installation directory.
