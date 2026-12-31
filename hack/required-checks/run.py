"""Run a reviewer-owned test against an exact Git tree and retain a passing receipt."""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import subprocess
import tempfile
import time
import uuid


def sha(data):
    return hashlib.sha256(data).hexdigest()


def unique(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("duplicate field")
    return obj


def command(*args, data=None):
    return subprocess.run(args, input=data, check=True, stdout=subprocess.PIPE, timeout=120).stdout


def checkout(subject, root):
    # Read blobs directly so .gitattributes, checkout filters and local files
    # cannot change the subject. No .git directory travels into the container.
    for item in command("git", "ls-tree", "-rz", "--full-tree", subject).split(b"\0")[:-1]:
        meta, name = item.split(b"\t", 1)
        mode, kind, blob = meta.decode().split()
        path = PurePosixPath(name.decode())
        if (mode not in ("100644", "100755") or kind != "blob" or path.is_absolute()
                or any(p.lower() in (".git", "..") for p in path.parts)):
            raise ValueError("unsupported file or path in checked tree")
        dest = root / path
        dest.parent.mkdir(parents=True, exist_ok=True)
        with dest.open("xb") as output:
            output.write(command("git", "cat-file", "blob", blob))
        dest.chmod(0o555 if mode == "100755" else 0o444)


def run(root, spec):
    runner = "sha256:" + spec["runner"]
    actual = json.loads(command("docker", "image", "inspect", runner))[0]
    platform = actual["Os"] + "/" + actual["Architecture"]
    native = command("docker", "info", "--format", "{{.OSType}}/{{.Architecture}}").decode().strip()
    native = native.replace("/x86_64", "/amd64").replace("/aarch64", "/arm64")
    if actual["Id"] != runner or platform != spec["platform"] or platform != native:
        raise ValueError("runner or platform mismatch")
    name = "tide-required-" + uuid.uuid4().hex
    invocation = [
        "docker", "run", "--rm", "--pull=never", "--name", name,
        "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
        "--user=65532:65532", "--pids-limit=256", "--memory=1g", "--cpus=1",
        "--tmpfs=/tmp:rw,nosuid,nodev,size=512m", "--workdir=/tmp",
        "--mount", f"type=bind,source={root},target=/review,readonly",
        "--entrypoint=python3", runner, "-I", "-B", "/review/test.py", "/review/tree",
    ]
    start = time.monotonic()
    try:
        with tempfile.TemporaryFile() as output:
            subprocess.run(invocation, timeout=spec["timeoutSeconds"], stdout=output,
                           stderr=subprocess.DEVNULL, check=True)
            output.seek(0)
            data = output.read(16385)
    except (subprocess.TimeoutExpired, KeyboardInterrupt):
        subprocess.run(["docker", "container", "stop", "--time", "1", name], timeout=15, check=False)
        raise
    seconds = time.monotonic() - start
    if not data or len(data) > 16384 or seconds > spec["timeoutSeconds"]:
        raise ValueError("missing, oversized or late report")
    results = checked_report(data, spec["cases"])
    return {"runner": spec["runner"], "platform": platform, "results": results,
            "seconds": seconds, "outputSHA256": sha(data), "status": "passed"}


def checked_report(data, cases):
    results = json.loads(data, object_pairs_hook=unique)
    if not 1 <= len(cases) <= 64 or len(set(cases)) != len(cases) or results != dict.fromkeys(cases, "passed"):
        raise ValueError("incomplete, skipped or failing required tests")
    return results


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("contract", type=Path)
    parser.add_argument("test", type=Path)
    parser.add_argument("--digest", required=True)
    parser.add_argument("--subject", required=True)
    parser.add_argument("--retain", action="store_true", help="create a protected receipt in the current repository")
    args = parser.parse_args()
    raw, test = args.contract.read_bytes(), args.test.read_bytes()
    if len(raw) > 16384 or sha(raw) != args.digest or not re.fullmatch("[a-f0-9]{40}", args.subject):
        raise ValueError("wrong approved contract or subject")
    spec = json.loads(raw, object_pairs_hook=unique)
    if (spec["testSHA256"] != sha(test) or not re.fullmatch("[a-f0-9]{64}", spec["runner"])
            or type(spec["timeoutSeconds"]) is not int or not 1 <= spec["timeoutSeconds"] <= 1800):
        raise ValueError("unapproved test, image or resource limit")
    if command("git", "cat-file", "-t", args.subject) != b"commit\n":
        raise ValueError("subject must be a commit")
    with tempfile.TemporaryDirectory() as scratch:
        root = Path(scratch)
        root.chmod(0o755)
        (root / "test.py").write_bytes(test)
        (root / "test.py").chmod(0o444)
        (root / "tree").mkdir()
        checkout(args.subject, root / "tree")
        receipt = dict(run(root, spec), contract=args.digest, subject=args.subject, testSHA256=sha(test))
    payload = json.dumps(receipt, sort_keys=True).encode()
    if args.retain:
        ref = f"refs/tide/required-checks/{args.digest}/{args.subject}"
        blob = command("git", "hash-object", "-w", "--stdin", data=payload).decode().strip()
        command("git", "update-ref", "--no-deref", ref, blob, "0" * 40)
    print(payload.decode())


if __name__ == "__main__":
    os.environ["GIT_NO_REPLACE_OBJECTS"] = "1"
    main()
