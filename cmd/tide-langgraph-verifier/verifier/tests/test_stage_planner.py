import json
import subprocess
from datetime import datetime, timezone

import pytest

from .conftest import _repo_root, plan_calls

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

    text = " ".join(SYSTEM_PROMPT.split())
    assert "planRef" not in text
    assert "one child per tool call: submit_task for each Task, submit_stage for each nested Stage" in text
    assert "Never put children or Task prompts in that call" in text
    assert "copy scope.priorPlan.acceptance unchanged" in text
    # A planner that did not know this wrote a criterion no check can meet, and an
    # executor instruction no executor can follow (local install, 2026-12-26).
    assert "leaves its changes uncommitted" in text and "gets a clean checkout of committed work" in text
    # The worker writes these; asking for them invites the whole plan in one call.
    assert not [field for field in ("version=1", "manifestVersion", "childMode") if field in text]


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


def test_bound_emission_lets_a_plan_sent_back_change_its_criteria(tmp_path):
    """An operator's feedback can correct a criterion. Only a repair, which an
    independent check judged by the criteria, has to keep them."""
    from verifier.stage_emission import bind_emission, parse_emission

    refused = proposal()
    planning = {"baseCommit": "a" * 40, "targetRevision": 2,
                "scope": {"projectRef": {"uid": "project-uid"}, "priorPlan": {"revision": 1, "acceptance": refused["acceptance"]}},
                "changes": {"request": {"target": {"revision": 1}, "feedback": "Name the file in the criterion"},
                            "refused": {"proposal": json.dumps(refused)}}}
    schema = bind_emission("Revise the Stage proposal in changes.refused:\n" + json.dumps(planning), str(tmp_path))
    body = {**proposal(), "acceptance": [{"id": "done", "description": "out.txt passes its check"}]}
    parse_emission(json.dumps(body), schema)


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


def answer(draft, name, **arguments):
    return draft.answer({"type": "tool_call", "id": "call", "name": name, "args": arguments})


def send(draft, document):
    """Send a whole proposal child by child, and return the document its final call completes."""
    from verifier.stage_emission import FinalCall

    *children, (_, final) = plan_calls(document)
    for name, arguments in children:
        assert answer(draft, name, **arguments).status == "success"
    return draft.complete(FinalCall.model_validate(final))


def task(key, **spec):
    path = f"prompts/{key}.md"
    return {"childKey": key, "prompt": f"Produce {key}.txt",
            "spec": {"promptPath": path, "filesTouched": [f"{key}.txt"], "declaredOutputPaths": [f"{key}.txt"], **spec}}


def after(key, evidence="accepted"):
    return [{"childKey": key, "evidence": evidence}]


def direct_plan(kind):
    body = proposal()
    if kind == "tasks":
        body["planningMarkdown"] = "# Plán\nZuerst \"b\", dann a"
        children = [task("b", executionDependencies=after("a"), verification={"commands": ['python -c "print(1)"']}),
                    task("a", caps=None, tidepool={"n": 2, "reduce": {"strategy": "quorum", "minSuccess": 1}}),
                    task("c", executionDependencies=after("b"))]
        body["taskPrompts"] = {child["spec"]["promptPath"]: child.pop("prompt") for child in children}
        body["manifest"]["children"] = children
        return body
    body.pop("taskPrompts")
    body["manifest"] = {"manifestVersion": 1, "childMode": "stages", "children": [
        {"childKey": "late", "spec": {"title": "Late", "goal": "Join", "planningPrerequisites": after("early", "plan")}},
        {"childKey": "early", "spec": {"title": "Early", "goal": "Begin", "policy": {"approval": {"mode": "required"}}}}]}
    if kind == "no work":
        body["manifest"] = {"manifestVersion": 1, "childMode": "tasks", "children": []}
        body["noWork"] = {"reason": "Already satisfied", "evidenceRefs": [
            {"path": "a", "commit": "a" * 40, "sha256": "b" * 64, "sourceUID": "stage-uid"}]}
    return body


