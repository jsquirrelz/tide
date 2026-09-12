"""Filter/tournament reduce receipt faults: held landing, loss, settlement."""
import json

from check import tasks_complete
from missing_receipt_recovery import controlled_pods, fetch, PROFILE
from receipt_recovery import manager_uid
from settlement_recovery import acknowledgement_fault

LANDED_POLICY = "combined-tournament-landed-fault"
LANDED_DENIAL = "F-68 injected tournament panel-landed failure"
ACK_POLICY = "combined-reduce-ack-fault"
ACK_DENIAL = "F-68 injected reduce acknowledgement failure"
COHORT = "tideproject.k8s/tournament-cohort"
SEAT = "tideproject.k8s/verify-seat"
GROUP = "tideproject.k8s/tidepool-group"


def marker_fault(name, denial, field, namespace):
    policy, binding = acknowledgement_fault(namespace)
    policy["metadata"]["name"] = binding["metadata"]["name"] = name
    binding["spec"]["policyName"] = name
    policy["spec"]["validations"] = [{"expression": "!has(object.status.%s) || (has(oldObject.status.%s) && object.status.%s == oldObject.status.%s)"
                                      % (field, field, field, field), "message": denial}]
    return [policy, binding]


def landed_fault(namespace):
    return marker_fault(LANDED_POLICY, LANDED_DENIAL, "tournamentPanelLandedUID", namespace)


def reduce_ack_fault(namespace):
    return marker_fault(ACK_POLICY, ACK_DENIAL, "reduceRolledUpUID", namespace)


def round_tasks(tasks):
    reduces = [t for t in tasks if t.get("spec", {}).get("tidepool")]
    if len(reduces) > 1:
        raise AssertionError("expected exactly one reduce Task")
    if not reduces:
        return None, None
    reduce_task = reduces[0]
    candidates = sorted((t for t in tasks if t["metadata"].get("labels", {}).get(GROUP) == reduce_task["metadata"]["name"]
                         and t["metadata"]["labels"].get("tideproject.k8s/tidepool-role") == "sibling"),
                        key=lambda t: t["metadata"]["name"])
    if len(candidates) != 2 or any(c.get("status", {}).get("phase") not in ("Succeeded", "Failed", "Culled") for c in candidates):
        return reduce_task, None
    return reduce_task, candidates


def reduce_dispatch_id(reduce_task):
    return "tide-reduce-%s-%d" % (reduce_task["metadata"]["uid"], reduce_task.get("status", {}).get("attempt", 0))


def held_round(project, tasks, held_budget, *, tournament):
    reduce_task, candidates = round_tasks(tasks)
    if reduce_task is None or candidates is None:
        raise AssertionError("round candidates are not terminal at the hold")
    status = reduce_task.get("status", {})
    if status.get("phase") in ("Succeeded", "Failed") or status.get("tidepoolWinnerSettledUID") or status.get("tidepoolWinnerCarriedUID"):
        raise AssertionError("round outcome advanced while the fault held")
    budget = project.get("status", {}).get("budget", {})
    observed = (budget.get("costSpentCents"), budget.get("tokensSpent"), budget.get("unknownCostDispatches", 0))
    expected = (held_budget.get("costSpentCents"), held_budget.get("tokensSpent"), held_budget.get("unknownCostDispatches", 0))
    if observed != expected:
        raise AssertionError("held round budget drifted")
    if tournament:
        if status.get("tournamentPanelLandedUID") or status.get("persistedPanelDecisions") or status.get("reduceRolledUpUID"):
            raise AssertionError("tournament panel landed or settled while the fault held")
        if budget.get("pendingUsage"):
            raise AssertionError("held tournament charged before its panel-landed write")
    else:
        if status.get("reduceRolledUpUID"):
            raise AssertionError("reduce acknowledged while the fault held")
        pending = budget.get("pendingUsage") or {}
        expected_pending = {"sourceKind": "Task", "sourceName": reduce_task["metadata"]["name"],
                            "sourceUID": reduce_task["metadata"]["uid"], "dispatchID": reduce_dispatch_id(reduce_task), "lane": "reduce"}
        if any(pending.get(k) != v for k, v in expected_pending.items()):
            raise AssertionError("held filter charge lacks its bounded reduce pending record")
    return reduce_task, candidates


