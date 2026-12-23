"""Run the default developer test loop: every per-push test group, concurrently.

Build steps run beside the groups as groups of their own. The compile step
compiles every Go package and test variant once, so the Go groups share its
cache instead of compiling the same packages side by side; each Ginkgo suite
links once it is done. A group waits only for the steps it needs: the Python
workers, the dashboard tests, the qualification drivers' offline tests and the
Go tests that import no Stage or controller package (git, unit-base) start at
once and overlap the compilation, and each Ginkgo suite starts as soon as its
own binary is linked.
Each group starts once the measured cores of the running groups leave
room for its own, longest measured wall first, within a budget of twice the
host's logical CPUs (TEST_FAST_CPUS overrides it). Every group prints its wall time, the loop
prints the overall total, and the exit status is the gate.

The controller Ginkgo suite (TestControllers) and the envtest integration suite
run under ginkgo --procs, each process with its own envtest API server; the
plain controller tests run apart, so they never wait behind the specs. Python workers run in
shards over the whole verifier suite, and the drivers' tests in shards of their own
(hack/scripts/run_driver_tests.py).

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
    from . import run_driver_tests as drivers, run_prelive as runner
else:
    import run_driver_tests as drivers
    import run_prelive as runner

ROOT = runner.ROOT
# The vet group runs every analyzer go test would run on its own. Test
# binaries link without DWARF: on macOS a cgo link otherwise runs dsymutil,
# which takes over a gigabyte and tens of seconds for each large test binary.
LINK_FLAGS = ["-ldflags=-w"]
GO_FLAGS = ["-count=1", "-json", "-timeout=12m", "-vet=off", *LINK_FLAGS]
# The plain controller tests leave the Ginkgo suite to its own group.
GINKGO_TEST = "TestControllers"
CONTROLLER_PROCS = 4
# Linked by their own steps, so the suite timeout measures specs, not compilation.
CONTROLLER_BINARY = "./internal/controller/controller.test"
ENVTEST_BINARY = "./test/integration/envtest/envtest.test"
ENVTEST_PROCS = 3
LABEL_FILTER = "!heavy"
WORKER_SHARDS = 6
# The scheduling priority the test groups run at, below the build steps'.
NICE = 10
# Packages the unit group leaves to their own groups or to the full gate,
# matching make test-only's package filter.
OWN_GROUP = re.compile(r"/internal/(controller|stage)(/|$)|/pkg/git(/|$)|/test/integration/envtest(/|$)")
FULL_GATE_ONLY = re.compile(r"/e2e(/|$)|/test/integration/kind(/|$)")
# Unit packages whose tests import one of these wait for the shared compile;
# the rest start at once in unit-base, so a change to the Stage or controller
# packages, the usual edit, rebuilds nothing they use.
HOT = re.compile(r"/internal/(controller|stage)$")
# The unit groups' slowest packages, started first so none of them starts last.
UNIT_FIRST = ("/test/qualification/stagecpu/nativeaudit", "/internal/budget", "/cmd/tide-push",
              "/internal/dispatch/podjob")
UNIT_PROCS = 6
# Each group measured alone on a 6-core, 12-thread Mac: (CPU seconds over wall
# seconds, the cores it keeps busy; wall seconds). Groups start longest first,
# each once the running groups' cores leave room for its own.
MEASURED = {
    "compile": (4.7, 112),
    "ginkgo-cli": (2.4, 12),
    "controller-suite": (1.0, 40),
    "envtest-suite": (1.0, 30),
    "envtest": (3.7, 197),
    "controller-tests": (4.0, 181),
    "stage": (4.2, 176),
    "git": (1.0, 147),
    "controller-specs": (4.2, 139),
    "unit": (2.0, 262),
    "unit-base": (2.0, 200),
    "web": (2.4, 112),
    **{f"worker-{n}": (1.0, 45) for n in range(1, WORKER_SHARDS + 1)},
    # Measured beside the full gates (load 70 to 105): 41 to 58 CPU seconds a shard over 100 to 134 s.
    # Alone a shard keeps about one core busy, so its wall is about its CPU seconds.
    **{f"scripts-{n}": (1.0, 50) for n in range(1, drivers.SHARDS + 1)},
    "vet": (1.3, 12),
}
COSTS = {name: cores for name, (cores, _) in MEASURED.items()}
GO_GROUPS = ("unit", "stage", "controller-tests", "vet")
# The build steps each group waits for.
NEEDS = {
    "controller-suite": ("compile",),
    "envtest-suite": ("compile",),
    "controller-specs": ("ginkgo-cli", "controller-suite"),
    "envtest": ("ginkgo-cli", "envtest-suite"),
    **{name: ("compile",) for name in GO_GROUPS},
}
# Under load every group also waits on API servers, child processes and
# timers, so the measured cores of the running groups may reach twice the
# host's logical CPUs. Measured on that host: a budget of 12 queued the Stage
# and controller groups for 430 to 510 s and took 702 s; 24 took 566 to 577 s.
OVERSUBSCRIPTION = 2# The slowest plain tests, left to the full gate: make test-only, make
# test-stage-protocol, make test-financial-protocol and the
# test-controller-*-protocol targets run them. Spec-level equivalents carry the
# Ginkgo label heavy.
FULL_GATE_TESTS = {
    "stage": ("TestTaskContainingAdmissionValidPipeline", "TestNestedOutcomeFencesChangeAtEveryCurrentRead",
              "TestNativeObservationOutcomeReadsShareReceiptInventory",
              "TestReadSettledDispatchesSharesOneNativeObservation",
              "TestNestedOutcomeFencesGrandchildAndIndependentJob"),
    "controller-tests": ("TestStageJobBindRefusedAdmissionLeavesAttemptUnstarted",
                         "TestStageAcceptanceControllerInvalidatesChangedChildEvidence",
                         "TestStageAcceptanceControllerPublishesAfterOriginalLoopExpiry",
                         "TestStageProjectAcceptanceInvalidatesChangedChildren",
                         "TestStageProjectObservesAcceptedRootAfterRollback",
                         "TestStageOutcomeCompletionExpiryWaitsForOriginalDeletion",
                         "TestStageAcceptanceObservationDoesNotAcquireWriterLease",
                         "TestStageAcceptanceControllerRetainsAcceptanceOnObservationRace",
                         "TestAcceptedStageRevalidatesThroughWake",
                         "TestStageOutcomeUnstartedDeletionArchivesZeroCharge",
                         "TestStageOutcomeEndpointPreflightRunsOncePerPreparation",
                         "TestStageOutcomeDispatchComposesOriginalAuthority",
                         "TestStageOutcomeCompletionSettlementReadObservation",
                         "TestStageOutcomeReconcileStartsOwnJob",
                         "TestStageOutcomeDispatchRecoversRetainedLoopBeforeReservation"),
    # make test-financial-protocol runs these; make test-only leaves them out too.
    "unit": ("TestVerificationLoopAccounting.*",),
}


def skip(*names):
    return "^(" + "|".join(names) + ")$"


def go_packages(listed, deps):
    """Split go list ./... output into the unit groups' packages: those whose
    test binary imports a HOT package, and the rest. deps maps a package to its
    test binary's imports. Fail closed on a package no group would run."""
    unit, owned = [], set()
    listed = sorted(listed, key=lambda package: not package.endswith(UNIT_FIRST))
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
    hot = [package for package in unit if any(HOT.search(dep) for dep in deps.get(package, ()))]
    return hot, [package for package in unit if package not in hot]


