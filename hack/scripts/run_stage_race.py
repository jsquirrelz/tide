"""Run both Stage race suites serially and retain each Go event stream.

The Stage group runs in the shipping Go builder image on linux/amd64. The
macOS race runtime intermittently crashes forked git children before exec,
which fails tests without any race or assertion. Set STAGE_RACE_HOST=1 to run
it on the host instead. The controller group needs host envtest binaries.
"""

import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import tempfile
import time

# Must match the builder stage of the repository Dockerfile.
STAGE_IMAGE = "golang:1.26@sha256:11fd8f7f63db3b6fb198797042ba4c40a4a34dc83325d3328ca3bc4bb7726786"
STAGE_ENV = {"GOMAXPROCS": "4", "GOFLAGS": "-p=2"}


def summarize(log, stderr, code):
    passed = failed = 0
    skipped = []
    diagnostics = {}
    first_error = build_error = ""
    complete = False
    timed_out = False
    for number, line in enumerate(log.read_text(errors="replace").splitlines(), 1):
        try:
            event = json.loads(line)
        except json.JSONDecodeError:  # A watchdog can interrupt a write.
            first_error = first_error or f"incomplete or invalid Go test event on line {number}"
            continue
        action = event["Action"]
        name = event.get("Test", "")
        text = event.get("Output", "").strip()
        if action == "pass" and "/" not in name:
            if name:
                passed += 1
            else:
                complete = True
        elif action == "skip" and name:
            skipped.append(name)
        elif text.startswith(("panic:", "fatal error:", "WARNING: DATA RACE")):
            timed_out |= text.startswith("panic: test timed out")
            first_error = first_error or f"{name} {text}".strip()
        elif action == "build-output" and not text.startswith("# "):
            build_error = build_error or text
        elif action == "output" and name and re.match(r"\S+\.go:\d+: ", text):
            # Parallel tests interleave output. Only report diagnostics for a failed test.
            # Stack frames (file.go:line +offset) can precede the assertion.
            diagnostics.setdefault(name, text)
        elif action == "fail" and name:
            if "/" not in name:
                failed += 1
            first_error = first_error or f"{name} {diagnostics.get(name, '')}".strip()

    if code == 124:
        status = "TIMEOUT (1500s watchdog)"
    elif timed_out:
        status = "TIMEOUT (Go test)"
    elif code or first_error:
        status = "FAIL"
        first_error = first_error or build_error or stderr.read_text(errors="replace").strip().split("\n")[0]
    elif not passed:
        status = "ALL SKIPPED" if skipped else "NO TESTS"
    elif not complete:
        status = "INCOMPLETE"
    else:
        status = "PASS"
    details = (f"{status} exit={code} top-level passes={passed} failures={failed} "
               f"skipped tests/subtests={len(skipped)}")
    if first_error:
        details += f"\n  first error: {first_error[:500]}"
    if skipped:
        details += "\n  skipped: " + ", ".join(skipped)
    return status == "PASS", details


def stage_command(timeout, flags, root, modcache, name, host=False):
    suite = ["go", "test", *flags, "./internal/stage/..."]
    if host:
        return [timeout, "1500s", *suite]
    env = {**STAGE_ENV, "GOFLAGS": STAGE_ENV["GOFLAGS"] + " -mod=readonly",
           "GOMODCACHE": "/mod", "GOPROXY": "off", "GOTOOLCHAIN": "local"}
    command = ["docker", "run", "--rm", "--name", name, "--platform", "linux/amd64",
               "--network", "none", "--cpus", "6", "--memory", "4g",
               "-v", f"{root}:/src:ro", "-v", f"{modcache}:/mod:ro", "-w", "/src"]
    for key, value in env.items():
        command += ["-e", f"{key}={value}"]
    return [*command, STAGE_IMAGE, "timeout", "1500s", *suite]


def main():
    timeout = shutil.which("timeout") or shutil.which("gtimeout")
    if not timeout:
        raise SystemExit("Install GNU timeout or gtimeout to run the Stage race tests.")
    root = Path(".acceptance-runs")
    root.mkdir(exist_ok=True)
    directory = Path(tempfile.mkdtemp(prefix="stage-race-", dir=root))
    print(f"Logs: {directory}", flush=True)

    def report(message):
        print(message, flush=True)
        with (directory / "summary.txt").open("a") as summary:
            print(message, file=summary)

    host = os.environ.get("STAGE_RACE_HOST") == "1"
    if not host and not shutil.which("docker"):
        raise SystemExit("Install Docker to run the Stage group on linux/amd64, or set STAGE_RACE_HOST=1.")
    flags = ["-race", "-count=1", "-v", "-json", "-timeout=20m"]
    modcache = "" if host else subprocess.check_output(["go", "env", "GOMODCACHE"], text=True).strip()
    container = f"tide-{directory.name}"
    stage = stage_command(timeout, flags, Path.cwd(), modcache, container, host=host)
    groups = [
        ("stage", {} if host else None, stage),
        ("controller", {"GOGC": "250"},
         [timeout, "1500s", "go", "test", "-parallel=3", *flags, "./internal/controller/...",
          "-run", "^Test(Stage|Native)"]),
    ]
    success = True
    for name, extra, command in groups:
        env = {} if extra is None else {**STAGE_ENV, **extra}
        log = directory / f"{name}.jsonl"
        stderr = directory / f"{name}.stderr"
        settings = " ".join(f"{k}={v}" for k, v in env.items())
        report(f"{name}: {settings} {shlex.join(command)}")
        start = time.monotonic()
        try:
            with log.open("w") as out, stderr.open("w") as err:
                result = subprocess.run(command, env={**os.environ, **env}, stdout=out, stderr=err)
        finally:
            if extra is None:
                subprocess.run(["docker", "rm", "-f", container], capture_output=True)
        ok, details = summarize(log, stderr, result.returncode)
        report(f"{name}: {details}\n  elapsed: {time.monotonic() - start:.1f}s")
        success &= ok
    return 0 if success else 1


if __name__ == "__main__":
    raise SystemExit(main())
