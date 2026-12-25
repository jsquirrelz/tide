"""Bounded Stage authoring transport; admission remains controller-owned."""

from __future__ import annotations

import hashlib
import json
from graphlib import CycleError, TopologicalSorter
from pathlib import PurePosixPath

import pydantic
from pydantic import field_validator, model_validator

from verifier.models.stage_planner_emission import Manifest, Manifest1
from verifier.models.stage_planner_emission import (
    StagePlannerEmission as GeneratedEmission,
)
from verifier.stage_task_check import CheckError, _duplicates, _git, _shown

MAX_EMISSION_BYTES = 1024 * 1024
MAX_MANIFEST_BYTES = 262144
MAX_TEXT_BYTES = 65536
MAX_CHILDREN = 16
MAX_EVIDENCE_BYTES = 2 * 1024 * 1024


def _relative_path(path: str) -> bool:
    return (
        bool(path)
        and len(path) <= 1024
        and "\\" not in path
        and not any(ord(character) < 32 or ord(character) == 127 for character in path)
        and not PurePosixPath(path).is_absolute()
        and all(part not in ("", ".", "..") for part in path.split("/"))
    )


def _check_tidepools(children: list[dict]) -> None:
    """Mirrors validateTaskProposalTidepool and taskMemberKeys in internal/stage."""
    members = len(children)
    for child in children:
        pool = child["spec"].get("tidepool")
        if pool is None:
            continue
        n, where = pool["n"], f"Task {_shown([child['childKey']])}"
        overrides = pool.get("siblingOverrides")
        if overrides and len(overrides) != n:
            raise ValueError(f"{where}: siblingOverrides has {len(overrides)} entries for n={n}")
        if pool.get("reduce") is None:
            raise ValueError(f"{where}: tidepool requires reduce")
        if pool["reduce"]["minSuccess"] > n:
            raise ValueError(f"{where}: minSuccess {pool['reduce']['minSuccess']} exceeds n={n}")
        members += n
    if members > MAX_CHILDREN:
        raise ValueError(f"{members} children after tidepool expansion; at most {MAX_CHILDREN}")


def _check_siblings(children: list[dict]) -> None:
    keys = {child["childKey"] for child in children}
    for field in ("planningPrerequisites", "executionDependencies"):
        graph = {
            child["childKey"]: [d["childKey"] for d in child["spec"].get(field, []) if d.get("childKey")]
            for child in children
        }
        if unknown := sorted({name for names in graph.values() for name in names} - keys):
            raise ValueError(f"{field} names no sibling {_shown(unknown)}")
        try:
            TopologicalSorter(graph).prepare()
        except CycleError as exc:
            raise ValueError(f"{field} has a dependency cycle {_shown(exc.args[1])}") from exc


def _check_overlap(children: list[dict]) -> None:
    """Two Tasks that change one path must be ordered, or integration conflicts."""
    after = {
        child["childKey"]: {d["childKey"] for d in child["spec"].get("executionDependencies", []) if d.get("childKey")}
        for child in children
    }
    for key in TopologicalSorter(after).static_order():
        after[key] = after[key].union(*(after[name] for name in after[key]))
    for n, second in enumerate(children):
        for first in children[:n]:
            keys = [first["childKey"], second["childKey"]]
            if keys[0] in after[keys[1]] or keys[1] in after[keys[0]]:
                continue
            shared = [
                path for path in first["spec"]["filesTouched"]
                if any(path == other or path.startswith(other + "/") or other.startswith(path + "/")
                       for other in second["spec"]["filesTouched"])
            ]
            if shared:
                raise ValueError(
                    f"Tasks {_shown(keys)} both change {_shown(shared)}: merge them into one Task, "
                    "or order them with an execution dependency"
                )


