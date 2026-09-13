#!/usr/bin/env python3
"""Owned Kind/Cilium qualification of shipped controller and inference paths.

All credentials and full request captures remain in a private temporary folder.
No ambient kubeconfig, cloud API or billable inference endpoint is used.
"""
import base64
import argparse
from copy import deepcopy
import hashlib
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import uuid

import yaml
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric import rsa

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "hack/probe-mcp-enforcement"))
from configuration import render_workloads
from recovery import Authority
from forward import GATEWAY
from fixtures import SCHEMA
from api_reads import read_with_retry
from image_archive import inspect_image, verify_archive
from check import tasks_complete, one_authorized_forward, imported_image_digest, artifact_task
from policy_profile import gateway_config, NS, LEDGER, UPSTREAM
from receipt_recovery import qualify_receipt_recovery
from settlement_recovery import acknowledgement_fault, interrupt_executor_settlement, recovered_executor
from missing_receipt_recovery import charge_fault, remove_executor_receipt, missing_task_terminal, qualify_missing_restart
from panel_recovery import panel_configuration, panel_charge_fault, recover_panel, qualify_panel_restart, panel_task_terminal
from round_recovery import (landed_fault, reduce_ack_fault, recover_tournament, recover_filter,
                            qualify_tournament_restart, qualify_filter_restart,
                            regen_seed_fault, recover_regen, regen_tasks_complete, qualify_regen_restart)
from negative_matrix import (job_create_fault, hold_and_release_retry, retry_ledger_settled,
                             run_negative_battery, qualify_negative_restart)
from trust_recovery import (begin_rotation, replace_registrar, qualify_stale_registrar,
                            superseded_project_removed, qualify_settled_history, round2_captures)
from third_party import (LEARN_TOOL, pin_live_learn_tool, learn_catalog, learn_gateway_config,
                         learn_world_egress, learn_captures_clean)
from memory_qualification import (SERVICE_URL as MEMORY_URL, ISSUER as MEMORY_ISSUER,
                                  memory_signing_material, memory_repo_id,
                                  memory_network_policies, qualify_memory, MemoryProbe)
from etcd_recovery import qualify_etcd_recovery
from workload_compare import emit as emit_workload
from workload_fixtures import FIXTURES as WORKLOAD_FIXTURES, workload_script
from workload_probe import baseline_fixture, evaluate as evaluate_workload, seed_fixture

NODE = "kindest/node:v1.33.7@sha256:d26ef333bdb2cbe9862a0f7c3803ecc7b4303d8cea8e814b481b09949d353040"
CILIUM_SHA = "06210eef7c23d15f7699c79e2fe3a1ec9c389024c5c5c006ea04022d322449a2"
IMAGES = {"manager": "tide-mcp-combined-manager:local", "runtime": "tide-mcp-qualified-client:local",
          "proxy": "tide-mcp-combined-credproxy:local", "policy": "tide-mcp-policy:local",
          "reporter": "tide-mcp-combined-reporter:local", "egress": "tide-mcp-spike-egress:local"}


def command(args, timeout=90, check=True):
    p = subprocess.run(args, capture_output=True, text=True, timeout=timeout, cwd=ROOT)
    if check and p.returncode:
        raise RuntimeError("command failed: " + args[0] + "\n" + p.stderr[-2000:])
    return p.stdout


def obj(kind, name, namespace=NS, **body):
    version = {"Deployment": "apps/v1", "Job": "batch/v1", "NetworkPolicy": "networking.k8s.io/v1",
               "RoleBinding": "rbac.authorization.k8s.io/v1", "ClusterRoleBinding": "rbac.authorization.k8s.io/v1",
               "Role": "rbac.authorization.k8s.io/v1", "Project": "tideproject.k8s/v1alpha3"}.get(kind, "v1")
    return {"apiVersion": version, "kind": kind, "metadata": {"name": name, **({"namespace": namespace} if namespace else {})}, **body}


def deployment(name, image, namespace=NS, *, command_line=None, args=None, secrets=None, env=None, account="default", port=None):
    secrets = secrets or {}
    container = {"name": name, "image": image, "imagePullPolicy": "IfNotPresent",
                 "securityContext": {"allowPrivilegeEscalation": False, "readOnlyRootFilesystem": True, "capabilities": {"drop": ["ALL"]}},
                 "resources": {"requests": {"cpu": "50m", "memory": "64Mi"}, "limits": {"cpu": "1", "memory": "512Mi"}},
                 "volumeMounts": [{"name": n, "mountPath": p, "readOnly": True} for n, p in secrets.items()]}
    if command_line:
        container["command"] = command_line
    if args:
        container["args"] = args
    if env:
        container["env"] = [{"name": n, "value": str(v)} for n, v in env.items()]
    if port:
        container["readinessProbe"] = {"tcpSocket": {"port": port}, "periodSeconds": 1}
    spec = {"serviceAccountName": account, "automountServiceAccountToken": account in ("manager", "tide-reporter", "policy"),
            "securityContext": {"runAsUser": 1000, "runAsGroup": 1000, "fsGroup": 1000, "runAsNonRoot": True, "seccompProfile": {"type": "RuntimeDefault"}},
            "containers": [container], "volumes": [{"name": n, "secret": {"secretName": n}} for n in secrets], "terminationGracePeriodSeconds": 5}
    return obj("Deployment", name, namespace, spec={"replicas": 1, "strategy": {"type": "Recreate"},
        "selector": {"matchLabels": {"app": name}}, "template": {"metadata": {"labels": {"app": name}}, "spec": spec}})


def service(name, port, target=None, namespace=NS):
    return obj("Service", name, namespace, spec={"selector": {"app": name}, "ports": [{"port": port, "targetPort": target or port}]})


def binding(name, role, account, namespace=NS, account_namespace=None, cluster=False):
    return obj("ClusterRoleBinding" if cluster else "RoleBinding", name, None if cluster else namespace,
               roleRef={"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole" if cluster else "Role", "name": role},
               subjects=[{"kind": "ServiceAccount", "name": account, "namespace": account_namespace or namespace}])


