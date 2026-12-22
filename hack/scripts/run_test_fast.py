"""Run the default developer test loop: every per-push test group, concurrently.

One build compiles every package and test variant first with the whole CPU
budget, so the groups share its cache instead of compiling the same packages
side by side, and links the controller suite.
Then each group starts once the declared CPU costs of the running groups leave
room for its own, longest first, within a budget of the host's cores
(TEST_FAST_CPUS overrides it). Every group prints its wall time, the loop
prints the overall total, and the exit status is the gate.

The controller Ginkgo suite (TestControllers) runs under ginkgo --procs, each
process with its own envtest API server, apart from the plain controller
tests, so the parallel plain tests never wait behind it. Python workers run in
shards over the whole verifier suite.

The loop leaves out what the full gate keeps: race-detector runs (make
test-stage-race), the kind tier (make test-int-kind), controller specs labelled
heavy and the leader-election spec (make test-controller-api runs both).

Name groups (or their prefix, such as worker) to run only those. --fail-fast
stops every group at the first failure.
"""

import os
from pathlib import Path
import re
import subprocess
import sys
import time

if __package__:
    from . import run_prelive as runner
else:
    import run_prelive as runner

ROOT = runner.ROOT
GO_FLAGS = ["-count=1", "-json", "-timeout=12m"]
# The plain controller tests leave the Ginkgo suite to its own group.
GINKGO_TEST = "TestControllers"
CONTROLLER_PROCS = 4
# Built before the groups start, so the suite timeout measures specs, not compilation.
CONTROLLER_BINARY = "./internal/controller/controller.test"
LABEL_FILTER = "!heavy"
WORKER_SHARDS = 6
# Packages the unit group leaves to their own groups or to the full gate,
# matching make test-only's package filter.
OWN_GROUP = re.compile(r"/internal/(controller|stage)(/|$)|/pkg/git(/|$)|/test/integration/envtest(/|$)")
FULL_GATE_ONLY = re.compile(r"/e2e(/|$)|/test/integration/kind(/|$)")
# Cores each group keeps busy, and the order groups start in: longest first.
COSTS = {
    "controller-specs": CONTROLLER_PROCS,
    "controller-tests": 2,
    "stage": 2,
    "unit": 2,
    **{f"worker-{n}": 1 for n in range(1, WORKER_SHARDS + 1)},
    "git": 1,
    "envtest": 1,
    "vet": 1,
    "web": 1,
}


def go_packages(listed):
    """Split go list ./... output into the unit group's packages; fail closed on
    a package no group would run."""
    unit, owned = [], set()
    for package in listed:
        if FULL_GATE_ONLY.search(package):
            continue
        if OWN_GROUP.search(package):
            owned.add(OWN_GROUP.search(package).group(0).strip("/"))
        else:
            unit.append(package)
    missing = {"internal/controller", "internal/stage", "pkg/git", "test/integration/envtest"} - owned
    if missing or not unit:
        raise SystemExit(f"go list is missing test packages: {', '.join(sorted(missing)) or 'unit'}")
    return unit


def verifier_tests():
    return sorted(str(path.relative_to(ROOT / "cmd/tide-langgraph-verifier"))
                  for path in (ROOT / "cmd/tide-langgraph-verifier/verifier/tests").glob("test_*.py"))