def seat_receipt(job, pods, project_uid, candidate_uid, reduce_task):
    labels = job["metadata"]["labels"]
    if labels.get("tideproject.k8s/task-uid") != candidate_uid or labels.get("tideproject.k8s/project-uid") != project_uid \
            or labels.get("tideproject.k8s/role") != "verifier" or labels.get("tideproject.k8s/filter-verifier") != "true" \
            or labels.get(GROUP) != reduce_task["metadata"]["name"] or labels.get("tideproject.k8s/attempt") != "1":
        raise AssertionError("evaluator Job identity does not match its reduce dispatch")
    if not any(c.get("type") == "Complete" and c.get("status") == "True" for c in job.get("status", {}).get("conditions", [])):
        return None
    owned = controlled_pods(pods, job)
    if len(owned) != 1:
        raise AssertionError("expected one original receipt per evaluator seat")
    pod = owned[0]
    terminated = next(s for s in pod["status"]["containerStatuses"] if s["name"] == "subagent")["state"]["terminated"]
    receipt = json.loads(terminated["message"])
    if terminated["exitCode"] != 0 or receipt["usage"].get("costUnknown"):
        raise AssertionError("original evaluator seat lacks a known-usage receipt")
    profile = json.loads(job["metadata"]["annotations"][PROFILE])
    estimate = int(labels["tideproject.k8s/estimated-cost"])
    return {"jobUID": job["metadata"]["uid"], "jobName": job["metadata"]["name"], "podName": pod["metadata"]["name"],
            "podUID": pod["metadata"]["uid"], "usage": receipt["usage"],
            "fallbackCents": max(estimate, profile["reserveCents"])}


def tournament_boundary(project, tasks, jobs, pods):
    reduce_task, candidates = round_tasks(tasks)
    if reduce_task is None or candidates is None:
        return None
    project_uid = project["metadata"]["uid"]
    evaluators = {j["metadata"]["name"]: j for j in jobs if j["metadata"].get("labels", {}).get("tideproject.k8s/filter-verifier") == "true"}
    if len(evaluators) < 6:
        return None
    if len(evaluators) != 6:
        raise AssertionError("original tournament panel is not exactly six seats")
    seats = {}
    for candidate in candidates:
        for i in range(3):
            name = "tide-tourn-panel-%s-s%d" % (candidate["metadata"]["uid"], i)
            if name not in evaluators:
                raise AssertionError("missing original tournament seat Job " + name)
            job = evaluators[name]
            if job["metadata"]["labels"].get(SEAT) != str(i):
                raise AssertionError("tournament seat label mismatch")
            receipt = seat_receipt(job, pods, project_uid, candidate["metadata"]["uid"], reduce_task)
            if receipt is None:
                return None
            seats["%s/%d" % (candidate["metadata"]["name"], i)] = receipt
    pin = reduce_task["metadata"]["annotations"][COHORT]
    saved = json.loads(pin)
    attempt = reduce_task.get("status", {}).get("attempt", 0)
    if saved["sourceUID"] != reduce_task["metadata"]["uid"] or saved["projectUID"] != project_uid or saved["attempt"] != attempt \
            or len(saved["seats"]) != 3 or saved["reduce"] != {"strategy": "quorum", "minSuccess": 2} \
            or [c["uid"] for c in saved["candidates"]] != [c["metadata"]["uid"] for c in candidates]:
        raise AssertionError("original tournament cohort configuration was not pinned")
    return {"projectUID": project_uid, "reduceUID": reduce_task["metadata"]["uid"], "reduceName": reduce_task["metadata"]["name"],
            "attempt": attempt, "cohort": pin, "seats": seats,
            "candidates": {c["metadata"]["name"]: c["metadata"]["uid"] for c in candidates}}


