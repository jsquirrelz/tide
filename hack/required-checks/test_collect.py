import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import collect


class Collector(unittest.TestCase):
    def test_exact_pin_and_owner(self):
        spec = dict(owner="task/a", id="test", criterion="coverage", platform="linux/amd64",
                    testSHA256=collect.run.sha(b"test"))
        raw = json.dumps(spec).encode()
        digest = collect.run.sha(raw)
        pin = dict(path=".tide/required/test.json", commit="a"*40, sha256=digest)
        plan = dict(acceptance=[dict(id="coverage", checkRefs=[pin])])
        with patch.object(collect.run, "command", side_effect=lambda *a: b"12" if "-s" in a else raw), \
                patch.object(collect, "retained", return_value=True) as prior, \
                patch.object(collect.subprocess, "run") as runner, tempfile.TemporaryDirectory() as home:
            trusted = Path(home)
            collect.collect(plan, "task/b", "a"*40, trusted)
            with self.assertRaises(FileNotFoundError):
                collect.collect(plan, "stage", "a"*40, trusted)
            (trusted / (digest + ".py")).write_bytes(b"test")
            collect.collect(plan, "task/a", "a"*40, trusted)
            runner.assert_not_called()
            with patch.object(collect, "request_review") as request:
                with self.assertRaises(ValueError):
                    collect.collect(plan, "task/b", "a"*40, trusted, "f"*64)
                request.assert_not_called()
                collect.collect(plan, "task/a", "a"*40, trusted, "f"*64)
                request.assert_called_once_with("f"*64, "a"*40)
            prior.return_value = False
            collect.collect(plan, "stage", "b"*40, trusted)
            runner.assert_called_once()
            self.assertIn("b"*40, runner.call_args.args[0])
            pin["sha256"] = "c"*64
            with self.assertRaises(ValueError):
                collect.collect(plan, "stage", "b"*40, trusted)
