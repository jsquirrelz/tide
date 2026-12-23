"""Run the nine TEST-02 groups of make test-int-fast concurrently.

Each group is its own make target (check_test_tiers.TARGETS), so CI's matrix
jobs and this run execute the same commands and the tier audit keeps reading
one set of selectors. One build step first runs go test over every TEST-02
package with a selector that matches no test: it compiles, vets and links each
package once, so the groups, several of which share the controller package,
reuse its cache instead of compiling the same packages side by side. The
ginkgo-cli step builds the CLI that the envtest and controller API suites run
under, each in GINKGO_PROCS processes with its own envtest API server. Test
binaries link without DWARF: on macOS a cgo link otherwise runs dsymutil for
every large binary.

The controller API suite, the longest group, starts first and the others
follow it, longest measured wall first: at most three groups run at once
(INT_FAST_LANES overrides it). Every group prints its wall time and CPU
seconds, the run prints the total, and the exit status is the gate; a failed
group never stops the others. Measured on a 6-core, 12-thread Mac whose Docker
VM and other work hold several cores: run serially the groups took 1,203 s,
two at a time 590 s and three at a time 449 s on a quiet host.
Rejected: starting every group at once within twice the logical CPUs, as make
test-fast does, which took 758 to 835 s with load averages over 300 and an
envtest API server that failed to start in time; and running the shared
controller selectors as one go test, which would merge four CI groups whose
watchdogs and failure reports are separate.

Name groups (target names without test-, or their prefix such as controller)
to run only those.
"""

import os
import re
import shutil
import sys
import time

if __package__:
    from . import check_test_tiers as tiers, run_prelive as runner
else:
    import check_test_tiers as tiers
    import run_prelive as runner

ROOT = runner.ROOT
LINK_FLAGS = "-ldflags=-w"
# Groups whose target runs a Ginkgo suite under the ginkgo CLI.
GINKGO_GROUPS = ("envtest", "controller-api")
# Each group's wall seconds alone on a 6-core, 12-thread Mac, the Ginkgo suites
# in six processes; groups start longest first.
MEASURED = {
    "controller-api": 278,
    "stage-protocol": 98,
    "envtest": 90,
    "native-git-protocol": 54,
    "controller-outcome-completion": 29,
    "controller-outcome-protocol": 27,
    "controller-stage-protocol": 25,
    "financial-protocol": 12,
    "controller-task-protocol": 9,
}
LANES = 3


def group_name(target):
    return target.removeprefix("test-")


def needs():
    return {group_name(target): ("compile", "ginkgo-cli") if group_name(target) in GINKGO_GROUPS else ("compile",)
            for target in tiers.TARGETS}


def packages(makefile):
    """Every package pattern a TEST-02 target tests, read from its recipe."""
    found = []
    for target in tiers.TARGETS:
        for package in re.findall(r"\./([A-Za-z0-9_/]+)/\.\.\.", tiers.recipe(makefile, target)):
            if f"./{package}/..." not in found:
                found.append(f"./{package}/...")
    return found


def groups(timeout):
    watchdog = [timeout, runner.WATCHDOG]
    result = [(group_name(target), "ginkgo" if group_name(target) in GINKGO_GROUPS else "go-verbose", ROOT,
               [*watchdog, "make", "--no-print-directory", target]) for target in tiers.TARGETS]
    return sorted(result, key=lambda group: -MEASURED[group[0]])


def steps(timeout, makefile, cpus):
    watchdog = [timeout, runner.WATCHDOG]
    return [
        ("ginkgo-cli", "command", ROOT, [*watchdog, "go", "run", "github.com/onsi/ginkgo/v2/ginkgo", "version"]),
        ("compile", "command", ROOT, [*watchdog, "go", "test", f"-p={cpus}", "-count=1", "-run", "^$",
                                      *packages(makefile)]),
    ]


def main():
    timeout = shutil.which("timeout") or shutil.which("gtimeout")
    if not timeout:
        raise SystemExit("Install GNU timeout or gtimeout to run make test-int-fast.")
    lanes = int(os.environ.get("INT_FAST_LANES") or LANES)
    if lanes < 1:
        raise SystemExit("INT_FAST_LANES must be at least 1.")
    directory = runner.log_directory("int-fast-")
    env = {**os.environ, "GOFLAGS": os.environ.get("GOFLAGS", f"-p=4 {LINK_FLAGS}")}
    start = time.monotonic()
    chosen = runner.choose(groups(timeout), [name for name in sys.argv[1:] if not name.startswith("-")],
                           "test-int-fast")
    selected = [*steps(timeout, (ROOT / "Makefile").read_text(), os.cpu_count() or 1), *chosen]
    print(f"Lanes: {lanes}", flush=True)
    runner.announce(selected)
    code = runner.run("test-int-fast groups", selected, directory, env, budget=lanes, needs=needs())
    print(f"test-int-fast: {'PASS' if code == 0 else 'FAIL'} total={time.monotonic() - start:.1f}s", flush=True)
    return code


if __name__ == "__main__":
    sys.exit(main())