def test_imports(packages):
    """Each package's test binary imports, from one go list."""
    listed = subprocess.check_output(["go", "list", "-test", "-f", "{{.ImportPath}}{{range .Deps}} {{.}}{{end}}",
                                      *packages], cwd=ROOT, text=True)
    deps = {}
    for line in listed.splitlines():
        name, *imports = line.split()
        if name.endswith(".test"):
            deps[name.removesuffix(".test")] = imports
    return deps


def verifier_tests():
    return sorted(str(path.relative_to(ROOT / "cmd/tide-langgraph-verifier"))
                  for path in (ROOT / "cmd/tide-langgraph-verifier/verifier/tests").glob("test_*.py"))


def groups(timeout, python, npm, ginkgo, directory, units, fail_fast=False):
    # Groups yield the CPU to the build steps, whose links gate the Ginkgo suites.
    watchdog = ["nice", "-n", str(NICE), timeout, runner.WATCHDOG]
    go = [*watchdog, "go", "test", *GO_FLAGS, *(["-failfast"] if fail_fast else [])]
    result = [
        ("controller-specs", "ginkgo", ROOT, [
            *watchdog, str(ginkgo), f"--procs={CONTROLLER_PROCS}", "--timeout=12m", "--no-color",
            *(["--fail-fast"] if fail_fast else []),
            f"--json-report={directory / 'controller-specs-report.json'}",
            f"--label-filter={LABEL_FILTER}", CONTROLLER_BINARY,
            # -short skips the leader-election spec, as make test does.
            "--", f"-test.run=^{GINKGO_TEST}$", "-test.short"]),
        ("controller-tests", "go", ROOT, [*go, "./internal/controller", "-skip",
                                          skip(GINKGO_TEST, *FULL_GATE_TESTS["controller-tests"])]),
        ("stage", "go", ROOT, [*go, "./internal/stage/...", "-skip", skip(*FULL_GATE_TESTS["stage"])]),
    ]
    for name, packages in zip(("unit", "unit-base"), units):
        if not packages:
            continue
        result.append((name, "go", ROOT, [*go, f"-p={UNIT_PROCS}", "-short", "-skip", skip(*FULL_GATE_TESTS["unit"]),
                                          *packages]))
    for n, shard in enumerate(runner.shards(verifier_tests(), WORKER_SHARDS), 1):
        result.append((f"worker-{n}", "pytest", ROOT / "cmd/tide-langgraph-verifier",
                       [*watchdog, python, "-m", "pytest", "-q", "-p", "no:cacheprovider",
                        *(["-x"] if fail_fast else []), *shard]))
    result += [
        ("git", "go", ROOT, [*go, "./pkg/git/..."]),
        # Each Ginkgo process starts its own envtest API server and manager.
        ("envtest", "ginkgo", ROOT, [
            *watchdog, str(ginkgo), f"--procs={ENVTEST_PROCS}", "--timeout=12m", "--no-color",
            *(["--fail-fast"] if fail_fast else []),
            f"--json-report={directory / 'envtest-report.json'}", "--label-filter=envtest && !heavy", ENVTEST_BINARY]),
        ("vet", "command", ROOT, [*watchdog, "go", "vet", "./..."]),
        ("web", "vitest", ROOT / "dashboard/web", [*watchdog, npm, "exec", "--", "vitest", "run"]),
    ]
    # The qualification drivers' offline tests run on the interpreter running this loop.
    for n in range(1, drivers.SHARDS + 1):
        result.append((f"scripts-{n}", "command", ROOT, [*watchdog, sys.executable, "-B",
                                                         str(ROOT / "hack/scripts/run_driver_tests.py"),
                                                         f"--shard={n}/{drivers.SHARDS}"]))
    return sorted(result, key=lambda group: -MEASURED[group[0]][1])


