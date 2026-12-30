"""Production entrypoint + installed SDK + actual role graphs, no model calls."""
import copy
import hashlib
import json
import sys
from pathlib import Path

import httpx
import pytest

from verifier import __main__ as entrypoint, agent, envelope, inference
from .conftest import _repo_root, FIXTURE_BASE_BRANCH, plan_calls

STAGE_PROPOSAL = {
    "version": 1,
    "planningMarkdown": "# Fixture plan",
    "acceptance": [{"id": "done", "description": "result.txt exists"}],
    "manifest": {
        "manifestVersion": 1,
        "childMode": "tasks",
        "children": [
            {
                "childKey": "write-result",
                "spec": {
                    "promptPath": "prompts/write-result.md",
                    "filesTouched": ["result.txt"],
                    "declaredOutputPaths": ["result.txt"],
                },
            }
        ],
    },
    "taskPrompts": {"prompts/write-result.md": "Write result.txt"},
}


def provider_fixture():
    return json.loads((_repo_root() / "pkg/dispatch/testdata/inference_endpoint_golden.json").read_text())


def repin(provider, **changes):
    e = provider["endpoint"]
    e.update(changes)
    e.pop("digest", None)
    e["digest"] = hashlib.sha256(json.dumps(e, separators=(",", ":")).encode()).hexdigest()
    return provider


def load_env(tmp_path, envelope_in_dict, provider=None, **kwargs):
    source = tmp_path / "in.json"
    source.write_text(json.dumps(envelope_in_dict(provider=provider or provider_fixture(), **kwargs)))
    return source, envelope.read_envelope_in(source)


def test_go_endpoint_digest_and_no_public_sdk_fallback(tmp_path, envelope_in_dict, monkeypatch):
    _, env = load_env(tmp_path, envelope_in_dict)
    monkeypatch.setenv("OPENAI_BASE_URL", "https://unapproved.invalid/v1")
    kwargs = inference.model_kwargs(env)
    assert kwargs["base_url"] == "https://127.0.0.1:8443/openai/v1"
    assert kwargs["max_retries"] == 0 and kwargs["use_responses_api"] is False
    assert inference.profile(env)["revision"] == "weights-r1"
    env.raw["provider"]["endpoint"]["model"] = "changed"
    with pytest.raises(ValueError, match="digest"):
        inference.profile(env)


@pytest.mark.parametrize("golden", ["inference_endpoint_golden.json", "inference_endpoint_grouped_golden.json",
                                    "inference_endpoint_timed_golden.json"])
def test_worker_accepts_the_digest_go_computed(tmp_path, envelope_in_dict, golden):
    provider = json.loads((_repo_root() / "pkg/dispatch/testdata" / golden).read_text())
    _, env = load_env(tmp_path, envelope_in_dict, provider=provider)
    assert inference.profile(env)["digest"] == provider["endpoint"]["digest"]


def test_named_request_limits_fit_a_full_reply_from_a_slow_server(tmp_path, envelope_in_dict):
    _, env = load_env(tmp_path, envelope_in_dict)
    env.raw["caps"] = {"wallClockSeconds": 1800}
    kwargs = inference.model_kwargs(env)
    # A one-Task plan was cut off at 4,096 tokens, which ended the planner
    # without a proposal (local model server, 2026-12-24).
    assert kwargs["max_tokens"] >= 4 * 4096
    assert kwargs["timeout"] >= kwargs["max_tokens"] / 30
    env.raw["caps"] = {"wallClockSeconds": 120}
    assert inference.model_kwargs(env)["timeout"] == 120


@pytest.mark.parametrize("seconds,wall_clock,used", [(None, 5400, 600), (2400, 5400, 2400), (2400, 900, 900), (45, 900, 45)])
def test_a_profile_sets_its_own_request_timeout(tmp_path, envelope_in_dict, seconds, wall_clock, used):
    provider = provider_fixture() if seconds is None else repin(provider_fixture(), requestTimeoutSeconds=seconds)
    _, env = load_env(tmp_path, envelope_in_dict, provider=provider)
    env.raw["caps"] = {"wallClockSeconds": wall_clock}
    assert inference.model_kwargs(env)["timeout"] == used


