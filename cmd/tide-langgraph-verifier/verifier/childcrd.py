"""ChildCRDSpec / ChildCRDEmission structured-output schema for the
write-capable LangGraph authoring image (Phase 57 MIG-02 / D-12 / D-14).

Kind-discriminated validation choice: ChildCRDSpec.kind sits ALONGSIDE spec,
not embedded inside it, so Pydantic's native
`Annotated[Union[...], Discriminator("kind")]` machinery does not directly
apply — that mechanism requires the discriminator literal to live on each
union member itself, and the generated verifier.models.*Spec classes carry
no such field (they are generated purely from each CRD's `.spec` schema).
This module therefore takes the fallback path the plan anticipates: `spec`
stays `dict[str, Any]`, and an explicit `model_validator` looks up the
matching generated `*Spec` class by `kind` and validates `spec` against it,
raising on failure. This still gets full per-Kind structural typing sourced
from the single generated schema (D-12's zero-hand-mirror-drift guarantee)
without fighting Pydantic's discriminated-union field-placement assumption.

Note: the generated `*Spec` classes mirror the REAL CRD schema exactly,
including fields the orchestrator overwrites at materialization time
regardless of what a planner authors (internal/reporter/materialize.go's
stampParentRef stamps every Kind's parent-ref field; the Task branch also
stamps `Spec.PromptPath` from `ChildCRDSpec.SourcePath`, never from the
model). A model must still supply SOME schema-valid placeholder for these —
this is not a new constraint this phase introduces: the CLI planner already
authors a parent-ref value today that materialize.go unconditionally
discards and overwrites. D-12 deliberately validates against the real
schema, not a hand-relaxed variant, to keep zero drift from the CRD.
"""

from __future__ import annotations

from typing import Any, Literal

import pydantic

from verifier.models import MilestoneSpec, PhaseSpec, PlanSpec, TaskSpec, WaveSpec

# ChildKind mirrors internal/reporter/materialize.go's ChildKindAllowlist —
# a DEFENSE-IN-DEPTH layer at the LLM structured-output boundary (T-57-02-01).
# It does NOT replace the controller-side allowlist check in
# MaterializeChildCRDs, which remains the authoritative T-308 mitigation.
ChildKind = Literal["Milestone", "Phase", "Plan", "Task", "Wave"]

_SPEC_MODEL_BY_KIND: dict[str, type[pydantic.BaseModel]] = {
    "Milestone": MilestoneSpec,
    "Phase": PhaseSpec,
    "Plan": PlanSpec,
    "Task": TaskSpec,
    "Wave": WaveSpec,
}

# T-57-02-03 (Denial of Service): bounds a single emission's children list so
# one runaway structured-output call cannot produce an unbounded document.
# Per-shape tidepool ceilings remain enforced controller-side (Phase 56).
MAX_EMITTED_CHILDREN = 200

# T-63-14-02 (Denial of Service): the per-child inline-Prompt byte ceiling,
# matching internal/reporter/materialize.go's maxSharedContextBytes exactly
# (both languages must agree). Enforced on UTF-8 ENCODED byte length, not
# Python's character count — a multi-byte-character prompt must not slip
# past the Go side's byte-length check.
MAX_PROMPT_BYTES = 64 * 1024

# 63-14 relap gap-closure: the level-scoped inline planning-artifact byte
# ceiling, matching internal/reporter/materialize.go's
# maxPlanningArtifactBytes exactly (both languages must agree, same
# discipline as MAX_PROMPT_BYTES above). Enforced on UTF-8 ENCODED byte
# length.
MAX_PLANNING_ARTIFACT_BYTES = 64 * 1024


class EmissionError(ValueError):
    """Raised by [parse_emission] on any parse/validation failure. Callers
    must fail-closed on this — never fall back to a partially-populated or
    empty ChildCRDEmission that could read as a legitimate leaf planner
    (mirrors verdict.classify_verdict's fail-closed discipline)."""


class ChildCRDSpec(pydantic.BaseModel):
    """One child CRD declaration a planner emits. The model-authored field
    split is now THREE-WAY (Phase 63 plan 63-14): `kind`/`name`/`spec` — the
    original three — PLUS `prompt`, a Task-scoped inline executor
    instruction. `sourcePath` and `sharedContext` remain
    subagent/orchestrator-stamped at materialization and still MUST NOT
    appear on this model (the author-vs-orchestrator split for those two
    fields is settled, not re-decided this phase). `extra="forbid"` makes
    that a structural guarantee, not a convention: any attempt to smuggle
    either field (or any other unrecognized key) through this schema fails
    validation.

    `prompt` exists because an ordinary (non-rung) plan-level LangGraph
    planner has no worktree/file-write tool (D-A4: it stays structurally
    read-only of the repo) and so cannot populate `sourcePath` the way the
    CLI subagent's PVC file read or a rung-marked write-capable sibling can.
    TaskSpec itself has no `prompt` destination field — the executor
    instruction lives at `.spec.prompt` inside a PVC-resident artifact file
    the orchestrator (never the model) writes. `prompt` never reaches etcd;
    only the resulting `promptPath` the orchestrator stamps does.
    """

    model_config = pydantic.ConfigDict(extra="forbid")

    kind: ChildKind
    name: str = pydantic.Field(min_length=1)
    spec: dict[str, Any]
    prompt: str = pydantic.Field(
        default="",
        description=(
            "The child Task's complete executor instruction, carried inline "
            "because TaskSpec has no prompt field of its own. Task-scoped "
            "only — a non-Task kind carrying a non-empty prompt fails "
            "validation. Bounded to MAX_PROMPT_BYTES UTF-8 bytes."
        ),
    )

    @pydantic.model_validator(mode="after")
    def _validate_spec_against_kind(self) -> "ChildCRDSpec":
        spec_model = _SPEC_MODEL_BY_KIND[self.kind]
        try:
            validated = spec_model.model_validate(self.spec)
        except pydantic.ValidationError as exc:
            raise ValueError(
                f"spec does not match the generated {spec_model.__name__} schema "
                f"for kind {self.kind!r}: {exc}"
            ) from exc
        # D-14: `spec` becomes the CANONICAL validated form — a field the
        # generated schema does not recognize is dropped here, not merely
        # tolerated, so a persisted children/*.json stays "a serialization
        # of validated output, never a parse source" at the field-content
        # level too, not only at the file-vs-structured-output level.
        self.spec = validated.model_dump(mode="json", by_alias=True, exclude_none=True)
        return self

    @pydantic.model_validator(mode="after")
    def _validate_prompt(self) -> "ChildCRDSpec":
        """T-63-14-04/T-63-14-02: fail-closed sibling to
        `_validate_spec_against_kind` — a non-empty `prompt` on a non-Task
        kind, or a `prompt` exceeding MAX_PROMPT_BYTES UTF-8 bytes, both
        raise here rather than reaching serialize_children/out.json."""
        if not self.prompt:
            return self
        if self.kind != "Task":
            raise ValueError(
                f"child {self.name!r} kind {self.kind!r} carries a non-empty prompt; "
                "inline prompts are Task-scoped only"
            )
        prompt_bytes = len(self.prompt.encode("utf-8"))
        if prompt_bytes > MAX_PROMPT_BYTES:
            raise ValueError(
                f"child {self.name!r} prompt size {prompt_bytes} bytes exceeds "
                f"MAX_PROMPT_BYTES ({MAX_PROMPT_BYTES}); refusing — T-63-14-02 etcd DoS guard"
            )
        return self


