"""Inventory a reviewed Stage and collect only tests trusted by this reviewer."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

import run


def contracts(plan):
    seen = set()
    for criterion in plan["acceptance"]:
        for pin in criterion.get("checkRefs", []):
            path = pin["path"]
            if not path.startswith(".tide/required/"):
                continue
            if (path in seen or not re.fullmatch(r"\.tide/required/[a-z0-9][a-z0-9_-]{0,63}\.json", path)
                    or not re.fullmatch("[a-f0-9]{40}", pin["commit"])):
                raise ValueError("ambiguous check path or revision")
            seen.add(path)
            obj = pin["commit"] + ":" + path
            if int(run.command("git", "cat-file", "-s", obj)) > 16384:
                raise ValueError("oversized check")
            raw = run.command("git", "cat-file", "blob", obj)
            spec = json.loads(raw, object_pairs_hook=run.unique)
            if (run.sha(raw) != pin["sha256"] or path != ".tide/required/" + spec["id"] + ".json"
                    or spec["criterion"] != criterion["id"]):
                raise ValueError("contract differs from reviewed pin")
            yield pin["sha256"], spec, raw


def retained(digest, spec, subject):
    ref = f"refs/tide/required-checks/{digest}/{subject}"
    result = subprocess.run(["git", "show-ref", "--verify", "--quiet", ref], timeout=30)
    if result.returncode == 1:
        return False
    result.check_returncode()
    if (subprocess.run(["git", "symbolic-ref", "-q", ref], stdout=subprocess.DEVNULL,
                       timeout=30).returncode != 1 or int(run.command("git", "cat-file", "-s", ref)) > 16384):
        raise ValueError("invalid receipt ref")
    data = json.loads(run.command("git", "cat-file", "blob", ref), object_pairs_hook=run.unique)
    expected = dict(contract=digest, subject=subject, status="passed", runner=spec["runner"],
                    testSHA256=spec["testSHA256"], platform=spec["platform"],
                    results=dict.fromkeys(spec["cases"], "passed"))
    seconds = data.pop("seconds")
    output = data.pop("outputSHA256")
    if (data != expected or type(seconds) not in (int, float) or not 0 < seconds <= spec["timeoutSeconds"]
            or not re.fullmatch("[a-f0-9]{64}", output)):
        raise ValueError("existing receipt differs from approved check")
    return True


def request_review(output, subject):
    if not re.fullmatch("[a-f0-9]{64}", output):
        raise ValueError("exact original output digest required")
    ref = "refs/tide/reconsider/" + output
    try:
        run.command("git", "update-ref", "--no-deref", ref, subject, "0"*40)
    except subprocess.CalledProcessError:
        if (subprocess.run(["git", "symbolic-ref", "-q", ref], stdout=subprocess.DEVNULL,
                           timeout=30).returncode != 1
                or run.command("git", "show-ref", "--verify", "--hash", ref).decode().strip() != subject):
            raise


def collect(plan, owner, subject, trusted, reconsider=None):
    if subject and not re.fullmatch("[a-f0-9]{40}", subject):
        raise ValueError("exact subject required")
    if reconsider is not None and (not subject or not owner.startswith("task/")):
        raise ValueError("reconsideration requires an exact Task and checkpoint")
    selected = []
    pending = []
    for digest, spec, raw in contracts(plan):
        if owner != "stage" and spec["owner"] != owner:
            continue
        print(spec["owner"], spec["criterion"], spec["id"], digest, spec["platform"], flush=True)
        if not subject:
            continue
        # The independent reviewer approves a complete contract, including its
        # runner, by provisioning a file named after that contract's digest.
        test = trusted / (digest + ".py")
        if run.sha(test.read_bytes()) != spec["testSHA256"]:
            raise ValueError("test differs from reviewer allowlist")
        selected.append((digest, spec))
        if not retained(digest, spec, subject):
            pending.append((raw, test, digest))
    for raw, test, digest in pending:
        with tempfile.TemporaryDirectory() as scratch:
            pin = Path(scratch) / "contract.json"
            pin.write_bytes(raw)
            subprocess.run([sys.executable, str(Path(__file__).with_name("run.py")), str(pin), str(test),
                            "--subject", subject, "--digest", digest, "--retain"], check=True)
    if reconsider is not None:
        if not 1 <= len(selected) <= 16 or not all(retained(d, c, subject) for d, c in selected):
            raise ValueError("a complete set of protected Task passes is required")
        request_review(reconsider, subject)


if __name__ == "__main__":
    os.environ["GIT_NO_REPLACE_OBJECTS"] = "1"
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", type=Path, help="reviewed Stage JSON")
    parser.add_argument("--plan-digest", required=True)
    parser.add_argument("--owner", default="stage", help="task/CHILD or stage for all")
    parser.add_argument("--subject", help="exact integrated commit, omit to list")
    parser.add_argument("--trusted", type=Path, help="reviewer-owned directory outside the subject")
    parser.add_argument("--reconsider", help="first BLOCKED verifier output SHA256, authorizes one paid recheck")
    args = parser.parse_args()
    plan = json.loads(args.stage.read_bytes(), object_pairs_hook=run.unique)["spec"]["plan"]
    if (plan["digest"] != args.plan_digest or not re.fullmatch("[a-f0-9]{64}", args.plan_digest)
            or bool(args.subject) != bool(args.trusted)):
        parser.error("provide the reviewed plan digest and both or neither of --subject and --trusted")
    collect(plan, args.owner, args.subject, args.trusted, args.reconsider)
