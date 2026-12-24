"""Offline checks for the default test loop's groups and tiering."""

import argparse
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

if __package__:
    from . import check_test_tiers as tiers, run_driver_tests as drivers, run_int_fast as integration, run_prelive
    from . import run_test_fast as fast
else:
    import check_test_tiers as tiers
    import run_driver_tests as drivers
    import run_int_fast as integration
    import run_prelive
    import run_test_fast as fast

MODULE = "github.com/jsquirrelz/tide/"
LISTED = [MODULE + p for p in ("api/v1alpha3", "cmd/manager", "internal/budget", "internal/controller",
                               "internal/stage", "pkg/git", "pkg/gitfake", "test/e2e",
                               "test/integration/envtest", "test/integration/kind")]


UNITS = (["hot-package"], ["base-package"])


def selected(fail_fast=False):
    return fast.groups("timeout", "python", "npm", "ginkgo", Path("/logs"), UNITS, fail_fast)


def steps():
    return fast.steps("timeout", Path("/logs"), ["unit-package"], 4)


def by_name(fail_fast=False):
    return {name: command for name, _, _, command in selected(fail_fast)}


class Packages(unittest.TestCase):
    DEPS = {MODULE + "cmd/manager": [MODULE + "internal/controller", MODULE + "api/v1alpha3"],
            MODULE + "internal/budget": [MODULE + "internal/stage"],
            MODULE + "pkg/gitfake": [MODULE + "internal/stagefake"],
            MODULE + "api/v1alpha3": []}

    def test_unit_matches_test_only_and_leaves_owned_and_full_gate_packages_out(self):
        hot, base = fast.go_packages(LISTED, self.DEPS)
        # The slowest unit packages start first; only tests importing a Stage
        # or controller package wait for the shared compile.
        self.assertEqual(hot, [MODULE + p for p in ("internal/budget", "cmd/manager")])
        self.assertEqual(base, [MODULE + p for p in ("api/v1alpha3", "pkg/gitfake")])

    def test_a_missing_owned_package_fails_closed(self):
        with self.assertRaises(SystemExit):
            fast.go_packages([p for p in LISTED if not p.endswith("internal/stage")], self.DEPS)

    def test_test_imports_reads_each_test_binary(self):
        deps = fast.test_imports([MODULE + "pkg/dag"])
        self.assertIn(MODULE + "pkg/dag", deps)
        self.assertNotIn(MODULE + "internal/stage", deps[MODULE + "pkg/dag"])

    def test_makefile_runs_the_loop(self):
        makefile = (fast.ROOT / "Makefile").read_text()
        recipe = re.search(r"^test-fast:[^\n]*\n((?:\t[^\n]*\n)+)", makefile, re.M)
        self.assertIsNotNone(recipe)
        self.assertIn("hack/scripts/run_test_fast.py", recipe.group(1))


class Commands(unittest.TestCase):
    def test_every_argument_is_a_string_even_for_a_built_ginkgo_path(self):
        built = fast.groups("timeout", "python", "npm", Path("/logs/ginkgo"), Path("/logs"), UNITS)
        for name, _, _, command in built:
            for arg in command:
                self.assertIsInstance(arg, str, f"{name}: {arg!r}")


