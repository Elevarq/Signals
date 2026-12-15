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
        validate({"checks": [c7]}, "10001")
        for changes in (dict(id="C2"), dict(name="store_writable"), dict(status="warn"),
                        dict(status="fail"), dict(detail="other destination"),
                        dict(detail=c7["detail"].replace("10001", "0"))):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                validate({"checks": [{**c7, **changes}]}, "10001")
        for entries in ([], [c7, c7]):
            with self.assertRaises(ValueError):
                validate({"checks": entries}, "10001")

    def test_storage_legs(self):
        script = Path(__file__).with_name("provision-storage.sh").read_text()
        self.assertIn("signalsctl doctor --check C7 --json", script)
        self.assertIn("docker volume create", script)
        self.assertIn('signals_export_onto "$volume_view" volume 077 "$volume_name"', script)
        self.assertIn("--backends bind-022,bind-077,volume,nfs,smb", script)
        self.assertIn("doctor_c7_ok", script)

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
                                target_name="g5-target", collection_status="ok")))
                    line = json.dumps(dict(id="r", snapshot_id="snap", status="success",
                                           target_id=target, collected_at=collected))
                    z.writestr("query_runs.ndjson", line + ("\n"+line if duplicate else ""))
                    z.writestr("query_results.ndjson", json.dumps(dict(run_id=run, payload=payload)))
            find = check["find_export"]
            archive(payload=[{"key": 1}])
            self.assertIsNone(find(root, "different"))
            self.assertEqual(find(root, "snap"), path)
            for invalid in (dict(target=2), dict(collected="old"), dict(duplicate=True)):
                archive(payload=[{"key": 1}], **invalid)
                with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                    find(root, "snap")
            for run, payload in (("other", [1]), ("r", [])):
                archive(run, payload)
                with self.assertRaises(ValueError):
                    find(root, "snap")


unittest.main()
