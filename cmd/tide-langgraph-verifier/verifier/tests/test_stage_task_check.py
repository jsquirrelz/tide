import hashlib
import json
import subprocess

import httpx
import pytest

from verifier.tests.conftest import agreeing


def git(worktree, *args):
    return subprocess.run(
        ["git", "-C", str(worktree), *args],
        check=True, capture_output=True, text=True, timeout=30,
    ).stdout.strip()


@pytest.fixture
def check_input(tmp_path, fixture_worktree, envelope_in_dict, monkeypatch):
    git(fixture_worktree, "checkout", "--detach", "HEAD")
    git(fixture_worktree, "commit", "--allow-empty", "-m", "check fixture parent")
    checkpoint = git(fixture_worktree, "rev-parse", "HEAD")
    tracked = git(fixture_worktree, "ls-tree", "--name-only", "HEAD").splitlines()[0]
    check_id = "tide-stage-check-" + "a" * 40
    git(fixture_worktree, "update-ref", "refs/tide/task-checkpoints/" + check_id, checkpoint)
    body = envelope_in_dict(
        role="verifier", level="task", prompt="Verify the exact checkpoint",
        attemptID=check_id, loopRunID="task-uid",
        verify={"commands": [f"test -f {tracked}"], "requiredArtifacts": [tracked]},
        stageTaskCheck={
            "version": 1, "id": check_id,
            "executorID": "tide-stage-task-" + "b" * 40,
            "executorJobUID": "executor-job-uid", "inputDigest": "c" * 64,
            "baseCommit": checkpoint, "candidateCommit": checkpoint,
        },
    )
    body["loopRunID"] = body["taskUID"]
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(body))
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_CHECK_JOB_UID", "checker-job-uid")
    return in_path, fixture_worktree, body


def run_check(in_path):
    from verifier import __main__ as entrypoint

    def infer(model, prompt, **kwargs):
        kwargs["usage_sink"].update(input_tokens=7, output_tokens=3, iterations=1)
        return '{"verdict":"APPROVED","summary":"checked","findings":[]}'

    return entrypoint.main(
        in_path=str(in_path), termination_message_path=str(in_path.with_name("termination-log")),
        build_model=lambda env: object(), run_agent_fn=agreeing(infer),
    )


def test_stage_check_captures_exact_checkpoint_commands_and_artifact_bytes(check_input):
    in_path, worktree, body = check_input
    assert run_check(in_path) == 0
    out = json.loads(in_path.with_name("out.json").read_text())
    result = out["stageTaskCheck"]
    assert result["checkedCommit"] == body["stageTaskCheck"]["baseCommit"]
    assert result["commands"] == [{"command": body["verify"]["commands"][0], "exitCode": 0}]
    artifact = body["verify"]["requiredArtifacts"][0]
    assert result["artifacts"] == [{
        "path": artifact, "sha256": hashlib.sha256((worktree / artifact).read_bytes()).hexdigest(),
    }]
    assert result["jobUID"] == "checker-job-uid"
    assert result["inputDigest"] == body["stageTaskCheck"]["inputDigest"]
    assert out["git"]["headSHA"] == result["checkedCommit"]
    assert out["taskUID"] == body["taskUID"] and out["attemptID"] == body["attemptID"]
    assert out["verdict"]["verdict"] == "APPROVED"
    stub = json.loads(in_path.with_name("termination-log").read_text())
    assert out["usage"] == stub["usage"] and out["usage"]["inputTokens"] == 7


@pytest.mark.parametrize("quality_exit", [0, 9])
def test_m2_k5_both_declared_commands_survive_a_single_tool_read(check_input, quality_exit, monkeypatch):
    """The disputed K5 finding concerned command two. A tool read cannot replace the command ledger."""
    from verifier import __main__ as entrypoint, tools

    path, _, body = check_input
    commands = ["echo first-check", f"echo second-check; exit {quality_exit}"]
    monkeypatch.setenv(tools.GATE_COMMAND_ENV, "")
    body["verify"].update(gateCommand=commands[0], commands=commands)
    path.write_text(json.dumps(body))
    reads = []

    def read_once(model, prompt, **kwargs):
        reads.append(tools.run_gate_command.invoke({"ordinal": 1}))
        return '{"verdict":"APPROVED","summary":"read the gate once","findings":[]}'

    assert entrypoint.main(
        in_path=str(path), termination_message_path=str(path.with_name("termination-log")),
        build_model=lambda env: object(), run_agent_fn=agreeing(read_once),
    ) == 0
    assert len(reads) == 1 and "first-check" in reads[0]
    out = json.loads(path.with_name("out.json").read_text())
    results = out["stageTaskCheck"]["commands"]
    assert [(r["command"], r["exitCode"]) for r in results] == [(commands[0], 0), (commands[1], quality_exit)]
    assert out["verdict"]["verdict"] == ("REPAIRABLE" if quality_exit else "APPROVED")
    if quality_exit:
        assert "second-check" in results[1]["outputTail"]


