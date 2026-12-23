"""Run both Stage race suites at once and retain each Go event stream.

Both groups run in the shipping Go builder image on linux/amd64, each in its
own container so logs and summaries stay per group. The macOS race runtime
intermittently crashes forked git children before exec, which fails tests
without any race or assertion; the Stage and Stage/Native controller tests both
fork git. Set STAGE_RACE_HOST=1 to run both groups on the host, one after the
other, and STAGE_RACE_SERIAL=1 to run the containers one after the other.

The controller group selects only plain Test(Stage|Native) functions. They use
fake clients, not envtest; the envtest Ginkgo suite (TestAPIs) is not selected,
so the container needs no KUBEBUILDER_ASSETS. Rejected: keeping the controller
group on the host for envtest binaries it never loads, because two consecutive
gate runs failed there with git segmentation faults.

The containers share Go build and module caches in named volumes, so only the
first run pays for the cold race build. The module volume is filled offline
from the host module cache. Remove both volumes to start cold.

Both containers share the Docker VM's CPUs; Docker schedules them fairly, so
each gets every CPU. Memory is split: at start the runner reads the VM's total
from docker info, subtracts what running containers use and a headroom for the
VM itself, and gives each group half of the rest, at most 4 GiB. If a group
would get less than 2 GiB, the runner falls back to serial runs with 4 GiB each
and says so. Run at once
the groups took 589 s for 6,139 CPU seconds and peaked at 2.6 GiB together,
against about 13 minutes serially. Rejected: one container for both groups,
which interleaves their logs into one summary; fixed per-container limits,
which overcommit the VM when other users' containers hold part of it; and
sharding a package across more processes, which adds no CPU. The concurrent
run once failed a verification-loop time window; those fixtures now step an
injected clock instead of sleeping on the real one.
"""

import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import tempfile
import threading
import time

# Must match the builder stage of the repository Dockerfile.
STAGE_IMAGE = "golang:1.26@sha256:11fd8f7f63db3b6fb198797042ba4c40a4a34dc83325d3328ca3bc4bb7726786"
GO_CACHE_VOLUME = "tide-stage-race-gocache"
GO_MOD_VOLUME = "tide-stage-race-gomod"
GO_TIMEOUT = "20m"
# A cold race build of the Stage group took 14-17 minutes in the container.
BUILD_ALLOWANCE = 20 * 60
GIB = 1 << 30
# Each container's limit when the groups run one after the other.
SERIAL_MEMORY = 4 * GIB
# The least a group gets when the groups share the Docker VM. Together they peaked at 2.6 GiB.
MIN_GROUP_MEMORY = 2 * GIB
# Left for the Docker VM's own processes, which docker stats does not count.
VM_HEADROOM = GIB // 2
UNITS = {"B": 1, "kB": 1000, "KiB": 1 << 10, "MB": 1000**2, "MiB": 1 << 20, "GB": 1000**3, "GiB": GIB}


def parse_size(value):
    """Return the bytes of a docker stats size such as 336.1MiB."""
    match = re.fullmatch(r"([\d.]+)\s*([A-Za-z]+)", value.strip())
    if not match or match.group(2) not in UNITS:
        raise ValueError(f"unsupported docker size {value!r}")
    return int(float(match.group(1)) * UNITS[match.group(2)])


