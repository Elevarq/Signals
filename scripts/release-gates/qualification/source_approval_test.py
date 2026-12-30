"""Exercise the actual authorization entry point with synthetic GitHub evidence."""

import base64
import copy
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import source_approval as guard


class ApprovalTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.key = Path(folder.name) / "fixture"
        subprocess.run(
            ["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", self.key], check=True
        )
        self.sha = "a" * 40
        self.env = dict(
            GITHUB_REPOSITORY="Elevarq/Signals",
            GITHUB_REF="refs/heads/main",
            GITHUB_EVENT_NAME="workflow_dispatch",
            GITHUB_SHA=self.sha,
            GITHUB_RUN_ID="11",
            GITHUB_RUN_ATTEMPT="1",
            VERSION="2.0.0-rc.3",
        )
        self.api = {
            "commits/main": {"sha": self.sha},
            "actions/runs/11/approvals": [],
            "actions/runs/11": self.run_info("release-staged.yml"),
            "actions/runs/12": self.run_info("qualify-candidate.yml"),
            "actions/runs/13": self.run_info("promote-candidate.yml"),
        }
        # The signed operation may continue past its one-hour start window.
        for run, op in [(11, "stage"), (12, "qualify")]:
            self.api[f"actions/runs/{run}/attempts/1/jobs?per_page=100"] = {
                "jobs": [
                    {
                        "head_sha": self.sha,
                        "steps": [
                            {
                                "name": f"Verify independent source authorization ({op})",
                                "conclusion": "success",
                                "completed_at": "2030-03-17T17:46:40Z",
                            }
                        ],
                    }
                ]
            }
        self.ci = {
            "id": 4,
            "conclusion": "success",
            "head_sha": self.sha,
            "head_branch": "main",
            "event": "push",
            "path": ".github/workflows/ci.yml",
        }
        self.api["actions/runs/4/jobs?per_page=100"] = {
            "jobs": [{"name": "ci-gate", "conclusion": "success", "head_sha": self.sha}]
        }
        for item in [
            patch.dict(os.environ, self.env, clear=True),
            patch.object(guard, "api", self.gh),
            patch.object(
                guard, "KEY", self.key.with_suffix(".pub").read_text().strip()
            ),
            patch.object(guard, "checkout", return_value=self.sha),
            patch.object(guard.time, "time", return_value=1900000000),
        ]:
            item.start()
            self.addCleanup(item.stop)
        self.approve("stage", 11, "release-staged.yml", "candidate-write")

    def run_info(self, file):
        return dict(
            path=".github/workflows/" + file,
            head_sha=self.sha,
            head_branch="main",
            run_attempt=1,
            event="workflow_dispatch",
            conclusion="success",
            updated_at="2030-03-17T21:46:40Z",
        )

    def gh(self, path):
        if path.startswith("actions/workflows/ci.yml/runs?"):
            return {"workflow_runs": [self.ci]}
        return self.api[path]

    def approve(self, op, run, file, env, expires=1900001800, change=None):
        data = (
            f"repository=Elevarq/Signals\nref=refs/heads/main\nsha={self.sha}\n"
            f"version=2.0.0-rc.3\nworkflow={file}\nrun_id={run}\nattempt=1\n"
            f"operation={op}\nbuild_run_id=11\nexpires={expires}\n"
        )
        if change:
            data = data.replace(*change)
        sig = subprocess.check_output(
            [
                "ssh-keygen",
                "-Y",
                "sign",
                "-q",
                "-f",
                self.key,
                "-n",
                "elevarq-signals-release-v1",
            ],
            input=data.encode(),
        )
        self.api[f"actions/runs/{run}/approvals"] = [
            dict(
                state="approved",
                user={"id": 9465045},
                environments=[{"name": env}],
                comment=f"signals-v1 {expires} {base64.b64encode(sig).decode()}",
            )
        ]

    def test_stage(self):
        guard.check("stage")
        for field, value in [
            ("GITHUB_REF", "refs/heads/test"),
            ("GITHUB_SHA", "b" * 40),
            ("GITHUB_RUN_ATTEMPT", "2"),
            ("VERSION", "2.0.0"),
        ]:
            with (
                self.subTest(field=field),
                patch.dict(os.environ, {field: value}),
                self.assertRaises(ValueError),
            ):
                guard.check("stage")
        for target, key in [
            (self.ci, "head_sha"),
            (self.ci, "conclusion"),
            (self.api["commits/main"], "sha"),
        ]:
            with patch.dict(target, {key: "b" * 40}), self.assertRaises(ValueError):
                guard.check("stage")
        with (
            patch.object(guard, "checkout", return_value="b" * 40),
            self.assertRaises(ValueError),
        ):
            guard.check("stage")
        with patch.object(guard, "KEY", "invalid"), self.assertRaises(ValueError):
            guard.check("stage")
        with (
            patch.dict(self.api, {"actions/runs/11/approvals": []}),
            self.assertRaises(ValueError),
        ):
            guard.check("stage")
        for old, new in [
            (self.sha, "b" * 40),
            ("run_id=11", "run_id=99"),
            ("stage\n", "promote\n"),
            ("attempt=1", "attempt=2"),
            ("Elevarq/Signals", "other/repo"),
            ("build_run_id=11", "build_run_id=12"),
        ]:
            self.approve(
                "stage", 11, "release-staged.yml", "candidate-write", change=(old, new)
            )
            with self.subTest(old=old), self.assertRaises(ValueError):
                guard.check("stage")
        self.approve(
            "stage", 11, "release-staged.yml", "candidate-write", expires=1899999999
        )
        with self.assertRaises(ValueError):
            guard.check("stage")

    def test_separate_operations(self):
        os.environ.update(
            GITHUB_RUN_ID="12", BUILD_RUN_ID="11", BUILD_SOURCE_SHA=self.sha
        )
        self.approve("qualify", 12, "qualify-candidate.yml", "candidate-read")
        guard.check("qualify")
        step = self.api["actions/runs/11/attempts/1/jobs?per_page=100"]["jobs"][0][
            "steps"
        ][0]
        for field, value in [
            ("completed_at", "2030-03-17T19:00:00Z"),
            ("conclusion", "skipped"),
        ]:
            with patch.dict(step, {field: value}), self.assertRaises(ValueError):
                guard.check("qualify")
        os.environ.update(GITHUB_RUN_ID="13", QUALIFY_RUN_ID="12")
        self.result = {
            "qualification": {"run_id": "12-1", "harness_sha": self.sha},
            "gates": {"G1": {"run_id": "12-1", "qualification_harness_sha": self.sha}},
        }
        reader = patch.object(guard, "decision", return_value=self.result, create=True)
        reader.start()
        self.addCleanup(reader.stop)
        self.api["actions/runs/13/approvals"] = copy.deepcopy(
            self.api["actions/runs/12/approvals"]
        )
        self.api["actions/runs/13/approvals"][0]["environments"] = [
            {"name": "production"}
        ]
        with self.assertRaises(ValueError):
            guard.check("promote")
        self.approve("promote", 13, "promote-candidate.yml", "production")
        guard.check("promote")
        for record in [self.result["qualification"], self.result["gates"]["G1"]]:
            with patch.dict(record, {"run_id": "99-1"}), self.assertRaises(ValueError):
                guard.check("promote")
        with (
            patch.dict(self.api, {"actions/runs/12/approvals": []}),
            self.assertRaises(ValueError),
        ):
            guard.check("promote")
        self.api["actions/runs/11/approvals"] = []
        with self.assertRaises(ValueError):
            guard.check("promote")


if __name__ == "__main__":
    unittest.main()
