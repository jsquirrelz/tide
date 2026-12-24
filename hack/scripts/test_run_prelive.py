"""Offline checks for the pre-live gate's selection and summaries."""

import contextlib
import io
import json
import os
from pathlib import Path
import re
import sys
import tempfile
import unittest

if __package__:
    from . import run_prelive
else:
    import run_prelive


class Selection(unittest.TestCase):
    def test_every_listed_file_contributes_its_tests(self):
        for directory, files in [("internal/controller", run_prelive.CONTROLLER_FILES),
                                 ("internal/stage", run_prelive.STAGE_FILES)]:
            names = run_prelive.test_names(run_prelive.ROOT / directory, files)
            selector = re.compile(run_prelive.run_selector(names))
            for name in files:
                declared = re.findall(r"^func (Test\w+)\(t \*testing\.T\)",
                                      (run_prelive.ROOT / directory / name).read_text(), re.M)
                self.assertTrue(declared, name)
                self.assertTrue(all(selector.match(test) for test in declared), name)
            self.assertIsNone(selector.match(names[0] + "Suffix"))

    def test_missing_or_testless_file_fails_closed(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "helpers_test.go").write_text("package x\n\nfunc helper() {}\n")
            original = run_prelive.ROOT
            run_prelive.ROOT = root
            try:
                for name in ("absent_test.go", "helpers_test.go"):
                    with self.assertRaises(SystemExit):
                        run_prelive.test_names(root, (name,))
            finally:
                run_prelive.ROOT = original

    def test_worker_shards_cover_each_test_once(self):
        shards = run_prelive.shards(run_prelive.WORKER_TESTS, run_prelive.WORKER_SHARDS)
        flat = [test for shard in shards for test in shard]
        self.assertEqual(len(flat), len(set(flat)))
        self.assertEqual({test.split("::")[0] for test in flat}, set(run_prelive.WORKER_TESTS))
        for test in run_prelive.WORKER_TESTS:
            declared = re.findall(r"^def (test_\w+)\(", (run_prelive.ROOT / "cmd/tide-langgraph-verifier" / test).read_text(), re.M)
            self.assertEqual(sorted(t.split("::")[1] for t in flat if t.startswith(test + "::")), sorted(declared))
        self.assertEqual(len(shards), run_prelive.WORKER_SHARDS)

    def test_shards_keep_test_classes_whole(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            tests = root / "cmd/tide-langgraph-verifier/verifier/tests"
            tests.mkdir(parents=True)
            (tests / "test_mixed.py").write_text(
                "def test_a():\n    pass\n\nclass TestB:\n    def test_b(self):\n        pass\n\n"
                "async def test_c():\n    pass\n\ndef helper():\n    pass\n")
            original = run_prelive.ROOT
            run_prelive.ROOT = root
            try:
                flat = [t for shard in run_prelive.shards(["verifier/tests/test_mixed.py"], 6) for t in shard]
            finally:
                run_prelive.ROOT = original
        self.assertEqual(sorted(flat), ["verifier/tests/test_mixed.py::" + n for n in ("TestB", "test_a", "test_c")])

    def test_envtest_labels_exist(self):
        labels = set()
        for path in (run_prelive.ROOT / "internal/controller").glob("*_test.go"):
            labels.update(re.findall(r'Label\(([^)]*)\)', path.read_text()))
        declared = {label for group in labels for label in re.findall(r'"([^"]+)"', group)}
        self.assertLessEqual(set(run_prelive.ENVTEST_LABELS), declared)


class ToolSummary(unittest.TestCase):
    def summary(self, kind, text, code):
        with tempfile.TemporaryDirectory() as directory:
            log = Path(directory) / "tool.log"
            log.write_text(text)
            return run_prelive.summarize_tool(kind, log, code)

    def test_pytest(self):
        self.assertTrue(self.summary("pytest", "....\n4 passed in 1.0s\n", 0)[0])
        ok, details = self.summary("pytest", "FAILED verifier/tests/a.py::test_x - boom\n1 failed, 3 passed\n", 1)
        self.assertFalse(ok)
        self.assertIn("verifier/tests/a.py::test_x", details)
        self.assertFalse(self.summary("pytest", "no tests ran\n", 5)[0])

    def test_vitest(self):
        self.assertTrue(self.summary("vitest", " Test Files  2 passed (2)\n      Tests  9 passed (9)\n", 0)[0])
        ok, details = self.summary("vitest", " FAIL  src/lib/sse.test.ts > shared streams\n      Tests  1 failed | 8 passed (9)\n", 1)
        self.assertFalse(ok)
        self.assertIn("src/lib/sse.test.ts > shared streams", details)

    def test_ginkgo(self):
        passed = "Ran 50 of 484 Specs in 97.2 seconds\nSUCCESS! -- 50 Passed | 0 Failed\n"
        self.assertTrue(self.summary("ginkgo", passed, 0)[0])
        failed = ("  [TIMEDOUT] in [It] - stage_root_intent_test.go:310 @ 12/20/26\n"
                  "Summarizing 1 Failure:\n"
                  "  [TIMEDOUT] Default root [It] handles Stage quality tournament [envtest]\n"
                  "  stage_root_intent_test.go:310\n\nRan 50 of 484 Specs in 697.2 seconds\n"
                  "FAIL! - Suite Timeout Elapsed -- 49 Passed | 1 Failed\n")
        ok, details = self.summary("ginkgo", failed, 1)
        self.assertFalse(ok)
        self.assertIn("failed: Default root [It] handles Stage quality tournament [envtest]\n", details + "\n")
        self.assertIn("Ran 50 of 484 Specs", details)
        self.assertFalse(self.summary("ginkgo", "Ran 0 of 484 Specs\nSUCCESS!\n", 0)[0])
        colored = "\x1b[38;5;10m\x1b[1mRan 50 of 484 Specs in 97.2 seconds\x1b[0m\n\x1b[38;5;10m\x1b[1mSUCCESS!\x1b[0m\n"
        self.assertTrue(self.summary("ginkgo", colored, 0)[0])

    def test_go_verbose(self):
        passed = "=== RUN   TestStage\n--- PASS: TestStage (0.1s)\nPASS\nok  \tgithub.com/x/stage\t9.1s\n"
        ok, details = self.summary("go-verbose", passed, 0)
        self.assertTrue(ok)
        self.assertIn("ok  \tgithub.com/x/stage\t9.1s", details)
        failed = "    --- FAIL: TestStage/cut (0.1s)\n--- FAIL: TestStage (0.1s)\nFAIL\nFAIL\tgithub.com/x/stage\t9.1s\n"
        ok, details = self.summary("go-verbose", failed, 2)
        self.assertFalse(ok)
        self.assertIn("failed: TestStage/cut, TestStage", details)
        # A selector that matches nothing, or a make failure before go test, fails closed.
        self.assertFalse(self.summary("go-verbose", "ok  \tgithub.com/x/stage\t0.1s [no tests to run]\n", 0)[0])
        self.assertFalse(self.summary("go-verbose", "make: *** No rule to make target\n", 2)[0])

    def test_command(self):
        self.assertTrue(self.summary("command", "", 0)[0])
        self.assertFalse(self.summary("command", "vet: x.go:1: bad\n", 1)[0])

    def test_watchdog(self):
        ok, details = self.summary("vitest", "", 124)
        self.assertFalse(ok)
        self.assertIn("TIMEOUT", details)


class Runner(unittest.TestCase):
    """The concurrent runner, driven by short local commands."""

    def run_groups(self, groups, budget, costs, needs=None):
        script = ("import sys, time; print(time.time(), flush=True); time.sleep(0.3); "
                  "print(time.time(), flush=True); sys.exit(int(sys.argv[1]))")
        selected = [(name, "command", Path.cwd(), [sys.executable, "-c", script, str(code)])
                    for name, code in groups]
        with tempfile.TemporaryDirectory() as directory, contextlib.redirect_stdout(io.StringIO()) as out:
            code = run_prelive.run("gate", selected, Path(directory), dict(os.environ), budget=budget, costs=costs,
                                   needs=needs)
            spans = {name: tuple(map(float, (Path(directory) / f"{name}.log").read_text().split()))
                     for name, _ in groups if (Path(directory) / f"{name}.log").read_text()}
            summary = json.loads((Path(directory) / "summary.json").read_text())
        return code, spans, summary, out.getvalue()

    def peak(self, spans, costs):
        return max(sum(costs.get(other, 1) for other, (start, end) in spans.items() if start <= at < end)
                   for at, _ in spans.values())

    def test_budget_bounds_concurrent_cost(self):
        costs = {"a": 2, "b": 1, "c": 1, "d": 2}
        code, spans, summary, out = self.run_groups([(n, 0) for n in "abcd"], 3, costs)
        self.assertEqual(code, 0)
        self.assertLessEqual(self.peak(spans, costs), 3)
        self.assertEqual(set(summary["groupSeconds"]), set("abcd"))
        self.assertEqual(set(summary["groupCPUSeconds"]), set("abcd"))
        self.assertTrue(summary["pass"])
        self.assertRegex(out, r"gate: PASS wall=\d+\.\ds")
        self.assertRegex(out, r"(?m)^  elapsed: \d+\.\ds")

    def test_waiting_groups_start_in_listed_order(self):
        # With room for one group at a time, each starts after the one listed before it.
        names = ["first", "second", "third", "fourth"]
        code, spans, _, _ = self.run_groups([(n, 0) for n in names], 1, {})
        self.assertEqual(code, 0)
        self.assertEqual(sorted(names, key=lambda n: spans[n][0]), names)

    def test_group_over_budget_runs_alone(self):
        costs = {"big": 8}
        code, spans, _, _ = self.run_groups([("big", 0), ("small", 0)], 2, costs)
        self.assertEqual(code, 0)
        (big_start, big_end), (small_start, small_end) = spans["big"], spans["small"]
        self.assertTrue(small_start >= big_end or big_start >= small_end)

    def test_a_group_waits_for_its_needs_while_others_start(self):
        # "free" needs nothing and is listed after the waiting group, yet starts at once.
        needs = {"test": ("build",)}
        code, spans, _, _ = self.run_groups([("build", 0), ("test", 0), ("free", 0)], 8, {}, needs)
        self.assertEqual(code, 0)
        self.assertGreaterEqual(spans["test"][0], spans["build"][1])
        self.assertLess(spans["free"][0], spans["build"][1])

    def test_a_failed_need_fails_the_gate_and_never_starts_its_dependants(self):
        needs = {"test": ("build",)}
        code, spans, summary, out = self.run_groups([("build", 1), ("test", 0)], None, {}, needs)
        self.assertEqual(code, 1)
        self.assertFalse(summary["pass"])
        self.assertNotIn("test", spans)
        self.assertIn("build: FAIL exit=1", out)

    def test_stop_tolerates_a_group_that_refuses_signals_after_exit(self):
        processes = run_prelive.Processes()
        process = processes.start("done", [sys.executable, "-c", "pass"])
        process.wait()
        original = run_prelive.os.killpg

        def refuse(pgid, sig):
            raise PermissionError(1, "Operation not permitted")

        run_prelive.os.killpg = refuse
        try:
            processes.stop()
        finally:
            run_prelive.os.killpg = original
        self.assertTrue(processes.stopped)

    def test_any_failed_group_fails_the_gate(self):
        code, _, summary, out = self.run_groups([("good", 0), ("bad", 1)], None, {})
        self.assertEqual(code, 1)
        self.assertFalse(summary["pass"])
        self.assertIn("bad: FAIL exit=1", out)


if __name__ == "__main__":
    unittest.main()