def steps(timeout, directory, packages, cpus):
    """The build steps: the ginkgo CLI, every package and test variant compiled
    without linking (each Go group links its own binaries), and the two Ginkgo
    suites linked."""
    watchdog = [timeout, runner.WATCHDOG]
    return [
        ("ginkgo-cli", "command", ROOT, [*watchdog, "go", "build", "-o", str(directory / "ginkgo"),
                                         "github.com/onsi/ginkgo/v2/ginkgo"]),
        ("compile", "command", ROOT, [*watchdog, "go", "list", f"-p={cpus}", "-export", "-deps", "-test",
                                      "-f", "{{with .Error}}{{.}}{{end}}", *packages]),
        ("controller-suite", "command", ROOT, [*watchdog, "go", "test", "-c", *LINK_FLAGS, "-o", CONTROLLER_BINARY,
                                               "./" + str(Path(CONTROLLER_BINARY).parent)]),
        ("envtest-suite", "command", ROOT, [*watchdog, "go", "test", "-c", *LINK_FLAGS, "-o", ENVTEST_BINARY,
                                            "./" + str(Path(ENVTEST_BINARY).parent)]),
    ]


def with_steps(chosen, built):
    """The chosen groups and every build step they need, steps first."""
    needed = set()
    pending = [name for name, *_ in chosen]
    while pending:
        for need in NEEDS.get(pending.pop(), ()):
            if need not in needed:
                needed.add(need)
                pending.append(need)
    return [step for step in built if step[0] in needed] + chosen


def main():
    timeout, python, npm = runner.prerequisites("test-fast")
    cpus = int(os.environ.get("TEST_FAST_CPUS") or OVERSUBSCRIPTION * (os.cpu_count() or 1))
    if cpus < 1:
        raise SystemExit("TEST_FAST_CPUS must be at least 1.")
    directory = runner.log_directory("test-fast-")
    env = {**os.environ, "GOFLAGS": os.environ.get("GOFLAGS", "-p=2")}
    fail_fast = "--fail-fast" in sys.argv[1:]
    listed = subprocess.check_output(["go", "list", "./..."], cwd=ROOT, text=True).split()
    units = go_packages(listed, test_imports([p for p in listed if not FULL_GATE_ONLY.search(p)]))
    start = time.monotonic()
    chosen = runner.choose(groups(timeout, python, npm, directory / "ginkgo", directory, units, fail_fast),
                           [name for name in sys.argv[1:] if not name.startswith("-")], "test-fast")
    selected = with_steps(chosen, steps(timeout, directory, [p for p in listed if not FULL_GATE_ONLY.search(p)], cpus))
    print(f"CPU budget: {cpus} cores", flush=True)
    runner.announce(selected)
    code = runner.run("test-fast groups", selected, directory, env, fail_fast, budget=cpus, costs=COSTS,
                      needs=NEEDS)
    print(f"test-fast: {'PASS' if code == 0 else 'FAIL'} total={time.monotonic() - start:.1f}s", flush=True)
    return code


if __name__ == "__main__":
    sys.exit(main())
