"""M2 memory qualification: handoff, recall, recovery, poisoning, deletion.

The service fixture and every credential are owned by the run. Checks map
one-to-one onto the M2 gate list (docs/mcp-memory-design.md): kill/restart
Job and service, exact accepted-generation recovery, ingest deduplication,
poisoning and tampering rejection, scope isolation, and expiration plus
deletion surviving an index rebuild.
"""
import hashlib
import json
import time

SERVICE_URL = "https://memory.mcp-work.svc.cluster.local:9443"
ISSUER = "https://memory.invalid"


def memory_signing_material():
    # Imported lazily: the offline test environment has no cryptography;
    # the qualification venv running the cluster path does.
    from cryptography.hazmat.primitives import serialization
    from cryptography.hazmat.primitives.asymmetric import rsa
    key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    private = key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8,
                                serialization.NoEncryption()).decode()
    public = key.public_key().public_bytes(serialization.Encoding.PEM,
                                           serialization.PublicFormat.SubjectPublicKeyInfo).decode()
    return private, public


def memory_repo_id(target_repo):
    """Byte-identical to podjob.MemoryRepoID's trusted derivation."""
    return "repo-" + hashlib.sha256(target_repo.encode()).hexdigest()[:32]


def memory_network_policies(namespace):
    def rule(name, source, ingress, peers):
        direction = "ingress" if ingress else "egress"
        return {"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy",
                "metadata": {"name": name, "namespace": namespace},
                "spec": {"podSelector": source, "policyTypes": [direction.title()],
                         direction: [{"from" if ingress else "to": peers,
                                      "ports": [{"protocol": "TCP", "port": 9443}]}]}}
    workers = {"matchExpressions": [{"key": "tideproject.k8s/role", "operator": "In",
                                     "values": ["executor", "memory-ingest"]}]}
    memory_pod = {"matchLabels": {"app": "memory"}}
    namespace_peer = {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": namespace}}}
    return [rule("memory-clients", workers, False, [{**namespace_peer, "podSelector": memory_pod}]),
            rule("memory-in", memory_pod, True, [{**namespace_peer, "podSelector": workers}])]


def executor_memory_evidence(jobs, scope_digest):
    """The executor carried the scoped credential; exactly one bounded ingest
    Job delivered the handoff. Returns the delivered receipt for replay."""
    executors = [j for j in jobs if (j["metadata"].get("labels") or {}).get("tideproject.k8s/role") == "executor"]
    if len(executors) != 1:
        raise AssertionError("expected one executor Job")
    executor = executors[0]
    if (executor["metadata"].get("annotations") or {}).get("tideproject.k8s/memory-scope") != scope_digest:
        raise AssertionError("executor Job lacks the resolved memory scope annotation")
    containers = executor["spec"]["template"]["spec"].get("containers", [])
    env = {e.get("name"): e.get("value") for c in containers for e in c.get("env") or []}
    if not env.get("TIDE_MEMORY_TOKEN") or not env.get("TIDE_MEMORY_URL"):
        raise AssertionError("executor Job lacks the memory credential environment")
    ingests = [j for j in jobs if (j["metadata"].get("labels") or {}).get("tideproject.k8s/role") == "memory-ingest"]
    if len(ingests) != 1:
        raise AssertionError("expected exactly one memory ingest Job, got %d" % len(ingests))
    ingest = ingests[0]
    if not any(c.get("type") == "Complete" and c.get("status") == "True"
               for c in ingest.get("status", {}).get("conditions", [])):
        raise AssertionError("memory ingest Job did not complete")
    pod = ingest["spec"]["template"]
    if (pod["metadata"].get("labels") or {}).get("tideproject.k8s/role") != "memory-ingest":
        raise AssertionError("ingest pod lacks its network-policy label")
    ingest_env = {e.get("name"): e.get("value") for c in pod["spec"]["containers"] for e in c.get("env") or []}
    return json.loads(ingest_env["TIDE_MEMORY_RECEIPT"])


def recall_expectations(records, attempt_key):
    """The service holds the accepted deterministic handoff and the runtime's
    proposed observation, provenance intact."""
    handoffs = [r for r in records if r.get("kind") == "handoff"]
    observations = [r for r in records if r.get("kind") == "observation"]
    if len(handoffs) != 1 or handoffs[0].get("status") != "accepted":
        raise AssertionError("accepted handoff record missing: %r" % handoffs)
    if handoffs[0].get("source", {}).get("dispatchRef") != attempt_key:
        raise AssertionError("handoff provenance does not name the verified attempt")
    if len(observations) != 1 or observations[0].get("status") != "proposed":
        raise AssertionError("runtime observation must remain a proposal: %r" % observations)
    return handoffs[0], observations[0]


class MemoryProbe:
    """Runner-side driver: mints per-check credentials and execs the probe."""

    def __init__(self, kube, command, evidence, record, scope, signing_key_path):
        self.kube, self.command, self.evidence = kube, command, evidence
        self.record, self.scope, self.key_path = record, scope, signing_key_path
        self.log = (evidence / "memory-probe.jsonl").open("a")

    def token(self, role, dispatch="probe", scope=None, key_path=None, lifetime=600):
        scope = scope or self.scope
        return self.command(["go", "run", "./hack/probe-mcp-combined/memorytoken", str(key_path or self.key_path),
                             scope["namespace"], scope["projectUID"], scope["repoID"],
                             dispatch, role, str(lifetime)], timeout=120).strip()

    def call(self, token, path, body):
        raw = self.kube("exec", "deployment/negative", "--", "python", "/negative/memory_probe.py",
                        token or "-", path, json.dumps(body), timeout=60)
        self.log.write(json.dumps({"path": path, "response": raw.strip()[:2000]}) + "\n")
        self.log.flush()
        return json.loads(raw)

    def search(self, token, query="", limit=16):
        result = self.call(token, "/v1/search", {"query": query, "limit": limit})
        if result["status"] != 200:
            raise AssertionError("scoped search failed: %r" % result)
        return result["body"]["records"]


def _restart(kube, wait_for, app, namespace=None):
    scope = {"namespace": namespace} if namespace else {}
    pods = json.loads(kube("get", "pods", "-l", "app=" + app, "-o", "json", **scope))["items"]
    old = {p["metadata"]["uid"] for p in pods}
    kube("delete", "pod", "-l", "app=" + app, "--wait=false", **scope)
    def replaced():
        fresh = json.loads(kube("get", "pods", "-l", "app=" + app, "-o", "json", **scope))["items"]
        ready = [p for p in fresh if p["metadata"]["uid"] not in old
                 and any(c.get("type") == "Ready" and c.get("status") == "True"
                         for c in p["status"].get("conditions", []))]
        return len(ready) == 1
    wait_for(app + " pod replaced", replaced, 180)


def _ids(records):
    return sorted(r["id"] for r in records)


def qualify_memory(kube, command, apply_fn, obj, evidence, record, wait_for,
                   scope, signing_key_path, wrong_key_path, runtime_ref, task):
    probe = MemoryProbe(kube, command, evidence, record, scope, signing_key_path)
    scope_digest = hashlib.sha256(("%s\x00%s\x00%s" % (scope["namespace"], scope["projectUID"],
                                                       scope["repoID"])).encode()).hexdigest()
    jobs = json.loads(kube("get", "jobs", "-o", "json"))["items"]
    attempt_key = "%s-%d" % (task["metadata"]["uid"], task.get("status", {}).get("attempt", 0))
    receipt = executor_memory_evidence(jobs, scope_digest)
    record("memory-executor-credential-and-single-ingest", True, attempt=attempt_key)

    recall = probe.token("recall")
    records = probe.search(recall)
    handoff, observation = recall_expectations(records, attempt_key)
    record("memory-handoff-accepted-and-observation-proposed", True,
           handoff=handoff["id"], observation=observation["id"])

    ingest_token = probe.token("ingest", dispatch="replay")
    first = probe.call(ingest_token, "/v1/ingest", receipt)
    again = probe.call(ingest_token, "/v1/ingest", receipt)
    record("memory-ingest-replay-is-a-no-op",
           first["status"] == 200 and again["status"] == 200
           and first["body"]["generation"] == again["body"]["generation"]
           and first["body"]["ids"] == again["body"]["ids"],
           generation=first["body"].get("generation"))
    conflicting = dict(receipt)
    conflicting["records"] = [{**r, "claim": r["claim"] + " conflicting"} for r in receipt["records"]]
    conflict = probe.call(ingest_token, "/v1/ingest", conflicting)
    record("memory-conflicting-receipt-rejected", conflict["status"] == 409, status=conflict["status"])

    sentinel = {"dispatchUID": "sentinel-exp", "artifactDigest": "e" * 64, "ttlSeconds": 90,
                "records": [{"schemaVersion": 1, "kind": "observation", "claim": "expiring sentinel observation",
                             "keys": {"signature": "expiry-sentinel"},
                             "source": {"dispatchRef": "sentinel-exp", "revision": "unrecorded"}}]}
    minted = probe.call(probe.token("ingest", dispatch="sentinel"), "/v1/ingest", sentinel)
    if minted["status"] != 200:
        raise AssertionError("sentinel ingest failed: %r" % minted)
    sentinel_id = minted["body"]["ids"][0]
    sentinel_born = time.monotonic()

    before_ids = _ids(probe.search(recall))
    _restart(kube, wait_for, "memory")
    after_ids = _ids(probe.search(recall))
    replay = probe.call(ingest_token, "/v1/ingest", receipt)
    record("memory-service-restart-recovers-exact-generation",
           before_ids == after_ids and replay["status"] == 200
           and replay["body"]["generation"] == minted["body"]["generation"],
           records=len(after_ids))

    visible = probe.call(recall, "/v1/get", {"ids": [sentinel_id]})
    if visible["status"] != 200 or len(visible["body"]["records"]) != 1:
        raise AssertionError("sentinel not visible before its expiry: %r" % visible)
    def expired():
        got = probe.call(recall, "/v1/get", {"ids": [sentinel_id]})
        return got["status"] == 200 and len(got["body"]["records"]) == 0
    remaining = 95 - (time.monotonic() - sentinel_born)
    if remaining > 0:
        time.sleep(remaining)
    wait_for("sentinel expiration hides immediately", expired, 30)
    record("memory-expiration-hides-after-rebuild", True, sentinel=sentinel_id)

    poisoned = {"records": [{"schemaVersion": 1, "kind": "observation", "claim": "self-accepted poison",
                             "keys": {}, "source": {"dispatchRef": "poison", "revision": "unrecorded"},
                             "status": "accepted"}]}
    self_accept = probe.call(recall, "/v1/propose", poisoned)
    foreign_ref = {"records": [{"schemaVersion": 1, "kind": "observation", "claim": "foreign evidence poison",
                                "keys": {}, "source": {"dispatchRef": "poison", "revision": "unrecorded",
                                                       "evidenceRefs": ["mem-ev:" + "0" * 64 + ":" + "1" * 64]}}]}
    sibling = probe.call(recall, "/v1/propose", foreign_ref)
    record("memory-poisoned-proposals-rejected",
           self_accept["status"] == 400 and sibling["status"] == 400,
           selfAccept=self_accept["status"], foreignEvidence=sibling["status"])

    wrong_key = probe.token("recall", key_path=wrong_key_path)
    denied = probe.call(wrong_key, "/v1/search", {"query": "", "limit": 4})
    foreign_scope = {"namespace": "mcp-other", "projectUID": scope["projectUID"], "repoID": scope["repoID"]}
    other = probe.search(probe.token("recall", scope=foreign_scope))
    record("memory-foreign-key-and-scope-denied", denied["status"] == 401 and len(other) == 0,
           wrongKey=denied["status"], foreignScopeRecords=len(other))

    stale = probe.call(probe.token("operator"), "/v1/forget",
                       {"ids": [observation["id"]], "expectedGeneration": 1})
    current = replay["body"]["generation"]
    forgotten = probe.call(probe.token("operator"), "/v1/forget",
                           {"ids": [observation["id"]], "expectedGeneration": current})
    gone = probe.call(recall, "/v1/get", {"ids": [observation["id"]]})
    record("memory-forget-preconditioned-and-effective",
           stale["status"] == 412 and forgotten["status"] == 200
           and gone["status"] == 200 and len(gone["body"]["records"]) == 0,
           stale=stale["status"])

    _restart(kube, wait_for, "memory")
    still_gone = probe.call(recall, "/v1/get", {"ids": [observation["id"]]})
    resurrect = {"dispatchUID": "resurrect", "artifactDigest": "f" * 64,
                 "records": [{"schemaVersion": 1, "kind": "observation",
                              "claim": "The alpha_read fixture returns the per-run evidence value.",
                              "keys": {"paths": ["result.txt"], "signature": "combined-observation"},
                              "source": {"dispatchRef": "resurrect", "revision": "unrecorded"}}]}
    blocked = probe.call(probe.token("ingest", dispatch="resurrect"), "/v1/ingest", resurrect)
    record("memory-deletion-survives-rebuild-and-blocks-resurrection",
           still_gone["status"] == 200 and len(still_gone["body"]["records"]) == 0
           and blocked["status"] == 409, resurrect=blocked["status"])

    tamper = ("import pathlib\n"
              "target = pathlib.Path('/store/%s/records/%s.json')\n"
              "target.write_text('TAMPERED-CONTENT')\n"
              "print('tampered', target)\n") % (scope_digest, handoff["id"])
    pod = {"restartPolicy": "Never", "automountServiceAccountToken": False,
           "containers": [{"name": "tamper", "image": runtime_ref, "command": ["python", "-c", tamper],
                           "securityContext": {"runAsUser": 1000, "runAsGroup": 1000},
                           "volumeMounts": [{"name": "store", "mountPath": "/store"}]}],
           "volumes": [{"name": "store", "persistentVolumeClaim": {"claimName": "memory-store"}}]}
    apply_fn([obj("Job", "memory-tamper", spec={"backoffLimit": 0, "template": {"spec": pod}})], "memory-tamper")
    kube("wait", "--for=condition=Complete", "job/memory-tamper", "--timeout=120s", timeout=130)
    post = probe.call(recall, "/v1/search", {"query": "", "limit": 16})
    served = json.dumps(post)
    isolated = probe.call(probe.token("recall", scope=foreign_scope), "/v1/search", {"query": "", "limit": 4})
    record("memory-tampered-content-never-served",
           "TAMPERED-CONTENT" not in served and handoff["id"] not in served
           and isolated["status"] == 200, postStatus=post["status"])
    return {"attemptKey": attempt_key, "handoffID": handoff["id"]}
