"""Offline checks for the retained Go event stream summaries."""

import json
from pathlib import Path
import tempfile
import unittest

if __package__:
    from .run_stage_race import (GIB, GO_CACHE_VOLUME, GO_MOD_VOLUME, STAGE_IMAGE, go_test_command, groups,
                                 memory_plan, parse_size, summarize, watchdog_seconds)
else:
    from run_stage_race import (GIB, GO_CACHE_VOLUME, GO_MOD_VOLUME, STAGE_IMAGE, go_test_command, groups,
                                memory_plan, parse_size, summarize, watchdog_seconds)

ROOT = Path(__file__).resolve().parents[2]


class RaceSummary(unittest.TestCase):
    def summary(self, events, code=0, suffix=""):
        with tempfile.TemporaryDirectory() as directory:
            log = Path(directory) / "stage.jsonl"
            stderr = Path(directory) / "stage.stderr"
            stderr.write_text("")
            log.write_text("".join(json.dumps(e) + "\n" for e in events) + suffix)
            return summarize(log, stderr, code, 3300)

    def test_reports_assertion_after_controller_runtime_stack(self):
        case = "TestStageOutcome/expired"
        ok, details = self.summary([
            {"Action": "output", "Test": case, "Output": "> runtime/debug/stack.go:26 +0x68"},
            {"Action": "output", "Test": "TestOther", "Output": "other_test.go:3: progress"},
            {"Action": "output", "Test": case, "Output": "    outcome_test.go:107: insufficient grace"},
            {"Action": "fail", "Test": case},
            {"Action": "fail", "Test": "TestStageOutcome"},
        ], 1)
        self.assertFalse(ok)
        self.assertIn(f"first error: {case} outcome_test.go:107: insufficient grace", details)
        self.assertIn("failures=1", details)

    def test_requires_completed_package_and_runnable_test(self):
        passed = {"Action": "pass", "Test": "TestStage"}
        skipped = {"Action": "skip", "Test": "TestOptional"}
        complete = {"Action": "pass"}
        for events, status in [([passed], "INCOMPLETE"), ([skipped, complete], "ALL SKIPPED"),
                               ([complete], "NO TESTS")]:
            ok, details = self.summary(events)
            self.assertFalse(ok)
            self.assertTrue(details.startswith(status), details)
        ok, details = self.summary([passed, skipped, complete])
        self.assertTrue(ok)
        self.assertIn("TestOptional", details)

    def test_distinguishes_both_watchdogs_and_truncated_log(self):
        ok, details = self.summary([{"Action": "output", "Output": "panic: test timed out after 20m"}], 1)
        self.assertFalse(ok)
        self.assertIn("TIMEOUT (Go test)", details)
        ok, details = self.summary([], 124, '{"Time":')
        self.assertFalse(ok)
        self.assertIn("TIMEOUT (3300s watchdog)", details)
        self.assertIn("invalid Go test event on line 1", details)