class Controller(unittest.TestCase):
    def declared(self):
        names = set()
        for path in (fast.ROOT / "internal/controller").glob("*_test.go"):
            names.update(re.findall(r"^func (Test\w+)\(t \*testing\.T\)", path.read_text(), re.M))
        return names

    def test_ginkgo_suite_and_plain_tests_split_exactly(self):
        commands = by_name()
        specs, plain = commands["controller-specs"], commands["controller-tests"]
        run = re.compile(next(a for a in specs if a.startswith("-test.run=")).split("=", 1)[1])
        skip = re.compile(plain[plain.index("-skip") + 1])
        names = self.declared()
        self.assertIn(fast.GINKGO_TEST, names)
        for name in names - set(fast.FULL_GATE_TESTS["controller-tests"]):
            self.assertNotEqual(bool(run.search(name)), not skip.search(name), name)
        self.assertEqual({n for n in names if run.search(n)}, {fast.GINKGO_TEST})

    def test_specs_run_in_parallel_processes_without_heavy_or_leader_election(self):
        specs = by_name()["controller-specs"]
        self.assertIn(f"--procs={fast.CONTROLLER_PROCS}", specs)
        self.assertGreater(fast.CONTROLLER_PROCS, 1)
        self.assertIn("--label-filter=!heavy", specs)
        # The prebuilt suite runs from its package directory, where envtest finds config/.
        self.assertIn(fast.CONTROLLER_BINARY, specs)
        self.assertEqual(Path(fast.CONTROLLER_BINARY).parent, Path("internal/controller"))
        self.assertIn("-test.short", specs[specs.index("--"):])
        labels = set()
        for path in (fast.ROOT / "internal/controller").glob("*_test.go"):
            labels.update(re.findall(r'Label\("([^"]+)"', path.read_text()))
        self.assertIn("heavy", labels)

    def test_envtest_suite_runs_prebuilt_in_parallel_processes(self):
        envtest = by_name()["envtest"]
        self.assertIn(f"--procs={fast.ENVTEST_PROCS}", envtest)
        self.assertGreater(fast.ENVTEST_PROCS, 1)
        self.assertIn("--label-filter=envtest && !heavy", envtest)
        self.assertEqual(envtest[-1], fast.ENVTEST_BINARY)
        self.assertEqual(Path(fast.ENVTEST_BINARY).parent, Path("test/integration/envtest"))

    def test_full_gate_tests_exist_and_a_non_short_protocol_target_runs_them(self):
        commands = by_name()
        for group, package in (("stage", "internal/stage"), ("controller-tests", "internal/controller")):
            declared = set()
            for path in (fast.ROOT / package).glob("*_test.go"):
                declared.update(re.findall(r"^func (Test\w+)\(t \*testing\.T\)", path.read_text(), re.M))
            skipped = re.compile(commands[group][commands[group].index("-skip") + 1])
            for name in fast.FULL_GATE_TESTS[group]:
                self.assertIn(name, declared, f"{group}: {name}")
                self.assertTrue(skipped.match(name), name)
        makefile = (fast.ROOT / "Makefile").read_text()
        protocol = re.search(r"^test-stage-protocol:[^\n]*\n\t([^\n]*)", makefile, re.M).group(1)
        self.assertNotIn("-short", protocol)
        financial = re.search(r"^test-financial-protocol:[^\n]*\n\t([^\n]*)", makefile, re.M).group(1)
        self.assertIn("-run '^TestVerificationLoopAccounting'", financial)
        unit = commands["unit"]
        self.assertEqual(unit[unit.index("-skip") + 1], "^(TestVerificationLoopAccounting.*)$")

    def test_fail_fast_reaches_every_runner(self):
        for name, kind, _, command in selected(fail_fast=True):
            flag = {"go": "-failfast", "ginkgo": "--fail-fast", "pytest": "-x"}.get(kind)
            if flag:
                self.assertIn(flag, command, name)


class Groups(unittest.TestCase):
    def test_every_group_has_a_measured_cost_within_a_six_core_host(self):
        names = [name for name, *_ in selected()] + [name for name, *_ in steps()]
        self.assertEqual(len(names), len(set(names)))
        self.assertEqual(set(names), set(fast.MEASURED))
        self.assertTrue(all(1 <= fast.COSTS[name] <= 6 for name in names))

    def test_groups_start_longest_measured_wall_first(self):
        walls = [fast.MEASURED[name][1] for name, *_ in selected()]
        self.assertEqual(walls, sorted(walls, reverse=True))

    def test_only_go_and_ginkgo_groups_wait_for_the_build(self):
        built = {name for name, *_ in steps()}
        waiting = {name for name, *_ in selected() if fast.NEEDS.get(name)}
        for name in waiting:
            self.assertLessEqual(set(fast.NEEDS[name]), built, name)
        self.assertEqual(waiting, {"unit", "stage", "controller-tests", "vet", "controller-specs", "envtest"})
        self.assertEqual(set(fast.NEEDS["controller-specs"]), {"ginkgo-cli", "controller-suite"})
        self.assertEqual(set(fast.NEEDS["envtest"]), {"ginkgo-cli", "envtest-suite"})

    def test_groups_yield_to_the_build_steps(self):
        for name, _, _, command in selected():
            self.assertEqual(command[:3], ["nice", "-n", str(fast.NICE)], name)
        for name, _, _, command in steps():
            self.assertNotIn("nice", command, name)

    def test_suites_link_where_ginkgo_runs_them(self):
        commands = {name: command for name, _, _, command in steps()}
        self.assertIn(fast.CONTROLLER_BINARY, commands["controller-suite"])
        self.assertIn(fast.ENVTEST_BINARY, commands["envtest-suite"])
        self.assertIn("./internal/controller", commands["controller-suite"])
        for name in ("controller-suite", "envtest-suite"):
            self.assertIn("-ldflags=-w", commands[name], name)
        for name, kind, _, command in selected():
            if kind == "go":
                self.assertIn("-ldflags=-w", command, name)

    def test_a_chosen_group_brings_only_the_steps_it_needs(self):
        def names(only):
            return [name for name, *_ in fast.with_steps(run_prelive.choose(selected(), only, "test-fast"), steps())]
        self.assertEqual(names(["worker"])[:1], ["worker-1"])
        self.assertEqual(names(["envtest"]), ["ginkgo-cli", "compile", "envtest-suite", "envtest"])
        self.assertEqual(names(["git"]), ["git"])
        self.assertEqual(names(["unit"]), ["compile", "unit", "unit-base"])
        everything = names([])
        self.assertEqual(everything[:4], [name for name, *_ in steps()])

    def test_workers_shard_the_whole_verifier_suite(self):
        shards = [command for name, command in by_name().items() if name.startswith("worker-")]
        self.assertEqual(len(shards), fast.WORKER_SHARDS)
        ids = [arg for command in shards for arg in command if "::" in arg]
        self.assertEqual(len(ids), len(set(ids)))
        self.assertEqual({i.split("::")[0] for i in ids}, set(fast.verifier_tests()))
        self.assertIn("verifier/tests/test_pricing.py::TestTable", ids)

    def test_no_group_runs_race_or_kind(self):
        for name, _, _, command in selected():
            self.assertNotIn("-race", command, name)
            self.assertFalse(any("integration/kind" in arg for arg in command), name)

    def test_full_gate_targets_still_run_the_excluded_tiers(self):
        makefile = (fast.ROOT / "Makefile").read_text()
        api = re.search(r"^test-controller-api:[^\n]*\n\t([^\n]*)", makefile, re.M).group(1)
        self.assertIn("-test.run '^TestControllers$$'", api)
        self.assertNotIn("-short", api)
        self.assertNotIn("label-filter", api)
        self.assertRegex(makefile, r"(?m)^test-stage-race:")
        self.assertRegex(makefile, r"(?m)^test-int-kind:")



