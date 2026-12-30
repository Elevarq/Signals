"""Linux CI only. Execute the customer fences, then independently inspect evidence."""
import datetime
import hashlib
import ipaddress
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import time
import zipfile


def run(*args, data="", binary=False):
    out = subprocess.run(args, input=data.encode(), stdout=subprocess.PIPE, check=True).stdout
    return out if binary else out.decode()


def require(value, message):
    if not value:
        raise RuntimeError(message)


source = Path(os.environ["SIGNALS_TEST_KIT"]).resolve(strict=True)
work, image, host, pg1, pg2, mysql, p1, p2, myport, ca = sys.argv[1:]
inputs = {"pg-primary": ("postgresql", p1, "postgres"),
          "pg-reporting": ("postgresql", p2, "postgres"),
          "mysql-orders": ("mysql", myport, "mysql")}
expected_image = run("docker", "image", "inspect", "--format", "{{.Id}}", image).strip()
start = time.monotonic()
os.umask(0o077)
guide = (source / "INSTALL.md").read_text()
blocks = re.findall(r"^```(?:bash|sql)\n(.*?)^```$", guide, re.M | re.S)
setup, pg_sql, mysql_sql, passwords, launch, check = blocks
init, plan, doctor, up, ps = launch.splitlines()
# External fixtures are fresh. Use the actual grant statements. Pass psql
# meta-commands separately so both password prompts have their own stdin.
secrets = []
for container in (pg1, pg2):
    secret = os.urandom(20).hex()
    args = ["docker", "exec", "-i", container, "psql", "-U", "postgres", "-v", "ON_ERROR_STOP=1"]
    for line in pg_sql.splitlines():
        args += ["-c", line]
    run(*args, data=secret + "\n" + secret + "\n")
    secrets.append(secret)
# Native Linux forwards the published port to the fixture through its
# default bridge. Grant only the address the database sees, never a wildcard.
client = str(ipaddress.ip_address(run("docker", "inspect", "--format",
    "{{.NetworkSettings.Networks.bridge.Gateway}}", mysql).strip()))
row = run("docker", "exec", "-i", mysql, "sh", "-ec",
          'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql -uroot -NBr',
          data=mysql_sql.replace("192.0.2.10", client))
secrets.append(row.splitlines()[0].split("\t")[2])
require(all(secrets), "role password generation failed")


def verify_archive(blob, since):
    with zipfile.ZipFile(io.BytesIO(blob)) as archive:
        files = {f: archive.read(f) for f in archive.namelist()}
    for secret in secrets:
        require(all(secret.encode() not in b for b in files.values()), "secret in export")
    manifest = files.pop("manifest.json")
    sig = files.pop("manifest.json.sig")
    doc = json.loads(manifest)
    require(doc["files"] == {k: hashlib.sha256(v).hexdigest() for k, v in files.items()},
            "manifest file set or hash mismatch")
    # The test compares signer continuity across recreation separately.
    Path("pub.der").write_bytes(bytes.fromhex("302a300506032b6570032100" + doc["public_key"]))
    Path("sig").write_bytes(bytes.fromhex(sig.decode()))
    Path("manifest").write_bytes(manifest)
    run("openssl", "pkeyutl", "-verify", "-pubin", "-keyform", "DER", "-inkey",
        "pub.der", "-rawin", "-in", "manifest", "-sigfile", "sig")
    meta = json.loads(files["metadata.json"])
    name = meta["target_name"]
    engine, port, database = inputs[name]
    ident = dict(host=host, port=int(port), dbname=database, username="signals_ro")
    require(meta["target_identity"] == ident and meta["engine"] == engine, "wrong source or engine")
    require(meta["collection_status"] == "ok", "no current evidence")
    snapshot, = [json.loads(line) for line in files["snapshots.ndjson"].splitlines()]
    require(snapshot["target_identity"] == ident, "snapshot identity mismatch")
    at = datetime.datetime.fromisoformat(snapshot["collected_at"].replace("Z", "+00:00"))
    require(at.timestamp() >= int(since), "stale snapshot")
    runs = [json.loads(line) for line in files["query_runs.ndjson"].splitlines()]
    results = [json.loads(line) for line in files["query_results.ndjson"].splitlines()]
    require({r["snapshot_id"] for r in runs} == {snapshot["id"]}, "wrong snapshot")
    succeeded = {r["id"] for r in runs if r["status"] == "success"}
    require(succeeded and succeeded == {r["run_id"] for r in results} and
            len(results) == len(succeeded) and any(r["payload"] for r in results), "empty or orphan payloads")
    current = {r["id"] for r in runs if r["status"] == "success" and
               datetime.datetime.fromisoformat(r["collected_at"].replace("Z", "+00:00")).timestamp() >= int(since)}
    require(any(r["run_id"] in current and r["payload"] for r in results), "only historical payloads")
    return name, snapshot["id"], doc["public_key"], at.timestamp()


