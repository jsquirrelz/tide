"""Run the default developer test loop: every per-push test group, concurrently.

One build compiles every package and test variant first with the whole CPU
budget, so the groups share its cache instead of compiling the same packages
side by side, and links the two Ginkgo suites.
Then each group starts once the measured cores of the running groups leave
room for its own, longest measured wall first, within a budget of twice the
host's logical CPUs (TEST_FAST_CPUS overrides it). Every group prints its wall time, the loop
prints the overall total, and the exit status is the gate.

The controller Ginkgo suite (TestControllers) and the envtest integration suite
run under ginkgo --procs, each process with its own envtest API server; the
plain controller tests run apart, so they never wait behind the specs. Python workers run in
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
ENVTEST_BINARY = "./test/integration/envtest/envtest.test"
ENVTEST_PROCS = 3
LABEL_FILTER = "!heavy"
WORKER_SHARDS = 6
# Packages the unit group leaves to their own groups or to the full gate,
# matching make test-only's package filter.
OWN_GROUP = re.compile(r"/internal/(controller|stage)(/|$)|/pkg/git(/|$)|/test/integration/envtest(/|$)")
FULL_GATE_ONLY = re.compile(r"/e2e(/|$)|/test/integration/kind(/|$)")
# The unit group's slowest packages, started first so none of them starts last.
UNIT_FIRST = ("/test/qualification/stagecpu/nativeaudit", "/internal/budget", "/cmd/tide-push",
              "/internal/dispatch/podjob")
UNIT_PROCS = 6
# Each group measured alone on a 6-core, 12-thread Mac: (CPU seconds over wall
# seconds, the cores it keeps busy; wall seconds). Groups start longest first,
# each once the running groups' cores leave room for its own.
MEASURED = {
    "envtest": (3.7, 197),
    "controller-tests": (4.0, 181),
    "stage": (4.2, 176),
    "git": (1.0, 147),
    "controller-specs": (4.2, 139),
    "unit": (2.0, 262),
    "web": (2.4, 112),
    **{f"worker-{n}": (1.0, 45) for n in range(1, WORKER_SHARDS + 1)},
    "vet": (1.3, 12),
}
COSTS = {name: cores for name, (cores, _) in MEASURED.items()}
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


def go_packages(listed):
    """Split go list ./... output into the unit group's packages; fail closed on
    a package no group would run."""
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
        ("controller-tests", "go", ROOT, [*go, "./internal/controller", "-skip",
                                          skip(GINKGO_TEST, *FULL_GATE_TESTS["controller-tests"])]),
        ("stage", "go", ROOT, [*go, "./internal/stage/...", "-skip", skip(*FULL_GATE_TESTS["stage"])]),
        ("unit", "go", ROOT, [*go, f"-p={UNIT_PROCS}", "-short", "-skip", skip(*FULL_GATE_TESTS["unit"]), *unit]),
    ]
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
    return sorted(result, key=lambda group: -MEASURED[group[0]][1])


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
                        [timeout, runner.WATCHDOG, str(ginkgo), "build", str(Path(CONTROLLER_BINARY).parent),
             str(Path(ENVTEST_BINARY).parent)]):
            if subprocess.run(command, cwd=ROOT, env=env, stdout=out, stderr=subprocess.STDOUT).returncode:
                tail = log.read_text(errors="replace").strip().splitlines()[-20:]
                print("build: FAIL\n  " + "\n  ".join(tail), flush=True)
                return None
    print(f"build: PASS\n  elapsed: {time.monotonic() - start:.1f}s", flush=True)
    return ginkgo


def main():
    timeout, python, npm = runner.prerequisites("test-fast")
    cpus = int(os.environ.get("TEST_FAST_CPUS") or OVERSUBSCRIPTION * (os.cpu_count() or 1))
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