class IntFast(unittest.TestCase):
    """make test-int-fast: the nine TEST-02 targets, concurrently."""

    MAKEFILE = (fast.ROOT / "Makefile").read_text()

    def selected(self):
        return integration.groups("timeout")

    def test_every_target_runs_once_through_its_own_make_recipe(self):
        targets = [command[-1] for _, _, _, command in self.selected()]
        self.assertEqual(sorted(targets), sorted(tiers.TARGETS))
        for name, kind, _, command in self.selected():
            self.assertEqual(command[:2], ["timeout", run_prelive.WATCHDOG], name)
            self.assertEqual(command[2:4], ["make", "--no-print-directory"], name)
            ginkgo = "$(GINKGO) " in tiers.recipe(self.MAKEFILE, command[-1])
            self.assertEqual(kind, "ginkgo" if ginkgo else "go-verbose", name)

    def test_both_parents_run_the_script_and_the_ginkgo_suites_run_in_processes(self):
        for parent in ("test-int-fast", "test-int"):
            self.assertIn("python3 hack/scripts/run_int_fast.py", tiers.recipe(self.MAKEFILE, parent))
        for target in ("test-envtest", "test-controller-api"):
            self.assertIn("$(GINKGO) --procs=$(GINKGO_PROCS) ", tiers.recipe(self.MAKEFILE, target))
        procs = subprocess.run(["make", "-s", "--no-print-directory", "-f", "-", "procs"], cwd=fast.ROOT,
                               input=re.search(r"(?m)^GINKGO_PROCS \?= .*$", self.MAKEFILE).group(0)
                               + "\nprocs:\n\t@echo $(GINKGO_PROCS)\n", capture_output=True, text=True).stdout
        self.assertGreaterEqual(int(procs), 2)
        self.assertEqual(set(integration.GINKGO_GROUPS), {"envtest", "controller-api"})

    def test_the_build_step_covers_every_target_package_and_runs_no_test(self):
        compile_step = dict((name, command) for name, _, _, command in
                            integration.steps("timeout", self.MAKEFILE, 12))["compile"]
        self.assertEqual(compile_step[compile_step.index("-run") + 1], "^$")
        self.assertEqual(set(integration.packages(self.MAKEFILE)),
                         {"./internal/controller/...", "./internal/stage/...", "./pkg/git/...",
                          "./internal/budget/...", "./test/integration/envtest/..."})
        for package in integration.packages(self.MAKEFILE):
            self.assertIn(package, compile_step)

    def test_every_group_waits_for_the_build_and_starts_longest_first(self):
        names = [name for name, *_ in self.selected()]
        needs = integration.needs()
        self.assertEqual(set(needs), set(names))
        self.assertEqual(set(names), set(integration.MEASURED))
        for name in names:
            self.assertIn("compile", needs[name])
            self.assertEqual("ginkgo-cli" in needs[name], name in integration.GINKGO_GROUPS, name)
        self.assertEqual(names[0], "controller-api")
        walls = [integration.MEASURED[name] for name in names]
        self.assertEqual(walls, sorted(walls, reverse=True))
        self.assertEqual(integration.LANES, 3)

    def test_choose_by_prefix(self):
        chosen = {g[0] for g in run_prelive.choose(self.selected(), ["controller"], "test-int-fast")}
        self.assertEqual(chosen, {"controller-stage-protocol", "controller-outcome-protocol",
                                  "controller-outcome-completion", "controller-task-protocol", "controller-api"})


