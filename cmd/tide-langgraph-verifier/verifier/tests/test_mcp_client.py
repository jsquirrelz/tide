"""Official SDK and LangGraph tests with deterministic HTTP responses; no LLMs."""
import asyncio
import json
from pathlib import Path
import ssl
from types import SimpleNamespace

import httpcore2
import httpx2
import pytest
from langchain_core.messages import AIMessage

from verifier import agent, mcp_client as m
from verifier.tests.test_agent import FakeToolCallingModel


@pytest.mark.parametrize("filename", ["mcp_grant_golden.json", "mcp_output_grant_golden.json"])
def test_shared_go_issued_grant_golden(filename):
    root = next(p for p in Path(__file__).resolve().parents if (p / "go.mod").exists())
    snapshot = json.loads((root / "pkg/dispatch/testdata" / filename).read_text())
    parsed = m.validate_grant(snapshot, "executor")
    assert parsed == snapshot
    parsed["tools"][0]["inputSchema"]["required"].clear()
    assert snapshot["tools"][0]["inputSchema"]["required"] == ["key"]


def grant(protocol="2026-07-28"):
    return {"gateway": "shared-tools", "url": "https://gateway.mcp-gateway.svc.cluster.local:8443/mcp",
            "revision": "v1", "protocol": protocol, "caSecretName": "gateway-ca",
            "namespace": "project-a", "projectUID": "uid-a", "role": "executor", "dispatchID": "dispatch-a",
            "digest": "a" * 64, "limits": {"maxCalls": 2, "maxResultBytes": 4096, "timeoutSeconds": 1},
            "tools": [{"readOnly": True, "server": "docs", "name": "read", "schemaDigest": "b" * 64,
                       "inputSchema": {"type": "object", "properties": {"key": {"type": "string"}},
                                       "required": ["key"], "additionalProperties": False}}]}


class Wire:
    def __init__(self, snapshot):
        self.snapshot = snapshot
        self.calls = []
        self.change = None

    def __call__(self, request):
        body = json.loads(request.content)
        method = body["method"]
        self.calls.append(body)
        if "id" not in body:
            return httpx2.Response(202)
        result = {"resultType": "complete", "ttlMs": 0, "cacheScope": "private"}
        if method == "server/discover":
            result.update(supportedVersions=["2026-07-28", "2025-11-25"], capabilities={"tools": {}})
        elif method == "initialize":
            result = {"protocolVersion": self.snapshot["protocol"], "capabilities": {"tools": {}},
                      "serverInfo": {"name": "fixture", "version": "1"}}
        elif method == "tools/list":
            result["tools"] = [{"name": "docs_read", "inputSchema": self.snapshot["tools"][0]["inputSchema"]}]
            if "outputSchema" in self.snapshot["tools"][0]:
                result["tools"][0]["outputSchema"] = self.snapshot["tools"][0]["outputSchema"]
        elif method == "tools/call":
            result.update(content=[{"type": "text", "text": "fixture fact"}], isError=False)
        else:
            raise AssertionError(method)
        if self.change:
            self.change(method, result)
        payload = json.dumps({"jsonrpc": "2.0", "id": body["id"], "result": result}).encode()
        if method == "tools/call":
            return httpx2.Response(200, headers={"content-type": "text/event-stream"},
                                   content=b"event: message\ndata: " + payload + b"\n\n")
        return httpx2.Response(200, headers={"content-type": "application/json"}, content=payload)


@pytest.mark.parametrize("protocol", ["2025-06-18", "2025-11-25", "2026-07-28"])
def test_official_sdk_discovery_sse_and_call_budget(protocol):
    async def run():
        snapshot = grant(protocol)
        wire, receipts = Wire(snapshot), []
        bridge = m.MCPBridge(m.validate_grant(snapshot, "executor"), receipts)
        async with bridge.connect(http=httpx2.AsyncClient(transport=httpx2.MockTransport(wire))) as client:
            assert await client.call("docs_read", {"key": "fact"}) == "fixture fact"
            assert await client.call("docs_read", {"key": "again"}) == "fixture fact"
            with pytest.raises(m.MCPError):
                await client.call("docs_read", {"key": "exhausted"})
        assert len([c for c in wire.calls if c["method"] == "tools/call"]) == 2
        assert len(receipts) == 2 and all(r["outcome"] == "success" for r in receipts)
        assert "fixture fact" not in json.dumps(receipts)
    asyncio.run(run())