@pytest.mark.parametrize("failed", ["verification", "integration"])
def test_failed_independent_command_dominates_approval(check_input, failed):
    in_path, _, body = check_input
    if failed == "verification":
        body["verify"]["commands"] = ["exit 9"]
    else:
        body["stageTaskCheck"]["integrationGate"] = "exit 7"
    in_path.write_text(json.dumps(body))
    assert run_check(in_path) == 0
    out = json.loads(in_path.with_name("out.json").read_text())
    assert out["verdict"]["verdict"] == "REPAIRABLE"
    result = out["stageTaskCheck"]
    if failed == "verification":
        assert result["commands"] == [{"command": "exit 9", "exitCode": 9, "outputTail": "exit_code=9\nstdout:\n\nstderr:"}]
    else:
        assert result["integrationGateResult"] == {"command": "exit 7", "exitCode": 7, "outputTail": "exit_code=7\nstdout:\n\nstderr:"}
        assert result["commands"][0]["exitCode"] == 0


@pytest.mark.parametrize("mutation", [
    "empty commands", "too many commands", "bad artifact path", "missing artifact",
    "duplicate artifact", "dirty checkout", "ignored content", "attached checkpoint",
    "wrong parents", "missing retained checkpoint", "changed retained checkpoint",
    "wrong attempt", "wrong run", "reused Job", "missing Job", "digest", "version",
    "extra context", "executor role", "empty integration gate", "symlink artifact",
])
def test_stage_check_rejects_missing_or_conflicting_evidence_before_inference(check_input, monkeypatch, mutation):
    from verifier import __main__ as entrypoint

    in_path, worktree, body = check_input
    context = body["stageTaskCheck"]
    if mutation == "empty commands":
        body["verify"]["commands"] = []
    elif mutation == "too many commands":
        body["verify"]["commands"] *= 18
    elif mutation == "bad artifact path":
        body["verify"]["requiredArtifacts"] = ["../escape"]
    elif mutation == "missing artifact":
        body["verify"]["requiredArtifacts"] = ["missing.txt"]
    elif mutation == "duplicate artifact":
        body["verify"]["requiredArtifacts"] *= 2
    elif mutation == "dirty checkout":
        (worktree / body["verify"]["requiredArtifacts"][0]).write_text("uncommitted")
    elif mutation == "ignored content":
        (worktree / "ignored.txt").write_text("unqualified")
        (worktree / ".git" / "info" / "exclude").write_text("ignored.txt\n")
    elif mutation == "attached checkpoint":
        git(worktree, "checkout", "-b", "mutable-check")
    elif mutation == "wrong parents":
        context["candidateCommit"] = git(worktree, "rev-parse", "HEAD~1")
    elif mutation == "missing retained checkpoint":
        git(worktree, "update-ref", "-d", "refs/tide/task-checkpoints/" + context["id"])
    elif mutation == "changed retained checkpoint":
        git(worktree, "update-ref", "refs/tide/task-checkpoints/" + context["id"], "HEAD~1")
    elif mutation == "wrong attempt":
        body["attemptID"] = "wrong"
    elif mutation == "wrong run":
        body["loopRunID"] = "wrong"
    elif mutation == "reused Job":
        monkeypatch.setenv("TIDE_CHECK_JOB_UID", context["executorJobUID"])
    elif mutation == "missing Job":
        monkeypatch.delenv("TIDE_CHECK_JOB_UID")
    elif mutation == "digest":
        context["inputDigest"] = "wrong"
    elif mutation == "version":
        context["version"] = True
    elif mutation == "extra context":
        context["claimedApproved"] = True
    elif mutation == "executor role":
        body["role"] = "executor"
    elif mutation == "empty integration gate":
        context["integrationGate"] = " "
    elif mutation == "symlink artifact":
        (worktree / "link.txt").symlink_to(body["verify"]["requiredArtifacts"][0])
        git(worktree, "add", "link.txt")
        git(worktree, "commit", "-m", "symlink fixture")
        checkpoint = git(worktree, "rev-parse", "HEAD")
        context["baseCommit"] = context["candidateCommit"] = checkpoint
        git(worktree, "update-ref", "refs/tide/task-checkpoints/" + context["id"], checkpoint)
        body["verify"]["requiredArtifacts"] = ["link.txt"]
    in_path.write_text(json.dumps(body))

    def infer(env):
        pytest.fail("invalid check reached inference")

    assert entrypoint.main(in_path=str(in_path), termination_message_path=str(in_path.with_name("termination-log")), build_model=infer) == 1
    out = json.loads(in_path.with_name("out.json").read_text())
    assert out["terminalReason"] == "tool_failure" and "stageTaskCheck" not in out
    assert out["taskUID"] == body["taskUID"] and out["attemptID"] == body["attemptID"]
    assert "usage" not in out


