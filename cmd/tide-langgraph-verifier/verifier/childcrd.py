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


class EmissionError(ValueError):
    """Raised by [parse_emission] on any parse/validation failure. Callers
    must fail-closed on this — never fall back to a partially-populated or
    empty ChildCRDEmission that could read as a legitimate leaf planner
    (mirrors verdict.classify_verdict's fail-closed discipline)."""


class ChildCRDSpec(pydantic.BaseModel):
    """One child CRD declaration a planner emits. Mirrors
    pkg/dispatch.ChildCRDSpec's MODEL-AUTHORED fields exactly: Kind/Name/
    Spec only. `SourcePath` and `SharedContext` MUST NOT appear on this
    model — both are subagent/orchestrator-stamped at materialization, never
    model-authored (the author-vs-orchestrator field split is settled, not
    re-decided this phase). `extra="forbid"` makes that a structural
    guarantee, not a convention: any attempt to smuggle either field (or any
    other unrecognized key) through this schema fails validation.
    """

    model_config = pydantic.ConfigDict(extra="forbid")

    kind: ChildKind
    name: str = pydantic.Field(min_length=1)
    spec: dict[str, Any]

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


class ChildCRDEmission(pydantic.BaseModel):
    """The structured-output document a write-capable planner's
    `ToolStrategy` call produces — the exact list-field shape
    `verdict.GateDecision.findings` already proves works with `ToolStrategy`
    (D-02)."""

    children: list[ChildCRDSpec] = pydantic.Field(
        default_factory=list, max_length=MAX_EMITTED_CHILDREN
    )


def serialize_children(emission: ChildCRDEmission) -> list[dict]:
    """The ONE serializer both `out.json`'s `childCRDs` array and
    `children/<name>.json` each consume (D-14) — structurally enforces "the
    files are a serialization of validated output, never a parse source"
    rather than leaving that a convention two call sites could drift apart
    on."""
    return [child.model_dump(by_alias=True, exclude_none=True) for child in emission.children]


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
