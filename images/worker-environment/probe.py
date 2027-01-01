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


def declared(role, source, command, seconds, finish):
    """Use an authorized Task check, never a longer model-chosen command."""
    from verifier import run_budget, tools

    wall = int(seconds)
    if wall <= 0 or int(finish) < 0:
        raise ValueError("invalid declared check clock")
    reserve = run_budget.finish_seconds(wall, int(finish), role)
    tools.begin_gate_commands(wall, reserve)
    if role == "executor":
        # The Task envelope offers the executor its first declared check.
        return tools.run_gate_command.invoke({})
    # Independent verification executes the declared list out of band.
    from verifier.__main__ import _run_commands_out_of_band

    _, code, output = _run_commands_out_of_band([command], str(source))[0]
    if code != 0:
        print(output)
        raise SystemExit(1)
    return output


def probe(role, command, checksum, *clock):
    if len(clock) not in (0, 2):
        raise ValueError("supply both wall and finish seconds or neither")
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
        if clock:
            result = declared(role, source, command, *clock)
        else:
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
