import json
from datetime import datetime, timezone

import pytest



def proposal():
    return {
        "version": 1,
        "planningMarkdown": "# Deliver the outcome",
        "acceptance": [{"id": "done", "description": "The output passes its check"}],
        "manifest": {
            "manifestVersion": 1,
            "childMode": "tasks",
            "children": [
                {
                    "childKey": "work",
                    "spec": {
                        "promptPath": "prompts/work.md",
                        "filesTouched": ["out.txt"],
                        "declaredOutputPaths": ["out.txt"],
                    },
                }
            ],
        },
        "taskPrompts": {"prompts/work.md": "Produce out.txt and verify its contents"},
    }


def test_stage_prompt_has_its_own_emission_contract():
    from verifier.stage_emission import SYSTEM_PROMPT

    assert "StagePlannerEmission" in SYSTEM_PROMPT
    assert "planRef" not in SYSTEM_PROMPT
    assert "taskPrompts is a top-level field beside manifest" in " ".join(SYSTEM_PROMPT.split())
    assert "copy scope.priorPlan.acceptance unchanged" in " ".join(SYSTEM_PROMPT.split())


# An exact-membership rejection names what differs; it reaches both the
# in-loop repair message and the terminal reason.
INVALID_BATCH_DIAGNOSTICS = {
    "membership": None,
    "missing prompt": 'missing ["prompts/work.md"]',
    "extra prompt": 'unexpected ["other.md"]',
    "duplicate key": 'child key ["work"]',
    "duplicate acceptance": 'acceptance ID ["done"]',
    "empty": None,
    "acceptance": None,
    "over fanout": None,
    "legacy": None,
    "misplaced prompts": "manifest with childMode tasks: taskPrompts: Extra inputs are not permitted",
    "stage fields on a task": "manifest with childMode tasks: children.0.spec.goal: Extra inputs are not permitted",
    "task fields on a stage": "manifest with childMode stages: children.0.spec.title: Field required",
}


@pytest.mark.parametrize("mutation", list(INVALID_BATCH_DIAGNOSTICS))
def test_stage_emission_rejects_invalid_batches(mutation):
    from verifier.stage_emission import parse_emission

    body = proposal()
    if mutation == "membership":
        body["manifest"]["children"][0]["spec"]["planRef"] = "legacy"
    elif mutation == "missing prompt":
        body["taskPrompts"] = {}
    elif mutation == "extra prompt":
        body["taskPrompts"]["other.md"] = "unrelated"
    elif mutation == "duplicate key":
        body["manifest"]["children"] *= 2
    elif mutation == "duplicate acceptance":
        body["acceptance"] *= 2
    elif mutation == "empty":
        body["manifest"]["children"] = []
        body["taskPrompts"] = {}
    elif mutation == "acceptance":
        body["acceptance"] = []
    elif mutation == "over fanout":
        body["manifest"]["children"] *= 17
    elif mutation == "misplaced prompts":
        body["manifest"]["taskPrompts"] = body.pop("taskPrompts")
    elif mutation == "stage fields on a task":
        body["manifest"]["children"][0]["spec"]["goal"] = "Deliver"
    elif mutation == "task fields on a stage":
        body["manifest"]["childMode"] = "stages"
    else:
        body = {
            "children": [
                {"kind": "Task", "name": "work", "spec": {"planRef": "legacy"}}
            ],
            "planning_markdown": "Legacy plan",
        }
    with pytest.raises(ValueError) as rejected:
        parse_emission(json.dumps(body))
    if INVALID_BATCH_DIAGNOSTICS[mutation]:
        assert INVALID_BATCH_DIAGNOSTICS[mutation] in str(rejected.value)
    # Incident (local model server, 2026-12-24): a rejected task manifest was also checked as
    # a stage manifest; told to use 'stages', the model planned a nested Stage.
    assert "should be 'stages'" not in str(rejected.value)


# The controller refuses these after the planner has exited, so the worker must
# refuse them while the model can still repair its plan.
def test_stage_emission_reads_nested_values_sent_as_text():
    """A model can write a nested value as JSON text."""
    from verifier.stage_emission import parse_emission

    body = proposal()
    texts = {key: json.dumps(value) if isinstance(value, (dict, list)) else value for key, value in body.items()}
    assert parse_emission(json.dumps(texts)) == parse_emission(json.dumps(body))


