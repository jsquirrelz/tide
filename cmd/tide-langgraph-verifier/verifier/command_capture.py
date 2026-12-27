"""Bound repository-command output before decoding or tracing it.

Callers must supply sandbox.wrap() argv. Killing the Bubblewrap supervisor
tears down its PID namespace, including descendants that create new sessions.
The process group also cleans ordinary children in portable runner tests.
"""
from __future__ import annotations

import os
import selectors
import signal
import subprocess
import threading
import time

OUTPUT_LIMIT_BYTES = 1024 * 1024  # combined stdout + stderr, per command
OUTPUT_LIMIT_EXIT_CODE = 125
STOP_POLL_SECONDS = 0.5

_running: set[int] = set()
_starting = False
_stopped: BaseException | None = None


def allow() -> None:
    global _stopped
    _stopped = None


def stop(why: BaseException) -> bool:
    """End every command that runs, and any that starts until [allow]: nothing
    changes the worktree any more. For a signal handler. True means that the
    signal hit the launch of a command: `why` must not be raised there, where it
    would leave a process that nobody knows. [run] raises it once it does."""
    global _stopped
    _stopped = why
    for group in list(_running):
        try:
            os.killpg(group, signal.SIGKILL)
        except (ProcessLookupError, PermissionError):
            pass
    return _starting


def run(argv: list[str], *, cwd: str, timeout: float, shell: bool = False) -> subprocess.CompletedProcess[str]:
    if shell:
        raise ValueError("command capture requires sandbox argv")
    deadline = time.monotonic() + timeout
    output = [bytearray(), bytearray()]
    total = 0
    overflow = False
    # Binary unbuffered pipes: never communicate() or readline() untrusted
    # output. Neither a long line nor invalid UTF-8 can evade the byte bound.
    global _starting
    _starting = threading.current_thread() is threading.main_thread()  # the one that gets signals
    try:
        process = subprocess.Popen(argv, cwd=cwd, stdin=subprocess.DEVNULL,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                   start_new_session=True, bufsize=0)
    except BaseException:
        _starting = False
        raise
    _running.add(process.pid)
    try:
        _starting = False
        if _stopped is not None:
            raise _stopped
        with selectors.DefaultSelector() as selector:
            for index, pipe in enumerate((process.stdout, process.stderr)):
                os.set_blocking(pipe.fileno(), False)
                selector.register(pipe, selectors.EVENT_READ, index)
            while selector.get_map() and not overflow:
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise subprocess.TimeoutExpired(argv, timeout)
                if _stopped is not None:
                    # A child that was just being made can outlive its group and
                    # hold the pipe open. The group is ended once more below.
                    raise _stopped
                for key, _ in selector.select(min(remaining, STOP_POLL_SECONDS)):
                    chunk = os.read(key.fd, min(65536, OUTPUT_LIMIT_BYTES - total + 1))
                    if not chunk:
                        selector.unregister(key.fileobj)
                        continue
                    keep = min(len(chunk), OUTPUT_LIMIT_BYTES - total)
                    output[key.data].extend(chunk[:keep])
                    total += keep
                    if keep < len(chunk):
                        overflow = True
                        break
            if not overflow:
                process.wait(timeout=max(0, deadline - time.monotonic()))
    finally:
        # Also clean children after a parent exits with its pipes closed.
        # Do not drain after termination: a rogue inherited FD must not
        # extend the deadline or cause an unbounded cleanup read.
        # macOS answers EPERM rather than ESRCH for a group whose members
        # have exited but are not yet torn down; the leader is ours either way.
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except (ProcessLookupError, PermissionError):
            pass
        if process.poll() is None:
            process.kill()
        process.wait()
        _running.discard(process.pid)
        process.stdout.close()
        process.stderr.close()
    stdout, stderr = (data.decode("utf-8", errors="replace") for data in output)
    if overflow:
        stderr += f"\noutput limit exceeded ({OUTPUT_LIMIT_BYTES} combined bytes); command terminated; output incomplete"
    return subprocess.CompletedProcess(argv, OUTPUT_LIMIT_EXIT_CODE if overflow else process.returncode, stdout, stderr)
