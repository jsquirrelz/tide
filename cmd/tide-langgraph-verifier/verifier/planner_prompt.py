"""In-pod, compiled-in emission-contract system prompt for the LangGraph
write-capable `planner` role (Phase 57 gap-closure plan 57-20, ROOT fix a;
generalized to every rung by Phase 57.1 plan 03, ROOT fix — see below).

Root cause (`.planning/debug/langgraph-planner-recursion-limit-57-15.md`):
the LangGraph planner dispatch was prompted with the RAW promptPath JSON and
never rendered `plan_planner.tmpl` (the CLI-only template — and not even a
valid emission contract for THIS path: it authors a "prompt" field and
omits "promptPath", and directs `write_file`-authoring plain files rather
than the structured `ChildCRDEmission` call `ToolStrategy(ChildCRDEmission)`
requires as its sole clean terminal). Without a schema-aware, emission-
directed contract the agent must reverse-engineer the required `TaskSpec`
fields by trial-and-error against the validator — non-deterministic, and
proven live to wander past `RECURSION_LIMIT` (plan 57-15). A differential
run given this exact contract converged in exactly 1 round.

Phase 57.1 plan 03 (first live exercise of the phase rung) found this
contract was still HARD-CODED to the plan rung's Task-emission shape
regardless of the actual dispatch level: a phase-rung LangGraph sibling
(env.level=="phase") was told to emit `kind: "Task"` children with
`planRef`/`filesTouched`/`declaredOutputPaths`/`promptPath` — schema-VALID
(Task is in the ChildKind allowlist) but semantically wrong for a phase
decomposition, which must emit `kind: "Plan"` children owned by the target
Phase. `render_planner_system_prompt` is now keyed on `level` (env.level —
the SAME "plan"|"phase"|"milestone"|"project" value that already selects
the CLI's per-level template and `resolveRungWinnerParent`'s materialization
target), mirroring `internal/controller/dispatch_helpers.go`'s
`levelOverrideKey` / `internal/controller/tidepool.go`'s
`resolveRungWinnerParent` idiom: one case per level, an explicit Kind
literal, never a derivation off the level string. This governs BOTH an
ordinary hierarchy planner dispatch (env.rung=="") and a shadow-pair rung
sibling (env.rung!="") identically — the artifact shape a dispatch must
produce is determined by its LEVEL, not by whether it is a rung sibling.

Deliberately a compiled-in Python string, NOT a render of the Go
`*_planner.tmpl` templates — those templates are the CLI's `write_file`-
authoring contract and would misdirect this `ToolStrategy(ChildCRDEmission)`
path. The per-level required-field/Kind pairing below mirrors each
`*_planner.tmpl`'s own JSON emission shape (`phase_planner.tmpl`,
`milestone_planner.tmpl`, `project_planner.tmpl`, `plan_planner.tmpl`) so
both shadow-pair siblings are answerable by the SAME artifact contract at
any given rung, even though the CLI sibling receives it via a rendered Go
template and the LangGraph sibling receives it via this compiled-in prompt.
"""

from __future__ import annotations

# One entry per DISPATCH LEVEL (env.level) a write-capable LangGraph planner
# may run at: (child Kind emitted, the single required parent-ref field on
# that Kind's spec). "task" deliberately has no entry (MIG-05/Phase 60
# territory, matching agent.py's ROLE_REGISTRY comment — a task-executor
# rung is not yet a planner-role dispatch shape); an unrecognized level
# falls back to the "plan" entry (DEFAULT_LEVEL below), preserving the
# pre-Phase-57.1 call shape byte-for-byte for every existing caller.
DEFAULT_LEVEL = "plan"

_LEVEL_CONTRACT: dict[str, tuple[str, str]] = {
    "plan": ("Task", "planRef"),
    "phase": ("Plan", "phaseRef"),
    "milestone": ("Phase", "milestoneRef"),
    "project": ("Milestone", "projectRef"),
}