@pytest.mark.parametrize("command,right,wrong,read", [
    ('python -c "print(1)"', 'print(1)\\""', 'print(1)\\"', 'print(1)\\"]}}'),
    ("python -c 'print(1)'", "print(1)'\"", "print(1)'", "print(1)']}}"),
    ('python -c "print(1)"', 'python -c \\"', 'python -c "', 'python -c "'),
], ids=["not closed", "not closed after another quote", "not escaped"])
def test_stage_emission_names_the_string_that_breaks_its_text(command, right, wrong, read):
    """Incident (planner, local model server, 2026-12-25): a command in the manifest
    lacked its closing quote, the server passed the argument on as text, and
    "should be a valid dictionary" told the model nothing. It planned for 18
    minutes and failed."""
    from verifier.stage_emission import parse_emission

    body = proposal()
    body["manifest"]["children"][0]["spec"]["verification"] = {"commands": [command]}
    body["manifest"]["children"].append(body["manifest"]["children"][0])
    text = json.dumps(body["manifest"])
    assert right in text
    with pytest.raises(ValueError) as refused:
        parse_emission(json.dumps(body | {"manifest": text.replace(right, wrong, 1)}))
    message = str(refused.value)
    assert "manifest" in message and "not valid JSON" in message
    assert "starts with\npython -c" in message and read in message
    assert "without quotes inside it" in message
    assert "should be a valid dictionary" not in message


@pytest.mark.parametrize("text,diagnostic", [
    ('{"childMode": "tasks", "childMode": "stages"}', 'duplicate key "childMode"'),
    ("[" * 100_000, "nesting"),
    ("x" * 5000, "not valid JSON"),
    ('["' + '\\"' * 100_000 + '\n"]', "Invalid control character"),
], ids=["duplicate key", "deep", "long", "many quotes before a raw newline"])
def test_stage_emission_refuses_hostile_text_briefly(text, diagnostic):
    from verifier.stage_emission import parse_emission

    with pytest.raises(ValueError) as refused:
        parse_emission(json.dumps(proposal() | {"manifest": text}))
    assert diagnostic in str(refused.value) and len(str(refused.value)) < 1000


@pytest.mark.parametrize("mutation,diagnostic", [
    ("overrides", "siblingOverrides has 1 entries for n=2"),
    ("no reducer", "tidepool requires reduce"),
    ("threshold", "minSuccess 3 exceeds n=2"),
    ("fanout", "17 children after tidepool expansion"),
    ("unknown sibling", 'names no sibling ["missing"]'),
    ("self", "dependency cycle"),
    ("cycle", "dependency cycle"),
    ("shared path", None),
    ("valid", None),
])
def test_stage_emission_applies_controller_task_rules(mutation, diagnostic):
    from verifier.stage_emission import parse_emission

    body = proposal()
    children = body["manifest"]["children"]
    spec = children[0]["spec"]
    pool = {"n": 2, "reduce": {"strategy": "quorum", "minSuccess": 2}}

    def after(key):
        return [{"childKey": key, "evidence": "accepted"}]

    if mutation in ("overrides", "no reducer", "threshold", "fanout", "valid"):
        spec["tidepool"] = pool
    if mutation == "overrides":
        pool["siblingOverrides"] = [{"vendor": "openai"}]
    elif mutation == "no reducer":
        pool.pop("reduce")
    elif mutation == "threshold":
        pool["reduce"]["minSuccess"] = 3
    elif mutation == "fanout":
        pool["n"] = 16
    elif mutation == "unknown sibling":
        spec["executionDependencies"] = after("missing")
    elif mutation == "self":
        spec["executionDependencies"] = after("work")
    if mutation in ("cycle", "valid"):
        second = {**spec, "promptPath": "prompts/second.md", "executionDependencies": after("work")}
        second.pop("tidepool", None)
        children.append({"childKey": "second", "spec": second})
        body["taskPrompts"]["prompts/second.md"] = "Check out.txt"
        if mutation == "cycle":
            spec["executionDependencies"] = after("second")
    if mutation == "shared path":
        # Concurrent edits of one file can merge; integration holds a real conflict.
        children.append({"childKey": "second", "spec": {**spec, "promptPath": "prompts/second.md"}})
        body["taskPrompts"]["prompts/second.md"] = "Change out.txt again"
    if diagnostic is None:
        parse_emission(json.dumps(body))
        return
    with pytest.raises(ValueError) as rejected:
        parse_emission(json.dumps(body))
    assert diagnostic in str(rejected.value)


