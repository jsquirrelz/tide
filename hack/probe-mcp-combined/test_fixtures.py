import json
import unittest
from fixtures import inference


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


if __name__ == "__main__":
    unittest.main()
