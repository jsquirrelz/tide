"""Read-only independent worker evidence; never declares Task acceptance."""
import hashlib
import json
import subprocess
from pathlib import Path

root = Path("/workspace")
context = globals().get("CONTEXT") or json.loads((root / "stage-check-fixture.json").read_text())
negative = globals().get("NEGATIVE", False)
if negative and not globals().get("CONTEXT"):
    context["id"] = "tide-stage-check-" + "d" * 40
    context["integrationGate"] = "exit 7"
directory = root / "envelopes" / context["id"]
source = json.loads((directory / "in.json").read_text())
out = json.loads((directory / "out.json").read_text())
result = out["stageTaskCheck"]
assert out["exitCode"] == 0 and out["terminalReason"] == "completed"
assert out["verdict"]["verdict"] == ("REPAIRABLE" if negative else "APPROVED")
assert source["stageTaskCheck"] == context
assert all(result[key] == value for key, value in context.items())
assert result["jobUID"] and result["jobUID"] != context["executorJobUID"]
assert out["attemptID"] == context["id"] and out["taskUID"] == "fixture-stage-task"
checkpoint = result["checkedCommit"]
assert out["git"]["headSHA"] == checkpoint


def git(*args):
    return subprocess.run(["git", "-C", str(root / "repo.git"), *args], check=True, capture_output=True, text=True).stdout.strip()


assert git("show", "-s", "--format=%P", checkpoint) == context["baseCommit"] + " " + context["candidateCommit"]
assert git("show", "-s", "--format=%an <%ae>", checkpoint) == "Fixture <fixture@example.invalid>"
assert git("show", "-s", "--format=%cn <%ce>", checkpoint) == "Fixture <fixture@example.invalid>"
assert git("rev-parse", "refs/heads/project") == context["baseCommit"]
assert result["commands"] == [{"command": "test -f result.txt", "exitCode": 0}]
assert result["integrationGateResult"] == {"command": context["integrationGate"], "exitCode": 7 if negative else 0}
assert len(result["artifacts"]) == 1
artifact = result["artifacts"][0]
assert artifact["path"] == "result.txt"
data = subprocess.run(["git", "-C", str(root / "repo.git"), "show", checkpoint + ":result.txt"], check=True, capture_output=True).stdout
assert artifact["sha256"] == hashlib.sha256(data).hexdigest()
# One reply reads the change, one lists the requirements, one records what it observed and one decides.
assert out["usage"]["inputTokens"] == 32 and out["usage"]["outputTokens"] == 8
assert out["usage"]["costUnknown"] is False and out["usage"]["estimatedCostCents"] == 1
source.pop("signedToken", None)
print(json.dumps({"qualification": "independent worker only; synthetic executor; no Task acceptance", "input": source, "output": out}, sort_keys=True))