def tournament_panel_math(boundary, missing):
    known = [boundary["seats"][key]["usage"] for key in boundary["seats"] if key != missing]
    cost = boundary["seats"][missing]["fallbackCents"] + sum(u["estimatedCostCents"] for u in known)
    tokens = sum(u.get("inputTokens", 0) + u.get("outputTokens", 0) for u in known)
    return cost, tokens


def tournament_landed_once(boundary, missing, project, tasks):
    """Settlement window observation: panel landed and charged exactly once,
    before any later merge/executor completion adds further known spend."""
    reduce_task, _ = round_tasks(tasks)
    if reduce_task is None:
        raise AssertionError("reduce Task disappeared during settlement")
    status = reduce_task.get("status", {})
    attempt_key = "%s-%d" % (boundary["reduceUID"], boundary["attempt"])
    if status.get("tournamentPanelLandedUID") != attempt_key or status.get("reduceRolledUpUID") != "tide-reduce-" + attempt_key:
        return False
    usage = status.get("persistedPanelUsage") or {}
    cost, tokens = tournament_panel_math(boundary, missing)
    if (usage.get("estimatedCostCents"), usage.get("inputTokens", 0) + usage.get("outputTokens", 0), usage.get("costUnknown", False)) != (cost, tokens, True):
        raise AssertionError("panel lost readable usage or failed to estimate only the missing seat")
    budget = project["status"]["budget"]
    held = boundary["heldBudget"]
    expected = (held.get("costSpentCents", 0) + cost, held.get("tokensSpent", 0) + tokens, held.get("unknownCostDispatches", 0) + 1)
    if (budget.get("costSpentCents"), budget.get("tokensSpent"), budget.get("unknownCostDispatches", 0)) != expected:
        raise AssertionError("tournament settlement did not add exactly the persisted panel usage once")
    # The tally and its pending record commit together before the marker; the
    # pending record clears in a later write. Mid-protocol is not a defect.
    return not budget.get("pendingUsage")


def tournament_settled_snapshot(boundary, missing, project, tasks, jobs, pods):
    reduce_task, candidates = round_tasks(tasks)
    if candidates is None:
        raise AssertionError("round candidates changed after settlement")
    status = reduce_task["status"]
    attempt_key = "%s-%d" % (boundary["reduceUID"], boundary["attempt"])
    if reduce_task["metadata"]["uid"] != boundary["reduceUID"] or project["metadata"]["uid"] != boundary["projectUID"] \
            or reduce_task["metadata"]["annotations"].get(COHORT) != boundary["cohort"]:
        raise AssertionError("original tournament checkpoint changed")
    if status.get("tournamentPanelLandedUID") != attempt_key or status.get("tidepoolWinnerSettledUID") != attempt_key \
            or status.get("reduceRolledUpUID") != "tide-reduce-" + attempt_key:
        raise AssertionError("tournament panel was not landed and settled exactly once")
    loser = missing.split("/", 1)[0]
    verdicts = {d["candidateName"]: d.get("verdict") for d in status.get("persistedPanelDecisions", [])}
    if set(verdicts) != set(boundary["candidates"]):
        raise AssertionError("persisted decisions do not cover the original candidates")
    if verdicts[loser] == "APPROVED":
        raise AssertionError("candidate with an unavailable outcome was approved")
    winners = [name for name, verdict in verdicts.items() if verdict == "APPROVED"]
    if len(winners) != 1 or winners[0] == loser:
        raise AssertionError("winner was not the remaining valid candidate")
    # The tournament winner integrates through its merge Task; the carried
    # marker records the merge output, not the candidate itself.
    merge = next((t for t in tasks if t["metadata"]["name"] == boundary["reduceName"] + "-merge"), None)
    if merge is None or merge.get("status", {}).get("phase") != "Succeeded" \
            or status.get("tidepoolWinnerCarriedUID") != merge["metadata"]["uid"]:
        raise AssertionError("winner merge output was not carried")
    cost, tokens = tournament_panel_math(boundary, missing)
    usage = status.get("persistedPanelUsage") or {}
    if (usage.get("estimatedCostCents"), usage.get("inputTokens", 0) + usage.get("outputTokens", 0), usage.get("costUnknown", False)) != (cost, tokens, True):
        raise AssertionError("persisted panel usage changed after settlement")
    budget = project["status"]["budget"]
    if budget.get("unknownCostDispatches", 0) != boundary["heldBudget"].get("unknownCostDispatches", 0) + 1 or budget.get("pendingUsage"):
        raise AssertionError("panel estimate was not recorded as exactly one unknown dispatch")
    for key, seat in boundary["seats"].items():
        original = [j for j in jobs if j["metadata"]["uid"] == seat["jobUID"] and j["metadata"]["name"] == seat["jobName"]]
        if len(original) != 1:
            raise AssertionError("original tournament seat Job lost")
        owned = controlled_pods(pods, original[0])
        if key == missing and owned or key != missing and (len(owned) != 1 or owned[0]["metadata"]["uid"] != seat["podUID"]):
            raise AssertionError("remaining original tournament receipts changed")
    return {"budget": budget, "verdicts": verdicts, "winner": winners[0],
            "carried": status["tidepoolWinnerCarriedUID"], "cohort": boundary["cohort"]}


