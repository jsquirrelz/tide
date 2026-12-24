"""Run the pre-live gate: the product paths qualification passes exercise, in minutes.

Each group runs concurrently and keeps its log. Go groups select every top-level
test declared in their listed files, so a test added to one of those files joins
the gate; a listed file that is missing or declares no test fails closed. The
envtest group drives the real Stage, Task and outcome reconcilers through the
Ginkgo labels below; a stub dispatcher and written Job status stand in for worker
Pods.
The worker group runs the Python workers over the Go-emitted goldens in parallel
shards; the web group runs the dashboard's vitest suite.

Name groups (or their prefix, such as worker) to run only those. --fail-fast
stops every group at the first failure, for mutation checks.
"""

import concurrent.futures
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time

if __package__:
    from .run_stage_race import summarize
else:
    from run_stage_race import summarize

ROOT = Path(__file__).resolve().parents[2]
WATCHDOG = "900s"
GO_FLAGS = ["-count=1", "-json", "-timeout=12m"]

# Dispatch commit and shutdown, missing-Job and Unknown settlement, repair
# window caps, outcome dispatch and expiry: fake-client reconciler tests.
CONTROLLER_FILES = (
    "stage_job_bind_test.go",
    "stage_task_job_bind_test.go",
    "stage_task_check_job_bind_test.go",
    "stage_job_start_test.go",
    "stage_task_job_start_test.go",
    "stage_task_check_job_start_test.go",
    "stage_task_job_recovery_test.go",
    "stage_dispatch_reconcile_test.go",
    "stage_missing_job_test.go",
    "stage_task_unknown_work_test.go",
    "stage_outcome_terminal_test.go",
    "stage_outcome_activation_expiry_test.go",
    "stage_outcome_dispatch_test.go",
    "stage_task_check_window_test.go",
    "stage_task_output_stopped_test.go",
    "stage_task_check_output_stopped_test.go",
    "stage_planning_test.go",
)
# Real reconcilers against envtest, through Project reconciliation.
ENVTEST_LABELS = (
    "stage-root-admission",
    "stage-root-intent",
    "stage-root-refusal",
    "stage-supplied-plan",
    "stage-task-job-bind",
    "stage-task-expiry",
    "stage-condition-churn",
)
ENVTEST_PROCS = 4
# Dispatch commit grace, admission Lease, wire goldens and the native read
# bounds that dashboard deadlines depend on.
STAGE_FILES = (
    "dispatch_commit_test.go",
    "admission_lease_test.go",
    "planner_execution_test.go",
    "task_execution_test.go",
    "outcome_input_test.go",
    "rescope_proposal_test.go",
    "read_session_test.go",
    "native_observation_test.go",
    "outcome_read_amplification_test.go",
    "task_check_read_amplification_test.go",
    "verification_loop_read_cost_test.go",
)
# Workers driven by the Go-emitted goldens in pkg/dispatch/testdata.
WORKER_TESTS = (
    "verifier/tests/test_stage_outcome_check.py",
    "verifier/tests/test_stage_task_check.py",
    "verifier/tests/test_stage_planner.py",
    "verifier/tests/test_envelope.py",
    "verifier/tests/test_verdict.py",
)
WORKER_SHARDS = 6


def test_names(directory, files):
    names = []
    for name in files:
        path = directory / name
        if not path.is_file():
            raise SystemExit(f"pre-live gate file is missing: {path.relative_to(ROOT)}")
        found = re.findall(r"^func (Test\w+)\(t \*testing\.T\)", path.read_text(), re.M)
        if not found:
            raise SystemExit(f"pre-live gate file declares no Go test: {path.relative_to(ROOT)}")
        names += found
    return names


def run_selector(names):
    return "^(" + "|".join(sorted(set(names))) + ")$"


def shards(tests, count):
    """Deal each test function or class to a shard in turn; one file's tests spread out."""
    functions = []
    for test in tests:
        source = (ROOT / "cmd/tide-langgraph-verifier" / test).read_text()
        names = re.findall(r"^(?:async )?def (test_\w+)\(|^class (Test\w+)\b", source, re.M)
        names = [function or cls for function, cls in names]
        if not names:
            raise SystemExit(f"pre-live gate file declares no pytest test: {test}")
        functions += [f"{test}::{name}" for name in names]
    return [functions[i::count] for i in range(min(count, len(functions)))]