class ChildCRDEmission(pydantic.BaseModel):
    """The structured-output document a write-capable planner's
    `ToolStrategy` call produces — the exact list-field shape
    `verdict.GateDecision.findings` already proves works with `ToolStrategy`
    (D-02).

    `planning_markdown` (63-14 relap gap-closure) is a level-scoped sibling
    of `children` — the complete planning document for THIS dispatch's own
    decomposition (the MILESTONE.md/phase-brief/PLAN.md-equivalent content),
    not a per-child field. An ORDINARY (non-rung) planner has no file-write
    tool at all (D-A4) and so has no other channel to satisfy
    `internal/controller/artifact_push.go`'s `plannerMaterialized` invariant
    — see that field's own doc comment on
    `pkg/dispatch.EnvelopeOut.PlanningArtifact` for the full rationale. A
    rung-marked write-capable planner sibling already writes its own *.md
    via its worktree and is not required to populate this (see
    `planner_prompt.render_planner_system_prompt`'s `rung`-gated
    instruction)."""

    children: list[ChildCRDSpec] = pydantic.Field(
        default_factory=list, max_length=MAX_EMITTED_CHILDREN
    )
    planning_markdown: str = pydantic.Field(
        default="",
        description=(
            "The complete planning document for THIS dispatch's own "
            "decomposition (MILESTONE.md/phase-brief/PLAN.md-equivalent "
            "content) — a sibling of children, not a per-child field. "
            "Bounded to MAX_PLANNING_ARTIFACT_BYTES UTF-8 bytes."
        ),
    )

    @pydantic.model_validator(mode="after")
    def _validate_planning_markdown(self) -> "ChildCRDEmission":
        """63-14 relap gap-closure: fail-closed sibling to
        `ChildCRDSpec._validate_prompt` — a `planning_markdown` exceeding
        MAX_PLANNING_ARTIFACT_BYTES UTF-8 bytes raises here rather than
        reaching out.json."""
        if not self.planning_markdown:
            return self
        content_bytes = len(self.planning_markdown.encode("utf-8"))
        if content_bytes > MAX_PLANNING_ARTIFACT_BYTES:
            raise ValueError(
                f"planning_markdown size {content_bytes} bytes exceeds "
                f"MAX_PLANNING_ARTIFACT_BYTES ({MAX_PLANNING_ARTIFACT_BYTES}); "
                "refusing — 63-14 relap PVC DoS guard"
            )
        return self


def serialize_children(emission: ChildCRDEmission) -> list[dict]:
    """The ONE serializer both `out.json`'s `childCRDs` array and
    `children/<name>.json` each consume (D-14) — structurally enforces "the
    files are a serialization of validated output, never a parse source"
    rather than leaving that a convention two call sites could drift apart
    on.

    An empty `prompt` (the default for every child that does not carry an
    inline prompt) is dropped from the dumped dict entirely — mirroring
    pkg/dispatch.ChildCRDSpec's `prompt,omitempty` JSON tag on the Go side,
    so a child with no inline prompt still serializes to exactly
    `{kind, name, spec}`, byte-identical to every pre-63-14 emission."""
    dumped = []
    for child in emission.children:
        entry = child.model_dump(by_alias=True, exclude_none=True)
        if not entry.get("prompt"):
            entry.pop("prompt", None)
        dumped.append(entry)
    return dumped


def parse_emission(raw: str | dict) -> ChildCRDEmission:
    """Parse raw as a ChildCRDEmission, fail-closed exactly like
    `verdict.classify_verdict`: any parse/validation failure raises
    EmissionError carrying the pydantic message — never returns a
    partially-populated object, and never returns an empty emission that
    could read as a legitimate (if childless) leaf planner."""
    try:
        if isinstance(raw, str):
            return ChildCRDEmission.model_validate_json(raw)
        return ChildCRDEmission.model_validate(raw)
    except (pydantic.ValidationError, ValueError, TypeError) as exc:
        raise EmissionError(str(exc)) from exc
