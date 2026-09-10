"""Production-claim/client qualification, confined to a fresh local Kind cluster.

Known missing gateway controls are recorded as failed enabling gates. This
script succeeds when the experiment completed, not when M0/M1 is approved.
"""
import argparse
import base64
import json
from pathlib import Path
import subprocess
import time

parser = argparse.ArgumentParser()
parser.add_argument("--kubeconfig", required=True)
parser.add_argument("--evidence", required=True)
args = parser.parse_args()
K = ["kubectl", "--kubeconfig", args.kubeconfig]
evidence = Path(args.evidence)


def kube(*parts, data=None):
    result = subprocess.run(K + list(parts), input=data, text=True, capture_output=True, timeout=55)
    if result.returncode:
        (evidence / "last-kubectl-error.log").write_text(result.stdout + result.stderr)
        raise RuntimeError("qualification kubectl operation failed: " + " ".join(parts[:3]))
    return result.stdout


if not kube("config", "current-context").strip().startswith("kind-tide-mcp-spike-"):
    raise SystemExit("refusing a kubeconfig outside the disposable MCP context")


def record(check, **detail):
    print(json.dumps({"check": check, **detail}), flush=True)


def wait(ns, name):
    for attempt in range(6):
        try:
            kube("rollout", "status", "-n", ns, "deployment/" + name, "--timeout=40s")
            return
        except RuntimeError:
            if attempt == 5:
                raise


def execute(code, project="a"):
    result = kube("exec", "-n", "mcp-client-" + project, "client", "--", "python", "-c", "import probe, json; " + code)
    print(result, end="", flush=True)


def wait_client_route():
    # Pod TCP readiness precedes Service/CNI propagation on a fresh cluster.
    # Retry only the readiness read, never the authorization assertions/calls.
    for attempt in range(12):
        try:
            execute('s,b=probe.rpc("tools/list",token=probe.TOKENS["valid"]); assert s==200')
            return
        except RuntimeError:
            if attempt == 11:
                raise
            time.sleep(1)


for ns, name in [("mcp-gateway", "gateway"), ("mcp-gateway", "proxy"), ("mcp-upstream", "alpha"), ("mcp-upstream", "beta")]:
    wait(ns, name)
for project in ("a", "b"):
    kube("wait", "-n", "mcp-client-" + project, "pod/client", "--for=condition=Ready", "--timeout=40s")
wait_client_route()


def identities():
    for project, own in (("a", "alpha"), ("b", "beta")):
        execute('[(probe.record("production-claim-"+k, probe.rpc("tools/list",token=v)[0] in (401,403))) '
                'for k,v in probe.TOKENS.items() if k != "valid"]; '
                'assert all(r["passed"] for r in probe.RESULTS)', project)
        execute('s,b=probe.rpc("tools/list",token=probe.TOKENS["valid"]); '
                f'assert s==200 and [t["name"] for t in b["result"]["tools"]]==["{own}_read"]; '
                'probe.record("production-filtered-discovery",True)', project)
        execute('s,b=probe.rpc("tools/list",token=probe.TOKENS["valid"],proxy=True); assert s==200; '
                'probe.record("production-gateway-forward-proxy",True)', project)
        other = "beta" if own == "alpha" else "alpha"
        execute(f's,b=probe.rpc("tools/call",{{"name":"{other}_read","arguments":{{"key":"fact"}}}},probe.TOKENS["valid"]); '
                'assert probe.denied(s,b); probe.record("production-cross-tool-denied",True)', project)
        for method, params in (("resources/read", {"uri": own + "+fixture://private"}), ("prompts/get", {"name": own + "_private"})):
            execute(f's,b=probe.rpc({method!r},{params!r},probe.TOKENS["valid"]); assert probe.denied(s,b); '
                    f'probe.record({method!r},True)', project)


identities()

execute('exec(' + repr('''import socket
for alias in ("alpha", "beta"):
    host = alias + ".mcp-upstream.svc.cluster.local"
    try:
        with socket.create_connection((host, 8443), timeout=2):
            blocked = False
    except socket.timeout:
        blocked = True
    assert blocked
    probe.record("production-raw-upstream-denied-" + alias, True)
    with socket.create_connection(("proxy.mcp-gateway.svc.cluster.local", 3128), timeout=3) as conn:
        conn.sendall(("CONNECT " + host + ":8443 HTTP/1.1\\r\\nHost: " + host + ":8443\\r\\n\\r\\n").encode())
        assert b" 403 " in conn.recv(4096).split(b"\\r\\n")[0]
    probe.record("production-proxy-upstream-denied-" + alias, True)
''') + ')')

# Observe the exact missing controls using a valid production-issued credential.
execute('s,b=probe.rpc("tools/call",{"name":"alpha_read","arguments":{"key":42}},probe.TOKENS["valid"]); '
        'accepted=s==200 and not probe.denied(s,b); '
        'print(json.dumps({"gate":"independent-argument-validation","passed":not accepted,"invalid_arguments_accepted":accepted}))')
execute('answers=[probe.rpc("tools/call",{"name":"alpha_read","arguments":{"key":"fact"}},probe.TOKENS["valid"]) for _ in range(3)]; '
        'accepted=sum(s==200 and not probe.denied(s,b) for s,b in answers); '
        'print(json.dumps({"gate":"independent-dispatch-call-budget","passed":accepted<=2,"accepted_calls":accepted,"grant_max_calls":2}))')

