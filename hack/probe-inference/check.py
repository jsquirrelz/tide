"""Read-only verification of the three fixture Jobs' persisted artifacts."""
import json
import subprocess
from pathlib import Path

root = Path("/workspace")
digests = set()
for role in ("planner", "executor", "verifier"):
    uid = "fixture-" + role
    out = json.loads((root / "envelopes" / uid / "out.json").read_text())
    assert out["exitCode"] == 0, (role, out)
    usage = out["usage"]
    assert usage["endpointName"] == "fixture" and usage["costUnknown"] is False
    assert usage["inputTokens"] == 16 and usage["outputTokens"] == 4
    digests.add(usage["endpointDigest"])
    if role == "planner":
        assert len(out["childCRDs"]) == 1
        assert out["planningArtifact"]
    elif role == "executor":
        sha = subprocess.check_output(["git", "-C", str(root / "repo.git"), "rev-parse", "tide/wt-" + uid], text=True).strip()
        assert out["git"]["headSHA"] == sha
        assert (root / "worktrees" / uid / "result.txt").read_text() == "fixture result"
    else:
        assert out["verdict"]["verdict"] == "APPROVED"
    print(json.dumps({"role": role, "verified": True, "endpointDigest": usage["endpointDigest"], "tokens": 20}))
assert len(digests) == 1
