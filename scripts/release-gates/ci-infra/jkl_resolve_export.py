#!/usr/bin/env python3
"""jkl_resolve_export.py — the PRODUCTION G4-JKL acceptance-harness function for
locating a target's scheduled export by its authoritative in-artifact identity
(#929/#930). provision-jkl.sh calls this exact script; the behavioural
regression (jkl-export-match-test.sh) calls this exact script — never a
reimplemented equivalent.

The product names scheduled exports `<instance>-t<targetID>-<timestamp>.zip`
(internal/export/scheduled.go) — by numeric target ID, NEVER the target name —
so a filename pattern of the target name is always wrong. Each export's
metadata.json carries the authoritative `target_name`, `engine`, and
`target_identity` (host/port/dbname/username, export.go R094). This resolver
matches on that content.

Duplicate semantics (precise):
  * LEGITIMATE historical duplicates — several exports with the SAME target_name
    AND the SAME target_identity, differing only by snapshot timestamp (the
    product keeps latest-per-target but a prior phase's file may linger). The
    resolver returns the NEWEST (by metadata collected_at, else filename order),
    so a stale export never masquerades as the fresh one.
  * AMBIGUOUS / INVALID — several exports with the same target_name but
    DIFFERENT target_identity (the name maps to more than one source cluster).
    Cannot be disambiguated → rejected (exit 3).

Usage:
  jkl_resolve_export.py <exportdir> <target_name> [--expect-engine ENGINE]

Exit codes (stdout = resolved zip path on success; stderr = reason otherwise):
  0  resolved exactly one target identity; prints the newest matching zip
  2  no export whose metadata target_name == <target_name>
  3  ambiguous: matches span >1 distinct target_identity
  4  engine mismatch (only with --expect-engine)
  5  usage error
"""
import json
import os
import sys
import zipfile


def _read_metadata(zpath):
    """Return metadata.json dict for a zip, or None if absent/malformed/not-a-zip."""
    try:
        with zipfile.ZipFile(zpath) as zf:
            if "metadata.json" not in zf.namelist():
                return None
            with zf.open("metadata.json") as fh:
                return json.loads(fh.read().decode("utf-8"))
    except (zipfile.BadZipFile, KeyError, ValueError, OSError):
        return None


def _identity_key(meta):
    """Stable key for a target's source identity. Prefer the R094 target_identity
    object; fall back to the connection fields; else the bare name."""
    ident = meta.get("target_identity")
    if isinstance(ident, dict) and ident:
        return json.dumps(ident, sort_keys=True)
    parts = [str(meta.get(k, "")) for k in ("host", "port", "dbname", "user", "username")]
    if any(parts):
        return "|".join(parts)
    return "name:" + str(meta.get("target_name", ""))


def resolve(exportdir, target_name, expect_engine=None):
    matches = []  # (sortkey, zpath, meta)
    for name in sorted(os.listdir(exportdir)):
        if not name.endswith(".zip"):
            continue
        zpath = os.path.join(exportdir, name)
        meta = _read_metadata(zpath)
        if meta is None:  # missing/malformed metadata.json → cannot identify → skip
            continue
        if meta.get("target_name") != target_name:
            continue
        # Newest-wins: prefer collected_at, else the (timestamped) filename.
        sortkey = (str(meta.get("collected_at", "")), name)
        matches.append((sortkey, zpath, meta))

    if not matches:
        sys.stderr.write(
            "jkl-resolve: no export whose metadata target_name=%r in %s\n"
            % (target_name, exportdir)
        )
        return 2, None

    identities = {_identity_key(m) for (_, _, m) in matches}
    if len(identities) > 1:
        sys.stderr.write(
            "jkl-resolve: AMBIGUOUS — target_name=%r maps to %d distinct "
            "target_identity values across %d exports; refusing (not a legitimate "
            "historical duplicate). identities=%s\n"
            % (target_name, len(identities), len(matches), sorted(identities))
        )
        return 3, None

    matches.sort(key=lambda t: t[0])
    _, zpath, meta = matches[-1]  # newest of the same-identity historical set

    if expect_engine is not None:
        eng = str(meta.get("engine", ""))
        if eng.lower() != expect_engine.lower():
            sys.stderr.write(
                "jkl-resolve: engine mismatch for target_name=%r: export engine=%r, "
                "expected %r\n" % (target_name, eng, expect_engine)
            )
            return 4, None

    return 0, zpath


def main(argv):
    pos = []
    expect = None
    i = 1
    while i < len(argv):
        a = argv[i]
        if a == "--expect-engine":
            if i + 1 >= len(argv):
                sys.stderr.write("jkl-resolve: --expect-engine requires a value\n")
                return 5
            expect = argv[i + 1]
            i += 2
            continue
        pos.append(a)
        i += 1
    if len(pos) != 2:
        sys.stderr.write(__doc__)
        return 5
    exportdir, target_name = pos[0], pos[1]
    if not os.path.isdir(exportdir):
        sys.stderr.write("jkl-resolve: export dir not found: %s\n" % exportdir)
        return 2
    code, zpath = resolve(exportdir, target_name, expect)
    if code == 0:
        sys.stdout.write(zpath + "\n")
    return code


if __name__ == "__main__":
    sys.exit(main(sys.argv))
