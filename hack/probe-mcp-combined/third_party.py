"""One approved public read-only documentation server on the combined path.

Live metadata is pinned per run as untrusted probe input, never as a
production catalog approval. The fixed anonymous query carries no private
information; results are unpredictable public content proven by structure.
"""
import json
import ssl
import urllib.request

from policy_profile import LEDGER, gateway_config

LEARN_URL = "https://learn.microsoft.com/api/mcp"
LEARN_TOOL = "microsoft_docs_search"
LEARN_QUERY = "Kubernetes concepts"
LEARN_PROTOCOL = "2025-06-18"
LEARN_RESULT_BYTES = 131072


def pin_live_learn_tool(evidence, command):
    """Anonymous discovery only; the schema pair is digested by the Go engine."""
    tls = ssl.create_default_context()
    opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=tls))
    session = {}

    def rpc(payload):
        headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
        if session.get("id"):
            headers["Mcp-Session-Id"] = session["id"]
        message = urllib.request.Request(LEARN_URL, data=json.dumps(payload).encode(), headers=headers)
        with opener.open(message, timeout=20) as response:
            raw = response.read(400000)
            session.setdefault("id", response.headers.get("Mcp-Session-Id"))
        if raw.startswith((b"event:", b"data:")):
            raw = next(line[5:].strip() for line in raw.splitlines() if line.startswith(b"data:"))
        return json.loads(raw)

    init = rpc({"jsonrpc": "2.0", "id": 1, "method": "initialize",
                "params": {"protocolVersion": "2025-11-25", "capabilities": {},
                           "clientInfo": {"name": "tide-combined-third-party-pin", "version": "1"}}})
    negotiated = init["result"]["protocolVersion"]
    if negotiated != LEARN_PROTOCOL:
        raise AssertionError("public server negotiated an unassessed protocol: " + negotiated)
    tools = rpc({"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": {}})["result"]["tools"]
    tool = next(t for t in tools if t["name"] == LEARN_TOOL)
    (evidence / "learn-live-tool.json").write_text(json.dumps(tool, indent=1))
    schemas = {}
    for kind in ("inputSchema", "outputSchema"):
        path = evidence / ("learn-" + kind + ".json")
        path.write_text(json.dumps(tool[kind]))
        schemas[kind] = {"schema": tool[kind],
                         "digest": command(["go", "run", "./hack/probe-mcp-combined/schemadigest", str(path)], timeout=120).strip()}
    return {"negotiated": negotiated, "input": schemas["inputSchema"], "output": schemas["outputSchema"]}


def learn_catalog(pinned, runtime_ref, project_uid, namespace):
    tool = {"server": "learn", "name": LEARN_TOOL, "readOnly": True,
            "inputSchema": pinned["input"]["schema"], "schemaDigest": pinned["input"]["digest"],
            "outputSchema": pinned["output"]["schema"], "outputSchemaDigest": pinned["output"]["digest"]}
    return [{"name": "tools", "url": f"https://gateway-a.{LEDGER}.svc.cluster.local:8443/mcp", "revision": "v1",
             "protocol": LEARN_PROTOCOL, "caSecretName": "gateway-ca", "runtimeImages": [runtime_ref], "tools": [tool],
             "permissions": [{"namespace": namespace, "projectUID": project_uid, "role": "executor",
                              "tools": ["learn_" + LEARN_TOOL]}],
             "limits": {"maxCalls": 2, "maxResultBytes": LEARN_RESULT_BYTES, "timeoutSeconds": 15}}]


def learn_gateway_config(suffix, project_uid):
    """Deliberate larger response/deadline route class for the assessed server."""
    config = gateway_config(suffix, project_uid)
    route = config["binds"][0]["listeners"][0]["routes"][0]
    route["policies"]["mcpAuthorization"]["rules"] = [
        'mcp.tool.target == "learn" && mcp.tool.name == "%s" && "learn_%s" in jwt.tools' % (LEARN_TOOL, LEARN_TOOL)]
    route["policies"]["buffer"]["response"]["maxBytes"] = LEARN_RESULT_BYTES
    route["policies"]["timeout"] = {"requestTimeout": "15s", "backendRequestTimeout": "15s"}
    headers = {"content-type": "application/json", "accept": "application/json, text/event-stream",
               "mcp-protocol-version": LEARN_PROTOCOL}
    backend = route["backends"][0]["mcp"]
    backend["targets"] = [{"name": "learn", "mcp": {"host": LEARN_URL},
                           "policies": {"transformations": {"request": {"replace": json.dumps(headers, separators=(",", ":"))}}}}]
    return config


def learn_world_egress(ledger_namespace):
    """Bounded public egress for the gateway pods only, this lap only."""
    private = ["10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16"]
    result = []
    for suffix in ("a", "b"):
        result.append({"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy",
            "metadata": {"name": "gateway-world-" + suffix, "namespace": ledger_namespace},
            "spec": {"podSelector": {"matchLabels": {"app": "gateway-" + suffix}}, "policyTypes": ["Egress"],
                     "egress": [{"to": [{"ipBlock": {"cidr": "0.0.0.0/0", "except": private}}],
                                 "ports": [{"protocol": "TCP", "port": 443}]}]}})
    return result


def learn_captures_clean(alpha, beta):
    if any(r["method"] == "tools/call" for r in alpha + beta):
        raise AssertionError("a local fixture upstream received a call in third-party mode")
    return True