@pytest.mark.parametrize("place", ["checkRefs", "evidenceRefs", "contextRefs"])
@pytest.mark.parametrize("source", ["base", "supplied", "digest", "commit", "owner", "missing file", "execution", "untrusted round",
                                    "repair report", "imported", "too large", "symlink"])
def test_bound_emission_accepts_only_real_evidence(fixture_worktree, place, source):
    import hashlib
    import subprocess

    from verifier.stage_emission import bind_emission, parse_emission

    def git(*args):
        return subprocess.run(["git", "-C", str(fixture_worktree), *args], check=True, capture_output=True).stdout

    (fixture_worktree / "large.md").write_bytes(b"x" * 262145)
    (fixture_worktree / "link.md").symlink_to("README.md")
    git("add", "large.md", "link.md")
    git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "evidence")

    def digest(path):
        return hashlib.sha256(git("cat-file", "blob", f"HEAD:{path}")).hexdigest()

    base = git("rev-parse", "HEAD").decode().strip()
    ref = {"path": "README.md", "commit": base, "sourceUID": "project-uid",
           "sha256": digest("README.md")}
    retained = {"path": "plan.md", "commit": "a" * 40, "sha256": "b" * 64, "sourceUID": "stage-uid"}
    planning = {"baseCommit": base, "scope": {"projectRef": {"uid": "project-uid"}, "contextRefs": [
                    retained, {**ref, "path": "imported.md", "commit": "e" * 40}]},
                "round": {"merge": [{"checkRefs": [{**retained, "path": "other.md"}]}]}}
    report = {**retained, "path": "report.json", "executionID": "check"}
    if source == "repair report":
        planning["repair"] = {"outcome": report}
        planning["scope"]["priorPlan"] = {"acceptance": proposal()["acceptance"]}
    ref = {"base": ref, "supplied": retained, "digest": {**ref, "sha256": "c" * 64},
           "commit": {**ref, "commit": "d" * 40}, "owner": {**ref, "sourceUID": "stage-uid"},
           "missing file": {**ref, "path": "absent.md"}, "execution": {**ref, "executionID": "attempt"},
           "untrusted round": {**retained, "path": "other.md"}, "repair report": report,
           "imported": planning["scope"]["contextRefs"][1],
           "too large": {**ref, "path": "large.md", "sha256": digest("large.md")},
           "symlink": {**ref, "path": "link.md", "sha256": digest("link.md")}}[source]
    body = proposal()
    if place == "checkRefs":
        body["acceptance"][0]["checkRefs"] = [ref]
    elif place == "evidenceRefs":
        body["manifest"]["children"], body["taskPrompts"] = [], {}
        body["noWork"] = {"reason": "Already satisfied", "evidenceRefs": [ref]}
    else:
        body["manifest"] = {"manifestVersion": 1, "childMode": "stages", "children": [
            {"childKey": "sub", "spec": {"title": "Sub", "goal": "Deliver", "contextRefs": [ref]}}]}
        body.pop("taskPrompts")
    schema = bind_emission("Author the Stage proposal:\n" + json.dumps(planning), str(fixture_worktree))
    if source in ("base", "supplied"):
        parse_emission(json.dumps(body), schema)
        return
    with pytest.raises(ValueError, match="unknown evidence reference") as rejected:
        parse_emission(json.dumps(body), schema)
    assert ref["path"] in str(rejected.value)