def groups(timeout, python, npm, directory):
    watchdog = [timeout, WATCHDOG]
    controller = ROOT / "internal/controller"
    result = [
        ("controller", "go", ROOT, [*watchdog, "go", "test", *GO_FLAGS, "./internal/controller",
                                     "-run", run_selector(test_names(controller, CONTROLLER_FILES))]),
        # Each Ginkgo process starts its own envtest API server and manager.
        ("envtest", "ginkgo", ROOT, [*watchdog, "go", "run", "github.com/onsi/ginkgo/v2/ginkgo",
                                      f"--procs={ENVTEST_PROCS}", "--timeout=12m", "--no-color",
                                      f"--json-report={directory / 'envtest-report.json'}",
                                      "--label-filter=" + " || ".join(ENVTEST_LABELS), "./internal/controller",
                                      "--", "-test.run=^TestControllers$"]),
        ("stage", "go", ROOT, [*watchdog, "go", "test", *GO_FLAGS, "./internal/stage",
                                "-run", run_selector(test_names(ROOT / "internal/stage", STAGE_FILES))]),
        ("manager-dashboard", "go", ROOT, [*watchdog, "go", "test", *GO_FLAGS, "./cmd/manager",
                                           "./cmd/dashboard/...", "./internal/dispatch/podjob"]),
    ]
    for n, shard in enumerate(shards(WORKER_TESTS, WORKER_SHARDS), 1):
        result.append((f"worker-{n}", "pytest", ROOT / "cmd/tide-langgraph-verifier",
                       [*watchdog, python, "-m", "pytest", "-q", "-p", "no:cacheprovider", *shard]))
    result.append(("web", "vitest", ROOT / "dashboard/web", [*watchdog, npm, "exec", "--", "vitest", "run"]))
    return result


def summarize_tool(kind, log, code):
    # Ginkgo colors its summary unless told not to; read the text without escapes.
    text = re.sub(r"\x1b\[[0-9;]*m", "", log.read_text(errors="replace"))
    tail = [line for line in text.strip().splitlines() if line.strip()][-1:] or [""]
    if code == 124:
        return False, f"TIMEOUT ({WATCHDOG} watchdog) exit={code}"
    if kind == "pytest":
        failed = re.findall(r"^(?:FAILED|ERROR) (\S+)", text, re.M)
        ok = code == 0 and re.search(r"\d+ passed", text) is not None
    elif kind == "ginkgo":
        summary = text.rpartition("\nSummarizing ")[2] if "\nSummarizing " in text else ""
        failed = re.findall(r"^  \[[A-Z]+\] (.+)$", summary, re.M)
        ran = re.findall(r"^Ran (\d+) of \d+ Specs", text, re.M)
        ok = code == 0 and "SUCCESS!" in text and bool(ran) and int(ran[-1]) > 0
        tail = [next((line for line in reversed(text.splitlines()) if line.startswith("Ran ")), tail[0])]
    elif kind == "command":
        failed = []
        ok = code == 0
    elif kind == "go-verbose":
        # go test -v through make: every package reports ok, none ran zero tests.
        failed = re.findall(r"^\s*--- FAIL: (\S+)", text, re.M)
        packages = re.findall(r"^(?:ok|FAIL)\s.*$", text, re.M)
        ok = (code == 0 and not failed and bool(packages) and all(line.startswith("ok") for line in packages)
              and "[no tests to run]" not in text)
        tail = packages[-1:] or tail
    else:
        failed = re.findall(r"^\s*(?:FAIL|×) (.+)$", text, re.M)
        ok = code == 0 and re.search(r"Tests\s+\d+ passed", text) is not None
    details = f"{'PASS' if ok else 'FAIL'} exit={code} {tail[0].strip()}"
    if failed:
        details += "\n  failed: " + ", ".join(dict.fromkeys(f.strip() for f in failed))
    return ok, details


