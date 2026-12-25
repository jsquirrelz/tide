"""Exercise deterministic responses without starting the TLS fixture server."""
import ast
import contextlib
import io
import json
from pathlib import Path
import unittest
from unittest.mock import patch


def load_handler():
    source = Path(__file__).with_name("inference_fixture.py")
    tree = ast.parse(source.read_text())
    tree.body = [node for node in tree.body if isinstance(node, (ast.Import, ast.ImportFrom, ast.FunctionDef, ast.ClassDef))]
    namespace = {}
    exec(compile(tree, str(source), "exec"), namespace)
    return namespace["Handler"]


class OutcomeFixtureTest(unittest.TestCase):
    def request(self, completed, *, path="/api/two/v1/chat/completions", tools=None, content="Check criterion both", every=False):
        body = {
            "model": "fixture-coder",
            "messages": [{"role": "user", "content": content}],
            "tools": [{"function": {"name": name}} for name in (tools or ("git_read", "read_file", "StageOutcomeDecision"))],
        }
        if completed:
            body["messages"].append({"role": "tool", "content": "fixture README"})
        raw = json.dumps(body).encode()
        handler_class = load_handler()
        handler = handler_class.__new__(handler_class)
        handler.path = path
        handler.headers = {"Authorization": "Bearer fixture-only-key", "Content-Length": str(len(raw))}
        handler.rfile, handler.wfile = io.BytesIO(raw), io.BytesIO()
        handler.send_response = lambda status: self.assertEqual(status, 200)
        handler.send_error = lambda status: self.fail(f"fixture rejected request: {status}")
        handler.send_header = lambda *args: None
        handler.end_headers = lambda: None
        with contextlib.redirect_stdout(io.StringIO()):
            handler.do_POST()
        calls = json.loads(handler.wfile.getvalue())["choices"][0]["message"]["tool_calls"]
        self.assertEqual(len({call["id"] for call in calls}), len(calls))
        return [call["function"] for call in calls] if every else calls[0]["function"]

    def test_outcome_starts_with_read_only_evidence(self):
        self.assertEqual(self.request(False)["name"], "git_read")

    def test_outcome_returns_exact_two_task_criterion(self):
        response = self.request(True)
        self.assertEqual(response["name"], "StageOutcomeDecision")
        result = json.loads(response["arguments"])
        self.assertEqual(result["verdict"], "APPROVED")
        self.assertEqual([(item["id"], item["verdict"]) for item in result["criteria"]], [("both", "APPROVED")])

    def nested_plan(self, goal, path="/api/nested/v1/chat/completions"):
        """The plan behind a planner's calls: each child on its own, then the final call."""
        *children, final = self.request(True, path=path, tools=("StagePlannerEmission",), every=True,
                                        content="Author the Stage proposal from this immutable planning input:\n" + json.dumps({"scope": {"goal": goal}}))
        self.assertEqual(final["name"], "StagePlannerEmission")
        self.assertEqual(set(json.loads(final["arguments"])), {"planningMarkdown", "acceptance"})
        (submit,) = {call["name"] for call in children}
        return {"manifest": {"childMode": {"submit_task": "tasks", "submit_stage": "stages"}[submit],
                             "children": [json.loads(call["arguments"]) for call in children]}}

    def test_nested_stage_decomposition_and_stage_dependency(self):
        root = self.nested_plan("NESTED_ROOT")
        self.assertEqual(root["manifest"]["childMode"], "stages")
        first, second = root["manifest"]["children"]
        self.assertEqual(second["spec"]["executionDependencies"], [{"childKey": first["childKey"], "evidence": "accepted"}])
        branch = self.nested_plan(first["spec"]["goal"])
        self.assertEqual(branch["manifest"]["childMode"], "stages")
        leaf = self.nested_plan(branch["manifest"]["children"][0]["spec"]["goal"])
        self.assertEqual(leaf["manifest"]["childMode"], "tasks")
        self.assertEqual(leaf["manifest"]["children"][0]["spec"]["declaredOutputPaths"], ["first.txt"])
        dependent = self.nested_plan(second["spec"]["goal"])
        self.assertEqual(dependent["manifest"]["childMode"], "tasks")
        self.assertIn('test "$(cat first.txt)" = "fixture first"', dependent["manifest"]["children"][0]["spec"]["verification"]["commands"])

    def test_nested_outcome_uses_pinned_exact_criterion(self):
        content = "Pinned Stage outcome subject:\n" + json.dumps({"subject": {"scope": {"priorPlan": {"acceptance": [{"id": "nested-first"}]}}}})
        response = self.request(True, path="/api/nested/v1/chat/completions", content=content)
        self.assertEqual([item["id"] for item in json.loads(response["arguments"])["criteria"]], ["nested-first"])

    def test_nested_executor_writes_the_assigned_file(self):
        for sentinel, path, content in [("NESTED_FIRST_TASK", "first.txt", "fixture first"), ("NESTED_SECOND_TASK", "second.txt", "fixture second")]:
            with self.subTest(path=path):
                response = self.request(False, path="/api/nested/v1/chat/completions", tools=("write_file",), content=sentinel)
                self.assertEqual(response["name"], "write_file")
                self.assertEqual(json.loads(response["arguments"]), {"path": path, "content": content})

    def test_parallel_nested_tasks_and_accepted_stage_dependency(self):
        route = "/api/parallel/v1/chat/completions"
        with patch("time.sleep"):
            root = self.nested_plan("PARALLEL_ROOT", route)
            first, second = root["manifest"]["children"]
            self.assertEqual(second["spec"]["executionDependencies"], [{"childKey": first["childKey"], "evidence": "accepted"}])
            branch = self.nested_plan(first["spec"]["goal"], route)
            self.assertEqual(branch["manifest"]["childMode"], "stages")
            leaf = self.nested_plan(branch["manifest"]["children"][0]["spec"]["goal"], route)
            self.assertEqual(leaf["manifest"]["childMode"], "tasks")
            self.assertEqual([child["spec"]["declaredOutputPaths"] for child in leaf["manifest"]["children"]], [["first.txt"], ["third.txt"]])
            self.assertTrue(all(not child["spec"].get("executionDependencies") for child in leaf["manifest"]["children"]))
            dependent = self.nested_plan(second["spec"]["goal"], route)
            self.assertEqual(dependent["manifest"]["children"][0]["spec"]["verification"]["commands"], ['test "$(cat first.txt)" = "fixture first"', 'test "$(cat third.txt)" = "fixture third"'])

    def test_parallel_executor_preserves_assigned_output_and_finite_delay(self):
        for key in ("first", "third", "second"):
            with self.subTest(task=key), patch("time.sleep") as delay:
                response = self.request(False, path="/api/parallel/v1/chat/completions", tools=("write_file",), content=f"PARALLEL_{key.upper()}_TASK")
                self.assertEqual(json.loads(response["arguments"]), {"path": key + ".txt", "content": "fixture " + key})
                delay.assert_called_once_with(12)

    def test_parallel_outcome_uses_exact_pinned_criteria(self):
        content = "Pinned Stage outcome subject:\n" + json.dumps({"subject": {"scope": {"priorPlan": {"acceptance": [{"id": "parallel-root"}]}}}})
        with patch("time.sleep") as delay:
            response = self.request(True, path="/api/parallel/v1/chat/completions", content=content)
            self.assertEqual([item["id"] for item in json.loads(response["arguments"])["criteria"]], ["parallel-root"])
            delay.assert_called_once_with(2)


if __name__ == "__main__":
    unittest.main()
