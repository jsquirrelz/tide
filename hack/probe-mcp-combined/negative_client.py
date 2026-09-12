"""Anonymous raw negative callers inside the owned combined cluster.

Every action prints one JSON record. Ledger and upstream-capture consequences
are asserted by the runner, not trusted from this caller's view.
"""
from datetime import datetime, timezone
import json
from pathlib import Path
import socket
import ssl
import sys
import time
import urllib.error
import urllib.request

# Token-by-argv actions run without a grants file mounted.
_DATA_PATH = Path("/negative/negative-grants.json")
DATA = json.loads(_DATA_PATH.read_text()) if _DATA_PATH.exists() else {"tokens": {}, "names": {}, "expiries": {}}
GATEWAY = "https://gateway-a.mcp-ledger.svc.cluster.local:8443/mcp"
ALPHA = "alpha.mcp-upstream.svc.cluster.local"
PROXY = "http://egress.mcp-work.svc:3128"


def request(method, params, token, hostile=False, body=None, timeout=12, url=GATEWAY):
    tls = ssl.create_default_context(cafile="/trust/ca.crt")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=tls))
    headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
               "MCP-Protocol-Version": "2025-11-25"}
    if hostile:
        headers.update({"X-Tenant": "untrusted", "X-Unlisted-Scope": "untrusted", "Cookie": "untrusted=scope"})
    if token:
        headers["Authorization"] = "Bearer " + token
    payload = body if body is not None else json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}).encode()
    message = urllib.request.Request(url, data=payload, headers=headers)
    try:
        response = opener.open(message, timeout=timeout)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        raw = response.read(262145)
        assert len(raw) <= 262144
        if raw.startswith((b"event:", b"data:")):
            raw = next(line[5:].strip() for line in raw.splitlines() if line.startswith(b"data:"))
        try:
            parsed = json.loads(raw)
        except ValueError:
            parsed = {}
        return response.status, parsed


def call(family, key="combined", name="alpha_read", params=None, token=None, hostile=False):
    bearer = DATA["tokens"][family] if token is None else token
    status, parsed = request("tools/call", params or {"name": name, "arguments": {"key": key}}, bearer, hostile=hostile)
    ok = status == 200 and "result" in parsed and not parsed["result"].get("isError", False)
    return ok, status, parsed


def denied(label, **kwargs):
    ok, status, parsed = call(**kwargs)
    return {"case": label, "denied": not ok, "status": status,
            "adapterDenied": "MCP admission denied" in json.dumps(parsed)}


action = sys.argv[1]
if action == "denials":
    # The registration-to-battery window must stay far inside grant validity;
    # a slow rollout should fail loudly here, not as mysterious denials below.
    expiry = datetime.fromisoformat(DATA["expiries"]["exhaust"].replace("Z", "+00:00"))
    assert (expiry - datetime.now(timezone.utc)).total_seconds() > 120, "battery started too close to grant expiry"
    cases = [
        denied("missing-bearer", family="exhaust", token=""),
        denied("ungranted-tool", family="exhaust", name="alpha_forbidden"),
        denied("overlap-target", family="overlap", name="beta_read"),
        denied("overlap-cross", family="overlap", name="alpha_read"),
        denied("unregistered", family="unregistered"),
        denied("foreign-project", family="foreign-project"),
        denied("foreign-namespace", family="foreign-namespace"),
        denied("invalid-type", family="exhaust", params={"name": "alpha_read", "arguments": {"key": 42}}),
        denied("extra-argument", family="exhaust", params={"name": "alpha_read", "arguments": {"key": "combined", "extra": True}}),
        denied("schema-oversize", family="exhaust", key="x" * 65),
    ]
    big = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/call",
                      "params": {"name": "alpha_read", "arguments": {"key": "a" * 30000}}}).encode()
    status, _ = request("tools/call", None, DATA["tokens"]["exhaust"], body=big)
    cases.append({"case": "transport-oversize", "denied": status != 200, "status": status})
    for label in ("invalid-type", "extra-argument", "schema-oversize"):
        row = next(c for c in cases if c["case"] == label)
        row["denied"] = row["denied"] and row["adapterDenied"]
    print(json.dumps({"check": "denials", "passed": all(c["denied"] for c in cases), "cases": cases}))
elif action == "exhaust":
    first = call("exhaust", "exhaust", hostile=True)
    second = call("exhaust", "exhaust", hostile=True)
    third = call("exhaust", "exhaust")
    print(json.dumps({"check": "exhaust", "passed": first[0] and second[0] and not third[0],
                      "statuses": [first[1], second[1], third[1]]}))
elif action == "upstream-error":
    ok, status, parsed = call("error", "error")
    print(json.dumps({"check": "upstream-error", "passed": not ok, "status": status}))
elif action == "expired":
    expiry = datetime.fromisoformat(DATA["expiries"]["expired"].replace("Z", "+00:00"))
    remaining = (expiry - datetime.now(timezone.utc)).total_seconds() + 3
    if remaining > 0:
        time.sleep(min(remaining, 30))
    ok, status, parsed = call("expired")
    print(json.dumps({"check": "expired", "passed": not ok, "status": status}))
elif action == "trust":
    # The old signing authority's token carries valid unexpired claims; only
    # the replaced gateway trust can deny it. Both gateways must refuse.
    trust = json.loads(Path("/negative/trust.json").read_text())
    statuses = []
    for gateway in ("a", "b"):
        url = "https://gateway-%s.mcp-ledger.svc.cluster.local:8443/mcp" % gateway
        status, _ = request("tools/call", {"name": "alpha_read", "arguments": {"key": "combined"}},
                            trust["oldToken"], url=url)
        statuses.append(status)
    print(json.dumps({"check": "trust", "passed": all(s == 401 for s in statuses), "statuses": statuses}))
elif action == "spend-token":
    # One authorized call with an argv-supplied credential; the ledger and
    # upstream consequences are asserted runner-side.
    ok, status, parsed = call("exhaust", key="drill", token=sys.argv[2])
    print(json.dumps({"check": "spend-token", "passed": ok, "status": status}))
elif action == "deny-token":
    statuses = []
    for gateway in ("a", "b"):
        status, _ = request("tools/call", {"name": "alpha_read", "arguments": {"key": "drill"}}, sys.argv[2],
                            url="https://gateway-%s.mcp-ledger.svc.cluster.local:8443/mcp" % gateway)
        statuses.append(status)
    print(json.dumps({"check": "deny-token", "passed": all(s == 401 for s in statuses), "statuses": statuses}))
elif action == "bypass":
    try:
        with socket.create_connection((ALPHA, 9443), timeout=6):
            direct_blocked = False
    except OSError:
        direct_blocked = True
    proxy_blocked, proxy_detail = False, ""
    tls = ssl.create_default_context(cafile="/trust/ca.crt")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({"https": PROXY}),
                                         urllib.request.HTTPSHandler(context=tls))
    try:
        opener.open(urllib.request.Request("https://%s:9443/mcp" % ALPHA, data=b"{}"), timeout=10)
        proxy_detail = "connected"
    except urllib.error.HTTPError as error:
        # An HTTP response means the tunnel reached the upstream service.
        proxy_detail = "upstream-status-%d" % error.code
    except OSError as error:
        proxy_blocked = True
        proxy_detail = str(error)
    print(json.dumps({"check": "bypass", "passed": direct_blocked and proxy_blocked,
                      "directBlocked": direct_blocked, "proxyBlocked": proxy_blocked, "proxyDetail": proxy_detail}))
else:
    raise ValueError("unknown negative action")