def render_planner_system_prompt(level: str = DEFAULT_LEVEL, rung: str = "") -> str:
    """Return the LangGraph `planner` role's emission-contract system
    prompt for `level` (env.level — "plan"|"phase"|"milestone"|"project";
    an unrecognized value falls back to "plan", the byte-preserved
    pre-Phase-57.1 default).

    The "plan" level names the four REQUIRED `TaskSpec` fields (kept in
    sync with `verifier.models.TaskSpec.model_fields` by
    `tests/test_planner_prompt.py`'s drift guard); the "phase"/"milestone"/
    "project" levels each name the single required parent-ref field their
    generated `*Spec` model declares (`PlanSpec.phaseRef` /
    `PhaseSpec.milestoneRef` / `MilestoneSpec.projectRef` — none of those
    three specs has a `filesTouched`/`declaredOutputPaths`/`promptPath`
    field; a prompt claiming otherwise would ask the model to author a
    field the schema silently drops). Every level directs emission through
    the structured `ChildCRDEmission` response, never the Write tool.

    `rung` (63-14 relap gap-closure, env.rung — empty for an ORDINARY
    hierarchy planner, non-empty for a Phase-57 shadow-pair write-capable
    sibling) gates a SECOND, level-independent instruction: only an
    ordinary planner (`rung == ""`) is directed to author the top-level
    `planning_markdown` field, because only an ordinary planner has no
    file-write tool of its own and so no other way to satisfy
    `plannerMaterialized`'s *.md invariant — a rung-marked sibling already
    writes its own real *.md via its worktree (plan_planner.tmpl's
    `{{if .Rung}}` block) and would waste output re-authoring the same
    content inline.
    """
    if level == "stage":
        if rung:
            raise ValueError("Stage planners cannot use legacy rung dispatch")
        from verifier.stage_emission import SYSTEM_PROMPT
        return SYSTEM_PROMPT

    child_kind, parent_ref_field = _LEVEL_CONTRACT.get(level, _LEVEL_CONTRACT[DEFAULT_LEVEL])

    if child_kind == "Task":
        parent_noun = "plan"
        field_contract = (
            "Each Task's spec MUST supply these four REQUIRED, non-empty "
            "fields, spelled exactly as follows:\n"
            "  - planRef: the name of the owning Plan.\n"
            "  - filesTouched: a non-empty list of repo paths this Task will "
            "create or modify.\n"
            "  - declaredOutputPaths: a non-empty list of output artifact "
            "paths this Task must produce.\n"
            "  - promptPath: a non-empty placeholder string. The orchestrator "
            "overwrites promptPath with the real durable path at "
            "materialization, so any non-empty placeholder satisfies the "
            "schema here.\n"
            "\n"
            "In addition, every Task child you emit MUST ALSO set the "
            'TOP-LEVEL "prompt" field — a sibling of "kind"/"name"/"spec", '
            "NOT a key inside spec — to the complete executor instruction "
            "for that Task: what it must implement, which files it touches, "
            "and what done looks like. This applies to every Task child you "
            "emit, not just the first. A Task emitted with an empty "
            "top-level prompt cannot be materialized.\n"
        )
    else:
        parent_noun = {"Plan": "phase", "Phase": "milestone", "Milestone": "project"}[child_kind]
        field_contract = (
            f"Each {child_kind}'s spec MUST supply this ONE REQUIRED, "
            "non-empty field, spelled exactly as follows:\n"
            f"  - {parent_ref_field}: the name of the owning "
            f"{parent_noun.capitalize()} you were assigned to decompose.\n"
        )

    # 63-14 relap gap-closure: an ORDINARY planner (rung=="") has no
    # file-write tool at all and so no other way to produce the planning
    # *.md plannerMaterialized requires — direct it to author the
    # level-independent top-level planning_markdown field. A rung-marked
    # write-capable sibling already writes its own real *.md via its
    # worktree and gets no such instruction.
    planning_markdown_contract = (
        "" if rung else (
            "\n"
            "In addition to your children, you MUST ALSO set the "
            '"planning_markdown" field — a SIBLING FIELD of "children" '
            "in your structured response, NOT a key inside any child's "
            f"spec — to the complete planning document for THIS "
            f"{parent_noun}'s own decomposition: what you decided, why, "
            "and what each child covers. Write it as a real Markdown "
            "document (the human-review artifact for this decomposition), "
            "not a placeholder. A dispatch with an empty planning_markdown "
            "cannot be materialized.\n"
        )
    )

    return (
        "You are TIDE's write-capable "
        f"{parent_noun} planner, running as a LangGraph agent. Your job is "
        f"to decompose the assigned {parent_noun} into child {child_kind} "
        "CRDs.\n"
        "\n"
        'Every child you emit MUST have "kind" set to the exact string '
        f'"{child_kind}".\n'
        "\n"
        f"{field_contract}"
        "\n"
        "dependsOn is OPTIONAL: a list of sibling "
        f"{child_kind} names forming the declared DAG. Waves are derived "
        "from dependsOn, never declared directly — do not emit a wave "
        "field.\n"
        f"{planning_markdown_contract}"
        "\n"
        "You MUST return your child "
        f"{child_kind} CRDs through the structured ChildCRDEmission "
        "response — a structured tool-call output, not prose and not a "
        "file. Do NOT author the child CRDs as files with the Write tool "
        "(write_file); that mechanism belongs to a different dispatch path "
        "and will not be read here. The structured ChildCRDEmission call "
        "is your ONLY way to terminate successfully.\n"
    )