def test_bound_emission_applies_the_project_child_limit(tmp_path):
    from verifier.stage_emission import bind_emission, parse_emission

    planning = {"baseCommit": "a" * 40, "scope": {"projectRef": {"uid": "project-uid"}}, "limits": {"maxChildren": 2}}
    schema = bind_emission("Author the Stage proposal:\n" + json.dumps(planning), str(tmp_path))
    body = proposal()
    parse_emission(json.dumps(body), schema)
    body["manifest"]["children"][0]["spec"]["tidepool"] = {"n": 2, "reduce": {"strategy": "quorum", "minSuccess": 2}}
    with pytest.raises(ValueError, match="3 children after tidepool expansion; at most 2"):
        parse_emission(json.dumps(body), schema)


@pytest.mark.parametrize("mode,members,limits,depth,refused", [
    ("tasks", 3, {"maxActiveTasks": 1, "maxActiveStages": 1, "maxDepth": 1, "maxChildren": 3}, 1,
     "3 Tasks; the Project's maxActiveTasks allows 1"),
    ("tasks", 3, {"maxActiveTasks": 3, "maxActiveStages": 1, "maxDepth": 1, "maxChildren": 3}, 1, None),
    ("tidepool", 3, {"maxActiveTasks": 2}, 1, "3 Tasks; the Project's maxActiveTasks allows 2"),
    ("stages", 2, {"maxDepth": 1}, 1, "maxDepth is 1 and this Stage is at level 1"),
    ("stages", 2, {"maxDepth": 3}, 2, None),
    ("stages", 2, {}, 4, "maxDepth is 4 and this Stage is at level 4"),
    ("stages", 2, {"maxActiveStages": 3}, 2, "2 Stages; the Project's maxActiveStages leaves 1"),
    ("stages", 2, {"maxActiveStages": 3}, 1, None),
    ("no work", 0, {"maxDepth": 1, "maxActiveStages": 1}, 1, None),
])
def test_bound_emission_fits_the_project_capacity(tmp_path, mode, members, limits, depth, refused):
    """Incident (local install, 2026-12-25): a plan of three Tasks met
    maxActiveTasks 1. The controller counts every Task of the plan, so the
    Stage parked at ProjectCapacityExceeded after the planner had exited."""
    from verifier.stage_emission import bind_emission, parse_emission

    planning = {"baseCommit": "a" * 40, "scope": {"projectRef": {"uid": "project-uid"}},
                "limits": limits, "ancestry": [{} for _ in range(depth)]}
    body = proposal()
    children = body["manifest"]["children"]
    if mode == "tidepool":
        children[0]["spec"]["tidepool"] = {"n": members - 1, "reduce": {"strategy": "quorum", "minSuccess": 1}}
    elif mode == "tasks":
        for i in range(1, members):
            path = f"prompts/{i}.md"
            children.append({"childKey": f"work-{i}", "spec": {**children[0]["spec"], "promptPath": path}})
            body["taskPrompts"][path] = "Produce the file"
    else:
        body.pop("taskPrompts")
        body["manifest"] = {"manifestVersion": 1, "childMode": "stages", "children": [
            {"childKey": f"sub-{i}", "spec": {"title": "Sub", "goal": "Deliver"}} for i in range(members)]}
    if mode == "no work":
        ref = {"path": "a", "commit": "a" * 40, "sha256": "b" * 64, "sourceUID": "stage-uid"}
        planning["scope"]["contextRefs"] = [ref]
        body["noWork"] = {"reason": "Already satisfied", "evidenceRefs": [ref]}
    schema = bind_emission("Author the Stage proposal:\n" + json.dumps(planning), str(tmp_path))
    if refused is None:
        parse_emission(json.dumps(body), schema)
        return
    with pytest.raises(ValueError) as rejected:
        parse_emission(json.dumps(body), schema)
    assert refused in str(rejected.value)


