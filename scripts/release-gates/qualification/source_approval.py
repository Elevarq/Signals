"""Verify owner SSH approvals from protected environment reviews (#987)."""

import base64
import binascii
from datetime import datetime
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time

REPO = "Elevarq/Signals"
# Independently confirmed owner SSH signing key, GitHub public signing key 920571.
KEY = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFych7b6yTw33zBMJAKqc/DeycBokS8nVaY1iAaABfAY"
OPS = {
    "stage": ("release-staged.yml", "candidate-write"),
    "qualify": ("qualify-candidate.yml", "candidate-read"),
    "promote": ("promote-candidate.yml", "production"),
}


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def api(path):
    return json.loads(subprocess.check_output(["gh", "api", f"repos/{REPO}/{path}"]))


def checkout():
    return subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()


def authorize(op, sha, version, run, build, previous=False):
    workflow, environment = OPS[op]
    path = f"actions/runs/{run}"
    info = api(path)
    require(
        info["path"] == ".github/workflows/" + workflow
        and info["head_branch"] == "main"
        and info["head_sha"] == sha
        and info["event"] == "workflow_dispatch",
        "workflow identity mismatch",
    )
    attempt = info["run_attempt"]
    if previous:
        require(info["conclusion"] == "success", "original build did not succeed")
        # The signed deadline governs starting the operation. Recheck the
        # original successful authorization step, including its run attempt.
        jobs = api(f"{path}/attempts/{attempt}/jobs?per_page=100")["jobs"]
        checks = [
            step["completed_at"]
            for job in jobs
            if job["head_sha"] == sha
            for step in job["steps"]
            if step["name"] == f"Verify independent source authorization ({op})"
            and step["conclusion"] == "success"
        ]
        require(len(checks) == 1, "missing or ambiguous original authorization")
        at = datetime.fromisoformat(checks[0].replace("Z", "+00:00")).timestamp()
    else:
        require(str(attempt) == os.environ["GITHUB_RUN_ATTEMPT"], "wrong attempt")
        at = time.time()
    with tempfile.TemporaryDirectory() as directory:
        allowed = Path(directory) / "signers"
        allowed.write_text(f"fheikens {KEY}\n")
        signature = Path(directory) / "approval.sig"
        for review in api(path + "/approvals"):
            if (
                review["state"] != "approved"
                or review["user"]["id"] != 9465045
                or not any(e["name"] == environment for e in review["environments"])
            ):
                continue
            match = re.fullmatch(
                r"signals-v1 ([0-9]{10}) ([A-Za-z0-9+/=]{1,1024})",
                (review.get("comment") or "").strip(),
            )
            if not match:
                continue
            expires, encoded = match.groups()
            if not at < int(expires) <= at + 3600:
                continue
            try:
                signature.write_bytes(base64.b64decode(encoded, validate=True))
            except binascii.Error:
                continue
            message = (
                f"repository={REPO}\nref=refs/heads/main\nsha={sha}\nversion={version}\n"
                f"workflow={workflow}\nrun_id={run}\nattempt={attempt}\n"
                f"operation={op}\nbuild_run_id={build}\nexpires={expires}\n"
            )
            result = subprocess.run(
                [
                    "ssh-keygen",
                    "-Y",
                    "verify",
                    "-f",
                    allowed,
                    "-I",
                    "fheikens",
                    "-n",
                    "elevarq-signals-release-v1",
                    "-s",
                    signature,
                ],
                input=message.encode(),
                capture_output=True,
                check=False,
            )
            if result.returncode == 0:
                print(
                    f"Verified owner authorization for {op} {version} {sha} run {run}-{attempt}"
                )
                return f"{run}-{attempt}"
    raise ValueError(
        f"missing, invalid or expired signed {environment} review for run {run}"
    )


def decision():
    return json.loads(Path("decision/qualification-decision.json").read_bytes())


def check(op):
    env = os.environ
    require(
        env["GITHUB_REPOSITORY"] == REPO
        and env["GITHUB_REF"] == "refs/heads/main"
        and env["GITHUB_EVENT_NAME"] == "workflow_dispatch",
        "not a main release dispatch",
    )
    sha, version, run = env["GITHUB_SHA"], env["VERSION"], env["GITHUB_RUN_ID"]
    require(
        re.fullmatch(r"[0-9a-f]{40}", sha)
        and checkout() == sha == api("commits/main")["sha"],
        "checkout, dispatch and current main must match",
    )
    require(
        re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[A-Za-z0-9.-]+)?", version),
        "invalid version",
    )
    build = run if op == "stage" else env["BUILD_RUN_ID"]
    require(re.fullmatch("[1-9][0-9]*", build), "invalid build run")
    if op != "stage":
        require(env["BUILD_SOURCE_SHA"] == sha, "candidate source mismatch")
        authorize("stage", sha, version, build, build, previous=True)
    if op == "promote":
        qualified = env["QUALIFY_RUN_ID"]
        require(re.fullmatch("[1-9][0-9]*", qualified), "invalid qualification run")
        attempt = authorize("qualify", sha, version, qualified, build, previous=True)
        result = decision()
        proof = result["qualification"]
        require(
            proof["run_id"] == attempt
            and proof["harness_sha"] == sha
            and all(
                g["run_id"] == attempt and g["qualification_harness_sha"] == sha
                for g in result["gates"].values()
            ),
            "qualification attempt mismatch",
        )
    ci = api(
        f"actions/workflows/ci.yml/runs?branch=main&event=push&head_sha={sha}&per_page=1"
    )
    runs = ci["workflow_runs"]
    require(
        runs
        and runs[0]["path"] == ".github/workflows/ci.yml"
        and runs[0]["head_branch"] == "main"
        and runs[0]["event"] == "push"
        and runs[0]["head_sha"] == sha
        and runs[0]["conclusion"] == "success",
        "missing green main CI",
    )
    jobs = api(f"actions/runs/{runs[0]['id']}/jobs?per_page=100")["jobs"]
    require(
        any(
            j["name"] == "ci-gate"
            and j["head_sha"] == sha
            and j["conclusion"] == "success"
            for j in jobs
        ),
        "missing ci-gate at source SHA",
    )
    authorize(op, sha, version, run, build)


if __name__ == "__main__":
    try:
        check(sys.argv[1])
    except (ValueError, KeyError, subprocess.CalledProcessError) as exc:
        sys.exit(f"Source approval rejected: {exc}")
