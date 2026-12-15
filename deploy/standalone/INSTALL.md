# Install Signals with Docker Compose

Use a Linux host with Docker Engine, Compose v2, Bash, free loopback port 8081
and local storage. Allow access to both PostgreSQL servers and MySQL 8.0.18+ or 8.4.
Have database admin access and the issuing CA if your servers use private TLS.

## 1. Prepare a new installation

Obtain the verified Signals standalone bundle for your chosen build. Extract
it into a new private directory. Run all Bash commands there in a fresh Bash session.
Check the files against the manifest delivered with your trusted build.

```bash
set -e
sha256sum -c CHECKSUMS.txt
umask 077
cp .env.example .env
mkdir ca credentials
```

Check that `.env` names the approved public image by digest. Stop if the image
is missing or differs from your build. Use the default UID and GID 10001 or
set `SIGNALS_UID` and `SIGNALS_GID` to your non-root numeric IDs before init.
Choose a dedicated `ELEVARQ_SHARE_GID` (default 2000) for exchange access.
The example retains the newest 168 ZIPs per target in a new Docker volume.
Adjust `SIGNALS_EXPORT_MAX_FILES` before startup if you need longer history.

## 2. Create monitoring logins
In an admin **psql** session on each new PostgreSQL cluster, run the following.
Use a different generated password for each login. If both databases share a
cluster, create the role once and use its password for both. The role needs
CONNECT on the monitored database if the default grant has been revoked.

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
For a faster installation check, set `collection_interval: 1m` temporarily.
Edit `config.yaml` to set hosts, ports and database names. Keep the three target
labels below. Use hostnames on the certificates. TLS verifies certificates
and names by default. For a private CA, put its public PEM in `ca/db-ca.pem`
and uncomment `defaults.ca_file`. Never copy a CA private key. Only if you
accept plaintext, set `tls: false` on that target and omit its own CA setting.
A login requiring SSL cannot use plaintext. Signals never downgrades on error.

```bash
chmod 755 ca
chmod 644 config.yaml
if test -f ca/db-ca.pem; then chmod 644 ca/db-ca.pem; fi
docker compose config -q
docker compose run --rm --no-deps signals signalsctl print-install-plan --config /etc/signals/config.yaml
```

Check that the plan lists all three targets. Enter the passwords when prompted.
Stop on any error. Keep reader UID 23001 distinct from the writer.

```bash
set +x
for name in pg-primary pg-reporting mysql-orders; do
  IFS= read -rs -p "Password for $name: " secret && echo && test -n "$secret" &&
    printf '%s' "$secret" > "credentials/$name" || { unset secret; echo "Password required" >&2; false; }
  unset secret
done
```

## 4. Provision storage and start
The one-time administrator job sets private credential ownership and prepares
the database and exchange volumes. Expect `EXCHANGE-READY`.

```bash
docker compose --profile init run --rm exchange-init
docker compose up -d signals
docker compose ps
```

## 5. Verify collection and export
Wait for `healthy`, then check the first cycle with a different, read-only UID.

```bash
docker compose logs --since 10m signals | grep collection_completed
docker compose --profile check run --rm reader
```

Require a new successful event with positive `collectors_success` for **each**
target and a readable ZIP showing its name, engine and `collection_status` of
`ok`. Optional skips are normal. Missing targets or zero successes fail the check.
Use `docker compose logs signals` to investigate. After any config edit, run
`docker compose up -d --force-recreate signals`. Preserve both volumes.
