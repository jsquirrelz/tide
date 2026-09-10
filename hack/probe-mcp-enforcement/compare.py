#!/usr/bin/env python3
"""Compare two finite-counter primitives at a declared local workload ceiling.

Owns a fresh Kind cluster and PostgreSQL container, never a current context.
Scaffolds the experimental CRD using Kubebuilder in the private evidence folder.
No production API, database migration, HA or complete policy service is created.
"""
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
import base64
import json
import math
import os
from pathlib import Path
import re
import secrets
import signal
import ssl
import subprocess
import tempfile
import threading
import time
import uuid

import httpx
import psycopg
import yaml

ROOT = Path(__file__).resolve().parent
REPO = ROOT.parent.parent
NODE = "kindest/node:v1.33.7@sha256:d26ef333bdb2cbe9862a0f7c3803ecc7b4303d8cea8e814b481b09949d353040"
POSTGRES = "postgres:18.6-alpine@sha256:d3e1620b530c944afa6e887d22eb899824da68e19c52024bf98f5220c88a65b2"
SPEC = '''
    // +kubebuilder:validation:MaxLength=64
    Digest string `json:"digest"`
    // +kubebuilder:validation:Minimum=1
    // +kubebuilder:validation:Maximum=64
    Limit int64 `json:"limit"`
    Expires int64 `json:"expires"`
'''
STATUS = '''
    // +kubebuilder:default=0
    // +kubebuilder:validation:Minimum=0
    // +kubebuilder:validation:Maximum=64
    // +kubebuilder:validation:XValidation:rule="self >= oldSelf",message="spent cannot decrease"
    Spent int64 `json:"spent"`
    // +kubebuilder:default=false
    // +kubebuilder:validation:XValidation:rule="!oldSelf || self",message="revocation is permanent"
    Revoked bool `json:"revoked"`
'''


def command(args, **kwargs):
    return subprocess.run(args, check=True, capture_output=True, text=True, timeout=180, **kwargs).stdout.strip()