class Processes:
    """The running groups, so a fail-fast run can stop the rest.

    With a CPU budget, a group starts only while the declared costs of the
    running groups leave room for its own, and waiting groups start in the
    order given; a group costing more than the whole budget runs alone.
    """

    def __init__(self, budget=None, order=(), needs=None):
        self.lock = threading.Condition()
        self.running = {}
        self.costs = {}
        self.used = 0
        self.budget = budget
        self.stopped = False
        # A group with needs starts only after each named group has passed,
        # and never once one of them has failed.
        self.needs = needs or {}
        self.done = {}
        # (name, cost) of every group in start order, whether or not its
        # thread has asked to start yet: the first unstarted one that fits goes next.
        self.order = [(name, min(cost, budget)) for name, cost in order] if budget is not None else []
        self.started = set()

    def ready(self, name):
        return all(need in self.done for need in self.needs.get(name, ()))

    def blocked(self, name):
        return not all(self.done.get(need, True) for need in self.needs.get(name, ()))

    def first_fitting(self):
        for name, cost in self.order:
            if name not in self.started and self.ready(name) and self.used + cost <= self.budget:
                return name
        return None

    def start(self, name, command, cost=1, **kwargs):
        with self.lock:
            if self.budget is not None:
                cost = min(cost, self.budget)
                ordered = any(name == listed for listed, _ in self.order)
                self.lock.wait_for(lambda: self.stopped or self.blocked(name) or (
                    self.first_fitting() == name if ordered else self.ready(name) and self.used + cost <= self.budget))
                self.started.add(name)
            else:
                self.lock.wait_for(lambda: self.stopped or self.blocked(name) or self.ready(name))
            if self.stopped or self.blocked(name):
                self.done[name] = False
                self.lock.notify_all()
                return None
            process = subprocess.Popen(command, start_new_session=True, **kwargs)
            self.running[name] = process
            self.costs[name] = cost
            self.used += cost
            self.lock.notify_all()
            return process

    def finish(self, name, ok=True):
        with self.lock:
            self.running.pop(name, None)
            self.used -= self.costs.pop(name, 0)
            self.done[name] = ok
            self.lock.notify_all()

    def stop(self):
        with self.lock:
            self.stopped = True
            for process in self.running.values():
                # macOS answers EPERM for a group that has exited but is not
                # yet reaped.
                try:
                    os.killpg(process.pid, signal.SIGTERM)
                except (ProcessLookupError, PermissionError):
                    pass
            self.lock.notify_all()


def execute(processes, directory, name, kind, cwd, command, env, cost=1):
    log = directory / f"{name}.{'jsonl' if kind == 'go' else 'log'}"
    stderr = directory / f"{name}.stderr"
    queued = time.monotonic()
    with log.open("w") as out, stderr.open("w") as err:
        process = processes.start(name, command, cost, cwd=cwd, env=env, stdout=out,
                                  stderr=err if kind == "go" else subprocess.STDOUT)
        start = time.monotonic()
        if process is None:
            return name, None, "NOT RUN (an earlier group failed)", 0.0, start - queued, 0.0
        # wait4 also reports the CPU the group and every child it reaped used.
        _, status, usage = os.wait4(process.pid, 0)
        process.returncode = code = os.waitstatus_to_exitcode(status)
    elapsed = time.monotonic() - start
    cpu = usage.ru_utime + usage.ru_stime
    ok = False
    try:
        if kind == "go":
            ok, details = summarize(log, stderr, code)
            details = details.replace("(1500s watchdog)", f"({WATCHDOG} watchdog)")
            # A test that recovers its own panic prints it and passes; only a
            # failed test or a non-zero exit fails the group.
            if not ok and code == 0 and details.startswith("FAIL exit=0 ") and " failures=0 " in details:
                ok, details = True, "PASS" + details[len("FAIL"):].replace("first error:", "recovered panic output:")
        else:
            ok, details = summarize_tool(kind, log, code)
    finally:
        processes.finish(name, ok)
    return name, ok, details, elapsed, start - queued, cpu


