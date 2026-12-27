"""Bounded Stage authoring transport; admission remains controller-owned."""

from __future__ import annotations

import json
import re
from collections.abc import Callable
from graphlib import CycleError, TopologicalSorter
from pathlib import PurePosixPath
from typing import Any, ClassVar

import pydantic
from langchain_core.messages import ToolMessage
from langchain_core.tools import StructuredTool, ToolException
from pydantic import Field, constr, field_validator, model_validator

from verifier.json_text import decoded
from verifier.models.stage_planner_emission import Child, Child1, Manifest, Manifest1
from verifier.models.stage_planner_emission import (
    StagePlannerEmission as GeneratedEmission,
)
from verifier.stage_task_check import CheckError, _artifacts, _duplicates, _git, _shown

MAX_EMISSION_BYTES = 1024 * 1024
MAX_MANIFEST_BYTES = 262144
MAX_TEXT_BYTES = 65536
MAX_CHILDREN = 16
MAX_DEPTH = 4
MAX_ACTIVE_STAGES = 64
MAX_FILE_LIST_BYTES = 16 * 1024 * 1024

# A file named in prose: at least one directory, and a name with an extension.
# A directory with a dot is a host name, a pair of files or a relative path.
_NAMED_FILE = re.compile(r"(?<![\w./@:-])(?:\.?[\w-]+/)+[\w-]+(?:\.[\w-]+)*\.[A-Za-z]\w*(?![\w/])")

# Prose is read one sentence at a time, because a "do not" reaches no further.
_SENTENCE = re.compile(r"(?<=[.!?;])\s+|\n+")
_NEGATION = re.compile(r"\b(?:not|never|no|nor|without|cannot)\b|n't\b", re.IGNORECASE)
_WHO_COMMITS = re.compile(r"\b(?:TIDE|workers?|checkers?|controller|orchestrator)\b")

# An executor finishes before its work is committed, and TIDE commits it.
_ASKS_FOR_COMMIT = re.compile(
    r"\bgit (?:commit|push)\b|\bcommit (?:your|the|all|these) (?:changes?|work|edits?|files?|additions?|results?)\b"
    r"|\bintegrated (?:checkpoint|commit|result|stage)\b|\bleave (?:your |the |a )?(?:worktree|working tree|checkout) clean\b"
    r"|\bgit diff(?: +-\S+)* +[\w/~^]\S*?(?:\.\.\.?| +)HEAD\b", re.IGNORECASE)
_FORBIDS_CHANGES = re.compile(r"\bnot leave\b.{0,40}\b(?:dirty|uncommitted)\b", re.IGNORECASE)

# A check reads committed work from a clean checkout, so there is nothing to list.
_UNCOMMITTED = re.compile(r"\bgit status\b|\bworking tree\b|\bworktree\b|\buncommitted\b", re.IGNORECASE)
_LISTS_CHANGES = re.compile(
    r"\bonly\b|\bother than\b|\bexcept\b|\bapart from\b|\bno other\b|\b(?:as|is|are) (?:new|modified|changed|added)\b", re.IGNORECASE)
_NO_CRITERION = re.compile(r"\boptional\b|\bno check\b|\bclean checkout\b", re.IGNORECASE)

_EDITED_FILE = r"(?:the )?(?:file )?[\x60\"']?((?:\.?[\w-]+/)*[\w-]+(?:\.[\w-]+)*\.[A-Za-z]\w*)"
_EDITS = re.compile(
    rf"\b(?:edit|update|modify|change|extend|rewrite|delete|remove|rename) {_EDITED_FILE}"
    rf"|\b(?:add|register|append|insert|declare|wire|put)\b[^.;\n]{{0,80}}?\b(?:in|to|into) {_EDITED_FILE}", re.IGNORECASE)


def _relative_path(path: str) -> bool:
    return (
        bool(path)
        and len(path) <= 1024
        and "\\" not in path
        and not any(ord(character) < 32 or ord(character) == 127 for character in path)
        and not PurePosixPath(path).is_absolute()
        and all(part not in ("", ".", "..") for part in path.split("/"))
    )