@pytest.mark.parametrize("change,differs", [
    ("none", None), ("reworded", '["done"]'), ("dropped", '["safe"]'), ("added", '["extra"]'), ("reordered", "order"),
])
def test_bound_emission_keeps_the_criteria_under_repair(tmp_path, change, differs):
    """Incident (local install, 2026-12-25): a repair plan clarified one
    criterion. The controller refuses that after the planner has exited, so the
    Stage stayed at StageRepairRequested."""
    from verifier.stage_emission import bind_emission, parse_emission

    criteria = [{"id": "done", "description": "The output passes its check"}, {"id": "safe", "description": "Nothing else changes"}]
    planning = {"baseCommit": "a" * 40, "repair": {"loopID": "check", "findings": []},
                "scope": {"projectRef": {"uid": "project-uid"}, "priorPlan": {"acceptance": criteria}}}
    body = {**proposal(), "acceptance": {
        "none": criteria, "reworded": [{**criteria[0], "description": "The output passes both checks"}, criteria[1]],
        "dropped": criteria[:1], "added": [*criteria, {"id": "extra", "description": "More"}], "reordered": criteria[::-1],
    }[change]}
    schema = bind_emission("Author the Stage proposal:\n" + json.dumps(planning), str(tmp_path))
    if differs is None:
        parse_emission(json.dumps(body), schema)
        return
    with pytest.raises(ValueError, match="a repair keeps scope.priorPlan.acceptance unchanged") as rejected:
        parse_emission(json.dumps(body), schema)
    assert differs in str(rejected.value)


def test_bound_emission_without_planning_input_refuses_references(tmp_path):
    from verifier.stage_emission import bind_emission, parse_emission

    schema = bind_emission("Deliver the outcome", str(tmp_path))
    body = proposal()
    parse_emission(json.dumps(body), schema)
    body["acceptance"][0]["checkRefs"] = [{"path": "a", "commit": "a" * 40, "sha256": "b" * 64, "sourceUID": "x"}]
    with pytest.raises(ValueError, match="unknown evidence reference"):
        parse_emission(json.dumps(body), schema)


def test_stage_dispatch_refuses_invented_evidence(tmp_path, envelope_in_dict):
    from verifier import __main__ as entrypoint

    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(envelope_in_dict(
        role="planner", level="stage", provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"})))
    body = proposal()
    body["acceptance"][0]["checkRefs"] = [{"path": "a", "commit": "a" * 40, "sha256": "b" * 64, "sourceUID": "x"}]
    formats = []

    def run(model, prompt, **kwargs):
        formats.append(kwargs["response_format"].schema)
        return json.dumps(body)

    code = entrypoint.main(in_path=str(in_path), termination_message_path=str(tmp_path / "stub"),
                           build_model=lambda env: object(), run_agent_fn=run)
    assert code == 1 and formats[0].__name__ == "StagePlannerEmission"
    assert json.loads((tmp_path / "out.json").read_text())["terminalReason"] == "invalid_output"


def test_stage_emission_preserves_tasks_and_nested_stages():
    from verifier.stage_emission import parse_emission

    body = proposal()
    parsed = parse_emission(json.dumps(body))
    assert parsed.model_dump(mode="json", exclude_none=True) == body
    body["manifest"] = {
        "manifestVersion": 1,
        "childMode": "stages",
        "children": [
            {
                "childKey": "subgoal",
                "spec": {"title": "Subgoal", "goal": "Deliver independent work"},
            }
        ],
    }
    body.pop("taskPrompts")
    assert (
        parse_emission(json.dumps(body)).model_dump(mode="json", exclude_none=True)
        == body
    )


def test_stage_emission_rejects_duplicate_json_and_oversized_utf8():
    from verifier.stage_emission import parse_emission

    raw = json.dumps(proposal()).replace('"version": 1', '"version": 1, "version": 1')
    with pytest.raises(ValueError):
        parse_emission(raw)
    body = proposal()
    body["planningMarkdown"] = "é" * 40000
    with pytest.raises(ValueError):
        parse_emission(json.dumps(body))


@pytest.mark.parametrize("valid", [True, False])
def test_stage_dispatch_terminal_output_is_separate(tmp_path, envelope_in_dict, valid):
    from verifier import __main__ as entrypoint

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="planner",
                level="stage",
                attemptID="tide-stage-plan-fixture",
                loopRunID="stage-uid-fixture",
                taskUID="stage-uid-fixture",
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
            )
        )
    )
    body = proposal()
    if not valid:
        body["taskPrompts"] = {}

    def run(model, prompt, **kwargs):
        kwargs["usage_sink"].update(
            input_tokens=7,
            output_tokens=3,
            cache_read_tokens=0,
            cache_creation_tokens=0,
            iterations=1,
        )
        return json.dumps(body)

    stub = tmp_path / "termination-log"
    code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub),
        build_model=lambda env: object(),
        run_agent_fn=run,
    )
    assert code == (0 if valid else 1)
    out = json.loads((tmp_path / "out.json").read_text())
    receipt = json.loads(stub.read_text())
    source = json.loads(in_path.read_text())
    assert out["taskUID"] == source["taskUID"]
    assert out["attemptID"] == source["attemptID"]
    # A tournament round admits a slot only when its output names the Stage run
    # (internal/stage/planner_round.go validateResult).
    assert out["loopRunID"] == source["loopRunID"]
    completed = datetime.fromisoformat(out["completedAt"].replace("Z", "+00:00"))
    assert completed.utcoffset().total_seconds() == 0
    assert 0 <= (datetime.now(timezone.utc) - completed).total_seconds() < 30
    assert out["usage"]["inputTokens"] == receipt["usage"]["inputTokens"] == 7
    assert "childCRDs" not in out and "planningArtifact" not in out
    assert not (tmp_path / "children").exists()
    if valid:
        assert out["stageProposal"] == body
    else:
        assert "stageProposal" not in out and out["terminalReason"] == "invalid_output"


