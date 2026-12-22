"""Offline checks for the pre-live gate's selection and summaries."""

from pathlib import Path
import re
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

    def test_watchdog(self):
        ok, details = self.summary("vitest", "", 124)
        self.assertFalse(ok)
        self.assertIn("TIMEOUT", details)


if __name__ == "__main__":
    unittest.main()
