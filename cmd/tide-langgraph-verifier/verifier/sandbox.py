"""Kernel-enforced command isolation; never fall back to an unrestricted shell.

The trusted runtime retains Git/envelope access. Repository code and model
commands run with a read-only root, one writable worktree, private temporary
directories and a private PID namespace. Network access remains pod policy.
"""
from __future__ import annotations

import os
import subprocess

BWRAP = "/usr/bin/bwrap"
ENVIRONMENT_BIN = "/opt/tide/environment/bin"


def wrap(argv: list[str], cwd: str, *, writable: bool = True) -> list[str]:
    root = os.path.realpath(cwd)
    if not os.path.isdir(root) or root in ("/", "/workspace", "/tmp", "/scratch"):
        raise OSError("sandbox requires a dedicated command directory")
    args = [
        BWRAP, "--unshare-user", "--unshare-pid", "--unshare-ipc",
        "--unshare-uts", "--cap-drop", "ALL",
        "--die-with-parent", "--new-session", "--ro-bind", "/", "/",
        "--tmpfs", "/proc", "--dev", "/dev",
        "--tmpfs", "/tmp", "--tmpfs", "/run",
    ]
    # Container runtimes mask proc entries; mounting a fresh proc beneath
    # those masks is often forbidden. Hide proc entirely, never expose the
    # runtime's parent process namespace through its existing proc mount.
    if os.path.isdir("/scratch"):
        args += ["--tmpfs", "/scratch"]
    args += ["--bind" if writable else "--ro-bind", root, root]
    git_entry = os.path.join(root, ".git")
    if os.path.lexists(git_entry):
        if os.path.islink(git_entry):
            raise OSError("sandbox refuses a symlinked Git metadata entry")
        args += ["--ro-bind", git_entry, git_entry]
    # Do not pass runtime tokens or Python injection variables into commands.
    args += ["--clearenv"]
    # Only a fixed directory in the operator-approved image may extend PATH.
    # Never import a project checkout path or the manager's environment.
    path = "/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"
    if os.path.isdir(ENVIRONMENT_BIN):
        path = ENVIRONMENT_BIN + ":" + path
    environment = {
        "PATH": path,
        "HOME": "/tmp", "TMPDIR": "/tmp", "LANG": "C.UTF-8",
        "GOTOOLCHAIN": "local", "GOROOT": "/usr/local/go", "GOTELEMETRY": "off",
        "CGO_ENABLED": "0", "GIT_OPTIONAL_LOCKS": "0",
        # Bytecode beside the source is an undeclared change to the worktree.
        "PYTHONDONTWRITEBYTECODE": "1",
    }
    for name in ("HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy", "SSL_CERT_FILE"):
        if name in os.environ:
            environment[name] = os.environ[name]
    for name, value in environment.items():
        args += ["--setenv", name, value]
    return args + ["--chdir", root, "--", *argv]


def check() -> None:
    """Check required kernel/runtime support before spending on a model."""
    import tempfile

    with tempfile.TemporaryDirectory(prefix="tide-sandbox-check-") as directory:
        try:
            result = subprocess.run(
                wrap(["/bin/true"], directory), capture_output=True,
                timeout=10, check=False,
            )
        except (OSError, subprocess.TimeoutExpired) as exc:
            raise OSError("command sandbox unavailable; Bubblewrap and unprivileged user/PID namespaces are required") from exc
        if result.returncode:
            raise OSError("command sandbox unavailable; runtime policy must permit unprivileged user/PID namespaces")
