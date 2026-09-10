"""Exercise only the disposable spike cluster. No ambient kubeconfig use."""
import argparse
import base64
import json
import subprocess
import time

parser = argparse.ArgumentParser()
parser.add_argument("--kubeconfig", required=True)
args = parser.parse_args()
K = ["kubectl", "--kubeconfig", args.kubeconfig]


def kube(*parts, data=None):
    result = subprocess.run(K + list(parts), input=data, text=True, capture_output=True, timeout=55)
    if result.returncode:
        if parts[0] == "exec":
            print(result.stdout[-32768:], end="", flush=True)
        # kubectl may echo a patch containing credentials; keep failure output local and bounded.
        raise RuntimeError("kubectl operation failed: " + " ".join(parts[:3]))
    return result.stdout


context = kube("config", "current-context").strip()
if not context.startswith("kind-tide-mcp-spike-"):
    raise SystemExit("refusing a kubeconfig outside the disposable tide-mcp-spike context")


def wait(ns, kind, name):
    for attempt in range(5):
        try:
            if kind == "deployment":
                kube("rollout", "status", "-n", ns, kind + "/" + name, "--timeout=40s")
            else:
                kube("wait", "-n", ns, kind + "/" + name, "--for=condition=Ready", "--timeout=40s")
            return
        except RuntimeError:
            if attempt == 4:
                raise


def receipt(check, passed=True, **detail):
    print(json.dumps({"check": check, "passed": passed, **detail}), flush=True)
    if not passed:
        raise RuntimeError(check)


def execute(project, *command):
    output = kube("exec", "-n", "mcp-client-" + project, "client", "--", "python", *command)
    print(output, end="", flush=True)


def assertion(project, expression):
    execute(project, "-c", "import probe; " + expression)


def full(stage):
    for project in ["a", "b"]:
        execute(project, "/probe/probe.py")
    receipt(stage)


for ns, kind, name in [("mcp-gateway", "deployment", "gateway"), ("mcp-gateway", "deployment", "proxy"),
                       ("mcp-upstream", "deployment", "alpha"), ("mcp-upstream", "deployment", "beta"),
                       ("mcp-client-a", "pod", "client"), ("mcp-client-b", "pod", "client")]:
    wait(ns, kind, name)

full("baseline-two-projects")
assertion("a", 's,b=probe.rpc("tools/call",{"name":"alpha_read","arguments":{"key":42}},probe.TOKENS["valid"]); print(__import__("json").dumps({"observation":"schema-invalid-argument","http_status":s,"accepted":s==200 and not b.get("error") and not b.get("result",{}).get("isError")}))')
kube("scale", "-n", "mcp-gateway", "deployment/gateway", "--replicas=2")
wait("mcp-gateway", "deployment", "gateway")
full("two-replica-policy")
kube("rollout", "restart", "-n", "mcp-gateway", "deployment/gateway")
wait("mcp-gateway", "deployment", "gateway")
kube("rollout", "restart", "-n", "mcp-upstream", "deployment/alpha")
wait("mcp-upstream", "deployment", "alpha")
full("gateway-and-upstream-restart")

# Observe failure-domain behavior with one target genuinely unavailable.
try:
    kube("scale", "-n", "mcp-upstream", "deployment/alpha", "--replicas=0")
    # Wait for endpoint removal, not merely the Deployment spec patch.
    for _ in range(20):
        pods = json.loads(kube("get", "pods", "-n", "mcp-upstream", "-l", "app=alpha", "-o", "json"))
        if not pods["items"]:
            break
        time.sleep(1)
    assertion("b", 's,b=probe.rpc("tools/list",token=probe.TOKENS["valid"]); assert s >= 400 or b.get("error")')
    receipt("unrelated-upstream-outage-blocks-shared-catalog", implication="separate failure domains before production")
finally:
    kube("scale", "-n", "mcp-upstream", "deployment/alpha", "--replicas=1")
    wait("mcp-upstream", "deployment", "alpha")

# Change only the operator-owned grant revision, then force a rollout. Old JWTs
# must be denied by both replicas. This does not claim instantaneous revocation.
secret = json.loads(kube("get", "secret", "gateway", "-n", "mcp-gateway", "-o", "json"))
original = base64.b64decode(secret["data"]["config.yaml"]).decode()


def set_config(config):
    kube("patch", "secret", "gateway", "-n", "mcp-gateway", "--type=merge", "--patch-file=/dev/stdin",
         data=json.dumps({"stringData": {"config.yaml": config}}))
    kube("rollout", "restart", "-n", "mcp-gateway", "deployment/gateway")
    wait("mcp-gateway", "deployment", "gateway")


try:
    start = time.monotonic()
    set_config(original.replace('revision-1', 'revision-revoked'))
    for project in ["a", "b"]:
        assertion(project, 's,b=probe.rpc("tools/list",token=probe.TOKENS["valid"]); assert s == 403')
    receipt("operator-revocation-after-rollout", elapsed_seconds=round(time.monotonic() - start, 2))
finally:
    set_config(original)

# Both upstreams require different service credentials; deliberately break one.
alpha_token = base64.b64decode(secret["data"]["alpha.token"]).decode()
try:
    kube("patch", "secret", "gateway", "-n", "mcp-gateway", "--type=merge", "--patch-file=/dev/stdin",
         data=json.dumps({"stringData": {"alpha.token": "deliberately-invalid-spike-credential"}}))
    kube("rollout", "restart", "-n", "mcp-gateway", "deployment/gateway")
    wait("mcp-gateway", "deployment", "gateway")
    assertion("a", 's,b=probe.rpc("tools/call",{"name":"alpha_read","arguments":{"key":"fact"}},probe.TOKENS["valid"]); assert s >= 400 or b.get("error")')
    receipt("invalid-upstream-credential-fails-closed")
finally:
    kube("patch", "secret", "gateway", "-n", "mcp-gateway", "--type=merge", "--patch-file=/dev/stdin",
         data=json.dumps({"stringData": {"alpha.token": alpha_token}}))
    kube("rollout", "restart", "-n", "mcp-gateway", "deployment/gateway")
    wait("mcp-gateway", "deployment", "gateway")
full("restored-final")

# No signing key, upstream key, evidence PVC, or ambient API token in clients.
for project in ["a", "b"]:
    spec = json.loads(kube("get", "pod", "client", "-n", "mcp-client-" + project, "-o", "json"))["spec"]
    receipt("client-trust-mounts-" + project, spec["automountServiceAccountToken"] is False and
            all(v.get("secret", {}).get("secretName", "client") == "client" and "persistentVolumeClaim" not in v
                for v in spec["volumes"]))