@pytest.mark.parametrize("bad", [0, -1, 86401, None, 1.5, "60", True])
def test_an_invalid_request_timeout_is_refused(tmp_path, envelope_in_dict, bad):
    with pytest.raises(envelope.EnvelopeError) as refused:
        load_env(tmp_path, envelope_in_dict, provider=repin(provider_fixture(), requestTimeoutSeconds=bad))
    assert "request timeout" in str(refused.value.__cause__)


# Two unrelated installations that Go parses too: other services, protocols,
# models, credentials and limits. Nothing of one may reach the other.
CONFIGURATIONS = json.loads((_repo_root() / "pkg/dispatch/testdata/inference_configurations.json").read_text())


@pytest.mark.parametrize("name,alias", [(name, e["name"]) for name, c in CONFIGURATIONS.items() for e in c["endpoints"]])
def test_unrelated_configurations_reach_the_sdk(tmp_path, envelope_in_dict, monkeypatch, name, alias):
    configuration = CONFIGURATIONS[name]
    endpoint = copy.deepcopy(next(e for e in configuration["endpoints"] if e["name"] == alias))
    vendor = {"openai-chat": "openai", "anthropic": "anthropic"}[endpoint["protocol"]]
    _, env = load_env(tmp_path, envelope_in_dict, provider=repin(
        {"vendor": vendor, "model": endpoint["model"], "endpointRef": alias, "endpoint": endpoint}))
    env.raw["caps"] = {"wallClockSeconds": configuration["plannerSeconds"].get(alias, 1200)}
    seen = []

    def handle(request):
        seen.append((str(request.url), json.loads(request.content)["model"], request.extensions["timeout"]["read"]))
        return httpx.Response(200, json={
            "openai": {"id": "r", "object": "chat.completion", "created": 1, "model": endpoint["model"],
                       "choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant", "content": "done"}}]},
            "anthropic": {"id": "r", "type": "message", "role": "assistant", "model": endpoint["model"],
                          "stop_reason": "end_turn", "stop_sequence": None, "content": [{"type": "text", "text": "done"}],
                          "usage": {"input_tokens": 1, "output_tokens": 1}}}[vendor])

    model = entrypoint._build_default_model(env)
    with httpx.Client(transport=httpx.MockTransport(handle), base_url="https://127.0.0.1:8443/" + vendor) as client:
        monkeypatch.setattr(model.root_client if vendor == "openai" else model._client, "_client", client)
        assert model.invoke("work").text == "done"
    route = {"openai": "/openai/v1/chat/completions", "anthropic": "/anthropic/v1/messages"}[vendor]
    assert seen == [("https://127.0.0.1:8443" + route, endpoint["model"], endpoint.get("requestTimeoutSeconds", 600))]


@pytest.mark.parametrize("elapsed,allowed", [(0, 600), (700, 200), (2000, None)])
@pytest.mark.parametrize("vendor", ["openai", "anthropic"])
def test_a_request_ends_before_the_job_does(tmp_path, fixture_worktree, monkeypatch, vendor, elapsed, allowed):
    """A request that outlives its Job loses the receipt that lets the
    controller retry a check, so each one gets only the time that is left."""
    from langchain.chat_models import init_chat_model
    from verifier import agent, tools

    seen, clock = [], [1000.0]
    monkeypatch.setattr(tools.time, "monotonic", lambda: clock[0])
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    tools.begin_gate_commands(900)
    clock[0] += elapsed

    def handle(request):
        seen.append(request.extensions["timeout"]["read"])
        return httpx.Response(200, json={
            "openai": {"id": "r", "object": "chat.completion", "created": 1, "model": "m",
                       "choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant", "content": "done"}}]},
            "anthropic": {"id": "r", "type": "message", "role": "assistant", "model": "m", "stop_reason": "end_turn",
                          "stop_sequence": None, "content": [{"type": "text", "text": "done"}],
                          "usage": {"input_tokens": 1, "output_tokens": 1}}}[vendor])

    model = init_chat_model("m", model_provider=vendor, api_key="fixture", base_url="https://127.0.0.1:8443",
                            timeout=600, max_retries=0)
    with httpx.Client(transport=httpx.MockTransport(handle), base_url="https://127.0.0.1:8443") as client:
        sdk = model.root_client if vendor == "openai" else model._client
        monkeypatch.setattr(sdk, "_client", client)
        if allowed is None:
            with pytest.raises(agent.DeadlineReached):
                agent.run_agent(model, "work", role="executor")
            assert seen == []
            return
        assert agent.run_agent(model, "work", role="executor") == "done"
    assert seen == [allowed]