def exercise(uid, gid, share):
    directory = Path(work) / uid / "signals"
    shutil.copytree(source, directory)
    os.chdir(directory)
    print(run("bash", "-ec", setup), flush=True)
    env = Path(".env")
    project = re.search(r"^COMPOSE_PROJECT_NAME=(signals-[a-f0-9]{32})$", env.read_text(), re.M)
    require(env.read_text().splitlines().count(f"SIGNALS_IMAGE={image}") == 1 or
            (os.environ.get("REL") and "-" not in os.environ["REL"] and
             f"SIGNALS_IMAGE=ghcr.io/elevarq/signals@{image.split('@')[-1]}" in env.read_text().splitlines()),
            "kit must contain the approved image digest")
    require(project and json.loads(run("docker", "compose", "config", "--format", "json"))["name"] == project[1],
            "project isolation failed")
    require(not run("docker", "volume", "ls", "-q", "--filter", "name=" + project[1]), "pre-existing storage")
    if uid != "10001":
        with env.open("a") as fp:
            fp.write(f"\nSIGNALS_UID={uid}\nSIGNALS_GID={gid}\nELEVARQ_SHARE_GID={share}\n")
    cfg = Path("config.yaml")
    content = cfg.read_text().replace("# ca_file:", "ca_file:")
    require("collection_interval: 1h" in content and "collection_interval: 1h" in guide,
            "verify using the documented poll interval")
    for label, (_, port, db) in inputs.items():
        content = re.sub(r"(name: " + label + r"\n    engine: \w+\n).*?    username:",
                         rf"\g<1>    host: {host}\n    port: {port}\n    database: {db}\n    username:", content, flags=re.S)
    cfg.write_text(content)
    shutil.copyfile(ca, "ca/db-ca.pem")
    run("bash", "-ec", passwords, data="\n".join(secrets) + "\n")
    require("EXCHANGE-READY" in run("bash", "-ec", init), "init did not finish")
    planned = json.loads(run("bash", "-ec", plan))
    require(set(planned["credential_refs"]) == set(inputs), "wrong credential plan")
    report = run("bash", "-ec", doctor)
    require("2 OK, 0 WARN, 0 FAIL" in report and "OK   C1 " in report and "OK   C7 " in report,
            "configuration and export checks must both pass")
    writer = ["docker", "compose", "exec", "-T", "signals"]
    seen = {}
    signer = set()
    originals = {}
    prior_start = prior_cid = None
    newest_snapshot = 0
    for phase in ("install", "restart", "recreate"):
        # R091 uses the last collection, not process startup. Wait beyond
        # that floor before both transitions, including on slow hosts.
        if phase != "install":
            time.sleep(max(0, newest_snapshot + 62 - time.time()))
        since = time.time()
        if phase == "install":
            run("bash", "-ec", up + "\n" + ps)
        elif phase == "restart":
            run("docker", "compose", "restart", "signals")
        else:
            run("docker", "compose", "up", "-d", "--force-recreate", "signals")
        deadline = time.monotonic() + 190
        cid = run("docker", "compose", "ps", "-q", "signals").strip()
        require(cid, "Signals failed to start")
        require(run("docker", "inspect", "--format", "{{.Image}}", cid).strip() == expected_image,
                "running image differs from the built image")
        anchor = run("docker", "inspect", "--format", "{{.State.StartedAt}}", cid).strip()
        require(anchor and anchor != prior_start and (phase != "recreate" or cid != prior_cid), "no new process")
        prior_start, prior_cid = anchor, cid
        if phase == "install":
            # Only test access. Never emit the directory listing or file contents.
            run(*writer, "sh", "-ec", """
                test -x /run/signals && ! test -r /run/signals || exit 1
                test -x /run/signals/credentials
                for f in /run/signals/credentials/*; do test -f "$f" && test -r "$f" || exit 1; done
            """)
            run("docker", "compose", "exec", "-T", "--user", "65534:65534", "signals",
                "sh", "-ec", "test -x /run/signals && ! test -r /run/signals/credentials && "
                "! test -x /run/signals/credentials")
        # Read when a customer following the guide would check. A startup
        # success must not mask a later attempt producing only skips.
        if phase == "install":
            time.sleep(65)
        expected = {}
        while time.monotonic() < deadline:
            state = run("docker", "inspect", "--format", "{{.State.Health.Status}}", cid).strip()
            logs = subprocess.check_output(["docker", "logs", "--since", anchor, cid], stderr=subprocess.STDOUT).decode()
            for line in logs.splitlines():
                if not line.startswith("{"):
                    continue
                record = json.loads(line)
                if record.get("audit_event") != "collection_completed" or record.get("target") not in inputs:
                    continue
                # Target was allow-listed above. Never log the full audit record or raw errors.
                status = record["status"] if record["status"] in ("success", "partial", "failed") else "unknown"
                counts = {key: record[key] for key in ("collectors_success", "collectors_failed", "collectors_skipped")
                          if type(record.get(key)) is int}
                require(record["collectors_success"] > 0 and record["status"] == "success" and
                        record["collectors_failed"] == 0,
                        f"collection was not meaningful: {phase} uid={uid} target={record['target']} "
                        f"status={status} counts={counts}")
                if record["snapshot_id"] != seen.get(record["target"]):
                    expected[record["target"]] = record["snapshot_id"]
            if state == "healthy" and expected.keys() == inputs.keys():
                break
            time.sleep(3)
        else:
            raise RuntimeError("missing healthy, fresh target evidence")
        require(run(*writer, "id", "-u").strip() == uid and run(*writer, "id", "-g").strip() == gid and
                share in run(*writer, "id", "-G").split(), "incorrect runtime identity")
        run(*writer, "sh", "-ec", 'for f in /data/signals.db /data/signals.db-wal /data/signals.db-shm /data/export-signing.key /run/signals/credentials/*; do test "$(stat -c %u:%a "$f")" = "$(id -u):600"; done')
        # Export completes asynchronously, after the audit event. Wait for
        # the actual snapshot IDs, never for a filename count alone.
        while True:
            tar = run("docker", "compose", "--profile", "check", "run", "--rm", "-T", "--entrypoint",
                      "sh", "reader", "-ec", 'cd /in && set -- *.zip; test -f "$1" || exit 0; exec tar -cf - "$@"',
                      binary=True)
            if not tar:
                require(time.monotonic() < deadline, "no published archives")
                time.sleep(2)
                continue
            now = {}
            found = set()
            with tarfile.open(fileobj=io.BytesIO(tar)) as inbox:
                for member in inbox:
                    if member.name.endswith(".zip"):
                        require(member.mode == 0o640 and member.gid == int(share), "wrong handoff access")
                        now[member.name] = inbox.extractfile(member).read()
                        with zipfile.ZipFile(io.BytesIO(now[member.name])) as archive:
                            found.add(json.loads(archive.read("snapshots.ndjson"))["id"])
            if set(expected.values()) <= found:
                break
            require(time.monotonic() < deadline, "timed out waiting for current exports")
            time.sleep(2)
        transcript = run("bash", "-ec", check)
        reader_output = transcript.splitlines()
        require(any("/in/" in line for line in reader_output), "reader did not list any ZIP")
        surfaces = transcript + run("docker", "inspect", cid) + logs
        require(not any(secret in surfaces for secret in secrets), "secret exposed by deployment")
        require(all(now.get(name) == data for name, data in originals.items()), "prior ZIP lost or overwritten")
        matches = set()
        for file in sorted(now.keys() - originals.keys(), reverse=True):
            with zipfile.ZipFile(io.BytesIO(now[file])) as archive:
                label = json.loads(archive.read("metadata.json"))["target_name"]
                snapshot = json.loads(archive.read("snapshots.ndjson"))["id"]
            if expected[label] != snapshot:
                continue
            name, sid, key, collected = verify_archive(now[file], since)
            newest_snapshot = max(newest_snapshot, collected)
            require("/in/" + Path(file).name in reader_output and
                    f'"target_name":"{name}"' in reader_output and f'"id":"{sid}"' in reader_output and
                    any("collection_completed" in line and sid in line for line in reader_output) and
                    sid != seen.get(name), "reader did not see the new snapshot")
            signer.add(key)
            matches.add(name)
        require(matches == inputs.keys() and len(signer) == 1, "not all current signed snapshots were delivered")
        originals, seen = now, expected
        print(f"GUIDE {phase} uid={uid}:{gid} share={share} elapsed={time.monotonic()-start:.1f}s verified {seen}", flush=True)
    # Only newly created CI projects in the disposable workspace are removed.
    run("docker", "compose", "down", "-v")


exercise("10001", "10001", "2000")
exercise("4242", "4243", "7700")
# The optional installer has its own isolated credentials later in this job.
run("docker", "exec", "-i", mysql, "sh", "-ec",
    'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql -uroot -NBr',
    data=f"DROP USER 'signals_ro'@'{client}';")
