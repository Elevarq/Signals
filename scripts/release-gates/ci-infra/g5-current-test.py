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
