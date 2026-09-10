#!/usr/bin/env python3
"""Bounded anonymous Learn MCP discovery/call, then offline production-SDK replay.

Raw third-party metadata/results stay in a private temporary directory. The
query is fixed public documentation text. No account credentials or inference.
Replay uses the client's explicit test transport; it does not qualify TLS/CNI.
"""
import argparse
import asyncio
import hashlib
import json
import os
from pathlib import Path
import signal
import ssl
import tempfile
import time
import urllib.request

ENDPOINT = "https://learn.microsoft.com/api/mcp"
QUERY = "Kubernetes concepts"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *_):
        return None


def main():
    from verifier import mcp_client as m
    import httpx2
    os.umask(0o077)
    parser = argparse.ArgumentParser()
    parser.add_argument("--replay-evidence", type=Path, help="Replay a previous private capture without network access")
    args = parser.parse_args()
    evidence = args.replay_evidence or Path(tempfile.mkdtemp(prefix="tide-mcp-compatibility-"))
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(),
                                        urllib.request.HTTPSHandler(context=ssl.create_default_context()))
    headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
    observations = []

    def request(method, params, identifier):
        if args.replay_evidence:
            raw = (evidence / (method.replace("/", "-") + ".wire")).read_bytes()
            if raw.startswith(b"event:") or raw.startswith(b"data:"):
                raw = next(line[5:].strip() for line in raw.splitlines() if line.startswith(b"data:"))
            return json.loads(raw)["result"]
        req = urllib.request.Request(ENDPOINT, data=json.dumps({"jsonrpc": "2.0", "id": identifier,
                                                               "method": method, "params": params}).encode(), headers=headers)
        start = time.monotonic()
        with opener.open(req, timeout=15) as response:
            raw = response.read(1024 * 1024 + 1)
            assert len(raw) <= 1024 * 1024, "response exceeded bound"
            (evidence / (method.replace("/", "-") + ".wire")).write_bytes(raw)
            if response.headers.get("Mcp-Session-Id"):
                headers["Mcp-Session-Id"] = response.headers["Mcp-Session-Id"]
            data = raw
            if "text/event-stream" in response.headers.get("Content-Type", ""):
                data = next(line[5:].strip() for line in raw.splitlines() if line.startswith(b"data:"))
            value = json.loads(data)
            observations.append({"method": method, "status": response.status, "bytes": len(raw),
                                 "durationMs": round((time.monotonic() - start) * 1000),
                                 "contentType": response.headers.get("Content-Type")})
            assert "result" in value, "server did not return a result"
            return value["result"]

    def deadline(*_):
        raise TimeoutError("compatibility collection exceeded absolute deadline")
    previous_alarm = signal.signal(signal.SIGALRM, deadline)
    signal.alarm(60)
    try:
        init = request("initialize", {"protocolVersion": "2025-11-25", "capabilities": {},
                      "clientInfo": {"name": "tide-compatibility-probe", "version": "1"}}, 1)
        protocol = init["protocolVersion"]
        headers["MCP-Protocol-Version"] = protocol
        # Complete the legacy lifecycle, without an unbounded GET stream.
        notification = urllib.request.Request(ENDPOINT, data=b'{"jsonrpc":"2.0","method":"notifications/initialized"}', headers=headers)
        if not args.replay_evidence:
            with opener.open(notification, timeout=15) as response:
                assert len(response.read(4097)) <= 4096
        catalog = request("tools/list", {}, 2)
        assert "nextCursor" not in catalog, "catalog requires unqualified pagination"
        selected = next(tool for tool in catalog["tools"] if tool["name"] == "microsoft_docs_search")
        result = request("tools/call", {"name": selected["name"], "arguments": {"query": QUERY}}, 3)
        # Replay exact server schema, capabilities and result through the SDK.
        # Only the name is prefixed, matching the adopted gateway's alias.
        snapshot = {"gateway": "shared-tools", "url": "https://gateway.tools.svc.cluster.local:8443/mcp",
            "revision": "learn-probe-v1", "protocol": protocol, "caSecretName": "gateway-ca",
            "namespace": "fixture", "projectUID": "fixture", "role": "executor", "dispatchID": "fixture",
            "digest": "a" * 64, "limits": {"maxCalls": 1, "maxResultBytes": 1024 * 1024, "timeoutSeconds": 5},
            "tools": [{"readOnly": True, "server": "learn", "name": selected["name"],
                       "schemaDigest": "b" * 64, "inputSchema": selected["inputSchema"],
                       **({"outputSchemaDigest": "c" * 64, "outputSchema": selected["outputSchema"]} if "outputSchema" in selected else {})}]}
        replayed = []
        gateway_handshake = False
        def wire(req):
            body = json.loads(req.content)
            method = body["method"]
            replayed.append(method)
            if "id" not in body:
                return httpx2.Response(202)
            if method == "initialize":
                payload = {**init, "protocolVersion": "2025-11-25"} if gateway_handshake else init
            elif method == "tools/list":
                payload = {"tools": [{**selected, "name": "learn_" + selected["name"]}]}
            elif method == "tools/call":
                assert body["params"]["arguments"] == {"query": QUERY}
                payload = result
            else:
                raise AssertionError(method)
            return httpx2.Response(200, headers={"content-type": "application/json"},
                                   json={"jsonrpc": "2.0", "id": body["id"], "result": payload})
        async def replay():
            bridge = m.MCPBridge(m.validate_grant(snapshot, "executor"), [])
            async with bridge.connect(http=httpx2.AsyncClient(transport=httpx2.MockTransport(wire))):
                text = await bridge.call("learn_" + selected["name"], {"query": QUERY})
                assert text
        try:
            asyncio.run(replay())
            compatible = True
        except Exception as error:
            compatible = False
            observations.append({"replayErrorType": type(error).__name__, "replayError": str(error)[:160] if isinstance(error, m.MCPError) else "SDK error"})
        # Isolate the next compatibility boundary under a supported gateway-side
        # handshake. This is a synthetic handshake, not proof of translation.
        gateway_handshake = True
        snapshot["protocol"] = "2025-11-25"
        gateway_replay = "passed"
        try:
            asyncio.run(replay())
        except Exception as error:
            def reasons(exc):
                if isinstance(exc, BaseExceptionGroup):
                    return [reason for child in exc.exceptions for reason in reasons(child)]
                return [str(exc)[:160] if isinstance(exc, m.MCPError) else type(exc).__name__]
            gateway_replay = reasons(error)
        report = {"gatewayHandshakeReplay": gateway_replay, "endpoint": ENDPOINT, "protocol": protocol, "tools": [t["name"] for t in catalog["tools"]],
                  "selected": selected["name"], "inputSchema": selected["inputSchema"],
                  "outputSchemaPresent": "outputSchema" in selected, "resultTypes": [c["type"] for c in result.get("content", [])],
                  "schemaSHA256": hashlib.sha256(json.dumps(selected["inputSchema"], sort_keys=True).encode()).hexdigest(),
                  "sdkReplayPassed": compatible, "replayedMethods": replayed, "observations": observations,
                  "gate_decision": "BLOCKED", "scope": "metadata/call compatibility; no full gateway or manager qualification"}
        (evidence / ("replay-report.json" if args.replay_evidence else "report.json")).write_text(json.dumps(report, indent=2))
        print(json.dumps(report, indent=2))
    finally:
        signal.alarm(0)
        signal.signal(signal.SIGALRM, previous_alarm)
        print("Local evidence: " + str(evidence))


if __name__ == "__main__":
    main()