def _check_tidepools(children: list[dict], limit: int = MAX_CHILDREN) -> int:
    """Mirrors validateTaskProposalTidepool and taskMemberKeys in internal/stage.
    Returns the children after expansion."""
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
    if members > limit:
        raise ValueError(f"{members} children after tidepool expansion; at most {limit}")
    return members


def _check_capacity(mode: str, members: int, limits: dict, level: int) -> None:
    """Mirrors validateActiveCapacity and the depth bound in internal/stage. Both
    count every current Stage and Task of the Project, running or not. This plan
    and the Stages above it are the part of that count a planner can know."""
    if mode == "tasks":
        if members > (room := limits.get("maxActiveTasks") or members):
            raise ValueError(
                f"{members} Tasks; the Project's maxActiveTasks allows {room}, running or not: plan fewer, larger Tasks")
        return
    if members and level >= (depth := limits.get("maxDepth") or MAX_DEPTH):
        raise ValueError(f"the Project's maxDepth is {depth} and this Stage is at level {level}: plan Tasks, not Stages")
    if members > (room := (limits.get("maxActiveStages") or MAX_ACTIVE_STAGES) - level):
        raise ValueError(
            f"{members} Stages; the Project's maxActiveStages leaves {room} below this Stage: plan fewer Stages, or Tasks")


def _check_child(child: dict, prompt: str | None) -> None:
    """The rules a child must meet on its own, whatever its siblings are."""
    spec = child["spec"]
    if "promptPath" in spec:
        if not _relative_path(spec["promptPath"]):
            raise ValueError("spec.promptPath must be a relative path without dot components")
        if (size := len(prompt.encode("utf-8"))) > MAX_TEXT_BYTES:
            raise ValueError(f"prompt is {size} bytes; at most {MAX_TEXT_BYTES}")
    for field in ("planningPrerequisites", "executionDependencies"):
        seen = set()
        for dependency in spec.get(field, []):
            if bool(dependency.get("childKey")) == bool(dependency.get("target")):
                raise ValueError(f"spec.{field}: dependency requires exactly one symbolic or bound target")
            if dependency.get("childKey") == child["childKey"]:
                raise ValueError(f"spec.{field}: a child that waits for itself is a dependency cycle")
            if dependency.get("childKey") and dependency.get("revision") is not None:
                raise ValueError(f"spec.{field}: symbolic dependency cannot carry a revision")
            if dependency.get("target") and dependency["evidence"] == "plan" and dependency["target"]["kind"] != "Stage":
                raise ValueError(f"spec.{field}: plan evidence requires a Stage target")
            key = json.dumps(dependency, sort_keys=True)
            if key in seen:
                raise ValueError(f"spec.{field}: duplicate Stage dependency")
            seen.add(key)
            if dependency.get("target") and not dependency.get("revision"):
                raise ValueError(f"spec.{field}: bound dependency requires a revision")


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


def _problems(exc: pydantic.ValidationError) -> str:
    """Each field with what is wrong with it."""
    shown = ((".".join(map(str, e["loc"])), e["msg"].removeprefix("Value error, ")) for e in exc.errors()[:MAX_CHILDREN])
    return "; ".join(": ".join(filter(None, problem)) for problem in shown)


class StagePlannerEmission(GeneratedEmission):
    # The rules of one dispatch that a draft can check before its plan is
    # complete. bind_emission sets both.
    check_fanout: ClassVar[Callable[[str, list[dict]], None]] = staticmethod(lambda mode, children: None)
    check_references: ClassVar[Callable[[Any], None]] = staticmethod(lambda value: None)
    # What to ask the planner about a plan that is complete and valid.
    questions: ClassVar[Callable[[dict], list[str]]] = staticmethod(lambda body: [])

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
            raise ValueError(f"manifest with childMode {mode}: {_problems(exc)}") from None

    # The last "before" validator declared runs first.
    _decoded = field_validator("manifest", "acceptance", "noWork", "taskPrompts", mode="before")(decoded)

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
        for child in children:
            _check_child(child, prompts.get(child["spec"].get("promptPath")))
        _check_tidepools(children)
        _check_siblings(children)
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