def recover_tournament(kube, evidence, record, wait_for):
    state = {}
    def held():
        project, tasks, jobs, pods = fetch(kube)
        boundary = tournament_boundary(project, tasks, jobs, pods)
        if boundary is None:
            return False
        if "heldBudget" not in state:
            state["heldBudget"] = project.get("status", {}).get("budget", {})
        held_round(project, tasks, state["heldBudget"], tournament=True)
        boundary["heldBudget"] = state["heldBudget"]
        state["boundary"] = boundary
        return LANDED_DENIAL in kube("logs", "deployment/manager")
    wait_for("six real tournament receipts held before the panel-landed write", held, 600)
    boundary = state["boundary"]
    (evidence / "tournament-held-boundary.json").write_text(json.dumps(boundary, indent=2))
    (evidence / "tournament-held-objects.json").write_text(json.dumps(fetch(kube), indent=2))
    (evidence / "tournament-held.log").write_text(kube("logs", "deployment/manager"))
    record("tournament-panel-held-before-landed-write", True, heldBudget=boundary["heldBudget"])
    old_uid = manager_uid(fetch(kube)[3])
    kube("rollout", "restart", "deployment/manager")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    wait_for("held denial continues after restart", lambda: LANDED_DENIAL in kube("logs", "deployment/manager"), 180)
    project, tasks, jobs, pods = fetch(kube)
    held_round(project, tasks, boundary["heldBudget"], tournament=True)
    replaced = tournament_boundary(project, tasks, jobs, pods)
    replaced["heldBudget"] = boundary["heldBudget"]
    if replaced != boundary or manager_uid(pods) == old_uid:
        raise AssertionError("held tournament changed across the manager restart")
    record("held-tournament-stable-across-restart", True)
    kube("scale", "deployment/manager", "--replicas=0")
    wait_for("manager stopped before receipt removal", lambda: not json.loads(kube("get", "pods", "-l", "app=manager", "-o", "json"))["items"], 90)
    missing = "%s/2" % sorted(boundary["candidates"])[1]
    kube("delete", "pod", boundary["seats"][missing]["podName"], "--wait=true", "--timeout=60s", timeout=70)
    kube("delete", "validatingadmissionpolicybinding", LANDED_POLICY, namespace=None)
    kube("delete", "validatingadmissionpolicy", LANDED_POLICY, namespace=None)
    kube("scale", "deployment/manager", "--replicas=1")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    boundary["missing"] = missing
    def landed():
        project, tasks, _, _ = fetch(kube)
        return tournament_landed_once(boundary, missing, project, tasks)
    wait_for("panel landed and charged exactly once after release", landed, 300)
    usage = round_tasks(fetch(kube)[1])[0]["status"].get("persistedPanelUsage")
    record("missing-seat-lands-known-usage-plus-estimate-once", True, missingSeat=missing, panelUsage=usage)
    return boundary


