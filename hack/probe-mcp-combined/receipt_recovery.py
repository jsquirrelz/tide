"""Receipt lifetime and settled-manager restart evidence for the owned fixture."""
from collections import Counter
from datetime import datetime, timezone
import hashlib
import json


def receipt_snapshot(jobs, pods, project):
    dispatches = [j for j in jobs if j["metadata"].get("labels", {}).get("tideproject.k8s/role")
                  in ("planner", "executor", "verifier")]
    roles = Counter(j["metadata"]["labels"]["tideproject.k8s/role"] for j in dispatches)
    if roles != {"planner": 4, "executor": 1, "verifier": 1}:
        raise AssertionError("expected exactly six original dispatch Jobs")
    receipts = {}
    for job in dispatches:
        metadata = job["metadata"]
        if job["spec"].get("ttlSecondsAfterFinished") is not None or metadata.get("deletionTimestamp"):
            raise AssertionError("dispatch Job has an expiry or deletion in progress")
        if not any(c.get("type") == "Complete" and c.get("status") == "True"
                   for c in job.get("status", {}).get("conditions", [])):
            raise AssertionError("dispatch Job is not complete")
        owned = []
        for pod in pods:
            for ref in pod["metadata"].get("ownerReferences", []):
                if ref.get("controller") and ref.get("uid") == metadata["uid"]:
                    if (ref.get("apiVersion"), ref.get("kind"), ref.get("name")) != ("batch/v1", "Job", metadata["name"]):
                        raise AssertionError("ambiguous receipt owner")
                    owned.append(pod)
        if len(owned) != 1:
            raise AssertionError("missing or duplicate original Pod receipt")
        pod = owned[0]
        statuses = [s for s in pod.get("status", {}).get("containerStatuses", []) if s["name"] == "subagent"]
        if len(statuses) != 1:
            raise AssertionError("missing subagent receipt")
        terminated = statuses[0].get("state", {}).get("terminated", {})
        message = terminated.get("message", "")
        if terminated.get("exitCode") != 0 or not message:
            raise AssertionError("missing successful termination receipt")
        # Preserve exact bytes independently of the controller's parser.
        receipts[metadata["uid"]] = {"name": metadata["name"], "podUID": pod["metadata"]["uid"],
            "messageSHA256": hashlib.sha256(message.encode()).hexdigest(),
            "completedAt": job["status"]["completionTime"]}
    budget = project.get("status", {}).get("budget", {})
    if budget.get("pendingUsage") or budget.get("unknownCostDispatches", 0):
        raise AssertionError("fixture settlement is pending or unknown")
    if (budget.get("costSpentCents"), budget.get("tokensSpent")) != (6, 80):
        raise AssertionError("fixture usage differs from six cents and eighty tokens")
    return {"projectUID": project["metadata"]["uid"], "budget": budget, "receipts": receipts}


def manager_uid(pods):
    live = [p for p in pods if p["metadata"].get("labels", {}).get("app") == "manager"
            and not p["metadata"].get("deletionTimestamp")]
    if len(live) != 1 or not any(c.get("type") == "Ready" and c.get("status") == "True"
                               for c in live[0].get("status", {}).get("conditions", [])):
        raise AssertionError("expected one Ready manager Pod")
    return live[0]["metadata"]["uid"]


def qualify_receipt_recovery(kube, evidence, record, wait_for, *, wait_for_ttl=True):
    def snapshot(name):
        jobs = json.loads(kube("get", "jobs", "-o", "json"))["items"]
        pods = json.loads(kube("get", "pods", "-o", "json"))["items"]
        project = json.loads(kube("get", "project", "combined", "-o", "json"))
        result = receipt_snapshot(jobs, pods, project)
        (evidence / (name + ".json")).write_text(json.dumps(result, indent=2))
        return result, manager_uid(pods)
    before, old_uid = snapshot("receipt-before-restart")
    kube("rollout", "restart", "deployment/manager")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    after, new_uid = snapshot("receipt-after-restart")
    record("manager-process-replaced-with-original-receipts", old_uid != new_uid and before == after,
           previousPodUID=old_uid, currentPodUID=new_uid)
    if not wait_for_ttl:
        return
    latest = max(datetime.fromisoformat(r["completedAt"].replace("Z", "+00:00")) for r in before["receipts"].values())
    def aged():
        return (datetime.now(timezone.utc) - latest).total_seconds() > 610
    print("Waiting for original receipts to exceed the former 600-second TTL", flush=True)
    wait_for("original dispatch receipts beyond historical TTL", aged, 630)
    retained, retained_uid = snapshot("receipt-beyond-former-ttl")
    record("original-receipts-survive-former-ttl-without-recharge", retained == before and retained_uid == new_uid,
           dispatches=len(retained["receipts"]), costSpentCents=retained["budget"]["costSpentCents"],
           tokensSpent=retained["budget"]["tokensSpent"])
