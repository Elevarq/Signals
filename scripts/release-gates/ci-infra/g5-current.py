"""Match one explicitly requested G5 cycle to an archive as the consumer."""
import argparse
import json
import re
import hashlib
from pathlib import Path
import sys
import zipfile


def doctor(report, uid, gid, denied=False):
    checks = report.get("checks", [])
    if not all(x.isdecimal() and int(x) > 0 for x in (uid, gid)) or len(checks) != 1:
        raise ValueError("G5 requires one non-root C7 result")
    result = checks[0]
    detail = result.get("detail", "")
    if (result.get("id") != "C7" or result.get("name") != "export_dest_writable" or
            result.get("status") != ("fail" if denied else "ok") or
            not re.search(rf"\buid={uid} gid={gid}\b", detail) or
            not re.search(r"(?<!\S)/inbox(?=\s)", detail) or
            (denied and "permission denied" not in detail.lower()) or
            (not denied and not detail.startswith("/inbox writable "))):
        raise ValueError("G5 C7 has wrong status, cause, path or identity")


def signed(path, expected):
    from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
    with zipfile.ZipFile(path) as z:
        raw = z.read("manifest.json")
        manifest = json.loads(raw)
        sig = bytes.fromhex(z.read("manifest.json.sig").decode())
        Ed25519PublicKey.from_public_bytes(bytes.fromhex(expected)).verify(sig, raw)
        files = manifest["files"]
        if (manifest["public_key"] != expected or manifest["signature_alg"] != "ed25519" or
                sorted(z.namelist()) != sorted([*files, "manifest.json", "manifest.json.sig"]) or
                any(hashlib.sha256(z.read(k)).hexdigest() != v for k, v in files.items())):
            raise ValueError("invalid signed archive")


def completion(log, request):
    for line in log:
        if not line.startswith("{"):
            continue
        event = json.loads(line)
        if event.get("request_id") != request:
            continue
        if event.get("audit_event") == "collect_now_dropped":
            raise ValueError("G5 request dropped")
        if event.get("audit_event") != "collection_completed":
            continue
        if (event["target"] != "g5-target" or event["status"] != "success" or
                event.get("forced") is not True or event["collectors_success"] <= 0 or
                event["collectors_failed"] != 0 or not event.get("snapshot_id")):
            raise ValueError("G5 did not collect usable evidence for g5-target")
        return event["snapshot_id"]
    return None


def find_export(directory, snapshot):
    for file in directory.iterdir():
        if not file.name.endswith(".zip"):
            continue
        with zipfile.ZipFile(file) as archive:
            snap = json.loads(archive.read("snapshots.ndjson"))
            if snap.get("id") != snapshot:
                continue
            meta = json.loads(archive.read("metadata.json"))
            identity = dict(host="g5-pg", port=5432, dbname="postgres", username="signals_ro")
            if (meta.get("snapshot_count") != 1 or meta.get("collection_status") != "ok" or meta["target_name"] != "g5-target" or
                    meta["engine"] != "postgresql" or meta["target_identity"] != identity or
                    snap["target_identity"] != identity):
                raise ValueError("G5 archive has wrong target, engine or collection status")
            runs = [json.loads(row) for row in archive.read("query_runs.ndjson").splitlines()]
            results = [json.loads(row) for row in archive.read("query_results.ndjson").splitlines()]
            succeeded = {r["id"] for r in runs if r["status"] == "success"}
            current = {r["id"] for r in runs if r["status"] == "success" and
                       r["collected_at"] == snap["collected_at"]}
            if (not current or len({r["id"] for r in runs}) != len(runs) or
                    {r["target_id"] for r in runs} != {snap["target_id"]} or
                    {r["snapshot_id"] for r in runs} != {snapshot} or
                    {r["run_id"] for r in results} != succeeded or len(results) != len(succeeded) or
                    not any(r["payload"] for r in results if r["run_id"] in current)):
                raise ValueError("G5 archive is empty or has inconsistent run and result IDs")
            return file
    return None


def outcomes(log):
    # One startup export, then the interrupted and offline requests. The
    # latter can be coalesced only while the first is still in flight.
    events = [json.loads(line) for line in log if line.startswith("{")]
    results = []
    for row in events:
        msg = row.get("msg", "")
        if msg == "scheduled export written" and row.get("files") == 1:
            value = "ok"
        elif msg.startswith("scheduled export failed;") and row.get("written") == 0:
            value = "failed"
        elif msg.startswith("scheduled export: delivery already in flight"):
            if not results:
                continue  # Initial empty-store push can race startup.
            value = "merged"
        else:
            continue
        if row.get("dest") != "/inbox":
            raise ValueError("wrong export destination")
        results.append(value)
    if (len(results) != 3 or results[0] != "ok" or results[2] == "merged"):
        raise ValueError("missing or unexpected delivery outcomes: " + str(results))
    if results[1] == "merged":
        # The interrupted worker may not yet have read the latest
        # snapshot when the second collection finishes (SE-R016).
        return [(0,1)] if results[2] == "ok" else []
    return [(i,) for i, value in enumerate(results[1:]) if value == "ok"]


def resumed(directory, snapshots, choices, temp):
    final = re.fullmatch(r"\.(.+\.zip)-[0-9]+\.tmp", temp)
    if not final:
        raise ValueError("invalid interrupted transfer name")
    for i in choices:
        path = find_export(directory, snapshots[i])
        if path:
            if (path.name == final[1]) != (0 in choices):
                raise ValueError("delivery does not match interrupted transfer")
            print("G5 recovered", path.name, "snapshot", snapshots[i], file=sys.stderr)
            return path
    raise ValueError("no matching forced snapshot after reconnect")


def recovery(log, folder, key, baseline, temp, *snapshots):
    directory = Path(folder)
    expected = {Path(path).name: digest for digest, path in
                (line.split(maxsplit=1) for line in baseline.splitlines())}
    for name, digest in expected.items():
        if hashlib.sha256((directory / name).read_bytes()).hexdigest() != digest:
            raise ValueError("baseline changed")
    for choices in outcomes(log):
        path = resumed(directory, snapshots, choices, temp)
        if path.name in expected:
            raise ValueError("reported delivery missing after reconnect")
        signed(path, key)
        expected[path.name] = hashlib.sha256(path.read_bytes()).hexdigest()
    if set(expected) != {p.name for p in directory.iterdir() if p.name.endswith(".zip")}:
        raise ValueError("unexpected publication during recovery")
    for name, digest in sorted(expected.items(), key=lambda item: item[1]):
        print(digest, name)


if __name__ == "__main__":
    if sys.argv[1] == "--recovery":
        recovery(sys.stdin, *sys.argv[2:])
        sys.exit(0)
    if sys.argv[1] == "--doctor":
        doctor(json.load(sys.stdin), sys.argv[2], sys.argv[3], len(sys.argv) == 5)
        sys.exit(0)
    parser = argparse.ArgumentParser()
    parser.add_argument("request")
    parser.add_argument("directory", type=Path, nargs="?")
    parser.add_argument("key", nargs="?")
    args = parser.parse_args()
    sid = completion(sys.stdin, args.request)
    if sid and not args.directory:
        print(sid)
    elif sid:
        found = find_export(args.directory, sid)
        if found:
            signed(found, args.key)
            print(sid, found.name)
