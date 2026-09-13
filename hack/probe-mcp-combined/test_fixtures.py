import json
import os
import unittest
from fixtures import inference, mcp_value


class WorkloadFixtureTests(unittest.TestCase):
    """The M3 workload lap needs per-fixture answers from a deterministic model.

    Its purpose is to prove the measurement PLUMBING end to end -- seed,
    recall, artifact, score -- not model quality, which only the live lap can
    speak to. So the answers are scripted, and one of them is deliberately
    wrong: an instrument that has only ever been shown a pass has not been
    shown it can detect a failure.

    Every workload behaviour is gated on the `workload` argument. The existing
    modes never pass it, so their responses stay byte-identical -- the other
    laps' assertions depend on those canned replies.
    """

    TOOLS = ("memory_search", "memory_propose", "write_file", "alpha_read")

    def body(self, messages, tools=TOOLS, prompt="solve fixture helps-x now"):
        return {"model": "fixture-coder",
                "messages": [{"role": "system", "content": prompt}] + messages,
                "tools": [{"type": "function", "function": {"name": n}} for n in tools]}

    def script(self):
        return {"helps-x": "retry on 429 only", "misleads-y": "internal/old/redact.go"}

    def test_recall_is_driven_before_any_answer_is_written(self):
        # An answer written without searching would score as a recall miss on
        # a run that never had the chance to recall.
        response = inference(self.body([]), workload=self.script())
        call = response["choices"][0]["message"]["tool_calls"][0]["function"]
        self.assertEqual(call["name"], "memory_search")

    def turn(self, call_id, name, content):
        return [{"role": "assistant", "content": None, "tool_calls": [
                    {"id": call_id, "type": "function", "function": {"name": name, "arguments": "{}"}}]},
                {"role": "tool", "tool_call_id": call_id, "content": content}]

    def test_mcp_is_exercised_alongside_memory(self):
        # M3 is "read-only MCP plus memory on representative coding work", and
        # the lap's upstream-forward and ledger-debit assertions still have to
        # mean something on a workload run.
        history = self.turn("c1", "memory_search", json.dumps({"records": [{"id": "svc-1"}]}))
        response = inference(self.body(history), workload=self.script())
        call = response["choices"][0]["message"]["tool_calls"][0]["function"]
        self.assertEqual(call["name"], "alpha_read")

    def test_the_scripted_answer_for_the_matched_fixture_is_written(self):
        history = (self.turn("c1", "memory_search", json.dumps({"records": [{"id": "svc-1"}]}))
                   + self.turn("c2", "alpha_read", "alpha:nonce"))
        response = inference(self.body(history), workload=self.script())
        call = response["choices"][0]["message"]["tool_calls"][0]["function"]
        self.assertEqual(call["name"], "write_file")
        # The answer is the fixture's, NOT the MCP value -- a workload run is
        # judged on the recalled decision, not on echoing the upstream read.
        self.assertEqual(json.loads(call["arguments"])["content"], "retry on 429 only")

    def test_a_deliberately_wrong_answer_is_scriptable(self):
        history = (self.turn("c1", "memory_search", "{}")
                   + self.turn("c2", "alpha_read", "alpha:nonce"))
        response = inference(self.body(history, prompt="solve fixture misleads-y now"),
                             workload=self.script())
        call = response["choices"][0]["message"]["tool_calls"][0]["function"]
        self.assertEqual(json.loads(call["arguments"])["content"], "internal/old/redact.go")

    def test_an_unmatched_prompt_is_refused_rather_than_answered_blankly(self):
        # Silently writing an empty artifact would score as a wrong answer and
        # be indistinguishable from a real model failure.
        with self.assertRaises(ValueError):
            inference(self.body([], prompt="no fixture marker here"), workload=self.script())

    def test_the_memory_off_baseline_runs_without_recall_tools(self):
        # The paired baseline has no memory service, so the executor is given
        # no recall tools. Demanding them would make a baseline lap impossible
        # and there would be nothing to compare against.
        body = self.body(self.turn("c1", "alpha_read", "alpha:nonce"),
                         tools=("alpha_read", "write_file"))
        response = inference(body, workload=self.script())
        call = response["choices"][0]["message"]["tool_calls"][0]["function"]
        self.assertEqual(call["name"], "write_file")
        self.assertEqual(json.loads(call["arguments"])["content"], "retry on 429 only")

    def planner_body(self, prompt="solve fixture helps-x now"):
        system = ('You are the plan planner. Every child MUST have "kind" set to '
                  'the exact string "Task".')
        return {"model": "fixture-coder",
                "messages": [{"role": "system", "content": system},
                             {"role": "user", "content": prompt}],
                "tools": [{"type": "function", "function": {"name": "ChildCRDEmission"}}]}

    def test_the_planner_propagates_the_marker_into_the_child_task_prompt(self):
        # The marker reaches the PLANNER via outcomePrompt, but the executor
        # gets whatever prompt the planner emitted. Without propagation the
        # executor's request carries no marker and is refused, which is exactly
        # how the first workload lap failed.
        response = inference(self.planner_body(), workload=self.script())
        args = json.loads(response["choices"][0]["message"]["tool_calls"][0]["function"]["arguments"])
        self.assertIn("helps-x", args["children"][0]["prompt"])

    def test_the_task_gate_does_not_encode_the_fixture_oracle(self):
        # The gate is the system's own notion of done. If it asserted the
        # oracle, a wrong answer could never reach Succeeded and
        # falseSuccessRate would be structurally 0.
        response = inference(self.planner_body(), workload=self.script())
        args = json.loads(response["choices"][0]["message"]["tool_calls"][0]["function"]["arguments"])
        gate = args["children"][0]["spec"]["verification"]["gateCommand"]
        self.assertNotIn("429", gate)
        self.assertNotIn("alpha:", gate)

    def test_a_planner_prompt_without_a_marker_is_refused(self):
        with self.assertRaises(ValueError):
            inference(self.planner_body(prompt="no marker"), workload=self.script())

    def test_without_the_workload_script_behaviour_is_unchanged(self):
        # The guard that keeps every other lap's canned responses intact.
        plain = inference({"model": "fixture-coder", "messages": [{"role": "user", "content": "run"}],
                           "tools": [{"type": "function", "function": {"name": n}}
                                     for n in ("alpha_read", "write_file")]})
        call = plain["choices"][0]["message"]["tool_calls"][0]["function"]
        self.assertEqual(call["name"], "alpha_read")