def qualify_tournament_restart(kube, evidence, record, boundary):
    objects = fetch(kube)
    before = tournament_settled_snapshot(boundary, boundary["missing"], *objects)
    old_uid = manager_uid(objects[3])
    (evidence / "tournament-settled.json").write_text(json.dumps(before, indent=2))
    record("blocked-candidate-and-valid-winner-preserved", True, verdicts=before["verdicts"], winner=before["winner"])
    kube("rollout", "restart", "deployment/manager")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    objects = fetch(kube)
    after = tournament_settled_snapshot(boundary, boundary["missing"], *objects)
    (evidence / "tournament-after-restart.json").write_text(json.dumps(after, indent=2))
    record("tournament-restart-does-not-recharge", before == after and old_uid != manager_uid(objects[3]))


def filter_boundary(project, tasks, jobs, pods):
    reduce_task, candidates = round_tasks(tasks)
    if reduce_task is None or candidates is None or not project.get("status", {}).get("budget", {}).get("pendingUsage"):
        return None
    project_uid = project["metadata"]["uid"]
    seats = {}
    for candidate in candidates:
        name = "tide-verifier-filter-%s-1" % candidate["metadata"]["uid"]
        job = next((j for j in jobs if j["metadata"]["name"] == name), None)
        if job is None:
            raise AssertionError("missing original filter evaluator Job " + name)
        receipt = seat_receipt(job, pods, project_uid, candidate["metadata"]["uid"], reduce_task)
        if receipt is None:
            return None
        seats[candidate["metadata"]["name"]] = receipt
    held_round(project, tasks, project["status"]["budget"], tournament=False)
    return {"projectUID": project_uid, "reduceUID": reduce_task["metadata"]["uid"], "reduceName": reduce_task["metadata"]["name"],
            "attempt": reduce_task.get("status", {}).get("attempt", 0), "seats": seats,
            "candidates": {c["metadata"]["name"]: c["metadata"]["uid"] for c in candidates},
            "heldBudget": project["status"]["budget"]}


def filter_acknowledged_once(boundary, project, tasks):
    """Settlement window observation: acknowledgement lands, pending clears
    and the already committed reduce charge is not added again."""
    reduce_task, _ = round_tasks(tasks)
    if reduce_task is None:
        raise AssertionError("reduce Task disappeared during settlement")
    status = reduce_task.get("status", {})
    if status.get("reduceRolledUpUID") != "tide-reduce-%s-%d" % (boundary["reduceUID"], boundary["attempt"]):
        return False
    budget = project["status"]["budget"]
    held = boundary["heldBudget"]
    if (budget.get("costSpentCents"), budget.get("tokensSpent")) != (held.get("costSpentCents"), held.get("tokensSpent")):
        raise AssertionError("filter acknowledgement recharged the already committed reduce cost")
    # The acknowledgement precedes the pending clear; wait out that write.
    return not budget.get("pendingUsage")