def _check_repair(prior: list[dict], acceptance: list[dict]) -> None:
    """The controller compares the two lists exactly, so a repair cannot move its own goal."""
    if acceptance == prior:
        return
    before, after = ({item["id"]: item for item in items} for items in (prior, acceptance))
    changed = [key for key in {**before, **after} if before.get(key) != after.get(key)]
    raise ValueError(
        "a repair keeps scope.priorPlan.acceptance unchanged: "
        + (f"copy {_shown(changed)} from it exactly" if changed else "restore its order")
    )


def bind_emission(prompt: str, worktree: str) -> type[StagePlannerEmission]:
    """The emission schema bound to the evidence, limits and prior plan of this dispatch.

    The controller accepts a reference to a Stage's published plan, or to a file
    at the Project's base commit. A planner can only know the first from its
    scope: a repair names an evaluator's report, and proposals under round are
    model-authored. Without a readable input every reference is refused.
    """
    try:
        planning = json.loads(prompt.partition("\n")[2])
        base, owner = planning["baseCommit"], planning["scope"]["projectRef"]["uid"]
        supplied = [ref for ref in _references(planning["scope"]) if ref["sourceUID"] != owner]
        limits = planning.get("limits") or {}
        level = len(planning.get("ancestry") or []) or 1
        criteria = planning["scope"]["priorPlan"]["acceptance"] if planning.get("repair") else None
        goal = planning["scope"].get("goal") or ""
        verification = ((planning.get("policy") or {}).get("policy") or {}).get("verification") or {}
        checks = [check for check in (verification.get("gateCommand"), *(verification.get("commands") or [])) if check]
    except (ValueError, KeyError, TypeError, AttributeError):
        base, owner, supplied, limits, level, criteria, goal, checks = None, None, [], {}, 1, None, "", []

    def known(ref: dict) -> bool:
        if ref in supplied:
            return True
        if base is None or ref["commit"] != base or ref["sourceUID"] != owner or "executionID" in ref:
            return False
        try:
            artifact = _artifacts(worktree, base, [ref["path"]], limit=MAX_MANIFEST_BYTES)[0]
        except CheckError:
            return False
        return artifact["sha256"] == ref["sha256"]

    def check_fanout(mode: str, children: list[dict]) -> None:
        members = _check_tidepools(children, limits.get("maxChildren") or MAX_CHILDREN)
        _check_capacity(mode, members, limits, level)

    def check_references(value: Any) -> None:
        if unknown := list(dict.fromkeys(ref["path"] for ref in _references(value) if not known(ref))):
            raise ValueError(
                f"unknown evidence reference {_shown(unknown)}: remove every checkRef and contextRef that cites it. "
                "A reference may only be copied unchanged from the scope of the planning input"
            )

    def questions(body: dict) -> list[str]:
        try:
            files = _git(worktree, "ls-tree", "-r", "-z", "--name-only", "--full-tree", base or "", limit=MAX_FILE_LIST_BYTES)
            names = files.decode("utf-8", "replace").split("\0")[:-1]
        except CheckError:
            names = None
        return _doubts(body, goal, names, checks, criteria is not None)

    def within_dispatch(emission):
        body = emission.model_dump(mode="json", exclude_none=True)
        check_fanout(body["manifest"]["childMode"], body["manifest"]["children"])
        check_references(body)
        if criteria is not None:
            _check_repair(criteria, body["acceptance"])
        return emission

    bound = pydantic.create_model(
        "StagePlannerEmission", __base__=StagePlannerEmission, __doc__=StagePlannerEmission.__doc__,
        __validators__={"within_dispatch": model_validator(mode="after")(within_dispatch)},
    )
    bound.check_fanout, bound.check_references = staticmethod(check_fanout), staticmethod(check_references)
    bound.questions = staticmethod(questions)
    return bound