def test_endpoint_rejection_is_terminal_before_model(tmp_path, envelope_in_dict):
    provider = provider_fixture()
    provider["endpoint"]["digest"] = "wrong"
    source = tmp_path / "in.json"
    source.write_text(json.dumps(envelope_in_dict(provider=provider)))
    def forbidden(_):
        pytest.fail("model constructed for an invalid profile")
    assert entrypoint.main(in_path=str(source), termination_message_path=str(tmp_path / "stub"), build_model=forbidden) == 1


def test_named_cost_does_not_use_openai_pricing(tmp_path, envelope_in_dict):
    _, env = load_env(tmp_path, envelope_in_dict)
    raw = {"input_tokens": 100_000, "output_tokens": 10_000, "usage_complete": True}
    usage = entrypoint._assemble_usage(env, raw)
    assert usage["estimatedCostCents"] == 3  # 2 + 0.4 cents, rounded up
    assert usage["costUnknown"] is False and "pricingFallbackModel" not in usage
    cached = entrypoint._assemble_usage(env, {**raw, "cache_read_tokens": 100_000})
    assert cached["estimatedCostCents"] == 3  # caches are a subset of SDK input totals
    unknown = entrypoint._assemble_usage(env, {**raw, "usage_complete": False})
    assert unknown["estimatedCostCents"] == 10 and unknown["costUnknown"] is True
    provider = repin(provider_fixture(), inputCentsPerMillion=0, outputCentsPerMillion=0)
    _, env = load_env(tmp_path, envelope_in_dict, provider=provider)
    zero = entrypoint._assemble_usage(env, raw)
    assert zero["estimatedCostCents"] == 0 and zero["costUnknown"] is False
    for partial in ({}, {**raw, "usage_complete": False}):
        usage = entrypoint._assemble_usage(env, partial)
        assert usage["estimatedCostCents"] == 0 and usage["costUnknown"] is False
        assert usage["costSource"] == "endpoint-fixed-rate"
    for rates in [(0, 1), (1, 0)]:
        endpoint = repin(provider_fixture(), inputCentsPerMillion=rates[0], outputCentsPerMillion=rates[1])
        _, env = load_env(tmp_path, envelope_in_dict, provider=endpoint)
        usage = entrypoint._assemble_usage(env, {})
        assert usage["estimatedCostCents"] == 10 and usage["costUnknown"] is True