@pytest.mark.parametrize("case", ["valid", "empty-text", "missing", "invalid", "overflow", "added", "removed", "changed", "image"])
def test_pinned_structured_results_and_drift(case):
    async def run():
        snapshot = grant("2025-11-25")
        schema = {"type": "object", "properties": {"fact": {"type": "string"}}, "required": ["fact"], "additionalProperties": False}
        if case != "added":
            snapshot["tools"][0].update(outputSchema=schema, outputSchemaDigest="c" * 64)
        wire, receipts = Wire(snapshot), []
        bridge = m.MCPBridge(m.validate_grant(snapshot, "executor"), receipts)
        async with bridge.connect(http=httpx2.AsyncClient(transport=httpx2.MockTransport(wire))):
            def change(method, result):
                if method == "tools/list":
                    if case == "removed":
                        result["tools"][0].pop("outputSchema")
                    if case == "changed":
                        result["tools"][0]["outputSchema"] = {"type": "object"}
                if method == "tools/call":
                    result["structuredContent"] = {"fact": 42 if case == "invalid" else "x" * 5000 if case == "overflow" else "approved fact"}
                    result["content"] = [{"type": "text", "text": "UNVALIDATED COMPANION"}]
                    if case == "empty-text":
                        result["content"] = []
                    if case == "missing":
                        del result["structuredContent"]
                        result["content"] = [{"type": "text", "text": '{"fact":"text must not substitute"}'}]
                    if case == "image":
                        result["content"] = [{"type": "image", "data": "eA==", "mimeType": "image/png"}]
            wire.change = change
            if case in ("valid", "empty-text"):
                assert json.loads(await bridge.call("docs_read", {"key": "fact"})) == {"fact": "approved fact"}
                assert receipts[0]["outputSchemaDigest"] == "c" * 64
            else:
                with pytest.raises(m.MCPError):
                    await bridge.call("docs_read", {"key": "fact"})
                with pytest.raises(m.MCPError, match="already failed"):
                    await bridge.call("docs_read", {"key": "retry"})
                assert receipts[0]["outcome"] == "failed"
            assert not any(s in json.dumps(receipts) for s in ("UNVALIDATED", "approved fact"))
        expected_calls = 0 if case in ("removed", "changed") else 1
        assert sum(c["method"] == "tools/call" for c in wire.calls) == expected_calls
    asyncio.run(run())


@pytest.mark.parametrize("fields", [
    {"outputSchema": {"type": "object"}}, {"outputSchemaDigest": "c" * 64},
    {"outputSchema": None, "outputSchemaDigest": "c" * 64},
    {"outputSchema": {"type": "object", "pattern": "x"}, "outputSchemaDigest": "c" * 64},
    {"outputSchema": {"type": "object"}, "outputSchemaDigest": "invalid"},
])
def test_output_grant_requires_valid_pair(fields):
    snapshot = grant()
    snapshot["tools"][0].update(fields)
    with pytest.raises(m.MCPError, match="invalid grant"):
        m.validate_grant(snapshot, "executor")


@pytest.mark.parametrize("value,allowed", [("revision:1", True), ("a" * 253, True), ("a" * 254, False), ("a/b", False)])
def test_opaque_identity_matches_go_contract(value, allowed):
    snapshot = grant()
    snapshot["revision"] = value
    if allowed:
        assert m.validate_grant(snapshot, "executor")["revision"] == value
    else:
        with pytest.raises(m.MCPError):
            m.validate_grant(snapshot, "executor")