def _same_file(path: str, other: str) -> bool:
    """Prose may leave out leading directories."""
    return path == other or path.endswith("/" + other) or other.endswith("/" + path)


def _uses(prompt: str, path: str) -> bool:
    """Whether a prompt names this file, or the module it holds."""
    stem = re.escape(PurePosixPath(path).stem)
    module = rf"\b{stem}::|\bfrom \.*{stem} import\b|\bimport \.*{stem}\b(?!\s+\w)|\bfrom [\"'][./]+{stem}[\"'.]"
    return any(_same_file(named, path) for named in _NAMED_FILE.findall(prompt)) or re.search(module, prompt) is not None


def _asked(pattern: re.Pattern, prompt: str) -> list[re.Match]:
    """Where a prompt asks for something, and does not forbid it or say who else does it."""
    return [found for sentence in _SENTENCE.split(prompt) if not _WHO_COMMITS.search(sentence)
            for found in pattern.finditer(sentence) if not _NEGATION.search(sentence[:found.start()])]


def _doubts(body: dict, goal: str, files: list[str] | None, checks: list[str], repair: bool) -> list[str]:
    """What looks wrong in a valid plan of Tasks. Prose is read by rule here, and
    a plan can have its reasons, so each one is a question to its planner."""
    manifest, prompts = body["manifest"], body.get("taskPrompts") or {}
    if manifest["childMode"] != "tasks" or not manifest["children"]:
        return []
    specs = {child["childKey"]: child["spec"] for child in manifest["children"]}
    writes = {key: list(dict.fromkeys(spec["filesTouched"] + spec["declaredOutputPaths"])) for key, spec in specs.items()}
    said = {key: prompts[spec["promptPath"]] for key, spec in specs.items()}
    doubts = []

    # A repair keeps the criteria it was judged by.
    if not repair and (vague := [item["id"] for item in body["acceptance"] if any(
            _UNCOMMITTED.search(sentence) and _LISTS_CHANGES.search(sentence) and not _NO_CRITERION.search(sentence)
            for sentence in _SENTENCE.split(item["description"]))]):
        doubts.append(f"criterion {_shown(vague)} looks for uncommitted changes, but every check gets a clean checkout of committed work. "
                      "Compare the base commit with the checked commit")
    if early := [key for key, prompt in said.items()
                 if _asked(_ASKS_FOR_COMMIT, prompt) or any(map(_FORBIDS_CHANGES.search, _SENTENCE.split(prompt)))]:
        doubts.append(f"Task {_shown(early)} asks its executor for a commit, or for work that is already committed. An executor works before "
                      "that and leaves its changes in the worktree, which TIDE then commits")

    if files is not None:
        there = [*files, *(path for paths in writes.values() for path in paths)]
        for key, prompt in said.items():
            edited = dict.fromkeys(path for found in _asked(_EDITS, prompt) for path in found.groups() if path)
            if foreign := [path for path in edited if any(_same_file(path, held) for held in there)
                           and not any(_same_file(path, held) or path.startswith(held + "/") for held in writes[key])]:
                doubts.append(f"Task {_shown([key])} is told to change {_shown(foreign)}, which is not among its files. Its work would be refused")
        named = dict.fromkeys(path for text in (goal, *said.values()) for path in _NAMED_FILE.findall(text))
        if missing := [path for path in named if not any(_same_file(path, held) or path.startswith(held + "/") for held in there)]:
            doubts.append(f"the goal or a prompt names {_shown(missing)}, which is not in the repository and which no Task writes")

    waits = {key: {d["childKey"] for d in spec.get("executionDependencies", []) if d.get("childKey")} for key, spec in specs.items()}
    for _ in waits:
        waits = {key: before.union(*(waits[other] for other in before)) for key, before in waits.items()}
    for key in specs if not repair else ():  # a repair starts from work that all of its Tasks can use
        own = {PurePosixPath(path).stem for path in writes[key]}
        if needed := [other for other in specs if other != key and other not in waits[key] and key not in waits[other] and any(
                path not in writes[key] and PurePosixPath(path).stem not in own and _uses(said[key], path) for path in writes[other])]:
            doubts.append(f"Task {_shown([key])} uses the work of {_shown(needed)} and does not wait for it: "
                          "that takes an executionDependencies entry with accepted evidence")

    # A Task's own checks replace the Project's, and a Task without any keeps
    # them all. A goal that spells the checks out has chosen them.
    kept = [[c for c in (check.get("gateCommand"), *(check.get("commands") or [])) if c]
            for check in (spec.get("verification") or {} for spec in specs.values())]
    chosen = all(check in goal for own in kept for check in own)
    if all(kept) and not chosen and (dropped := [check for check in checks if not any(check in own for own in kept)]):
        doubts.append(f"no Task runs the Project's check {_shown(dropped)}. The Stage's own check is then the first to run it, and a failure "
                      "there repairs the whole Stage. Add it to the verification of the last Task, if that Task can pass it")
    return doubts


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


