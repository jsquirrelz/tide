"""Reconstruct one approved file offline, before submitting a recovery candidate."""

import argparse
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import tempfile


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def restore(path, base, patch, spec):
    """Apply a pinned unified diff exactly at the reviewed offsets. No fuzz or renames."""
    if (not path or PurePosixPath(path).is_absolute() or ".." in PurePosixPath(path).parts
            or str(PurePosixPath(path)) != path or path != spec["path"]
            or sha(base) != spec["baseSHA256"] or sha(patch) != spec["patchSHA256"]):
        raise ValueError("unapproved path, original file or patch")
    lines = patch.splitlines(keepends=True)
    if lines[:2] != [f"--- a/{path}\n".encode(), f"+++ b/{path}\n".encode()]:
        raise ValueError("only a single approved file is allowed")
    original, result = base.splitlines(keepends=True), []
    cursor, i, hunks = 0, 2, 0
    while i < len(lines):
        match = re.fullmatch(rb"@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@[^\n]*\n", lines[i])
        if not match:
            raise ValueError("invalid hunk")
        start, removed, target, added = map(int, match.groups(default=b"1"))
        start -= int(removed > 0)
        target -= int(added > 0)
        if not cursor <= start <= len(original) or len(result) + start - cursor != target:
            raise ValueError("unexpected offset")
        result.extend(original[cursor:start])
        cursor, i, hunks = start, i + 1, hunks + 1
        while i < len(lines) and lines[i][:1] in (b" ", b"+", b"-"):
            kind, line = lines[i][:1], lines[i][1:]
            if kind != b"+":
                if cursor >= len(original) or original[cursor] != line:
                    raise ValueError("unexpected original contents")
                cursor += 1
            if kind != b"-":
                result.append(line)
            i += 1
        if cursor != start + removed or len(result) != target + added:
            raise ValueError("incorrect hunk counts")
    output = b"".join(result + original[cursor:])
    if not hunks or hunks != spec["hunks"] or sha(output) != spec["restoredSHA256"]:
        raise ValueError("restoration differs from approved content")
    return output


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for flag in ("contract", "base", "patch", "output"):
        parser.add_argument("--" + flag, type=Path, required=True)
    parser.add_argument("--digest", required=True)
    parser.add_argument("--owned-path", required=True)
    args = parser.parse_args()
    raw = args.contract.read_bytes()
    if sha(raw) != args.digest:
        raise ValueError("wrong recovery contract")
    spec = json.loads(raw)
    with tempfile.TemporaryDirectory() as tmp:
        result = Path(tmp) / "restored"
        result.write_bytes(restore(args.owned_path, args.base.read_bytes(), args.patch.read_bytes(), spec))
        with args.output.open("xb") as candidate:
            candidate.write(result.read_bytes())
    print(json.dumps({"path": args.owned_path, "hunks": spec["hunks"], "restoredSHA256": sha(args.output.read_bytes())}))


if __name__ == "__main__":
    main()