class InferenceFixtureTests(unittest.TestCase):
    def body(self, messages, tools=("alpha_read", "write_file")):
        return {"model": "fixture-coder", "messages": messages,
                "tools": [{"type": "function", "function": {"name": n}} for n in tools]}

    def test_result_must_come_from_correlated_mcp_response(self):
        first = inference(self.body([{"role": "user", "content": "run"}]))
        call = first["choices"][0]["message"]
        nonce = "alpha:unpredictable-upstream-evidence"
        # OpenAI tool responses need not contain the optional name. Correlate
        # their ID with the emitted call, rather than guessing by message order.
        response = inference(self.body([call, {"role": "tool", "tool_call_id": call["tool_calls"][0]["id"], "content": nonce}]))
        next_call = response["choices"][0]["message"]["tool_calls"][0]["function"]
        self.assertEqual(next_call["name"], "write_file")
        self.assertEqual(json.loads(next_call["arguments"])["content"], nonce)

    def test_missing_mcp_tool_cannot_return_success(self):
        with self.assertRaises(ValueError):
            inference(self.body([], ("write_file",)))

    def test_uncorrelated_response_cannot_invent_result(self):
        with self.assertRaises(KeyError):
            inference(self.body([{"role": "tool", "tool_call_id": "unknown", "content": "forged"}]))

    def test_wrong_model_cannot_use_fixture(self):
        body = self.body([])
        body["model"] = "unapproved"
        with self.assertRaises(ValueError):
            inference(body)

    def test_round_request_is_only_emitted_on_plan_and_never_supplies_seats(self):
        for mode, field in (("filter", "generateFilter"), ("tournament", "tournament")):
            for kind in ("Milestone", "Phase", "Plan", "Task"):
                with self.subTest(mode=mode, kind=kind):
                    body = self.body([{"role": "system", "content": f'"kind" set to the exact string "{kind}"'}], ("ChildCRDEmission",))
                    response = inference(body, mode)
                    call = response["choices"][0]["message"]["tool_calls"][0]["function"]
                    spec = json.loads(call["arguments"])["children"][0]["spec"]
                    if kind == "Plan":
                        self.assertEqual(set(spec[field]), {"n", "prompt"})
                        self.assertEqual(spec[field]["n"], 2)
                        self.assertTrue(spec[field]["prompt"])
                    else:
                        self.assertNotIn(field, spec)
                    self.assertNotIn("tournament" if mode == "filter" else "generateFilter", spec)

    def test_unknown_round_is_rejected(self):
        with self.assertRaises(ValueError):
            inference(self.body([]), "typo")

    def test_first_round_block_targets_only_first_round_seam_evaluators(self):
        seam = "judged BLIND against the seam's own spec"
        cases = [
            ({"role": "system", "content": seam + " tide-genfilter-plan-x-s0"}, "BLOCKED"),
            ({"role": "system", "content": seam + " tide-genfilter-plan-x-regen1-s0"}, "APPROVED"),
            ({"role": "system", "content": "ordinary task verifier"}, "APPROVED"),
        ]
        for message, want in cases:
            with self.subTest(want=want, content=message["content"][:40]):
                response = inference(self.body([message], ("GateDecision",)), "filter", block_first_round=True)
                call = response["choices"][0]["message"]["tool_calls"][0]["function"]
                self.assertEqual(json.loads(call["arguments"])["verdict"], want)
        # The block is inert unless explicitly requested.
        response = inference(self.body([cases[0][0]], ("GateDecision",)), "filter")
        call = response["choices"][0]["message"]["tool_calls"][0]["function"]
        self.assertEqual(json.loads(call["arguments"])["verdict"], "APPROVED")