@pytest.mark.parametrize("kind", ["tasks", "stages", "no work"])
def test_a_plan_sent_child_by_child_is_the_document_sent_whole(kind):
    from verifier.stage_emission import PlanDraft, StagePlannerEmission, parse_emission

    body = direct_plan(kind)
    sent = send(PlanDraft(StagePlannerEmission), body)
    assert sent.model_dump_json(by_alias=True, exclude_none=True) == parse_emission(
        json.dumps(body)).model_dump_json(by_alias=True, exclude_none=True)
    assert len(sent.manifest.children) == len(body["manifest"]["children"])


def broken_text(child):
    """The spec as a server passes it on when a command lacks its closing quote."""
    text = json.dumps({**child["spec"], "verification": {"commands": ["python -c 'print(1)'"]}})
    return {**child, "spec": text.replace("print(1)'\"", "print(1)'", 1)}


@pytest.mark.parametrize("name,child,diagnostic", [
    ("submit_task", {"childKey": "b", "prompt": "Do", "spec": {"promptPath": "prompts/b.md", "filesTouched": ["b"]}},
     'Refused ["b"]: spec.declaredOutputPaths: Field required'),
    ("submit_task", broken_text(task("b")), 'Refused ["b"]: spec: sent as text that is not valid JSON'),
    ("submit_task", {**task("b"), "prompt": "é" * 40000}, "prompt is 80000 bytes; at most 65536"),
    ("submit_task", {**task("b"), "prompt": ""}, "prompt: String should have at least 1 character"),
    ("submit_task", {**task("b"), "config": {}}, "config: Extra inputs are not permitted"),
    ("submit_task", task("b", goal="Deliver"), "spec.goal: Extra inputs are not permitted"),
    ("submit_task", task("b", promptPath="../b.md"), "spec.promptPath must be a relative path"),
    ("submit_task", task("b", promptPath="prompts/a.md"), 'spec.promptPath is already used by ["a"]'),
    ("submit_task", task("b", executionDependencies=after("b")), "spec.executionDependencies: a child that waits for itself"),
    ("submit_task", task("b", executionDependencies=[{**after("a")[0], "revision": 1}]),
     "spec.executionDependencies: symbolic dependency cannot carry a revision"),
    ("submit_task", task("b", tidepool={"n": 2}), "tidepool requires reduce"),
    ("submit_task", task("b", tidepool={"n": 15, "reduce": {"strategy": "quorum", "minSuccess": 1}}),
     "17 children after tidepool expansion; at most 16"),
    ("submit_stage", {"childKey": "b", "spec": {"title": "B", "goal": "Deliver"}}, "Tasks or nested Stages, never both"),
    ("submit_task", {"spec": task("b")["spec"], "prompt": "Do"}, "Refused this child: childKey: Field required"),
])
def test_a_refused_child_leaves_the_others_in_place(name, child, diagnostic):
    from verifier.stage_emission import FinalCall, PlanDraft, StagePlannerEmission

    draft = PlanDraft(StagePlannerEmission)
    assert answer(draft, "submit_task", **task("a")).content == 'Accepted ["a"]. The plan holds ["a"].'
    refused = answer(draft, name, **child)
    assert refused.status == "error" and diagnostic in refused.content and 'The plan holds ["a"].' in refused.content
    accepted = answer(draft, "submit_task", **task("b"))
    assert accepted.status == "success" and 'The plan holds ["a", "b"].' in accepted.content
    plan = draft.complete(FinalCall.model_validate(plan_calls(proposal())[-1][1]))
    assert plan.taskPrompts.keys() == {"prompts/a.md", "prompts/b.md"}