# Real production entrypoint/agent/SDK/HTTPS/Cilium path with a deterministic model.
script = Path(__file__).with_name("runtime_job.py").read_text()
job = {"apiVersion": "batch/v1", "kind": "Job", "metadata": {"name": "runtime-executor", "namespace": "mcp-client-a"},
       "spec": {"backoffLimit": 0, "activeDeadlineSeconds": 120, "template": {
           "metadata": {"labels": {"app": "client", "tideproject.k8s/role": "executor"}},
           "spec": {"restartPolicy": "Never", "automountServiceAccountToken": False,
                    "securityContext": {"runAsUser": 1000, "runAsGroup": 1000, "fsGroup": 1000, "runAsNonRoot": True},
                    "containers": [{"name": "subagent", "image": "tide-mcp-qualified-client:local", "imagePullPolicy": "Never",
                                    "command": ["python", "-c", script],
                                    "securityContext": {"allowPrivilegeEscalation": False, "capabilities": {"drop": ["ALL"]}},
                                    "resources": {"limits": {"cpu": "2", "memory": "512Mi"}},
                                    "volumeMounts": [{"name": "workspace", "mountPath": "/workspace"},
                                                     {"name": "secrets", "mountPath": "/secrets", "readOnly": True}]}],
                    "volumes": [{"name": "workspace", "emptyDir": {}}, {"name": "secrets", "secret": {"secretName": "client"}}]}}}}
kube("apply", "-f", "-", data=json.dumps(job))
for _ in range(6):
    state = json.loads(kube("get", "job", "runtime-executor", "-n", "mcp-client-a", "-o", "json"))
    if state.get("status", {}).get("failed"):
        (evidence / "runtime-job.log").write_text(kube("logs", "-n", "mcp-client-a", "job/runtime-executor"))
        raise RuntimeError("runtime executor failed; inspect local runtime-job.log")
    try:
        kube("wait", "-n", "mcp-client-a", "job/runtime-executor", "--for=condition=Complete", "--timeout=15s")
        break
    except RuntimeError:
        pass
else:
    raise RuntimeError("runtime executor did not complete")
output = kube("logs", "-n", "mcp-client-a", "job/runtime-executor")
(evidence / "runtime-job.log").write_text(output)
assert '"check": "actual-executor-mcp-result-commit-and-sandbox", "passed": true' in output
record("actual-executor-job", passed=True)

kube("scale", "-n", "mcp-gateway", "deployment/gateway", "--replicas=2")
wait("mcp-gateway", "gateway")
wait_client_route()
identities()
record("production-policy-two-replicas", passed=True)

secret = json.loads(kube("get", "secret/gateway", "-n", "mcp-gateway", "-o", "json"))
original = base64.b64decode(secret["data"]["config.yaml"]).decode()


def set_config(config):
    kube("patch", "secret/gateway", "-n", "mcp-gateway", "--type=merge", "--patch-file=/dev/stdin",
         data=json.dumps({"stringData": {"config.yaml": config}}))
    kube("rollout", "restart", "-n", "mcp-gateway", "deployment/gateway")
    wait("mcp-gateway", "gateway")


start = time.monotonic()
set_config(original.replace("revision-1", "revision-revoked"))
execute('assert probe.rpc("tools/list",token=probe.TOKENS["valid"])[0]==403')
record("production-revision-revocation", passed=True, elapsed_seconds=round(time.monotonic() - start, 2))
set_config(original)

# An argument predicate is deliberately strict. If arguments are unavailable
# in the authorization context it blocks *valid* calls too, not just bad input.
set_config(original.replace('mcp.tool.target + "_" + mcp.tool.name in jwt.tools',
    'mcp.tool.target + "_" + mcp.tool.name in jwt.tools && has(mcp.tool.arguments) && type(mcp.tool.arguments.key) == string'))
execute('s,b=probe.rpc("tools/call",{"name":"alpha_read","arguments":{"key":"fact"}},probe.TOKENS["valid"]); '
        'print(json.dumps({"gate":"argument-CEL-valid-call","passed":s==200 and not probe.denied(s,b),"status":s}))')
# Trust removal is independent of grant revocation. Generate another ephemeral
# key with the production issuer helper; never persist it to the repository.
replacement = subprocess.run(["go", "run", "./hack/probe-mcp-gateway/issue"],
    cwd=Path(__file__).resolve().parents[2], capture_output=True, text=True, timeout=55, check=True)
replacement_jwks = json.loads(replacement.stdout)["jwks"]
original_tokens = json.loads((evidence / "qualification.json").read_text())["projects"]["a"]["tokens"]
claims = json.loads(base64.urlsafe_b64decode(original_tokens["valid"].split(".")[1] + "=="))
assert claims["exp"] - time.time() > 30, "old-key rejection must not be confounded by expiration"
kube("patch", "secret/gateway", "-n", "mcp-gateway", "--type=merge", "--patch-file=/dev/stdin",
     data=json.dumps({"stringData": {"jwks.json": json.dumps(replacement_jwks)}}))
start = time.monotonic()
set_config(original)
execute('assert probe.rpc("tools/list",token=probe.TOKENS["valid"])[0]==401')
record("old-signing-key-rejected-after-trust-rotation", passed=True,
       elapsed_seconds=round(time.monotonic() - start, 2))
record("qualification-experiment-complete", passed=True, production_enabled=False, gate_decision="BLOCKED",
       remaining="independent argument validation, shared dispatch quotas, third-party and M0-M3 gates")
