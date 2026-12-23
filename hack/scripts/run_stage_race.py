"""Run both Stage race suites serially and retain each Go event stream.

Both groups run in the shipping Go builder image on linux/amd64, one after the
other in their own container. The macOS race runtime intermittently crashes
forked git children before exec, which fails tests without any race or
assertion; the Stage and Stage/Native controller tests both fork git. Set
STAGE_RACE_HOST=1 to run both groups on the host instead.

The controller group selects only plain Test(Stage|Native) functions. They use
fake clients, not envtest; the envtest Ginkgo suite (TestAPIs) is not selected,
so the container needs no KUBEBUILDER_ASSETS. Rejected: keeping the controller
group on the host for envtest binaries it never loads, because two consecutive
gate runs failed there with git segmentation faults.

The containers share Go build and module caches in named volumes, so only the
first run pays for the cold race build. The module volume is filled offline
from the host module cache. Remove both volumes to start cold. Each container
is limited to 4 GiB: the Docker VM on the reference host has under 8 GiB and
other containers hold part of it. Rejected: running both groups at once. Each
group alone keeps every CPU busy (2,609 and 3,601 CPU seconds on a 6-core,
12-thread Mac); at once in one 4 GiB container they took 589 s for 6,139 CPU
seconds, peaked at 2.6 GiB and failed a verification-loop time window. Sharding
a package across more processes adds no CPU either.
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
GO_CACHE_VOLUME = "tide-stage-race-gocache"
GO_MOD_VOLUME = "tide-stage-race-gomod"
GO_TIMEOUT = "20m"
# A cold race build of the Stage group took 14-17 minutes in the container.
BUILD_ALLOWANCE = 20 * 60


def go_env(cpus):
    return {"GOMAXPROCS": str(cpus), "GOFLAGS": f"-p={cpus}"}


def duration_seconds(value):
    units = {"h": 3600, "m": 60, "s": 1}
    parts = re.fullmatch(r"(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?", value)
    if not value or not parts:
        raise ValueError(f"unsupported Go test timeout {value!r}")
    return sum(int(n) * units[u] for n, u in zip(parts.groups(), "hms") if n)


def watchdog_seconds(flags):
    """Bound a group by its own Go test timeout plus a cold build."""
    timeout = next(f.split("=", 1)[1] for f in flags if f.startswith("-timeout="))
    return duration_seconds(timeout) + BUILD_ALLOWANCE


def summarize(log, stderr, code, watchdog=1500):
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
        status = f"TIMEOUT ({watchdog}s watchdog)"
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


def go_test_command(timeout, flags, args, root, modcache, name, cpus, extra=None, host=False):
    """Return the command and the environment to add to the caller's.

    On the host the Go settings go to the child's environment; in the container
    they are passed with -e and the host environment adds nothing.
    """
    suite = ["go", "test", *flags, *args]
    watchdog = f"{watchdog_seconds(flags)}s"
    env = {**go_env(cpus), **(extra or {})}
    if host:
        return [timeout, watchdog, *suite], env
    env = {**env, "GOFLAGS": env["GOFLAGS"] + " -mod=readonly", "GOCACHE": "/gocache",
           "GOMODCACHE": "/gomod", "GOPROXY": "file:///mod/cache/download", "GOSUMDB": "off",
           "GOTOOLCHAIN": "local"}
    command = ["docker", "run", "--rm", "--name", name, "--platform", "linux/amd64",
               "--network", "none", "--cpus", str(cpus), "--memory", "4g",
               "-v", f"{root}:/src:ro", "-v", f"{modcache}:/mod:ro",
               "-v", f"{GO_CACHE_VOLUME}:/gocache", "-v", f"{GO_MOD_VOLUME}:/gomod", "-w", "/src"]
    for key, value in env.items():
        command += ["-e", f"{key}={value}"]
    # go.sum authenticates every module the offline download copies in.
    fill = "go mod download && exec \"$@\""
    return [*command, STAGE_IMAGE, "timeout", watchdog, "sh", "-c", fill, "sh", *suite], {}


def groups(cpus):
    """Name, go test arguments after the shared flags, and extra Go settings."""
    return [
        ("stage", ["./internal/stage/..."], {}),
        ("controller", [f"-parallel={cpus}", "./internal/controller/...", "-run", "^Test(Stage|Native)"],
         {"GOGC": "250"}),
    ]


def container_cpus():
    count = subprocess.run(["docker", "info", "--format", "{{.NCPU}}"],
                           capture_output=True, text=True).stdout.strip()
    return int(count) if count.isdigit() and int(count) > 0 else os.cpu_count()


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
        raise SystemExit("Install Docker to run the race groups on linux/amd64, or set STAGE_RACE_HOST=1.")
    flags = ["-race", "-count=1", "-v", "-json", f"-timeout={GO_TIMEOUT}"]
    modcache = "" if host else subprocess.check_output(["go", "env", "GOMODCACHE"], text=True).strip()
    cpus = os.cpu_count() if host else container_cpus()
    watchdog = watchdog_seconds(flags)
    success = True
    for name, args, extra in groups(cpus):
        container = f"tide-{directory.name}-{name}"
        command, env = go_test_command(timeout, flags, args, Path.cwd(), modcache, container, cpus,
                                       extra, host=host)
        log = directory / f"{name}.jsonl"
        stderr = directory / f"{name}.stderr"
        settings = " ".join(f"{k}={v}" for k, v in env.items())
        report(f"{name}: " + " ".join(filter(None, [settings, shlex.join(command)])))
        start = time.monotonic()
        try:
            with log.open("w") as out, stderr.open("w") as err:
                result = subprocess.run(command, env={**os.environ, **env}, stdout=out, stderr=err)
        finally:
            if not host:
                subprocess.run(["docker", "rm", "-f", container], capture_output=True)
        ok, details = summarize(log, stderr, result.returncode, watchdog)
        report(f"{name}: {details}\n  elapsed: {time.monotonic() - start:.1f}s")
        success &= ok
    return 0 if success else 1


if __name__ == "__main__":
    raise SystemExit(main())