def network_policies():
    result = []
    def peer(namespace, labels=None):
        return {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": namespace}}, "podSelector": {"matchLabels": labels or {}}}
    def rule(namespace, name, source, destinations, ingress=False):
        # Only explicit endpoint/port pairs; no external IP range grants.
        direction = "ingress" if ingress else "egress"
        rules = [{"from" if ingress else "to": [peer(ns, labels)], "ports": [{"protocol": "TCP", "port": port}]} for ns, labels, port in destinations]
        result.append(obj("NetworkPolicy", name, namespace, spec={"podSelector": source, "policyTypes": [direction.title()], direction: rules}))
    for ns in (NS, LEDGER, UPSTREAM):
        result.append(obj("NetworkPolicy", "default-deny", ns, spec={"podSelector": {}, "policyTypes": ["Ingress", "Egress"]}))
        dns = peer("kube-system", {"k8s-app": "kube-dns"})
        result.append(obj("NetworkPolicy", "dns", ns, spec={"podSelector": {}, "policyTypes": ["Egress"],
            "egress": [{"to": [dns], "ports": [{"protocol": p, "port": 53} for p in ("UDP", "TCP")]}]}))
    workers = {"matchExpressions": [{"key": "tideproject.k8s/role", "operator": "In", "values": ["planner", "executor", "verifier"]}]}
    rule(NS, "workers", workers, [(LEDGER, {"app": "gateway-" + s}, 8443) for s in ("a", "b")] + [(NS, {"app": "egress"}, 3128)])
    rule(NS, "egress-in", {"matchLabels": {"app": "egress"}}, [(NS, {}, 3128)], True)
    rule(NS, "egress-out", {"matchLabels": {"app": "egress"}}, [(NS, {"app": "inference"}, 9443)])
    rule(NS, "inference-in", {"matchLabels": {"app": "inference"}}, [(NS, {"app": "egress"}, 9443)], True)
    for suffix in ("a", "b"):
        gw, policy = {"app": "gateway-" + suffix}, {"app": "policy-" + suffix}
        rule(LEDGER, "gateway-in-" + suffix, {"matchLabels": gw}, [(NS, {}, 8443)], True)
        rule(LEDGER, "gateway-out-" + suffix, {"matchLabels": gw}, [(LEDGER, policy, 9443)] + [(UPSTREAM, {"app": a}, 9443) for a in ("alpha", "beta")])
        rule(LEDGER, "policy-in-" + suffix, {"matchLabels": policy}, [(LEDGER, gw, 9443)], True)
    rule(UPSTREAM, "gateway-in", {}, [(LEDGER, {"app": "gateway-" + s}, 9443) for s in ("a", "b")], True)
    # Service translation and host identity are enforced by Cilium's API entity.
    for ns, name, selector in [(NS, "manager", {"matchLabels": {"app": "manager"}}),
                               (NS, "reporter", {"matchLabels": {"tideproject.k8s/role": "reporter"}}),
                               (LEDGER, "policy", {"matchLabels": {"role": "policy"}})]:
        result.append({"apiVersion": "cilium.io/v2", "kind": "CiliumNetworkPolicy", "metadata": {"name": name + "-api", "namespace": ns},
                       "spec": {"endpointSelector": selector, "egress": [{"toEntities": ["kube-apiserver"]}],
                                **({"ingress": [{"fromEntities": ["kube-apiserver"], "toPorts": [{"ports": [{"port": "9443", "protocol": "TCP"}]}]}]} if name == "manager" else {})}})
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--receipt-recovery", action="store_true", help="qualify settled manager restart and receipt retention beyond 600 seconds")
    parser.add_argument("--settlement-recovery", action="store_true", help="restart after a real executor charge but before its source acknowledgement")
    parser.add_argument("--missing-executor-receipt", action="store_true", help="remove a real uncharged executor Pod and qualify original-estimate fallback and legacy TTL migration")
    parser.add_argument("--panel-recovery", action="store_true", help="qualify pinned quorum panel under API denial, ownership ambiguity and missing receipt")
    parser.add_argument("--round-baseline", choices=("filter", "tournament"), help="exercise a real planner-requested two-candidate round before fault qualification")
    parser.add_argument("--round-recovery", choices=("filter", "tournament"), help="qualify reduce receipt faults: held landing/acknowledgement, receipt loss and settled restart")
    parser.add_argument("--regen-recovery", action="store_true", help="drive a real zero-clear regeneration with a held seed create and qualify the recorded decision replay")
    parser.add_argument("--negative-matrix", action="store_true", help="qualify combined scope/alias/bypass/limit denials, exhaustion, upstream error, Job-create retry and settled restart")
    parser.add_argument("--trust-recovery", action="store_true", help="qualify stale registrar fencing and cold signing/peer trust replacement with a second full dispatch")
    parser.add_argument("--third-party", action="store_true", help="drive the approved anonymous public documentation server through the shipped manager/Job/gateway path")
    parser.add_argument("--memory", action="store_true", help="qualify the M2 memory service: handoff, recall, restart recovery, dedup, poisoning, isolation, expiration and deletion")
    parser.add_argument("--etcd-recovery", action="store_true", help="physical etcd snapshot restore drill: fence, restore spent capacity, replace identity/signing, deny stale authority")
    parser.add_argument("--runtime-archive", type=Path, help="reuse a Docker-saved runtime archive after verifying it matches the current built image")
    parser.add_argument("--workload", choices=[f["id"] for f in WORKLOAD_FIXTURES],
                        help="M3 held-out workload fixture: seed its labelled memory records, drive its prompt, "
                             "and judge the committed artifact independently for retrieval and false-success metrics")
    args = parser.parse_args()
    # --workload with --memory is the candidate; without it, the memory-off
    # BASELINE. compare() pairs the two metric files. Forcing memory on would
    # make a baseline lap impossible and leave nothing to compare against.
    if args.round_baseline and (args.receipt_recovery or args.settlement_recovery or args.missing_executor_receipt or args.panel_recovery):
        parser.error("round baseline uses a separate run")
    if args.round_recovery and (args.round_baseline or args.receipt_recovery or args.settlement_recovery or args.missing_executor_receipt or args.panel_recovery):
        parser.error("round recovery uses a separate run")
    if args.regen_recovery and (args.round_baseline or args.round_recovery or args.receipt_recovery or args.settlement_recovery or args.missing_executor_receipt or args.panel_recovery):
        parser.error("regeneration recovery uses a separate run")
    if args.negative_matrix and (args.round_baseline or args.round_recovery or args.regen_recovery or args.receipt_recovery
                                 or args.settlement_recovery or args.missing_executor_receipt or args.panel_recovery):
        parser.error("the negative matrix uses a separate run")
    if args.trust_recovery and (args.negative_matrix or args.round_baseline or args.round_recovery or args.regen_recovery
                                or args.receipt_recovery or args.settlement_recovery or args.missing_executor_receipt or args.panel_recovery):
        parser.error("trust recovery uses a separate run")
    if args.third_party and (args.trust_recovery or args.negative_matrix or args.round_baseline or args.round_recovery
                             or args.regen_recovery or args.receipt_recovery or args.settlement_recovery
                             or args.missing_executor_receipt or args.panel_recovery):
        parser.error("the third-party path uses a separate run")
    if args.memory and (args.third_party or args.trust_recovery or args.negative_matrix or args.round_baseline
                        or args.round_recovery or args.regen_recovery or args.receipt_recovery
                        or args.settlement_recovery or args.missing_executor_receipt or args.panel_recovery):
        parser.error("memory qualification uses a separate run")
    if args.etcd_recovery and (args.memory or args.third_party or args.trust_recovery or args.negative_matrix
                               or args.round_baseline or args.round_recovery or args.regen_recovery
                               or args.receipt_recovery or args.settlement_recovery
                               or args.missing_executor_receipt or args.panel_recovery):
        parser.error("the etcd recovery drill uses a separate run")
    round_mode = args.round_baseline or args.round_recovery or ("filter" if args.regen_recovery else None)
    if args.missing_executor_receipt and (args.receipt_recovery or args.settlement_recovery):
        parser.error("missing executor receipt uses a separate expected-failure run")
    if args.panel_recovery and (args.receipt_recovery or args.settlement_recovery or args.missing_executor_receipt):
        parser.error("panel recovery uses a separate expected-failure run")
    os.umask(0o077)
    evidence = Path(tempfile.mkdtemp(prefix="tide-mcp-combined-"))
    sources = {p.name: p.read_text() for p in Path(__file__).parent.glob("*.py")}
    source_dir = evidence / "source"
    source_dir.mkdir()
    for filename, contents in sources.items():
        (source_dir / filename).write_text(contents)
    print("Private qualification evidence: " + str(evidence), flush=True)
    run_started = time.monotonic()
    cluster = "tide-mcp-combined-" + uuid.uuid4().hex[:12]
    kubeconfig = evidence / "kubeconfig"
    records, owned = [], False
    def kube(*args, namespace=NS, **kw):
        scope = ["-n", namespace] if namespace else []
        def execute():
            return command(["kubectl", "--kubeconfig", str(kubeconfig), *scope, *args], **kw)
        if args and args[0] == "get":
            kw.setdefault("timeout", 30)
            def retried(attempt, error):
                with (evidence / "api-read-retries.jsonl").open("a") as output:
                    output.write(json.dumps({"attempt": attempt, "error": error}) + "\n")
                print("Retrying read-only Kubernetes get after TLS handshake timeout", flush=True)
            return read_with_retry(execute, retried)
        return execute()
    def apply(items, name):
        path = evidence / (name + ".json")
        path.write_text(json.dumps({"apiVersion": "v1", "kind": "List", "items": items}))
        kube("apply", "-f", str(path), namespace=None)
    def record(name, passed, **detail):
        records.append({"check": name, "passed": passed, **detail})
        (evidence / "report.json").write_text(json.dumps({"gate_decision": "BLOCKED", "records": records}, indent=2))
        print(json.dumps(records[-1]), flush=True)
        if not passed:
            raise AssertionError(name)
    def wait_for(description, predicate, seconds=180):
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            if predicate():
                return
            time.sleep(2)
        raise TimeoutError(description)
    def interrupted(*_):
        raise KeyboardInterrupt
    signal.signal(signal.SIGTERM, interrupted)
    try:
        def inspect_retried(attempt, error):
            with (evidence / "docker-inspect-retries.jsonl").open("a") as output:
                output.write(json.dumps({"attempt": attempt, "error": error}) + "\n")
            print("Retrying read-only docker image inspect after transient missing-image response", flush=True)
        images = dict(IMAGES)
        if args.memory:
            images["memory"] = "tide-memory:local"
        info = {k: inspect_image(command, v, retried=inspect_retried) for k, v in images.items()}
        (evidence / "images.json").write_text(json.dumps({k: {"id": v["Id"], "digests": v["RepoDigests"]} for k, v in info.items()}, indent=2))
        runtime_archive = (args.runtime_archive or evidence / "runtime.tar").resolve()
        started = time.monotonic()
        if args.runtime_archive is None:
            print("Exporting runtime image before cluster startup", flush=True)
            command(["docker", "image", "save", "--output", str(runtime_archive), IMAGES["runtime"]], timeout=300)
        archive_digest = verify_archive(runtime_archive, IMAGES["runtime"], info["runtime"]["Id"])
        record("runtime-archive-matches-built-image", True, sha256=archive_digest,
               reused=args.runtime_archive is not None, elapsedSeconds=round(time.monotonic() - started, 2))
        pinned = None
        if args.third_party:
            # Anonymous discovery only; live schemas are per-run probe inputs
            # digested by the production engine, never catalog approval.
            pinned = pin_live_learn_tool(evidence, command)
            record("live-third-party-tool-pinned", True, negotiated=pinned["negotiated"],
                   inputDigest=pinned["input"]["digest"], outputDigest=pinned["output"]["digest"])
        if cluster in command(["kind", "get", "clusters"]).splitlines():
            raise RuntimeError("generated cluster already exists")
        config = {"kind": "Cluster", "apiVersion": "kind.x-k8s.io/v1alpha4", "networking": {"disableDefaultCNI": True},
                  "nodes": [{"role": "control-plane", "kubeadmConfigPatches": ["kind: ClusterConfiguration\ncontrollerManager:\n  extraArgs:\n    resource-quota-sync-period: 10s\n"]}]}
        (evidence / "kind.yaml").write_text(yaml.safe_dump(config))
        owned = True
        command(["kind", "create", "cluster", "--name", cluster, "--image", NODE, "--config", str(evidence / "kind.yaml"), "--kubeconfig", str(kubeconfig)], timeout=180)
        chart = evidence / "cilium.tgz"
        command(["curl", "--fail", "--silent", "--show-error", "--location", "--max-time", "120", "https://helm.cilium.io/cilium-1.20.1.tgz", "-o", str(chart)], timeout=130)
        assert hashlib.sha256(chart.read_bytes()).hexdigest() == CILIUM_SHA
        for image_name, image_ref in images.items():
            print("Loading fixture image: " + image_name, flush=True)
            started = time.monotonic()
            if image_name == "runtime":
                command(["kind", "load", "image-archive", str(runtime_archive), "--name", cluster], timeout=360)
            else:
                command(["kind", "load", "docker-image", image_ref, "--name", cluster], timeout=360)
            record("fixture-image-loaded", True, image=image_name, elapsedSeconds=round(time.monotonic() - started, 2))
        # Read the manifest actually imported into Kind. Classic Docker stores
        # expose only config IDs for local builds, not repository digests.
        imported_ref = "docker.io/library/" + IMAGES["runtime"]
        listing = command(["docker", "exec", cluster + "-control-plane", "ctr", "-n", "k8s.io", "images", "list", "name==" + imported_ref])
        runtime_digest = imported_image_digest(listing, imported_ref)
        manifest_text = command(["docker", "exec", cluster + "-control-plane", "ctr", "-n", "k8s.io", "content", "get", runtime_digest])
        record("imported-runtime-matches-built-config", hashlib.sha256(manifest_text.encode()).hexdigest() == runtime_digest.split(":", 1)[1]
               and json.loads(manifest_text).get("config", {}).get("digest") == info["runtime"]["Id"])
        (evidence / "runtime-manifest.json").write_text(manifest_text)
        runtime_ref = "tide-mcp-qualified-client@" + runtime_digest
        # Resolve the exact catalog reference without changing the Job image.
        command(["docker", "exec", cluster + "-control-plane", "ctr", "-n", "k8s.io", "images", "tag", "docker.io/library/" + IMAGES["runtime"], "docker.io/library/" + runtime_ref])
        # Avoid competing with Cilium bootstrap while importing image layers.
        command(["helm", "install", "cilium", str(chart), "--namespace", "kube-system", "--kubeconfig", str(kubeconfig),
                 "--set", "operator.replicas=1", "--set", "ipam.mode=kubernetes", "--set", "kubeProxyReplacement=false"], timeout=120)
        kube("wait", "--for=condition=Ready", "nodes", "--all", "--timeout=300s", timeout=310)
        record("owned-kind-cilium-ready", True)
        kube("apply", "-f", str(ROOT / "config/crd/bases"))
        for ns in (NS, LEDGER, UPSTREAM):
            kube("create", "namespace", ns)
        kube("apply", "-f", str(ROOT / "config/mcp/roles.yaml"), namespace=LEDGER)
        wait_for("ledger quota initialization", lambda: "count/mcpgrants.tideproject.k8s" in json.loads(kube("get", "resourcequota", "mcp-ledger-count", "-o", "json", namespace=LEDGER)).get("status", {}).get("used", {}), 450)
        authority = Authority()
        def signing_material():
            key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
            private_pem = key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()).decode()
            public_pem = key.public_key().public_bytes(serialization.Encoding.PEM, serialization.PublicFormat.SubjectPublicKeyInfo).decode()
            numbers = key.public_key().public_numbers()
            encode_int = lambda n: base64.urlsafe_b64encode(n.to_bytes((n.bit_length()+7)//8, "big")).rstrip(b"=").decode()
            jwks_object = {"keys": [{"kty": "RSA", "kid": "fixture", "use": "sig", "alg": "RS256", "n": encode_int(numbers.n), "e": encode_int(numbers.e)}]}
            return private_pem, public_pem, jwks_object
        private, public, jwks = signing_material()
        nonce = uuid.uuid4().hex
        endpoint = {"name": "fixture", "namespaces": [NS], "protocol": "openai-chat", "baseURL": f"https://inference.{NS}.svc.cluster.local/api/v1",
                    "model": "fixture-coder", "revision": "fixture-r1", "secretName": "inference-key", "secretKey": "api-key", "caSecretName": "inference-tls",
                    "maxConcurrent": 3, "reserveCents": 10, "usageMode": "fixed", "inputCentsPerMillion": 20, "outputCentsPerMillion": 40}
        setup = [obj("ServiceAccount", a) for a in ("manager", "tide-subagent", "tide-reporter")]
        setup += [obj("PersistentVolumeClaim", "tide-projects", spec={"accessModes": ["ReadWriteOnce"], "resources": {"requests": {"storage": "1Gi"}}}),
                  obj("Secret", "tide-signing-key", stringData={"TIDE_SIGNING_KEY": "fixture-only-signing-key-at-least-32-bytes"}),
                  obj("Secret", "inference-key", stringData={"api-key": "fixture-only-key"}),
                  obj("Secret", "gateway-ca", stringData={"ca.crt": authority.pem})]
        manager_role = yaml.safe_load((ROOT / "config/rbac/role.yaml").read_text())
        manager_role["metadata"] = {"name": "combined-manager"}
        leader_role = yaml.safe_load((ROOT / "config/rbac/leader_election_role.yaml").read_text())
        leader_role["metadata"] = {"name": "leader", "namespace": NS}
        setup += [manager_role, leader_role, binding("combined-manager", "combined-manager", "manager", cluster=True), binding("leader", "leader", "manager"),
                  binding("registrar", "mcp-registrar", "manager", LEDGER, NS),
                  obj("Role", "reporter", rules=[{"apiGroups": ["tideproject.k8s"], "resources": ["milestones", "phases", "plans", "tasks", "waves"], "verbs": ["create", "get", "list"]},
                                                    {"apiGroups": ["tideproject.k8s"], "resources": ["projects"], "verbs": ["get"]}]),
                  binding("reporter", "reporter", "tide-reporter")]
        workload_fixture = next((f for f in WORKLOAD_FIXTURES if f["id"] == args.workload), None)
        workload_mapping = None
        def make_project(name):
            servers = [{"server": "alpha", "roles": ["executor"], "allow": ["read"]}]
            if args.third_party:
                servers = [{"server": "learn", "roles": ["executor"], "allow": [LEARN_TOOL]}]
            outcome = "Read approved MCP evidence and persist it as result.txt."
            if args.workload:
                # The fixture id must appear verbatim: it is the marker the
                # scripted inference matches to pick this fixture's answer.
                outcome = "%s (fixture %s) Write the answer to result.txt." % (
                    workload_fixture["prompt"], workload_fixture["id"])
            spec = {"schemaRevision": "v1alpha3", "targetRepo": "https://git.example.invalid/fixture.git", "outcomePrompt": outcome,
                "budget": {"absoluteCapCents": 10000}, "maxAttemptsPerTask": 1,
                "subagent": {"image": runtime_ref, "endpoint": "fixture", "verifierEndpoint": "fixture"},
                "mcp": {"gatewayRef": "tools", "servers": servers},
                "gates": {"milestone": "auto", "phase": "auto", "plan": "auto", "task": "auto", "pauseBetweenWaves": False}}
            if args.memory:
                spec["memory"] = {"mode": "project", "recall": "optional", "maxPromptTokens": 1500}
            return obj("Project", name, spec=spec)
        apply(setup + [make_project("combined")], "bootstrap")
        project_uid = json.loads(kube("get", "project", "combined", "-o", "json"))["metadata"]["uid"]
        tool = {"server": "alpha", "name": "read", "readOnly": True, "inputSchema": SCHEMA,
                "schemaDigest": hashlib.sha256(json.dumps(SCHEMA, sort_keys=True, separators=(",", ":")).encode()).hexdigest()}
        def build_catalog(uid):
            return [{"name": "tools", "url": f"https://gateway-a.{LEDGER}.svc.cluster.local:8443/mcp", "revision": "v1", "protocol": "2025-11-25",
                     "caSecretName": "gateway-ca", "runtimeImages": [runtime_ref], "tools": [tool],
                     "permissions": [{"namespace": NS, "projectUID": uid, "role": "executor", "tools": ["alpha_read"]}],
                     "limits": {"maxCalls": 2, "maxResultBytes": 4096, "timeoutSeconds": 5}}]
        catalog = learn_catalog(pinned, runtime_ref, project_uid, NS) if args.third_party else build_catalog(project_uid)
        resources = []
        for mode, ns in [("inference", NS), ("alpha", UPSTREAM), ("beta", UPSTREAM)]:
            hostname = f"{mode}.{ns}.svc.cluster.local"
            tls = {**authority.cert([hostname, f"{mode}.{ns}.svc"]), "ca.crt": authority.pem}
            resources += [obj("Secret", mode + "-tls", ns, stringData=tls), obj("Secret", "source-" + mode, ns, stringData={"fixtures.py": sources["fixtures.py"]})]
            dep = deployment(mode, runtime_ref, ns, command_line=["python", "/source/fixtures.py"], secrets={mode + "-tls": "/tls", "source-" + mode: "/source"},
                             env={"FIXTURE_MODE": mode, "FIXTURE_NONCE": nonce, "FIXTURE_ROUND": round_mode or "",
                                  "FIXTURE_BLOCK_FIRST_ROUND": "1" if args.regen_recovery else "",
                                  "FIXTURE_MCP_TOOL": "learn_" + LEARN_TOOL if args.third_party else "",
                                  "FIXTURE_MEMORY": "1" if args.memory else "",
                                  "FIXTURE_WORKLOAD": json.dumps(workload_script(memory=bool(args.memory)))
                                  if args.workload else ""}, port=9443)
            dep["spec"]["template"]["spec"]["volumes"].append({"name": "evidence", "emptyDir": {}})
            dep["spec"]["template"]["spec"]["containers"][0]["volumeMounts"].append({"name": "evidence", "mountPath": "/evidence"})
            resources += [dep, service(mode, 443 if mode == "inference" else 9443, 9443, ns)]
        def policy_tls_secret(leg_authority, public_pem):
            return obj("Secret", "policy-tls", LEDGER, stringData={**leg_authority.cert([f"policy-{s}.{LEDGER}.svc.cluster.local" for s in ("a", "b")]),
                       "ca.crt": leg_authority.pem, "public.pem": public_pem})
        def gateway_tls_secret(peer_authority, jwks_object, backend_roots):
            # The worker-facing server certificate stays on the original
            # authority; the policy-leg peer identity and roots may rotate.
            peer = peer_authority.cert(uri="spiffe://tide.invalid/gateway")
            return obj("Secret", "gateway-tls", LEDGER, stringData={**authority.cert([f"gateway-{s}.{LEDGER}.svc.cluster.local" for s in ("a", "b")]),
                       "ca.crt": backend_roots, "peer.crt": peer["tls.crt"], "peer.key": peer["tls.key"], "jwks.json": json.dumps(jwks_object)})
        def gateway_config_secret(suffix, uid):
            config = learn_gateway_config(suffix, uid) if args.third_party else gateway_config(suffix, uid)
            return obj("Secret", "config-" + suffix, LEDGER, stringData={"config.json": json.dumps(config)})
        resources += [policy_tls_secret(authority, public), gateway_tls_secret(authority, jwks, authority.pem)]
        resources += [r for r in render_workloads(IMAGES["policy"]) if r["kind"] != "CronJob"]
        for suffix in ("a", "b"):
            resources += [gateway_config_secret(suffix, project_uid),
                          deployment("gateway-" + suffix, GATEWAY, LEDGER, args=["-f", "/config/config.json"], secrets={"gateway-tls": "/secrets", "config-" + suffix: "/config"}, port=8443),
                          service("gateway-" + suffix, 8443, namespace=LEDGER)]
        memory_private = None
        if args.memory:
            memory_private, memory_public = memory_signing_material()
            (evidence / "memory-signing.pem").write_text(memory_private)
            memory_tls = {**authority.cert([f"memory.{NS}.svc.cluster.local", f"memory.{NS}.svc"]), "ca.crt": authority.pem}
            resources += [obj("PersistentVolumeClaim", "memory-store", spec={"accessModes": ["ReadWriteOnce"], "resources": {"requests": {"storage": "256Mi"}}}),
                          obj("Secret", "memory-tls", stringData=memory_tls),
                          obj("Secret", "memory-auth", stringData={"public.pem": memory_public})]
            memory_dep = deployment("memory", images["memory"], secrets={"memory-tls": "/tls", "memory-auth": "/auth"},
                                    env={"TIDE_MEMORY_BASE": "/memory-store", "TIDE_MEMORY_PUBLIC_KEY": "/auth/public.pem",
                                         "TIDE_MEMORY_ISSUER": MEMORY_ISSUER, "TIDE_MEMORY_TLS_CERT": "/tls/tls.crt",
                                         "TIDE_MEMORY_TLS_KEY": "/tls/tls.key"}, port=9443)
            memory_dep["spec"]["template"]["spec"]["volumes"].append({"name": "store", "persistentVolumeClaim": {"claimName": "memory-store"}})
            memory_dep["spec"]["template"]["spec"]["containers"][0]["volumeMounts"].append({"name": "store", "mountPath": "/memory-store"})
            resources += [memory_dep, service("memory", 9443)]
        proxy = deployment("egress", IMAGES["egress"], env={"TIDE_EGRESS_ALLOWED_HOSTS": f"inference.{NS}.svc.cluster.local"}, port=3128)
        proxy_spec = proxy["spec"]["template"]["spec"]
        proxy_spec["securityContext"].update(runAsUser=31, runAsGroup=31, fsGroup=31)
        proxy_spec["volumes"].append({"name": "cache", "emptyDir": {}})
        proxy_spec["containers"][0]["volumeMounts"].append({"name": "cache", "mountPath": "/var/cache/squid"})
        resources += [proxy, service("egress", 3128)]
        apply(resources + network_policies() + (learn_world_egress(LEDGER) if args.third_party else [])
              + (memory_network_policies(NS) if args.memory else []), "services")
        for ns, names in [(NS, ["inference", "egress"] + (["memory"] if args.memory else [])), (UPSTREAM, ["alpha", "beta"]), (LEDGER, ["gateway-a", "gateway-b", "policy-a", "policy-b"])]:
            for name in names:
                kube("rollout", "status", "deployment/" + name, "--timeout=120s", namespace=ns, timeout=130)
        record("combined-services-ready", True)
        if args.workload and args.memory:
            # Seed HERE, in the only deterministic window: the Project exists
            # (bootstrap) and memory is Ready (just above), but the manager is
            # not deployed until later, so nothing is reconciling yet and the
            # records are certainly in place before any executor can recall.
            # Seeding after the manager starts would race the planner chain.
            seeder = deployment("negative", runtime_ref,
                                command_line=["python", "-c", "import signal; signal.pause()"],
                                secrets={"gateway-ca": "/trust", "negative-caller": "/negative"})
            seeder["spec"]["template"]["metadata"]["labels"]["tideproject.k8s/role"] = "executor"
            apply([obj("Secret", "negative-caller", stringData={"memory_probe.py": sources["memory_probe.py"]}),
                   seeder], "workload-seeder")
            kube("rollout", "status", "deployment/negative", "--timeout=90s", timeout=100)
            workload_probe = MemoryProbe(kube, command, evidence, record,
                                         {"namespace": NS, "projectUID": project_uid,
                                          "repoID": memory_repo_id("https://git.example.invalid/fixture.git")},
                                         evidence / "memory-signing.pem")
            workload_mapping = seed_fixture(workload_probe, workload_fixture)
            record("workload-fixture-seeded", True, fixture=workload_fixture["id"],
                   seeded=len(workload_mapping))
        # Seed only repository input. No dispatch envelope, grant, Job result or
        # Task status is authored by the fixture. Real planners create the DAG.
        seed = '''import os, subprocess
from pathlib import Path
root = Path('/data') / os.environ['PROJECT_UID'] / 'workspace'
root.mkdir(parents=True)
repo = root / 'seed'
def git(*args): subprocess.run(['git', *args], check=True, capture_output=True)
git('init', '-b', 'main', str(repo))
git('-C', str(repo), 'config', 'user.name', 'Fixture')
git('-C', str(repo), 'config', 'user.email', 'fixture@example.invalid')
(repo / 'README.md').write_text('Anonymous deterministic qualification repository.\\n')
git('-C', str(repo), 'add', '.')
git('-C', str(repo), 'commit', '-m', 'fixture input')
git('clone', '--bare', str(repo), str(root / 'repo.git'))
for path in [root, *root.rglob('*')]:
    if not path.is_symlink():
        os.chown(path, 1000, 1000)
        os.chmod(path, 0o2775 if path.is_dir() else path.stat().st_mode | 0o020)
print('repository seeded')
'''
        def make_seed_pod(uid):
            return {"restartPolicy": "Never", "automountServiceAccountToken": False, "containers": [{"name": "seed", "image": runtime_ref, "command": ["python", "-c", seed],
                    "securityContext": {"runAsUser": 0}, "env": [{"name": "PROJECT_UID", "value": uid}], "volumeMounts": [{"name": "workspace", "mountPath": "/data"}]}],
                    "volumes": [{"name": "workspace", "persistentVolumeClaim": {"claimName": "tide-projects"}}]}
        seed_pod = make_seed_pod(project_uid)
        apply([obj("Job", "seed", spec={"backoffLimit": 0, "template": {"spec": seed_pod}})], "seed")
        kube("wait", "--for=condition=Complete", "job/seed", "--timeout=120s", timeout=130)
        caller = deployment("caller", runtime_ref, command_line=["python", "-c", "import signal; signal.pause()"], secrets={"gateway-ca": "/trust"})
        caller["spec"]["template"]["metadata"]["labels"]["tideproject.k8s/role"] = "executor"
        apply([caller], "caller")
        kube("rollout", "status", "deployment/caller", "--timeout=60s", timeout=65)
        # TCP readiness does not prove Cilium/Squid/TLS are ready together. This
        # deliberately unauthenticated request must reach the fixture's 403;
        # it neither carries a provider key nor consumes inference/ledger work.
        probe = '''import json, ssl, urllib.request, urllib.error
opener = urllib.request.build_opener(urllib.request.ProxyHandler({'https': 'http://egress.mcp-work.svc:3128'}),
    urllib.request.HTTPSHandler(context=ssl.create_default_context(cafile='/trust/ca.crt')))
try:
    opener.open(urllib.request.Request('https://inference.mcp-work.svc.cluster.local/api/v1/chat/completions', data=b'{}'), timeout=5)
except urllib.error.HTTPError as e:
    print(json.dumps({'status': e.code}))
except Exception as e:
    print(json.dumps({'error': str(e)}))
'''
        def ready():
            result = kube("exec", "deployment/caller", "--", "python", "-c", probe)
            with (evidence / "inference-readiness.jsonl").open("a") as log:
                log.write(result)
            return json.loads(result).get("status") == 403
        wait_for("proxy/TLS denial readiness", ready, 90)
        record("inference-proxy-tls-path-ready", True)
        # The run branch describes the repository input seeded above. Clone and
        # import are outside this fixture; no model/controller result is seeded.
        kube("patch", "project", "combined", "--subresource=status", "--type=merge", "-p", json.dumps({"status": {"git": {"branchName": "main"}}}))
        webhook = {**authority.cert([f"manager.{NS}.svc"]), "ca.crt": authority.pem}
        env = {"TIDE_SIGNING_KEY": "fixture-only-signing-key-at-least-32-bytes", "TIDE_INFERENCE_ENDPOINTS": json.dumps([endpoint]),
               "TIDE_MCP_CATALOG_FILE": "/config/catalog.json", "TIDE_MCP_SIGNING_KEY_FILE": "/config/signing.pem", "TIDE_MCP_ISSUER": "https://issuer.invalid",
               "TIDE_MCP_KEY_ID": "fixture", "TIDE_MCP_LEDGER_NAMESPACE": LEDGER, "CLAUDE_SUBAGENT_IMAGE": runtime_ref,
               "TIDE_VERIFIER_IMAGE": runtime_ref, "TIDE_REPORTER_IMAGE": IMAGES["reporter"], "TIDE_EGRESS_PROXY_ENDPOINT": f"http://egress.{NS}.svc:3128",
               "TIDE_AGENT_NAME": "Fixture", "TIDE_AGENT_EMAIL": "fixture@example.invalid", "POD_NAMESPACE": NS}
        if args.memory:
            env.update({"TIDE_MEMORY_SIGNING_KEY_FILE": "/config/memory-signing.pem", "TIDE_MEMORY_ISSUER": MEMORY_ISSUER,
                        "TIDE_MEMORY_KEY_ID": "memory-fixture", "TIDE_MEMORY_URL": MEMORY_URL,
                        "TIDE_MEMORY_CA_SECRET": "gateway-ca", "TIDE_MEMORY_INGEST_IMAGE": images["memory"]})
        manager = deployment("manager", IMAGES["manager"], args=["--config=/config/config.yaml", "--leader-elect=true", "--metrics-bind-address=0", "--webhook-cert-path=/tls",
                              "--credproxy-image=" + IMAGES["proxy"], '--verify-levels-json={"task":{"enabled":true}}'],
                             secrets={"manager-config": "/config", "manager-tls": "/tls"}, env=env, account="manager", port=9443)
        if args.panel_recovery:
            manager["spec"]["template"]["spec"]["containers"][0]["args"][-1] = "--verify-levels-json=" + json.dumps(panel_configuration())
        if round_mode:
            config = {"enabled": True, "n": 2}
            flag = "--generate-filter-levels-json="
            if round_mode == "tournament":
                config["panel"] = panel_configuration()["task"]["panel"]
                flag = "--tournament-levels-json="
            manager["spec"]["template"]["spec"]["containers"][0]["args"].append(flag + json.dumps({"plan": config}))
        manager["spec"]["template"]["spec"]["volumes"].append({"name": "workspace", "persistentVolumeClaim": {"claimName": "tide-projects"}})
        manager["spec"]["template"]["spec"]["containers"][0]["readinessProbe"] = {"httpGet": {"path": "/readyz", "port": 8081}, "periodSeconds": 2}
        manager["spec"]["replicas"] = 0
        manager["spec"]["template"]["spec"]["containers"][0]["volumeMounts"].append({"name": "workspace", "mountPath": "/workspaces"})
        def manager_config_secret(signing_pem, catalog_list):
            data = {"config.yaml": "plannerConcurrency: 2\nexecutorConcurrency: 2\n",
                    "catalog.json": json.dumps(catalog_list), "signing.pem": signing_pem}
            if memory_private is not None:
                data["memory-signing.pem"] = memory_private
            return obj("Secret", "manager-config", stringData=data)
        apply([manager_config_secret(private, catalog),
               obj("Secret", "manager-tls", stringData=webhook), manager, service("manager", 443, 9443)], "manager")
        hooks = list(yaml.safe_load_all((ROOT / "config/webhook/manifests.yaml").read_text()))
        for resource in hooks:
            for hook in resource["webhooks"]:
                hook["clientConfig"]["service"].update(name="manager", namespace=NS)
                hook["clientConfig"]["caBundle"] = base64.b64encode(authority.pem.encode()).decode()
        apply(hooks, "webhooks")
        if args.settlement_recovery:
            apply(acknowledgement_fault(NS), "executor-ack-fault")
        if args.missing_executor_receipt:
            apply(charge_fault(NS), "executor-charge-fault")
        if args.panel_recovery:
            apply(panel_charge_fault(NS), "panel-charge-fault")
        if args.round_recovery == "tournament":
            apply(landed_fault(NS), "tournament-landed-fault")
        if args.round_recovery == "filter":
            apply(reduce_ack_fault(NS), "reduce-ack-fault")
        if args.regen_recovery:
            apply(regen_seed_fault(NS), "regen-seed-fault")
        if args.negative_matrix:
            (evidence / "signing.pem").write_text(private)
            apply(job_create_fault(NS), "executor-create-fault")
        kube("scale", "deployment/manager", "--replicas=1")
        kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
        record("shipped-manager-running", True)
        pending_boundary = None
        if args.settlement_recovery:
            pending_boundary = interrupt_executor_settlement(kube, evidence, record, wait_for)
        missing_boundary = None
        if args.missing_executor_receipt:
            missing_boundary = remove_executor_receipt(kube, evidence, record, wait_for)
        panel_boundary = None
        if args.panel_recovery:
            panel_boundary = recover_panel(kube, apply, evidence, record, wait_for, runtime_ref, NS)
        round_boundary = None
        if args.round_recovery == "tournament":
            round_boundary = recover_tournament(kube, evidence, record, wait_for)
        if args.round_recovery == "filter":
            round_boundary = recover_filter(kube, evidence, record, wait_for)
        regen_state = None
        if args.regen_recovery:
            regen_state = recover_regen(kube, evidence, record, wait_for)
        negative_state = None
        if args.negative_matrix:
            negative_state = hold_and_release_retry(kube, evidence, record, wait_for)
        observed_jobs, observed_pods = {}, {}
        def task_done():
            for kind, history in [("jobs", observed_jobs), ("pods", observed_pods)]:
                for resource in json.loads(kube("get", kind, "-o", "json"))["items"]:
                    history[resource["metadata"]["uid"]] = resource
                (evidence / ("observed-" + kind + ".json")).write_text(json.dumps(list(history.values()), indent=2))
            for job in observed_jobs.values():
                if any(c.get("type") == "Failed" and c.get("status") == "True" for c in job.get("status", {}).get("conditions", [])):
                    raise AssertionError("dispatched Job failed: " + job["metadata"]["name"])
            tasks = json.loads(kube("get", "tasks", "-o", "json"))["items"]
            (evidence / "tasks.json").write_text(json.dumps(tasks, indent=2))
            if panel_boundary:
                return panel_task_terminal(tasks)
            if regen_state:
                return regen_tasks_complete(tasks, regen_state["reduceName"])
            return missing_task_terminal(tasks) if missing_boundary else tasks_complete(tasks)
        wait_for("manager Task completion", task_done, 600)
        outcome_check = "manager-panel-halted-without-original-outcome" if panel_boundary else (
            "manager-task-failed-without-original-outcome" if missing_boundary else "manager-task-succeeded")
        record(outcome_check, True)
        if round_mode:
            plan = json.loads(kube("get", "plan", "combined-plan", "-o", "json"))
            (evidence / "round-plan.json").write_text(json.dumps(plan, indent=2))
            field = "tournament" if round_mode == "tournament" else "generateFilter"
            request = plan["spec"].get(field, {})
            record("authored-round-request-preserved", request.get("n") == 2 and bool(request.get("prompt")))
            evaluators = [j for j in observed_jobs.values() if j["metadata"].get("labels", {}).get("tideproject.k8s/filter-verifier") == "true"]
            expected_seats = 6 if round_mode == "tournament" else (4 if args.regen_recovery else 2)
            record("requested-round-evaluators-completed", len(evaluators) == expected_seats and all(
                any(c.get("type") == "Complete" and c.get("status") == "True" for c in j.get("status", {}).get("conditions", [])) for j in evaluators),
                round=round_mode, expectedSeats=expected_seats, observedSeats=len(evaluators))
        if pending_boundary:
            project = json.loads(kube("get", "project", "combined", "-o", "json"))
            tasks = json.loads(kube("get", "tasks", "-o", "json"))["items"]
            jobs = json.loads(kube("get", "jobs", "-o", "json"))["items"]
            record("pending-executor-recovered-once-before-success", recovered_executor(pending_boundary, project, tasks, jobs))
        grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
        (evidence / "grants.json").write_text(json.dumps(grants, indent=2))
        if negative_state:
            record("production-ledger-debited-once", retry_ledger_settled(grants, negative_state["heldGrantNames"]),
                   heldCandidates=len(negative_state["heldGrantNames"]), registrations=len(grants))
        else:
            record("production-ledger-debited-once", len(grants) == 1 and grants[0].get("status", {}).get("spent") == 1)
        for ns, mode in [(NS, "inference"), (UPSTREAM, "alpha"), (UPSTREAM, "beta")]:
            # An untouched fixture has no capture file; that absence is itself
            # evidence. Exec-level failures still surface as errors.
            capture = kube("exec", "deployment/" + mode, "--", "sh", "-c", "cat /evidence/requests.jsonl 2>/dev/null || true", namespace=ns)
            (evidence / (mode + "-requests.jsonl")).write_text(capture)
        alpha = [json.loads(line) for line in (evidence / "alpha-requests.jsonl").read_text().splitlines()]
        beta = [json.loads(line) for line in (evidence / "beta-requests.jsonl").read_text().splitlines()]
        if args.third_party:
            record("no-local-upstream-calls-in-third-party-mode", learn_captures_clean(alpha, beta))
        else:
            record("one-correlated-authorized-upstream-attempt", one_authorized_forward(alpha + beta))
        record("backend-credentials-replaced", all(r["headers"].get("authorization", r["headers"].get("Authorization")) == "Bearer fixture-" + r["mode"] for r in alpha + beta))
        def make_check_job(job_name, checked_task_uid, workspace_uid):
            checker = deepcopy(make_seed_pod(workspace_uid))
            if args.workload:
                # Return the text and judge it runner-side. Expressing the
                # fixture's oracle as the Task's own gateCommand would mean a
                # wrong answer could never reach Succeeded, making
                # falseSuccessRate structurally 0 and meaningless.
                expectation = {"name": "EXPECTED_MODE", "value": "artifact"}
            elif args.third_party:
                expectation = {"name": "EXPECTED_MODE", "value": "structural"}
            else:
                expectation = {"name": "EXPECTED_RESULT", "value": "alpha:" + nonce}
            checker["containers"][0].update(name="checker", command=["python", "-c", sources["check.py"]],
                securityContext={"runAsUser": 1000, "runAsGroup": 1000, "allowPrivilegeEscalation": False, "readOnlyRootFilesystem": True, "capabilities": {"drop": ["ALL"]}},
                env=[{"name": "TASK_UID", "value": checked_task_uid}, expectation],
                volumeMounts=[{"name": "workspace", "mountPath": "/workspace", "subPath": workspace_uid + "/workspace", "readOnly": True}])
            return obj("Job", job_name, spec={"backoffLimit": 0, "activeDeadlineSeconds": 60, "template": {"spec": checker}})
        task = artifact_task(json.loads((evidence / "tasks.json").read_text()))
        task_uid = task["metadata"]["uid"]
        apply([make_check_job("check", task_uid, project_uid)], "check")
        kube("wait", "--for=condition=Complete", "job/check", "--timeout=75s", timeout=80)
        receipt = json.loads(kube("logs", "job/check"))
        (evidence / "artifact-receipt.json").write_text(json.dumps(receipt, indent=2))
        if args.workload:
            # The receipt proves the artifact was committed in a clean
            # worktree; whether it is CORRECT is judged below against the
            # fixture's oracle, independently of the gate the run passed.
            record("independent-artifact-receipt", receipt["cleanWorktree"],
                   bytes=receipt["bytes"], truncated=receipt["truncated"])
        else:
            record("independent-committed-result-check", receipt["upstreamResultMatched"] and receipt["cleanWorktree"],
                   **{k: receipt[k] for k in ("structuralResultCount", "bytes") if k in receipt})
        if missing_boundary:
            qualify_missing_restart(kube, evidence, record, missing_boundary)
        if panel_boundary:
            qualify_panel_restart(kube, evidence, record, panel_boundary)
        if round_boundary and args.round_recovery == "tournament":
            qualify_tournament_restart(kube, evidence, record, round_boundary)
        if round_boundary and args.round_recovery == "filter":
            qualify_filter_restart(kube, evidence, record, round_boundary)
        if regen_state:
            qualify_regen_restart(kube, evidence, record, regen_state)
        if args.receipt_recovery or args.settlement_recovery:
            qualify_receipt_recovery(kube, evidence, record, wait_for, wait_for_ttl=args.receipt_recovery)
        remaining = "combined negative/recovery matrix, public third-party, memory, M3/live evidence"
        if args.negative_matrix:
            run_negative_battery(kube, apply, command, evidence, record, obj, deployment,
                                 runtime_ref, project_uid, kubeconfig, sources)
            qualify_negative_restart(kube, evidence, record, wait_for)
            remaining = "trust replacement/registrar fencing, public third-party, memory, M2/M3 live evidence"
        if args.trust_recovery:
            # Deletion needs the running manager's cleanup finalizers and is
            # not part of the trust proof: clear the superseded Project and
            # runner-owned Jobs under the old trust before fencing.
            kube("delete", "project", "combined", timeout=90)
            kube("delete", "job", "seed", "check", "--ignore-not-found=true")
            wait_for("superseded project cascade removed", lambda: superseded_project_removed(kube), 240)
            trust_state = begin_rotation(kube, evidence, record, wait_for)
            replace_registrar(kube, record, trust_state)
            (evidence / "signing-old.pem").write_text(private)
            private2, public2, jwks2 = signing_material()
            rotation_authority = Authority()
            # Recreate round-one bootstrap ordering under the fence: the new
            # Project, its seeded repository and its declared branch all exist
            # before any manager can observe them, exactly as round one did
            # (whose Project even predated the webhook installation).
            kube("delete", "validatingwebhookconfiguration", "validating-webhook-configuration", namespace=None)
            apply([make_project("combined-2")], "project-2")
            project2_uid = json.loads(kube("get", "project", "combined-2", "-o", "json"))["metadata"]["uid"]
            apply([manager_config_secret(private2, build_catalog(project2_uid)),
                   policy_tls_secret(rotation_authority, public2),
                   gateway_tls_secret(rotation_authority, jwks2, authority.pem + rotation_authority.pem)], "rotated-trust")
            apply([obj("Job", "seed-2", spec={"backoffLimit": 0, "template": {"spec": make_seed_pod(project2_uid)}})], "seed-2")
            kube("wait", "--for=condition=Complete", "job/seed-2", "--timeout=120s", timeout=130)
            kube("patch", "project", "combined-2", "--subresource=status", "--type=merge", "-p", json.dumps({"status": {"git": {"branchName": "main"}}}))
            apply(hooks, "webhooks-2")
            apply([gateway_config_secret(s, project2_uid) for s in ("a", "b")], "gateway-config-2")
            for name in ("policy-a", "policy-b", "gateway-a", "gateway-b"):
                kube("scale", "deployment/" + name, "--replicas=1", namespace=LEDGER)
            for name in ("gateway-a", "gateway-b", "policy-a", "policy-b"):
                kube("rollout", "status", "deployment/" + name, "--timeout=120s", namespace=LEDGER, timeout=130)
            kube("scale", "deployment/manager", "--replicas=1")
            kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
            record("trust-rotated-and-services-restarted", True)
            qualify_stale_registrar(kube, evidence, record, kubeconfig, trust_state)
            registrar_unused = evidence / "registrar-unused.kubeconfig"
            registrar_unused.write_text(kubeconfig.read_text())
            command(["go", "run", "./hack/probe-mcp-combined/register", str(evidence), str(registrar_unused),
                     str(evidence / "signing-old.pem"), project2_uid, "issue-only"], timeout=180)
            stale_tokens = json.loads((evidence / "negative-grants.json").read_text())
            trust_caller = deployment("negative", runtime_ref, command_line=["python", "-c", "import signal; signal.pause()"],
                                      secrets={"gateway-ca": "/trust", "negative-caller": "/negative"})
            trust_caller["spec"]["template"]["metadata"]["labels"]["tideproject.k8s/role"] = "executor"
            apply([obj("Secret", "negative-caller", stringData={"trust.json": json.dumps({"oldToken": stale_tokens["tokens"]["unregistered"]}),
                                                                "negative-grants.json": (evidence / "negative-grants.json").read_text(),
                                                                "negative_client.py": sources["negative_client.py"]}), trust_caller], "trust-caller")
            kube("rollout", "status", "deployment/negative", "--timeout=90s", timeout=100)
            result = json.loads(kube("exec", "deployment/negative", "--", "python", "/negative/negative_client.py", "trust", timeout=90))
            record("stale-signing-authority-denied-at-both-gateways", result["passed"], statuses=result["statuses"])
            observed2 = {}
            def task2_done():
                for job_item in json.loads(kube("get", "jobs", "-o", "json"))["items"]:
                    observed2[job_item["metadata"]["uid"]] = job_item
                (evidence / "observed-jobs-2.json").write_text(json.dumps(list(observed2.values()), indent=2))
                for job_item in observed2.values():
                    if any(c.get("type") == "Failed" and c.get("status") == "True" for c in job_item.get("status", {}).get("conditions", [])):
                        raise AssertionError("dispatched Job failed: " + job_item["metadata"]["name"])
                tasks = json.loads(kube("get", "tasks", "-o", "json"))["items"]
                (evidence / "tasks-2.json").write_text(json.dumps(tasks, indent=2))
                return tasks_complete(tasks)
            wait_for("post-rotation Task completion", task2_done, 600)
            record("post-rotation-dispatch-succeeded", True)
            task2 = artifact_task(json.loads((evidence / "tasks-2.json").read_text()))
            apply([make_check_job("check-2", task2["metadata"]["uid"], project2_uid)], "check-2")
            kube("wait", "--for=condition=Complete", "job/check-2", "--timeout=75s", timeout=80)
            receipt2 = json.loads(kube("logs", "job/check-2"))
            (evidence / "artifact-receipt-2.json").write_text(json.dumps(receipt2, indent=2))
            record("post-rotation-independent-committed-result", receipt2["upstreamResultMatched"] and receipt2["cleanWorktree"])
            qualify_settled_history(kube, record, trust_state)
            captures = {}
            for mode in ("alpha", "beta"):
                raw = kube("exec", "deployment/" + mode, "--", "cat", "/evidence/requests.jsonl", namespace=UPSTREAM)
                (evidence / (mode + "-requests-rotation.jsonl")).write_text(raw)
                captures[mode] = [json.loads(line) for line in raw.splitlines()]
            record("one-authorized-forward-per-rotation-round", round2_captures(captures["alpha"], captures["beta"]))
            remaining = "public third-party, memory, M2/M3 live evidence"
        if args.third_party:
            remaining = "memory M2, M3/live evidence, representative load"
        if args.etcd_recovery:
            caller = deployment("negative", runtime_ref, command_line=["python", "-c", "import signal; signal.pause()"],
                                secrets={"gateway-ca": "/trust", "negative-caller": "/negative"})
            caller["spec"]["template"]["metadata"]["labels"]["tideproject.k8s/role"] = "executor"
            apply([obj("Secret", "negative-caller", stringData={"negative_client.py": sources["negative_client.py"]}), caller], "drill-caller")
            kube("rollout", "status", "deployment/negative", "--timeout=90s", timeout=100)
            (evidence / "signing.pem").write_text(private)
            drill_state = {}

            def register_into(directory, key_path, mode=None):
                directory.mkdir(exist_ok=True)
                registrar_path = directory / "registrar.kubeconfig"
                if mode == "issue-only":
                    registrar_path.write_text(kubeconfig.read_text())
                else:
                    token = kube("create", "token", "manager", "--duration=10m").strip()
                    registrar = yaml.safe_load(kubeconfig.read_text())
                    registrar["users"] = [{"name": "registrar", "user": {"token": token}}]
                    for context in registrar["contexts"]:
                        context["context"]["user"] = "registrar"
                    registrar_path.write_text(yaml.safe_dump(registrar))
                command(["go", "run", "./hack/probe-mcp-combined/register", str(directory), str(registrar_path),
                         str(key_path), project_uid] + ([mode] if mode else []), timeout=180)
                return json.loads((directory / "negative-grants.json").read_text())

            def caller_action(action, token):
                last = None
                for _ in range(6):
                    try:
                        return json.loads(kube("exec", "deployment/negative", "--", "python",
                                               "/negative/negative_client.py", action, token, timeout=60))
                    except (RuntimeError, ValueError) as error:
                        last = error
                        time.sleep(10)
                raise last

            def register_drill_grant():
                data = register_into(evidence / "drill", evidence / "signing.pem")
                drill_state["token"] = data["tokens"]["exhaust"]
                return data["names"]["exhaust"]

            def spend_drill_grant(expect_ok):
                result = caller_action("spend-token", drill_state["token"])
                if expect_ok and not result["passed"]:
                    raise AssertionError("authorized drill spend failed: %r" % result)
                return bool(result["passed"])

            def rotate_trust():
                # The restore resurrects pre-fence replicas and ghost Pod
                # objects — the documented reason an in-snapshot fence is
                # insufficient. The external coordinator (this runner)
                # re-fences on the RESTORED state before trust replacement.
                fenced = [("manager", None)] + [(n, LEDGER) for n in ("gateway-a", "gateway-b", "policy-a", "policy-b")]
                for name, ns in fenced:
                    kube("scale", "deployment/" + name, "--replicas=0", **({"namespace": ns} if ns else {}))
                    # Restored ghost Pod objects reference containers that died
                    # at the original fence; force-remove the stale API objects.
                    kube("delete", "pod", "-l", "app=" + name, "--force", "--grace-period=0",
                         "--ignore-not-found=true", **({"namespace": ns} if ns else {}))
                def gone():
                    pods = json.loads(kube("get", "pods", "-o", "json"))["items"]
                    pods += json.loads(kube("get", "pods", "-o", "json", namespace=LEDGER))["items"]
                    return not [p for p in pods if (p["metadata"].get("labels") or {}).get("app") in
                                {"manager", "gateway-a", "gateway-b", "policy-a", "policy-b"}]
                wait_for("resurrected consumers re-fenced after restore", gone, 180)
                old_uid = json.loads(kube("get", "serviceaccount", "manager", "-o", "json"))["metadata"]["uid"]
                kube("delete", "serviceaccount", "manager")
                kube("create", "serviceaccount", "manager")
                private2, public2, jwks2 = signing_material()
                (evidence / "signing-new.pem").write_text(private2)
                apply([manager_config_secret(private2, catalog), policy_tls_secret(authority, public2),
                       gateway_tls_secret(authority, jwks2, authority.pem)], "drill-rotated")
                for name, ns in reversed(fenced):
                    kube("scale", "deployment/" + name, "--replicas=1", **({"namespace": ns} if ns else {}))
                for name, ns in reversed(fenced):
                    kube("rollout", "status", "deployment/" + name, "--timeout=120s",
                         **({"namespace": ns} if ns else {}), timeout=130)
                if json.loads(kube("get", "serviceaccount", "manager", "-o", "json"))["metadata"]["uid"] == old_uid:
                    raise AssertionError("registrar identity not replaced")

            def stale_denied():
                # A freshly minted old-key credential with valid claims proves
                # the denial is the replaced signing authority, not expiry.
                data = register_into(evidence / "stale", evidence / "signing.pem", mode="issue-only")
                result = caller_action("deny-token", data["tokens"]["unregistered"])
                if not result["passed"]:
                    raise AssertionError("stale signing authority accepted: %r" % result)

            def fresh_positive():
                data = register_into(evidence / "fresh", evidence / "signing-new.pem", mode="recovered")
                result = caller_action("spend-token", data["tokens"]["exhaust"])
                if not result["passed"]:
                    raise AssertionError("fresh-trust positive control failed: %r" % result)
                return data["names"]["exhaust"]

            qualify_etcd_recovery(kube, command, cluster + "-control-plane", evidence, record, wait_for,
                                  {"registerDrillGrant": register_drill_grant, "spendDrillGrant": spend_drill_grant,
                                   "rotateTrust": rotate_trust, "staleDenied": stale_denied,
                                   "freshPositive": fresh_positive})
            remaining = "M3 workload/live evidence (paid-call authorization required), representative load, external-fence operations"
        if args.memory:
            caller = deployment("negative", runtime_ref, command_line=["python", "-c", "import signal; signal.pause()"],
                                secrets={"gateway-ca": "/trust", "negative-caller": "/negative"})
            caller["spec"]["template"]["metadata"]["labels"]["tideproject.k8s/role"] = "executor"
            apply([obj("Secret", "negative-caller", stringData={"memory_probe.py": sources["memory_probe.py"]}), caller], "memory-caller")
            kube("rollout", "status", "deployment/negative", "--timeout=90s", timeout=100)
            (evidence / "signing.pem").write_text(private)
            memory_scope = {"namespace": NS, "projectUID": project_uid,
                            "repoID": memory_repo_id("https://git.example.invalid/fixture.git")}
            if args.workload:
                # M2's recall expectations describe a CLEAN lap: exactly one
                # accepted handoff and one proposed observation, both produced
                # by the run itself. A workload lap is deliberately pre-seeded
                # with labelled fixture records, so that invariant does not
                # describe it and re-asserting it here would be a category
                # error. M2 is qualified by its own `--memory` lap.
                record("m2-recall-expectations-skipped-on-preseeded-workload", True,
                       fixture=workload_fixture["id"])
            else:
                qualify_memory(kube, command, apply, obj, evidence, record, wait_for, memory_scope,
                               evidence / "memory-signing.pem", evidence / "signing.pem", runtime_ref, task)
            manager_pods = json.loads(kube("get", "pods", "-l", "app=manager", "-o", "json"))["items"]
            old_manager = manager_pods[0]["metadata"]["uid"]
            kube("scale", "deployment/manager", "--replicas=0")
            wait_for("old manager stopped", lambda: not json.loads(kube("get", "pods", "-l", "app=manager", "-o", "json"))["items"], 90)
            kube("scale", "deployment/manager", "--replicas=1")
            kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
            time.sleep(20)
            latest_task = json.loads(kube("get", "task", task["metadata"]["name"], "-o", "json"))
            ingest_jobs = [j for j in json.loads(kube("get", "jobs", "-o", "json"))["items"]
                           if (j["metadata"].get("labels") or {}).get("tideproject.k8s/role") == "memory-ingest"]
            marker = latest_task.get("status", {}).get("memoryHandoffSpawnedUID")
            attempt_key = "%s-%d" % (task["metadata"]["uid"], task.get("status", {}).get("attempt", 0))
            new_manager = json.loads(kube("get", "pods", "-l", "app=manager", "-o", "json"))["items"][0]["metadata"]["uid"]
            record("memory-manager-restart-does-not-duplicate-ingest",
                   marker == attempt_key and len(ingest_jobs) <= 1 and new_manager != old_manager,
                   marker=marker, ingestJobs=len(ingest_jobs))
            remaining = "M3 workload/live inference evidence, representative load, deployment gates"
        # Metrics stay additive — they never fail a lap — but a lost record now
        # says so. For M3 the metrics ARE the deliverable, and the previous bare
        # `except: pass` made a lap that emitted nothing look like one that did.
        try:
            project_json = json.loads(kube("get", "project", "combined", "-o", "json", check=False) or "{}")
        except (RuntimeError, ValueError, subprocess.TimeoutExpired):
            project_json = {}
        fixture_results = None
        if args.workload:
            try:
                rows = [json.loads(line) for line
                        in (evidence / "inference-requests.jsonl").read_text().splitlines() if line.strip()]
                artifact = json.loads((evidence / "artifact-receipt.json").read_text())
                succeeded = tasks_complete(json.loads((evidence / "tasks.json").read_text()))
                # The memory-off baseline seeded nothing, so it has no
                # retrieval ground truth — only its correctness is comparable.
                scoring_fixture = workload_fixture if args.memory else baseline_fixture(workload_fixture)
                scored = evaluate_workload(scoring_fixture, workload_mapping or {}, rows,
                                           artifact.get("content", ""), succeeded)
                fixture_results = [scored]
                (evidence / "workload-fixture-score.json").write_text(json.dumps(scored, indent=2))
                # The fixture's verdict is EVIDENCE, not a lap assertion: a
                # memory-misleads fixture is expected to fail its oracle, and
                # failing the lap on it would make the harness unable to record
                # the very failure it exists to measure.
                record("workload-fixture-scored", True, fixture=scored["id"],
                       outputCorrect=scored["outputCorrect"], recallHits=scored["recallHits"],
                       recallSearches=scored["recallSearches"], staleIncident=scored["staleIncident"])
            except (OSError, ValueError, AssertionError, KeyError) as exc:
                record("workload-fixture-scored", False, error="%s: %s" % (type(exc).__name__, exc))
        emit_workload(evidence, records, project_json,
                      time.monotonic() - run_started, bool(args.memory),
                      fixture_results=fixture_results)
        record("production-enablement-remains-blocked", True, remaining=remaining)
    finally:
        if owned:
            # Capture before cleanup even if a foreground assertion failed.
            for ns, mode in [(NS, "inference"), (UPSTREAM, "alpha"), (UPSTREAM, "beta")]:
                try:
                    (evidence / (mode + "-requests.jsonl")).write_text(kube("exec", "deployment/" + mode, "--", "cat", "/evidence/requests.jsonl", namespace=ns, timeout=15))
                except (RuntimeError, subprocess.TimeoutExpired):
                    pass
            for ns in (NS, LEDGER, UPSTREAM):
                try:
                    (evidence / (ns + "-objects.json")).write_text(kube("get", "projects,milestones,phases,plans,tasks,jobs,mcpgrants", "-o", "json", namespace=ns, timeout=15, check=False))
                    (evidence / (ns + "-pods.json")).write_text(kube("get", "pods", "-o", "json", namespace=ns, timeout=15, check=False))
                    (evidence / (ns + "-events.json")).write_text(kube("get", "events", "-o", "json", namespace=ns, timeout=15, check=False))
                    pods = json.loads((evidence / (ns + "-pods.json")).read_text()).get("items", [])
                    for pod in pods:
                        for c in pod["spec"].get("initContainers", []) + pod["spec"]["containers"]:
                            (evidence / (pod["metadata"]["name"] + "-" + c["name"] + ".log")).write_text(kube("logs", pod["metadata"]["name"], "-c", c["name"], namespace=ns, timeout=10, check=False))
                except (RuntimeError, ValueError, subprocess.TimeoutExpired):
                    pass
            command(["kind", "delete", "cluster", "--name", cluster], timeout=120)
            print("Owned cluster removed", flush=True)


if __name__ == "__main__":
    main()
