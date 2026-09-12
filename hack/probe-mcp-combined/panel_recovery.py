"""Shipped three-seat panel under API denial, ambiguity and receipt loss."""
from copy import deepcopy
import json

from missing_receipt_recovery import charge_fault, controlled_pods, fetch, PROFILE
from receipt_recovery import manager_uid

POLICY = "combined-panel-charge-fault"
DENIAL = "F-68 injected panel charge failure"
COHORT = "tideproject.k8s/verifier-cohort"
SEAT = "tideproject.k8s/verify-seat"


def panel_configuration():
    return {"task": {"enabled": True, "panel": {"k": 3, "seats": [
        {"lens": "check artifact accuracy"}, {"lens": "check declared output compliance"}, {"lens": "check verification evidence"}],
        "reduce": {"strategy": "quorum", "minSuccess": 2}}}}


def panel_charge_fault(namespace):
    policy, binding = charge_fault(namespace)
    policy["metadata"]["name"] = binding["metadata"]["name"] = POLICY
    binding["spec"]["policyName"] = POLICY
    policy["spec"]["validations"] = [{"expression": "!has(object.status.budget) || !has(object.status.budget.costSpentCents) || object.status.budget.costSpentCents <= 5", "message": DENIAL}]
    return [policy, binding]


def held_panel(project, tasks):
    budget = project.get("status", {}).get("budget", {})
    if len(tasks) != 1 or tasks[0].get("status", {}).get("phase") != "Verifying" or tasks[0]["status"].get("verifierRolledUpUID"):
        raise AssertionError("panel outcome advanced while receipt evidence unavailable")
    if (budget.get("costSpentCents"), budget.get("tokensSpent"), budget.get("unknownCostDispatches", 0)) != (5, 70, 0) or budget.get("pendingUsage"):
        raise AssertionError("unavailable panel evidence was charged")


