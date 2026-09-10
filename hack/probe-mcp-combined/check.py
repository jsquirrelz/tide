"""Independent read-only PVC check; input describes expectations, not results."""
import json
import os
from pathlib import Path
import subprocess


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


if __name__ == "__main__":
    print(json.dumps(verify(Path("/workspace"), os.environ["TASK_UID"], os.environ["EXPECTED_RESULT"])))