class Drivers(unittest.TestCase):
    def test_drivers_run_apart_from_the_edit_loop(self):
        # Their real children hold deadlines a saturated host exhausts; make test-drivers runs them alone.
        self.assertFalse([name for name in by_name() if name.startswith("scripts-")])
        makefile = (fast.ROOT / "Makefile").read_text()
        self.assertRegex(makefile, r"(?m)^test-drivers:")
        self.assertIn("hack/scripts/run_driver_tests.py", makefile)

    def test_every_driver_directory_and_node_file_runs(self):
        suites = drivers.python_suites()
        stage = {path for path in (fast.ROOT / "scripts").glob("stage-*") if path.is_dir()}
        self.assertLessEqual(stage, set(suites))
        self.assertEqual(suites[-2:], [fast.ROOT / "hack/qualification", fast.ROOT / "hack/scripts"])
        self.assertIn(fast.ROOT / "scripts/stage-workbench-qualification/test/contract.test.mjs", drivers.node_tests())

    def test_a_driver_directory_without_tests_fails_closed(self):
        with tempfile.TemporaryDirectory() as root:
            (Path(root) / "scripts/stage-empty").mkdir(parents=True)
            with mock.patch.object(drivers, "ROOT", Path(root)), self.assertRaises(SystemExit):
                drivers.python_suites()

    def test_a_drivers_git_never_repacks_in_the_background(self):
        # A fetch's detached repack wrote packs while a test removed its repository: "Directory not empty".
        check = ("import subprocess, unittest\n\n\nclass Child(unittest.TestCase):\n    def test_config(self):\n"
                 "        for key, want in (('maintenance.auto', 'false'), ('user.name', 'kept')):\n"
                 "            self.assertEqual(subprocess.check_output(['git', 'config', key], text=True).strip(), want)\n")
        inherited = dict(GIT_CONFIG_COUNT="1", GIT_CONFIG_KEY_0="user.name", GIT_CONFIG_VALUE_0="kept")
        with tempfile.TemporaryDirectory() as root:
            Path(root, "test_child.py").write_text(check)
            done = subprocess.run([sys.executable, "-B", drivers.__file__, f"--directory={root}"], env={**os.environ, **inherited},
                                  capture_output=True, text=True)
        self.assertEqual(done.returncode, 0, done.stderr)

    def test_shards_deal_each_test_once_from_any_offset(self):
        items = list(range(23))
        for offset in range(drivers.SHARDS):
            shards = [drivers.dealt(items, shard, drivers.SHARDS, offset) for shard in range(drivers.SHARDS)]
            self.assertEqual(sorted(sum(shards, [])), items)
            self.assertLessEqual(max(map(len, shards)) - min(map(len, shards)), 1)
            # The offset turns with the directory, so small suites start on different shards.
            self.assertEqual([shard for shard in range(drivers.SHARDS)
                              if drivers.dealt(["only"], shard, drivers.SHARDS, offset)], [offset])

    def test_a_directory_runs_only_its_share_and_fails_on_a_failure_or_no_tests(self):
        def run(source, shard):
            with tempfile.TemporaryDirectory() as directory:
                if source:
                    (Path(directory) / "test_x.py").write_text(source)
                return subprocess.run([sys.executable, "-B", str(fast.ROOT / "hack/scripts/run_driver_tests.py"),
                                       f"--directory={directory}", f"--shard={shard}/2"],
                                      capture_output=True, text=True)
        source = ("import unittest\nclass T(unittest.TestCase):\n"
                  "    def test_a(self): pass\n    def test_b(self): self.fail('b')\n")
        passed, failed = run(source, 1), run(source, 2)
        self.assertEqual((passed.returncode, failed.returncode), (0, 1))
        self.assertIn("1 of 2 tests", passed.stdout)
        self.assertIn("test_b", failed.stderr)
        self.assertEqual(run("", 1).returncode, 1)

    def test_shard_argument_is_bounded(self):
        self.assertEqual(drivers.shard_argument("2/5"), (1, 5))
        for value in ("0/5", "6/5", "x"):
            with self.assertRaises(argparse.ArgumentTypeError):
                drivers.shard_argument(value)


class Shared(unittest.TestCase):
    def test_choose_by_name_or_prefix(self):
        groups = selected()
        self.assertEqual({g[0] for g in run_prelive.choose(groups, ["controller"], "test-fast")},
                         {"controller-specs", "controller-tests"})
        self.assertEqual(len(run_prelive.choose(groups, ["worker"], "test-fast")), fast.WORKER_SHARDS)
        with self.assertRaises(SystemExit):
            run_prelive.choose(groups, ["nope"], "test-fast")


if __name__ == "__main__":
    unittest.main()