@pytest.mark.parametrize("role", ["planner", "executor", "verifier"])
@pytest.mark.parametrize("include_usage", [True, False])
@pytest.mark.parametrize("shared", [False, True])
def test_real_entrypoint_sdk_role_graphs(tmp_path, fixture_worktree, envelope_in_dict, monkeypatch, role, include_usage, shared):
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    provider = provider_fixture()
    if shared:
        profiles = json.loads((_repo_root() / "examples/inference/shared-server-endpoints.json").read_text())
        alias = "coding-model" if role == "executor" else "planning-model"
        endpoint = next(p for p in profiles if p["name"] == alias)
        provider = repin({"vendor": "openai", "model": endpoint["model"],
                          "endpointRef": alias, "endpoint": endpoint})
    requests = []
    def handle(request):
        body = json.loads(request.content)
        requests.append(body)
        assert str(request.url) == "https://127.0.0.1:8443/openai/v1/chat/completions"
        assert request.headers["Authorization"] == "Bearer test-signed-token"
        assert body["model"] == provider["model"]
        assert not {"models", "fallbacks", "provider", "route"}.intersection(body)
        tool_names = {t["function"]["name"] for t in body.get("tools", [])}
        message = {"role": "assistant", "content": "completed"}
        tool_calls = []
        if len(requests) == 1:
            tool_calls = [("write_file", {"path": "result.txt", "content": "fixture result"}) if role == "executor" else ("git_read", {"git_args": "show HEAD:README.md"})]
        elif role == "planner":
            tool_calls = plan_calls(STAGE_PROPOSAL)
        elif role == "verifier":
            tool_calls = [("GateDecision", {"verdict": "APPROVED", "summary": "fixture passed", "findings": []})]
        if tool_calls:
            assert {name for name, _ in tool_calls} <= tool_names
            message = {"role": "assistant", "content": None, "tool_calls": [{"id": f"call_{len(requests)}_{n}", "type": "function", "function": {"name": name, "arguments": json.dumps(args)}} for n, (name, args) in enumerate(tool_calls)]}
        response = {"id": "fixture", "object": "chat.completion", "created": 1, "model": provider["model"], "choices": [{"index": 0, "message": message, "finish_reason": "tool_calls" if tool_calls else "stop"}]}
        if include_usage:
            response["usage"] = {"prompt_tokens": 8, "completion_tokens": 2, "total_tokens": 10}
        return httpx.Response(200, json=response)

    # Inject only the HTTP transport into the real SDK constructor. The
    # production model factory, role registry, tools and terminal writes run.
    import langchain.chat_models
    real_init = langchain.chat_models.init_chat_model
    with httpx.Client(transport=httpx.MockTransport(handle)) as client:
        def construct(*args, **kwargs):
            return real_init(*args, **kwargs, http_client=client)
        monkeypatch.setattr(langchain.chat_models, "init_chat_model", construct)
        source, _ = load_env(tmp_path, envelope_in_dict, provider=provider, role=role, level="stage" if role == "planner" else "task", branch=FIXTURE_BASE_BRANCH, declaredOutputPaths=["result.txt"], **({"verify": {"commands": ["test -f README.md"], "gateCommand": "test -f README.md"}} if role == "verifier" else {}))
        status = entrypoint.main(in_path=str(source), termination_message_path=str(tmp_path / "stub"))
    out = json.loads((tmp_path / "out.json").read_text())
    assert status == 0, json.dumps(out)
    assert len(requests) == 2
    assert any(m.get("role") == "tool" and m.get("tool_call_id") == "call_1_0" for m in requests[1]["messages"])
    assert out["usage"]["endpointName"] == provider["endpointRef"]
    assert out["usage"]["endpointDigest"] == provider["endpoint"]["digest"]
    assert out["usage"]["costUnknown"] is (shared or not include_usage)
    if shared:
        assert out["usage"]["estimatedCostCents"] == provider["endpoint"]["reserveCents"]
    if role == "executor":
        assert (fixture_worktree / "result.txt").read_text() == "fixture result"
        assert out["git"]["headSHA"]
    elif role == "planner":
        assert out["stageProposal"] == STAGE_PROPOSAL
    else:
        assert out["verdict"]["verdict"] == "APPROVED"


DRAFT = "The ledger needs three functions. " * 400 + "def total(rows): return sum(rows)"