def filter_settled_snapshot(boundary, project, tasks, jobs, pods):
    reduce_task, candidates = round_tasks(tasks)
    if candidates is None:
        raise AssertionError("round candidates changed after settlement")
    status = reduce_task["status"]
    attempt_key = "%s-%d" % (boundary["reduceUID"], boundary["attempt"])
    if reduce_task["metadata"]["uid"] != boundary["reduceUID"] or project["metadata"]["uid"] != boundary["projectUID"]:
        raise AssertionError("original filter checkpoint changed")
    if status.get("reduceRolledUpUID") != "tide-reduce-" + attempt_key or status.get("tidepoolWinnerSettledUID") != attempt_key:
        raise AssertionError("filter reduce was not acknowledged exactly once")
    if status.get("tidepoolWinnerCarriedUID") not in boundary["candidates"].values():
        raise AssertionError("filter winner is not an original candidate")
    budget = project["status"]["budget"]
    if budget.get("pendingUsage") or budget.get("unknownCostDispatches", 0) != boundary["heldBudget"].get("unknownCostDispatches", 0):
        raise AssertionError("filter settlement left pending or unknown accounting behind")
    for seat in boundary["seats"].values():
        original = [j for j in jobs if j["metadata"]["uid"] == seat["jobUID"] and j["metadata"]["name"] == seat["jobName"]]
        if len(original) != 1 or len(controlled_pods(pods, original[0])) != 1:
            raise AssertionError("original filter evaluator receipts changed")
    return {"budget": budget, "winner": status["tidepoolWinnerCarriedUID"], "acknowledgement": status["reduceRolledUpUID"]}


def recover_filter(kube, evidence, record, wait_for):
    state = {}
    def held():
        project, tasks, jobs, pods = fetch(kube)
        boundary = filter_boundary(project, tasks, jobs, pods)
        if boundary is None:
            return False
        state["boundary"] = boundary
        return ACK_DENIAL in kube("logs", "deployment/manager")
    wait_for("filter reduce charge held before acknowledgement", held, 600)
    boundary = state["boundary"]
    (evidence / "filter-held-boundary.json").write_text(json.dumps(boundary, indent=2))
    (evidence / "filter-held-objects.json").write_text(json.dumps(fetch(kube), indent=2))
    (evidence / "filter-held.log").write_text(kube("logs", "deployment/manager"))
    record("filter-reduce-charge-held-before-acknowledgement", True, pending=boundary["heldBudget"].get("pendingUsage"))
    old_uid = manager_uid(fetch(kube)[3])
    kube("rollout", "restart", "deployment/manager")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    wait_for("held denial continues after restart", lambda: ACK_DENIAL in kube("logs", "deployment/manager"), 180)
    project, tasks, jobs, pods = fetch(kube)
    held_round(project, tasks, boundary["heldBudget"], tournament=False)
    replaced = filter_boundary(project, tasks, jobs, pods)
    if replaced != boundary or manager_uid(pods) == old_uid:
        raise AssertionError("held filter settlement changed across the manager restart")
    record("held-filter-settlement-stable-across-restart", True)
    kube("delete", "validatingadmissionpolicybinding", ACK_POLICY, namespace=None)
    kube("delete", "validatingadmissionpolicy", ACK_POLICY, namespace=None)
    def acknowledged():
        project, tasks, _, _ = fetch(kube)
        return filter_acknowledged_once(boundary, project, tasks)
    wait_for("reduce acknowledged once without recharge", acknowledged, 180)
    record("filter-reduce-acknowledged-once-without-recharge", True)
    return boundary


def qualify_filter_restart(kube, evidence, record, boundary):
    objects = fetch(kube)
    before = filter_settled_snapshot(boundary, *objects)
    old_uid = manager_uid(objects[3])
    (evidence / "filter-settled.json").write_text(json.dumps(before, indent=2))
    record("filter-winner-and-receipts-preserved", True, winner=before["winner"])
    kube("rollout", "restart", "deployment/manager")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    objects = fetch(kube)
    after = filter_settled_snapshot(boundary, *objects)
    (evidence / "filter-after-restart.json").write_text(json.dumps(after, indent=2))
    record("filter-restart-does-not-recharge", before == after and old_uid != manager_uid(objects[3]))


REGEN_POLICY = "combined-regen-seed-fault"
REGEN_DENIAL = "F-70 injected regeneration seed failure"
REGEN_DECISION = "tideproject.k8s/filter-regen-decision"