class StageContainer(unittest.TestCase):
    def test_image_is_the_shipping_go_builder(self):
        builder = next(line for line in (ROOT / "Dockerfile").read_text().splitlines()
                       if line.startswith("FROM") and " AS builder" in line)
        self.assertIn(STAGE_IMAGE, builder)
        self.assertRegex(STAGE_IMAGE, r"@sha256:[0-9a-f]{64}$")

    flags = ["-race", "-count=1", "-v", "-json", "-timeout=20m"]

    def command(self, name, host=False, **memory):
        _, args, extra = next(g for g in groups(12) if g[0] == name)
        return go_test_command("/usr/bin/timeout", self.flags, args, Path("/repo"), "/mod", "stage-race-x", 12,
                               extra, host=host, **memory)

    def test_runs_the_same_suite_offline_against_a_read_only_tree(self):
        flags = self.flags
        command, env = self.command("stage")
        self.assertEqual(env, {})
        joined = " ".join(command)
        self.assertEqual(command[:3], ["docker", "run", "--rm"])
        for part in ["--name stage-race-x", "--platform linux/amd64", "--network none", "--cpus 12",
                     "-v /repo:/src:ro", "-v /mod:/mod:ro", f"-v {GO_CACHE_VOLUME}:/gocache",
                     f"-v {GO_MOD_VOLUME}:/gomod", "GOMAXPROCS=12", "GOFLAGS=-p=12 -mod=readonly",
                     "GOCACHE=/gocache", "GOMODCACHE=/gomod", "GOPROXY=file:///mod/cache/download",
                     "GOTOOLCHAIN=local", STAGE_IMAGE]:
            self.assertIn(part, joined)
        self.assertEqual(command[-14:], ["timeout", "2400s", "sh", "-c", 'go mod download && exec "$@"', "sh",
                                         "go", "test", *flags, "./internal/stage/..."])
        self.assertNotIn("/usr/bin/timeout", command)

    def test_watchdog_bounds_the_go_timeout_and_a_cold_build(self):
        self.assertEqual(watchdog_seconds(["-race", "-timeout=20m"]), 2400)
        self.assertEqual(watchdog_seconds(["-timeout=1h2m3s"]), 3723 + 1200)
        with self.assertRaises(ValueError):
            watchdog_seconds(["-timeout=1.5m"])

    def test_controller_group_runs_in_the_same_container_without_envtest(self):
        command, env = self.command("controller")
        self.assertEqual(env, {})
        joined = " ".join(command)
        for part in ["--platform linux/amd64", "--network none", "--memory 4096m", "-v /repo:/src:ro",
                     "GOGC=250", STAGE_IMAGE]:
            self.assertIn(part, joined)
        self.assertNotIn("KUBEBUILDER_ASSETS", joined)
        self.assertEqual(command[-11:], ["go", "test", *self.flags, "-parallel=12", "./internal/controller/...",
                                         "-run", "^Test(Stage|Native)"])

    def test_concurrent_groups_take_their_memory_share(self):
        command, _ = self.command("stage", memory=2560 << 20)
        self.assertIn("--memory 2560m", " ".join(command))

    def test_host_mode_keeps_the_local_commands(self):
        command, env = self.command("stage", host=True)
        self.assertEqual(command, ["/usr/bin/timeout", "2400s", "go", "test", *self.flags, "./internal/stage/..."])
        self.assertEqual(env, {"GOMAXPROCS": "12", "GOFLAGS": "-p=12"})
        command, env = self.command("controller", host=True)
        self.assertEqual(command[:4], ["/usr/bin/timeout", "2400s", "go", "test"])
        self.assertNotIn("docker", command)
        self.assertEqual(env, {"GOMAXPROCS": "12", "GOFLAGS": "-p=12", "GOGC": "250"})



class MemoryPlan(unittest.TestCase):
    def test_parses_docker_stats_sizes(self):
        self.assertEqual(parse_size("336.1MiB "), int(336.1 * (1 << 20)))
        self.assertEqual(parse_size("1.095GiB"), int(1.095 * GIB))
        self.assertEqual(parse_size("0B"), 0)
        with self.assertRaises(ValueError):
            parse_size("--")

    def test_splits_free_memory_between_the_groups(self):
        # The reference VM: 7.65 GiB, about 2.2 GiB held by other containers.
        concurrent, share, reason = memory_plan(int(7.65 * GIB), int(2.2 * GIB))
        self.assertTrue(concurrent)
        self.assertEqual(share, int(7.65 * GIB - 2.2 * GIB - GIB // 2) // 2)
        self.assertIn("at once", reason)
        self.assertLessEqual(2 * share + int(2.2 * GIB), int(7.65 * GIB))

    def test_caps_each_group_at_the_serial_limit(self):
        self.assertEqual(memory_plan(32 * GIB, 0), (True, 4 * GIB, "running the groups at once with 4.0 GiB "
                                                                  "each (31.5 GiB free of 32.0 GiB)"))

    def test_falls_back_to_serial_when_the_groups_do_not_fit(self):
        concurrent, share, reason = memory_plan(int(7.65 * GIB), int(3.5 * GIB))
        self.assertFalse(concurrent)
        self.assertEqual(share, 4 * GIB)
        self.assertIn("serially", reason)
        self.assertIn("under 2.0 GiB per group", reason)


if __name__ == "__main__":
    unittest.main()