@pytest.mark.parametrize("case", ["acts on it", "setting refused", "a lost call", "only thinks", "a planner"])
def test_a_reply_that_was_all_thinking_is_not_lost(tmp_path, fixture_worktree, envelope_in_dict, monkeypatch, case):
    """Incident 2026-12-29: a model worked out a whole file in its thoughts and reached
    the limit of a reply before it wrote a line. The worker took that for a broken tool
    call and dropped the thoughts, so the model began again. Six replies of two attempts,
    45 minutes in all, ended like this and left nothing behind."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    provider, requests = provider_fixture(), []
    # A line of text can follow the thoughts before the limit ends the reply.
    thought = {"role": "assistant", "content": "I'll write the ledger." if case == "setting refused" else "", "reasoning": DRAFT if case != "a lost call" else "Now the file."}
    writes = {"role": "assistant", "content": None, "tool_calls": [{"id": "w", "type": "function", "function": {"name": "write_file", "arguments": json.dumps({"path": "result.txt", "content": "part one"})}}]}
    plan = {"role": "assistant", "content": None, "tool_calls": [{"id": f"p{n}", "type": "function", "function": {"name": name, "arguments": json.dumps(args)}} for n, (name, args) in enumerate(plan_calls(STAGE_PROPOSAL))]}

    def handle(request):
        body = json.loads(request.content)
        requests.append(body)
        if case == "setting refused" and "reasoning_effort" in body:
            return httpx.Response(400, json={"error": {"message": "unknown parameter reasoning_effort", "type": "invalid_request_error"}})
        served = sum("reasoning_effort" not in r or case != "setting refused" for r in requests)
        message, ended = (thought, "length") if served == 1 or case == "only thinks" else ((plan if case == "a planner" else writes), "tool_calls") if served == 2 else ({"role": "assistant", "content": "done"}, "stop")
        return httpx.Response(200, json={"id": "fixture", "object": "chat.completion", "created": 1, "model": provider["model"], "choices": [{"index": 0, "message": message, "finish_reason": ended}],
                                         "usage": {"prompt_tokens": 8, "completion_tokens": 3000 if ended == "length" else 2, "total_tokens": 3008}})

    import langchain.chat_models
    real_init = langchain.chat_models.init_chat_model
    role = "planner" if case == "a planner" else "executor"
    with httpx.Client(transport=httpx.MockTransport(handle)) as client:
        monkeypatch.setattr(langchain.chat_models, "init_chat_model", lambda *args, **kwargs: real_init(*args, **kwargs, http_client=client))
        source, _ = load_env(tmp_path, envelope_in_dict, provider=provider, role=role, level="stage" if role == "planner" else "task", branch=FIXTURE_BASE_BRANCH, declaredOutputPaths=["result.txt"])
        status = entrypoint.main(in_path=str(source), termination_message_path=str(tmp_path / "stub"))
    out = json.loads((tmp_path / "out.json").read_text())
    said = requests[1]["messages"][-1]["content"]
    if case == "a lost call":
        assert status == 0 and "Write a long file in parts" in said and "reasoning_effort" not in requests[1]
        return
    assert DRAFT in said and "Do not work it out again" in said
    if case == "only thinks":
        assert status == 1 and len(requests) == agent.MAX_OUTPUT_REMINDERS + 1
        assert "still thinking" in out["reason"] and "tool call" not in out["reason"]
        return
    assert status == 0, out
    assert requests[1]["reasoning_effort"] == "none"
    if case == "setting refused":
        assert "reasoning_effort" not in requests[2] and DRAFT in requests[2]["messages"][-1]["content"]
    # The setting is for the one reply that has the thoughts already.
    assert "reasoning_effort" not in requests[-1] or case == "a planner"


@pytest.mark.parametrize("status", [401, 429, 500])
def test_sdk_errors_no_retry_and_no_fallback(tmp_path, envelope_in_dict, monkeypatch, status):
    source, env = load_env(tmp_path, envelope_in_dict)
    calls = []
    def handle(request):
        calls.append(str(request.url))
        return httpx.Response(status, json={"error": {"message": "fixture error", "type": "fixture"}})
    import langchain.chat_models
    real_init = langchain.chat_models.init_chat_model
    with httpx.Client(transport=httpx.MockTransport(handle)) as client:
        monkeypatch.setattr(langchain.chat_models, "init_chat_model", lambda *args, **kwargs: real_init(*args, **kwargs, http_client=client))
        model = entrypoint._build_default_model(env)
        with pytest.raises(Exception):
            model.invoke("fixture")
    assert calls == ["https://127.0.0.1:8443/openai/v1/chat/completions"]


def _free_port():
    import socket
    probe = socket.socket()
    probe.bind(("127.0.0.1", 0))
    port = probe.getsockname()[1]
    probe.close()
    return port


def test_credproxy_wait_tolerates_late_listener_bind():
    """Stage pods start the sidecar ungated; the worker owns the startup race."""
    import socket
    import threading
    import time
    port = _free_port()
    listener = socket.socket()
    def bind_late():
        time.sleep(0.3)
        listener.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        listener.bind(("127.0.0.1", port))
        listener.listen()
    thread = threading.Thread(target=bind_late)
    thread.start()
    try:
        inference.await_credproxy(f"127.0.0.1:{port}", timeout=5)
    finally:
        thread.join()
        listener.close()
    inference.await_credproxy("")  # legacy pods: kubelet already gated start


def test_credproxy_unavailable_fails_closed_before_model(tmp_path, envelope_in_dict, monkeypatch):
    source = tmp_path / "in.json"
    source.write_text(json.dumps(envelope_in_dict(provider=provider_fixture())))
    monkeypatch.setenv(inference.CREDPROXY_ADDR_ENV, f"127.0.0.1:{_free_port()}")
    monkeypatch.setattr(inference, "CREDPROXY_READY_TIMEOUT_SECONDS", 0.3)
    def forbidden(_):
        pytest.fail("model constructed before the credential sidecar was reachable")
    stub = tmp_path / "stub"
    assert entrypoint.main(in_path=str(source), termination_message_path=str(stub), build_model=forbidden) == 1
    assert "credproxy-unavailable" in stub.read_text()
    with pytest.raises(OSError):
        inference.await_credproxy("127.0.0.1:notaport", timeout=0.1)


def test_provider_prewarm_imports_vendor_package_and_isolates_failures(monkeypatch):
    imported = []
    def record(name):
        imported.append(name)
        raise ImportError("surfaced later by model construction")
    monkeypatch.setattr(entrypoint.importlib, "import_module", record)
    entrypoint._prewarm_provider("openai").join(timeout=5)
    assert imported == ["langchain_openai"]
    assert entrypoint._prewarm_provider("unsupported") is None


_OPTIONAL_INTEGRATIONS = ("verifier.mcp_client", "mcp", "verifier.tracing", "openinference.instrumentation.langchain",
                          "opentelemetry.exporter.otlp.proto.grpc.trace_exporter")


def _fresh_interpreter(script, tmp_path, **env):
    import os
    import subprocess
    import sys
    return subprocess.run([sys.executable, "-c", script], capture_output=True, text=True, timeout=300,
                          cwd=str(tmp_path), env={**os.environ, "PYTHONPATH": str(Path(entrypoint.__file__).parents[1]), **env})


def test_dispatch_without_grant_or_collector_loads_no_optional_integration(tmp_path):
    """MCP and OTLP export cost seconds of CPU to import; a dispatch carrying
    neither an MCP grant nor a collector endpoint must not pay for them."""
    script = """
