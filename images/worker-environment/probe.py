"""Exercise one real command path without starting a Project or calling a model.

Run with python -I in the reviewed worker (the entrypoint may need /app on
sys.path). Supply a disposable tar fixture on stdin. No files cross roles.
"""
import hashlib
import os
from pathlib import Path
import shutil
import sys
import tarfile
import tempfile


def probe(role, command, checksum):
    if os.getuid() == 0 or role not in {"executor", "verifier"}:
        raise ValueError("choose an unprivileged executor or verifier")
    if not Path("/opt/tide/environment/bin").is_dir():
        raise ValueError("missing tool environment")
    sys.path.insert(0, "/app")
    from verifier import sandbox, tools
    sandbox.check()
    with tempfile.TemporaryDirectory(dir="/tmp") as scratch:
        root = Path(scratch)
        source = root / "fixture"
        source.mkdir()
        bundle = root / "fixture.tar"
        with bundle.open("wb") as output:
            shutil.copyfileobj(sys.stdin.buffer, output)
        with bundle.open("rb") as f:
            if hashlib.file_digest(f, "sha256").hexdigest() != checksum:
                raise ValueError("fixture digest differs")
        with tarfile.open(bundle) as archive:
            archive.extractall(source, filter="data")
        os.environ[tools.GATE_COMMAND_ENV] = command
        os.environ["TIDE_WORKTREE_DIR"] = str(source)
        # Model a bounded qualification dispatch. With no dispatch clock,
        # the gate tool would instead fall back to its short startup timeout.
        tools.begin_gate_commands(600)
        if role == "executor":
            result = tools.run_command.invoke({"command": command})
        else:
            result = tools.run_gate_command.invoke({})
        print(result)
        if not result.startswith("exit_code=0\n"):
            raise SystemExit(1)


if __name__ == "__main__":
    probe(*sys.argv[1:])
