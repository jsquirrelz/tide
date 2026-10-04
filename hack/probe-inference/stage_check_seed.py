"""Synthetic executor parents for independent worker qualification only."""
import json
import subprocess
from pathlib import Path


def git(*args):
    return subprocess.run(["git", *args], check=True, capture_output=True, text=True).stdout.strip()


root = Path("/workspace")
seed = root / "seed"
git("init", "-b", "main", str(seed))
git("-C", str(seed), "config", "user.name", "Fixture")
git("-C", str(seed), "config", "user.email", "fixture@example.invalid")
(seed / "README.md").write_text("fixture repository\n")
git("-C", str(seed), "add", ".")
git("-C", str(seed), "commit", "-m", "common fixture base")
git("-C", str(seed), "branch", "candidate")
(seed / "prior.txt").write_text("previously accepted output\n")
git("-C", str(seed), "add", ".")
git("-C", str(seed), "commit", "-m", "integration base")
base = git("-C", str(seed), "rev-parse", "HEAD")
git("-C", str(seed), "checkout", "candidate")
(seed / "result.txt").write_text("candidate result\n")
git("-C", str(seed), "add", ".")
git("-C", str(seed), "commit", "-m", "synthetic executor candidate")
candidate = git("-C", str(seed), "rev-parse", "HEAD")
repo = root / "repo.git"
git("clone", "--bare", str(seed), str(repo))
git("-C", str(repo), "update-ref", "refs/heads/project", base)
context = {
    "version": 1, "id": "tide-stage-check-" + "a" * 40,
    "executorID": "tide-stage-task-" + "b" * 40,
    "executorJobUID": "synthetic-executor-job", "inputDigest": "c" * 64,
    "baseCommit": base, "candidateCommit": candidate,
    "integrationGate": "test -f prior.txt",
}
(root / "stage-check-fixture.json").write_text(json.dumps(context))
print(json.dumps(context), flush=True)