def regen_seed_fault(namespace):
    policy, binding = acknowledgement_fault(namespace)
    policy["metadata"]["name"] = binding["metadata"]["name"] = REGEN_POLICY
    binding["spec"]["policyName"] = REGEN_POLICY
    rule = policy["spec"]["matchConstraints"]["resourceRules"][0]
    rule["operations"] = ["CREATE"]
    rule["resources"] = ["tasks"]
    policy["spec"]["validations"] = [{"expression": "!object.metadata.name.contains('-regen')", "message": REGEN_DENIAL}]
    return [policy, binding]


def regen_decision(reduce_task):
    raw = reduce_task["metadata"].get("annotations", {}).get(REGEN_DECISION, "")
    return json.loads(raw) if raw else None


def held_regen(plan, reduce_task, tasks, held_budget, project):
    """Recorded regeneration decision held: durable checkpoint, one advanced
    seam iteration, and no seed while its create stays denied."""
    status = reduce_task.get("status", {})
    settle = "%s-0" % reduce_task["metadata"]["uid"]
    if status.get("tidepoolWinnerSettledUID") != settle:
        return False
    decision = regen_decision(reduce_task)
    if decision is None:
        return False
    round_name = reduce_task["metadata"]["name"] + "-regen1"
    expected = {"settleKey": settle, "kind": "regenerate", "round": round_name, "iteration": 1, "rung": "plan"}
    if decision != expected:
        raise AssertionError("recorded regeneration decision mismatch")
    loop = plan.get("status", {}).get("loopStatus", {})
    if loop.get("iteration") != 1 or loop.get("exitReason"):
        raise AssertionError("seam iteration/exit drifted from the recorded decision")
    if any(t["metadata"]["name"] == round_name for t in tasks):
        raise AssertionError("regen seed exists while its create is denied")
    if status.get("phase") in ("Succeeded", "Failed"):
        raise AssertionError("held reduce reached a terminal phase")
    budget = project.get("status", {}).get("budget", {})
    if held_budget and (budget.get("costSpentCents"), budget.get("tokensSpent")) != (held_budget.get("costSpentCents"), held_budget.get("tokensSpent")):
        raise AssertionError("held regeneration budget drifted")
    return True


def regen_tasks_complete(tasks, reduce_name):
    """Every Task Succeeded except the superseded round-one reduce, which
    stays parked Pending for the regeneration round it triggered."""
    rest, parked = [], None
    for task in tasks:
        if task["metadata"]["name"] == reduce_name:
            parked = task
        else:
            rest.append(task)
    if parked is None:
        raise AssertionError("round-one reduce disappeared")
    phase = parked.get("status", {}).get("phase")
    if phase in ("Succeeded", "Failed"):
        raise AssertionError("superseded round-one reduce reached a terminal phase")
    conditions = parked.get("status", {}).get("conditions", [])
    if not any(c.get("type") == "Reconciling" and c.get("reason") == "AwaitingDispatch" and "-regen1" in c.get("message", "")
               for c in conditions):
        return False
    return tasks_complete(rest)


