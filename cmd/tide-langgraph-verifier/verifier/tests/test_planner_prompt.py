"""Tests for verifier.planner_prompt (Phase 57 gap-closure plan 57-20, ROOT
fix a; generalized to every rung by Phase 57.1 plan 03, ROOT fix) — the
LangGraph planner's emission-contract system prompt."""

from __future__ import annotations

import pytest

from verifier.models import MilestoneSpec, PhaseSpec, PlanSpec, TaskSpec
from verifier.planner_prompt import render_planner_system_prompt


def test_names_every_taskspec_required_field() -> None:
    """Drift guard: computed from TaskSpec.model_fields, never hardcoded —
    a future schema change that adds/removes a required field must fail
    this test until the prompt is updated to match."""
    prompt = render_planner_system_prompt()

    required_fields = [
        name for name, field in TaskSpec.model_fields.items() if field.is_required()
    ]

    assert required_fields, "TaskSpec must have at least one required field for this guard to mean anything"
    for field_name in required_fields:
        assert field_name in prompt, f"required TaskSpec field {field_name!r} missing from planner prompt"


def test_states_kind_must_be_task() -> None:
    prompt = render_planner_system_prompt()

    assert '"Task"' in prompt
    assert "kind" in prompt


def test_directs_structured_childcrdemission_not_write_tool() -> None:
    prompt = render_planner_system_prompt()

    assert "ChildCRDEmission" in prompt
    assert "structured" in prompt
    assert "Write tool" in prompt
    assert "write_file" in prompt
    # It must instruct AGAINST authoring via the Write tool, not merely
    # mention it — "not" or "NOT" must appear near the Write-tool clause.
    assert "Do NOT" in prompt


def test_promptpath_placeholder_is_non_empty_and_overwritten() -> None:
    prompt = render_planner_system_prompt()

    assert "promptPath" in prompt
    assert "placeholder" in prompt
    assert "materialization" in prompt


def test_dependson_is_optional_sibling_dag_waves_derived() -> None:
    prompt = render_planner_system_prompt()

    assert "dependsOn" in prompt
    assert "OPTIONAL" in prompt
    assert "derived" in prompt


def test_returns_non_empty_string() -> None:
    prompt = render_planner_system_prompt()

    assert isinstance(prompt, str)
    assert prompt.strip()


def test_default_level_is_plan_byte_identical_to_explicit_plan() -> None:
    """Backward-compat guard: every pre-Phase-57.1 caller omitted `level`
    entirely — the default must stay the Task/plan-rung contract exactly."""
    assert render_planner_system_prompt() == render_planner_system_prompt("plan")


@pytest.mark.parametrize(
    ("level", "child_kind", "parent_ref_field", "spec_model"),
    [
        ("phase", "Plan", "phaseRef", PlanSpec),
        ("milestone", "Phase", "milestoneRef", PhaseSpec),
        ("project", "Milestone", "projectRef", MilestoneSpec),
    ],
)
def test_hierarchy_levels_name_the_correct_kind_and_parent_ref(
    level: str, child_kind: str, parent_ref_field: str, spec_model
) -> None:
    """Phase 57.1 plan 03 (first live exercise of the phase rung): a
    phase-rung LangGraph sibling was told to emit kind="Task" (the plan
    rung's contract) instead of kind="Plan" — schema-valid but semantically
    wrong. Each hierarchy level must now name its OWN Kind + the exact
    required parent-ref field its generated Spec model declares."""
    prompt = render_planner_system_prompt(level)

    assert f'"{child_kind}"' in prompt
    assert '"Task"' not in prompt
    assert parent_ref_field in prompt

    required_fields = [
        name for name, field in spec_model.model_fields.items() if field.is_required()
    ]
    assert required_fields == [parent_ref_field], (
        f"{spec_model.__name__} required-field set drifted from the single "
        f"{parent_ref_field!r} this prompt names — update render_planner_system_prompt"
    )