def test_checkpoint_changed_after_inference_preserves_usage_and_rejects_result(check_input):
    from verifier import __main__ as entrypoint

    in_path, worktree, _ = check_input

    def infer(model, prompt, **kwargs):
        kwargs["usage_sink"].update(input_tokens=11, output_tokens=3, iterations=1)
        git(worktree, "checkout", "--detach", "HEAD~1")
        return '{"verdict":"APPROVED","summary":"claimed","findings":[]}'

    assert entrypoint.main(in_path=str(in_path), termination_message_path=str(in_path.with_name("termination-log")), build_model=lambda env: object(), run_agent_fn=agreeing(infer)) == 1
    out = json.loads(in_path.with_name("out.json").read_text())
    stub = json.loads(in_path.with_name("termination-log").read_text())
    assert "stageTaskCheck" not in out and out["terminalReason"] == "tool_failure"
    assert out["usage"] == stub["usage"] and out["usage"]["inputTokens"] == 11


@pytest.mark.parametrize("failure", ["connection", "timeout", "disconnected", "deadline", "repeats itself", "no answer", "ordinary", "local", "changed", "changed and stopped"])
def test_transport_failure_requires_intact_checkpoint_and_typed_cause(check_input, failure):
    from verifier import __main__ as entrypoint, agent, run_budget, stage_task_check

    in_path, worktree, body = check_input

    def infer(model, prompt, **kwargs):
        kwargs["usage_sink"].update(input_tokens=3, output_tokens=2, iterations=1)
        assert agent.round_limit() == agent.MIN_CHECK_ROUNDS
        if failure.startswith("changed"):
            (worktree / "unexpected").write_text("changed")
        if failure in ("repeats itself", "changed and stopped"):
            # Incident: a checker made the same refused call three times. The work was not
            # at fault, and its whole revision was lost.
            raise agent.RepeatedToolError("GateDecision", "Error: The final call comes after the records.", 3)
        if failure == "no answer":
            raise stage_task_check.CheckError("no answer to a comparison after 3 attempts")
        if failure == "ordinary":
            raise RuntimeError("httpx.ConnectError: timeout")
        if failure == "timeout":
            raise httpx.ReadTimeout("timeout")
        if failure == "deadline":
            # The check's own time ended its last request. Nothing judged the work.
            raise run_budget.DeadlineReached("used 900 of its 900 seconds")
        if failure == "disconnected":
            # The relay aborts its downstream connection when the upstream round trip fails.
            raise RuntimeError("inference failed") from httpx.RemoteProtocolError("Server disconnected without sending a response.")
        if failure == "local":
            raise RuntimeError("inference failed") from httpx.LocalProtocolError("illegal request")
        raise RuntimeError("inference failed") from httpx.ConnectError("connection unavailable")

    assert entrypoint.main(
        in_path=str(in_path), termination_message_path=str(in_path.with_name("termination-log")),
        build_model=lambda env: object(), run_agent_fn=infer,
    ) == 1
    out = json.loads(in_path.with_name("out.json").read_text())
    assert out["terminalReason"] == "tool_failure" and out["usage"]["inputTokens"] == 3
    assert out["attemptID"] == body["attemptID"] and "verdict" not in out
    if failure in ("changed", "changed and stopped", "ordinary", "local"):
        assert "stageTaskCheck" not in out
    else:
        stub = json.loads(in_path.with_name("termination-log").read_text())
        assert out["usage"] == stub["usage"]
        assert out["usage"]["costUnknown"] is True
        assert out["stageTaskCheck"] == dict(
            body["stageTaskCheck"], jobUID="checker-job-uid", checkedCommit=body["stageTaskCheck"]["candidateCommit"],
            infrastructureFailure="checker_stopped" if failure in ("repeats itself", "no answer") else "inference_transport", commands=[], artifacts=[],
        )
        assert ("same error 3 times" if failure == "repeats itself" else "no answer to a comparison" if failure == "no answer" else "inference transport failed") in out["reason"]


