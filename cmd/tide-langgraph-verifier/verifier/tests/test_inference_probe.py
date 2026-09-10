"""Protocol probe guards and a real SDK round trip against a local fixture."""
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import pytest

from spike.inference_probe import Endpoint, load_endpoint, main, probe


def profile_file(tmp_path, **overrides):
    profile = {"name": "local", "protocol": "openai-chat", "baseURL": "http://127.0.0.1:11434/v1"}
    profile.update(overrides)
    path = tmp_path / "endpoints.json"
    path.write_text(json.dumps({"schemaVersion": 1, "endpoints": [profile]}))
    return path


@pytest.mark.parametrize("url", [
    "http://example.org/v1", "https://user:secret@example.org/v1", "https://example.org/v1?",
    "https://example.org/v1#", "https://example.org/api/../v1", "https://example.org//v1",
    "https://example.org/%76%31", "https://example.org/api", "https://example.org:bad/v1",
])
def test_reject_ambiguous_or_unsafe_destination(tmp_path, url):
    with pytest.raises(ValueError):
        load_endpoint(profile_file(tmp_path, baseURL=url, apiKeyEnv="TEST_KEY"), "local")


def test_reject_duplicate_json_fields(tmp_path):
    path = tmp_path / "duplicate.json"
    path.write_text('{"schemaVersion":1,"schemaVersion":1,"endpoints":[]}')
    with pytest.raises(ValueError, match="duplicate"):
        load_endpoint(path, "local")


def test_validation_does_not_call_model(tmp_path, monkeypatch, capsys):
    monkeypatch.setattr("spike.inference_probe.probe", lambda *a: pytest.fail("made model request"))
    assert main(["--profiles", str(profile_file(tmp_path)), "--endpoint", "local", "--model", "fixture"]) == 0
    assert json.loads(capsys.readouterr().out)["requests"] == 0


def test_sdk_errors_are_redacted(tmp_path, monkeypatch, capsys):
    def fail(*args):
        raise RuntimeError("secret-key private-host private-model-response")
    monkeypatch.setattr("spike.inference_probe.probe", fail)
    assert main(["--profiles", str(profile_file(tmp_path)), "--endpoint", "local", "--model", "fixture", "--execute"]) == 1
    output = capsys.readouterr()
    assert output.out == ""
    assert json.loads(output.err) == {"scope": "protocol-only", "passed": False, "error_type": "RuntimeError"}


def test_openrouter_requires_pinned_provider(tmp_path):
    with pytest.raises(ValueError, match="explicit provider"):
        load_endpoint(profile_file(tmp_path, baseURL="https://openrouter.ai/api/v1", apiKeyEnv="TEST_KEY"), "local")
    endpoint = Endpoint("router", "https://openrouter.ai/api/v1", "TEST_KEY", ("REPLACE_WITH_EXPLICIT_PROVIDER",))
    with pytest.raises(ValueError, match="select a provider"):
        probe(endpoint, "fixture", 64, 3)


@pytest.mark.parametrize("include_usage", [True, False])
def test_installed_sdk_tool_roundtrip_and_stream(include_usage):
    requests = []

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_POST(self):
            request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            requests.append((self.path, request))
            usage = {"prompt_tokens": 8, "completion_tokens": 2, "total_tokens": 10}
            self.send_response(200)
            streaming = request.get("stream", False)
            self.send_header("Content-Type", "text/event-stream" if streaming else "application/json")
            self.end_headers()
            if streaming:
                chunks = [
                    {"id": "fixture", "object": "chat.completion.chunk", "created": 1, "model": "fixture",
                     "choices": [{"index": 0, "delta": {"role": "assistant", "content": "42"}, "finish_reason": None}]},
                    {"id": "fixture", "object": "chat.completion.chunk", "created": 1, "model": "fixture",
                     "choices": [{"index": 0, "delta": {}, "finish_reason": "stop"}]},
                ]
                if include_usage:
                    chunks.append({"id": "fixture", "object": "chat.completion.chunk", "created": 1,
                                   "model": "fixture", "choices": [], "usage": usage})
                for chunk in chunks:
                    self.wfile.write(("data: " + json.dumps(chunk) + "\n\n").encode())
                self.wfile.write(b"data: [DONE]\n\n")
            else:
                first = len(requests) == 1
                message = {"role": "assistant", "content": None if first else "42"}
                if first:
                    message["tool_calls"] = [{"id": "call_fixture", "type": "function", "function": {
                        "name": "multiply", "arguments": '{"a":6,"b":7}'}}]
                payload = {"id": "fixture", "object": "chat.completion", "created": 1, "model": "fixture",
                           "choices": [{"index": 0, "message": message, "finish_reason": "tool_calls" if first else "stop"}]}
                if include_usage:
                    payload["usage"] = usage
                self.wfile.write(json.dumps(payload).encode())

    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        report = probe(Endpoint("fixture", f"http://127.0.0.1:{server.server_port}/v1", None, ()), "fixture", 64, 3)
    finally:
        server.shutdown()
        server.server_close()
        thread.join(timeout=5)
    assert len(requests) == report["requests"] == 3
    assert {path for path, _ in requests} == {"/v1/chat/completions"}
    assert requests[1][1]["messages"][-1] == {"role": "tool", "content": "42", "tool_call_id": "call_fixture"}
    assert requests[2][1]["stream_options"]["include_usage"] is True
    assert report["checks"] == {"tool_call": True, "tool_round_trip": True, "stream": True, "usage": include_usage}
    assert report["passed"] is include_usage
    assert report["cost_usd"] is None
