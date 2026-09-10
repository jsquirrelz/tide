import subprocess
from pathlib import Path


def git(*args):
    subprocess.run(["git", *args], check=True, capture_output=True)


root = Path("/workspace")
seed = root / "seed"
seed.mkdir()
git("init", "-b", "main", str(seed))
git("-C", str(seed), "config", "user.name", "Fixture")
git("-C", str(seed), "config", "user.email", "fixture@example.invalid")
(seed / "README.md").write_text("fixture repository\n")
git("-C", str(seed), "add", ".")
git("-C", str(seed), "commit", "-m", "fixture")
repo = root / "repo.git"
git("clone", "--bare", str(seed), str(repo))
for role in ("planner", "executor", "verifier"):
    uid = "fixture-" + role
    git("-C", str(repo), "worktree", "add", "-b", "tide/wt-" + uid, str(root / "worktrees" / uid), "main")
print("fixture workspace seeded")