@pytest.mark.parametrize("case", ["schema", "rename", "extra", "pagination", "output-schema", "is-error", "image", "overflow", "input-required", "arguments", "timeout"])
def test_sdk_failures_are_terminal_without_continuation_or_raw_errors(case):
    async def run():
        snapshot = grant()
        wire, receipts = Wire(snapshot), []
        bridge = m.MCPBridge(snapshot, receipts)
        async with bridge.connect(http=httpx2.AsyncClient(transport=httpx2.MockTransport(wire))):
            def change(method, result):
                if method == "tools/list":
                    if case == "schema":
                        result["tools"][0]["inputSchema"] = {"type": "object"}
                    if case == "rename":
                        result["tools"][0]["name"] = "renamed"
                    if case == "extra":
                        result["tools"].append(dict(result["tools"][0], name="unapproved"))
                    if case == "pagination":
                        result["nextCursor"] = "repeated"
                    if case == "output-schema":
                        result["tools"][0]["outputSchema"] = {"type": "object"}
                if method == "tools/call":
                    if case == "is-error":
                        result["isError"] = True
                    if case == "image":
                        result["content"] = [{"type": "image", "data": "YWJj", "mimeType": "image/png"}]
                    if case == "overflow":
                        result["content"][0]["text"] = "x" * 4097
                    if case == "input-required":
                        result.clear()
                        result.update(resultType="input_required", inputRequests={}, requestState="private-state")
            wire.change = change
            if case == "timeout":
                async def hang():
                    await asyncio.sleep(30)
                bridge.discover = hang
            with pytest.raises(m.MCPError, match="^mcp tool call failed$"):
                await bridge.call("docs_read", {"key": 42 if case == "arguments" else "PRIVATE"})
            with pytest.raises(m.MCPError, match="already failed"):
                await bridge.call("docs_read", {"key": "retry"})
        assert len(receipts) == 1 and receipts[0]["outcome"] == "failed"
        assert "PRIVATE" not in json.dumps(receipts)
        assert len([c for c in wire.calls if c["method"] == "tools/call"]) <= 1
    asyncio.run(run())


@pytest.mark.parametrize("mutation", [
    lambda g: g.update(role="reduce"), lambda g: g.update(url="https://169.254.169.254/mcp"),
    lambda g: g.update(url=g["url"] + "?x=1"), lambda g: g.update(protocol="unknown"),
    lambda g: g["tools"][0].update(readOnly=False), lambda g: g["tools"].append(g["tools"][0]),
    lambda g: g["limits"].update(maxCalls=True), lambda g: g["tools"][0]["inputSchema"].update({"$ref": "https://private.invalid"}),
    lambda g: g["tools"][0]["inputSchema"]["properties"]["key"].update({"x-mcp-header": "Authorization"}),
    lambda g: g["tools"][0]["inputSchema"]["properties"]["key"].update({"pattern": "(a+)+$"}),
])
def test_invalid_grants_fail_closed(mutation):
    snapshot = grant()
    mutation(snapshot)
    with pytest.raises(m.MCPError, match="^mcp invalid grant$"):
        m.validate_grant(snapshot, "executor")


class Pool:
    def __init__(self, response):
        self.response, self.calls = response, 0

    async def handle_async_request(self, request):
        self.calls += 1
        return self.response

    async def aclose(self):
        pass


@pytest.mark.parametrize("case", ["redirect", "401", "403", "compressed", "length", "chunked", "duplicate", "path", "get"])
def test_transport_denies_before_sdk_parsing_and_closes(case):
    async def run():
        closed = []
        class Stream:
            async def __aiter__(self):
                yield b'{"result":1,"result":2}' if case == "duplicate" else b"x" * 5000
            async def aclose(self):
                closed.append(True)
        headers = [(b"content-type", b"application/json")]
        if case == "compressed":
            headers.append((b"content-encoding", b"gzip"))
        if case == "length":
            headers.append((b"content-length", b"999999999"))
        response = httpcore2.Response(307 if case == "redirect" else int(case) if case in ("401", "403") else 200,
                                     headers=headers, content=Stream())
        pool = Pool(response)
        transport = m.GatewayTransport(grant(), ssl.create_default_context(), pool=pool)
        async with httpx2.AsyncClient(transport=transport) as http:
            with pytest.raises(m.MCPError):
                await http.request("GET" if case == "get" else "POST", grant()["url"] + ("/other" if case == "path" else ""),
                                   json={"method": "tools/call"})
        assert pool.calls == (0 if case in ("path", "get") else 1)
        assert bool(closed) == bool(pool.calls)
    asyncio.run(run())


@pytest.mark.parametrize("address,allowed", [("10.1.2.3", True), ("127.0.0.1", False), ("169.254.169.254", False),
                                           ("8.8.8.8", False), ("::1", False), ("::ffff:10.1.2.3", False)])
