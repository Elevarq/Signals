"""Match one explicitly requested G5 cycle to an archive as the consumer."""
import argparse
import json
from pathlib import Path
import sys
import zipfile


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
    for file in directory.glob("*.zip"):
        with zipfile.ZipFile(file) as archive:
            snap = json.loads(archive.read("snapshots.ndjson"))
            if snap.get("id") != snapshot:
                continue
            meta = json.loads(archive.read("metadata.json"))
            identity = dict(host="g5-pg", port=5432, dbname="postgres", username="signals_ro")
            if (meta.get("collection_status") != "ok" or meta["target_name"] != "g5-target" or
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


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("request")
    parser.add_argument("directory", type=Path)
    args = parser.parse_args()
    sid = completion(sys.stdin, args.request)
    if sid:
        found = find_export(args.directory, sid)
        if found:
            print(found)