def stats(values):
    ordered = sorted(values)
    return {"samples": len(values), "p50Ms": round(ordered[len(ordered)//2], 2),
            "p95Ms": round(ordered[math.ceil(len(ordered)*.95)-1], 2), "maxMs": round(max(values), 2)}


@contextmanager
def control_probe(target):
    """Propagate background probe failures instead of reporting partial samples."""
    stop, samples = threading.Event(), []
    with ThreadPoolExecutor(max_workers=1) as pool:
        future = pool.submit(target, stop, samples)
        try:
            yield samples
        finally:
            stop.set()
            future.result()


def main():
    os.umask(0o077)
    evidence = Path(tempfile.mkdtemp(prefix="tide-mcp-compare-"))
    prefix = "tide-mcp-compare-" + uuid.uuid4().hex[:8]
    kubeconfig = evidence / "kubeconfig"
    created_cluster = created_pg = False
    report = []
    clients, connections = [], []
    pool_local = threading.local()

    def record(check, passed=True, **details):
        row = {"check": check, "passed": passed, **details}
        report.append(row)
        (evidence / "receipts.json").write_text(json.dumps(report, indent=2))
        print(json.dumps(row), flush=True)
        assert passed, check

    def kubectl(*args):
        return command(["kubectl", "--kubeconfig", str(kubeconfig), *args])

    def docker(*args):
        return command(["docker", *args])

    def interrupted(*_):
        raise KeyboardInterrupt
    signal.signal(signal.SIGTERM, interrupted)
    try:
        scaffold = evidence / "api"
        scaffold.mkdir()
        builder = os.environ.get("TIDE_KUBEBUILDER", "kubebuilder")
        command([builder, "init", "--domain", "example.invalid", "--repo", "example.invalid/ledger", "--fetch-deps=false"], cwd=scaffold)
        command([builder, "create", "api", "--group", "probe", "--version", "v1alpha1", "--kind", "Grant", "--resource=true", "--controller=false"], cwd=scaffold)
        path = scaffold / "api/v1alpha1/grant_types.go"
        source = path.read_text()
        source = re.sub(r'type GrantSpec struct \{.*?\n}', 'type GrantSpec struct {' + SPEC + '\n}', source, flags=re.S)
        source = source.replace('type GrantSpec struct', '// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="grant is immutable"\ntype GrantSpec struct')
        source = re.sub(r'type GrantStatus struct \{.*?\n}', 'type GrantStatus struct {' + STATUS + '\n}', source, flags=re.S)
        source = source.replace('type Grant struct', '// +kubebuilder:validation:XValidation:rule="!has(oldSelf.status) || has(self.status)",message="status cannot be removed"\n// +kubebuilder:validation:XValidation:rule="!has(self.status) || self.status.spent <= self.spec.limit",message="budget exceeded"\ntype Grant struct')
        path.write_text(source)
        # Reuse this repository's generator version; do not hand-edit generated YAML.
        command(["make", "manifests", "generate", "CONTROLLER_GEN=" + str(REPO / "bin/controller-gen-v0.20.1")], cwd=scaffold)
        (evidence / "scaffold-version.txt").write_text(command([builder, "version"]))
        assert prefix not in command(["kind", "get", "clusters"]).splitlines(), "refusing existing cluster"
        created_cluster = True  # Name is random; cleanup also covers partially created cluster.
        command(["kind", "create", "cluster", "--name", prefix, "--image", NODE, "--kubeconfig", str(kubeconfig), "--wait", "60s"])
        kubectl("apply", "-f", str(scaffold / "config/crd/bases/probe.example.invalid_grants.yaml"))
        kubectl("wait", "--for=condition=Established", "crd/grants.probe.example.invalid", "--timeout=30s")
        config = json.loads(kubectl("config", "view", "--raw", "-o", "json"))
        cluster, user = config["clusters"][0]["cluster"], config["users"][0]["user"]
        for key, data in [("ca", cluster["certificate-authority-data"]), ("cert", user["client-certificate-data"]), ("key", user["client-key-data"])]:
            (evidence / (key + ".pem")).write_bytes(base64.b64decode(data))
        tls = ssl.create_default_context(cafile=str(evidence / "ca.pem"))
        tls.load_cert_chain(str(evidence / "cert.pem"), str(evidence / "key.pem"))
        def api():
            if not hasattr(pool_local, "api"):
                pool_local.api = httpx.Client(base_url=cluster["server"], verify=tls, trust_env=False, timeout=3,
                                             limits=httpx.Limits(max_connections=2, max_keepalive_connections=2))
                clients.append(pool_local.api)
            return pool_local.api
        base = "/apis/probe.example.invalid/v1alpha1/namespaces/default/grants"
        def create(name, limit=20, expired=False):
            value = {"apiVersion": "probe.example.invalid/v1alpha1", "kind": "Grant", "metadata": {"name": name},
                     "spec": {"digest": "approved", "limit": limit, "expires": int(time.time()) + (-1 if expired else 300)}}
            response = api().post(base, json=value)
            response.raise_for_status()
            return response.json()
        def charge_k8s(name, digest="approved"):
            conflicts = 0
            for _ in range(16):
                response = api().get(base + "/" + name)
                if response.status_code == 404:
                    return False, conflicts
                response.raise_for_status()
                grant = response.json()
                spec, status = grant["spec"], grant.get("status", {"spent": 0, "revoked": False})
                if spec["digest"] != digest or spec["expires"] <= time.time() or status["revoked"] or status["spent"] >= spec["limit"]:
                    return False, conflicts
                grant["status"] = {**status, "spent": status["spent"] + 1}
                response = api().put(base + "/" + name + "/status", json=grant)
                if response.status_code == 409:
                    conflicts += 1
                    continue
                response.raise_for_status()
                return spec["expires"] > time.time(), conflicts
            return False, conflicts  # Contention exhaustion denies; never manufactures a pass.
        password = secrets.token_hex(24)
        created_pg = True
        docker("run", "-d", "--name", prefix, "--label", "tide.probe=" + prefix, "--memory", "384m", "--cpus", "1",
               "--security-opt", "no-new-privileges", "-p", "127.0.0.1::5432", "-e", "POSTGRES_PASSWORD=" + password,
               POSTGRES)
        pgport = int(docker("port", prefix, "5432/tcp").rsplit(":", 1)[1])
        def connect():
            return psycopg.connect(host="127.0.0.1", port=pgport, user="postgres", password=password, autocommit=True, connect_timeout=3)
        deadline = time.monotonic() + 40
        while True:
            try:
                admin = connect()
                connections.append(admin)
                break
            except psycopg.OperationalError:
                if time.monotonic() >= deadline:
                    raise
                time.sleep(.2)
        admin.execute((ROOT / "ledger.sql").read_text())
        def pg():
            if not hasattr(pool_local, "pg"):
                pool_local.pg = connect()
                pool_local.pg.execute("SET ROLE policy")
                pool_local.pg.execute("SET statement_timeout='3s'")
                connections.append(pool_local.pg)
            return pool_local.pg
        def create_pg(name, limit=20):
            admin.execute("INSERT INTO dispatch_grant VALUES ('fixture-issuer', %s, 'approved', %s, clock_timestamp()+interval '5 minutes', false)", (name, limit))
        def charge_pg(name):
            return bool(pg().execute("SELECT charge(%s, 'approved')", (name,)).fetchone()[0]), 0
        create("contended", 2)
        create_pg("contended", 2)
        for kind, charge in [("kubernetes", charge_k8s), ("postgresql", charge_pg)]:
            barrier = threading.Barrier(32)
            def burst(_):
                barrier.wait(timeout=10)
                start = time.monotonic()
                admitted, conflicts = charge("contended")
                return admitted, conflicts, (time.monotonic()-start)*1000
            with ThreadPoolExecutor(max_workers=32) as pool:
                results = list(pool.map(burst, range(32)))
            record(kind + "-contention-safety", sum(r[0] for r in results) == 2,
                   admitted=sum(r[0] for r in results), conflicts=sum(r[1] for r in results), latency=stats([r[2] for r in results]))
        record("kubernetes-missing-denied", not charge_k8s("missing")[0])
        create("expired", expired=True)
        record("kubernetes-expired-denied", not charge_k8s("expired")[0])
        record("kubernetes-wrong-digest-denied", not charge_k8s("contended", "wrong")[0])
        obj = api().get(base + "/contended").json()
        obj["status"]["spent"] = 0
        record("kubernetes-refill-denied-by-CEL", api().put(base + "/contended/status", json=obj).status_code == 422)
        obj = api().get(base + "/contended").json()
        obj["spec"]["limit"] = 64
        record("kubernetes-registration-change-denied", api().put(base + "/contended", json=obj).status_code == 422)
        obj = api().get(base + "/contended").json()
        del obj["status"]
        record("kubernetes-status-removal-denied", api().put(base + "/contended/status", json=obj).status_code == 422)
        create("revocation", 2)
        obj = api().get(base + "/revocation").json()
        obj["status"] = {"spent": 0, "revoked": True}
        api().put(base + "/revocation/status", json=obj).raise_for_status()
        record("kubernetes-revoked-denied", not charge_k8s("revocation")[0])
        obj = api().get(base + "/revocation").json()
        obj["status"]["revoked"] = False
        record("kubernetes-unrevoke-denied", api().put(base + "/revocation/status", json=obj).status_code == 422)
        rbac = "/apis/rbac.authorization.k8s.io/v1/namespaces/default/"
        for actor, rules in [
            ("policy", [{"apiGroups": ["probe.example.invalid"], "resources": ["grants"], "verbs": ["get"]},
                        {"apiGroups": ["probe.example.invalid"], "resources": ["grants/status"], "verbs": ["get", "update"]}]),
            ("registrar", [{"apiGroups": ["probe.example.invalid"], "resources": ["grants"], "verbs": ["get", "create"]}]),
        ]:
            api().post(rbac + "roles", json={"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "Role",
                       "metadata": {"name": actor}, "rules": rules}).raise_for_status()
            api().post(rbac + "rolebindings", json={"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "RoleBinding",
                       "metadata": {"name": actor}, "roleRef": {"apiGroup": "rbac.authorization.k8s.io", "kind": "Role", "name": actor},
                       "subjects": [{"apiGroup": "rbac.authorization.k8s.io", "kind": "User", "name": "fixture-" + actor}]}).raise_for_status()
        obj = api().get(base + "/contended").json()
        policy_headers = {"Impersonate-User": "fixture-policy"}
        record("kubernetes-policy-cannot-register", api().post(base, json=obj, headers=policy_headers).status_code == 403)
        record("kubernetes-policy-cannot-delete", api().delete(base + "/contended", headers=policy_headers).status_code == 403)
        record("kubernetes-registrar-cannot-change-status", api().put(base + "/contended/status", json=obj,
               headers={"Impersonate-User": "fixture-registrar"}).status_code == 403)
        # A legal debit as the actual restricted policy principal proves RBAC's positive path too.
        create("policy-debit", 2)
        obj = api().get(base + "/policy-debit", headers=policy_headers).json()
        obj["status"] = {"spent": 1, "revoked": False}
        record("kubernetes-policy-can-debit", api().put(base + "/policy-debit/status", json=obj, headers=policy_headers).status_code == 200)
        # Cheap orchestration-like API updates, with and without ledger traffic.
        cm = "/api/v1/namespaces/default/configmaps/orchestration-probe"
        api().post("/api/v1/namespaces/default/configmaps", json={"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "orchestration-probe"}, "data": {"tick": "0"}}).raise_for_status()
        def control_load(stop, samples):
            client = api()
            while not stop.is_set():
                start = time.monotonic()
                obj = client.get(cm).json()
                obj["data"]["tick"] = str(int(obj["data"]["tick"]) + 1)
                client.put(cm, json=obj).raise_for_status()
                samples.append((time.monotonic()-start)*1000)
                stop.wait(.1)
        with control_probe(control_load) as baseline:
            time.sleep(5)
        record("control-baseline", latency=stats(baseline))
        for kind, charge, register in [("kubernetes", charge_k8s, create), ("postgresql", charge_pg, create_pg)]:
            names = [kind + "-" + str(i) for i in range(32)]
            for name in names:
                register(name)
            started = time.monotonic()
            def sustained(i):
                time.sleep(max(0, started + i*.1 - time.monotonic()))
                begin = time.monotonic()
                admitted, conflicts = charge(names[i % 32])
                return admitted, conflicts, (time.monotonic()-begin)*1000
            with control_probe(control_load) as control:
                with ThreadPoolExecutor(max_workers=16) as pool:
                    values = list(pool.map(sustained, range(320)))
            latency = stats([r[2] for r in values])
            record(kind + "-sustained", all(r[0] for r in values) and latency["p95Ms"] < 250,
                   calls=320, rate=10, activeDispatches=32, latency=latency,
                   conflicts=sum(r[1] for r in values), controlLatency=stats(control))
        record("comparison-complete", scope="single local sample; no HA/recovery or full TIDE controller proof")
    finally:
        for client in clients:
            client.close()
        for connection in connections:
            connection.close()
        if created_pg:
            subprocess.run(["docker", "rm", "-f", "-v", prefix], capture_output=True, timeout=60)
        if created_cluster:
            subprocess.run(["kind", "delete", "cluster", "--name", prefix], capture_output=True, timeout=90)
        print("Local evidence: " + str(evidence), flush=True)


if __name__ == "__main__":
    main()
