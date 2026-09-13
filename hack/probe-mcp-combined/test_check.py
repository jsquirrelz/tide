from pathlib import Path
import subprocess
import tempfile
import unittest
from check import (verify, read_artifact, tasks_complete, one_authorized_forward, imported_image_digest,
                   artifact_task, structural_results)


class StructuralResultTests(unittest.TestCase):
    def test_valid_documentation_results_pass(self):
        text = '{"results": [{"title": "Concepts", "contentUrl": "https://learn.microsoft.com/x"}]}'
        self.assertEqual(len(structural_results(text)), 1)

    def test_empty_missing_or_offsite_results_raise(self):
        for text in ('{"results": []}', '{}',
                     '{"results": [{"title": "", "contentUrl": "https://learn.microsoft.com/x"}]}',
                     '{"results": [{"title": "T", "contentUrl": "https://attacker.invalid/x"}]}'):
            with self.assertRaises(AssertionError):
                structural_results(text)


class ImageIdentityTests(unittest.TestCase):
    def test_exact_imported_manifest_digest(self):
        digest = "sha256:" + "a" * 64
        listing = "REF TYPE DIGEST SIZE PLATFORMS LABELS\nfixture:local application/vnd.oci.image.manifest.v1+json " + digest + " 1MiB linux/amd64 -\n"
        self.assertEqual(imported_image_digest(listing, "fixture:local"), digest)
        for invalid in ("", listing.replace("REF TYPE DIGEST", "unexpected"), listing.replace(digest, "invalid"), listing + listing.splitlines()[1]):
            with self.assertRaises(AssertionError):
                imported_image_digest(invalid, "fixture:local")
        with self.assertRaises(AssertionError):
            imported_image_digest(listing, "other:local")


class CompletionTests(unittest.TestCase):
    def test_artifact_selection_rejects_missing_or_ambiguous_contracts(self):
        leaf = {"spec": {"declaredOutputPaths": ["result.txt"], "verification": {"phase": "Locked"}}}
        self.assertIs(artifact_task([{"spec": {"tidepool": {"rung": "plan"}}}, leaf]), leaf)
        for tasks in ([], [{"spec": {"declaredOutputPaths": ["result.txt"]}}], [leaf, leaf]):
            with self.assertRaises(AssertionError):
                artifact_task(tasks)

    def test_missing_or_running_task_does_not_complete(self):
        self.assertFalse(tasks_complete([]))
        self.assertFalse(tasks_complete([{"status": {"phase": "Running"}}]))

    def test_terminal_failure_does_not_wait_for_success_timeout(self):
        with self.assertRaisesRegex(AssertionError, "OutputPathsViolation"):
            tasks_complete([{"metadata": {"name": "fixture"}, "status": {"phase": "Failed",
                "conditions": [{"type": "Failed", "status": "True", "reason": "OutputPathsViolation"}]}}])

    def test_all_tasks_must_succeed(self):
        self.assertTrue(tasks_complete([{"status": {"phase": "Succeeded"}}]))
        self.assertFalse(tasks_complete([{"status": {"phase": "Succeeded"}}, {"status": {"phase": "Running"}}]))


class ForwardEvidenceTests(unittest.TestCase):
    def call(self, **params):
        return {"method": "tools/call", "mode": "alpha", "params": {"name": "read", "arguments": {"key": "combined"}, **params}}

    def test_empty_sdk_metadata_is_allowed(self):
        self.assertTrue(one_authorized_forward([self.call()]))
        self.assertTrue(one_authorized_forward([self.call(_meta={})]))

    def test_scope_mutation_and_duplicate_forward_fail(self):
        for call in (self.call(_meta={"scope": "other"}), self.call(_meta=None),
                     self.call(arguments={"key": "other"}), self.call(name="forbidden"),
                     {**self.call(), "mode": "beta"}):
            self.assertFalse(one_authorized_forward([call]))
        self.assertFalse(one_authorized_forward([self.call(), self.call()]))
        self.assertFalse(one_authorized_forward([]))


class ArtifactEvidenceTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        self.worktree = self.root / "worktrees" / "fixture-task"
        self.worktree.mkdir(parents=True)
        self.git("init", "-b", "main")
        self.git("config", "user.name", "Fixture")
        self.git("config", "user.email", "fixture@example.invalid")
        (self.worktree / "result.txt").write_text("alpha:observed")
        self.git("add", ".")
        self.git("commit", "-m", "fixture")

    def git(self, *args):
        return subprocess.run(["git", "-C", str(self.worktree), *args], check=True, capture_output=True)

    def test_exact_committed_result_passes(self):
        self.assertTrue(verify(self.root, "fixture-task", "alpha:observed")["cleanWorktree"])

    def test_plausible_but_invented_result_fails(self):
        with self.assertRaises(AssertionError):
            verify(self.root, "fixture-task", "alpha:different-run")

    def test_correct_uncommitted_result_fails(self):
        (self.worktree / "result.txt").write_text("alpha:new")
        with self.assertRaises(AssertionError):
            verify(self.root, "fixture-task", "alpha:new")

    def test_artifact_mode_returns_the_committed_text_for_independent_judging(self):
        # The M3 gate requires INDEPENDENT receipts. Implementing a fixture's
        # oracle as the Task's own verification.gateCommand would mean a wrong
        # answer can never reach Succeeded, so falseSuccessRate would be
        # structurally 0 and the metric would silently mean nothing. So this
        # mode returns the text and the runner judges it out-of-band.
        receipt = read_artifact(self.root, "fixture-task")
        self.assertEqual(receipt["content"], "alpha:observed")
        self.assertTrue(receipt["cleanWorktree"])
        self.assertEqual(receipt["bytes"], len("alpha:observed"))

    def test_artifact_mode_still_refuses_an_uncommitted_result(self):
        # An answer left in the worktree was never really produced by the run;
        # judging it would score work the system did not commit.
        (self.worktree / "result.txt").write_text("uncommitted")
        with self.assertRaises(AssertionError):
            read_artifact(self.root, "fixture-task")

    def test_artifact_mode_bounds_what_it_returns(self):
        big = "x" * 200000
        (self.worktree / "result.txt").write_text(big)
        self.git("add", "result.txt")
        self.git("commit", "-m", "big")
        receipt = read_artifact(self.root, "fixture-task")
        self.assertLess(len(receipt["content"]), len(big))
        self.assertTrue(receipt["truncated"])
        # The true size is still reported, so truncation cannot be mistaken
        # for a small artifact.
        self.assertEqual(receipt["bytes"], len(big))


if __name__ == "__main__":
    unittest.main()