import gc, json, sys
import verifier.__main__
from verifier import agent
from langchain_core.language_models.fake_chat_models import GenericFakeChatModel
class Fake(GenericFakeChatModel):
    def bind_tools(self, tools, **kwargs):
        return self
agent.run_agent(Fake(messages=iter(["done"])), "work", role="executor")
print(json.dumps({"loaded": sorted(set(sys.modules) & set(%r)), "gc": gc.isenabled()}))
""" % (list(_OPTIONAL_INTEGRATIONS),)
    result = _fresh_interpreter(script, tmp_path)
    assert result.returncode == 0, result.stderr
    report = json.loads(result.stdout.strip().splitlines()[-1])
    assert report == {"loaded": [], "gc": True}


# The anthropic package imports its resources itself (lib.vertex), so only the
# OpenAI SDK's resource imports are deferred.
_UNUSED_SDK_MODULES = {
    "openai": ("openai.resources.admin", "openai.resources.beta", "openai.resources.evals", "openai.resources.models",
               "openai.types.batch", "openai.types.beta.assistant", "langchain_openai.llms", "langchain_openai.embeddings"),
    "anthropic": (),
}


@pytest.mark.parametrize("vendor", ["openai", "anthropic"])
def test_model_request_loads_only_the_resources_it_uses(tmp_path, envelope_in_dict, vendor):
    """The OpenAI SDK's resources package imports every API (admin, beta,
    evals, ...) and langgraph_sdk its remote clients; under pod CPU
    contention that costs seconds. A dispatch's first model request loads
    only the chat resource, while the rest stays reachable on first use."""
    model = "gpt-4.1" if vendor == "openai" else "claude-sonnet-4-6"
    source = tmp_path / "in.json"
    source.write_text(json.dumps(envelope_in_dict(provider={"vendor": vendor, "model": model})))
    script = """
import json, os, sys, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import verifier.__main__ as entry
from verifier import envelope
vendor = %r
reply = json.dumps({
    "openai": {"id": "r", "object": "chat.completion", "created": 1, "model": "m",
               "choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant", "content": "pong"}}]},
    "anthropic": {"id": "r", "type": "message", "role": "assistant", "model": "m", "stop_reason": "end_turn",
                  "stop_sequence": None, "content": [{"type": "text", "text": "pong"}],
                  "usage": {"input_tokens": 1, "output_tokens": 1}},
}[vendor]).encode()
class Stub(BaseHTTPRequestHandler):
    def do_POST(self):
        self.rfile.read(int(self.headers["Content-Length"]))
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(reply)))
        self.end_headers()
        self.wfile.write(reply)
    def log_message(self, *args):
        pass
server = ThreadingHTTPServer(("127.0.0.1", 0), Stub)
threading.Thread(target=server.serve_forever, daemon=True).start()
base = "http://127.0.0.1:%%d" %% server.server_address[1]
os.environ.update(OPENAI_BASE_URL=base + "/v1", ANTHROPIC_BASE_URL=base)
content = entry._build_default_model(envelope.read_envelope_in(%r)).invoke("ping").content
loaded = sorted(set(sys.modules) & set(%r))
from pydantic.plugin import _loader
scanned = _loader._plugins is not None
lazy = None
if vendor == "openai":
    import importlib
    resources = importlib.import_module("openai.resources")
    lazy = [getattr(resources, "Models").__name__, getattr(resources, "NoSuchResource", None), "openai.resources.models" in sys.modules]
