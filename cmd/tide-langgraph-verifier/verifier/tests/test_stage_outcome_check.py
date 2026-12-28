"""Independent Stage outcome worker uses the single Go-emitted wire fixture."""

import hashlib
import json
import subprocess
import tarfile

import pydantic
import pytest
from langchain_core.language_models.fake_chat_models import GenericFakeChatModel
from langchain_core.messages import AIMessage, ToolMessage

from verifier.tests.conftest import _repo_root, agreeing, observe_everything


def git(worktree, *args):
    return subprocess.run(["git", "-C", str(worktree), *args], check=True, capture_output=True, text=True, timeout=30).stdout.strip()


@pytest.fixture
def outcome_input(tmp_path, monkeypatch):
    root = _repo_root()
    body = json.loads((root / "pkg/dispatch/testdata/stage_outcome_check_wire.json").read_text())
    with tarfile.open(root / "internal/stage/testdata/outcome-subject/repo.tar.gz") as archive:
        archive.extractall(tmp_path, filter="data")
    repo = tmp_path / "repo.git"
    worktree = tmp_path / "worktree"
    base = body["stageOutcomeCheck"]["subject"]["baseCommit"]
    subprocess.run(["git", "--git-dir=" + str(repo), "worktree", "add", "--detach", str(worktree), base], check=True, capture_output=True, timeout=30)
    git(worktree, "update-ref", "refs/tide/stage-outcome-checkpoints/" + body["attemptID"], base)
    path = tmp_path / "in.json"
    path.write_text(json.dumps(body))
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(worktree))
    monkeypatch.setenv("TIDE_CHECK_JOB_UID", "independent-outcome-job-uid")
    return path, worktree, body


@pytest.fixture
def nested_outcome_input(tmp_path, monkeypatch):
    # Wholly synthetic native receipts emitted/authenticated by Go. These are
    # worker protocol checks, with no actual Kind Job or acceptance publication.
    root = _repo_root()
    body = json.loads((root / "pkg/dispatch/testdata/stage_nested_outcome_check_wire.json").read_text())
    with tarfile.open(root / "internal/stage/testdata/nested-outcome/repo.tar.gz") as archive:
        archive.extractall(tmp_path, filter="data")
    repo, worktree = tmp_path / "repo.git", tmp_path / "worktree"
    base = body["stageOutcomeCheck"]["subject"]["baseCommit"]
    subprocess.run(["git", "--git-dir=" + str(repo), "worktree", "add", "--detach", str(worktree), base], check=True, capture_output=True, timeout=30)
    git(worktree, "update-ref", "refs/tide/stage-outcome-checkpoints/" + body["attemptID"], base)
    path = tmp_path / "in.json"
    path.write_text(json.dumps(body))
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(worktree))
    monkeypatch.setenv("TIDE_CHECK_JOB_UID", "independent-nested-outcome-job-uid")
    return path, worktree, body


def test_nested_outcome_worker_reads_native_accepted_stage_children(nested_outcome_input):
    path, _, body = nested_outcome_input
    assert run_outcome(path, body) == 0
    out = json.loads(path.with_name("out.json").read_text())
    result = out["stageOutcomeCheck"]
    assert result["subject"] == body["stageOutcomeCheck"]["subject"]
    assert result["jobUID"] == "independent-nested-outcome-job-uid"
    assert result["checkedCommit"] == result["subject"]["baseCommit"]
    assert result["criteria"] == [{"id": "done", "verdict": "APPROVED", "reason": "Checked this exact criterion against integrated work"}]
    assert out["verdict"]["verdict"] == "APPROVED" and out["terminalReason"] == "completed"


@pytest.mark.parametrize("fault", ["acceptance hash", "owner UID", "child revision", "parent revision", "parent digest", "wrong kind", "wrong checkpoint", "reused child Job", "reused descendant Job", "missing acceptance", "indirect acceptance", "missing original input", "missing output", "missing charge", "missing loop"])
def test_nested_outcome_worker_refuses_changed_or_missing_proof(nested_outcome_input, monkeypatch, fault):
    from verifier import __main__ as entrypoint
    from verifier.stage_outcome_check import _committed_bytes
    path, worktree, body = nested_outcome_input
    subject = body["stageOutcomeCheck"]["subject"]
    child = subject["children"][0]
    record = json.loads(_committed_bytes(str(worktree), child["acceptance"]))
    execution = record["execution"]
    owner_hash = hashlib.sha256(child["binding"]["Scope"]["uid"].encode()).hexdigest()
    execution_hash = hashlib.sha256(execution["id"].encode()).hexdigest()
    acceptance_name = f"refs/tide/stage-acceptances/{owner_hash}/{execution_hash}"
    if fault == "acceptance hash":
        child["acceptance"]["sha256"] = "f" * 64
    elif fault == "owner UID":
        child["binding"]["Scope"]["uid"] = "replacement"
    elif fault == "child revision":
        child["binding"]["Revision"] += 1
    elif fault == "parent revision":
        subject["scope"]["priorPlan"]["revision"] += 1
        subject["admission"]["key"]["revision"] += 1
    elif fault == "parent digest":
        subject["scope"]["priorPlan"]["digest"] = "f" * 64
        subject["admission"]["key"]["planDigest"] = "f" * 64
    elif fault == "wrong kind":
        child["binding"]["Scope"]["kind"] = "Task"
    elif fault == "wrong checkpoint":
        child["integratedCommit"] = "f" * 40
    elif fault == "reused child Job":
        monkeypatch.setenv("TIDE_CHECK_JOB_UID", execution["jobUID"])
    elif fault == "reused descendant Job":
        original = json.loads(_committed_bytes(str(worktree), execution["input"]))
        grandchild = original["subject"]["children"][0]
        accepted = json.loads(_committed_bytes(str(worktree), grandchild["acceptance"]))
        monkeypatch.setenv("TIDE_CHECK_JOB_UID", accepted["execution"]["jobUID"])
    elif fault == "missing acceptance":
        git(worktree, "update-ref", "-d", acceptance_name)
    elif fault == "indirect acceptance":
        git(worktree, "update-ref", "refs/heads/indirect-acceptance", child["acceptance"]["commit"])
        git(worktree, "symbolic-ref", acceptance_name, "refs/heads/indirect-acceptance")
    elif fault == "missing original input":
        git(worktree, "update-ref", "-d", f"refs/tide/stage-outcome-inputs/{owner_hash}/{execution['input']['sha256']}")
    elif fault == "missing output":
        git(worktree, "update-ref", "-d", f"refs/tide/stage-outcome-outputs/{owner_hash}/{execution_hash}")
    elif fault == "missing charge":
        git(worktree, "update-ref", "-d", f"refs/tide/stage-outcome-settlements/{owner_hash}/{execution_hash}")
    elif fault == "missing loop":
        loop_hash = hashlib.sha256((child["binding"]["Scope"]["uid"] + "\0" + execution["id"]).encode()).hexdigest()
        git(worktree, "update-ref", "-d", f"refs/tide/stage-verification-loops/{loop_hash}/{hashlib.sha256(b'1').hexdigest()}")
    path.write_text(json.dumps(body))
    called = []
    assert entrypoint.main(in_path=str(path), termination_message_path=str(path.with_name("termination-log")), build_model=lambda env: called.append(True), run_agent_fn=lambda *a, **k: called.append(True)) == 1
    assert called == []
    out = json.loads(path.with_name("out.json").read_text())
    assert out["exitCode"] == 1 and "stageOutcomeCheck" not in out