@pytest.mark.parametrize("child,diagnostic", [
    (("submit_task", task("c")), "3 Tasks; the Project's maxActiveTasks allows 2"),
    (("submit_stage", {"childKey": "a", "spec": {"title": "A", "goal": "Deliver"}}), "maxDepth is 1"),
    (("submit_stage", {"childKey": "a", "spec": {"title": "A", "goal": "Deliver", "contextRefs": [
        {"path": "invented.md", "commit": "a" * 40, "sha256": "b" * 64, "sourceUID": "x"}]}}), 'unknown evidence reference ["invented.md"]'),
], ids=["capacity", "depth", "reference"])
def test_a_child_is_checked_against_its_dispatch_at_once(tmp_path, child, diagnostic):
    from verifier.stage_emission import PlanDraft, bind_emission

    limits = {"maxActiveTasks": 2, "maxDepth": 4 if "reference" in diagnostic else 1}
    planning = {"baseCommit": "a" * 40, "scope": {"projectRef": {"uid": "project-uid"}}, "limits": limits}
    draft = PlanDraft(bind_emission("Author the Stage proposal:\n" + json.dumps(planning), str(tmp_path)))
    if child[0] == "submit_task":
        for key in ("a", "b"):
            answer(draft, "submit_task", **task(key))
    refused = answer(draft, child[0], **child[1])
    assert refused.status == "error" and diagnostic in refused.content


CHECKS = ["cargo test --workspace", "sh tools/format.sh"]


def planned(keys="ab", prompts=(), criteria="The output passes its check", **specs):
    """A plan whose Tasks each own src/<key>.rs, with the parts under test replaced."""
    body = proposal()
    body["acceptance"][0]["description"] = criteria
    body["manifest"]["children"] = [{"childKey": key, "spec": {
        "promptPath": f"prompts/{key}.md", "filesTouched": [f"src/{key}.rs"], "declaredOutputPaths": [f"src/{key}.rs"], **specs.get(key, {})}} for key in keys]
    body["taskPrompts"] = {f"prompts/{key}.md": dict(prompts).get(key, "Do it") for key in keys}
    return body


WAITS = {"executionDependencies": [{"childKey": "a", "evidence": "accepted"}]}
UNASKED = {
    "nothing to ask": planned(),
    "names files that exist": planned(prompts={"a": "Read README.md and docs/spec.md, then spec.md again."}),
    "names what a Task writes": planned(prompts={"a": "Create a.rs, that is crates/core/src/a.rs. The module is a::Order."}),
    "names no file of this repository": planned(prompts={"a": "Read https://host.example/x/y.html, ../src/z.rs and Cargo.toml/Cargo.lock."}),
    "waits for the code it uses": planned(prompts={"b": "Use crate::a::Order from src/a.rs"}, b=WAITS),
    "waits through another Task": planned("abc", {"c": "Use a::Order"}, b=WAITS, c={"executionDependencies": [{"childKey": "b", "evidence": "accepted"}]}),
    "is used by a later Task": planned(prompts={"a": "Task b adds src/b.rs on top."}, b=WAITS),
    "one Task runs the last check": planned(a={"verification": {"commands": CHECKS[:1]}}, b={"verification": {"gateCommand": CHECKS[1], "commands": CHECKS[:1]}}),
    "one Task keeps every check": planned(a={"verification": {"commands": CHECKS[:1]}}),
    "the goal chose the checks": planned("a", a={"verification": {"commands": CHECKS[:1]}}),
    "repairs work that exists": planned(prompts={"b": "Fix the last line of src/a.rs"}, criteria="git status shows only src/a.rs."),
    "executor leaves its changes": planned("a", {"a": "Leave the additions in src/a.rs for TIDE to commit after you finish. You may run git status --short first. "
        "Do not commit, push, or wait for a clean checkout or an integrated checkpoint. The Stage checker verifies the integrated commit."}),
    "executor compares its worktree": planned("a", {"a": "Confirm with `git diff --name-only abc123` and `git diff --stat HEAD` that only src/a.rs changed.\n"
        "Read the committed parser with `git show HEAD:src/parser.rs`."}),
    "criterion compares commits": planned(criteria="`git diff --name-only abc123 HEAD` at the checkpoint lists only src/a.rs and src/b.rs; "
        "git status is only an optional check before the commit."),
    "criterion wants a clean checkout": planned(criteria="After the checks, `git status --porcelain` prints nothing."),
    "prompt protects other files": planned("a", {"a": "Do not edit README.md. Tests are found by themselves: do NOT add an entry to docs/spec.md. Follow docs/spec.md."}),
    "prompt changes its own file": planned("a", {"a": "Add the module to src/a.rs, extend queue.Item, and update a.rs as docs/spec.md says."}),
}