def test_stage_agent_uses_read_tools_and_stage_response(monkeypatch):
    from verifier import agent
    from verifier.stage_emission import StagePlannerEmission

    captured = {}

    class Graph:
        def invoke(self, *args, **kwargs):
            return {
                "structured_response": StagePlannerEmission.model_validate(proposal()),
                "messages": [],
            }

    def build(model, **kwargs):
        captured.update(kwargs)
        return Graph()

    monkeypatch.setattr(agent, "create_agent", build)
    raw = agent.run_agent(
        object(), "Deliver the outcome", role="planner", level="stage"
    )
    assert json.loads(raw) == proposal()
    assert captured["response_format"].schema is StagePlannerEmission
    assert {tool.name for tool in captured["tools"]} == {"git_read", "read_file"}
    assert captured["system_prompt"] == agent.STAGE_PLANNER_SYSTEM_PROMPT


@pytest.mark.parametrize("level", ["plan", "phase", "milestone", "project", "task", ""])
def test_planner_agent_refuses_every_level_but_stage(monkeypatch, level):
    from verifier import agent

    def build(model, **kwargs):
        raise AssertionError("a non-stage planner reached create_agent")

    monkeypatch.setattr(agent, "create_agent", build)
    with pytest.raises(agent.UnsupportedPlannerLevelError):
        agent.build_agent_for_role(object(), "planner", level=level)
    with pytest.raises(agent.UnsupportedPlannerLevelError):
        agent.run_agent(object(), "Deliver the outcome", role="planner", level=level)


def test_empty_stage_proposal_requires_committed_no_work_evidence():
    from verifier.stage_emission import parse_emission

    body = proposal()
    body["manifest"]["children"] = []
    body["taskPrompts"] = {}
    body["noWork"] = {
        "reason": "Outcome already satisfied",
        "evidenceRefs": [
            {
                "path": "result.md",
                "commit": "a" * 40,
                "sha256": "b" * 64,
                "sourceUID": "prior-evidence",
            }
        ],
    }
    assert parse_emission(json.dumps(body)).noWork is not None
    body["noWork"]["evidenceRefs"] = []
    with pytest.raises(ValueError):
        parse_emission(json.dumps(body))


def test_stage_wire_golden_is_shared_with_go(tmp_path):
    from pathlib import Path
    from verifier.envelope import write_envelope_out
    from verifier.stage_emission import parse_emission

    golden = json.loads(
        (
            Path(__file__).resolve().parents[4]
            / "pkg/dispatch/testdata/stage_planner_envelope.json"
        ).read_text()
    )
    parsed = parse_emission(json.dumps(golden["stageProposal"]))
    target = tmp_path / "out.json"
    write_envelope_out(
        target,
        exit_code=0,
        result="Stage proposal emitted",
        terminal_reason="completed",
        stage_proposal=parsed.model_dump(mode="json", exclude_none=True),
    )
    assert json.loads(target.read_text()) == golden