class StagePlannerEmission(GeneratedEmission):
    @field_validator("manifest", mode="before")
    @classmethod
    def validate_declared_mode(cls, manifest):
        """Report only the declared mode's errors. The union checks both
        shapes, so a rejected task manifest was told to use 'stages'."""
        mode = manifest.get("childMode") if isinstance(manifest, dict) else None
        if mode not in ("stages", "tasks"):
            return manifest
        try:
            return (Manifest if mode == "stages" else Manifest1).model_validate(manifest)
        except pydantic.ValidationError as exc:
            shown = [f"{'.'.join(map(str, e['loc']))}: {e['msg']}" for e in exc.errors()[:MAX_CHILDREN]]
            raise ValueError(f"manifest with childMode {mode}: {'; '.join(shown)}") from None

    @model_validator(mode="after")
    def validate_transport(self):
        body = self.model_dump(mode="json", exclude_none=True)
        manifest = body["manifest"]
        children = manifest["children"]
        if (
            len(json.dumps(manifest, ensure_ascii=False).encode("utf-8"))
            > MAX_MANIFEST_BYTES
        ):
            raise ValueError("Stage manifest exceeds byte limit")
        if len(body["planningMarkdown"].encode("utf-8")) > MAX_TEXT_BYTES:
            raise ValueError("Stage planning document exceeds byte limit")
        keys = [child["childKey"] for child in children]
        if duplicate := _duplicates(keys):
            raise ValueError(f"duplicate Stage manifest child key {_shown(duplicate)}")
        ids = [item["id"] for item in body["acceptance"]]
        if duplicate := _duplicates(ids):
            raise ValueError(f"duplicate Stage acceptance ID {_shown(duplicate)}")
        if bool(children) == bool(body.get("noWork")):
            raise ValueError(
                "empty Stage manifest requires explicit noWork evidence; nonempty work cannot claim noWork"
            )
        prompts = body.get("taskPrompts") or {}
        paths = (
            [child["spec"]["promptPath"] for child in children]
            if manifest["childMode"] == "tasks"
            else []
        )
        if len(paths) != len(set(paths)) or set(prompts) != set(paths):
            differences = (
                ("missing", [path for path in dict.fromkeys(paths) if path not in prompts]),
                ("unexpected", [path for path in prompts if path not in paths]),
                ("duplicate", _duplicates(paths)),
            )
            raise ValueError(
                "taskPrompts must match every Task promptPath exactly: "
                + "; ".join(f"{label} {_shown(values)}" for label, values in differences if values)
            )
        for path, prompt in prompts.items():
            if not _relative_path(path) or len(prompt.encode("utf-8")) > MAX_TEXT_BYTES:
                raise ValueError("invalid Task prompt path or byte size")
        for child in children:
            for field in ("planningPrerequisites", "executionDependencies"):
                seen = set()
                for dependency in child["spec"].get(field, []):
                    if bool(dependency.get("childKey")) == bool(
                        dependency.get("target")
                    ):
                        raise ValueError(
                            "dependency requires exactly one symbolic or bound target"
                        )
                    if (
                        dependency.get("childKey")
                        and dependency.get("revision") is not None
                    ):
                        raise ValueError("symbolic dependency cannot carry a revision")
                    if (
                        dependency.get("target")
                        and dependency["evidence"] == "plan"
                        and dependency["target"]["kind"] != "Stage"
                    ):
                        raise ValueError("plan evidence requires a Stage target")
                    key = json.dumps(dependency, sort_keys=True)
                    if key in seen:
                        raise ValueError("duplicate Stage dependency")
                    seen.add(key)
                    if dependency.get("target") and not dependency.get("revision"):
                        raise ValueError("bound dependency requires a revision")
        _check_tidepools(children)
        _check_siblings(children)
        if manifest["childMode"] == "tasks":
            _check_overlap(children)
        return self


def _references(value):
    """Every artifact reference in a JSON value, at any depth."""
    if isinstance(value, dict):
        if {"path", "commit", "sha256", "sourceUID"} <= value.keys():
            yield value
            return
        value = list(value.values())
    if isinstance(value, list):
        for item in value:
            yield from _references(item)


