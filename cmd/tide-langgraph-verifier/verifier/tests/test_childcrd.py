"""Tests for verifier.childcrd — the ChildCRDSpec/ChildCRDEmission
structured-output schema (Phase 57 MIG-02): the five-Kind allowlist, the
author-vs-orchestrator field split, the MAX_EMITTED_CHILDREN bound, and the
serializer/parser round-trip.
"""

from __future__ import annotations

import json

import pydantic
import pytest

from verifier import childcrd

VALID_PLAN_SPEC = {"phaseRef": "phase-01"}
VALID_TASK_SPEC = {
    "planRef": "plan-01",
    "promptPath": "envelopes/planner-uid/children/task-01.json",
    "declaredOutputPaths": ["out.txt"],
    "filesTouched": ["out.txt"],
}


def _two_child_emission() -> dict:
    return {
        "children": [
            {"kind": "Plan", "name": "plan-01", "spec": VALID_PLAN_SPEC},
            {"kind": "Task", "name": "task-01", "spec": VALID_TASK_SPEC},
        ]
    }


def test_valid_two_child_emission_round_trips_with_exact_keys() -> None:
    emission = childcrd.parse_emission(_two_child_emission())

    dumped = childcrd.serialize_children(emission)

    assert len(dumped) == 2
    for child in dumped:
        assert set(child.keys()) == {"kind", "name", "spec"}
    assert dumped[0] == {"kind": "Plan", "name": "plan-01", "spec": VALID_PLAN_SPEC}
    assert dumped[1]["kind"] == "Task"
    assert dumped[1]["name"] == "task-01"


def test_valid_emission_parses_from_json_string_too() -> None:
    raw = json.dumps(_two_child_emission())

    emission = childcrd.parse_emission(raw)

    assert len(emission.children) == 2


def test_kind_configmap_rejected_by_allowlist() -> None:
    """The allowlist is structural, not advisory (T-57-02-01) — a Kind
    outside {Milestone,Phase,Plan,Task,Wave} must never parse."""
    payload = {"children": [{"kind": "ConfigMap", "name": "x", "spec": {}}]}

    with pytest.raises(childcrd.EmissionError):
        childcrd.parse_emission(payload)


def test_kind_secret_rejected_by_allowlist() -> None:
    """Same allowlist enforcement, a distinct disallowed Kind."""
    payload = {"children": [{"kind": "Secret", "name": "x", "spec": {}}]}

    with pytest.raises(childcrd.EmissionError):
        childcrd.parse_emission(payload)


def test_empty_name_rejected() -> None:
    payload = {"children": [{"kind": "Wave", "name": "", "spec": {"projectRef": "p", "waveIndex": 1}}]}

    with pytest.raises(childcrd.EmissionError):
        childcrd.parse_emission(payload)


def test_children_list_over_max_emitted_children_rejected() -> None:
    payload = {
        "children": [
            {"kind": "Wave", "name": f"wave-{i}", "spec": {"projectRef": "p", "waveIndex": i}}
            for i in range(childcrd.MAX_EMITTED_CHILDREN + 1)
        ]
    }

    with pytest.raises(childcrd.EmissionError):
        childcrd.parse_emission(payload)


def test_children_list_at_max_emitted_children_is_accepted() -> None:
    """Boundary check: exactly MAX_EMITTED_CHILDREN is the allowed ceiling,
    not an off-by-one-too-few rejection."""
    payload = {
        "children": [
            {"kind": "Wave", "name": f"wave-{i}", "spec": {"projectRef": "p", "waveIndex": i}}
            for i in range(childcrd.MAX_EMITTED_CHILDREN)
        ]
    }

    emission = childcrd.parse_emission(payload)

    assert len(emission.children) == childcrd.MAX_EMITTED_CHILDREN


def test_task_spec_field_absent_from_generated_taskspec_is_stripped_not_rejected() -> None:
    """Pins the validation path Task 2 chose: an unrecognized field inside
    `spec` is silently dropped by the model_validator's canonicalizing
    re-dump (D-14 — spec becomes the validated form), not preserved and not
    a rejection. A field the CRD schema doesn't know about must never reach
    a persisted children/<name>.json artifact."""
    spec_with_bogus_field = dict(VALID_TASK_SPEC, bogusField="this-field-does-not-exist-on-taskspec")
    payload = {"children": [{"kind": "Task", "name": "task-01", "spec": spec_with_bogus_field}]}

    emission = childcrd.parse_emission(payload)

    assert "bogusField" not in emission.children[0].spec
    assert emission.children[0].spec == VALID_TASK_SPEC


def test_serialized_child_never_carries_source_path_or_shared_context() -> None:
    """The author-vs-orchestrator field split, pinned as a test (T-57-02-02):
    a later 'helpful' field addition on ChildCRDSpec must fail CI."""
    emission = childcrd.parse_emission(_two_child_emission())

    dumped = childcrd.serialize_children(emission)

    for child in dumped:
        assert "sourcePath" not in child
        assert "sharedContext" not in child