class SubmitTask(Child1):
    """Submit one Task of the plan. A childKey the plan already holds is replaced."""

    prompt: constr(min_length=1, max_length=MAX_TEXT_BYTES) = Field(
        ..., description="The complete instructions for the Task, stored at spec.promptPath.")

    _decoded = field_validator("spec", mode="before")(decoded)


class SubmitStage(Child):
    """Submit one nested Stage of the plan. A childKey the plan already holds is replaced."""

    _decoded = field_validator("spec", mode="before")(decoded)


class RemoveChild(pydantic.BaseModel):
    """Remove one child from the plan, or give up a child that was refused."""

    childKey: str


# The generated fields that belong to the plan as a whole. It carries the name
# of the document it completes.
FinalCall = pydantic.create_model(
    "StagePlannerEmission",
    __config__=pydantic.ConfigDict(extra="forbid"),
    __doc__="Complete the plan from the children it holds. Call this once every child is accepted.",
    __validators__={"_decoded": field_validator("acceptance", "noWork", mode="before")(decoded)},
    **{name: (field.annotation, field) for name, field in GeneratedEmission.model_fields.items()
       if name in ("planningMarkdown", "acceptance", "noWork")},
)


class PlanDraft:
    """The plan of one dispatch while its planner sends it child by child.

    One large tool call loses the whole plan to one wrong character. Here each
    child is checked when it arrives, and a refusal leaves the others in place.
    """

    def __init__(self, schema: type[StagePlannerEmission]) -> None:
        self.schema = schema
        self.mode = "tasks"
        self.children: dict[str, dict] = {}
        self.prompts: dict[str, str] = {}
        # Children whose last submission was refused. A plan completed without
        # them would lose work the planner meant to be in it.
        self.refused: set[str] = set()
        # A valid plan that went back with questions. It stands if no other follows.
        self.asked: StagePlannerEmission | None = None
        # Why the plan was not complete when its final call came as text.
        self.untold = ""
        self.tools = {
            name: StructuredTool.from_function(
                apply, name=name, description=arguments.__doc__, args_schema=arguments,
                handle_validation_error=_problems, handle_tool_error=True)
            for name, arguments, apply in (
                ("submit_task", SubmitTask, self._submit_task),
                ("submit_stage", SubmitStage, self._submit_stage),
                ("remove_child", RemoveChild, self._remove),
            )
        }

    def _held(self) -> str:
        return f"The plan holds {_shown(list(self.children), MAX_CHILDREN)}."

    def _submit_task(self, childKey: str, spec: pydantic.BaseModel, prompt: str) -> str:
        return self._submit("tasks", childKey, spec, prompt)

    def _submit_stage(self, childKey: str, spec: pydantic.BaseModel) -> str:
        return self._submit("stages", childKey, spec)

    def _submit(self, mode: str, key: str, spec: pydantic.BaseModel, prompt: str = "") -> str:
        child = {"childKey": key, "spec": spec.model_dump(mode="json", exclude_none=True)}
        siblings = [held for name, held in self.children.items() if name != key]
        try:
            if siblings and mode != self.mode:
                raise ValueError("a plan has Tasks or nested Stages, never both: remove every child it holds first")
            _check_child(child, prompt)
            path = child["spec"].get("promptPath")
            if taken := [held["childKey"] for held in siblings if path and held["spec"]["promptPath"] == path]:
                raise ValueError(f"spec.promptPath is already used by {_shown(taken)}")
            _check_tidepools([*siblings, child])
            self.schema.check_fanout(mode, [*siblings, child])
            self.schema.check_references(child)
        except ValueError as exc:
            raise ToolException(str(exc)) from exc
        self.mode, self.children[key], self.prompts[key] = mode, child, prompt
        self.refused.discard(key)
        return f"Accepted {_shown([key])}. {self._held()}"

    def _remove(self, childKey: str) -> str:
        if childKey not in self.children and childKey not in self.refused:
            raise ToolException("the plan has no such child")
        self.children.pop(childKey, None)
        self.prompts.pop(childKey, None)
        self.refused.discard(childKey)
        return f"Removed {_shown([childKey])}. {self._held()}"

    def answer(self, call: dict) -> ToolMessage:
        """Apply one of the draft's tool calls and reply to it."""
        message = self.tools[call["name"]].invoke(call)
        if message.status == "error":
            key = call["args"].get("childKey")
            named = isinstance(key, str)
            if named and call["name"] != "remove_child":
                self.refused.add(key)
            message.content = (
                f"Refused {_shown([key]) if named else 'this child'}: {message.content}. "
                f"{self._held()} Correct this one call and send it again."
            )
        return message

    def complete(self, final: pydantic.BaseModel, *, ask: bool = False) -> StagePlannerEmission:
        """The document the final call completes, checked like one sent whole. A
        valid plan with a doubt goes back once, when `ask` allows it."""
        if self.refused:
            raise ValueError(
                f"the last submission of {_shown(sorted(self.refused))} was refused and is not in the plan: "
                "send it again corrected, or call remove_child for it"
            )
        document = {
            "version": 1,
            "manifest": {"manifestVersion": 1, "childMode": self.mode, "children": list(self.children.values())},
            **final.model_dump(mode="json", exclude_none=True),
        }
        if self.children and self.mode == "tasks":
            document["taskPrompts"] = {child["spec"]["promptPath"]: self.prompts[key] for key, child in self.children.items()}
        plan = parse_emission(json.dumps(document, ensure_ascii=False), self.schema)
        if ask and self.asked is None and (doubts := self.schema.questions(document)):
            self.asked = plan
            raise ValueError(
                "look at this again before a person reads the plan: " + "; ".join(doubts)
                + ". Correct what is wrong. Where the plan is right as it is, say why in planningMarkdown. You are asked this once"
            )
        return plan

    def complete_text(self, text: str, *, ask: bool = False) -> StagePlannerEmission | None:
        """The document, when a reply without a tool call holds the final call as text."""
        try:
            final = FinalCall.model_validate_json(text)
        except ValueError:
            return None
        try:
            return self.complete(final, ask=ask)
        except ValueError as exc:
            self.untold = self.reason(exc)
            return None

    @staticmethod
    def reason(exc: Exception) -> str:
        """Why a final call does not complete the plan."""
        cause: BaseException | None = exc
        while cause is not None and not isinstance(cause, pydantic.ValidationError):
            cause = getattr(cause, "source", None) or cause.__cause__
        return _problems(cause) if cause else str(exc)

    def refusal(self, reason: str) -> str:
        """The answer to a final call that does not complete the plan."""
        return (
            f"Refused: {reason}. {self._held()} "
            f"Correct only the child or the field this names, then call {FinalCall.__name__} again."
        )

    def reminder(self) -> str:
        """The answer to a reply that holds no complete tool call."""
        if self.untold:
            reason, self.untold = self.untold, ""
            return self.refusal(reason)
        return (
            f"That reply contained no complete tool call, so nothing in it was recorded. {self._held()} "
            f"Send the next child with submit_task or submit_stage. When the plan holds every child, call {FinalCall.__name__}. "
            "Keep each call short enough to finish in one reply."
        )


