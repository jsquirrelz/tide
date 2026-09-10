#!/usr/bin/env python3
"""Actual TLS gateway/SDK compatibility against one fixed public read-only tool.

Private ephemeral evidence only. No JWT/ledger/CNI or manager gate is claimed.
The public server's live schemas are probe inputs, never production approval.
"""
import argparse
import asyncio
from datetime import datetime, timedelta, timezone
import json
import os
from pathlib import Path
import signal
import tempfile
import time
import uuid

HOST = "gateway.public-docs.svc.cluster.local"
TOOL = "learn_microsoft_docs_search"
QUERY = "Kubernetes concepts"


def client(evidence):
    import httpx2
    import ssl
    from mcp import Client
    from mcp.client.streamable_http import streamable_http_client
    from verifier import mcp_client as m

    snapshot = {"gateway": "public-docs", "url": f"https://{HOST}:8443/mcp", "revision": "protocol-probe-v1",
                "protocol": "2025-11-25", "caSecretName": "probe-ca", "namespace": "fixture",
                "projectUID": "fixture", "role": "executor", "dispatchID": "fixture", "digest": "a" * 64,
                "limits": {"maxCalls": 1, "maxResultBytes": 131072, "timeoutSeconds": 15}, "tools": []}
    tls = ssl.create_default_context(cafile=evidence / "ca.crt")
    records = []

    async def run():
        # Observe the actual negotiation before validating the TIDE grant. This
        # SDK-only preflight is evidence, never a fallback in production code.
        async with asyncio.timeout(30):
            async with httpx2.AsyncClient(transport=m.GatewayTransport(snapshot, tls), trust_env=False,
                                          follow_redirects=False, headers={"Accept-Encoding": "identity"}) as http:
                async with Client(streamable_http_client(snapshot["url"], http_client=http, terminate_on_close=False),
                                  mode="legacy", cache=None, read_timeout_seconds=15) as sdk:
                    records.append({"check": "actual-gateway-initialize", "protocol": sdk.protocol_version})
                    snapshot["protocol"] = sdk.protocol_version
                    page = await sdk.list_tools()
                    assert page.next_cursor is None and [t.name for t in page.tools] == [TOOL], "discovery scope changed"
                    tool = page.tools[0]
                    assert tool.output_schema is not None, "assessed output schema disappeared"
                    (evidence / "gateway-tool.json").write_text(tool.model_dump_json(by_alias=True))
                    snapshot["tools"] = [{"readOnly": True, "server": "learn", "name": "microsoft_docs_search",
                        "schemaDigest": "b" * 64, "inputSchema": tool.input_schema,
                        "outputSchemaDigest": "c" * 64, "outputSchema": tool.output_schema}]
                    records.append({"check": "filtered-discovery", "passed": True})
        bridge = m.MCPBridge(m.validate_grant(snapshot, "executor"), [])
        os.environ["TIDE_MCP_TOKEN"] = "anonymous-protocol-fixture"
        os.environ["TIDE_MCP_CA_FILE"] = str(evidence / "ca.crt")
        async with bridge.connect():
            value = await bridge.call(TOOL, {"query": QUERY})
            structured = json.loads(value)
            assert isinstance(structured.get("results"), list) and structured["results"], "no useful documentation result"
            records.append({"check": "production-bridge-structured-result", "passed": True,
                            "bytes": len(value.encode()), "resultCount": len(structured["results"])})
        assert bridge.receipts[0]["outcome"] == "success"
        # A denied HTTP response terminates the SDK transport's task group, so
        # the negative probe owns a separate connection/lifecycle.
        async with httpx2.AsyncClient(verify=tls, trust_env=False, follow_redirects=False, timeout=10) as http:
            async with http.stream("POST", snapshot["url"], headers={"MCP-Protocol-Version": snapshot["protocol"],
                    "Accept": "application/json, text/event-stream"}, json={"jsonrpc": "2.0", "id": 1,
                    "method": "tools/call", "params": {"name": "learn_microsoft_docs_fetch", "arguments": {}}}) as response:
                # The gateway hides filtered tool identity as Unknown tool (400).
                assert response.status_code == 400, "ungranted tool was not hidden/denied"
                records.append({"check": "known-ungranted-tool-denied", "passed": True, "status": response.status_code})

    def reasons(error):
        if isinstance(error, BaseExceptionGroup):
            return [r for e in error.exceptions for r in reasons(e)]
        return [str(error) if isinstance(error, m.MCPError) else type(error).__name__]
    try:
        asyncio.run(run())
        passed = True
    except Exception as error:
        import traceback
        (evidence / "client-error.log").write_text(traceback.format_exc())
        passed = False
        records.append({"check": "compatibility-failure", "reasons": reasons(error)})
    report = {"compatibilityPassed": passed, "records": records, "gate_decision": "BLOCKED",
              "scope": "actual public upstream and gateway TLS protocol/schema/client only; no authentication, ledger, CNI or Job proof"}
    (evidence / "report.json").write_text(json.dumps(report, indent=2))
    print(json.dumps(report, indent=2), flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--client", type=Path)
    args = parser.parse_args()
    if args.client:
        return client(args.client)
    from cryptography import x509
    from cryptography.hazmat.primitives import hashes, serialization
    from cryptography.hazmat.primitives.asymmetric import rsa
    from cryptography.x509.oid import NameOID
    from forward import GATEWAY
    from run import docker, ROOT
    os.umask(0o077)
    evidence = Path(tempfile.mkdtemp(prefix="tide-mcp-protocol-"))
    name = "tide-mcp-protocol-" + uuid.uuid4().hex[:10]
    containers, network = [], False
    key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    subject = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "anonymous-protocol-probe")])
    now = datetime.now(timezone.utc)
    ca = (x509.CertificateBuilder().subject_name(subject).issuer_name(subject).public_key(key.public_key())
          .serial_number(x509.random_serial_number()).not_valid_before(now - timedelta(minutes=1))
          .not_valid_after(now + timedelta(days=1)).add_extension(x509.BasicConstraints(ca=True, path_length=0), True)
          .add_extension(x509.KeyUsage(False, False, False, False, False, True, True, False, False), True)
          .add_extension(x509.SubjectKeyIdentifier.from_public_key(key.public_key()), False)
          .sign(key, hashes.SHA256()))
    server_key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    certificate = (x509.CertificateBuilder().subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, HOST)]))
        .issuer_name(subject).public_key(server_key.public_key()).serial_number(x509.random_serial_number())
        .not_valid_before(now - timedelta(minutes=1)).not_valid_after(now + timedelta(days=1))
        .add_extension(x509.SubjectAlternativeName([x509.DNSName(HOST)]), False)
        .add_extension(x509.AuthorityKeyIdentifier.from_issuer_public_key(key.public_key()), False)
        .add_extension(x509.BasicConstraints(ca=False, path_length=None), True).sign(key, hashes.SHA256()))
    (evidence / "ca.crt").write_bytes(ca.public_bytes(serialization.Encoding.PEM))
    (evidence / "tls.crt").write_bytes(certificate.public_bytes(serialization.Encoding.PEM))
    (evidence / "tls.key").write_bytes(server_key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()))
    # This is a specifically selected 128 KiB route class for the assessed ~40 KiB result.
    config = {"frontendPolicies": {"http": {"maxConcurrentRequests": 2}}, "binds": [{"port": 8443,
        "listeners": [{"protocol": "HTTPS", "tls": {"cert": "/evidence/tls.crt", "key": "/evidence/tls.key"},
        "routes": [{"matches": [{"path": {"exact": "/mcp"}}], "policies": {
            "mcpAuthorization": {"rules": ['mcp.tool.target == "learn" && mcp.tool.name == "microsoft_docs_search"']},
            "buffer": {"request": {"maxBytes": 24576, "failureMode": "failClosed"},
                       "response": {"maxBytes": 131072, "failureMode": "failClosed"}},
            "timeout": {"requestTimeout": "15s", "backendRequestTimeout": "15s"}, "retry": {"attempts": 1, "codes": []}},
            "backends": [{"mcp": {"statefulMode": "stateless", "prefixMode": "always", "failureMode": "failClosed",
                "targets": [{"name": "learn", "mcp": {"host": "https://learn.microsoft.com/api/mcp"}, "policies": {
                    "transformations": {"request": {"replace": '{"content-type":"application/json","accept":"application/json, text/event-stream","mcp-protocol-version":"2025-06-18"}'}}}}]}}]}]}]}]}
    (evidence / "config.json").write_text(json.dumps(config))
    def interrupted(*_):
        raise KeyboardInterrupt
    signal.signal(signal.SIGTERM, interrupted)
    try:
        docker("network", "create", "--label", "tide.probe=" + name, name)
        network = True
        gateway = name + "-gateway"
        containers.append(gateway)
        docker("run", "-d", "--name", gateway, "--network", name, "--network-alias", HOST,
               "--memory", "384m", "--cpus", "1", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
               "--read-only", "--mount", f"type=bind,src={evidence},dst=/evidence,readonly", GATEWAY, "-f", "/evidence/config.json")
        # A startup delay only; failures remain visible in the private report.
        time.sleep(2)
        worker = name + "-client"
        containers.append(worker)
        root = ROOT.parent.parent
        (evidence / "images.json").write_text(json.dumps({"gateway": GATEWAY,
            "client": docker("image", "inspect", "tide-mcp-qualified-client:local", "--format", "{{.Id}}")}, indent=2))
        output = docker("run", "--name", worker, "--network", name, "--entrypoint", "python", "--user", "0:0",
            "--memory", "384m", "--cpus", "1", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--read-only",
            "-e", "PYTHONPATH=/updated", "-e", "PYTHONDONTWRITEBYTECODE=1",
            "--mount", f"type=bind,src={root / 'cmd/tide-langgraph-verifier/verifier'},dst=/updated/verifier,readonly",
            "--mount", f"type=bind,src={ROOT},dst=/probe,readonly",
            "--mount", f"type=bind,src={evidence},dst=/evidence",
            "tide-mcp-qualified-client:local", "/probe/protocol.py", "--client", "/evidence")
        print(output)
        assert (evidence / "report.json").exists(), "client report missing"
    finally:
        for container in reversed(containers):
            (evidence / (container + ".log")).write_text(docker("logs", container, check=False))
            docker("rm", "-f", container, check=False)
        if network:
            docker("network", "rm", name, check=False)
        print("Local evidence: " + str(evidence))


if __name__ == "__main__":
    main()