def test_stage_rung_rejected_before_model_or_worktree(tmp_path, envelope_in_dict):
    from verifier import __main__ as entrypoint

    source = tmp_path / "in.json"
    source.write_text(
        json.dumps(envelope_in_dict(role="planner", level="stage", rung="plan"))
    )

    def forbidden(env):
        raise AssertionError("Stage rung reached model construction")

    code = entrypoint.main(
        in_path=str(source),
        termination_message_path=str(tmp_path / "stub"),
        build_model=forbidden,
    )
    assert code != 0
    assert not (tmp_path / "children").exists()


@pytest.mark.parametrize(
    "dependency",
    [
        {
            "target": {"kind": "Project", "name": "project", "uid": "project-uid"},
            "revision": 1,
            "evidence": "accepted",
        },
        {"childKey": "sibling", "revision": 1, "evidence": "accepted"},
    ],
)
def test_stage_dependency_transport_matches_go_restrictions(dependency):
    from verifier.stage_emission import parse_emission

    body = proposal()
    body["manifest"]["children"][0]["spec"]["executionDependencies"] = [dependency]
    with pytest.raises(ValueError):
        parse_emission(json.dumps(body))


@pytest.mark.parametrize("failure", ["tool", "exhausted"])
def test_stage_agent_failure_retains_execution_identity(tmp_path, envelope_in_dict, failure):
    from verifier import __main__ as entrypoint
    from verifier import agent

    body = envelope_in_dict(
        role="planner", level="stage", attemptID="tide-stage-plan-failed",
        provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
    )
    source = tmp_path / "in.json"
    source.write_text(json.dumps(body))

    def run(model, prompt, **kwargs):
        kwargs["usage_sink"].update(input_tokens=7, output_tokens=3, iterations=1)
        if failure == "exhausted":
            raise agent.EmissionExhaustedError("fixture exhaustion")
        raise RuntimeError("fixture tool failure")

    code = entrypoint.main(
        in_path=str(source), termination_message_path=str(tmp_path / "stub"),
        build_model=lambda env: object(), run_agent_fn=run,
    )
    assert code == 1
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["taskUID"] == body["taskUID"]
    assert out["attemptID"] == body["attemptID"]
    assert out["terminalReason"] == ("invalid_output" if failure == "exhausted" else "tool_failure")
    assert out["usage"]["inputTokens"] == 7
    assert datetime.fromisoformat(out["completedAt"].replace("Z", "+00:00")).utcoffset().total_seconds() == 0


@pytest.mark.parametrize("choice", ["APPROVED", "REPAIRABLE", "BLOCKED"])
def test_independent_stage_proposal_review(tmp_path, envelope_in_dict, choice):
    from verifier import __main__ as entrypoint

    attempt = "tide-stage-plan-" + "b" * 40
    source = envelope_in_dict(
        role="verifier",
        level="stage",
        attemptID=attempt,
        provider={"vendor": "openai", "model": "gpt-5.4-mini"},
        prompt="Review the Stage proposal against the pinned scope.",
    )
    source["loopRunID"] = source["taskUID"]
    source.pop("verify", None)
    path = tmp_path / "in.json"
    path.write_text(json.dumps(source))

    def run(model, prompt, **kwargs):
        assert prompt == source["prompt"]
        kwargs["usage_sink"].update(input_tokens=12, output_tokens=8, iterations=1)
        return json.dumps({"verdict": choice, "summary": "Floor assessment", "findings": []})

    code = entrypoint.main(
        in_path=str(path),
        termination_message_path=str(tmp_path / "stub"),
        build_model=lambda env: object(),
        run_agent_fn=run,
    )
    assert code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["attemptID"] == attempt
    assert out["taskUID"] == source["taskUID"]
    assert out["terminalReason"] == "completed"
    assert out["verdict"]["verdict"] == choice
    assert out["usage"]["inputTokens"] == 12
    assert "stageProposal" not in out and "stageOutcomeCheck" not in out
