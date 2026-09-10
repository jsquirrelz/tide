"""Run inside the built image, never on a host workspace. Zero model calls.

See docs/command-isolation.md for the isolated Docker invocation.
"""
import os
from pathlib import Path
import subprocess
import time

from verifier import command_capture, commit, sandbox, tools


def git(*args):
    return subprocess.run(["git", *args], capture_output=True, text=True, check=True).stdout.strip()


root = Path("/workspace")
assert root.is_dir() and not any(root.iterdir()), "probe requires an empty disposable /workspace"
repo = root / "repo.git"
seed = root / "seed"
seed.mkdir()
git("init", "-b", "main", str(seed))
git("-C", str(seed), "config", "user.name", "Test")
git("-C", str(seed), "config", "user.email", "test@example.invalid")
(seed / "README.md").write_text("baseline\n")
git("-C", str(seed), "add", ".")
git("-C", str(seed), "commit", "-m", "baseline")
git("clone", "--bare", str(seed), str(repo))
worktree = root / "worktrees" / "task"
worktree.parent.mkdir()
os.environ["TIDE_WORKSPACE_ROOT"] = str(root)
os.environ["TIDE_WORKTREE_DIR"] = str(worktree)
commit.ensure_worktree("task", "main", str(worktree))
sibling = root / "envelopes" / "sibling"
sibling.mkdir(parents=True)
receipt = sibling / "out.json"
receipt.write_text("trusted")
(worktree / "escape").symlink_to(receipt)
sandbox.check()

def command(text, expected=0):
    result = command_capture.run(sandbox.wrap(["/bin/sh", "-c", text], str(worktree)), cwd=str(worktree), timeout=30)
    assert (result.returncode == 0) == (expected == 0), (text, result.returncode, result.stderr)
    return result

command("printf authored > result.txt")
for attack in (
    "echo forged > /workspace/envelopes/sibling/out.json",
    "echo forged > escape",
    "truncate -s 0 /workspace/envelopes/sibling/out.json",
    "chmod 777 /workspace/envelopes/sibling/out.json",
    "rm /workspace/envelopes/sibling/out.json",
    "echo forged > .git",
    "rm .git",
    "echo forged > /workspace/repo.git/config",
    "echo forged > /app/verifier/commit.py",
    "git config core.hooksPath /tmp/evil",
    "git add result.txt",
    "test -e /proc/1/root",
):
    command(attack, expected=1)
assert receipt.read_text() == "trusted"
assert "baseline" in command("git log -1 --format=%s").stdout
assert "result.txt" in command("git status --porcelain").stdout

# Background children must disappear when their command sandbox exits.
command("(sleep 2; echo late > late.txt) >/dev/null 2>&1 &")
time.sleep(3)
assert not (worktree / "late.txt").exists(), "background process survived sandbox teardown"
try:
    command_capture.run(sandbox.wrap(["/bin/sh", "-c", "(sleep 2; echo late > late.txt) & sleep 20"], str(worktree)), cwd=str(worktree), timeout=0.5)
except subprocess.TimeoutExpired:
    pass
else:
    raise AssertionError("timeout probe did not time out")
time.sleep(3)
assert not (worktree / "late.txt").exists(), "background process survived timeout"

# Overflow must terminate even detached descendants inside the PID namespace.
result = tools.run_command.invoke({"command": "(sleep 2; echo late > overflow-late.txt) >/dev/null 2>&1 & head -c 2097152 /dev/zero"})
assert "exit_code=125" in result and "output limit exceeded" in result
code, output = tools.run_command_in_staged_copy("head -c 2097152 /dev/zero", str(worktree), 10)
assert code == 125 and "output limit exceeded" in output
time.sleep(3)
assert not (worktree / "overflow-late.txt").exists(), "background process survived overflow"

# Trusted finalization still updates the shared task branch after the sandbox.
sha, empty = commit.commit_worktree(str(worktree), "task")
assert not empty and sha == git("-C", str(repo), "rev-parse", "tide/wt-task")

# The real gate path builds in a writable staged copy, with no proc exposure.
(worktree / "go.mod").write_text("module example.invalid/probe\n\ngo 1.26.0\n")
(worktree / "probe_test.go").write_text('package probe\nimport "testing"\nfunc TestSum(t *testing.T) { if 6+7 != 13 { t.Fatal("sum") } }\n')
code, output = tools.run_command_in_staged_copy("go test ./...", str(worktree), 90)
assert code == 0, output
assert not (worktree / "go.sum").exists()
print("PASS: write isolation, Git protection, process cleanup, bounded output, trusted commit and staged Go gate")
