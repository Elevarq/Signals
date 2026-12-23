#!/usr/bin/env python3
"""Private ECR admission. No credential is sent before identity and host validation."""
import base64
import hashlib
import json
import os
import re
import ssl
import subprocess
import urllib.error
import urllib.request
import sys

REGION = "us-east-1"
PRODUCTS = {
    "Signals": {"signals-candidates", "charts-candidates/signals", "signals-candidate-assets"},
    "Workbench": {"workbench-candidates", "charts-candidates/workbench"},
    "Analyzer": {"elevarq-candidates", "workbench-candidates"},
}
ALL = set.union(*PRODUCTS.values())
DIGEST = re.compile(r"sha256:[a-f0-9]{64}")
ACCEPT = ", ".join(("application/vnd.oci.image.index.v1+json",
                    "application/vnd.oci.image.manifest.v1+json",
                    "application/vnd.docker.distribution.manifest.list.v2+json",
                    "application/vnd.docker.distribution.manifest.v2+json"))


def require(ok):
    if not ok:
        raise SystemExit("Private ECR admission failed")


def aws(*args, denied=False):
    result = subprocess.run(["aws", "--region", REGION, "--output", "json", *args],
                            timeout=60, capture_output=True, check=False)
    if denied:
        require(result.returncode != 0 and b"(AccessDeniedException)" in result.stderr)
        return None
    require(result.returncode == 0)
    return json.loads(result.stdout)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    # Never forward registry credentials or interpret redirects as authorization.
    def redirect_request(self, *args, **kwargs):
        return None


def get(host, repo, ref, auth=None):
    context = ssl.create_default_context()
    require(context.check_hostname and context.verify_mode == ssl.CERT_REQUIRED)
    client = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(),
                                         urllib.request.HTTPSHandler(context=context))
    request = urllib.request.Request(f"https://{host}/v2/elevarq/{repo}/manifests/{ref}",
                                     headers={"Accept": ACCEPT})
    if auth:
        request.add_unredirected_header("Authorization", "Basic " + auth)
    try:
        with client.open(request, timeout=30) as response:
            return response.status, response.read(5 * 1024 * 1024)
    except urllib.error.HTTPError as error:
        with error:
            return error.code, b""


def check_marker(host, account, repo, digest, auth, allowed):
    name = "elevarq/" + repo
    require(get(host, repo, digest)[0] in (401, 403))
    result = aws("ecr", "batch-get-image", "--registry-id", account, "--repository-name",
                 name, "--image-ids", "imageDigest=" + digest, denied=not allowed)
    status, data = get(host, repo, digest, auth)
    if not allowed:
        require(status == 403)
        return
    meta = aws("ecr", "describe-repositories", "--registry-id", account,
               "--repository-names", name)["repositories"]
    require(len(meta) == 1 and meta[0]["repositoryUri"] == host + "/" + name
            and meta[0]["registryId"] == account and meta[0]["imageTagMutability"] == "IMMUTABLE")
    require(not result["failures"] and len(result["images"]) == 1
            and result["images"][0]["imageId"]["imageDigest"] == digest)
    require(status == 200 and "sha256:" + hashlib.sha256(data).hexdigest() == digest)


def admit(host, account, product, mode):
    require(mode in ("read", "write", "denied"))
    role = "denied" if mode == "denied" else product.lower() + "-" + mode
    ident = aws("sts", "get-caller-identity")
    require(ident["Account"] == account and ident["Arn"].startswith(
        f"arn:aws:sts::{account}:assumed-role/elevarq-candidate-{role}/"))
    digest = os.environ["MARKER"]
    require(DIGEST.fullmatch(digest))
    entries = aws("ecr", "get-authorization-token")["authorizationData"]
    require(len(entries) == 1 and entries[0]["proxyEndpoint"] == "https://" + host)
    auth = entries[0]["authorizationToken"]
    raw = base64.b64decode(auth, validate=True).decode()
    require(raw.startswith("AWS:") and raw[4:] and raw.isprintable())
    allowed = PRODUCTS[product] if mode != "denied" else set()
    for repo in sorted(ALL):
        check_marker(host, account, repo, digest, auth, repo in allowed)
        print(repo, "read verified" if repo in allowed else "denial verified")
    if allowed:
        # Never expose the password as an action output or command argument.
        subprocess.run(["docker", "login", "--username", "AWS", "--password-stdin", host],
                       input=raw[4:].encode(), check=True, timeout=60, stdout=subprocess.DEVNULL)


def main(args):
    host = os.environ["CANDIDATE_REGISTRY"]
    require(re.fullmatch(r"[0-9]{12}\.dkr\.ecr\.us-east-1\.amazonaws\.com", host))
    org, product = os.environ["GITHUB_REPOSITORY"].split("/")
    require(org == "Elevarq" and product in PRODUCTS and args)
    if args[0] == "--admit":
        require(len(args) == 2)
        admit(host, host.split(".")[0], product, args[1])
        return
    for item in args:
        repo, sep, digest = item.partition("@")
        require(repo in PRODUCTS[product])
        if not sep:
            digest = os.environ["CANDIDATE_MARKER_DIGEST"]
        require(DIGEST.fullmatch(digest))
        require(get(host, repo, digest)[0] in (401, 403))
        raw = subprocess.check_output(["docker", "buildx", "imagetools", "inspect", "--raw",
                                       host + "/elevarq/" + repo + "@" + digest], timeout=90)
        require("sha256:" + hashlib.sha256(raw).hexdigest() == digest)


if __name__ == "__main__":
    main(sys.argv[1:])