def run(title, selected, directory, env, fail_fast=False, budget=None, costs=None, needs=None):
    """Run every group concurrently within the CPU budget; print each group's
    wall time and the overall total, and return the gate's exit status."""
    costs = costs or {}
    start = time.monotonic()
    success = True
    timings, cpus = {}, {}
    processes = Processes(budget, [(name, costs.get(name, 1)) for name, *_ in selected], needs)
    with concurrent.futures.ThreadPoolExecutor(len(selected)) as pool:
        futures = [pool.submit(execute, processes, directory, name, kind, cwd, command, env, costs.get(name, 1))
                   for name, kind, cwd, command in selected]
        try:
            for future in concurrent.futures.as_completed(futures):
                name, ok, details, elapsed, queued, cpu = future.result()
                if ok is None or (fail_fast and processes.stopped and not success):
                    print(f"{name}: stopped after an earlier failure", flush=True)
                    continue
                waited = f" (queued {queued:.1f}s)" if queued >= 1 else ""
                print(f"{name}: {details}\n  elapsed: {elapsed:.1f}s cpu: {cpu:.0f}s{waited}", flush=True)
                timings[name] = round(elapsed, 1)
                cpus[name] = round(cpu)
                success &= ok
                if not ok and fail_fast:
                    processes.stop()
        except KeyboardInterrupt:
            # Groups run in their own sessions and miss the terminal's interrupt.
            processes.stop()
            raise
    wall = time.monotonic() - start
    print(f"{title}: {'PASS' if success else 'FAIL'} wall={wall:.1f}s", flush=True)
    (directory / "summary.json").write_text(json.dumps(
        {"pass": success, "wallSeconds": round(wall, 1), "groupSeconds": timings, "groupCPUSeconds": cpus}) + "\n")
    return 0 if success else 1


def prerequisites(target):
    """The watchdog, worker interpreter and npm a gate needs, or exit naming the gap."""
    timeout = shutil.which("timeout") or shutil.which("gtimeout")
    if not timeout:
        raise SystemExit(f"Install GNU timeout or gtimeout to run make {target}.")
    if not os.environ.get("KUBEBUILDER_ASSETS"):
        raise SystemExit(f"Set KUBEBUILDER_ASSETS (make {target} does).")
    python = os.environ.get("PRELIVE_PYTHON", str(ROOT / "cmd/tide-langgraph-verifier/.venv/bin/python"))
    if not Path(python).exists():
        raise SystemExit(f"No worker interpreter at {python}: run make test-langgraph-verifier or set PRELIVE_PYTHON.")
    if not (ROOT / "dashboard/web/node_modules").exists():
        raise SystemExit("No dashboard/web/node_modules: run npm ci in dashboard/web.")
    npm = shutil.which("npm")
    if not npm:
        raise SystemExit("Install npm to run the dashboard tests.")
    return timeout, python, npm


def log_directory(prefix):
    root = ROOT / ".acceptance-runs"
    root.mkdir(exist_ok=True)
    directory = Path(tempfile.mkdtemp(prefix=prefix, dir=root))
    print(f"Logs: {directory}", flush=True)
    return directory


def choose(selected, only, gate):
    """Keep the groups named, by full name or by the prefix before the first dash."""
    if not only:
        return selected
    unknown = set(only) - {name.split("-")[0] for name, *_ in selected} - {name for name, *_ in selected}
    if unknown:
        raise SystemExit(f"unknown {gate} group: {', '.join(sorted(unknown))}")
    return [g for g in selected if g[0] in only or g[0].split("-")[0] in only]


def announce(selected):
    for name, _, cwd, command in selected:
        print(f"{name}: (cd {cwd.relative_to(ROOT) or '.'}) {shlex.join(command)[:400]}", flush=True)


def main():
    timeout, python, npm = prerequisites("test-prelive")
    directory = log_directory("prelive-")
    env = {**os.environ, "GOFLAGS": os.environ.get("GOFLAGS", "-p=4")}
    fail_fast = "--fail-fast" in sys.argv[1:]
    selected = choose(groups(timeout, python, npm, directory),
                      [name for name in sys.argv[1:] if not name.startswith("-")], "pre-live")
    if fail_fast:
        selected = [(name, kind, cwd, command + ["-failfast"] if kind == "go" else
                     [*command[:5], "--fail-fast", *command[5:]] if kind == "ginkgo" else command)
                    for name, kind, cwd, command in selected]
    announce(selected)
    return run("pre-live gate", selected, directory, env, fail_fast)


if __name__ == "__main__":
    sys.exit(main())
