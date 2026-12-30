"""Synthetic negative cases for the G5 request, audit and ZIP join."""
import io
import json
from pathlib import Path
import runpy
import tempfile
import unittest
import zipfile

check = runpy.run_path(str(Path(__file__).with_name("g5-current.py")))
event = dict(audit_event="collection_completed", request_id="new", target="g5-target",
             status="success", forced=True, snapshot_id="snap", collectors_success=1,
             collectors_failed=0)
source = dict(host="g5-pg", port=5432, dbname="postgres", username="signals_ro")


class G5(unittest.TestCase):
    def test_doctor(self):
        validate = check["doctor"]
        c7 = dict(id="C7", name="export_dest_writable", status="ok",
                  detail="/inbox writable (uid=10001 gid=10001) dev=9 — traverse/create/write/rename/remove OK")
        validate({"checks": [c7]}, "10001", "10001")
        denied = dict(c7, status="fail", detail="export_dest /inbox is not writable by uid=10001 gid=47: permission denied")
        validate({"checks":[denied]}, "10001", "47", denied=True)
        for bad in [c7, dict(denied, status="warn"), dict(denied, detail="uid=10001"),
                    dict(denied, detail=denied["detail"].replace("/inbox","/data")),
                    dict(denied, detail=denied["detail"].replace("gid=47","gid=470"))]:
            with self.assertRaises(ValueError):
                validate({"checks":[bad]}, "10001", "47", denied=True)
        for changes in (dict(id="C2"), dict(name="store_writable"), dict(status="warn"),
                        dict(status="fail"), dict(detail="other destination"),
                        dict(detail=c7["detail"].replace("10001", "0"))):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                validate({"checks": [{**c7, **changes}]}, "10001", "10001")
        for entries in ([], [c7, c7]):
            with self.assertRaises(ValueError):
                validate({"checks": entries}, "10001", "10001")

    def test_storage_legs(self):
        script = Path(__file__).with_name("provision-storage.sh").read_text()
        self.assertIn("signalsctl doctor --check C7 --json", script)
        self.assertIn("docker volume create", script)
        self.assertIn("pg_verify_ro g5-pg signals_ro pw postgres\n", script)
        self.assertNotIn('chown "${SIGNALS_UID}:${SHARED_GID}" "${dir}"', script)
        self.assertIn('$(host_mounts) == "$original_mounts"', script)
        denial = script.split("denial() {")[1].split("interrupt() {")[0]
        self.assertIn("mounted=$(mount_id)", denial)
        self.assertNotIn('-o MAJ:MIN', script)
        self.assertIn('$3==device', script)
        self.assertNotIn('[[ $(inventory', script)
        self.assertNotIn('[[ $(logs', script)
        self.assertLess(script.index("containers=$(docker ps"), script.index("trap on_exit EXIT"))
        self.assertNotIn('umount -l', script)
        self.assertNotIn('username=root', script)

    def test_receipts(self):
        import copy
        verify = runpy.run_path(str(Path(__file__).parent.parent / "reviewer/verify-provision-evidence.py"))["storage"]
        cases = "bind-022 bind-077 volume nfs smb nfs-custom smb-custom nfs-denial smb-denial nfs-interrupt smb-interrupt".split()
        records = []
        for i, case in enumerate(cases):
            fs = "nfs4" if case.startswith("nfs") else "cifs" if case.startswith("smb") else "local"
            row = dict(account=23105 if case=="smb-custom" else 1003 if fs=="cifs" else 0, case=case, fs=fs, writer=1001, reader=1002, request=str(i), snapshot=str(i),
                       mode="640", group=20001, owner=23105 if case.endswith("custom") else 1003 if fs=="cifs" else 1001,
                       presented=23105 if case=="nfs-custom" else 1001,
                       reader_view=23105 if case=="smb-custom" else 1002 if fs=="cifs" else 23105 if case=="nfs-custom" else 1001,
                       sha256="%064x"%i, server_sha256="%064x"%i,
                       checks=["c7","signature","read","retire","excluded","policy"])
            if case.endswith("denial"):
                row["checks"] += ["boot","denied_c7","revoked","absent"]
            if case.endswith("interrupt"):
                row.update(offline_request="o"+str(i), offline_snapshot="z"+str(i))
                row["checks"] += ["transfer","offline","alive","reconnected","clean"]
            if case == "smb-interrupt":
                row["checks"] += ["protect_denial"]
            if case.endswith(("denial","interrupt")):
                row.update(fault_request="f"+str(i), fault_snapshot="s"+str(i))
            records.append(row)
        verify(records)
        # Exercise the actual emitter and reviewer as a pair. Order is not
        # evidence, but every case is mandatory and must appear once.
        from unittest.mock import patch
        import os
        here = Path(__file__).parent
        emit = runpy.run_path(str(here / "emit-provision-evidence.py"))["main"]
        review = runpy.run_path(str(here.parent / "reviewer/verify-provision-evidence.py"))["verify"]
        digest = "localhost:5050/signals@sha256:" + "a"*64
        with tempfile.TemporaryDirectory() as folder, patch.dict(os.environ, HARNESS_SHA="c"*40, RUN_ID="123-1"):
            evidence = Path(folder) / "evidence.json"
            (evidence.parent / "receipts.jsonl").write_text("".join(json.dumps(r)+"\n" for r in reversed(records)))
            keys = "real_export_written,mode_0640,consumer_read_ok,no_root_no_0777,doctor_c7_ok"
            self.assertEqual(emit(["--gate","G5.storage","--out",str(evidence),"--digest",digest,"--assertions",keys]), 0)
            self.assertEqual(review(evidence,digest,[],[],[],True), [])
            valid = json.loads(evidence.read_text())
            for bad in [dict(backends=cases[:-1]), dict(backends=cases+[cases[0]]),
                        dict(backends=cases[:-1]+["unknown"]), dict(contract=2), dict(harness="wrong"),
                        dict(run="123-2"), dict(candidate_image_digest=digest.replace("localhost","other"))]:
                evidence.write_text(json.dumps({**valid, **bad}))
                self.assertTrue(review(evidence,digest,[],[],[],True))
        for change in [dict(owner=1004), dict(offline_request=""), dict(offline_snapshot="0"), dict(reader=1001), dict(snapshot="0"), dict(request="0"), dict(fs="local"),
                       dict(server_sha256="0"*64), dict(checks=["c7"]), dict(fault_request="10"),dict(mode="644")]:
            bad = copy.deepcopy(records)
            bad[-1].update(change)
            with self.assertRaises(ValueError):
                verify(bad)
        for change in [dict(reader_view=1002), dict(account=1003, owner=1003), dict(presented=23105)]:
            bad = copy.deepcopy(records)
            bad[6].update(change)
            with self.assertRaises(ValueError):
                verify(bad)
        for bad in [records[:-1], records+records[:1], [], None]:
            with self.assertRaises(ValueError):
                verify(bad)

    def test_recovery(self):
        tally = check["outcomes"]
        ok = dict(msg="scheduled export written", files=1, dest="/inbox")
        fail = dict(msg="scheduled export failed; some databases may not have been written this delivery", written=0, dest="/inbox")
        merged = dict(msg="scheduled export: delivery already in flight, coalescing this trigger", dest="/inbox")
        def events(*rows):
            return [json.dumps(r) for r in (ok, *rows)]
        self.assertEqual(tally(events(merged, ok)), [(0,1)])
        self.assertEqual(tally(events(fail, ok)), [(1,)])
        self.assertEqual(tally(events(merged, fail)), [])
        with tempfile.TemporaryDirectory() as folder:
            partial = Path(folder) / ".unexpected.partial"
            partial.touch()
            with self.assertRaisesRegex(ValueError, "unexpected publication"):
                check["recovery"](events(merged, fail), folder, "key", "", ".export.zip-1.tmp", "a", "b")
        self.assertEqual(tally(events(ok, ok)), [(0,), (1,)])
        self.assertEqual(tally(events(ok, fail)), [(0,)])
        for invalid in (events(), events(merged), events(ok), events(merged, ok, ok),
                        events(merged, dict(ok, files=0)), events(merged, dict(ok, dest="/data"))):
            with self.assertRaises(ValueError):
                tally(invalid)

    def test_completion(self):
        complete = check["completion"]
        self.assertIsNone(complete(io.StringIO(json.dumps(event)), "other"))
        self.assertEqual(complete(io.StringIO(json.dumps(event)), "new"), "snap")
        for change in (dict(collectors_success=0), dict(status="failed"),
                       dict(audit_event="collect_now_dropped"), dict(forced=False)):
            with self.assertRaises(ValueError):
                complete(io.StringIO(json.dumps({**event, **change})), "new")

    def test_export(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            path = root / "export.zip"
            def archive(run="r", payload=None, target=1, collected="now", duplicate=False):
                with zipfile.ZipFile(path, "w") as z:
                    z.writestr("snapshots.ndjson", json.dumps(dict(id="snap", target_id=1, collected_at="now", target_identity=source)))
                    z.writestr("metadata.json", json.dumps(dict(target_identity=source, engine="postgresql",
                                target_name="g5-target", snapshot_count=1, collection_status="ok")))
                    line = json.dumps(dict(id="r", snapshot_id="snap", status="success",
                                           target_id=target, collected_at=collected))
                    z.writestr("query_runs.ndjson", line + ("\n"+line if duplicate else ""))
                    z.writestr("query_results.ndjson", json.dumps(dict(run_id=run, payload=payload)))
            find = check["find_export"]
            archive(payload=[{"key": 1}])
            with self.assertRaises(FileNotFoundError):
                find(root / "missing", "snap")
            self.assertIsNone(find(root, "different"))
            self.assertEqual(find(root, "snap"), path)
            # The observed file is created before the worker locks
            # the latest snapshot. Only a logged coalescence permits either.
            match = check["resumed"]
            for ids in [("snap","later"), ("earlier","snap")]:
                self.assertEqual(match(root,ids,(0,1),".export.zip-52.tmp"),path)
            for ids, choices, temp in [
                    (("old","snap"), (0,), ".export.zip-52.tmp"),
                    (("old","other"), (0,1), ".export.zip-52.tmp"),
                    (("snap","other"), (0,1), ".wrong.zip-52.tmp"),
                    (("snap","other"), (0,1), "invalid"),
                    (("old","snap"), (1,), ".export.zip-52.tmp")]:
                with self.assertRaises(ValueError):
                    match(root,ids,choices,temp)
            for invalid in (dict(target=2), dict(collected="old"), dict(duplicate=True)):
                archive(payload=[{"key": 1}], **invalid)
                with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                    find(root, "snap")
            for run, payload in (("other", [1]), ("r", [])):
                archive(run, payload)
                with self.assertRaises(ValueError):
                    find(root, "snap")


unittest.main()