print(json.dumps({"content": content, "loaded": loaded, "scanned": scanned, "lazy": lazy}))
""" % (vendor, str(source), [*_UNUSED_SDK_MODULES[vendor], "langgraph_sdk.client", "langsmith._openapi_client.types.issue"])
    result = _fresh_interpreter(script, tmp_path, **{f"{vendor.upper()}_API_KEY": "fixture"})
    assert result.returncode == 0, result.stderr
    report = json.loads(result.stdout.strip().splitlines()[-1])
    assert report == {"content": "pong", "loaded": [], "scanned": False,
                      "lazy": ["Models", None, True] if vendor == "openai" else None}


_ROLE_TOOL_SCHEMAS = """
import json, os
if os.environ["SCHEMA_MODE"] == "entrypoint":
    import verifier.__main__
from langchain_core.utils.function_calling import convert_to_openai_tool
from verifier import agent
schemas = {}
for role, (tools, response_format) in sorted(agent.ROLE_REGISTRY.items()):
    offered = list(tools) + ([response_format.schema] if response_format is not None else [])
    schemas[role] = {convert_to_openai_tool(t)["function"]["name"]: convert_to_openai_tool(t)["function"]["parameters"]
                     for t in offered}
print(json.dumps(schemas, sort_keys=True))
"""


def test_entrypoint_import_keeps_every_tool_schema_the_model_is_offered(tmp_path):
    """Incident (Stage coding runs on b8f91126 and 30796346): a deferred
    pydantic build left langchain's tool-call schemas without fields, so
    the model was offered read_file with no parameters, called it with {}
    and got "path: Field required" back until the recursion limit. Every
    role's tool and structured-output schemas must be identical with and
    without the production entrypoint loaded."""
    def schemas(mode):
        result = _fresh_interpreter(_ROLE_TOOL_SCHEMAS, tmp_path, SCHEMA_MODE=mode)
        assert result.returncode == 0, result.stderr
        return json.loads(result.stdout.strip().splitlines()[-1])

    plain, dispatched = schemas("plain"), schemas("entrypoint")
    assert plain["executor"]["read_file"]["required"] == ["path"]
    assert dispatched == plain


def test_deferred_package_init_runs_once_on_first_attribute(tmp_path, monkeypatch):
    package = tmp_path / "deferred_fixture_pkg"
    package.mkdir()
    runs = tmp_path / "runs"
    (package / "__init__.py").write_text(
        "import time\nwith open(%r, 'a') as f:\n    f.write('x')\ntime.sleep(0.2)\nVALUE = 1\n" % str(runs))
    (package / "sub.py").write_text("SUB = 2\n")
    monkeypatch.syspath_prepend(str(tmp_path))
    monkeypatch.setattr(entrypoint, "_DEFERRED_PACKAGE_INITS", frozenset({"deferred_fixture_pkg"}))
    for name in ("deferred_fixture_pkg", "deferred_fixture_pkg.sub"):
        monkeypatch.delitem(sys.modules, name, raising=False)

    import importlib
    import threading
    assert importlib.import_module("deferred_fixture_pkg.sub").SUB == 2
    assert not runs.exists()  # a submodule import leaves the package __init__ unrun

    pkg = sys.modules["deferred_fixture_pkg"]
    values = []
    readers = [threading.Thread(target=lambda: values.append(pkg.VALUE)) for _ in range(8)]
    for reader in readers:
        reader.start()
    for reader in readers:
        reader.join()
    assert values == [1] * 8 and runs.read_text() == "x"
    with pytest.raises(AttributeError):
        pkg.MISSING
    assert pkg.sub.SUB == 2 and runs.read_text() == "x"


def test_lazy_export_package_binds_each_name_on_first_read(tmp_path, monkeypatch):
    """Re-export-only package inits import a submodule when one of its names
    is first read; any other init, or one that binds a submodule's own name
    to something else, still runs eagerly."""
    def package(name, init, **modules):
        root = tmp_path / name
        root.mkdir(parents=True)
        (root / "__init__.py").write_text(init)
        for module, text in modules.items():
            (root / (module + ".py")).write_text(text)

    package("lazy_fixture_pkg", '"""Doc."""\nfrom __future__ import annotations\nfrom .a import A as A\nfrom . import b\n'
            'from lazy_fixture_pkg.sub import S\n__all__ = ["A", "S"]\n', a="A = 'a'\n", b="B = 'b'\n")
    package("lazy_fixture_pkg/sub", "from .c import S\n", c="S = 's'\n")
    package("eager_fixture_pkg", "import os\nfrom .a import A\n", a="A = 1\n")
    package("collide_fixture_pkg", "from .a import a\n", a="a = 'value'\n")
    package("foreign_fixture_pkg", "from json import dumps\n")
    names = ("lazy_fixture_pkg", "eager_fixture_pkg", "collide_fixture_pkg", "foreign_fixture_pkg")
    monkeypatch.syspath_prepend(str(tmp_path))
    monkeypatch.setattr(entrypoint, "_LAZY_EXPORT_PACKAGES", names)

    import importlib
    pkg = importlib.import_module("lazy_fixture_pkg")
    assert not {"lazy_fixture_pkg.a", "lazy_fixture_pkg.b", "lazy_fixture_pkg.sub"} & set(sys.modules)
    assert pkg.__all__ == ["A", "S"] and {"A", "a", "b", "S", "sub"} <= set(dir(pkg))
    assert pkg.sub.c.S == "s"  # a submodule the eager init imported stays an attribute
    assert (pkg.A, pkg.a.A, pkg.b.B, pkg.S) == ("a", "a", "b", "s")
    assert "lazy_fixture_pkg.sub.c" in sys.modules
    with pytest.raises(AttributeError):
        pkg.MISSING

    assert importlib.import_module("eager_fixture_pkg").A == 1 and "eager_fixture_pkg.a" in sys.modules
    assert importlib.import_module("collide_fixture_pkg").a == "value" and "collide_fixture_pkg.a" in sys.modules
    assert importlib.import_module("foreign_fixture_pkg").dumps.__module__ == "json"


def test_collector_endpoint_still_registers_tracing(tmp_path, envelope_in_dict, monkeypatch):
    from verifier import tracing
    calls = []
    monkeypatch.setattr(tracing, "setup", calls.append)
    monkeypatch.setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "collector.tide-system.svc:4317")
    source = tmp_path / "in.json"
    source.write_text(json.dumps(envelope_in_dict(provider={"vendor": "unsupported", "model": "m"})))
    assert entrypoint.main(in_path=str(source), termination_message_path=str(tmp_path / "stub")) == 1
    assert calls == ["collector.tide-system.svc:4317"]


def test_exit_flushes_output_and_keeps_the_status(tmp_path):
    """The entrypoint skips interpreter teardown (seconds of CPU for the SDK
    object graph) but never the buffered output or the exit status."""
    result = _fresh_interpreter('import verifier.__main__ as m; print("buffered", end=""); m._exit(3)', tmp_path)
    assert (result.returncode, result.stdout) == (3, "buffered")


def test_exit_flushes_registered_tracing_before_leaving(monkeypatch):
    from verifier import tracing
    events = []
    monkeypatch.setattr(tracing, "shutdown", lambda: events.append("flushed"))
    monkeypatch.setattr(entrypoint.os, "_exit", events.append)
    entrypoint._exit(1)
    assert events == ["flushed", 1]

    def broken():
        raise RuntimeError("collector unreachable")
    monkeypatch.setattr(tracing, "shutdown", broken)
    events.clear()
    with pytest.raises(RuntimeError):
        entrypoint._exit(0)
    assert events == [0]  # the status still reaches the kernel


def test_module_entrypoint_fails_closed_through_fast_exit(tmp_path):
    stub = tmp_path / "stub"
    result = subprocess_module_run(tmp_path, TIDE_ENVELOPE_PATH=str(tmp_path / "missing" / "in.json"),
                                   TIDE_TERMINATION_MESSAGE_PATH=str(stub))
    assert result.returncode == 1, result.stderr
    assert "envelope-missing" in stub.read_text()


def subprocess_module_run(tmp_path, **env):
    import os
    import subprocess
    import sys
    return subprocess.run([sys.executable, "-m", "verifier"], capture_output=True, text=True, timeout=300, cwd=str(tmp_path),
                          env={**os.environ, "PYTHONPATH": str(Path(entrypoint.__file__).parents[1]), **env})