def retain_receipt(worktree, name, path, value, ref):
    """Retain value at a new commit as the receipt that ref named, and return its reference."""
    raw = json.dumps(value).encode()
    blob = subprocess.run(["git", "-C", str(worktree), "hash-object", "-w", "--stdin"], input=raw, check=True, capture_output=True, timeout=30).stdout.decode().strip()
    tree = subprocess.run(["git", "-C", str(worktree), "mktree"], input=f"100644 blob {blob}\t{path}\n".encode(), check=True, capture_output=True, timeout=30).stdout.decode().strip()
    commit = git(worktree, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit-tree", tree, "-m", "Synthetic receipt")
    git(worktree, "update-ref", name, commit)
    return {**ref, "path": path, "commit": commit, "sha256": hashlib.sha256(raw).hexdigest()}


@pytest.mark.parametrize("fault", ["repaired", "first check claims a repair", "repair claims the first check", "first entry", "no predecessor", "predecessor of another loop", "no failed check", "refused itself", "no planner", "blank planner", "another check", "not retained"])
def test_nested_outcome_worker_reads_a_repaired_child(nested_outcome_input, fault):
    # A child whose first result was refused is accepted by a later check of the
    # same loop. Its receipt is a later entry, and it names the loop's first check.
    from verifier.stage_outcome_check import CheckError, _child_evidence, _committed_bytes
    _, worktree, body = nested_outcome_input
    subject = body["stageOutcomeCheck"]["subject"]
    child = subject["children"][0]
    uid = child["binding"]["Scope"]["uid"]
    read = lambda ref: json.loads(_committed_bytes(str(worktree), ref))
    digest = lambda text: hashlib.sha256(text.encode()).hexdigest()
    record = read(child["acceptance"])
    execution = record["execution"]
    first, planner = "tide-stage-outcome-" + "a" * 40, "tide-stage-plan-" + "b" * 40
    charge, loop = read(record["settlement"]), read(record["loopMember"])

    execution["attempt"] = 1 if fault == "first check claims a repair" else 2
    charge["execution"] = execution
    loop_id = execution["id"] if fault == "repair claims the first check" else first
    sequence = 1 if fault == "first entry" else 5
    loop.update(loopID=loop_id, sequence=sequence, previous={**record["loopMember"], "executionID": loop_id})
    loop["member"].update(attempt=execution["attempt"], repairOf=first, plannerID=planner)
    if fault == "no predecessor":
        loop["previous"] = None
    elif fault == "predecessor of another loop":
        loop["previous"]["executionID"] = "tide-stage-outcome-" + "c" * 40
    elif fault == "no failed check":
        del loop["member"]["repairOf"]
    elif fault == "refused itself":
        loop["member"]["repairOf"] = execution["id"]
    elif fault == "no planner":
        del loop["member"]["plannerID"]
    elif fault == "blank planner":
        loop["member"]["plannerID"] = ""
    elif fault == "another check":
        loop["member"]["id"] = "tide-stage-outcome-" + "d" * 40

    name = f"refs/tide/stage-verification-loops/{digest(uid + chr(0) + loop_id)}/{digest(str(sequence))}"
    record["loopMember"] = retain_receipt(worktree, name, "verification-loop.json", loop, {**record["loopMember"], "executionID": loop_id})
    if fault == "not retained":
        git(worktree, "update-ref", "-d", name)
    owner = f"{digest(uid)}/{digest(execution['id'])}"
    record["settlement"] = retain_receipt(worktree, f"refs/tide/stage-outcome-settlements/{owner}", "outcome-settlement.json", charge, record["settlement"])
    child["acceptance"] = retain_receipt(worktree, f"refs/tide/stage-acceptances/{owner}", child["acceptance"]["path"], record, child["acceptance"])

    if fault == "repaired":
        evidence = _child_evidence(str(worktree), subject, "independent-nested-outcome-job-uid")
        assert first in json.dumps(evidence)
    else:
        with pytest.raises(CheckError):
            _child_evidence(str(worktree), subject, "independent-nested-outcome-job-uid")


@pytest.mark.parametrize("fault", ["depth", "cycle", "scope count", "aggregate bytes"])
def test_nested_outcome_worker_bounds_retained_tree(nested_outcome_input, fault):
    from verifier.stage_outcome_check import _child_evidence, CheckError, CHILD_EVIDENCE_LIMIT
    _, worktree, body = nested_outcome_input
    subject = body["stageOutcomeCheck"]["subject"]
    budget = {"bytes": CHILD_EVIDENCE_LIMIT if fault == "aggregate bytes" else 0, "stages": 64 if fault == "scope count" else 1, "tasks": 0, "uids": {subject["stage"]["uid"]}}
    path = ("one", "two", "three", "four") if fault == "depth" else (subject["stage"]["uid"],) if fault == "cycle" else ()
    with pytest.raises(CheckError):
        _child_evidence(str(worktree), subject, "independent-nested-outcome-job-uid", _budget=budget, _path=path)


def run_outcome(path, body, *, mutate=None, prompts=None):
    from verifier import __main__ as entrypoint

    def infer(model, prompt, **kwargs):
        assert kwargs["level"] == "stage" and kwargs["role"] == "verifier"
        if prompts is not None:
            prompts.append(prompt)
        plan = body["stageOutcomeCheck"]["subject"]["scope"]["priorPlan"]
        if "noWork" in plan:
            assert "Include a separate noWork judgment" in prompt
        else:
            assert "Omit noWork" in prompt
        for criterion in plan["acceptance"]:
            assert criterion["description"] in prompt
        assert "Exact criterion IDs: " + json.dumps([c["id"] for c in plan["acceptance"]], ensure_ascii=False) in prompt
        kwargs["usage_sink"].update(input_tokens=7, output_tokens=3, iterations=1)
        decision = {"verdict": "APPROVED", "summary": "checked", "findings": [], "criteria": [
            {"id": c["id"], "verdict": "APPROVED", "reason": "Checked this exact criterion against integrated work"}
            for c in body["stageOutcomeCheck"]["subject"]["scope"]["priorPlan"]["acceptance"]
        ]}
        if mutate:
            mutate(decision)
        return json.dumps(decision)

    return entrypoint.main(in_path=str(path), termination_message_path=str(path.with_name("termination-log")), build_model=lambda env: object(), run_agent_fn=agreeing(infer))


def add_no_work_evidence(subject, worktree):
    subject["children"] = []
    raw = (worktree / "README.md").read_bytes()
    ref = {"path": "README.md", "commit": subject["baseCommit"], "sha256": hashlib.sha256(raw).hexdigest(), "sourceUID": subject["stage"]["uid"]}
    import base64
    subject["evidence"] = [{"artifact": ref, "bytes": base64.b64encode(raw).decode()}]
    subject["scope"]["priorPlan"]["noWork"] = {"reason": "The complete outcome already exists", "evidenceRefs": [ref]}


@pytest.mark.parametrize("fault", ["valid", "retained", "owner", "hash", "goal", "plan", "execution", "missing", "unreviewed", "retained elsewhere", "retained for another Project", "indirect retained", "stale children"])
def test_outcome_worker_authenticates_replacement_before_inference(outcome_input, fault):
    from verifier import __main__ as entrypoint
    path, worktree, body = outcome_input
    subject = body["stageOutcomeCheck"]["subject"]
    scope = subject["scope"]
    uid = scope["projectRef"]["uid"]
    plan = scope["priorPlan"]
    plan["revision"] = subject["admission"]["key"]["revision"] = 2
    for key, field in [("artifact", "artifact"), ("childrenManifest", "manifest")]:
        plan[key]["sourceUID"] = uid
        plan[key].pop("executionID", None)
        subject["admission"][field] = plan[key]
    if fault != "stale children":
        add_no_work_evidence(subject, worktree)
    proposal = {"title": "New scope", "goal": scope["goal"], "plan": plan}
    raw = json.dumps(proposal).encode()
    (worktree / "replacement.json").write_bytes(raw)
    git(worktree, "add", "replacement.json")
    git(worktree, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
        "-c", "commit.gpgsign=false", "commit", "-m", "Reviewed replacement")
    commit = git(worktree, "rev-parse", "HEAD")
    # A drain rescope retains an operator proposal without moving the
    # integration branch, so the integrated base need not contain it.
    retained = f"refs/tide/rescope-proposals/{hashlib.sha256(uid.encode()).hexdigest()}/{commit}"
    if fault in ("unreviewed", "retained", "retained elsewhere", "retained for another Project", "indirect retained"):
        git(worktree, "checkout", "--detach", subject["baseCommit"])
        if fault == "retained":
            git(worktree, "update-ref", retained, commit)
        elif fault == "retained elsewhere":
            git(worktree, "update-ref", retained, subject["baseCommit"])
        elif fault == "retained for another Project":
            git(worktree, "update-ref", f"refs/tide/rescope-proposals/{hashlib.sha256(b'other-project').hexdigest()}/{commit}", commit)
        elif fault == "indirect retained":
            git(worktree, "update-ref", "refs/heads/indirect-proposal", commit)
            git(worktree, "symbolic-ref", retained, "refs/heads/indirect-proposal")
    else:
        subject["baseCommit"] = commit
        git(worktree, "update-ref", "refs/tide/stage-outcome-checkpoints/" + body["attemptID"], commit)
    ref = {"sourceUID": uid, "path": "replacement.json", "commit": commit, "sha256": hashlib.sha256(raw).hexdigest()}
    subject["replacement"] = ref
    if fault == "owner":
        ref["sourceUID"] = subject["stage"]["uid"]
    elif fault == "hash":
        ref["sha256"] = "f" * 64
    elif fault == "goal":
        scope["goal"] += " changed"
    elif fault == "plan":
        plan["acceptance"][0]["description"] += " changed"
    elif fault == "execution":
        ref["executionID"] = "unrelated"
    elif fault == "missing":
        del subject["replacement"]
    path.write_text(json.dumps(body))
    if fault in ("valid", "retained"):
        def approve_no_work(decision):
            decision["noWork"] = {"verdict": "APPROVED", "reason": "Checked the retained README at the pinned commit"}
        assert run_outcome(path, body, mutate=approve_no_work) == 0
        assert json.loads(path.with_name("out.json").read_text())["stageOutcomeCheck"]["subject"] == subject
        return
    called = []
    result = entrypoint.main(in_path=str(path), termination_message_path=str(path.with_name("termination-log")),
                             build_model=lambda env: called.append(True), run_agent_fn=lambda *a, **k: called.append(True))
    assert result == 1 and not called


def test_outcome_worker_retains_exact_integrated_subject_and_each_criterion(outcome_input):
    path, worktree, body = outcome_input
    assert run_outcome(path, body) == 0
    out = json.loads(path.with_name("out.json").read_text())
    result = out["stageOutcomeCheck"]
    assert result["subject"] == body["stageOutcomeCheck"]["subject"]
    assert result["jobUID"] == "independent-outcome-job-uid"
    assert result["checkedCommit"] == result["subject"]["baseCommit"]
    assert result["inputDigest"] == body["stageOutcomeCheck"]["inputDigest"]
    assert result["commands"] == [{"command": body["verify"]["commands"][0], "exitCode": 0}]
    artifact = body["verify"]["requiredArtifacts"][0]
    assert result["artifacts"] == [{"path": artifact, "sha256": hashlib.sha256((worktree / artifact).read_bytes()).hexdigest()}]
    assert result["criteria"] == [{"id": "both", "verdict": "APPROVED", "reason": "Checked this exact criterion against integrated work"}]
    assert out["taskUID"] == body["taskUID"] and out["attemptID"] == body["attemptID"] and out["loopRunID"] == body["loopRunID"]
    assert out["git"]["headSHA"] == result["checkedCommit"]
    assert out["verdict"]["verdict"] == "APPROVED" and out["terminalReason"] == "completed"
    assert "stageTaskCheck" not in out and "childCRDs" not in out


@pytest.mark.parametrize("failed", ["verification", "integration", "criterion"])
def test_stage_outcome_failure_dominates_model_approval(outcome_input, failed):
    path, _, body = outcome_input
    mutate = None
    if failed == "verification":
        body["verify"]["commands"] = ["exit 9"]
    elif failed == "integration":
        body["stageOutcomeCheck"]["integrationGate"] = "exit 7"
    else:
        mutate = lambda d: d["criteria"][0].update(verdict="REPAIRABLE")
    path.write_text(json.dumps(body))
    assert run_outcome(path, body, mutate=mutate) == 0
    out = json.loads(path.with_name("out.json").read_text())
    assert out["verdict"]["verdict"] == "REPAIRABLE"
    assert out["stageOutcomeCheck"]["criteria"][0]["verdict"] == ("REPAIRABLE" if failed == "criterion" else "APPROVED")


# Each rejection names what the decision supplied, so a live failure is
# diagnosable from the termination message alone.
DECISION_DIAGNOSTICS = {
    "duplicate criteria": ['expected ["both"]', 'duplicate ["both"]'],
    "foreign criterion": ['expected ["both"]', 'missing ["both"]', 'unexpected ["foreign"]'],
    "index criterion": ['missing ["both"]', 'unexpected ["1"]'],
    "invalid verdict": ["criteria.0.verdict"],
    "empty reason": ['blank reason ["both"]'],
    "unknown field": ["waive: Extra inputs are not permitted"],
    "unexpected no-work": ["unexpected noWork"],
}


@pytest.mark.parametrize("fault", list(DECISION_DIAGNOSTICS))
def test_outcome_rejects_incomplete_decisions_and_retains_consumed_usage(outcome_input, fault):
    path, _, body = outcome_input
    def mutate(d):
        if fault == "duplicate criteria":
            d["criteria"].append(d["criteria"][0])
        elif fault == "foreign criterion":
            d["criteria"][0]["id"] = "foreign"
        elif fault == "index criterion":
            d["criteria"][0]["id"] = "1"
        elif fault == "invalid verdict":
            d["criteria"][0]["verdict"] = "complete"
        elif fault == "empty reason":
            d["criteria"][0]["reason"] = "  "
        elif fault == "unknown field":
            d["waive"] = True
        elif fault == "unexpected no-work":
            d["noWork"] = {"verdict": "APPROVED", "reason": "No work needed"}
    assert run_outcome(path, body, mutate=mutate) == 1
    out = json.loads(path.with_name("out.json").read_text())
    assert out["terminalReason"] == "invalid_output"
    stub = json.loads(path.with_name("termination-log").read_text())
    for fragment in DECISION_DIAGNOSTICS[fault]:
        assert fragment in out["reason"] and fragment in stub["reason"]
    assert out["usage"]["inputTokens"] == 7 and out["usage"]["outputTokens"] == 3
    assert out["loopRunID"] == body["loopRunID"] and out["attemptID"] == body["attemptID"]
    assert "stageOutcomeCheck" not in out


@pytest.mark.parametrize("fault", ["empty commands", "missing artifact", "dirty checkout", "ignored content", "attached checkout", "changed retained checkpoint", "indirect retained checkpoint", "wrong role", "wrong owner", "wrong run", "wrong attempt", "missing Job", "unsealed plan", "extra context", "implicit empty work", "empty criteria", "duplicate criteria", "invalid evidence", "malformed check refs", "child acceptance hash", "child acceptance missing", "reused child Job"])
def test_outcome_holds_conflicting_input_before_inference(outcome_input, monkeypatch, fault):
    from verifier import __main__ as entrypoint
    path, worktree, body = outcome_input
    context = body["stageOutcomeCheck"]
    subject = context["subject"]
    if fault == "empty commands":
        body["verify"]["commands"] = []
    elif fault == "missing artifact":
        body["verify"]["requiredArtifacts"] = ["absent.txt"]
    elif fault == "dirty checkout":
        (worktree / "README.md").write_text("changed")
    elif fault == "ignored content":
        (worktree / "ignored.txt").write_text("changed")
        git(worktree, "config", "core.excludesfile", str(path.with_name("ignore")))
        path.with_name("ignore").write_text("ignored.txt\n")
    elif fault == "attached checkout":
        git(worktree, "checkout", "-b", "mutable-outcome")
    elif fault == "changed retained checkpoint":
        git(worktree, "update-ref", "refs/tide/stage-outcome-checkpoints/" + context["id"], "HEAD~1")
    elif fault == "indirect retained checkpoint":
        git(worktree, "update-ref", "refs/heads/indirect-outcome", "HEAD")
        git(worktree, "symbolic-ref", "refs/tide/stage-outcome-checkpoints/" + context["id"], "refs/heads/indirect-outcome")
    elif fault == "wrong role":
        body["role"] = "planner"
    elif fault == "wrong owner":
        subject["stage"]["uid"] = "foreign"
    elif fault == "wrong run":
        body["loopRunID"] = "foreign"
    elif fault == "wrong attempt":
        body["attemptID"] = "foreign"
    elif fault == "missing Job":
        monkeypatch.delenv("TIDE_CHECK_JOB_UID")
    elif fault == "unsealed plan":
        subject["admission"]["key"]["revision"] += 1
    elif fault == "extra context":
        context["waive"] = True
    elif fault == "implicit empty work":
        subject["children"] = []
    elif fault == "empty criteria":
        subject["scope"]["priorPlan"]["acceptance"] = []
    elif fault == "duplicate criteria":
        subject["scope"]["priorPlan"]["acceptance"] *= 2
    elif fault == "malformed check refs":
        subject["scope"]["priorPlan"]["acceptance"][0]["checkRefs"] = None
    elif fault == "reused child Job":
        from verifier.stage_outcome_check import _committed_bytes
        ref = subject["children"][0]["acceptance"]
        receipt = json.loads(_committed_bytes(str(worktree), ref))
        monkeypatch.setenv("TIDE_CHECK_JOB_UID", receipt["execution"]["jobUID"])
    elif fault == "child acceptance hash":
        subject["children"][0]["acceptance"]["sha256"] = "f" * 64
    elif fault == "child acceptance missing":
        subject["children"][0]["acceptance"]["path"] = "absent.json"
    elif fault == "invalid evidence":
        subject["evidence"] = [{"artifact": {"sha256": "a" * 64}, "bytes": "eA=="}]
    path.write_text(json.dumps(body))
    called = []
    result = entrypoint.main(in_path=str(path), termination_message_path=str(path.with_name("termination-log")), build_model=lambda env: called.append(True), run_agent_fn=lambda *a, **k: called.append(True))
    assert result == 1 and called == []
    out = json.loads(path.with_name("out.json").read_text())
    assert "stageOutcomeCheck" not in out and out["exitCode"] == 1


def test_outcome_derives_each_criterion_from_its_records(outcome_input):
    path, _, body = outcome_input
    assert run_outcome(path, body, mutate=lambda d: d.pop("criteria")) == 0
    criteria = json.loads(path.with_name("out.json").read_text())["stageOutcomeCheck"]["criteria"]
    assert [(c["id"], c["verdict"]) for c in criteria] == [("both", "APPROVED")]
    assert "1 sentences, 1 observed results (1 untested), 1 compared" in criteria[0]["reason"]


def test_outcome_criterion_diagnostic_stays_bounded(outcome_input):
    path, _, body = outcome_input
    foreign = [{"id": "\xe9" * 60 + f"{n:04}", "verdict": "APPROVED", "reason": " "} for n in range(32)]
    assert run_outcome(path, body, mutate=lambda d: d.update(criteria=foreign)) == 1
    reason = json.loads(path.with_name("out.json").read_text())["reason"]
    assert reason.startswith("stage-outcome-check: Stage outcome decision omitted or changed an exact criterion: ")
    assert 'missing ["both"]' in reason and "more" in reason
    assert len(reason.encode("utf-8")) <= 1100 and "\n" not in reason


class _DecisionModel(GenericFakeChatModel):
    """Offline tool-calling model that records each request it receives."""

    requests: list = pydantic.Field(default_factory=list)

    def bind_tools(self, tools, *, tool_choice=None, **kwargs):  # noqa: ARG002
        return self

    def _generate(self, messages, stop=None, run_manager=None, **kwargs):
        self.requests.append(list(messages))
        return super()._generate(messages, stop=stop, run_manager=run_manager, **kwargs)


def _reply(name, args, n):
    return AIMessage(content="", tool_calls=[{"name": name, "args": args, "id": f"call-{n}"}],
                     usage_metadata={"input_tokens": 11, "output_tokens": 5, "total_tokens": 16},
                     response_metadata={"model_name": "fixture-coder"})


def _decision_reply(n, criterion_id):
    return _reply("StageOutcomeDecision", {"verdict": "APPROVED", "summary": "checked", "findings": [],
                  "criteria": [{"id": criterion_id, "verdict": "APPROVED", "reason": "Checked against integrated work"}]}, n)


def _record_reply(body, worktree):
    accepted = body["stageOutcomeCheck"]["subject"]["scope"]["priorPlan"]["acceptance"][0]
    path = body["verify"]["requiredArtifacts"][0]
    return _reply("record_observations", {"requirement": accepted["id"], "observations": [{
        "sentences": [1], "situation": "the finished work", "result": "the file is there", "kind": "untested",
        "path": path, "quote": git(worktree, "show", f"HEAD:{path}")}]}, 0)


COMPARED = _reply("Comparison", {"outcome": "agrees", "sentence": 1, "demanded": "the file"}, 9)


def run_outcome_agent(path, replies):
    from verifier import __main__ as entrypoint
    model = _DecisionModel(messages=iter(replies))
    code = entrypoint.main(in_path=str(path), termination_message_path=str(path.with_name("termination-log")),
                           build_model=lambda env: model)
    return code, model.requests, json.loads(path.with_name("out.json").read_text())


def test_outcome_repairs_one_changed_criterion_with_its_exact_error(outcome_input):
    path, worktree, body = outcome_input
    code, requests, out = run_outcome_agent(path, [_record_reply(body, worktree), _decision_reply(1, "1"), _decision_reply(2, "both"), COMPARED])
    assert code == 0 and len(requests) == 4
    repair = requests[2][-1]
    assert isinstance(repair, ToolMessage)
    assert 'missing ["both"]' in repair.content and 'unexpected ["1"]' in repair.content
    assert out["stageOutcomeCheck"]["criteria"][0]["id"] == "both" and out["verdict"]["verdict"] == "APPROVED"
    assert out["usage"]["inputTokens"] == 44 and out["usage"]["outputTokens"] == 20 and out["usage"]["costUnknown"] is False


def test_outcome_decision_waits_for_the_records(outcome_input):
    path, worktree, body = outcome_input
    code, requests, out = run_outcome_agent(path, [
        _decision_reply(1, "both"), _decision_reply(2, "both"), _record_reply(body, worktree), _decision_reply(3, "both"), COMPARED])
    assert code == 0 and out["verdict"]["verdict"] == "APPROVED"
    for refused in (requests[1][-1], requests[2][-1]):
        assert "The final call comes after the records." in refused.content and "requirement both" in refused.content
    # The contract is the system prompt. The subject is sent once, with the first requirement after it.
    system, subject, asked = requests[0]
    assert system.content.startswith("You are the independent checker") and "Pinned Stage outcome subject" not in system.content
    assert shown_evidence(subject.content) and asked.content.startswith("Record what you observe for requirement both")
    # The comparison starts afresh: it has no tools and sees nothing of the work.
    compared = requests[-1]
    assert len(compared) == 2 and "Pinned Stage outcome subject" not in compared[1].content and "the file is there" in compared[1].content


def test_outcome_fails_closed_after_one_repair(outcome_input):
    path, worktree, body = outcome_input
    code, requests, out = run_outcome_agent(path, [_record_reply(body, worktree), _decision_reply(1, "1"), _decision_reply(2, "criterion-1"), _decision_reply(3, "both")])
    assert code == 1 and len(requests) == 3
    assert out["terminalReason"] == "invalid_output" and "stageOutcomeCheck" not in out
    assert out["reason"].startswith("stage-outcome-check: Stage outcome decision stayed invalid after one repair")
    assert 'unexpected ["criterion-1"]' in out["reason"]
    assert out["usage"]["inputTokens"] == 33 and out["usage"]["outputTokens"] == 15


def test_explicit_no_work_requires_separate_independent_judgment(outcome_input):
    # Worker-only shape mutation: it supplies no authoritative admission/input
    # digest or Stage acceptance; the backend must authenticate exact stored input.
    path, worktree, body = outcome_input
    subject = body["stageOutcomeCheck"]["subject"]
    add_no_work_evidence(subject, worktree)
    path.write_text(json.dumps(body))
    assert run_outcome(path, body) == 1
    assert "missing noWork" in json.loads(path.with_name("out.json").read_text())["reason"]
    assert run_outcome(path, body, mutate=lambda d: d.update(noWork={"verdict": "BLOCKED", "reason": "The empty child list cannot prove this outcome"})) == 0
    out = json.loads(path.with_name("out.json").read_text())
    assert out["verdict"]["verdict"] == "BLOCKED" and out["stageOutcomeCheck"]["noWork"]["verdict"] == "BLOCKED"
    assert run_outcome(path, body, mutate=lambda d: d.update(noWork={"verdict": "APPROVED", "reason": "Independently checked the authored rationale and committed evidence"})) == 0
    out = json.loads(path.with_name("out.json").read_text())
    assert out["stageOutcomeCheck"]["noWork"]["verdict"] == "APPROVED" and out["verdict"]["verdict"] == "APPROVED"


def test_stage_outcome_agent_keeps_read_only_tools_and_criterion_response_model(monkeypatch):
    from verifier import agent
    from verifier.stage_outcome_check import StageOutcomeDecision
    monkeypatch.setattr(agent, "create_agent", lambda *a, **k: k)
    configured = agent.build_agent_for_role(object(), "verifier", level="stage")
    assert [tool.name for tool in configured["tools"]] == ["git_read", "run_gate_command"]
    assert configured["response_format"].schema is StageOutcomeDecision


@pytest.mark.parametrize("fault", ["valid", "swapped", "reused-check", "loser-job", "wrong-winner", "insufficient", "missing", "wrong-project", "wrong-revision", "output", "threshold"])
def test_tidepool_outcome_requires_every_settled_independent_vote(monkeypatch, fault):
    from verifier import stage_outcome_check as worker

    project = {"kind": "Project", "name": "sample", "uid": "project"}
    parent = {"name": "stage", "uid": "stage-uid", "revision": 3, "planDigest": "a" * 64}
    reducer = {"kind": "Task", "name": "reduce", "uid": "r"}
    subject = {"namespace": "fixture", "stage": {"name": "stage", "uid": "stage-uid"},
               "scope": {"projectRef": project, "priorPlan": {"revision": 3, "digest": "a" * 64, "childrenManifest": {"path": "children.json"}}}}
    minimum = 3 if fault == "insufficient" else 0 if fault == "threshold" else 2
    pool = {"n": 2, "reduce": {"strategy": "quorum", "minSuccess": minimum}}
    blobs = {"children.json": {"children": [{"childKey": "work", "spec": {"tidepool": pool}}]}}
    votes = []
    for i, uid in enumerate(["a", "z"]):
        task = {"kind": "Task", "name": "task-" + uid, "uid": uid}
        key = "tidepool-" + hashlib.sha256(b"work").hexdigest()[:48] + "-" + str(i)
        check_id, check_job, executor_job = "id-" + uid, "check-" + uid, "exec-" + uid
        settlement = {"path": "check-settlement.json", "sourceUID": uid, "executionID": check_id}
        output = {"path": "out.json", "sourceUID": uid, "executionID": check_id}
        votes.append({"task": task, "settlement": settlement, "executorJobUID": executor_job, "checkJobUID": check_job, "verdict": "APPROVED", "childKey": key})
        check = {"parent": {**parent, "childKey": key}, "id": check_id, "ownerUID": uid, "jobUID": check_job, "executorJobUID": executor_job,
                 "settled": True, "settledCostCents": 17, "state": "Completed", "output": output}
        blobs[uid, "check-settlement.json"] = {"version": 1, "namespace": "fixture", "task": task, "project": project, "execution": check}
        blobs[uid, "out.json"] = {"taskUID": uid, "attemptID": check_id, "terminalReason": "completed", "exitCode": 0,
                                   "stageTaskCheck": {"jobUID": check_job, "executorJobUID": executor_job}, "verdict": {"verdict": "APPROVED"}}
    decision = {"winner": votes[0]["task"], "votes": votes, "reducer": reducer, "reducerKey": "work"}
    record = {"task": votes[0]["task"], "tidepool": decision, "verification": {"id": "id-a", "jobUID": "check-a"}, "execution": {"jobUID": "exec-a"}}
    if fault == "swapped":
        votes[1]["settlement"] = votes[0]["settlement"]
    if fault == "reused-check":
        votes[1]["checkJobUID"] = votes[0]["checkJobUID"]
    if fault == "wrong-winner":
        decision["winner"] = votes[1]["task"]
    if fault == "missing":
        votes.pop()
    if fault == "wrong-project":
        blobs["z", "check-settlement.json"]["project"] = {}
    if fault == "wrong-revision":
        blobs["z", "check-settlement.json"]["execution"]["parent"]["revision"] = 2
    if fault == "output":
        blobs["z", "out.json"]["verdict"]["verdict"] = "BLOCKED"
    monkeypatch.setattr(worker, "_child_blob", lambda _, ref, budget: blobs[(ref["sourceUID"], ref["path"]) if "sourceUID" in ref else ref["path"]])
    monkeypatch.setattr(worker, "_retained_child_reference", lambda *_: None)
    args = (None, subject, record, "check-z" if fault == "loser-job" else "stage-verifier", {"tasks": 1, "uids": {"a"}})
    if fault == "valid":
        worker._tidepool_evidence(*args)
        assert args[-1] == {"tasks": 3, "uids": {"a", "z", "r"}}
    else:
        with pytest.raises(worker.CheckError):
            worker._tidepool_evidence(*args)


def test_tidepool_reads_native_go_receipts(tmp_path):
    from verifier import stage_outcome_check as worker

    fixture = _repo_root() / "internal/stage/testdata/tidepool-outcome"
    subject = json.loads((fixture / "subject.json").read_text())
    with tarfile.open(fixture / "repo.tar.gz") as archive:
        archive.extractall(tmp_path, filter="data")
    worktree = tmp_path / "worktree"
    subprocess.run(["git", "--git-dir=" + str(tmp_path / "repo.git"), "worktree", "add", "--detach", str(worktree),
                    subject["baseCommit"]], check=True, capture_output=True, timeout=30)
    children = worker._child_evidence(worktree, subject, "independent-stage-check")
    assert len(children) == 2
    decision = next(c["acceptance"]["tidepool"] for c in children if "tidepool" in c["acceptance"])
    dependent = next(c["executorInput"] for c in children if "tidepool" not in c["acceptance"])
    assert dependent["prerequisites"][0]["prerequisite"]["target"] == decision["reducer"]
    assert dependent["prerequisites"][0]["winner"] == decision["winner"]
    loser = next(v for v in decision["votes"] if v["task"] != decision["winner"])
    with pytest.raises(worker.CheckError, match="distinct independent Jobs"):
        worker._child_evidence(worktree, subject, loser["checkJobUID"])


REPLACEMENT_ANCHOR_CASES = json.loads((_repo_root() / "pkg/dispatch/testdata/stage_replacement_anchor_cases.json").read_text())


@pytest.mark.parametrize("case", REPLACEMENT_ANCHOR_CASES, ids=[c["case"] for c in REPLACEMENT_ANCHOR_CASES])
def test_replacement_anchor_decides_each_go_emitted_case_alike(outcome_input, case):
    from verifier.stage_outcome_check import CheckError, _replacement_anchor
    _, worktree, body = outcome_input
    base = body["stageOutcomeCheck"]["subject"]["baseCommit"]
    uid = body["stageOutcomeCheck"]["subject"]["scope"]["projectRef"]["uid"]
    tree = git(worktree, "rev-parse", base + "^{tree}")
    replacement = git(worktree, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
                      "commit-tree", tree, "-p", base, "-m", "Reviewed replacement")
    commit = {"base": base, "replacement": replacement}
    for ref in case["refs"]:
        project = uid if ref["project"] == "current" else "other-project"
        name = f"refs/tide/rescope-proposals/{hashlib.sha256(project.encode()).hexdigest()}/{replacement}"
        if ref.get("symbolic"):
            git(worktree, "update-ref", "refs/heads/indirect-proposal", commit[ref["target"]])
            git(worktree, "symbolic-ref", name, "refs/heads/indirect-proposal")
        else:
            git(worktree, "update-ref", name, commit[ref["target"]])
    try:
        _replacement_anchor(str(worktree), uid, replacement, commit[case["tip"]])
        accepted = True
    except CheckError:
        accepted = False
    assert accepted == case["accepted"]


def commit_record(worktree, name, record):
    """Commit one JSON record outside the branch, as Go retains its receipts."""
    raw = json.dumps(record, ensure_ascii=False).encode()
    run = lambda *args, data=None: subprocess.run(["git", "-C", str(worktree), *args], input=data, check=True, capture_output=True, timeout=30).stdout.decode().strip()
    blob = run("hash-object", "-w", "--stdin", data=raw)
    tree = run("mktree", data=f"100644 blob {blob}\t{name}\n".encode())
    commit = run("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit-tree", tree, "-m", "record")
    return {"path": name, "commit": commit, "sha256": hashlib.sha256(raw).hexdigest()}


def retain_check(worktree, uid, verification, findings):
    """Retain the output of the check that accepted a Task, as Go does."""
    out = {"taskUID": uid, "attemptID": verification["id"], "verdict": {"verdict": verification["verdict"], "summary": "", "findings": findings}}
    owner, attempt = (hashlib.sha256(text.encode()).hexdigest() for text in (uid, verification["id"]))
    git(worktree, "update-ref", f"refs/tide/task-check-outputs/{owner}/{attempt}", commit_record(worktree, "out.json", out)["commit"])


@pytest.mark.parametrize("fault", ["", "missing", "another Task", "another check", "another verdict"])
def test_outcome_compares_what_the_checks_of_its_children_let_pass(outcome_input, fault):
    # Incident: a Task's check found the defect, called it advisory and approved. The Task's
    # acceptance only keeps the verdict, so the Stage's check never heard of the finding.
    path, worktree, body = outcome_input
    child = body["stageOutcomeCheck"]["subject"]["children"][0]
    from verifier.stage_outcome_check import _committed_bytes
    verification = json.loads(_committed_bytes(str(worktree), child["acceptance"]))["verification"]
    uid = child["binding"]["Scope"]["uid"]
    owner, attempt = (hashlib.sha256(text.encode()).hexdigest() for text in (uid, verification["id"]))
    name = f"refs/tide/task-check-outputs/{owner}/{attempt}"
    harmless = {"dimension": "fidelity", "severity": "advisory", "confidence": "medium", "evidence": "The first file ends without a line break."}
    if fault == "missing":
        git(worktree, "update-ref", "-d", name)
    else:
        out = {"taskUID": "foreign" if fault == "another Task" else uid, "attemptID": "foreign" if fault == "another check" else verification["id"],
               "verdict": {"verdict": "BLOCKED" if fault == "another verdict" else verification["verdict"], "findings": [
                   harmless, {**harmless, "dimension": "insufficient-verification", "evidence": "Only reading the code shows it."}]}}
        git(worktree, "update-ref", name, commit_record(worktree, "out.json", out)["commit"])
    asked, prompts = [], []

    def infer(model, prompt, **kwargs):
        if kwargs["role"] != "compare":
            prompts.append(prompt)
            observe_everything(kwargs["checklist"])
            return json.dumps({"verdict": "APPROVED", "criteria": [{"id": "both", "verdict": "APPROVED", "reason": "fine"}]})
        asked.append(prompt)
        if "Somebody claims" in prompt:
            return '{"holds": true}'
        return json.dumps({"outcome": "conflicts" if "line break" in prompt else "agrees", "sentence": 1, "demanded": "a line break"})

    from verifier import __main__ as entrypoint
    code = entrypoint.main(in_path=str(path), termination_message_path=str(path.with_name("termination-log")), build_model=lambda env: object(), run_agent_fn=infer)
    out = json.loads(path.with_name("out.json").read_text())
    if fault:
        assert code == 1 and prompts == [] and "stageOutcomeCheck" not in out
        return
    assert code == 0 and out["verdict"]["verdict"] == "REPAIRABLE" and "line break" in out["verdict"]["findings"][0]["evidence"]
    assert out["stageOutcomeCheck"]["criteria"][0]["verdict"] == "REPAIRABLE"
    assert harmless["evidence"] in prompts[0] and not any("Only reading the code" in question for question in asked)


def grow_children(worktree, subject, count, instructions):
    """Give the Stage count accepted Tasks that each had these instructions."""
    from verifier.stage_outcome_check import _committed_bytes
    template = subject["children"][0]
    accepted = json.loads(_committed_bytes(str(worktree), template["acceptance"]))
    original = json.loads(_committed_bytes(str(worktree), accepted["execution"]["input"]))
    subject["children"] = []
    for n in range(count):
        child, record, given = (json.loads(json.dumps(value)) for value in (template, accepted, original))
        scope = {"kind": "Task", "name": f"task-{n}", "uid": f"task-uid-{n}"}
        execution = record["execution"]
        given.update(task=scope, prompt=f"Task {n} begins here.\n" + instructions)
        execution["input"] = {**commit_record(worktree, "task-input.json", given), "sourceUID": scope["uid"]}
        execution["id"] = f"{execution['id'][:-3]}{n:03d}"
        execution["parent"]["childKey"] = child["binding"]["ChildKey"] = f"child-{n}"
        record["task"] = child["binding"]["Scope"] = scope
        child["acceptance"] = {**commit_record(worktree, "acceptance.json", record), "sourceUID": scope["uid"], "executionID": execution["id"]}
        retain_check(worktree, scope["uid"], record["verification"], [])
        subject["children"].append(child)


def shown_evidence(prompt):
    return json.loads(prompt.split("\nPinned Stage outcome subject:\n", 1)[1])["acceptedChildEvidence"]


# Incident: a Stage whose Tasks had long instructions was planned, approved, executed
# and accepted Task by Task, and then its own check refused to read the records.
@pytest.mark.parametrize("count, size, line", [
    (2, 43314, 'if a < b && c > "d" { keep("e") }\n'),
    (1, 65000, '"\n'),  # one record alone is above 128 KiB
    (16, 65000, 'if a < b && c > "d" { keep("e") }\n'),
])
def test_outcome_worker_reads_every_record_of_a_large_plan(outcome_input, count, size, line):
    from verifier.stage_outcome_check import MODEL_EVIDENCE_LIMIT
    path, worktree, body = outcome_input
    instructions = (line * (size // len(line) + 1))[:size]
    grow_children(worktree, body["stageOutcomeCheck"]["subject"], count, instructions)
    path.write_text(json.dumps(body))
    prompts = []
    assert run_outcome(path, body, prompts=prompts) == 0
    out = json.loads(path.with_name("out.json").read_text())
    assert out["verdict"]["verdict"] == "APPROVED" and out["stageOutcomeCheck"]["subject"] == body["stageOutcomeCheck"]["subject"]
    shown = shown_evidence(prompts[0])
    assert len(json.dumps(shown, ensure_ascii=False).encode()) <= MODEL_EVIDENCE_LIMIT
    assert [item["acceptanceRef"] for item in shown] == [child["acceptance"] for child in body["stageOutcomeCheck"]["subject"]["children"]]
    for n, item in enumerate(shown):
        text = item["executorInput"]["prompt"]
        whole = f"Task {n} begins here.\n" + instructions
        if isinstance(text, dict):
            assert whole.startswith(text["start"]) and text["start"].startswith(f"Task {n} begins here.")
            assert text["shortenedFrom"] == len(whole.encode()) and text["sha256"] == hashlib.sha256(whole.encode()).hexdigest()
            assert "shortenedFrom" in prompts[0].split("\nPinned Stage outcome subject:\n", 1)[0]
        else:
            assert text == whole


def test_outcome_model_reads_a_small_plan_whole(outcome_input):
    path, worktree, body = outcome_input
    prompts = []
    assert run_outcome(path, body, prompts=prompts) == 0
    from verifier.stage_outcome_check import _child_evidence
    evidence = _child_evidence(str(worktree), body["stageOutcomeCheck"]["subject"], "independent-outcome-job-uid")
    assert shown_evidence(prompts[0]) == evidence and "shortenedFrom" not in prompts[0]


@pytest.mark.parametrize("limit", [30000, 12000, 6000, 2000])
def test_outcome_model_keeps_nested_results_in_a_brief_view(nested_outcome_input, limit):
    from verifier.stage_outcome_check import _child_evidence, _model_evidence, _size
    _, worktree, body = nested_outcome_input
    evidence = _child_evidence(str(worktree), body["stageOutcomeCheck"]["subject"], "independent-nested-outcome-job-uid")
    assert _size(evidence) > limit
    shown = _model_evidence(evidence, limit)
    assert _size(shown) <= limit and [item["acceptanceRef"] for item in shown] == [item["acceptanceRef"] for item in evidence]
    if limit >= 6000:
        for item, whole in zip(shown, evidence):
            checked = whole["output"]["stageOutcomeCheck"]
            assert item["result"]["verdict"] == whole["output"]["verdict"]
            for key in ("checkedCommit", "commands", "integrationGateResult", "criteria", "noWork"):
                assert item["result"].get(key) == checked.get(key)
            assert item["goal"] == whole["outcomeInput"]["subject"]["scope"]["goal"]


def test_outcome_model_gives_up_descendants_before_a_nested_result(nested_outcome_input):
    from verifier.stage_outcome_check import _child_evidence, _model_evidence, _size
    _, worktree, body = nested_outcome_input
    evidence = _child_evidence(str(worktree), body["stageOutcomeCheck"]["subject"], "independent-nested-outcome-job-uid")
    evidence[0]["acceptedChildEvidence"] *= 60
    below = len(evidence[0]["acceptedChildEvidence"])
    shown = _model_evidence(evidence, 24000)
    assert _size(shown) <= 24000 and shown[0]["acceptedChildEvidence"] == {"notShown": below}
    assert shown[0]["result"]["criteria"] == evidence[0]["output"]["stageOutcomeCheck"]["criteria"]
