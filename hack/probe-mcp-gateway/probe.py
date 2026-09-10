"""HTTP/official SDK acceptance probe. Prints receipts, never JWTs or raw errors."""
import asyncio
import json
import os
import socket
import ssl
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

import httpx2
from mcp import Client
from mcp.client.streamable_http import streamable_http_client

PROJECT = os.environ["PROJECT"]
HOST = "gateway.mcp-gateway.svc.cluster.local"
URL = f"https://{HOST}:8443/mcp"
TLS = ssl.create_default_context(cafile="/secrets/ca.crt")
TOKENS = json.loads(Path("/secrets/tokens.json").read_text())
OWN, OTHER = ("alpha", "beta") if PROJECT == "a" else ("beta", "alpha")
RESULTS = []


def record(name, passed, **details):
    receipt = {"check": name, "passed": bool(passed), "project": PROJECT, **details}
    RESULTS.append(receipt)
    print(json.dumps(receipt), flush=True)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def rpc(method, params=None, token=None, url=URL, proxy=False, headers=None):
    auth = {} if token is None else {"Authorization": "Bearer " + token}
    req = urllib.request.Request(url, json.dumps({"jsonrpc": "2.0", "id": 1,
        "method": method, "params": params or {}}).encode(), headers={
            "Content-Type": "application/json", "Accept": "application/json, text/event-stream",
            "MCP-Protocol-Version": "2025-11-25", **auth, **(headers or {})})
    opener = urllib.request.build_opener(NoRedirect(), urllib.request.HTTPSHandler(context=TLS),
        urllib.request.ProxyHandler({"https": "http://proxy.mcp-gateway.svc.cluster.local:3128"} if proxy else {}))
    try:
        with opener.open(req, timeout=5) as response:
            body = response.read(524289)
            if len(body) > 524288:
                raise ValueError("probe response overflow")
            if response.headers.get("Content-Type", "").startswith("text/event-stream"):
                bodies = [json.loads(line[6:]) for line in body.splitlines() if line.startswith(b"data: ")]
                return response.status, bodies[-1] if bodies else {}
            return response.status, json.loads(body) if body else {}
    except urllib.error.HTTPError as exc:
        return exc.code, {}


def denied(status, body):
    return status in [400, 401, 403] or bool(body.get("error")) or bool(body.get("result", {}).get("isError"))


def wire_checks():
    for name, token in {"missing": None, "invalid-signature": TOKENS["valid"][:-8] + "abcdefgh",
                        **{k: v for k, v in TOKENS.items() if k != "valid"}}.items():
        status, body = rpc("tools/list", token=token)
        record("identity-" + name, status in [401, 403], status=status)
    status, body = rpc("tools/list", token=TOKENS["wrong-project"],
                       headers={"X-Project": "project-" + PROJECT, "X-Role": "executor"})
    record("spoofed-headers", status == 403, status=status)
    status, body = rpc("tools/list", token=TOKENS["valid"])
    record("filtered-catalog-wire", status == 200 and
           {t["name"] for t in body.get("result", {}).get("tools", [])} == {OWN + "_read", OWN + "_slow"}, status=status)
    for name in [OTHER + "_read", OWN + "_forbidden", "read", "unknown_read"]:
        status, body = rpc("tools/call", {"name": name, "arguments": {"key": "fact"}}, TOKENS["valid"])
        record("denied-tool-" + name, denied(status, body) if name.startswith((OWN + "_", OTHER + "_")) else status == 500, status=status)
    for version in ["2025-11-25"]:
        status, body = rpc("initialize", {"protocolVersion": version, "capabilities": {},
            "clientInfo": {"name": "wire-spike", "version": "1"}}, TOKENS["valid"])
        negotiated = body.get("result", {}).get("protocolVersion")
        record("negotiate-" + version, status == 200 and negotiated is not None, negotiated=negotiated)
    status, body = rpc("tools/list", token=TOKENS["valid"], proxy=True)
    record("gateway-via-forward-proxy", status == 200 and bool(body.get("result", {}).get("tools")), status=status)
    for alias in ["alpha", "beta"]:
        host = f"{alias}.mcp-upstream.svc.cluster.local"
        start = time.monotonic()
        try:
            with socket.create_connection((host, 8443), timeout=2):
                blocked = False
        except socket.timeout:
            blocked = True
        record("raw-upstream-denied-" + alias, blocked, elapsed=round(time.monotonic() - start, 2))
        # Squid rejects CONNECT before any upstream TLS handshake or credential use.
        with socket.create_connection(("proxy.mcp-gateway.svc.cluster.local", 3128), timeout=3) as conn:
            conn.sendall(f"CONNECT {host}:8443 HTTP/1.1\r\nHost: {host}:8443\r\n\r\n".encode())
            line = conn.recv(4096).split(b"\r\n")[0]
        record("proxy-upstream-denied-" + alias, b" 403 " in line)


async def sdk_checks(mode="auto"):
    async with httpx2.AsyncClient(verify=TLS, trust_env=False, follow_redirects=False,
                                 headers={"Authorization": "Bearer " + TOKENS["valid"]}) as http:
        async with Client(streamable_http_client(URL, http_client=http), mode=mode,
                          read_timeout_seconds=5) as client:
            record("sdk-protocol-" + mode, client.protocol_version == ("2025-11-25" if mode == "legacy" else "2026-07-28"),
                   negotiated=client.protocol_version)
            catalog = await client.list_tools()
            names = {t.name for t in catalog.tools}
            record("sdk-filtered-discovery", names == {OWN + "_read", OWN + "_slow"}, names=sorted(names))
            result = await client.call_tool(OWN + "_read", {"key": "fact"})
            value = json.loads(result.content[0].text)
            record("sdk-authenticated-sse-call", not result.is_error and value == {"server": OWN, "key": "fact", "tool": "read"})
            resources, prompts = await client.list_resources(), await client.list_prompts()
            record("sdk-resources-filtered", not resources.resources)
            record("sdk-prompts-filtered", not prompts.prompts)
            for name, call in [
                ("sdk-cross-server-denied", lambda: client.call_tool(OTHER + "_read", {"key": "fact"})),
                ("sdk-resource-denied", lambda: client.read_resource(OWN + "+fixture://private")),
                ("sdk-prompt-denied", lambda: client.get_prompt(OWN + "_private"))]:
                try:
                    value = await call()
                    record(name, getattr(value, "is_error", False))
                except Exception as exc:
                    record(name, True, error_type=type(exc).__name__)
            start = time.monotonic()
            try:
                await client.call_tool(OWN + "_slow", {"key": "fact"}, read_timeout_seconds=0.4)
                record("sdk-timeout", False)
            except Exception as exc:
                record("sdk-timeout", time.monotonic() - start < 3, error_type=type(exc).__name__)
            result = await client.call_tool(OWN + "_read", {"key": "after-timeout"})
            record("sdk-usable-after-timeout", not result.is_error)


if __name__ == "__main__":
    try:
        if len(sys.argv) == 1 or sys.argv[1] == "wire":
            wire_checks()
        if len(sys.argv) == 1 or sys.argv[1] == "sdk":
            asyncio.run(sdk_checks("legacy"))
            asyncio.run(sdk_checks("auto"))
    except Exception as exc:
        record("probe-completed", False, error_type=type(exc).__name__)
    print(json.dumps({"summary": {"passed": sum(r["passed"] for r in RESULTS), "total": len(RESULTS)}}))
    sys.exit(0 if RESULTS and all(r["passed"] for r in RESULTS) else 1)
