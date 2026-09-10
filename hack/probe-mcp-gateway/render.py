"""Render disposable spike resources to stdout. Output contains ephemeral Secrets.

Never save the rendered output in the repository. This does not contact a cluster.
"""
import base64
import json
import os
import secrets
import time
from datetime import datetime, timedelta, timezone

import yaml
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import padding, rsa
from cryptography.x509.oid import NameOID

GATEWAY_IMAGE = "ghcr.io/agentgateway/agentgateway:v1.5.0@sha256:bf2f339ef326d32def2aaeb44b1b4549801293c19b89e764a4228667d97d9896"
FIXTURE_IMAGE = "tide-mcp-spike:local"
PROXY_IMAGE = "tide-mcp-spike-egress:local"
GW, UP = "mcp-gateway", "mcp-upstream"
items = []


def add(kind, name, ns=None, **body):
    version = {"Deployment": "apps/v1", "NetworkPolicy": "networking.k8s.io/v1"}.get(kind, "v1")
    obj = {"apiVersion": version, "kind": kind, "metadata": {"name": name}, **body}
    if ns:
        obj["metadata"]["namespace"] = ns
    items.append(obj)
    return obj


def pem_key(key):
    return key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8,
                             serialization.NoEncryption()).decode()


ca_key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
now = datetime.now(timezone.utc)
ca_name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "disposable-spike-ca")])
ca = (x509.CertificateBuilder().subject_name(ca_name).issuer_name(ca_name)
      .public_key(ca_key.public_key()).serial_number(x509.random_serial_number())
      .not_valid_before(now - timedelta(minutes=1)).not_valid_after(now + timedelta(days=1))
      .add_extension(x509.BasicConstraints(ca=True, path_length=0), critical=True)
      .add_extension(x509.KeyUsage(False, False, False, False, False, True, True, False, False), critical=True)
      .add_extension(x509.SubjectKeyIdentifier.from_public_key(ca_key.public_key()), critical=False)
      .sign(ca_key, hashes.SHA256()))
ca_pem = ca.public_bytes(serialization.Encoding.PEM).decode()


def cert(host):
    key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    crt = (x509.CertificateBuilder().subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, host)]))
           .issuer_name(ca_name).public_key(key.public_key()).serial_number(x509.random_serial_number())
           .not_valid_before(now - timedelta(minutes=1)).not_valid_after(now + timedelta(days=1))
           .add_extension(x509.SubjectAlternativeName([x509.DNSName(host)]), critical=False)
           .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
           .add_extension(x509.AuthorityKeyIdentifier.from_issuer_public_key(ca_key.public_key()), critical=False)
           .sign(ca_key, hashes.SHA256()))
    return {"tls.crt": crt.public_bytes(serialization.Encoding.PEM).decode(), "tls.key": pem_key(key)}


def b64(value):
    return base64.urlsafe_b64encode(value).rstrip(b"=").decode()


signer = rsa.generate_private_key(public_exponent=65537, key_size=2048)
pub = signer.public_key().public_numbers()
jwks = json.dumps({"keys": [{"kty": "RSA", "kid": "spike", "use": "sig", "alg": "RS256",
                             "n": b64(pub.n.to_bytes(256, "big")), "e": b64(pub.e.to_bytes(3, "big"))}]})


def token(selector="a", **changes):
    project = selector
    claims = {"iss": "https://issuer.invalid", "aud": "tide-mcp-spike", "sub": "dispatch-" + project,
              "exp": int(time.time()) + 3600, "nbf": int(time.time()) - 5,
              "namespace": "mcp-client-" + project, "project": "project-" + project,
              "role": "executor", "dispatch": "dispatch-" + project, "grant": "revision-1"}
    claims.update(changes)
    claims = {k: v for k, v in claims.items() if v is not None}
    data = b64(json.dumps({"alg": "RS256", "kid": "spike"}).encode()) + "." + b64(json.dumps(claims).encode())
    return data + "." + b64(signer.sign(data.encode(), padding.PKCS1v15(), hashes.SHA256()))


floor = {"allowPrivilegeEscalation": False, "capabilities": {"drop": ["ALL"]}, "readOnlyRootFilesystem": True}


def pod(name, image, args, secret, env=None):
    return {"automountServiceAccountToken": False, "terminationGracePeriodSeconds": 3,
            "securityContext": {"runAsNonRoot": True, "runAsUser": 65532, "runAsGroup": 65532,
                                "fsGroup": 65532, "seccompProfile": {"type": "RuntimeDefault"}},
            "containers": [{"name": name, "image": image, "args": args, "env": env or [],
                            "securityContext": floor,
                            "resources": {"requests": {"cpu": "50m", "memory": "64Mi"},
                                          "limits": {"cpu": "1", "memory": "256Mi"}},
                            "volumeMounts": [{"name": "secrets", "mountPath": "/secrets", "readOnly": True},
                                             {"name": "tmp", "mountPath": "/tmp"}]}],
            "volumes": [{"name": "secrets", "secret": {"secretName": secret}}, {"name": "tmp", "emptyDir": {}}]}