def groups(timeout, python, npm, ginkgo, directory, unit, fail_fast=False):
    watchdog = [timeout, runner.WATCHDOG]
    go = [*watchdog, "go", "test", *GO_FLAGS, *(["-failfast"] if fail_fast else [])]
    result = [
        ("controller-specs", "ginkgo", ROOT, [
            *watchdog, str(ginkgo), f"--procs={CONTROLLER_PROCS}", "--timeout=12m", "--no-color",
            *(["--fail-fast"] if fail_fast else []),
            f"--json-report={directory / 'controller-specs-report.json'}",
            f"--label-filter={LABEL_FILTER}", CONTROLLER_BINARY,
            # -short skips the leader-election spec, as make test does.
            "--", f"-test.run=^{GINKGO_TEST}$", "-test.short"]),
        ("controller-tests", "go", ROOT, [*go, "./internal/controller", "-skip", f"^{GINKGO_TEST}$"]),
        ("stage", "go", ROOT, [*go, "./internal/stage/..."]),
        ("unit", "go", ROOT, [*go, "-short", *unit]),
    ]
    for n, shard in enumerate(runner.shards(verifier_tests(), WORKER_SHARDS), 1):
        result.append((f"worker-{n}", "pytest", ROOT / "cmd/tide-langgraph-verifier",
                       [*watchdog, python, "-m", "pytest", "-q", "-p", "no:cacheprovider",
                        *(["-x"] if fail_fast else []), *shard]))
    result += [
        ("git", "go", ROOT, [*go, "./pkg/git/..."]),
        ("envtest", "go", ROOT, [*go, "./test/integration/envtest/...", "-ginkgo.label-filter=envtest"]),
        ("vet", "command", ROOT, [*watchdog, "go", "vet", "./..."]),
        ("web", "vitest", ROOT / "dashboard/web", [*watchdog, npm, "exec", "--", "vitest", "run"]),
    ]
    return result


def build(timeout, directory, packages, cpus, env):
    """Compile every test package and the ginkgo CLI once and link the
    controller suite; run no test."""
    start = time.monotonic()
    ginkgo = directory / "ginkgo"
    log = directory / "build.log"
    with log.open("w") as out:
        for command in ([timeout, runner.WATCHDOG, "go", "build", "-o", str(ginkgo), "github.com/onsi/ginkgo/v2/ginkgo"],
                        # Compiles every package and test variant without linking: each
                        # group links its own binary once.
                        [timeout, runner.WATCHDOG, "go", "list", f"-p={cpus}", "-export", "-deps", "-test",
                         "-f", "{{with .Error}}{{.}}{{end}}", *packages],
                        [timeout, runner.WATCHDOG, str(ginkgo), "build", str(Path(CONTROLLER_BINARY).parent)]):
            if subprocess.run(command, cwd=ROOT, env=env, stdout=out, stderr=subprocess.STDOUT).returncode:
                tail = log.read_text(errors="replace").strip().splitlines()[-20:]
                print("build: FAIL\n  " + "\n  ".join(tail), flush=True)
                return None
    print(f"build: PASS\n  elapsed: {time.monotonic() - start:.1f}s", flush=True)
    return ginkgo


def main():
    timeout, python, npm = runner.prerequisites("test-fast")
    cpus = int(os.environ.get("TEST_FAST_CPUS") or os.cpu_count() or 1)
    if cpus < 1:
        raise SystemExit("TEST_FAST_CPUS must be at least 1.")
    directory = runner.log_directory("test-fast-")
    env = {**os.environ, "GOFLAGS": os.environ.get("GOFLAGS", "-p=2")}
    fail_fast = "--fail-fast" in sys.argv[1:]
    listed = subprocess.check_output(["go", "list", "./..."], cwd=ROOT, text=True).split()
    unit = go_packages(listed)
    start = time.monotonic()
    ginkgo = build(timeout, directory, [p for p in listed if not FULL_GATE_ONLY.search(p)], cpus, env)
    if ginkgo is None:
        return 1
    selected = runner.choose(groups(timeout, python, npm, ginkgo, directory, unit, fail_fast),
                             [name for name in sys.argv[1:] if not name.startswith("-")], "test-fast")
    print(f"CPU budget: {cpus} cores", flush=True)
    runner.announce(selected)
    code = runner.run("test-fast groups", selected, directory, env, fail_fast, budget=cpus, costs=COSTS)
    print(f"test-fast: {'PASS' if code == 0 else 'FAIL'} total={time.monotonic() - start:.1f}s", flush=True)
    return code


if __name__ == "__main__":
    sys.exit(main())
