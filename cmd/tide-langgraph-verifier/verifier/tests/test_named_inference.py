"""Production entrypoint + installed SDK + actual role graphs, no model calls."""
import copy
import hashlib
import json
from pathlib import Path

import httpx
import pytest

from verifier import __main__ as entrypoint, envelope, inference
from .conftest import _repo_root, FIXTURE_BASE_BRANCH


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


@pytest.mark.parametrize("role", ["planner", "executor", "verifier"])
@pytest.mark.parametrize("include_usage", [True, False])
def test_real_entrypoint_sdk_role_graphs(tmp_path, fixture_worktree, envelope_in_dict, monkeypatch, role, include_usage):
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    requests = []
    def handle(request):
        body = json.loads(request.content)
        requests.append(body)
        assert str(request.url) == "https://127.0.0.1:8443/openai/v1/chat/completions"
        assert request.headers["Authorization"] == "Bearer test-signed-token"
        assert body["model"] == "fixture-coder"
        tool_names = {t["function"]["name"] for t in body.get("tools", [])}
        message = {"role": "assistant", "content": "completed"}
        tool_call = None
        if len(requests) == 1:
            name, args = ("write_file", {"path": "result.txt", "content": "fixture result"}) if role == "executor" else ("git_read", {"git_args": "show HEAD:README.md"})
            tool_call = (name, args)
        elif role == "planner":
            tool_call = ("ChildCRDEmission", {"planning_markdown": "# Fixture plan\n", "children": [{"kind": "Task", "name": "fixture-task", "prompt": "write result", "spec": {"planRef": "fixture-plan", "promptPath": "children/task.json", "declaredOutputPaths": ["result.txt"], "filesTouched": ["result.txt"]}}]})
        elif role == "verifier":
            tool_call = ("GateDecision", {"verdict": "APPROVED", "summary": "fixture passed", "findings": []})
        if tool_call:
            name, args = tool_call
            assert name in tool_names
            message = {"role": "assistant", "content": None, "tool_calls": [{"id": f"call_{len(requests)}", "type": "function", "function": {"name": name, "arguments": json.dumps(args)}}]}
        response = {"id": "fixture", "object": "chat.completion", "created": 1, "model": "fixture-coder", "choices": [{"index": 0, "message": message, "finish_reason": "tool_calls" if tool_call else "stop"}]}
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
        source, _ = load_env(tmp_path, envelope_in_dict, role=role, level="plan" if role == "planner" else "task", branch=FIXTURE_BASE_BRANCH, declaredOutputPaths=["result.txt"], **({"verify": {"commands": ["test -f README.md"], "gateCommand": "test -f README.md"}} if role == "verifier" else {}))
        status = entrypoint.main(in_path=str(source), termination_message_path=str(tmp_path / "stub"))
    out = json.loads((tmp_path / "out.json").read_text())
    assert status == 0, json.dumps(out)
    assert len(requests) == 2
    assert any(m.get("role") == "tool" and m.get("tool_call_id") == "call_1" for m in requests[1]["messages"])
    assert out["usage"]["endpointDigest"] == provider_fixture()["endpoint"]["digest"]
    assert out["usage"]["costUnknown"] is not include_usage
    if role == "executor":
        assert (fixture_worktree / "result.txt").read_text() == "fixture result"
        assert out["git"]["headSHA"]
    elif role == "planner":
        assert len(out["childCRDs"]) == 1
    else:
        assert out["verdict"]["verdict"] == "APPROVED"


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
