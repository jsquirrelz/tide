"""Interrupt a real executor settlement using an owned admission fault."""
import json

from receipt_recovery import manager_uid

POLICY = "combined-executor-ack-fault"
DENIAL = "F-68 injected executor acknowledgement failure"


def acknowledgement_fault(namespace):
    # The pre-charge source fence leaves the acknowledgement unchanged. Deny
    # only the later write that would acknowledge the already committed charge.
    policy = {"apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingAdmissionPolicy",
        "metadata": {"name": POLICY}, "spec": {"failurePolicy": "Fail",
            "matchConstraints": {"resourceRules": [{"apiGroups": ["tideproject.k8s"], "apiVersions": ["v1alpha3"],
                "operations": ["UPDATE"], "resources": ["tasks/status"]}]},
            "matchConditions": [{"name": "owned-manager", "expression": "request.userInfo.username == 'system:serviceaccount:" + namespace + ":manager'"}],
            "validations": [{"expression": "!has(object.status.executorRolledUpUID) || (has(oldObject.status.executorRolledUpUID) && object.status.executorRolledUpUID == oldObject.status.executorRolledUpUID)",
                "message": DENIAL}]}}
    binding = {"apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingAdmissionPolicyBinding",
        "metadata": {"name": POLICY}, "spec": {"policyName": POLICY, "validationActions": ["Deny"],
            "matchResources": {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": namespace}}}}}
    return [policy, binding]


def pending_executor(project, tasks, jobs):
    budget = project.get("status", {}).get("budget", {})
    pending = budget.get("pendingUsage")
    if not pending or pending.get("lane") != "executor":
        return None
    if len(tasks) != 1:
        raise AssertionError("expected one Task at settlement boundary")
    task = tasks[0]
    executors = [j for j in jobs if j["metadata"].get("labels", {}).get("tideproject.k8s/role") == "executor"]
    if len(executors) != 1:
        raise AssertionError("expected one original executor Job")
    job = executors[0]
    expected = {"sourceKind": "Task", "sourceName": task["metadata"]["name"], "sourceUID": task["metadata"]["uid"],
                "dispatchID": job["metadata"]["name"], "lane": "executor", "sourceCostCents": 1}
    if any(pending.get(k) != v for k, v in expected.items()):
        raise AssertionError("pending settlement does not identify the original executor")
    if task.get("status", {}).get("executorRolledUpUID") or task.get("status", {}).get("phase") != "Running":
        raise AssertionError("Task advanced before settlement acknowledgement")
    labels = job["metadata"]["labels"]
    if labels.get("tideproject.k8s/project-uid") != project["metadata"]["uid"] or labels.get("tideproject.k8s/task-uid") != task["metadata"]["uid"]:
        raise AssertionError("executor Project/source identity differs")
    if not any(c.get("type") == "Complete" and c.get("status") == "True" for c in job.get("status", {}).get("conditions", [])):
        return None
    if (budget.get("costSpentCents"), budget.get("tokensSpent"), budget.get("unknownCostDispatches", 0)) != (5, 70, 0):
        raise AssertionError("pending executor charge differs from actual fixture usage")
    return {"projectUID": project["metadata"]["uid"], "taskUID": task["metadata"]["uid"],
            "jobUID": job["metadata"]["uid"], "jobName": job["metadata"]["name"], "budget": budget}


def interrupt_executor_settlement(kube, evidence, record, wait_for):
    boundary = None
    def charged():
        nonlocal boundary
        project = json.loads(kube("get", "project", "combined", "-o", "json"))
        tasks = json.loads(kube("get", "tasks", "-o", "json"))["items"]
        jobs = json.loads(kube("get", "jobs", "-o", "json"))["items"]
        boundary = pending_executor(project, tasks, jobs)
        return boundary is not None
    wait_for("real executor charged before denied acknowledgement", charged, 600)
    pods = json.loads(kube("get", "pods", "-o", "json"))["items"]
    old_uid = manager_uid(pods)
    log = kube("logs", "deployment/manager")
    (evidence / "manager-before-pending-restart.log").write_text(log)
    record("real-executor-charge-pending-with-ack-denied", DENIAL in log, **boundary)
    (evidence / "pending-executor-before-restart.json").write_text(json.dumps(boundary, indent=2))
    kube("scale", "deployment/manager", "--replicas=0")
    wait_for("old manager stopped", lambda: not json.loads(kube("get", "pods", "-l", "app=manager", "-o", "json"))["items"], 90)
    # Remove only the owned fault; never acknowledge or clear usage directly.
    kube("delete", "validatingadmissionpolicybinding", POLICY, namespace=None)
    kube("delete", "validatingadmissionpolicy", POLICY, namespace=None)
    kube("scale", "deployment/manager", "--replicas=1")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    new_uid = manager_uid(json.loads(kube("get", "pods", "-o", "json"))["items"])
    record("manager-replaced-during-pending-executor-settlement", new_uid != old_uid,
           previousPodUID=old_uid, currentPodUID=new_uid)
    return boundary


def recovered_executor(boundary, project, tasks, jobs):
    budget = project.get("status", {}).get("budget", {})
    return (project["metadata"]["uid"] == boundary["projectUID"] and not budget.get("pendingUsage")
        and (budget.get("costSpentCents"), budget.get("tokensSpent"), budget.get("unknownCostDispatches", 0)) == (6, 80, 0)
        and len(tasks) == 1 and tasks[0]["metadata"]["uid"] == boundary["taskUID"]
        and tasks[0].get("status", {}).get("executorRolledUpUID") == boundary["jobName"]
        and tasks[0].get("status", {}).get("phase") == "Succeeded"
        and any(j["metadata"]["uid"] == boundary["jobUID"] and j["metadata"]["name"] == boundary["jobName"] for j in jobs))
