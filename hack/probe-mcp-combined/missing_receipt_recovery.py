"""Remove one real, uncharged executor receipt before manager recovery."""
from collections import Counter
import json

from receipt_recovery import manager_uid
from settlement_recovery import acknowledgement_fault

POLICY = "combined-executor-charge-fault"
DENIAL = "F-68 injected executor charge failure"
PROFILE = "tideproject.k8s/inference-profile"


def charge_fault(namespace):
    policy, binding = acknowledgement_fault(namespace)
    policy["metadata"]["name"] = binding["metadata"]["name"] = POLICY
    binding["spec"]["policyName"] = POLICY
    policy["spec"]["matchConstraints"]["resourceRules"][0]["resources"] = ["projects/status"]
    policy["spec"]["validations"] = [{"expression": "!has(object.status.budget) || !has(object.status.budget.costSpentCents) || object.status.budget.costSpentCents <= 4", "message": DENIAL}]
    return [policy, binding]


def missing_task_terminal(tasks):
    if any(t.get("status", {}).get("phase") == "Succeeded" for t in tasks):
        raise AssertionError("missing executor outcome approved")
    return len(tasks) == 1 and tasks[0].get("status", {}).get("phase") == "Failed"


def controlled_pods(pods, job):
    result = []
    for pod in pods:
        for ref in pod["metadata"].get("ownerReferences", []):
            if ref.get("controller") and ref.get("uid") == job["metadata"]["uid"]:
                if (ref.get("apiVersion"), ref.get("kind"), ref.get("name")) != ("batch/v1", "Job", job["metadata"]["name"]):
                    raise AssertionError("executor Pod ownership mismatch")
                result.append(pod)
    return result


def uncharged_executor(project, tasks, jobs, pods):
    executors = [j for j in jobs if j["metadata"].get("labels", {}).get("tideproject.k8s/role") == "executor"]
    if not executors or not any(c.get("type") == "Complete" and c.get("status") == "True"
                               for c in executors[0].get("status", {}).get("conditions", [])):
        return None
    if len(executors) != 1 or len(tasks) != 1:
        raise AssertionError("expected one Task and original executor")
    task, job = tasks[0], executors[0]
    budget = project.get("status", {}).get("budget", {})
    if (budget.get("costSpentCents"), budget.get("tokensSpent")) != (4, 40) or budget.get("pendingUsage"):
        raise AssertionError("executor was charged before receipt removal")
    if task.get("status", {}).get("phase") != "Running" or task["status"].get("executorRolledUpUID"):
        raise AssertionError("executor outcome already consumed")
    labels = job["metadata"]["labels"]
    if labels.get("tideproject.k8s/project-uid") != project["metadata"]["uid"] or labels.get("tideproject.k8s/task-uid") != task["metadata"]["uid"]:
        raise AssertionError("wrong original executor identity")
    owned = controlled_pods(pods, job)
    if len(owned) != 1:
        raise AssertionError("expected exactly one original executor Pod")
    states = [s for s in owned[0]["status"].get("containerStatuses", []) if s["name"] == "subagent"]
    receipt = states[0]["state"]["terminated"] if len(states) == 1 else {}
    if receipt.get("exitCode") != 0 or not receipt.get("message"):
        raise AssertionError("executor did not produce a successful receipt")
    profile = json.loads(job["metadata"]["annotations"][PROFILE])
    estimate = max(int(labels["tideproject.k8s/estimated-cost"]), profile["reserveCents"])
    if estimate <= 0:
        raise AssertionError("original estimate is not quantified")
    return {"projectUID": project["metadata"]["uid"], "taskUID": task["metadata"]["uid"],
            "jobUID": job["metadata"]["uid"], "jobName": job["metadata"]["name"],
            "podName": owned[0]["metadata"]["name"], "podUID": owned[0]["metadata"]["uid"],
            "estimateCents": estimate, "profile": job["metadata"]["annotations"][PROFILE]}