def memory_plan(total, used, groups=2):
    """Return whether the groups run at once, each container's limit and why."""
    free = total - used - VM_HEADROOM
    share = min(SERIAL_MEMORY, free // groups)
    gib = lambda n: f"{n / GIB:.1f} GiB"
    if share < MIN_GROUP_MEMORY:
        return False, SERIAL_MEMORY, (f"running the groups serially: {gib(free)} free of {gib(total)} "
                                      f"leaves under {gib(MIN_GROUP_MEMORY)} per group at once")
    return True, share, f"running the groups at once with {gib(share)} each ({gib(free)} free of {gib(total)})"


def docker_memory():
    """Return the Docker VM's memory and what running containers use now, in bytes."""
    total = subprocess.run(["docker", "info", "--format", "{{.MemTotal}}"],
                           capture_output=True, text=True, check=True).stdout.strip()
    stats = subprocess.run(["docker", "stats", "--no-stream", "--format", "{{.MemUsage}}"],
                           capture_output=True, text=True, check=True).stdout
    return int(total), sum(parse_size(line.split("/")[0]) for line in stats.splitlines() if line.strip())


class PeakMemory(threading.Thread):
    """Sample the named containers' memory until stopped and keep each one's peak."""

    def __init__(self, names, interval=5):
        super().__init__(daemon=True)
        self.names, self.interval, self.peaks = names, interval, {}
        self.done = threading.Event()

    def run(self):
        while not self.done.wait(self.interval):
            # Naming a container that has not started or has gone makes docker stats report none.
            stats = subprocess.run(["docker", "stats", "--no-stream", "--format", "{{.Name}} {{.MemUsage}}"],
                                   capture_output=True, text=True).stdout
            for line in stats.splitlines():
                name, _, usage = line.partition(" ")
                if name not in self.names:
                    continue
                try:
                    self.peaks[name] = max(self.peaks.get(name, 0), parse_size(usage.split("/")[0]))
                except ValueError:  # A container that is starting or exiting reports no size.
                    continue

    def stop(self):
        self.done.set()
        if self.is_alive():
            self.join()
        return self.peaks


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


def go_test_command(timeout, flags, args, root, modcache, name, cpus, extra=None, host=False,
                    memory=SERIAL_MEMORY):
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
               "--network", "none", "--cpus", str(cpus), "--memory", f"{memory // (1 << 20)}m",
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
    concurrent, memory = False, SERIAL_MEMORY
    if host:
        report("running the groups serially on the host (STAGE_RACE_HOST=1)")
    elif os.environ.get("STAGE_RACE_SERIAL") == "1":
        report("running the groups serially (STAGE_RACE_SERIAL=1)")
    else:
        concurrent, memory, reason = memory_plan(*docker_memory())
        report(reason)

    runs = []
    for name, args, extra in groups(cpus):
        container = f"tide-{directory.name}-{name}"
        command, env = go_test_command(timeout, flags, args, Path.cwd(), modcache, container, cpus,
                                       extra, host=host, memory=memory)
        settings = " ".join(f"{k}={v}" for k, v in env.items())
        report(f"{name}: " + " ".join(filter(None, [settings, shlex.join(command)])))
        runs.append((name, container, command, env))

    def start(name, container, command, env):
        log = (directory / f"{name}.jsonl").open("w")
        err = (directory / f"{name}.stderr").open("w")
        process = subprocess.Popen(command, env={**os.environ, **env}, stdout=log, stderr=err)
        return process, log, err, time.monotonic()

    def finish(name, container, process, log, err, began, ended, peaks):
        try:
            code = process.wait()
        finally:
            log.close()
            err.close()
            if not host:
                subprocess.run(["docker", "rm", "-f", container], capture_output=True)
        ok, details = summarize(directory / f"{name}.jsonl", directory / f"{name}.stderr", code, watchdog)
        details += f"\n  elapsed: {ended - began:.1f}s"
        if container in peaks:
            details += f"\n  peak memory: {peaks[container] / GIB:.2f} GiB of {memory / GIB:.1f} GiB"
        report(f"{name}: {details}")
        return ok

    sampler = None if host else PeakMemory([container for _, container, _, _ in runs])
    if sampler:
        sampler.start()
    began = time.monotonic()
    success = True
    try:
        if concurrent:
            started = [(run, start(*run)) for run in runs]
            ended = {}
            while len(ended) < len(started):
                time.sleep(1)
                ended |= {i: time.monotonic() for i, (_, (process, *_)) in enumerate(started)
                          if i not in ended and process.poll() is not None}
            peaks, sampler = (sampler.stop() if sampler else {}), None
            for i, ((name, container, _, _), handles) in enumerate(started):
                success &= finish(name, container, *handles, ended[i], peaks)
        else:
            for run in runs:
                process, log, err, t = start(*run)
                process.wait()
                peaks = dict(sampler.peaks) if sampler else {}
                success &= finish(run[0], run[1], process, log, err, t, time.monotonic(), peaks)
    finally:
        if sampler:
            sampler.stop()
        if not host:
            for _, container, _, _ in runs:
                subprocess.run(["docker", "rm", "-f", container], capture_output=True)
    report(f"total elapsed: {time.monotonic() - began:.1f}s")
    return 0 if success else 1


if __name__ == "__main__":
    raise SystemExit(main())