@pytest.mark.parametrize("case", list(UNASKED))
def test_a_sound_plan_raises_no_question(fixture_worktree, case):
    goal = f"Set the Task's checks to {CHECKS[0]}" if case.startswith("the goal") else "Deliver"
    assert questions(fixture_worktree, UNASKED[case], goal, repair=case.startswith("repairs")) == []


ASKED = {
    "prompt names a file that nobody writes": (planned(prompts={"a": "Cover it in crates/core/tests/session.rs."}), ['["crates/core/tests/session.rs"], which is not in the repository']),
    "goal names a file that nobody writes": (planned(), ['["tests/session.rs"], which is not in the repository']),
    "uses a module of a sibling": (planned(prompts={"b": "Place a `crate::a::Order`."}), ['Task ["b"] uses the work of ["a"] and does not wait for it']),
    "uses a file of a sibling": (planned(prompts={"b": "Extend the types in src/a.rs."}), ['Task ["b"] uses the work of ["a"]']),
    "imports a sibling": (planned(prompts={"b": "from .a import Order"}), ['Task ["b"] uses the work of ["a"]']),
    "criterion reads uncommitted changes": (planned(criteria="`git status` shows src/a.rs as the only changed file."),
        ['criterion ["done"] looks for uncommitted changes, but every check gets a clean checkout']),
    "criterion reads the working tree": (planned(criteria="The working tree has no changes other than src/a.rs."), ['criterion ["done"]']),
    "executor checks the integrated commit": (planned(prompts={"a": "Scope check: the diff to your integrated checkpoint must change only src/a.rs."}),
        ['Task ["a"] asks its executor for a commit, or for work that is already committed']),
    "executor compares its own commit": (planned(prompts={"a": "Verify with `git diff --name-only abc123 HEAD`."}), ['Task ["a"] asks its executor']),
    "executor must not leave changes": (planned(prompts={"b": "Do not leave the worktree dirty at any check."}), ['Task ["b"] asks its executor']),
    "executor commits": (planned(prompts={"b": "Then run git commit -m done."}), ['Task ["b"] asks its executor']),
    "a revision mends one side and breaks the other": (planned("a", {"a": "Compare abc123 with your integrated checkpoint. git status is optional."},
        criteria="`git diff --name-only abc123 HEAD` lists only src/a.rs."), ['Task ["a"] asks its executor']),
    "both sides are reversed": (planned("a", {"a": "Commit your changes."}, criteria="git status shows only src/a.rs."), ['criterion ["done"]', 'Task ["a"] asks its executor']),
    "prompt edits a file it may not change": (planned("a", {"a": "Create src/a.rs, and register it in `docs/spec.md` with an entry."}),
        ['Task ["a"] is told to change ["docs/spec.md"], which is not among its files']),
    "prompt updates a file it may not change": (planned("a", {"a": "Update README.md."}), ['Task ["a"] is told to change ["README.md"]']),
    "nobody runs a check": (planned(a={"verification": {"commands": CHECKS[:1]}}, b={"verification": {"gateCommand": CHECKS[0]}}), ['no Task runs the Project\'s check ["sh tools/format.sh"]']),
}