def missing_recovery_snapshot(boundary, project, tasks, jobs, pods):
    if not missing_task_terminal(tasks):
        raise AssertionError("missing receipt did not fail the Task")
    budget = project.get("status", {}).get("budget", {})
    if project["metadata"]["uid"] != boundary["projectUID"] or budget.get("pendingUsage") or (
            budget.get("costSpentCents"), budget.get("tokensSpent"), budget.get("unknownCostDispatches")) != (4 + boundary["estimateCents"], 40, 1):
        raise AssertionError("missing receipt did not retain exactly the original unknown estimate")
    task = tasks[0]
    if task["metadata"]["uid"] != boundary["taskUID"] or task["status"].get("executorRolledUpUID") != boundary["jobName"]:
        raise AssertionError("missing receipt was not durably acknowledged")
    if task["status"].get("loopStatus", {}).get("costCents") != boundary["estimateCents"]:
        raise AssertionError("Task cumulative cost does not match fallback")
    roles = Counter(j["metadata"].get("labels", {}).get("tideproject.k8s/role") for j in jobs)
    if roles["planner"] != 4 or roles["executor"] != 1 or roles["verifier"]:
        raise AssertionError("unexpected inference dispatch after missing receipt")
    originals = [j for j in jobs if j["metadata"]["uid"] == boundary["jobUID"] and j["metadata"]["name"] == boundary["jobName"]]
    if len(originals) != 1 or controlled_pods(pods, originals[0]):
        raise AssertionError("original Job lost or missing Pod recreated")
    job = originals[0]
    if job["spec"].get("ttlSecondsAfterFinished") is not None or job["metadata"]["annotations"].get(PROFILE) != boundary["profile"]:
        raise AssertionError("legacy TTL or original profile not preserved through recovery")
    return {"projectUID": project["metadata"]["uid"], "budget": budget, "taskUID": boundary["taskUID"],
            "jobUID": boundary["jobUID"], "acknowledgement": task["status"]["executorRolledUpUID"], "taskCostCents": task["status"]["loopStatus"]["costCents"]}


def fetch(kube):
    return (json.loads(kube("get", "project", "combined", "-o", "json")),
            *[json.loads(kube("get", kind, "-o", "json"))["items"] for kind in ("tasks", "jobs", "pods")])


def remove_executor_receipt(kube, evidence, record, wait_for):
    boundary = None
    def ready():
        nonlocal boundary
        boundary = uncharged_executor(*fetch(kube))
        return boundary is not None and DENIAL in kube("logs", "deployment/manager")
    wait_for("uncharged real executor with denied charge", ready, 600)
    original = fetch(kube)
    (evidence / "objects-before-receipt-removal.json").write_text(json.dumps(original, indent=2))
    (evidence / "manager-before-receipt-removal.log").write_text(kube("logs", "deployment/manager"))
    old_uid = manager_uid(original[3])
    record("real-executor-completed-before-denied-charge", True, jobUID=boundary["jobUID"], estimateCents=boundary["estimateCents"])
    kube("scale", "deployment/manager", "--replicas=0")
    wait_for("manager stopped before receipt removal", lambda: not json.loads(kube("get", "pods", "-l", "app=manager", "-o", "json"))["items"], 90)
    kube("patch", "job", boundary["jobName"], "--type=merge", "-p", json.dumps({"spec": {"ttlSecondsAfterFinished": 3600}}))
    kube("delete", "pod", boundary["podName"], "--wait=true", "--timeout=60s", timeout=70)
    dep = json.loads(kube("get", "deployment", "manager", "-o", "json"))
    env = dep["spec"]["template"]["spec"]["containers"][0]["env"]
    endpoint_env = next(e for e in env if e["name"] == "TIDE_INFERENCE_ENDPOINTS")
    profiles = json.loads(endpoint_env["value"])
    profiles[0].update(reserveCents=boundary["estimateCents"] + 1000, revision="fixture-recovery-r2")
    endpoint_env["value"] = json.dumps(profiles)
    kube("patch", "deployment", "manager", "--type=strategic", "-p", json.dumps({"spec": {"template": {"spec": {"containers": [{"name": "manager", "env": env}]}}}}))
    stopped = fetch(kube)
    job = next(j for j in stopped[2] if j["metadata"]["uid"] == boundary["jobUID"])
    record("original-receipt-removed-with-legacy-ttl-before-recovery", not controlled_pods(stopped[3], job) and job["spec"].get("ttlSecondsAfterFinished") == 3600,
           originalEstimateCents=boundary["estimateCents"], changedDefaultReserveCents=profiles[0]["reserveCents"])
    kube("delete", "validatingadmissionpolicybinding", POLICY, namespace=None)
    kube("delete", "validatingadmissionpolicy", POLICY, namespace=None)
    kube("scale", "deployment/manager", "--replicas=1")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    record("manager-replaced-before-missing-receipt-recovery", manager_uid(fetch(kube)[3]) != old_uid)
    (evidence / "missing-receipt-boundary.json").write_text(json.dumps(boundary, indent=2))
    return boundary


def qualify_missing_restart(kube, evidence, record, boundary):
    objects = fetch(kube)
    before = missing_recovery_snapshot(boundary, *objects)
    old_uid = manager_uid(objects[3])
    (evidence / "missing-receipt-recovered.json").write_text(json.dumps(before, indent=2))
    record("original-unknown-estimate-settled-with-legacy-ttl-removed", True, **before)
    kube("rollout", "restart", "deployment/manager")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    objects = fetch(kube)
    after = missing_recovery_snapshot(boundary, *objects)
    (evidence / "missing-receipt-after-second-restart.json").write_text(json.dumps(after, indent=2))
    record("missing-receipt-restart-does-not-recharge", old_uid != manager_uid(objects[3]) and before == after)
