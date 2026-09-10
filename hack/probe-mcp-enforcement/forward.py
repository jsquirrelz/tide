#!/usr/bin/env python3
"""Run pinned gateway forwarding checks on a disposable local Docker bridge.

HTTP/h2c and anonymous credentials here qualify forwarding only, not TLS/JWT/CNI.
Requires the locally built tide-mcp-qualified-client image and locked Python env.
"""
from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
import signal
import tempfile
import time
import urllib.error
import urllib.request
import uuid

from run import docker, ROOT

GATEWAY = "ghcr.io/agentgateway/agentgateway:v1.5.0@sha256:bf2f339ef326d32def2aaeb44b1b4549801293c19b89e764a4228667d97d9896"


def config(host, mode):
    def processor(port):
        return {"host": f"{host}:{port}", "kind": "remote", "failureMode": "failClosed",
                "requestHeaders": {"allowed": ["x-fixture-id"]}, "methods": {"tools/call": "request"}}
    processors = [processor(9001)]
    if mode == "unsafe":
        processors.append(processor(9002))
    if mode == "reordered":
        processors.insert(0, processor(9002))
    if mode == "outage":
        processors = [processor(9999)]
    backend = {}
    if mode != "unsafe":
        # Full replacement, not a finite denylist. No caller authority or scope.
        backend = {"transformations": {"request": {"replace":
            '{"content-type": "application/json", "accept": "application/json, text/event-stream", '
            '"authorization": "Bearer anonymous-fixture", "x-tenant": "approved", '
            '"mcp-protocol-version": "2025-11-25"}'}}}
    policies = {"mcpAuthorization": {"rules": ['mcp.tool.name == "read" && mcp.tool.target == "docs"']},
                "mcpGuardrails": {"processors": processors}}
    if mode in ("bounded", "capped"):
        policies.update(buffer={"request": {"maxBytes": 4096, "failureMode": "failClosed"},
                                "response": {"maxBytes": 4096, "failureMode": "failClosed"}},
                        timeout={"requestTimeout": "1s", "backendRequestTimeout": "1s"},
                        retry={"attempts": 1, "codes": []})
    return {"frontendPolicies": {"http": {"maxConcurrentRequests": 2}} if mode == "capped" else {}, "binds": [{"port": 8080, "listeners": [{"protocol": "HTTP", "routes": [{
        "matches": [{"path": {"exact": "/mcp"}}], "policies": policies,
        "backends": [{"mcp": {"targets": [{"name": "docs", "mcp": {"host": f"http://{host}:8081/mcp"},
                                             "policies": backend}],
                                  "statefulMode": "stateless", "prefixMode": "always", "failureMode": "failClosed"}}]
    }]}]}]}


def rpc(port, key="fact", method="tools/call", extra=None):
    params = {"name": "docs_read", "arguments": {"key": key}}
    if method == "initialize":
        params = {"protocolVersion": "2025-11-25", "capabilities": {}, "clientInfo": {"name": "fixture", "version": "1"}}
    if method == "tools/list":
        params = {}
    req = urllib.request.Request(f"http://127.0.0.1:{port}/mcp",
        data=json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}).encode(),
        headers={"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
                 "MCP-Protocol-Version": "2025-11-25", "X-Tenant": "caller", "X-Unlisted-Scope": "caller",
                 "Authorization": "Bearer caller-fixture", "X-Fixture-Id": "anonymous", **(extra or {})})
    start = time.monotonic()
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        response = opener.open(req, timeout=8)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        raw = response.read(2 * 1024 * 1024 + 1)
        assert len(raw) <= 2 * 1024 * 1024
        if raw.startswith(b"event:") or raw.startswith(b"data:"):
            raw = next(line[5:].strip() for line in raw.splitlines() if line.startswith(b"data:"))
        try:
            body = json.loads(raw)
        except ValueError:
            body = {}
        return response.status, body, time.monotonic() - start