@pytest.mark.parametrize("case", list(ASKED))
def test_a_doubtful_plan_is_asked_about(fixture_worktree, case):
    """Incidents (local install, 2026-12-26): each of these reached a person, or cost
    a run. A module was used before its Task had written it. Every Task replaced the
    Project's checks and none ran the last one, so the whole Stage was repaired."""
    body, expected = ASKED[case]
    goal = "Add src/a.rs and tests/session.rs" if case.startswith("goal") else "Deliver"
    asked = questions(fixture_worktree, body, goal)
    assert len(asked) == len(expected) and all(part in text for part, text in zip(expected, asked)), asked


def questions(worktree, body, goal="Deliver", repair=False):
    from verifier.stage_emission import bind_emission

    (worktree / "docs").mkdir(exist_ok=True)
    (worktree / "docs" / "spec.md").write_text("spec\n")
    git = ["git", "-C", str(worktree)]
    subprocess.run([*git, "add", "-A"], check=True)
    subprocess.run([*git, "commit", "-qm", "spec"], check=True)
    base = subprocess.run([*git, "rev-parse", "HEAD"], capture_output=True, text=True, check=True).stdout.strip()
    planning = {"baseCommit": base, "scope": {"projectRef": {"uid": "project-uid"}, "goal": goal},
                "policy": {"policy": {"verification": {"commands": CHECKS}}}}
    if repair:
        planning["repair"], planning["scope"]["priorPlan"] = {"findings": []}, {"acceptance": body["acceptance"]}
    return bind_emission("Author the Stage proposal:\n" + json.dumps(planning), str(worktree)).questions(body)


@pytest.mark.parametrize("name,kind", [("submit_task", "tasks"), ("submit_stage", "stages")])
def test_a_child_is_sent_as_typed_fields(name, kind):
    """A nested object advertised as plain text comes back as one large string."""
    from langchain_core.utils.function_calling import convert_to_openai_tool

    from verifier.stage_emission import PlanDraft, StagePlannerEmission

    draft = PlanDraft(StagePlannerEmission)
    child = plan_calls(direct_plan(kind))[1][1]
    advertised = convert_to_openai_tool(draft.tools[name])["function"]["parameters"]
    assert set(advertised["required"]) == set(advertised["properties"]) == set(child)
    spec = advertised["properties"]["spec"]
    assert spec["type"] == "object" and set(child["spec"]) <= set(spec["properties"])
    # Some servers pass it on as text all the same.
    typed = answer(draft, name, **child), draft.children.copy()
    as_text = answer(draft, name, **{**child, "spec": json.dumps(child["spec"])}), draft.children
    assert typed[0].status == as_text[0].status == "success" and typed[1] == as_text[1]


def test_a_child_can_be_replaced_and_removed():
    from verifier.stage_emission import FinalCall, PlanDraft, StagePlannerEmission

    draft = PlanDraft(StagePlannerEmission)
    for key in ("a", "b", "c"):
        answer(draft, "submit_task", **task(key))
    replaced = {**task("a", promptPath="prompts/other.md"), "prompt": "Do it another way"}
    assert answer(draft, "submit_task", **replaced).content == 'Accepted ["a"]. The plan holds ["a", "b", "c"].'
    assert answer(draft, "remove_child", childKey="b").content == 'Removed ["b"]. The plan holds ["a", "c"].'
    assert answer(draft, "remove_child", childKey="b").status == "error"
    plan = draft.complete(FinalCall.model_validate(plan_calls(proposal())[-1][1]))
    assert [child.childKey for child in plan.manifest.children] == ["a", "c"]
    assert plan.taskPrompts == {"prompts/other.md": "Do it another way", "prompts/c.md": "Produce c.txt"}
    for key in ("a", "c"):
        answer(draft, "remove_child", childKey=key)
    assert answer(draft, "submit_stage", childKey="a", spec={"title": "A", "goal": "Deliver"}).status == "success"