def bind_emission(prompt: str, worktree: str) -> type[StagePlannerEmission]:
    """The emission schema bound to the evidence this dispatch really has.

    The controller accepts a reference to a retained artifact, or to a file at
    the Project's base commit. A planner can only know the first from its
    input. Without a readable input every reference is refused. Proposals under
    round are model-authored and lend no authority.
    """
    try:
        planning = json.loads(prompt.partition("\n")[2])
        base, owner = planning["baseCommit"], planning["scope"]["projectRef"]["uid"]
        supplied = list(_references({key: value for key, value in planning.items() if key != "round"}))
    except (ValueError, KeyError, TypeError, AttributeError):
        base, owner, supplied = None, None, []

    def known(ref: dict) -> bool:
        if ref in supplied:
            return True
        if base is None or ref["commit"] != base or ref["sourceUID"] != owner or "executionID" in ref:
            return False
        try:
            data = _git(worktree, "cat-file", "blob", f"{base}:{ref['path']}", limit=MAX_EVIDENCE_BYTES)
        except CheckError:
            return False
        return hashlib.sha256(data).hexdigest() == ref["sha256"]

    def real_evidence(emission):
        body = emission.model_dump(mode="json", exclude_none=True)
        if unknown := list(dict.fromkeys(ref["path"] for ref in _references(body) if not known(ref))):
            raise ValueError(
                f"unknown evidence reference {_shown(unknown)}: remove every checkRef and contextRef that cites it. "
                "A reference is copied unchanged from the planning input, or names a file at baseCommit "
                "with its exact sha256 and the Project uid as sourceUID"
            )
        return emission

    return pydantic.create_model(
        "StagePlannerEmission", __base__=StagePlannerEmission, __doc__=StagePlannerEmission.__doc__,
        __validators__={"real_evidence": model_validator(mode="after")(real_evidence)},
    )


def _unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate Stage proposal JSON key")
        result[key] = value
    return result


def parse_emission(raw: str, schema: type[StagePlannerEmission] = StagePlannerEmission) -> StagePlannerEmission:
    if not isinstance(raw, str):
        raise ValueError("Stage proposal must be JSON text")
    if len(raw.encode("utf-8")) > MAX_EMISSION_BYTES:
        raise ValueError("Stage proposal exceeds byte limit")
    try:
        value = json.loads(raw, object_pairs_hook=_unique_object)
    except RecursionError as exc:
        raise ValueError("Stage proposal nesting exceeds parser limit") from exc
    return schema.model_validate(value)


SYSTEM_PROMPT = """You author one TIDE Stage, at any nesting depth.
Use the assigned goal, context and resolved planning policy in the user input.
Read repository evidence with the available read tools. Return a structured
StagePlannerEmission; do not apply Kubernetes objects or change the repository.

Include version=1, a complete planningMarkdown document, and 1–32 acceptance
criteria with unique IDs and verifiable descriptions. Supply one manifest with
manifestVersion=1, childMode=tasks or stages, and at most 16 uniquely keyed
children. Prefer direct Tasks when the outcome needs no further decomposition.
Choose nested Stages only when independently planned sub-outcomes are useful.
Use only authored spec fields exposed by the emission schema. Server identities,
parent membership, revision digests and admission seals belong to the controller.
Optional fields inherit the Project's settings. Omit caps, verification, gate,
tidepool, dispatchOverride, sharedContext and dev from every Task unless the
goal asks for what they change. Omit checkRefs unless the user input supplies
the exact reference; never compose a commit, digest or UID.

For Tasks, include complete instructions in taskPrompts, keyed by each Task's
promptPath. taskPrompts is a top-level field beside manifest, never inside it. Set each promptPath to prompts/<childKey>.md and use that exact text
as its taskPrompts key. Each path must be unique and relative without dot components. Declare
filesTouched and declaredOutputPaths accurately. Dependencies name a sibling by
childKey without a revision, or a bound Stage/Task target plus revision. Project
completion is not a dependency target; plan evidence targets Stages. Execution requires accepted
evidence. Declare dependencies, never a schedule or waves. Independent work may
run concurrently, so serialize Tasks that would conflict on files. Every Task
must change its declared files; a Task with no change fails. Never add a Task
that only runs tests or verifies: TIDE verifies each Task and the Stage itself.

An empty manifest requires explicit noWork with committed evidence references;
it is a proposal for independent acceptance, never automatic success. Nonempty
work cannot include noWork. The entire response is limited to 1 MiB, the manifest
to 256 KiB, and each planning document or Task prompt to 64 KiB of UTF-8 bytes.
The controller validates capabilities, ancestry, limits, policy, approval and
artifact provenance before admitting any child. Emission alone authorizes no work.
"""
