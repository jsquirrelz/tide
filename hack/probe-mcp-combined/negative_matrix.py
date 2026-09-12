"""Combined negative/limit matrix: denied admission, bypass, exhaustion, retry.

The owned Job-create fault exercises real manager registration retries; the
raw battery exercises gateway/policy/network denials with production-issued
credentials. Ledger and upstream consequences are asserted from cluster state.
"""
import json
import time

import yaml

from policy_profile import LEDGER, UPSTREAM
from receipt_recovery import manager_uid

JOB_POLICY = "combined-executor-create-fault"
JOB_DENIAL = "combined injected executor Job create denial"
NEGATIVE_FAMILIES = ("exhaust", "error", "overlap", "expired")


def job_create_fault(namespace):
    policy = {"apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingAdmissionPolicy",
        "metadata": {"name": JOB_POLICY}, "spec": {"failurePolicy": "Fail",
            "matchConstraints": {"resourceRules": [{"apiGroups": ["batch"], "apiVersions": ["v1"],
                "operations": ["CREATE"], "resources": ["jobs"]}]},
            "matchConditions": [{"name": "owned-manager", "expression": "request.userInfo.username == 'system:serviceaccount:" + namespace + ":manager'"}],
            "validations": [{"expression": "!has(object.metadata.labels) || !('tideproject.k8s/role' in object.metadata.labels) || object.metadata.labels['tideproject.k8s/role'] != 'executor'",
                "message": JOB_DENIAL}]}}
    binding = {"apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingAdmissionPolicyBinding",
        "metadata": {"name": JOB_POLICY}, "spec": {"policyName": JOB_POLICY, "validationActions": ["Deny"],
            "matchResources": {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": namespace}}}}}
    return [policy, binding]


def held_retry_ready(grants, jobs, tasks):
    """Two fresh candidate registrations must exist with no executor Job."""
    executors = [j for j in jobs if (j["metadata"].get("labels") or {}).get("tideproject.k8s/role") == "executor"]
    if executors:
        raise AssertionError("executor Job created while its admission fault held")
    for task in tasks:
        if (task.get("status") or {}).get("phase") == "Failed":
            raise AssertionError("Task failed during held executor admission: " + task["metadata"]["name"])
    for grant in grants:
        if (grant.get("status") or {}).get("spent", 0):
            raise AssertionError("a held candidate registration was debited: " + grant["metadata"]["name"])
    return len(grants) >= 2


def retry_ledger_settled(grants, held_names):
    """After release, exactly one fresh registration is spent; candidates stay unspent."""
    held = set(held_names)
    spent = [g for g in grants if (g.get("status") or {}).get("spent", 0) > 0]
    if len(spent) != 1:
        raise AssertionError("expected exactly one spent grant, observed %d" % len(spent))
    if spent[0]["metadata"]["name"] in held:
        raise AssertionError("a held-era candidate registration was spent")
    if spent[0]["status"]["spent"] != 1:
        raise AssertionError("the winning dispatch was debited more than once")
    return True


def battery_ledger(grants, names):
    by_name = {g["metadata"]["name"]: g for g in grants}
    for unregistered in ("unregistered", "foreign-project", "foreign-namespace"):
        if names.get(unregistered) in by_name:
            raise AssertionError("an unregistered credential appeared in the ledger: " + unregistered)
    # The adapter enforces independently against its own grant snapshot and
    # commits before pass, so the overlap grant's in-snapshot beta call debits
    # once before the route's authorization denies it without any forward.
    # Trusted catalog resolution never issues a grant outside route scope.
    expected = {"exhaust": 2, "error": 1, "overlap": 1, "expired": 0}
    for family, count in expected.items():
        entry = by_name.get(names[family])
        if entry is None:
            raise AssertionError("registered negative grant missing: " + family)
        observed = (entry.get("status") or {}).get("spent", 0)
        if observed != count:
            raise AssertionError("unexpected %s ledger debits: %d" % (family, observed))
    return True


def battery_captures(alpha, beta):
    calls = [r for r in alpha if r["method"] == "tools/call"]
    keys = sorted(((r.get("params") or {}).get("arguments") or {}).get("key") for r in calls)
    if keys != ["combined", "error", "exhaust", "exhaust"]:
        raise AssertionError("unexpected alpha forward keys: %r" % keys)
    if any(r["method"] == "tools/call" for r in beta):
        raise AssertionError("an overlapping-alias call reached the beta upstream")
    for row in calls:
        headers = {k.lower(): v for k, v in row["headers"].items()}
        if headers.get("authorization") != "Bearer fixture-alpha":
            raise AssertionError("upstream credential replacement failed")
        if any(h in headers for h in ("cookie", "x-tenant", "x-unlisted-scope")):
            raise AssertionError("caller scope headers reached the upstream")
    return True


def verifier_jobs_ungranted(jobs):
    verifiers = [j for j in jobs if (j["metadata"].get("labels") or {}).get("tideproject.k8s/role") == "verifier"]
    if not verifiers:
        raise AssertionError("expected at least one verifier Job")
    for job in verifiers:
        spec = job["spec"]["template"]["spec"]
        for container in spec.get("containers", []) + spec.get("initContainers", []):
            if any(e.get("name") == "TIDE_MCP_TOKEN" for e in container.get("env") or []):
                raise AssertionError("verifier Job carries an MCP credential")
        if (job["metadata"].get("annotations") or {}).get("tideproject.k8s/mcp-grant"):
            raise AssertionError("verifier Job carries an MCP grant annotation")
    return True


def restart_snapshot(project, grants, jobs):
    budget = (project.get("status") or {}).get("budget") or {}
    return {"budget": {k: budget.get(k) for k in ("costSpentCents", "tokensSpent", "unknownCostDispatches", "pendingUsage")},
            "grants": {g["metadata"]["name"]: (g.get("status") or {}).get("spent", 0) for g in grants},
            "jobs": sorted(j["metadata"]["uid"] for j in jobs)}


def hold_and_release_retry(kube, evidence, record, wait_for):
    state = {}
    def held():
        grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
        jobs = json.loads(kube("get", "jobs", "-o", "json"))["items"]
        tasks = json.loads(kube("get", "tasks", "-o", "json"))["items"]
        if not held_retry_ready(grants, jobs, tasks):
            return False
        state["heldGrantNames"] = sorted(g["metadata"]["name"] for g in grants)
        return True
    wait_for("fresh candidate registrations during denied executor admission", held, 600)
    log = kube("logs", "deployment/manager")
    (evidence / "manager-held-retry.log").write_text(log)
    record("manager-retried-registration-during-denied-job-create", JOB_DENIAL in log,
           heldCandidates=len(state["heldGrantNames"]))
    kube("delete", "validatingadmissionpolicybinding", JOB_POLICY, namespace=None)
    kube("delete", "validatingadmissionpolicy", JOB_POLICY, namespace=None)
    return state


def run_negative_battery(kube, apply_fn, command, evidence, record, obj, make_deployment,
                         runtime_ref, project_uid, kubeconfig, sources):
    token = kube("create", "token", "manager", "--duration=10m").strip()
    registrar = yaml.safe_load(kubeconfig.read_text())
    registrar["users"] = [{"name": "registrar", "user": {"token": token}}]
    for context in registrar["contexts"]:
        context["context"]["user"] = "registrar"
    registrar_path = evidence / "registrar.kubeconfig"
    registrar_path.write_text(yaml.safe_dump(registrar))
    command(["go", "run", "./hack/probe-mcp-combined/register", str(evidence), str(registrar_path),
             str(evidence / "signing.pem"), project_uid], timeout=180)
    grants_data = json.loads((evidence / "negative-grants.json").read_text())
    record("negative-grants-registered-via-production-path", True,
           registered=[grants_data["names"][f] for f in NEGATIVE_FAMILIES])
    negative = make_deployment("negative", runtime_ref, command_line=["python", "-c", "import signal; signal.pause()"],
                               secrets={"gateway-ca": "/trust", "negative-caller": "/negative"})
    negative["spec"]["template"]["metadata"]["labels"]["tideproject.k8s/role"] = "executor"
    apply_fn([obj("Secret", "negative-caller", stringData={"negative-grants.json": json.dumps(grants_data),
                                                           "negative_client.py": sources["negative_client.py"]}), negative], "negative")
    kube("rollout", "status", "deployment/negative", "--timeout=90s", timeout=100)
    for action in ("denials", "exhaust", "upstream-error", "expired", "bypass"):
        result = json.loads(kube("exec", "deployment/negative", "--", "python", "/negative/negative_client.py", action, timeout=90))
        record("negative-" + action, result["passed"], **{k: v for k, v in result.items() if k not in ("check", "passed")})
    grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
    (evidence / "negative-ledger.json").write_text(json.dumps(grants, indent=2))
    record("negative-ledger-exact-debits", battery_ledger(grants, grants_data["names"]))
    captures = {}
    for ns, mode in [(UPSTREAM, "alpha"), (UPSTREAM, "beta")]:
        raw = kube("exec", "deployment/" + mode, "--", "cat", "/evidence/requests.jsonl", namespace=ns)
        (evidence / (mode + "-requests-battery.jsonl")).write_text(raw)
        captures[mode] = [json.loads(line) for line in raw.splitlines()]
    record("negative-upstream-captures-exact", battery_captures(captures["alpha"], captures["beta"]))
    jobs = json.loads(kube("get", "jobs", "-o", "json"))["items"]
    record("verifier-role-has-no-mcp-grant", verifier_jobs_ungranted(jobs))
    return grants_data


def qualify_negative_restart(kube, evidence, record, wait_for):
    def state():
        project = json.loads(kube("get", "project", "combined", "-o", "json"))
        grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
        jobs = json.loads(kube("get", "jobs", "-o", "json"))["items"]
        return restart_snapshot(project, grants, jobs)
    before = state()
    (evidence / "negative-restart-before.json").write_text(json.dumps(before, indent=2))
    pods = json.loads(kube("get", "pods", "-o", "json"))["items"]
    old_uid = manager_uid(pods)
    kube("scale", "deployment/manager", "--replicas=0")
    wait_for("old manager stopped", lambda: not json.loads(kube("get", "pods", "-l", "app=manager", "-o", "json"))["items"], 90)
    kube("scale", "deployment/manager", "--replicas=1")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    new_uid = manager_uid(json.loads(kube("get", "pods", "-o", "json"))["items"])
    # Equality at one instant is not stability: hold the comparison across a
    # short window so late recharges or new dispatches would be observed.
    for _ in range(10):
        after = state()
        if after != before:
            (evidence / "negative-restart-drift.json").write_text(json.dumps(after, indent=2))
            raise AssertionError("ledger or dispatch state changed across the settled restart")
        time.sleep(2)
    (evidence / "negative-restart-after.json").write_text(json.dumps(after, indent=2))
    record("manager-restart-preserves-ledger-and-dispatch-state", new_uid != old_uid,
           previousPodUID=old_uid, currentPodUID=new_uid)