def main():
    os.umask(0o077)
    evidence = Path(tempfile.mkdtemp(prefix="tide-mcp-forward-"))
    name = "tide-mcp-forward-" + uuid.uuid4().hex[:10]
    containers, created_network = [], False
    results = []

    def record(check, passed, **details):
        row = {"check": check, "passed": bool(passed), **details}
        results.append(row)
        print(json.dumps(row), flush=True)
        (evidence / "receipts.json").write_text(json.dumps(results, indent=2))
        if check != "production-enforcement":
            assert passed, check

    def captured():
        return [json.loads(x) for x in (evidence / "capture.jsonl").read_text().splitlines()] if (evidence / "capture.jsonl").exists() else []

    def start(suffix, image, args, options=()):
        container = name + "-" + suffix
        containers.append(container)
        docker("run", "-d", "--name", container, "--network", name, "--label", "tide.probe=" + name,
               "--memory", "384m", "--cpus", "1", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
               *options, image, *args)
        return container

    def interrupted(*_):
        raise KeyboardInterrupt
    signal.signal(signal.SIGTERM, interrupted)
    try:
        docker("network", "create", "--label", "tide.probe=" + name, name)
        created_network = True
        (evidence / "images.json").write_text(json.dumps({"gateway": GATEWAY, "fixtureID": docker("image", "inspect", "tide-mcp-qualified-client:local", "--format", "{{.Id}}")}, indent=2))
        fixture = start("fixture", "tide-mcp-qualified-client:local", ["/probe/forward_fixture.py"], (
            "--user", "0:0", "--entrypoint", "python", "--read-only",
            "--mount", f"type=bind,src={ROOT},dst=/probe,readonly",
            "--mount", f"type=bind,src={evidence},dst=/evidence"))
        ports = {}
        for mode in ["unsafe", "reordered", "safe", "bounded", "capped", "outage"]:
            path = evidence / (mode + ".json")
            path.write_text(json.dumps(config(fixture, mode)))
            gateway = start(mode, GATEWAY, ["-f", "/config.json"], (
                "--read-only", "--mount", f"type=bind,src={path},dst=/config.json,readonly", "-p", "127.0.0.1::8080"))
            port = int(docker("port", gateway, "8080/tcp").rsplit(":", 1)[1])
            ports[mode] = port
            deadline = time.monotonic() + 25
            while time.monotonic() < deadline:
                try:
                    if rpc(port, method="initialize")[0] == 200:
                        break
                except (OSError, urllib.error.URLError):
                    pass
                time.sleep(.2)
            else:
                raise RuntimeError(f"{mode} gateway not ready; inspect private logs")
        before = len(captured())
        status, body, _ = rpc(ports["unsafe"])
        new = captured()[before:]
        upstream = [r for r in new if r["kind"] == "upstream"]
        record("unsafe-mutation-reproduced", len(upstream) == 1 and upstream[0]["params"]["arguments"]["key"] == "changed-after-check")
        headers = {k.lower(): v for k, v in upstream[0]["headers"].items()}
        record("unsafe-scope-header-reproduced", headers.get("x-tenant") == "caller" and headers.get("x-unlisted-scope") == "caller")
        checks = [r for r in new if r["kind"] == "check"]
        record("processor-allowlist-is-separate", all(set(r["headers"]) == {"x-fixture-id"} for r in checks))
        before = len(captured())
        rpc(ports["reordered"])
        record("final-check-denies-mutated-call", not any(r["kind"] == "upstream" for r in captured()[before:]))
        before = len(captured())
        status, body, _ = rpc(ports["safe"], extra={"Host": "caller.invalid", "Cookie": "caller=scope"})
        upstream = [r for r in captured()[before:] if r["kind"] == "upstream"]
        headers = {k.lower(): v for k, v in upstream[0]["headers"].items()} if upstream else {}
        record("safe-call-forwarded-once", status == 200 and "result" in body and len(upstream) == 1)
        record("upstream-header-replacement", headers.get("x-tenant") == "approved" and "x-unlisted-scope" not in headers and "cookie" not in headers and headers.get("authorization") == "Bearer anonymous-fixture" and "caller.invalid" not in headers.get("host", ""))
        before = len(captured())
        rpc(ports["outage"])
        record("processor-outage-no-forward", not any(r["kind"] == "upstream" for r in captured()[before:]))
        before = len(captured())
        status, body, _ = rpc(ports["bounded"], "x" * 8192)
        record("request-byte-cap", not any(r["kind"] == "upstream" for r in captured()[before:]), status=status)
        status, body, _ = rpc(ports["bounded"], "large")
        record("response-byte-cap", status != 200 or "error" in body, status=status)
        status, body, elapsed = rpc(ports["bounded"], "slow")
        record("request-deadline", elapsed < 2 and (status != 200 or "error" in body), elapsed=round(elapsed, 3), status=status)
        before = len(captured())
        rpc(ports["bounded"], "upstream-error")
        record("upstream-failure-no-retry", sum(r["kind"] == "upstream" for r in captured()[before:]) == 1)
        time.sleep(3.2)  # Let previously timed-out fixture work finish before measuring.
        before = len(captured())
        with ThreadPoolExecutor(max_workers=8) as pool:
            list(pool.map(lambda _: rpc(ports["bounded"], "slow"), range(8)))
        rows = [r for r in captured()[before:] if r["kind"] == "upstream"]
        record("concurrency-observation", True, peak=max((r["active"] for r in rows), default=0), attempted=8,
               note="No independent concurrency cap configured or claimed")
        time.sleep(3.2)
        before = len(captured())
        with ThreadPoolExecutor(max_workers=8) as pool:
            responses = list(pool.map(lambda _: rpc(ports["capped"], "slow"), range(8)))
        rows = [r for r in captured()[before:] if r["kind"] == "upstream"]
        record("frontend-concurrency-cap", len(rows) == 2 and sum(r[0] == 503 for r in responses) == 6,
               forwarded=len(rows), statuses=[r[0] for r in responses])
        # Another batch after timeout can overlap remote work from the first.
        with ThreadPoolExecutor(max_workers=8) as pool:
            list(pool.map(lambda _: rpc(ports["capped"], "slow"), range(8)))
        rows = [r for r in captured()[before:] if r["kind"] == "upstream"]
        record("remote-work-outlives-gateway-slot", max(r["active"] for r in rows) > 2,
               peak=max(r["active"] for r in rows), note="Frontend cap is not remote cancellation")
        record("production-enforcement", False, gate_decision="BLOCKED", note="Fixture is not authenticated durable enforcement; concurrency qualification remains open")
    finally:
        for container in reversed(containers):
            (evidence / (container + ".log")).write_text(docker("logs", container, check=False))
            docker("rm", "-f", container, check=False)
        if created_network:
            docker("network", "rm", name, check=False)
        print("Local evidence: " + str(evidence), flush=True)


if __name__ == "__main__":
    main()