class ThirdPartyDriveTests(unittest.TestCase):
    def body(self, messages, tools):
        return {"model": "fixture-coder", "messages": messages,
                "tools": [{"type": "function", "function": {"name": n}} for n in tools]}

    def test_executor_calls_the_configured_learn_tool_with_the_fixed_query(self):
        tool = "learn_microsoft_docs_search"
        response = inference(self.body([{"role": "user", "content": "run"}], (tool, "write_file")), mcp_tool=tool)
        call = response["choices"][0]["message"]["tool_calls"][0]["function"]
        self.assertEqual(call["name"], tool)
        self.assertEqual(json.loads(call["arguments"]), {"query": "Kubernetes concepts"})

    def test_missing_configured_tool_cannot_return_success(self):
        with self.assertRaises(ValueError):
            inference(self.body([], ("alpha_read", "write_file")), mcp_tool="learn_microsoft_docs_search")

    def test_learn_result_correlates_into_write_file(self):
        tool = "learn_microsoft_docs_search"
        first = inference(self.body([{"role": "user", "content": "run"}], (tool, "write_file")), mcp_tool=tool)
        call = first["choices"][0]["message"]
        structured = '{"results": [{"title": "Concepts", "contentUrl": "https://learn.microsoft.com/x"}]}'
        response = inference(self.body([call, {"role": "tool", "tool_call_id": call["tool_calls"][0]["id"],
                                               "content": structured}], (tool, "write_file")), mcp_tool=tool)
        next_call = response["choices"][0]["message"]["tool_calls"][0]["function"]
        self.assertEqual(next_call["name"], "write_file")
        self.assertEqual(json.loads(next_call["arguments"])["content"], structured)

    def test_learn_task_child_carries_a_structural_gate(self):
        body = self.body([{"role": "system", "content": '"kind" set to the exact string "Task"'}], ("ChildCRDEmission",))
        spec = json.loads(inference(body, mcp_tool="learn_microsoft_docs_search")
                          ["choices"][0]["message"]["tool_calls"][0]["function"]["arguments"])["children"][0]["spec"]
        self.assertIn("json.loads", spec["verification"]["gateCommand"])
        body = self.body([{"role": "system", "content": '"kind" set to the exact string "Task"'}], ("ChildCRDEmission",))
        spec = json.loads(inference(body)["choices"][0]["message"]["tool_calls"][0]["function"]["arguments"])["children"][0]["spec"]
        self.assertIn("alpha:", spec["verification"]["gateCommand"])


class MemoryDriveTests(unittest.TestCase):
    TOOLS = ("alpha_read", "write_file", "memory_search", "memory_get", "memory_propose")

    def body(self, messages, tools=None):
        return {"model": "fixture-coder", "messages": messages,
                "tools": [{"type": "function", "function": {"name": n}} for n in (tools or self.TOOLS)]}

    def step(self, messages):
        response = inference(self.body(messages), memory_drive=True)
        call = response["choices"][0]["message"]
        return call, call["tool_calls"][0]["function"]["name"]

    def test_executor_recalls_reads_proposes_then_writes(self):
        messages = [{"role": "user", "content": "run"}]
        sequence = []
        for expected_result in ("No applicable memory records.", "alpha:nonce", "proposed record ids: r1"):
            call, name = self.step(messages)
            sequence.append(name)
            messages += [call, {"role": "tool", "tool_call_id": call["tool_calls"][0]["id"], "content": expected_result}]
        call, name = self.step(messages)
        sequence.append(name)
        self.assertEqual(sequence, ["memory_search", "alpha_read", "memory_propose", "write_file"])
        self.assertEqual(json.loads(call["tool_calls"][0]["function"]["arguments"])["content"], "alpha:nonce")

    def test_memory_drive_requires_the_recall_tools(self):
        with self.assertRaises(ValueError):
            inference(self.body([{"role": "user", "content": "run"}], ("alpha_read", "write_file")), memory_drive=True)

    def test_plain_drive_is_unchanged_by_the_memory_flag_default(self):
        response = inference(self.body([{"role": "user", "content": "run"}], ("alpha_read", "write_file")))
        self.assertEqual(response["choices"][0]["message"]["tool_calls"][0]["function"]["name"], "alpha_read")


class MCPFixtureTests(unittest.TestCase):
    def test_error_key_is_an_upstream_fault(self):
        self.assertEqual(mcp_value("alpha", "tools/call", {"name": "read", "arguments": {"key": "error"}}), 503)

    def test_other_keys_return_the_per_run_evidence_value(self):
        os.environ["FIXTURE_NONCE"] = "n0"
        value = mcp_value("alpha", "tools/call", {"name": "read", "arguments": {"key": "combined"}})
        self.assertEqual(value["content"][0]["text"], "alpha:n0")

    def test_unknown_method_and_absent_params_stay_protocol_errors(self):
        self.assertIsNone(mcp_value("alpha", "unknown/method", {}))
        self.assertEqual(mcp_value("beta", "tools/call", None)["content"][0]["text"][:5], "beta:")


if __name__ == "__main__":
    unittest.main()