SYSTEM_PROMPT = """You author one TIDE Stage, at any nesting depth.
Use the assigned goal, context and resolved planning policy in the user input.
Read repository evidence with the available read tools. Your checkout is at the
input's baseCommit and holds the accepted work that this Stage builds on: plan on
top of it, and never plan it again. Do not apply Kubernetes objects or change the
repository.

Send the plan one child per tool call: submit_task for each Task, submit_stage
for each nested Stage. Every call is checked at once, and its reply lists the
children the plan holds. A refusal names what to correct and changes no other
child, so send only that child again. A childKey sent again replaces that child;
remove_child removes one, or gives up a refused one. When the plan holds every
child, call StagePlannerEmission once with a complete planningMarkdown document
and 1–32 acceptance criteria with unique IDs and verifiable descriptions. Never
put children or Task prompts in that call. If it is refused, the plan keeps its
children: correct only what the refusal names, then call it again.

A plan has Tasks or nested Stages, never both, and at most 16 uniquely keyed
children. The limits in the user input can lower that: maxActiveTasks and
maxActiveStages bound all Tasks and Stages of the Project, running or not. Prefer direct Tasks when the outcome needs no further decomposition.
Choose nested Stages only when independently planned sub-outcomes are useful.
Use only authored spec fields exposed by the tool schemas. Server identities,
parent membership, revision digests and admission seals belong to the controller.
Optional fields inherit the Project's settings. Omit caps, verification, gate,
tidepool, dispatchOverride, sharedContext and dev from every Task unless the
goal asks for what they change. Omit checkRefs unless the user input supplies
the exact reference; never compose a commit, digest or UID.
When the user input has repair, plan only what its findings need and copy
scope.priorPlan.acceptance unchanged.
When the user input has round.merge, its proposals keep the prompt of each Task
in taskPrompts under the Task's promptPath: send it as that Task's prompt.

For every Task, put its complete instructions in prompt, beside spec and never
inside it, and set spec.promptPath to prompts/<childKey>.md. Each path must be
unique and relative without dot components. Declare
filesTouched and declaredOutputPaths accurately. Dependencies name a sibling by
childKey without a revision, or a bound Stage/Task target plus revision. Project
completion is not a dependency target; plan evidence targets Stages. Execution requires accepted
evidence. Declare dependencies, never a schedule or waves. Independent work may
run concurrently, so serialize Tasks that would conflict on files. Every Task
must change its declared files; a Task with no change fails. Never add a Task
that only runs tests or verifies: TIDE verifies each Task and the Stage itself.

Know who sees what. An executor starts from baseCommit plus the accepted work of
the Tasks it waits for. It never commits, and leaves its changes uncommitted in its worktree.
TIDE then commits them, and only the declared files may differ. Every check, of a
Task or of this Stage, gets a clean checkout of committed work. So a Task prompt
never asks for a commit, a clean tree or the integrated result, and a criterion
never relies on git status: it compares the base commit with the checked commit.
TIDE numbers the revisions, so write no revision number into planningMarkdown.

A plan without children requires noWork in the StagePlannerEmission call, with
committed evidence references; it is a proposal for independent acceptance,
never automatic success. A plan with children cannot include noWork. The entire
plan is limited to 1 MiB, its children to 256 KiB without their prompts, and
planningMarkdown and each Task prompt to 64 KiB of UTF-8 bytes.
The controller validates capabilities, ancestry, limits, policy, approval and
artifact provenance before admitting any child. Emission alone authorizes no work.
"""