def recover_regen(kube, evidence, record, wait_for):
    state = {}
    def held():
        project, tasks, jobs, pods = fetch(kube)
        reduce_task = next((t for t in tasks if t.get("spec", {}).get("tidepool")), None)
        if reduce_task is None:
            return False
        plan = json.loads(kube("get", "plan", "combined-plan", "-o", "json"))
        if not held_regen(plan, reduce_task, tasks, state.get("heldBudget"), project):
            return False
        if "heldBudget" not in state:
            state["heldBudget"] = project.get("status", {}).get("budget", {})
        state["reduceName"] = reduce_task["metadata"]["name"]
        state["reduceUID"] = reduce_task["metadata"]["uid"]
        state["decision"] = regen_decision(reduce_task)
        return REGEN_DENIAL in kube("logs", "deployment/manager")
    wait_for("regeneration decision held before seed create", held, 600)
    (evidence / "regen-held-objects.json").write_text(json.dumps(fetch(kube), indent=2))
    (evidence / "regen-held.log").write_text(kube("logs", "deployment/manager"))
    record("regen-decision-held-before-seed-create", True, decision=state["decision"], heldBudget=state["heldBudget"])
    old_uid = manager_uid(fetch(kube)[3])
    kube("rollout", "restart", "deployment/manager")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    wait_for("held denial continues after restart", lambda: REGEN_DENIAL in kube("logs", "deployment/manager"), 180)
    project, tasks, jobs, pods = fetch(kube)
    reduce_task = next(t for t in tasks if t["metadata"]["name"] == state["reduceName"])
    plan = json.loads(kube("get", "plan", "combined-plan", "-o", "json"))
    if not held_regen(plan, reduce_task, tasks, state["heldBudget"], project) or manager_uid(pods) == old_uid:
        raise AssertionError("held regeneration changed across the manager restart")
    if regen_decision(reduce_task) != state["decision"]:
        raise AssertionError("recorded regeneration decision changed across restart")
    record("held-regen-stable-across-restart", True)
    kube("delete", "validatingadmissionpolicybinding", REGEN_POLICY, namespace=None)
    kube("delete", "validatingadmissionpolicy", REGEN_POLICY, namespace=None)
    return state


def regen_settled_snapshot(state, project, tasks, jobs, pods):
    reduce_task = next((t for t in tasks if t["metadata"]["name"] == state["reduceName"]), None)
    round_task = next((t for t in tasks if t["metadata"]["name"] == state["decision"]["round"]), None)
    if reduce_task is None or round_task is None:
        raise AssertionError("round-one reduce or replayed regeneration round missing")
    if regen_decision(reduce_task) != state["decision"]:
        raise AssertionError("recorded regeneration decision changed after completion")
    if reduce_task["status"].get("phase") != "Pending":
        raise AssertionError("superseded round-one reduce is not parked Pending")
    round_status = round_task.get("status", {})
    round_settle = "%s-0" % round_task["metadata"]["uid"]
    if round_status.get("phase") != "Succeeded" or round_status.get("reduceRolledUpUID") != "tide-reduce-" + round_settle \
            or round_status.get("tidepoolWinnerSettledUID") != round_settle:
        raise AssertionError("regeneration round did not complete and settle exactly once")
    candidates = {t["metadata"]["uid"] for t in tasks
                  if t["metadata"].get("labels", {}).get(GROUP) == round_task["metadata"]["name"]
                  and t["metadata"]["labels"].get("tideproject.k8s/tidepool-role") == "sibling"}
    if len(candidates) != 2 or round_status.get("tidepoolWinnerCarriedUID") not in candidates:
        raise AssertionError("regeneration winner is not one of its own two candidates")
    evaluators = [j for j in jobs if j["metadata"].get("labels", {}).get("tideproject.k8s/filter-verifier") == "true"]
    if len(evaluators) != 4:
        raise AssertionError("expected two first-round and two regeneration evaluators")
    budget = project["status"]["budget"]
    if budget.get("pendingUsage"):
        raise AssertionError("completed regeneration left pending settlement behind")
    return {"budget": budget, "decision": regen_decision(reduce_task), "winner": round_status["tidepoolWinnerCarriedUID"],
            "roundUID": round_task["metadata"]["uid"]}


def qualify_regen_restart(kube, evidence, record, state):
    objects = fetch(kube)
    before = regen_settled_snapshot(state, *objects)
    old_uid = manager_uid(objects[3])
    (evidence / "regen-settled.json").write_text(json.dumps(before, indent=2))
    record("regen-replayed-round-completed-with-winner", True, winner=before["winner"], budget=before["budget"])
    kube("rollout", "restart", "deployment/manager")
    kube("rollout", "status", "deployment/manager", "--timeout=120s", timeout=130)
    objects = fetch(kube)
    after = regen_settled_snapshot(state, *objects)
    (evidence / "regen-after-restart.json").write_text(json.dumps(after, indent=2))
    record("regen-restart-preserves-decision-and-outcome", before == after and old_uid != manager_uid(objects[3]))