def test_a_plan_is_not_completed_without_a_child_that_was_refused():
    """A planner that forgets a refused child would lose its work without a trace."""
    from verifier.stage_emission import FinalCall, PlanDraft, StagePlannerEmission

    final = FinalCall.model_validate(plan_calls(proposal())[-1][1])
    draft = PlanDraft(StagePlannerEmission)
    for key in ("a", "b"):
        answer(draft, "submit_task", **task(key))
    for key in ("a", "lost"):
        answer(draft, "submit_task", **task(key, filesTouched=[]))
    with pytest.raises(ValueError, match=r'\["a", "lost"\] was refused and is not in the plan'):
        draft.complete(final)
    answer(draft, "submit_task", **task("a"))
    assert answer(draft, "remove_child", childKey="lost").status == "success"
    assert [child.childKey for child in draft.complete(final).manifest.children] == ["a", "b"]


@pytest.mark.parametrize("change,diagnostic", [
    ("sibling", 'names no sibling ["missing"]'), ("cycle", "dependency cycle"), ("criteria", 'acceptance ID ["done"]'),
    ("empty", "requires explicit noWork"), ("no work", "nonempty work cannot claim noWork"),
])
def test_the_assembled_plan_meets_the_rules_that_span_children(change, diagnostic):
    from verifier.stage_emission import FinalCall, PlanDraft, StagePlannerEmission

    final = plan_calls(direct_plan("no work" if change == "no work" else "stages"))[-1][1]
    draft = PlanDraft(StagePlannerEmission)
    if change != "empty":
        first = after({"sibling": "missing", "cycle": "b"}[change]) if change in ("sibling", "cycle") else []
        answer(draft, "submit_task", **task("a", executionDependencies=first))
        answer(draft, "submit_task", **task("b", executionDependencies=after("a")))
    if change == "criteria":
        final["acceptance"] = final["acceptance"] * 2
    held = list(draft.children)
    with pytest.raises(ValueError) as rejected:
        draft.complete(FinalCall.model_validate(final))
    refusal = draft.refusal(draft.reason(rejected.value))
    assert diagnostic in refusal and f"The plan holds {json.dumps(held)}." in refusal
    assert list(draft.children) == held


def test_a_draft_accepts_the_reply_of_every_fixture_server():
    """The offline endpoints answer as a planner; a plan the worker refuses would
    end every qualification run at its first Stage."""
    import ast

    from verifier.stage_emission import PlanDraft, StagePlannerEmission

    for path in ("hack/probe-inference/inference_fixture.py", "scripts/stage-cpu-comparison/testdata/parent-reviewed-server.py",
                 "scripts/stage-qualification-admission/fixture_server.py"):
        tree = ast.parse((_repo_root() / path).read_text())
        tree.body = [node for node in tree.body if isinstance(node, ast.FunctionDef) and node.name == "reply_calls"]
        fixture = {}
        exec(compile(tree, path, "exec"), fixture)
        for kind in ("tasks", "stages", "no work"):
            body = direct_plan(kind)
            assert fixture["reply_calls"]("StagePlannerEmission", body) == plan_calls(body), path
            send(PlanDraft(StagePlannerEmission), body)
        assert fixture["reply_calls"]("git_read", {}) == [("git_read", {})]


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
    body["acceptance"][0]["description"] = "git status shows only out.txt"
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
        assert out["planQuestions"] == ['criterion ["done"] looks for uncommitted changes, but every check gets a clean checkout of committed work. '
                                        "Compare the base commit with the checked commit"]
    else:
        assert "stageProposal" not in out and out["terminalReason"] == "invalid_output"


def test_stage_agent_uses_read_tools_and_stage_response(monkeypatch):
    from verifier import agent
    from verifier.stage_emission import FinalCall, StagePlannerEmission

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
    assert captured["response_format"].schema is FinalCall
    assert {tool.name for tool in captured["tools"]} == {"git_read", "read_file", "submit_task", "submit_stage", "remove_child"}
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
        plan_questions=golden["planQuestions"],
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
