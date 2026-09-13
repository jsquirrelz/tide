"""Independent read-only PVC check; input describes expectations, not results."""
import json
import os
from pathlib import Path
import subprocess
import re


def imported_image_digest(listing, reference):
    rows = [line.split() for line in listing.splitlines() if line.strip()]
    if not rows or rows[0][:3] != ["REF", "TYPE", "DIGEST"]:
        raise AssertionError("unrecognized containerd image listing")
    matches = [row for row in rows[1:] if row[0] == reference]
    if len(matches) != 1 or len(matches[0]) < 3 or not re.fullmatch(r"sha256:[0-9a-f]{64}", matches[0][2]):
        raise AssertionError("missing or ambiguous imported runtime digest")
    return matches[0][2]


def artifact_task(tasks):
    matches = [task for task in tasks if task.get("spec", {}).get("declaredOutputPaths") == ["result.txt"]
               and task.get("spec", {}).get("verification", {}).get("phase") == "Locked"]
    if len(matches) != 1:
        raise AssertionError("expected exactly one artifact Task with the locked output contract")
    return matches[0]


def tasks_complete(tasks):
    for task in tasks:
        if task.get("status", {}).get("phase") == "Failed":
            reasons = [c.get("reason", "") for c in task["status"].get("conditions", [])
                       if c.get("type") == "Failed" and c.get("status") == "True"]
            raise AssertionError("dispatched Task failed: " + task["metadata"]["name"] + ": " + ",".join(reasons))
    return bool(tasks) and all(t.get("status", {}).get("phase") == "Succeeded" for t in tasks)


def one_authorized_forward(records):
    calls = [r for r in records if r["method"] == "tools/call"]
    if len(calls) != 1 or calls[0]["mode"] != "alpha":
        return False
    params = dict(calls[0]["params"])
    # The official SDK/gateway may serialize an empty protocol metadata map.
    # Permit only that empty form; preserve strict tool/argument comparison.
    if params.pop("_meta", {}) != {}:
        return False
    return params == {"name": "read", "arguments": {"key": "combined"}}


def verify(root, task_uid, expected):
    worktree = root / "worktrees" / task_uid
    actual = (worktree / "result.txt").read_text()
    if actual != expected:
        raise AssertionError("workspace output does not match upstream evidence")
    def git(*args):
        return subprocess.run(["git", "-C", str(worktree), *args], check=True, capture_output=True, text=True).stdout
    committed = git("show", "HEAD:result.txt")
    if committed != expected or git("status", "--porcelain"):
        raise AssertionError("output was not committed in the clean Task worktree")
    return {"taskUID": task_uid, "headSHA": git("rev-parse", "HEAD").strip(),
            "upstreamResultMatched": True, "cleanWorktree": True}


def structural_results(text):
    """Unpredictable public content is proven by structure and origin."""
    results = json.loads(text).get("results")
    if not isinstance(results, list) or not results:
        raise AssertionError("no documentation results in the committed artifact")
    for row in results:
        if not isinstance(row.get("title"), str) or not row["title"]:
            raise AssertionError("documentation result lacks a title")
        url = row.get("contentUrl")
        if not isinstance(url, str) or not url.startswith("https://learn.microsoft.com"):
            raise AssertionError("documentation result URL outside the approved origin")
    return results


# Bounds the receipt so a runaway artifact cannot blow up `kubectl logs`. The
# true size is reported separately, so a truncated read can never be mistaken
# for a small artifact.
_MAX_ARTIFACT_BYTES = 64 * 1024


def read_artifact(root, task_uid):
    """Return the committed artifact text for INDEPENDENT judging.

    The M3 gate requires independent receipts. The tempting shortcut is to
    express a held-out fixture's oracle as the Task's own
    verification.gateCommand — but then a wrong answer can never reach
    Succeeded, so falseSuccessRate is structurally 0 and the metric silently
    means nothing. This returns the text instead and lets the runner judge it
    out-of-band, exactly as `verify` proves a value without trusting the run
    that produced it.

    Same clean-worktree discipline as verify: an answer left uncommitted was
    never really produced by the run, and judging it would score work the
    system never stood behind.
    """
    worktree = root / "worktrees" / task_uid
    text = (worktree / "result.txt").read_text()

    def git(*args):
        return subprocess.run(["git", "-C", str(worktree), *args],
                              check=True, capture_output=True, text=True).stdout

    if git("show", "HEAD:result.txt") != text or git("status", "--porcelain"):
        raise AssertionError("output was not committed in the clean Task worktree")
    encoded = text.encode()
    return {"taskUID": task_uid, "headSHA": git("rev-parse", "HEAD").strip(),
            "content": encoded[:_MAX_ARTIFACT_BYTES].decode("utf-8", "ignore"),
            "truncated": len(encoded) > _MAX_ARTIFACT_BYTES,
            "bytes": len(encoded), "cleanWorktree": True}


def verify_structural(root, task_uid):
    worktree = root / "worktrees" / task_uid
    text = (worktree / "result.txt").read_text()
    results = structural_results(text)
    def git(*args):
        return subprocess.run(["git", "-C", str(worktree), *args], check=True, capture_output=True, text=True).stdout
    if git("show", "HEAD:result.txt") != text or git("status", "--porcelain"):
        raise AssertionError("output was not committed in the clean Task worktree")
    return {"taskUID": task_uid, "headSHA": git("rev-parse", "HEAD").strip(),
            "structuralResultCount": len(results), "bytes": len(text.encode()),
            "upstreamResultMatched": True, "cleanWorktree": True}


if __name__ == "__main__":
    if os.environ.get("EXPECTED_MODE") == "artifact":
        print(json.dumps(read_artifact(Path("/workspace"), os.environ["TASK_UID"])))
    elif os.environ.get("EXPECTED_MODE") == "structural":
        print(json.dumps(verify_structural(Path("/workspace"), os.environ["TASK_UID"])))
    else:
        print(json.dumps(verify(Path("/workspace"), os.environ["TASK_UID"], os.environ["EXPECTED_RESULT"])))