def test_native_kind_wire_is_shared_with_go(tmp_path):
    from verifier.tests.conftest import _repo_root
    from verifier import envelope, stage_task_check

    cases = json.loads((_repo_root() / "pkg/dispatch/testdata/stage_task_check_wire.json").read_text())
    for name, fixture in cases.items():
        in_path = tmp_path / (name + "-in.json")
        in_path.write_text(json.dumps(fixture["input"]))
        source = envelope.read_envelope_in(in_path)
        result = fixture["output"]["stageTaskCheck"]
        assert all(result[key] == value for key, value in source.raw["stageTaskCheck"].items())
        out_path = tmp_path / (name + "-out.json")
        envelope.write_envelope_out(out_path, exit_code=0, result="wire proof", stage_task_check=result)
        assert json.loads(out_path.read_text())["stageTaskCheck"] == result
    # Why a command failed is on the wire, and only that.
    failed = cases["negative"]["output"]["stageTaskCheck"]["integrationGateResult"]
    assert stage_task_check.command_result("exit 7", 7, "exit_code=7\nstdout:\n\nstderr:\n") == failed
    assert stage_task_check.command_result("true", 0, "exit_code=0\nstdout:\nfine\nstderr:\n") == {"command": "true", "exitCode": 0}
    assert stage_task_check.command_result("x", 1, "é" * 5000 + "why")["outputTail"].endswith("éwhy")


def test_bound_invocations_include_integration_without_requiring_command_echo(check_input, monkeypatch):
    from verifier import __main__ as entrypoint, tools, observations as obs

    path, _, body = check_input
    commands = ["wrapper -- " + name for name in ("check", "test", "build", "lint")]
    body["verify"]["commands"] = commands
    body["stageTaskCheck"].update(commandDigests=[hashlib.sha256(c.encode()).hexdigest() for c in commands],
                                  integrationGate=commands[1])
    body["prompt"] = "Check.\nTask instructions:\nRun " + ", ".join(commands) + "."
    path.write_text(json.dumps(body))
    executed, readings, questions = [], [], []

    def run(approved, _workspace):
        executed.extend(approved)
        return [(c, 0, "exit_code=0\nstdout:\npassed\nstderr:") for c in approved]

    def infer(_model, prompt, **kwargs):
        kwargs["usage_sink"].update(input_tokens=0, output_tokens=0, iterations=1, usage_complete=True)
        if kwargs.get("role") == "compare":
            questions.append(prompt)
            return '{"outcome":"agrees","sentence":1,"demanded":"run the commands"}'
        checklist = kwargs["checklist"]
        checklist.list([checklist.written])
        item = next(iter(checklist.requirements.values()))
        for n in range(1, 6):
            readings.append(tools.run_gate_command.invoke({"ordinal": n}))
            checklist.record(item.id, [obs.Observation(sentences=[1], kind="invocation", ordinal=n, quote=f"gate {n}",
                                                       situation="run", result="model text must not supply this fact")])
        assert "Nothing ran" in tools.run_gate_command.invoke({"command": commands[1]})
        return '{"verdict":"APPROVED","summary":"checked","findings":[]}'

    monkeypatch.setattr(entrypoint, "_run_commands_out_of_band", run)
    assert entrypoint.main(in_path=str(path), termination_message_path=str(path.with_name("termination-log")),
                           build_model=lambda env: object(), run_agent_fn=infer) == 0
    out = json.loads(path.with_name("out.json").read_text())
    assert executed == [commands[1], *commands]
    result = out["stageTaskCheck"]
    records = result["commands"] + [result["integrationGateResult"]]
    evidence = result["requirements"][0]["observations"]
    assert len(questions) == len(readings) == len(evidence) == 5
    for i, (record, reading, observed) in enumerate(zip(records, readings, evidence, strict=True), 1):
        assert record["ordinal"] == observed["ordinal"] == i
        assert "receipt=" + record["receiptSHA256"] == observed["quote"]
        assert observed["quote"] in reading and "wrapper" not in reading
        assert all(observed["quote"] in question for question in questions)
        assert any("observation cites gate " + str(i) + " " in question for question in questions)
        assert observed["kind"] == "invocation" and observed["outcome"] == "agrees"
        assert "model text" not in observed["result"]
    assert "integration" in readings[4]