@pytest.mark.parametrize("level", ["phase", "milestone", "project"])
def test_hierarchy_levels_never_mention_task_only_fields(level: str) -> None:
    """The Task-only fields (filesTouched/declaredOutputPaths/promptPath)
    do not exist on PlanSpec/PhaseSpec/MilestoneSpec — asking a hierarchy
    level to author them would ask for a field the schema silently drops."""
    prompt = render_planner_system_prompt(level)

    assert "filesTouched" not in prompt
    assert "declaredOutputPaths" not in prompt
    assert "promptPath" not in prompt


@pytest.mark.parametrize("level", ["phase", "milestone", "project"])
def test_hierarchy_levels_still_direct_structured_emission(level: str) -> None:
    prompt = render_planner_system_prompt(level)

    assert "ChildCRDEmission" in prompt
    assert "structured" in prompt
    assert "Write tool" in prompt
    assert "write_file" in prompt
    assert "Do NOT" in prompt
    assert "dependsOn" in prompt
    assert "OPTIONAL" in prompt
    assert "derived" in prompt


def test_unrecognized_level_falls_back_to_plan() -> None:
    assert render_planner_system_prompt("bogus-level") == render_planner_system_prompt("plan")


def test_plan_level_names_the_top_level_prompt_field() -> None:
    """Phase 63 plan 63-14: the plan-level (Task-emitting) contract must
    direct the model to set a TOP-LEVEL "prompt" field — a sibling of
    kind/name/spec, not a key inside spec — so an ordinary planner's Task
    children can materialize (the LangGraph image has no worktree/file-write
    tool to populate sourcePath the way the CLI subagent does)."""
    prompt = render_planner_system_prompt("plan")

    assert '"prompt"' in prompt
    assert "TOP-LEVEL" in prompt
    assert "every Task child you emit" in prompt


@pytest.mark.parametrize("level", ["phase", "milestone", "project"])
def test_hierarchy_levels_never_mention_the_top_level_prompt_field(level: str) -> None:
    """The phase/milestone/project levels emit Plan/Phase/Milestone
    children, none of which have a prompt destination — asking them to
    author a top-level "prompt" field would ask for something materialize.go
    never reads for those Kinds."""
    prompt = render_planner_system_prompt(level)

    assert "TOP-LEVEL" not in prompt
    assert "every Task child you emit" not in prompt


# ---------------------------------------------------------------------------
# 63-14 relap gap-closure: the rung-gated planning_markdown instruction.
# ---------------------------------------------------------------------------


@pytest.mark.parametrize("level", ["plan", "phase", "milestone", "project"])
def test_ordinary_planner_every_level_directs_planning_markdown(level: str) -> None:
    """rung=="" (the default — an ordinary hierarchy planner) must be
    directed to author the level-independent top-level planning_markdown
    field, at every level, because only an ordinary planner has no
    file-write tool of its own to otherwise satisfy plannerMaterialized."""
    prompt = render_planner_system_prompt(level)

    assert '"planning_markdown"' in prompt
    assert "SIBLING FIELD" in prompt
    assert "children" in prompt
    assert "planning_markdown cannot be materialized" in prompt


@pytest.mark.parametrize("level", ["plan", "phase", "milestone", "project"])
@pytest.mark.parametrize("rung", ["plan", "phase", "milestone", "project"])
def test_rung_planner_never_mentions_planning_markdown(level: str, rung: str) -> None:
    """A rung-marked write-capable planner sibling already writes its own
    real *.md via its worktree (plan_planner.tmpl's {{if .Rung}} block) —
    directing it to ALSO author planning_markdown would waste output
    re-authoring the same content inline."""
    prompt = render_planner_system_prompt(level, rung)

    assert "planning_markdown" not in prompt


def test_rung_default_is_empty_string_ordinary_planner_byte_identical() -> None:
    """Backward-compat guard: every pre-63-14-relap caller omitted `rung`
    entirely — the default must stay the ordinary-planner contract exactly."""
    assert render_planner_system_prompt("plan") == render_planner_system_prompt("plan", "")