def deployment(name, ns, spec, port=8443):
    spec["containers"][0]["readinessProbe"] = {"tcpSocket": {"port": port}, "periodSeconds": 2}
    add("Deployment", name, ns, spec={"replicas": 1, "selector": {"matchLabels": {"app": name}},
        "template": {"metadata": {"labels": {"app": name}}, "spec": spec}})
    add("Service", name, ns, spec={"selector": {"app": name}, "ports": [{"port": port, "targetPort": port}]})


def peer(ns, app=None):
    result = {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": ns}}}
    if app:
        result["podSelector"] = {"matchLabels": {"app": app}}
    return result


def rule(ns, app, port, direction="to"):
    return {direction: [peer(ns, app)], "ports": [{"protocol": "TCP", "port": port}]}


dns = {"to": [peer("kube-system", None)], "ports": [{"protocol": p, "port": 53} for p in ["UDP", "TCP"]]}
for ns in [GW, UP, "mcp-client-a", "mcp-client-b"]:
    add("Namespace", ns)
    add("NetworkPolicy", "default-deny", ns, spec={"podSelector": {}, "policyTypes": ["Ingress", "Egress"]})

targets, upstream_tokens = [], {}
for alias in ["alpha", "beta"]:
    host = f"{alias}.{UP}.svc.cluster.local"
    upstream_tokens[alias] = secrets.token_urlsafe(32)
    add("Secret", alias, UP, stringData={**cert(host), "token": upstream_tokens[alias]})
    deployment(alias, UP, pod(alias, FIXTURE_IMAGE, ["/probe/fixture.py"], alias,
                              [{"name": "FIXTURE_ALIAS", "value": alias}]))
    targets.append({"name": alias, "mcp": {"host": f"https://{host}:8443/mcp"},
                    "policies": {"backendTLS": {"root": "/secrets/ca.crt"},
                                 "backendAuth": {"key": {"value": {"file": f"/secrets/{alias}.token"}}}}})
    add("NetworkPolicy", alias, UP, spec={"podSelector": {"matchLabels": {"app": alias}},
        "policyTypes": ["Ingress"], "ingress": [rule(GW, "gateway", 8443, "from")]})

scope = ('timestamp(int(jwt.nbf)) <= request.startTime && timestamp(int(jwt.exp)) > request.startTime && '
         'jwt.grant == "revision-1" && jwt.role == "executor" && '
         '((jwt.namespace == "mcp-client-a" && jwt.project == "project-a" && jwt.dispatch == "dispatch-a") || '
         '(jwt.namespace == "mcp-client-b" && jwt.project == "project-b" && jwt.dispatch == "dispatch-b"))')
config = {"binds": [{"port": 8443, "listeners": [{"protocol": "HTTPS",
    "tls": {"cert": "/secrets/tls.crt", "key": "/secrets/tls.key"},
    "routes": [{"matches": [{"path": {"exact": "/mcp"}}],
        "policies": {"jwtAuth": {"mode": "strict", "issuer": "https://issuer.invalid",
            "audiences": ["tide-mcp-spike"], "jwks": {"file": "/secrets/jwks.json"},
            "jwtValidationOptions": {"requiredClaims": ["exp", "nbf", "iss", "aud", "sub"]}},
            "authorization": {"rules": [scope]},
            "mcpAuthorization": {"rules": [
                'mcp.tool.name in ["read", "slow"] && ((jwt.project == "project-a" && mcp.tool.target == "alpha") || (jwt.project == "project-b" && mcp.tool.target == "beta"))']}},
        "backends": [{"mcp": {"targets": targets, "statefulMode": "stateless", "prefixMode": "always", "failureMode": "failClosed"}}]}]}]}]}
add("Secret", "gateway", GW, stringData={**cert(f"gateway.{GW}.svc.cluster.local"), "ca.crt": ca_pem,
    "jwks.json": jwks, "config.yaml": yaml.safe_dump(config),
    **{f"{k}.token": v for k, v in upstream_tokens.items()}})
deployment("gateway", GW, pod("gateway", GATEWAY_IMAGE, ["-f", "/secrets/config.yaml"], "gateway"))
add("NetworkPolicy", "gateway", GW, spec={"podSelector": {"matchLabels": {"app": "gateway"}},
    "policyTypes": ["Ingress", "Egress"], "egress": [dns, rule(UP, None, 8443)],
    "ingress": [rule(ns, None, 8443, "from") for ns in [GW, "mcp-client-a", "mcp-client-b"]]})

add("Secret", "proxy", GW, stringData={"hosts": f"gateway.{GW}.svc.cluster.local\n"})
proxy = pod("proxy", PROXY_IMAGE, [], "proxy", [{"name": "TIDE_EGRESS_ALLOWED_HOSTS_FILE", "value": "/secrets/hosts"}])
proxy["securityContext"].update(runAsUser=31, runAsGroup=31, fsGroup=31)
proxy["containers"][0]["volumeMounts"].append({"name": "cache", "mountPath": "/var/cache/squid"})
proxy["volumes"].append({"name": "cache", "emptyDir": {}})
deployment("proxy", GW, proxy, port=3128)
add("NetworkPolicy", "proxy", GW, spec={"podSelector": {"matchLabels": {"app": "proxy"}},
    "policyTypes": ["Ingress", "Egress"], "egress": [dns, rule(GW, "gateway", 8443), rule(UP, None, 8443)],
    "ingress": [rule(ns, None, 3128, "from") for ns in ["mcp-client-a", "mcp-client-b"]]})

for project in ["a", "b"]:
    ns = "mcp-client-" + project
    tokens = {"valid": token(project)}
    # Fixture issuer generates validly signed but unauthorized identities as adversarial inputs.
    variants = {"wrong-project": {"project": "invalid"}, "wrong-namespace": {"namespace": "mcp-client-other"},
                "wrong-role": {"role": "verifier"}, "revoked-dispatch": {"dispatch": "revoked"},
                "stale-grant": {"grant": "revision-0"}, "expired": {"exp": int(time.time()) - 3600},
                "future": {"nbf": int(time.time()) + 3600}, "no-exp": {"exp": None},
                "wrong-audience": {"aud": "different"}, "wrong-issuer": {"iss": "https://other.invalid"}}
    for name, changes in variants.items():
        tokens[name] = token(project, **changes)
    add("Secret", "client", ns, stringData={"ca.crt": ca_pem, "tokens.json": json.dumps(tokens)})
    spec = pod("client", FIXTURE_IMAGE, ["-c", "import time; time.sleep(3600)"], "client",
               [{"name": "PROJECT", "value": project}])
    add("Pod", "client", ns, spec=spec)["metadata"]["labels"] = {"app": "client", "tideproject.k8s/role": "executor"}
    add("NetworkPolicy", "client", ns, spec={"podSelector": {"matchLabels": {"app": "client"}},
        "policyTypes": ["Egress"], "egress": [dns, rule(GW, "gateway", 8443), rule(GW, "proxy", 3128)]})

if os.environ.get("TIDE_MCP_QUALIFICATION_FILE"):
    # A file generated by issue/main.go; private temp directory only.
    from pathlib import Path
    qualification = json.loads(Path(os.environ["TIDE_MCP_QUALIFICATION_FILE"]).read_text())
    grants = [p["grant"] for p in qualification["projects"].values()]
    scope = ('timestamp(int(jwt.nbf)) <= request.startTime && timestamp(int(jwt.exp)) > request.startTime && '
             'jwt.gateway == "shared-tools" && jwt.revision == "revision-1" && jwt.role == "executor" && '
             'has(jwt.tools) && jwt.jti == jwt.dispatch && jwt.sub == jwt.namespace + "/" + jwt.project + "/" + jwt.dispatch && '
             '(' + ' || '.join('(' + ' && '.join('jwt.' + k + ' == ' + json.dumps(g[v]) for k, v in
                 [("namespace", "namespace"), ("project", "projectUID"), ("dispatch", "dispatchID"), ("grant", "digest")]) + ')'
                 for g in grants) + ')')
    policy = config["binds"][0]["listeners"][0]["routes"][0]["policies"]
    policy["jwtAuth"]["audiences"] = ["tide-mcp"]
    policy["authorization"]["rules"] = [scope]
    policy["mcpAuthorization"]["rules"] = ['mcp.tool.target + "_" + mcp.tool.name in jwt.tools']
    for item in items:
        if item["kind"] == "Secret" and item["metadata"]["name"] == "gateway":
            item["stringData"].update({"jwks.json": json.dumps(qualification["jwks"]), "config.yaml": yaml.safe_dump(config)})
        if item["kind"] == "Secret" and item["metadata"]["name"] == "client":
            project = item["metadata"]["namespace"][-1]
            item["stringData"].update({"tokens.json": json.dumps(qualification["projects"][project]["tokens"]),
                                      "grant.json": json.dumps(qualification["projects"][project]["grant"])})

print(json.dumps({"apiVersion": "v1", "kind": "List", "items": items}))