def test_dns_is_checked_at_connection_time_and_dials_numeric(monkeypatch, address, allowed):
    async def run():
        backend = m.GatewayNetwork("gateway.tools.svc.cluster.local", 8443)
        calls = []
        async def resolve(*args, **kwargs):
            return [(2, 1, 6, "", (address, 8443))]
        async def connect(host, port, **kwargs):
            calls.append((host, port))
            return "connected"
        monkeypatch.setattr(asyncio.get_running_loop(), "getaddrinfo", resolve)
        monkeypatch.setattr(backend.backend, "connect_tcp", connect)
        if allowed:
            assert await backend.connect_tcp(backend.host, 8443) == "connected"
            assert calls == [(address, 8443)]
        else:
            with pytest.raises(m.MCPError):
                await backend.connect_tcp(backend.host, 8443)
            assert not calls
    asyncio.run(run())


def test_actual_langgraph_executor_calls_official_sdk_and_owns_cleanup(monkeypatch):
    snapshot = grant()
    wire, receipts = Wire(snapshot), []
    original = m.MCPBridge.connect
    def connect(self):
        return original(self, http=httpx2.AsyncClient(transport=httpx2.MockTransport(wire)))
    monkeypatch.setattr(m.MCPBridge, "connect", connect)
    model = FakeToolCallingModel(messages=iter([
        AIMessage(content="", tool_calls=[{"name": "docs_read", "args": {"key": "fact"}, "id": "mcp-1"}]),
        AIMessage(content="used fixture fact"),
    ]))
    assert agent.run_agent(model, "read approved fact", role="executor", mcp_grant=snapshot,
                           mcp_receipts=receipts) == "used fixture fact"
    assert len(receipts) == 1 and receipts[0]["outcome"] == "success"
    assert any(c["method"] == "tools/call" for c in wire.calls)


@pytest.mark.parametrize("name", ["submit_task", "submit_stage", "remove_child"])
def test_an_mcp_tool_cannot_take_the_name_of_a_draft_tool(name):
    model = FakeToolCallingModel(messages=iter([AIMessage(content="done")]))
    with pytest.raises(ValueError, match="collision"):
        agent.build_agent_for_role(model, "planner", level="stage", mcp_tools=[SimpleNamespace(name=name)])


def test_reducer_never_receives_mcp_tools():
    model = FakeToolCallingModel(messages=iter([AIMessage(content="done")]))
    with pytest.raises(ValueError):
        agent.build_agent_for_role(model, "reduce", mcp_tools=[SimpleNamespace(name="docs_read")])


def test_waiting_for_other_call_is_inside_deadline():
    async def run():
        bridge = m.MCPBridge(grant(), [])
        bridge.grant["limits"]["timeoutSeconds"] = 0.02
        await bridge.lock.acquire()
        try:
            with pytest.raises(m.MCPError, match="deadline"):
                await bridge.call("docs_read", {"key": "fact"})
            assert bridge.failed
        finally:
            bridge.lock.release()
    asyncio.run(run())


def test_startup_timeout_closes_http_client():
    async def run():
        snapshot = grant()
        snapshot["limits"]["timeoutSeconds"] = 0.02
        async def hang(request):
            await asyncio.sleep(10)
        http = httpx2.AsyncClient(transport=httpx2.MockTransport(hang))
        bridge = m.MCPBridge(snapshot, [])
        with pytest.raises(BaseException):
            async with bridge.connect(http=http):
                pytest.fail("must not enter an uninitialized connection")
        assert http.is_closed
    asyncio.run(run())


@pytest.mark.parametrize("role", ["planner", "executor", "verifier"])
def test_entrypoint_threads_grant_and_writes_only_metadata(monkeypatch, tmp_path, envelope_in_dict, role):
    from verifier import __main__ as entrypoint, envelope
    snapshot = grant()
    snapshot["role"] = role
    payload = envelope_in_dict(role=role, mcp=snapshot, level="stage" if role == "planner" else "task")
    path = tmp_path / "in.json"
    path.write_text(json.dumps(payload))
    monkeypatch.setattr(entrypoint.commit, "ensure_worktree", lambda *args: None)
    called = []
    def run(*args, **kwargs):
        called.append(kwargs)
        assert kwargs["mcp_grant"] == snapshot
        kwargs["mcp_receipts"].append({"outcome": "failed"})
        raise m.MCPError("mcp tool call failed")
    assert entrypoint.main(in_path=str(path), termination_message_path=str(tmp_path / "stub.json"),
                           build_model=lambda env: object(), run_agent_fn=run) == 1
    assert len(called) == 1
    assert json.loads((tmp_path / "mcp-receipts.json").read_text()) == {"receipts": [{"outcome": "failed"}]}
    assert json.loads((tmp_path / "out.json").read_text())["exitCode"] == 1