def test_source_path_and_shared_context_cannot_be_authored_on_the_model() -> None:
    """Direct construction-time proof (not just the serialized-output proof
    above): the orchestrator-owned fields cannot even enter the model."""
    with pytest.raises(pydantic.ValidationError):
        childcrd.ChildCRDSpec.model_validate(
            {
                "kind": "Wave",
                "name": "wave-01",
                "spec": {"projectRef": "p", "waveIndex": 1},
                "sourcePath": "envelopes/x/children/wave-01.json",
            }
        )

    with pytest.raises(pydantic.ValidationError):
        childcrd.ChildCRDSpec.model_validate(
            {
                "kind": "Wave",
                "name": "wave-01",
                "spec": {"projectRef": "p", "waveIndex": 1},
                "sharedContext": "wave-scoped context",
            }
        )


def test_task_child_with_non_empty_prompt_validates() -> None:
    """Phase 63 plan 63-14: a Task child carrying a non-empty inline prompt
    is the ONLY model-authored field beyond kind/name/spec."""
    payload = {
        "children": [
            {"kind": "Task", "name": "task-01", "spec": VALID_TASK_SPEC, "prompt": "implement exactly this"}
        ]
    }

    emission = childcrd.parse_emission(payload)

    assert emission.children[0].prompt == "implement exactly this"


def test_non_task_child_with_non_empty_prompt_raises_emission_error() -> None:
    payload = {
        "children": [
            {"kind": "Plan", "name": "plan-01", "spec": VALID_PLAN_SPEC, "prompt": "a prompt on a non-Task kind"}
        ]
    }

    with pytest.raises(childcrd.EmissionError):
        childcrd.parse_emission(payload)


def test_prompt_over_byte_ceiling_raises_emission_error() -> None:
    oversized = "x" * (childcrd.MAX_PROMPT_BYTES + 1)
    payload = {"children": [{"kind": "Task", "name": "task-01", "spec": VALID_TASK_SPEC, "prompt": oversized}]}

    with pytest.raises(childcrd.EmissionError):
        childcrd.parse_emission(payload)


def test_prompt_at_byte_ceiling_is_accepted() -> None:
    """Boundary check: exactly MAX_PROMPT_BYTES is the allowed ceiling, not
    an off-by-one-too-few rejection."""
    at_ceiling = "x" * childcrd.MAX_PROMPT_BYTES
    payload = {"children": [{"kind": "Task", "name": "task-01", "spec": VALID_TASK_SPEC, "prompt": at_ceiling}]}

    emission = childcrd.parse_emission(payload)

    assert len(emission.children[0].prompt.encode("utf-8")) == childcrd.MAX_PROMPT_BYTES


def test_serialize_children_round_trips_prompt_verbatim() -> None:
    payload = {
        "children": [
            {"kind": "Task", "name": "task-01", "spec": VALID_TASK_SPEC, "prompt": "the exact executor instruction"}
        ]
    }
    emission = childcrd.parse_emission(payload)

    dumped = childcrd.serialize_children(emission)

    assert dumped[0]["prompt"] == "the exact executor instruction"


def test_serialize_children_omits_prompt_key_when_empty() -> None:
    """Mirrors pkg/dispatch.ChildCRDSpec's `prompt,omitempty` JSON tag — a
    child with no inline prompt serializes to exactly {kind, name, spec},
    byte-identical to every pre-63-14 emission."""
    emission = childcrd.parse_emission(_two_child_emission())

    dumped = childcrd.serialize_children(emission)

    for child in dumped:
        assert "prompt" not in child


def test_empty_prompt_does_not_require_task_kind() -> None:
    """The default empty prompt must never trip the Task-scoped-only
    rejection for a non-Task child that simply never authored one."""
    payload = {"children": [{"kind": "Wave", "name": "wave-01", "spec": {"projectRef": "p", "waveIndex": 1}}]}

    emission = childcrd.parse_emission(payload)

    assert emission.children[0].prompt == ""


def test_serialize_children_output_is_json_serializable_and_identical_for_both_consumers() -> None:
    """D-14: one serializer feeds both out.json's childCRDs array and
    children/<name>.json — call it once, assert both consumers would
    receive byte-identical dict content (not two independent derivations
    that could silently drift apart)."""
    emission = childcrd.parse_emission(_two_child_emission())

    dumped = childcrd.serialize_children(emission)

    # json.dumps must not raise (no non-serializable types survived the dump).
    out_json_payload = json.dumps({"childCRDs": dumped})
    children_dir_payloads = {child["name"]: json.dumps(child) for child in dumped}

    reparsed_out_json = json.loads(out_json_payload)
    for child in reparsed_out_json["childCRDs"]:
        assert json.loads(children_dir_payloads[child["name"]]) == child


@pytest.mark.parametrize("kind,parent", [("Plan", "phaseRef"), ("Phase", "milestoneRef"), ("Milestone", "projectRef")])
@pytest.mark.parametrize("field", ["generateFilter", "tournament"])
def test_planner_round_request_survives_validation_and_serialization(kind, parent, field):
    request = {"n": 2, "prompt": "Decompose this round into independently verifiable work."}
    emission = childcrd.parse_emission({"children": [
        {"kind": kind, "name": "round-child", "spec": {parent: "parent", field: request}}
    ]})
    assert childcrd.serialize_children(emission)[0]["spec"][field] == request