def panel_boundary(project, tasks, jobs, pods):
    seats = [j for j in jobs if j["metadata"].get("labels", {}).get("tideproject.k8s/role") == "verifier"]
    if len(seats) < 3 or not all(any(c.get("type") == "Complete" and c.get("status") == "True" for c in j.get("status", {}).get("conditions", [])) for j in seats):
        return None
    held_panel(project, tasks)
    if len(seats) != 3 or {j["metadata"]["labels"].get(SEAT) for j in seats} != {"0", "1", "2"}:
        raise AssertionError("original panel is not exactly three seats")
    task = tasks[0]
    pin = task["metadata"]["annotations"][COHORT]
    saved = json.loads(pin)
    if saved["sourceUID"] != task["metadata"]["uid"] or saved["projectUID"] != project["metadata"]["uid"] or saved["panel"]["k"] != 3 or saved["panel"]["reduce"] != {"strategy": "quorum", "minSuccess": 2}:
        raise AssertionError("original quorum configuration was not pinned")
    identities = {}
    for job in seats:
        labels = job["metadata"]["labels"]
        if labels.get("tideproject.k8s/task-uid") != task["metadata"]["uid"] or labels.get("tideproject.k8s/project-uid") != project["metadata"]["uid"]:
            raise AssertionError("panel seat source/Project mismatch")
        owned = controlled_pods(pods, job)
        if len(owned) != 1:
            raise AssertionError("expected one original receipt per seat")
        pod = owned[0]
        terminated = next(s for s in pod["status"]["containerStatuses"] if s["name"] == "subagent")["state"]["terminated"]
        receipt = json.loads(terminated["message"])
        if terminated["exitCode"] != 0 or receipt.get("gateDecision") != "APPROVED" or receipt["usage"].get("costUnknown"):
            raise AssertionError("original panel seat did not approve with known usage")
        profile = json.loads(job["metadata"]["annotations"][PROFILE])
        estimate = int(job["metadata"]["labels"]["tideproject.k8s/estimated-cost"])
        identities[job["metadata"]["labels"][SEAT]] = {"jobUID": job["metadata"]["uid"], "jobName": job["metadata"]["name"],
            "podName": pod["metadata"]["name"], "podUID": pod["metadata"]["uid"], "usage": receipt["usage"],
            "fallbackCents": max((estimate + 2) // 3, profile["reserveCents"])}
    return {"projectUID": project["metadata"]["uid"], "taskUID": task["metadata"]["uid"], "cohort": pin, "seats": identities}


def without_pod_list(rules):
    result = []
    for original in rules:
        rule = deepcopy(original)
        if "" in rule.get("apiGroups", []) and "pods" in rule.get("resources", []) and "list" in rule.get("verbs", []):
            rule["resources"].remove("pods")
            if rule["resources"]:
                result.append(rule)
            result.append({**deepcopy(original), "resources": ["pods"], "verbs": [v for v in original["verbs"] if v != "list"]})
        else:
            result.append(rule)
    if result == rules:
        raise AssertionError("manager Pod list permission was not found")
    return result


def panel_read_denials(log):
    return sum("list completed panel Pods" in line and 'cannot list resource "pods"' in line
               for line in log.replace('\\"', '"').splitlines())


def panel_task_terminal(tasks):
    if not tasks:
        return False
    if len(tasks) != 1:
        raise AssertionError("expected one panel Task")
    status = tasks[0].get("status", {})
    phase = status.get("phase")
    if phase in ("Succeeded", "Failed"):
        raise AssertionError("panel did not take the expected unavailable-outcome halt")
    if phase != "VerifyHalted":
        return False
    if not any(c.get("type") == "Failed" and c.get("status") == "True" and c.get("reason") == "VerifyBlocked"
               and "unavailable outcome receipts" in c.get("message", "") for c in status.get("conditions", [])):
        raise AssertionError("verification halt lacks unavailable-outcome evidence")
    if status.get("loopStatus", {}).get("lastEvaluation", {}).get("decision") != "BLOCKED":
        raise AssertionError("unavailable panel outcome was not blocked")
    return True


def recover_panel(kube, apply, evidence, record, wait_for, runtime_ref, namespace):
    boundary = None
    def complete():
        nonlocal boundary
        boundary = panel_boundary(*fetch(kube))
        return boundary is not None and DENIAL in kube("logs", "deployment/manager")
    wait_for("three real panel receipts held before charge", complete, 600)
    (evidence / "panel-original-boundary.json").write_text(json.dumps(boundary, indent=2))
    (evidence / "panel-original-objects.json").write_text(json.dumps(fetch(kube), indent=2))
    record("three-original-approved-seats-pinned-before-charge", True)
    role = json.loads(kube("get", "clusterrole", "combined-manager", "-o", "json", namespace=None))
    original_rules = role["rules"]
    kube("patch", "clusterrole", "combined-manager", "--type=merge", "-p", json.dumps({"rules": without_pod_list(original_rules)}), namespace=None)
    wait_for("authoritative Pod read denied", lambda: panel_read_denials(kube("logs", "deployment/manager")) > 0, 90)
    kube("delete", "validatingadmissionpolicybinding", POLICY, namespace=None)
    kube("delete", "validatingadmissionpolicy", POLICY, namespace=None)
    denials = panel_read_denials(kube("logs", "deployment/manager"))
    wait_for("panel read retries after charge gate removed", lambda: panel_read_denials(kube("logs", "deployment/manager")) > denials, 90)
    held_panel(*fetch(kube)[:2])
    (evidence / "panel-api-denied.log").write_text(kube("logs", "deployment/manager"))
    record("pod-api-denial-retains-panel-charge-and-outcome", True)
    old_uid = manager_uid(fetch(kube)[3])
    kube("scale", "deployment/manager", "--replicas=0")
    wait_for("manager stopped before panel config change", lambda: not json.loads(kube("get", "pods", "-l", "app=manager", "-o", "json"))["items"], 90)
    kube("patch", "clusterrole", "combined-manager", "--type=merge", "-p", json.dumps({"rules": original_rules}), namespace=None)
    dep = json.loads(kube("get", "deployment", "manager", "-o", "json"))
    args = dep["spec"]["template"]["spec"]["containers"][0]["args"]
    args = ['--verify-levels-json={"task":{"enabled":true}}' if a.startswith("--verify-levels-json=") else a for a in args]
    kube("patch", "deployment", "manager", "--type=strategic", "-p", json.dumps({"spec": {"template": {"spec": {"containers": [{"name": "manager", "args": args}]}}}}))
    seat = boundary["seats"]["0"]
    duplicate = {"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "ambiguous-panel-receipt", "namespace": namespace,
        "ownerReferences": [{"apiVersion": "batch/v1", "kind": "Job", "name": seat["jobName"], "uid": seat["jobUID"], "controller": True}]},
        "spec": {"automountServiceAccountToken": False, "restartPolicy": "Never", "nodeSelector": {"f68.invalid/unschedulable": "true"},
            "containers": [{"name": "subagent", "image": runtime_ref, "command": ["sleep", "300"]}]}}
    # This unscheduled fault Pod has no labels or fabricated receipt/status.
    apply([duplicate], "ambiguous-panel-pod")
    kube("scale", "deployment/manager", "--replicas=1")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    wait_for("unlabelled duplicate receipt rejected", lambda: "ambiguous Pod ownership" in kube("logs", "deployment/manager"), 90)
    held_panel(*fetch(kube)[:2])
    record("changed-defaults-and-unlabelled-duplicate-preserve-original-panel", manager_uid(fetch(kube)[3]) != old_uid)
    (evidence / "panel-ambiguous.log").write_text(kube("logs", "deployment/manager"))
    kube("scale", "deployment/manager", "--replicas=0")
    wait_for("manager stopped before missing seat", lambda: not json.loads(kube("get", "pods", "-l", "app=manager", "-o", "json"))["items"], 90)
    kube("delete", "pod", "ambiguous-panel-receipt", boundary["seats"]["2"]["podName"], "--wait=true", "--timeout=60s", timeout=70)
    kube("scale", "deployment/manager", "--replicas=1")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    return boundary


def panel_recovery_snapshot(boundary, project, tasks, jobs, pods):
    if not panel_task_terminal(tasks):
        raise AssertionError("quorum approved an unavailable outcome")
    task = tasks[0]
    known = [boundary["seats"][str(i)]["usage"] for i in (0, 1)]
    cost = boundary["seats"]["2"]["fallbackCents"] + sum(u["estimatedCostCents"] for u in known)
    tokens = 70 + sum(u.get("inputTokens", 0) + u.get("outputTokens", 0) for u in known)
    budget = project["status"]["budget"]
    if (budget.get("costSpentCents"), budget.get("tokensSpent"), budget.get("unknownCostDispatches")) != (5 + cost, tokens, 1) or budget.get("pendingUsage"):
        raise AssertionError("panel lost readable usage or failed to estimate only the missing seat")
    if project["metadata"]["uid"] != boundary["projectUID"] or task["metadata"]["uid"] != boundary["taskUID"] or task["metadata"]["annotations"].get(COHORT) != boundary["cohort"]:
        raise AssertionError("original panel checkpoint changed")
    if task["status"].get("verifierRolledUpUID") != boundary["seats"]["0"]["jobName"].removesuffix("-seat0") or task["status"].get("loopStatus", {}).get("costCents") != 1 + cost:
        raise AssertionError("original panel was not acknowledged with source cost")
    verifiers = [j for j in jobs if j["metadata"].get("labels", {}).get("tideproject.k8s/role") == "verifier"]
    if {j["metadata"]["uid"] for j in verifiers} != {s["jobUID"] for s in boundary["seats"].values()}:
        raise AssertionError("panel Job identities changed")
    for job in verifiers:
        seat = job["metadata"]["labels"][SEAT]
        owned = controlled_pods(pods, job)
        if seat == "2" and owned or seat != "2" and (len(owned) != 1 or owned[0]["metadata"]["uid"] != boundary["seats"][seat]["podUID"]):
            raise AssertionError("remaining original panel receipts changed")
    return {"budget": budget, "sourceCostCents": 1 + cost, "cohort": boundary["cohort"]}


def qualify_panel_restart(kube, evidence, record, boundary):
    objects = fetch(kube)
    before = panel_recovery_snapshot(boundary, *objects)
    old_uid = manager_uid(objects[3])
    (evidence / "panel-recovered.json").write_text(json.dumps(before, indent=2))
    record("mixed-panel-preserves-known-usage-and-blocks-unavailable-quorum", True, budget=before["budget"])
    kube("rollout", "restart", "deployment/manager")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    objects = fetch(kube)
    after = panel_recovery_snapshot(boundary, *objects)
    (evidence / "panel-after-restart.json").write_text(json.dumps(after, indent=2))
    record("mixed-panel-restart-does-not-recharge", before == after and old_uid != manager_uid(objects[3]))
