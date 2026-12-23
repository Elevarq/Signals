#!/usr/bin/env python3
"""Offline admission tests. Neither AWS nor Docker is contacted."""
import hashlib
import importlib.util
import os
from pathlib import Path
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("registry", Path(__file__).with_name("private-registry.py"))
registry = importlib.util.module_from_spec(spec)
spec.loader.exec_module(registry)
HOST = "123456789012.dkr.ecr.us-east-1.amazonaws.com"
ACCOUNT = HOST.split(".")[0]
BODY = b"local non-product fixture"
DIGEST = "sha256:" + hashlib.sha256(BODY).hexdigest()
NAME = "signals-candidates"


class Admission(unittest.TestCase):
    def setUp(self):
        self.meta = dict(registryId=ACCOUNT, repositoryUri=HOST + "/elevarq/" + NAME,
                         imageTagMutability="IMMUTABLE")
        self.result = {"failures": [], "images": [{"imageId": {"imageDigest": DIGEST}}]}

    def check(self, allowed=True, anon=401, status=200, data=BODY):
        with patch.object(registry, "get", side_effect=[(anon, b""), (status, data)]) as get, \
             patch.object(registry, "aws", side_effect=[self.result, {"repositories": [self.meta]}]) as aws:
            registry.check_marker(HOST, ACCOUNT, NAME, DIGEST, "fixture", allowed)
            self.assertEqual(get.call_args_list[0].args, (HOST, NAME, DIGEST))
            self.assertEqual(aws.call_args_list[0].kwargs, {"denied": not allowed})

    def test_tls_and_redirect_isolation(self):
        with patch.object(registry.urllib.request, "build_opener") as build:
            build.return_value.open.return_value.__enter__.return_value.status = 200
            registry.get(HOST, NAME, DIGEST, "fixture")
            _, redirect, https = build.call_args.args
            self.assertIsNone(redirect.redirect_request())
            self.assertTrue(https._context.check_hostname)
            self.assertEqual(https._context.verify_mode, registry.ssl.CERT_REQUIRED)
            req = build.return_value.open.call_args.args[0]
            self.assertNotIn("Authorization", req.headers)
            self.assertEqual(req.get_header("Authorization"), "Basic fixture")
            self.assertEqual(req.type, "https")
            self.assertEqual(req.host, HOST)

    def test_authorized_and_denied(self):
        self.check()
        self.check(False, status=403)

    def test_denial_requires_explicit_forbidden(self):
        for code in (200, 301, 401, 404, 500):
            with self.assertRaises(SystemExit):
                self.check(False, status=code)

    def test_private_digest_and_metadata(self):
        for opts in (dict(anon=200), dict(anon=302), dict(anon=404), dict(status=403),
                     dict(status=404), dict(data=b"replaced")):
            with self.assertRaises(SystemExit):
                self.check(**opts)
        for key in self.meta:
            with patch.dict(self.meta, {key: "unexpected"}), self.assertRaises(SystemExit):
                self.check()
        self.result["failures"].append("missing")
        with self.assertRaises(SystemExit):
            self.check()

    def test_account_role_and_package_scope(self):
        with patch.dict(os.environ, {"GITHUB_REPOSITORY": "Elevarq/Signals",
                                     "CANDIDATE_REGISTRY": HOST}), \
             patch.object(registry, "get") as network:
            for item in ("workbench-candidates", NAME + "@latest", "../" + NAME):
                with self.assertRaises(SystemExit):
                    registry.main([item])
            with patch.object(registry, "aws", return_value={"Account": ACCOUNT, "Arn": "wrong"}), \
                 self.assertRaises(SystemExit):
                registry.main(["--admit", "write"])
            os.environ["CANDIDATE_REGISTRY"] = HOST + ".invalid"
            with self.assertRaises(SystemExit):
                registry.main([NAME])
            network.assert_not_called()

    def test_six_repositories_with_distinct_roles(self):
        import base64
        for product, allowed in registry.PRODUCTS.items():
            for mode in ("denied", "read", "write"):
                suffix = "denied" if mode == "denied" else product.lower() + "-" + mode
                who = {"Account": ACCOUNT, "Arn": f"arn:aws:sts::{ACCOUNT}:assumed-role/elevarq-candidate-{suffix}/run"}
                token = {"authorizationData": [{"proxyEndpoint": "https://" + HOST,
                          "authorizationToken": base64.b64encode(b"AWS:fixture").decode()}]}
                with patch.dict(os.environ, {"MARKER": DIGEST}), \
                     patch.object(registry, "aws", side_effect=[who, token]), \
                     patch.object(registry, "check_marker") as marker, \
                     patch.object(registry.subprocess, "run") as login:
                    registry.admit(HOST, ACCOUNT, product, mode)
                    self.assertEqual(marker.call_count, 6)
                    checked = {c.args[2] for c in marker.call_args_list if c.args[-1]}
                    self.assertEqual(checked, set() if mode == "denied" else allowed)
                    if mode == "denied":
                        login.assert_not_called()
                    else:
                        self.assertEqual(login.call_args.kwargs["input"], b"fixture")
                        self.assertNotIn("fixture", login.call_args.args[0])

    def test_digest_reinspection(self):
        with patch.dict(os.environ, {"GITHUB_REPOSITORY": "Elevarq/Signals",
                                     "CANDIDATE_REGISTRY": HOST}), \
             patch.object(registry, "get", return_value=(401, b"")), \
             patch.object(registry.subprocess, "check_output") as read:
            read.return_value = BODY
            registry.main([NAME + "@" + DIGEST])
            read.return_value = b"changed"
            with self.assertRaises(SystemExit):
                registry.main([NAME + "@" + DIGEST])

    def test_api_denial_cannot_be_a_missing_repository(self):
        with patch.object(registry.subprocess, "run") as proc:
            proc.return_value.returncode = 254
            proc.return_value.stderr = b"(RepositoryNotFoundException)"
            with self.assertRaises(SystemExit):
                registry.aws("ecr", "batch-get-image", denied=True)
            proc.return_value.stderr = b"(AccessDeniedException)"
            registry.aws("ecr", "batch-get-image", denied=True)


if __name__ == "__main__":
    unittest.main()
