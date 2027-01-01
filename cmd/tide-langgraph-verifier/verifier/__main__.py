"""Entrypoint: `python -m verifier`.

Resolves in.json, strict-validates it (D-03), constructs a chat model via
`init_chat_model` (Phase 63 D-08/PROV-01 — one provider-agnostic
construction site for every SUPPORTED_VENDORS entry, D-07 REVISED's posture
preserved: no defensive factory, no pre-flight probe, no subclass override;
base URL and CA trust come purely from the pod env), runs the agent, and
writes EnvelopeOut + TerminationStub (D-01). Fail-closed throughout: ANY
failure exits nonzero with a structured stub reason, never a silent success.

Phase 51 (D-06/T-51-02) extends this with deterministic gate-command
dominance: when `env.verify` is present, EACH resolved pass-criterion
command is executed out-of-band (independently of the LLM's own tool
narration), and the assembled verdict written to EnvelopeOut.Verdict can
NEVER be APPROVED if any command exited non-zero — regardless of what the
LLM judge itself returned. This is the milestone's raison d'être: a
deterministic failure always dominates a probabilistic judge's approval.
"""

from __future__ import annotations

import gc

# The SDK imports below allocate hundreds of thousands of long-lived objects;
# cyclic collection during them is pure CPU cost. Re-enabled, with the import
# graph frozen out of later collections, once they finish.
gc.disable()

import importlib
import importlib.machinery
import importlib.util
import json
import os
import posixpath
import re
import sys
import threading
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, Callable

# The image installs no pydantic plugin, so the entry-point scan for one is
# skipped. Model builds are not deferred process-wide: langchain derives each
# tool's call schema from the model's signature, which an unbuilt model does
# not carry, so a global defer_build offered every tool with no parameters.
os.environ.setdefault("PYDANTIC_DISABLE_PLUGINS", "__all__")

# Packages whose __init__ imports far more than the submodules a dispatch
# uses: the OpenAI SDK's resources package imports every API (admin, batches,
# beta, evals, ...) while the chat client imports only the chat subpackage,
# and langgraph_sdk imports its remote clients while langgraph reads only its
# auth types. Each runs its __init__ on first attribute access. The anthropic
# package imports its own resources at import, so it gains nothing.
_DEFERRED_PACKAGE_INITS = frozenset({"openai.resources", "langgraph_sdk"})


class _DeferredInitLoader:
    """Wraps a package loader so the package's submodules import without
    running its __init__, which runs, once, when an attribute the package
    does not yet hold is first read."""

    def __init__(self, loader: Any) -> None:
        self._loader = loader

    def __getattr__(self, name: str) -> Any:
        return getattr(self._loader, name)

    def create_module(self, spec: Any) -> Any:
        return self._loader.create_module(spec)

    def exec_module(self, module: Any) -> None:
        lock = threading.RLock()
        state = {"started": False}

        def __getattr__(name: str) -> Any:
            with lock:
                if not state["started"]:
                    state["started"] = True
                    try:
                        self._loader.exec_module(module)
                    finally:
                        if module.__dict__.get("__getattr__") is __getattr__:
                            del module.__dict__["__getattr__"]
            try:
                return module.__dict__[name]
            except KeyError:
                raise AttributeError(f"module {module.__name__!r} has no attribute {name!r}") from None

        module.__getattr__ = __getattr__


# Packages (with every subpackage) whose __init__ only re-exports names from
# its own submodules. The OpenAI SDK's types tree is ~40 such packages over
# ~700 modules, and LangSmith's generated API client carries a smaller copy;
# a dispatch reads a few dozen of them, but importing either SDK ran every
# __init__ and so imported them all. langchain_openai's __init__ likewise
# imports its Azure, completion and embedding clients beside ChatOpenAI.
# Each listed package instead resolves a re-exported name, or a submodule its
# __init__ would have imported, on first access. A package whose __init__
# does anything else runs it as usual.
_LAZY_EXPORT_PACKAGES = ("openai.types", "langsmith._openapi_client.types", "langchain_openai")


def _lazy_exports(spec: Any) -> dict[str, Any] | None:
    """Map each name a package __init__ re-exports to (module, attribute), or
    None when the __init__ does anything but import names from the package's
    own submodules and declare a literal __all__, or binds a name that is also
    a submodule (the eager import order would decide its value)."""
    import ast

    try:
        with open(spec.origin, encoding="utf-8") as source:
            tree = ast.parse(source.read())
    except (OSError, SyntaxError, ValueError):
        return None
    exports: dict[str, Any] = {}
    for node in tree.body:
        if isinstance(node, ast.Expr) and isinstance(node.value, ast.Constant):
            continue
        if isinstance(node, ast.ImportFrom) and node.module == "__future__":
            continue
        if isinstance(node, ast.Assign) and [ast.unparse(t) for t in node.targets] == ["__all__"]:
            try:
                exports["__all__"] = list(ast.literal_eval(node.value))
            except ValueError:
                return None
            continue
        if not isinstance(node, ast.ImportFrom) or any(a.name == "*" for a in node.names):
            return None
        base = importlib.util.resolve_name("." * node.level + (node.module or ""), spec.name)
        if not base.startswith(spec.name + ".") and not (node.level and base == spec.name):
            return None
        for alias in node.names:
            bound = alias.asname or alias.name
            exports[bound] = (base + "." + alias.name, None) if node.module is None else (base, alias.name)
    for location in spec.submodule_search_locations:
        try:
            entries = os.listdir(location)
        except OSError:
            return None
        for entry in entries:
            submodule = entry[:-3] if entry.endswith(".py") else entry
            target = exports.get(submodule)
            if target is not None and target != (spec.name + "." + submodule, None):
                return None
    return exports


class _LazyExportLoader:
    """Wraps a re-export-only package loader so each exported name binds, by
    importing its submodule, when first read instead of at package import."""

    def __init__(self, loader: Any, exports: dict[str, Any]) -> None:
        self._loader = loader
        self._exports = exports

    def __getattr__(self, name: str) -> Any:
        return getattr(self._loader, name)

    def create_module(self, spec: Any) -> Any:
        return self._loader.create_module(spec)

    def exec_module(self, module: Any) -> None:
        exports = dict(self._exports)
        if "__all__" in exports:
            module.__all__ = exports.pop("__all__")
        # The eager __init__ bound each submodule it imported as an attribute.
        prefix = module.__name__ + "."
        submodules = {t[0][len(prefix):].split(".")[0] for t in exports.values() if t[0].startswith(prefix)}

        def __getattr__(name: str) -> Any:
            target = exports.get(name)
            if target is None and name in submodules:
                return importlib.import_module(prefix + name)
            if target is None:
                raise AttributeError(f"module {module.__name__!r} has no attribute {name!r}")
            value = importlib.import_module(target[0])
            if target[1] is not None:
                value = getattr(value, target[1])
            module.__dict__[name] = value
            return value

        def __dir__() -> list[str]:
            return sorted({*module.__dict__, *exports, *submodules})

        module.__getattr__ = __getattr__
        module.__dir__ = __dir__


class _DeferredInitFinder:
    @staticmethod
    def find_spec(fullname: str, path: Any, target: Any = None) -> Any:
        lazy = any(fullname == p or fullname.startswith(p + ".") for p in _LAZY_EXPORT_PACKAGES)
        if not lazy and fullname not in _DEFERRED_PACKAGE_INITS:
            return None
        spec = importlib.machinery.PathFinder.find_spec(fullname, path)
        if spec is None or spec.loader is None or spec.submodule_search_locations is None:
            return spec
        if not lazy:
            spec.loader = _DeferredInitLoader(spec.loader)
        elif spec.origin and (exports := _lazy_exports(spec)) is not None:
            spec.loader = _LazyExportLoader(spec.loader, exports)
        return spec


sys.meta_path.insert(0, _DeferredInitFinder)

from verifier import agent, checkpoint, failures, inference, observations, run_budget, sandbox, commit, envelope, executor_evidence, params, pricing, redact, reduce_prompt, stage_emission, tools, verdict
from verifier.agent import run_agent as _default_run_agent
from verifier.envelope import EnvelopeIn
from verifier import executor_prompt, stage_task_check, stage_outcome_check

gc.freeze()
gc.enable()

ENVELOPE_PATH_ENV = "TIDE_ENVELOPE_PATH"
TASK_UID_ENV = "TIDE_TASK_UID"
TERMINATION_MESSAGE_PATH_ENV = "TIDE_TERMINATION_MESSAGE_PATH"
DEFAULT_TERMINATION_MESSAGE_PATH = "/dev/termination-log"

# D-1 (plan 64-06): the SAME env var name podjob/jobspec.go stamps on every
# dispatch pod (present only when the operator configured overrides), read
# ONCE at the single cost-assembly site ([_assemble_usage]).
PRICING_OVERRIDES_ENV = "TIDE_PRICING_OVERRIDES_JSON"

# Phase 54 D-01/D-04: langgraph is the FRAMEWORK this image embeds, never a
# vendor — the image tag itself is what proves correct runtime routing (the
# manager selects this image via Levels.<level>.Image / resolveImage, not by
# Vendor).
# provider.vendor carries the real LLM provider entity, matching every
# other dispatch.
#
# Phase 63 D-08/PROV-01: this is the IMAGE-CAPABILITY gate — which vendors
# THIS image can construct a chat model for via _build_default_model's
# single init_chat_model call. It is deliberately NOT the same gate as
# production SELECTABILITY: pkg/dispatch.enabledVendors plus the
# ProviderConfig.Name CEL enum on the controller side is what actually lets
# an operator choose a vendor for a Project, and that gate flips for
# "openai" in plan 63-10's single conformance-record commit, not here.
# Widening this set is what makes the conformance laps runnable at all — it
# grants no Project the ability to select OpenAI on its own; vendorGateCheck
# still parks any such Project before a Job is ever created.
SUPPORTED_VENDORS = frozenset({"anthropic", "openai"})

# MIG-01: promptPath is resolved against the workspace root, mirroring
# tools._worktree_dir's test-seam override pattern (a narrower path one
# level down). Production default is the pod's PVC mount root (matches
# cmd/claude-subagent/main.go's --workspace-root default); tests may
# redirect it via TIDE_WORKSPACE_ROOT the same way TIDE_WORKTREE_DIR
# redirects the narrower worktree path.
WORKSPACE_ROOT_ENV = "TIDE_WORKSPACE_ROOT"
DEFAULT_WORKSPACE_ROOT = "/workspace"

# T-57-08-02: the ONE reason string both structured-output-miss classes route
# through (RESEARCH.md Pitfall 1) — a run that never makes the final emission
# call (structured_response stays unset, no exception raised) and a run
# whose proposal fails Stage proposal validation are indistinguishable from a
# refusal, and both must fail closed identically rather than reading as a
# legitimate proposal. `detail` strings passed to
# [_fail_emission_miss] are prefixed with this constant so the evaluator
# feedback plan 57-10's bounded re-emit loop shows the next attempt is
# machine-greppable back to this exact failure class.
EMISSION_MISS_REASON = "emission-miss"


def _default_envelope_path() -> str:
    """Mirrors cmd/claude-subagent/main.go:79-93's path resolution."""
    override = os.environ.get(ENVELOPE_PATH_ENV)
    if override:
        return override
    task_uid = os.environ.get(TASK_UID_ENV, "")
    return f"/workspace/envelopes/{task_uid}/in.json"


def _default_termination_message_path() -> str:
    return os.environ.get(TERMINATION_MESSAGE_PATH_ENV, DEFAULT_TERMINATION_MESSAGE_PATH)


FINDINGS_FILENAME = "findings.json"

# Phase 63 plan 63-14: the gate-command output artifact, a sibling of
# findings.json/out.json in the SAME envelope directory (all three resolve
# through one idiom below). Exists because 63-09's root-cause investigation
# stalled precisely because a failing gate command's own captured stdout/
# stderr was never persisted anywhere retrievable beyond the one-line
# findings.json evidence string.
GATE_OUTPUT_FILENAME = "gate_output.json"

# T-63-14-06: bounds the output tail _assemble_verdict appends to a failing
# command's Finding evidence — a named constant rather than relying on
# redact's 32 KiB message ceiling, because this string travels into the
# repair loop's own feedback prompt (a much tighter budget than the full
# persisted artifact).
GATE_FINDING_OUTPUT_TAIL_BYTES = 2048


def _out_path_for(in_path: str | os.PathLike[str]) -> Path:
    return Path(in_path).parent / "out.json"


def _findings_path_for(in_path: str | os.PathLike[str]) -> Path:
    return Path(in_path).parent / FINDINGS_FILENAME


def _gate_output_path_for(in_path: str | os.PathLike[str]) -> Path:
    return Path(in_path).parent / GATE_OUTPUT_FILENAME


def _one_line(text: str) -> str:
    """Collapse the agent's final message into a single-line D-01 result."""
    return " ".join(text.split())


def _workspace_root() -> str:
    return os.environ.get(WORKSPACE_ROOT_ENV, DEFAULT_WORKSPACE_ROOT)


def _resolve_prompt_path(prompt_path: str) -> str | None:
    """Resolve a manager-authored, workspace-relative promptPath against the
    workspace root, confined the same way tools._resolve_in_worktree
    confines worktree paths (T-57-08-01): realpath both the root and the
    candidate so neither a ".."-segment nor a symlink can smuggle an escape
    past a plain string check. Returns None on escape (or an unresolvable
    root); the caller fails closed rather than falling back to an
    unconfined or empty-prompt read.
    """
    root = os.path.realpath(_workspace_root())
    candidate = os.path.realpath(os.path.join(root, prompt_path))
    if candidate == root or candidate.startswith(root + os.sep):
        return candidate
    return None


def _resolve_prompt_artifact_content(raw_content: str) -> tuple[str | None, bool]:
    """Interpret the content read from a resolved promptPath (Phase 63 plan
    63-14).

    A promptPath file may hold the promptArtifact shape
    (`{"spec":{"prompt":"..."}}`) rather than raw text. Reading such a file
    as raw text would feed the model a literal JSON wrapper instead of the
    instruction inside it.

    Returns (text, is_artifact):
      - When raw_content parses as a JSON object carrying a dict-valued
        `spec` key, is_artifact=True and text is `spec.get("prompt")`
        (None when `.spec.prompt` is missing/empty — the caller fails
        closed on this, mirroring readPromptArtifact's own empty-`.spec.
        prompt` guard).
      - Otherwise (not JSON, not an object, no dict `spec`), is_artifact=
        False and text is raw_content UNCHANGED — hand-seeded fixtures and
        any legacy raw prompt file keep working exactly as before.
    """
    try:
        parsed = json.loads(raw_content)
    except (json.JSONDecodeError, ValueError):
        return raw_content, False
    if not isinstance(parsed, dict):
        return raw_content, False
    spec = parsed.get("spec")
    if not isinstance(spec, dict):
        return raw_content, False
    prompt_value = spec.get("prompt")
    if not prompt_value:
        return None, True
    return prompt_value, True


def _stage_output_identity(env: EnvelopeIn | None) -> dict[str, str]:
    if env is None:
        return {}
    # Stage Task transport binds this exact manager-authored attempt format,
    # executor role, Task level and original Task UID (podjob/stage_task.go).
    stage_executor = (
        env.role == "executor" and env.level == "task"
        and bool(env.task_uid) and env.raw.get("loopRunID") == env.task_uid
        and isinstance(env.raw.get("attemptID"), str)
        and re.fullmatch(r"tide-stage-task-[a-f0-9]{40}", env.raw["attemptID"]) is not None
    )
    if env.level != "stage" and "stageTaskCheck" not in env.raw and not stage_executor:
        return {}
    identity = {
        "task_uid": env.task_uid,
        "attempt_id": env.raw.get("attemptID", ""),
        "completed_at": datetime.now(timezone.utc).isoformat().replace("+00:00", "Z"),
    }
    # Every Stage-level output and every Stage check names the manager-issued run;
    # a tournament round admits a planning slot only when it matches the Stage UID.
    if env.level == "stage" or "stageTaskCheck" in env.raw or "stageOutcomeCheck" in env.raw:
        identity["loop_run_id"] = env.raw.get("loopRunID", "")
    return identity


def _fail_emission_miss(
    in_path: str, stub_path: str, detail: str, *, usage: dict[str, Any] | None = None,
    stage_env: EnvelopeIn | None = None, execution: dict[str, Any] | None = None,
) -> int:
    """Fail-closed helper for BOTH structured-output-miss classes
    (T-57-08-02): the model never completed its proposal with the final call
    (`structured_response` stays unset, no exception — RESEARCH.md
    Pitfall 1) and a Stage proposal that fails
    `stage_emission.parse_emission`. Both route here identically — a run
    that never makes that call is indistinguishable from a refusal.

    Writes exitCode=1 + terminalReason="invalid_output" to BOTH out.json
    and the termination stub — the exact closed-enum value
    (pkg/dispatch.TerminalReason) the controller routes on — and writes NO
    stageProposal: a partially valid proposal is rejected whole
    (T-57-08-03).

    `detail` is a bounded, actionable string beginning with
    EMISSION_MISS_REASON naming what to fix (absent vs invalid, and for a
    validation failure the first pydantic error) — this becomes the
    evaluator feedback the re-emit loop shows the next attempt.

    Two-layer split (RESEARCH.md Pitfall 1): a refused child or final call is
    answered inside the agent loop, by the draft the planner sends its
    proposal into (stage_emission.PlanDraft), and costs only that call. This
    path is for a run that ended without completing its proposal.

    usage (D-1, plan 64-06): every call site of this helper is reached
    AFTER the model already ran (a schema-miss or recursion-exhausted
    planner still burned real tokens), so the caller always has a real
    assembled usage dict to pass — threaded onto BOTH terminal writes
    below.
    """
    envelope.write_termination_stub(
        stub_path, exit_code=1, reason=detail, terminal_reason="invalid_output", usage=usage
    )
    try:
        envelope.write_envelope_out(
            _out_path_for(in_path),
            exit_code=1,
            result="",
            reason=detail,
            terminal_reason="invalid_output",
            usage=usage,
            execution=execution,
            **_stage_output_identity(stage_env),
        )
    except OSError:
        pass  # mirrors _fail: in.json's own directory may not exist at all
    return 1


def _handle_planner_result(
    in_path: str,
    stub_path: str,
    env: EnvelopeIn,
    result_text: str,
    schema: type[stage_emission.StagePlannerEmission],
    *,
    usage: dict[str, Any] | None = None,
    execution: dict[str, Any] | None = None,
) -> int:
    """The planner branch: validate the agent's structured Stage proposal and
    write it to out.json as stageProposal, or fail closed via
    [_fail_emission_miss] when the model emitted nothing valid. Admission of
    the proposal stays controller-owned.

    usage (D-1, plan 64-06): the caller's already-assembled usage dict
    (see [_assemble_usage]), threaded onto BOTH terminal writes below.
    """
    try:
        emission = stage_emission.parse_emission(result_text, schema)
    except (ValueError, TypeError) as exc:
        return _fail_emission_miss(in_path, stub_path,
                                   f"{EMISSION_MISS_REASON}: invalid Stage proposal: {str(exc)[:1024]}", usage=usage, stage_env=env, execution=execution)
    proposal = emission.model_dump(mode="json", exclude_none=True)
    # What the planner kept after it was asked, and what it was never asked: the
    # person who reviews the plan decides about these.
    envelope.write_envelope_out(_out_path_for(in_path), exit_code=0,
                                result="Stage proposal emitted", terminal_reason="completed",
                                stage_proposal=proposal, plan_questions=schema.questions(proposal), usage=usage,
                                execution=execution, **_stage_output_identity(env))
    envelope.write_termination_stub(stub_path, exit_code=0, reason="Stage proposal emitted",
                                    terminal_reason="completed", usage=usage)
    return 0


# A stray build directory can hold thousands of undeclared files.
MAX_NAMED_VIOLATIONS = 10


def _path_in_declared_scope(path: str, declared_output_paths: list[str]) -> bool:
    """True when `path` (a worktree-relative diff path from
    commit.worktree_diff_paths or commit.committed_delta_paths) is exactly
    one declared path or a descendant of one, for at least one entry in
    declared_output_paths — the D-11 commit-chokepoint containment check.

    Plain posixpath prefix comparison: repo-relative git paths are always
    POSIX-style regardless of host OS, and both operands here come from
    git's own diff output / the manager-authored envelope, never a raw
    filesystem walk or a model-supplied string — the realpath/symlink
    double-check `tools._resolve_in_worktree` needs for a live filesystem
    path does not apply to this comparison.
    """
    normalized = posixpath.normpath(path)
    for declared in declared_output_paths:
        declared_norm = posixpath.normpath(declared)
        if normalized == declared_norm or normalized.startswith(declared_norm + "/"):
            return True
    return False


def _empty_diff_blocked(
    in_path: str, stub_path: str, env: EnvelopeIn, *, usage: dict[str, Any] | None = None, execution: dict[str, Any] | None = None,
) -> int:
    """Fail-closed helper for an executor dispatch whose worktree carries no
    changes to commit — mirrors cmd/claude-subagent/main.go:177-181's exact
    wire shape (ExitCode=1, Result="empty-diff", TerminalReason=blocked) so
    both dispatch runtimes report an unproductive executor attempt
    identically. An empty diff is a FAILURE here, never a soft-continue —
    an executor's only product IS its worktree diff.

    usage (D-1, plan 64-06): every call site of this helper is reached
    AFTER the model already ran — an executor whose loop produced no
    committable diff still burned real tokens — threaded onto BOTH
    terminal writes below."""
    reason = "executor produced no changes in worktree"
    envelope.write_termination_stub(
        stub_path, exit_code=1, reason=reason, terminal_reason="blocked", usage=usage
    )
    try:
        envelope.write_envelope_out(
            _out_path_for(in_path),
            exit_code=1,
            result="empty-diff",
            reason=reason,
            terminal_reason="blocked",
            usage=usage,
            run_evidence=_attempt_evidence(env),
            execution=execution,
            **_stage_output_identity(env),
        )
    except OSError:
        pass  # mirrors _fail: in.json's own directory may not exist at all
    return 1


def _executor_changes(env: EnvelopeIn, start_sha: str) -> tuple[str, str, list[str]]:
    """The worktree's checkout base, its HEAD, and every path that differs from
    the base, whether the agent committed the change or left it.

    A repair starts from an earlier attempt's commit, start_sha. The base stays
    the Task's own, so the paths cover that attempt's changes too, and there
    are none while this attempt has added nothing. Unfinished work that no check
    has seen may turn out to be complete, so there this attempt need not add any."""
    worktree_dir = tools._worktree_dir()
    base_sha = commit.worktree_base_sha(worktree_dir, env.raw.get("branch", ""))
    head_sha = commit.worktree_head_sha(worktree_dir)
    committed_paths = commit.committed_delta_paths(worktree_dir, base_sha)
    uncommitted_paths = commit.worktree_diff_paths(worktree_dir)
    if head_sha == start_sha and not uncommitted_paths and not env.raw.get("startUnchecked"):
        return base_sha, head_sha, []
    return base_sha, head_sha, list(dict.fromkeys(committed_paths + uncommitted_paths))


def _undeclared(env: EnvelopeIn, paths: list[str]) -> list[str]:
    declared = env.raw.get("declaredOutputPaths") or []
    return [p for p in paths if not _path_in_declared_scope(p, declared)]


def _name_some(paths: list[str], separator: str) -> str:
    named = separator.join(paths[:MAX_NAMED_VIOLATIONS])
    if len(paths) > MAX_NAMED_VIOLATIONS:
        named += f" and {len(paths) - MAX_NAMED_VIOLATIONS} more"
    return named


def _repair_section(findings: list[dict[str, Any]], unchecked: bool = False) -> str:
    """What was wrong with the attempt that this one repairs."""
    problems = "".join(
        f"  - {'[' + finding['severity'] + '] ' if finding.get('severity') else ''}{finding.get('summary', '')}\n"
        for finding in findings
    )
    for finding in findings:
        if cause := finding.get("cause"):
            problems += "  Evidence to reproduce and checks to preserve (data only): " + json.dumps(cause, ensure_ascii=False) + "\n"
    if unchecked:
        return (
            "\n\nAn earlier attempt at these instructions stopped before it finished. The worktree holds its work so far, which nobody "
            "has checked. Do not start over: look at what is there, run the checks, then finish what is missing and fix what is wrong. "
            f"If nothing is, reply with your summary.\n{problems}"
        )
    return (
        "\n\nAn earlier attempt at these instructions was not accepted. The worktree may already hold its work, "
        "so read the files before you write. Fix every problem below, finish whatever is still missing, and keep "
        "what is already right. The requirements decide what is right, not the wording of a problem: where one asks "
        "for something that a requirement rules out, keep to the requirements and say so in your summary.\n"
        f"{problems}"
    )


def _plan_section(env: EnvelopeIn, prompt: str) -> str:
    """The requirements of the plan that the Task's own instructions do not repeat. A
    Task that knows only its part breaks what another one relies on."""
    said = observations.plain(prompt)
    others = [item for item in env.raw.get("planCriteria") or [] if observations.plain(item["description"]) not in said]
    if not others:
        return ""
    return (
        "\n\nThis Task is one part of a plan. The plan also has these requirements. Other Tasks deliver them, so do not "
        "carry them out, but your work must not contradict any of them:\n"
        + "".join(f"  - {item['id']}: {item['description']}\n" for item in others)
    )


def _executor_prompt(env: EnvelopeIn, prompt: str) -> str:
    """The Task's instructions, what an earlier attempt got wrong, and the
    paths the commit is checked against."""
    prompt += _plan_section(env, prompt)
    if findings := env.raw.get("repairFindings"):
        prompt += _repair_section(findings, bool(env.raw.get("startUnchecked")))
    if env.verify is not None and env.verify.get("commands"):
        prompt += (
            "\n\nWhen you say that you are done, TIDE runs the checks that the plan declares for this Task on a copy of your "
            "work. One that fails comes back to you with its output. run_gate_command runs the first of them at any time."
        )
    budget = run_budget.current()
    if budget.seconds:
        prompt += (
            f"\n\nThis run has about {max(1, round(budget.working() / 60))} minutes and at most {agent.round_limit()} replies. Make your "
            "first edit early and keep your files in a state that builds: what they hold when the time is over is what counts."
        )
    declared = env.raw.get("declaredOutputPaths") or []
    if not declared:
        return prompt
    return (
        prompt + "\n\nThis Task may change only these paths:\n"
        + "".join(f"  - {path}\n" for path in declared)
        + "Your work is rejected if anything else in the worktree is new or changed when you finish, "
        "build and test output included. Files that .gitignore excludes do not count."
    )


def _executor_finish_problem(env: EnvelopeIn, start_sha: str, checks: _DeclaredChecks | None = None) -> str:
    """Check the changed paths. Only a live agent receives further advice.
    Recovery after interruption checks the paths alone, as before."""
    try:
        _, _, paths = _executor_changes(env, start_sha)
    except commit.CommitError:
        return ""  # the finish step reports it
    if not paths:
        return (
            "You have changed nothing in the worktree, so this Task would fail. Files that .gitignore excludes do not count. "
            "Make the change that the Task asks for, then reply with your summary."
        )
    if stray := _undeclared(env, paths):
        return (
            "Your work would be rejected. These paths are new or changed, and this Task may not change them:\n  - "
            + _name_some(stray, "\n  - ")
            + "\nDelete the new ones. Restore a file that existed before with `git show HEAD:<path> > <path>`. "
            "If you run a check again, delete what it leaves behind. Then reply with your summary."
        )
    return checks.problem(paths) if checks is not None else ""


class _DeclaredChecks:
    """The checks that the plan declares for a Task, run on its executor's work before
    anybody judges it.

    An executor runs the tests it thinks of. What else the plan's own check looks at,
    such as the format of a file, it would learn only from the next attempt, after an
    independent check of many minutes. That check still runs them all by itself: a
    result from here is advice for the executor and no evidence."""

    def __init__(self, env: EnvelopeIn, progress: checkpoint.Progress | None) -> None:
        self.commands = list((env.verify or {}).get("commands") or [])
        self._instructions = env.prompt if _stage_output_identity(env) else ""
        self.progress = progress
        self._judged: Any = None
        self._said = ""

    def problem(self, paths: list[str]) -> str:
        """Offer interface advice once, then run the plan's checks on the final edits."""
        budget = run_budget.current()
        if budget.seconds and budget.working() < MIN_SECONDS_FOR_CHECKS:
            return ""
        if self._instructions:
            instructions, self._instructions = self._instructions, ""
            if hint := executor_prompt.annotation_reminder(instructions, paths):
                return hint
        if not self.commands:
            return ""
        state = self.progress.state() if self.progress is not None else None
        if state is None or state != self._judged:
            self._said, self._judged = self._run(), state
        return self._said

    def _run(self) -> str:
        for command in self.commands:
            started = run_budget.now()
            _, code, output = _run_commands_out_of_band([command], tools._worktree_dir())[0]
            tools.record_command(f"(declared check) {command}", code, run_budget.now() - started)
            if code in (0, tools.STAGING_FAILED_EXIT_CODE):
                continue
            return (
                f"Your work would be rejected. A check that the plan declares for this Task fails on it (exit {code}). "
                f"Its output ends with:{_bounded_output_tail(output)}\n\nThe command: {_shortened(command)}\n\n"
                "Correct the cause, then reply with your summary. If the check cannot pass with the files that this Task may "
                "change, say in your summary what is missing."
            )
        return ""


# A check that has less time than this tells nothing about the work.
MIN_SECONDS_FOR_CHECKS = 120
MAX_SHOWN_COMMAND_CHARS = 1500


def _shortened(command: str) -> str:
    return command if len(command) <= MAX_SHOWN_COMMAND_CHARS else command[:MAX_SHOWN_COMMAND_CHARS] + " [...]"


def _execution_report(
    env: EnvelopeIn, error: BaseException | None, *, start: str = "", progress: checkpoint.Progress | None = None,
) -> dict[str, Any] | None:
    """What the model loop did with its limits, and why it ended: the facts that
    pkg/dispatch.ExecutionReport names. Only a Stage dispatch reports them."""
    if not _stage_output_identity(env):
        return None
    budget = run_budget.current()
    report: dict[str, Any] = {
        "endedBy": failures.ended_by(error), "elapsedSeconds": round(budget.elapsed(), 1), "modelSeconds": round(budget.model_seconds, 1),
        "toolSeconds": round(budget.tool_seconds, 1), "rounds": len(budget.replies), "roundLimit": agent.round_limit(),
    }
    if budget.seconds:
        report |= {"wallClockSeconds": budget.seconds, "finishSeconds": budget.finish}
    if "costCents" in budget.limits:
        report["costLimitCents"] = budget.limits["costCents"]
    if budget.waited_seconds:
        report["waitedSeconds"] = round(budget.waited_seconds, 1)
    if last := budget.last_request:
        report["lastRequest"] = {f"{name}Seconds" if name != "seconds" else name: round(value, 1) for name, value in last.items() if value != float("inf")}
    if start:
        report["startCommit"] = start
    if progress is not None:
        if progress.saved:
            report["checkpoint"] = progress.saved
        if progress.problem:
            report["checkpointProblem"] = progress.problem[:512]
    return report


def _begin_progress(env: EnvelopeIn) -> checkpoint.Progress | None:
    """The checkpoints of a Stage Task's attempt. A run without them still works."""
    if not _stage_output_identity(env):
        return None
    secrets = [str(env.raw.get("signedToken") or ""), os.environ.get("ANTHROPIC_API_KEY", ""), os.environ.get("OPENAI_API_KEY", "")]
    try:
        return checkpoint.Progress(tools._worktree_dir(), env.task_uid, env.raw["attemptID"], env.raw.get("declaredOutputPaths") or [], tools.take_touched, secrets)
    except commit.CommitError as exc:
        print(f"no checkpoints in this run: {exc}", file=sys.stderr, flush=True)
        return None


def _leaves_work_to_check(env: EnvelopeIn, exc: Exception, start_sha: str) -> bool:
    """Whether a loop that ended itself left work that its Task's check can judge.

    A failed attempt leaves no commit, so its repair starts from nothing and
    hears only why the loop ended. A commit goes to the independent check like
    any other: that check alone accepts work, and what it rejects is repaired
    from there with its findings. Only a Stage Task always has one."""
    return isinstance(exc, agent.LOOP_ENDED) and bool(_stage_output_identity(env)) and not _executor_finish_problem(env, start_sha)


def _attempt_evidence(env: EnvelopeIn) -> dict[str, Any] | None:
    """What an attempt did that delivers no commit: its last commands and the
    files it left changed. Never raises, so that it cannot hide why it failed."""
    evidence: dict[str, Any] = {}
    if commands := tools.drain_command_trace():
        evidence["commands"] = commands
    try:
        worktree_dir = tools._worktree_dir()
        files, total = commit.worktree_manifest(worktree_dir, commit.worktree_base_sha(worktree_dir, env.raw.get("branch", "")))
    except commit.CommitError:
        files, total = [], 0
    if files:
        evidence["changedFiles"] = [{"path": path, "status": status} for status, path in files]
        evidence["changedFileTotal"] = total
    return evidence or None


def _handle_executor_result(
    in_path: str,
    stub_path: str,
    env: EnvelopeIn,
    result_text: str,
    *,
    start_sha: str = "",
    usage: dict[str, Any] | None = None,
    execution: dict[str, Any] | None = None,
) -> int:
    """The executor branch (Phase 60 MIG-05, D-11/D-12/D-13's pod-side
    half): enforce the DeclaredOutputPaths commit chokepoint fail-closed
    BEFORE any commit lands, commit the worktree deterministically (never
    model-invoked, D-12), fail an empty diff as blocked (wire-parity with
    the CLI executor), and on a valid non-empty commit stamp
    git.headSHA/artifacts/runEvidence (an executor's product is a git diff).

    The commit is ALWAYS attempted: an executor dispatch is unconditionally
    write-capable (env.is_repo_write_capable()), and its diff IS the
    product of record.

    usage (D-1, plan 64-06): the caller's already-assembled usage dict
    (see [_assemble_usage]), threaded onto the valid-commit terminal write
    below.
    """
    worktree_dir = tools._worktree_dir()

    # D-11 (CR-01 root fix, 60-REVIEW.md): validate the COMPLETE branch
    # state — the paths of any commits the agent created during the loop
    # (base..HEAD, where base is the merge-base with the envelope's branch)
    # UNIONED with the uncommitted working-tree diff — so the check below
    # can reject fail-closed BEFORE the deterministic commit lands. `git
    # status --porcelain` alone sees only uncommitted changes: a
    # model-driven `git commit` routed through run_command (or any smuggled
    # shell) would hide its paths from that check entirely — the exact
    # bypass CR-01 reproduced. Bash writes routed around the tool-layer
    # confinement (write_file/edit_file) cannot escape this chokepoint
    # whether the agent leaves them uncommitted OR commits them itself.
    # Gitignored files remain non-writes (plan 60-10): neither `git status`
    # nor a base..HEAD tree diff reports an ignored, uncommitted file — but
    # force-committing one makes it part of the branch delta, and it is
    # then scope-checked like any other write.
    try:
        base_sha, head_sha_before, diff_paths = _executor_changes(env, start_sha)
    except commit.CommitError as exc:
        return _fail(
            in_path,
            stub_path,
            f"scope-base-unresolved: {exc}",
            terminal_reason="tool_failure",
            usage=usage,
            stage_env=env,
            execution=execution,
        )

    if not diff_paths:
        return _empty_diff_blocked(in_path, stub_path, env, usage=usage, execution=execution)

    violations = _undeclared(env, diff_paths)
    if violations:
        detail = (
            "declared-output-paths-violation: "
            f"{_name_some(violations, '; ')} not in DeclaredOutputPaths {env.raw.get('declaredOutputPaths') or []!r}"
        )
        if head_sha_before != base_sha:
            # Surface WHICH agent-created commit(s) carried the violation
            # onto the branch — best-effort: the fail-closed verdict above
            # never depends on this annotation succeeding.
            try:
                smuggled = commit.agent_commits(worktree_dir, base_sha)
            except commit.CommitError:
                smuggled = []
            if smuggled:
                detail += f"; agent-created commit(s): {', '.join(smuggled)}"
        return _fail(in_path, stub_path, detail, terminal_reason="blocked", usage=usage, stage_env=env,
                     run_evidence=_attempt_evidence(env), execution=execution)

    # WR-04 (60-REVIEW.md): collapse any agent-created commits back to the
    # checkout base BEFORE the deterministic commit, so the branch carries
    # exactly ONE TIDE-identity commit whose tree is the full dispatch
    # delta — a model-self-attributed commit never survives, and
    # changed_file_manifest (`git show HEAD`) below therefore reports the
    # COMPLETE delta rather than the final fragment only (IN-01).
    if head_sha_before != base_sha:
        try:
            commit.reset_to_base(worktree_dir, base_sha)
        except commit.CommitError as exc:
            return _fail(
                in_path,
                stub_path,
                f"commit-failed: {exc}",
                terminal_reason="tool_failure",
                usage=usage,
                stage_env=env,
                execution=execution,
            )

    try:
        head_sha, is_empty = commit.commit_worktree(worktree_dir, env.task_uid)
    except commit.CommitError as exc:
        return _fail(
            in_path, stub_path, f"commit-failed: {exc}", terminal_reason="tool_failure", usage=usage,
            stage_env=env, execution=execution,
        )

    if is_empty:
        # The diff check above found changes, but none remained by commit
        # time — only plausible under concurrent worktree mutation mid-
        # dispatch (there is no legitimate way for a deterministic,
        # single-writer post-loop step to see this). Treat identically to
        # the true empty-diff case rather than silently succeeding.
        return _empty_diff_blocked(in_path, stub_path, env, usage=usage, execution=execution)

    changed_files, changed_file_total = commit.changed_file_manifest(worktree_dir)
    artifacts = [path for _status, path in changed_files]
    run_evidence: dict[str, Any] = {
        "changedFiles": [{"path": path, "status": status} for status, path in changed_files],
        "changedFileTotal": changed_file_total,
    }
    # Phase 60 D-15 (plan 60-08): populate the previously-empty
    # RunEvidence.Commands from the run_command trace this dispatch just
    # accumulated. omitempty parity with the Go struct — a dispatch that
    # ran zero commands emits no "commands" key at all, never `commands: []`.
    commands = tools.drain_command_trace()
    if commands:
        run_evidence["commands"] = commands

    envelope.write_envelope_out(
        _out_path_for(in_path),
        exit_code=0,
        result=_one_line(result_text),
        terminal_reason="completed",
        git={"headSHA": head_sha},
        artifacts=artifacts,
        run_evidence=run_evidence,
        usage=usage,
        execution=execution,
        **_stage_output_identity(env),
    )
    envelope.write_termination_stub(
        stub_path,
        exit_code=0,
        terminal_reason="completed",
        changed_file_count=changed_file_total,
        usage=usage,
    )
    return 0


def _handle_reduce_result(
    in_path: str,
    stub_path: str,
    sibling_names: list[str],
    result_text: str,
    *,
    usage: dict[str, Any] | None = None,
) -> int:
    """The reduce branch's post-agent step (Phase 63 plan 08, MIG-06's
    removal prerequisite): validate the judge's structured winner selection
    against the declared sibling names (agent.validate_reduce_winner,
    fail-closed exact-match, D-08/D-09), then write the SAME validated
    value onto both the out.json and termination-stub channels the
    controller already reads (task_controller.go's
    handleTidepoolJudgeCompletion reads out.Reduce.Winner;
    podjob/backend.go's termination-message fallback reads
    TerminationStub.ReduceWinner).

    Exit code stays 0 regardless of whether a valid winner was found: per
    EnvelopeIn.Reduce's own doc comment (pkg/dispatch/envelope.go), an
    empty or invalid winner is NOT a dispatch-level error — the
    controller's own fail-closed membership check is what fails the whole
    reduce group (Phase 56 D-08/D-09), never this function. An empty
    winner omits the `reduce` key from out.json (and `reduceWinner` from
    the stub) entirely, mirroring [envelope.write_envelope_out]'s
    omit-when-empty discipline, rather than writing a
    `"reduce": {"winner": ""}` placeholder.

    usage (D-1, plan 64-06): the caller's already-assembled usage dict
    (see [_assemble_usage]), threaded onto both writes below regardless of
    winner validity — a reduce dispatch that judged but picked an invalid
    winner still burned real tokens.
    """
    winner = agent.validate_reduce_winner(result_text, sibling_names)
    envelope.write_envelope_out(
        _out_path_for(in_path),
        exit_code=0,
        result=_one_line(result_text),
        terminal_reason="completed",
        reduce_winner=winner,
        usage=usage,
    )
    envelope.write_termination_stub(
        stub_path,
        exit_code=0,
        terminal_reason="completed",
        reduce_winner=winner,
        usage=usage,
    )
    return 0


def _build_default_model(env: EnvelopeIn) -> Any:
    """init_chat_model construction (Phase 63 D-08/PROV-01). ONE
    provider-agnostic construction site for every SUPPORTED_VENDORS entry —
    no vendor-conditional branch. `env.provider_vendor` already carries
    exactly the token `init_chat_model`'s provider-prefix string form
    expects ("anthropic", "openai"), so no vendor-name translation table is
    introduced (63-RESEARCH.md §Anti-Patterns).

    D-07 REVISED posture preserved for both vendors: no defensive factory,
    no pre-flight probe, no client subclass. This function passes no
    `base_url` — CA trust and upstream routing come purely from the pod's
    own `ANTHROPIC_BASE_URL`/`OPENAI_BASE_URL` and `SSL_CERT_FILE` env vars
    (already set by jobspec.go); both underlying SDK clients read their own
    base-URL env var.

    `env.provider_params` is validated through `params.validate_provider_params`
    BEFORE construction; a rejection raises `params.ParamsError`, which
    `main()`'s existing `except` around the `build_model` call converts to
    the structured `agent-error` fail-closed exit — a model is never
    constructed with an unvalidated param.

    RESEARCH Open Question 1 (`ToolStrategy` vs `ProviderStrategy` for
    OpenAI structured output) resolves to keep `ToolStrategy` unchanged in
    `agent.py`'s `ROLE_REGISTRY` for both vendors this phase — it already
    proves the requirement's spirit ("same envelope, either provider") at
    zero risk to the Anthropic path. A provider-conditional `ProviderStrategy`
    for OpenAI is deferred as an evidence-based follow-up if the conformance
    laps (plan 63-10+) surface an OpenAI-specific `ToolStrategy` reliability
    problem — not added speculatively.
    """
    from langchain.chat_models import init_chat_model

    env_key_var = "ANTHROPIC_API_KEY" if env.provider_vendor == "anthropic" else "OPENAI_API_KEY"
    api_key = env.raw.get("signedToken") or os.environ.get(env_key_var)

    kwargs = params.validate_provider_params(env.provider_vendor, env.provider_params)
    endpoint_kwargs = inference.model_kwargs(env)
    if endpoint_kwargs is not None:
        kwargs.update(endpoint_kwargs)

    return inference.keep_thoughts(init_chat_model(
        f"{env.provider_vendor}:{env.provider_model}",
        api_key=api_key,
        **kwargs,
    ))


# init_chat_model's provider packages. Importing one costs seconds of CPU (the
# OpenAI SDK alone defines thousands of pydantic types).
_PROVIDER_MODULES = {"anthropic": "langchain_anthropic", "openai": "langchain_openai"}


def _prewarm_provider(vendor: str) -> threading.Thread | None:
    """Import the vendor's provider package on a daemon thread, overlapping it
    with the pre-model steps that wait on git, Bubblewrap, gate-command
    subprocesses and the credential sidecar. Errors are discarded here:
    model construction imports the package again and fails closed."""
    module = _PROVIDER_MODULES.get(vendor)
    if module is None:
        return None

    def load() -> None:
        try:
            importlib.import_module(module)
        except Exception:  # noqa: BLE001 — surfaced by model construction
            pass

    thread = threading.Thread(target=load, name="provider-prewarm", daemon=True)
    thread.start()
    return thread


def _run_commands_out_of_band(commands: list[str], worktree_dir: str) -> list[tuple[str, int, str]]:
    """Run EACH resolved pass-criterion command deterministically, capturing
    its exit code independently of the LLM's own tool narration (T-51-02 —
    the milestone's raison d'être: a red gate can NEVER be overridden by an
    LLM APPROVED). commands are the orchestrator-resolved, CEL-immutable-
    once-Locked VerificationSpec pass-criteria, never model-supplied.

    Phase 63 plan 63-14 (T-63-14 root cause, hack/scripts/test-verifier-
    readonly.sh probes (f)/(g)): runs via tools.run_command_in_staged_copy
    rather than directly against worktree_dir — this pod's /workspace mount
    is read-only under the Task-loop verifier's opts.ReadOnly variant
    (internal/dispatch/podjob/jobspec.go), and a cwd-writing gate command
    (e.g. `go build ./...` against a single-main-package module) used to
    fail EROFS with worktree_dir as cwd. tools.run_command_in_staged_copy is
    the SAME shared implementation Phase 60 WR-01 originated for
    executor_evidence._run_gate_command_against_sibling and this plan
    generalizes to this call site too.

    The return element is a three-tuple (command, exit_code, output) — the
    captured stdout/stderr, in the SAME labelled shape
    `tools.run_gate_command` already returns to the model
    (`exit_code=N\\nstdout:\\n...\\nstderr:\\n...`), so a reader sees one
    format regardless of which path produced it. `redact.redact_truncate` is
    applied HERE, at the point of capture — D-09's locked ordering (redact
    THEN truncate), never reversed, and never a raw subprocess buffer
    persisted anywhere. This exists because 63-09's root-cause investigation
    stalled precisely because a failing gate command's own captured stdout/
    stderr was not retrievable anywhere beyond the one-line findings.json
    evidence string.

    tools.run_command_in_staged_copy never raises (T-60-05-05's DoS
    mitigation): a timeout records exit_code=124 with an explicit timeout
    marker (never empty), matching this function's prior TimeoutExpired
    handling exactly; a staging failure records
    tools.STAGING_FAILED_EXIT_CODE (also != 0, so it still dominates
    _assemble_verdict's verdict the same way any other failure does).
    """
    results: list[tuple[str, int, str]] = []
    for command in commands:
        exit_code, output = tools.run_command_in_staged_copy(command, worktree_dir, tools.gate_command_timeout())
        results.append((command, exit_code, redact.redact_truncate(output)))
    return results


def _bounded_output_tail(output: str) -> str:
    """Bound `output` to the last GATE_FINDING_OUTPUT_TAIL_BYTES UTF-8
    bytes, prefixed with a newline separator so the Finding evidence prefix
    (`command {cmd!r} exited with exit_code={n}`) stays byte-identical when
    concatenated. Returns the empty string for empty output — no separator
    is appended when there is nothing to append."""
    if not output:
        return ""
    data = output.encode("utf-8", errors="surrogateescape")
    tail = data[-GATE_FINDING_OUTPUT_TAIL_BYTES:] if len(data) > GATE_FINDING_OUTPUT_TAIL_BYTES else data
    return "\n" + tail.decode("utf-8", errors="surrogateescape")


def _assemble_verdict(
    llm_result_text: str, command_results: list[tuple[str, int, str]]
) -> verdict.GateDecision:
    """Assemble the final GateDecision (D-06/T-51-02).

    The LLM's own gate_decision text (parsed fail-closed via
    verdict.parse_gate_decision, D-04) is the baseline verdict, and its
    findings are kept behind the gate commands' own. ANY out-of-band
    command exiting non-zero structurally FORCES the verdict down to
    REPAIRABLE (or BLOCKED if the LLM itself already said BLOCKED) —
    dominance only ever pulls a verdict DOWN, never up, and a red gate-command
    Finding (dimension="gate-command", severity="blocker") carries exit_code=N
    for each failing command, followed by a GATE_FINDING_OUTPUT_TAIL_BYTES-
    bounded tail of the captured output (Phase 63 plan 63-14) — this string
    travels into the repair loop's own feedback prompt, so it is bounded
    tighter than the full persisted gate-output artifact. An empty
    command_results list (no authored pass-criteria at all — nothing ran)
    also stays fail-closed: never APPROVED, mirroring tools.py's
    fail-closed-if-empty discipline.
    """
    judged = verdict.parse_gate_decision(llm_result_text)

    gate_findings = [
        verdict.Finding(
            dimension="gate-command",
            severity="blocker",
            evidence=f"command {command!r} exited with exit_code={exit_code}{_bounded_output_tail(output)}",
        )
        for command, exit_code, output in command_results
        if exit_code != 0
    ]

    if not command_results:
        final_verdict = verdict.Verdict.BLOCKED
        summary = "no gate command ran: verification is not authored or unresolved"
    elif gate_findings:
        final_verdict = (
            verdict.Verdict.BLOCKED if judged.verdict == verdict.Verdict.BLOCKED else verdict.Verdict.REPAIRABLE
        )
        summary = f"{len(gate_findings)} of {len(command_results)} gate command(s) failed"
    else:
        final_verdict = judged.verdict
        summary = _one_line(judged.summary or llm_result_text)

    return verdict.GateDecision(verdict=final_verdict, summary=summary, findings=gate_findings + judged.findings)


# How often one comparison is asked before the check fails. A model that thinks in
# circles answers when it starts afresh.
COMPARISON_ATTEMPTS = 3
# What an endpoint's profile allows its Jobs together, one check may use for its short
# questions, up to this many.
MAX_COMPARISONS_AT_ONCE = 8
_counting = threading.Lock()


def _comparisons_at_once(env: EnvelopeIn) -> int:
    allowed = (env.raw.get("provider", {}).get("endpoint") or {}).get("maxConcurrent", 1)
    return max(1, min(allowed, MAX_COMPARISONS_AT_ONCE)) if type(allowed) is int else 1


def _asker(model: Any, run_agent_fn: Callable[..., str], raw_usage: dict[str, Any]) -> observations.Ask:
    """Ask one question about one observation, in a context of its own."""
    def ask(system: str, question: str, form: type[observations.Answer]) -> observations.Answer:
        for _ in range(COMPARISON_ATTEMPTS):
            used: dict[str, Any] = {}
            try:
                text = run_agent_fn(model, question, role=agent.COMPARE, system_prompt=system, usage_sink=used, response_format=agent.ToolStrategy(form))
            except (agent.UnreadReplyError, agent.RepeatedToolError, agent.RepeatedCallError):
                continue
            finally:
                with _counting:
                    agent.add_usage(raw_usage, used)
            if (answer := observations.read_answer(text, form)) is not None:
                return answer
        raise stage_task_check.CheckError(f"no answer to a comparison after {COMPARISON_ATTEMPTS} attempts")

    return ask


def _compare(checklist: observations.Checklist, ask: observations.Ask, reported: list[verdict.Finding], at_once: int, raw_usage: dict[str, Any]) -> None:
    try:
        checklist.compare(ask, reported, at_once)
    except Exception:
        if at_once > 1:
            # Nobody waits for the questions that are still open, so their tokens are missing.
            with _counting:
                raw_usage["usage_complete"] = False
        raise


def _executor_floor_gate_audit_line(gate_evidence: executor_evidence.ExecutorFloorGateEvidence | None) -> str:
    """Bounded, human-and-grep-legible audit string for the captured
    candidate/reference gate result (Phase 60 plan 12, T-60-12-02) — reused
    for BOTH the floor verdict's `summary` annotation and the evaluator
    pod's stdout audit line, so the SAME captured value is independently
    recoverable from either artifact (relap-5's own `evaluator-pod-log.txt`
    was 0 bytes — no captured pod-side gate value existed anywhere to
    rehabilitate the axis). Bounded to the PASS/FAIL/unavailable SUMMARY
    token only — never raw gate stdout, which
    executor_evidence.substitute_executor_evidence never returns in the
    first place."""
    candidate = (gate_evidence.candidate_gate_result if gate_evidence else None) or "n/a"
    reference = (gate_evidence.reference_gate_result if gate_evidence else None) or "n/a"
    return f"[gate-command: candidate={candidate} reference={reference}]"


def _apply_executor_floor_gate_dominance(
    decision: verdict.GateDecision,
    gate_evidence: executor_evidence.ExecutorFloorGateEvidence | None,
) -> verdict.GateDecision:
    """Structural counterpart to `_assemble_verdict`'s Task-loop command-
    dominance (T-51-02), applied to the executor-FLOOR verdict path (Phase
    60 plan 12, T-60-12-01/02/03). Before this, the `env.level=='system'`
    branch trusted the LLM's own GateDecision directly with no code-level
    cross-check against the deterministic gate result computed pod-side by
    executor_evidence.py — the exact gap that let relap-5 narrate "passing
    gate result" over a deterministic gate that could only have read
    FAIL/unavailable (60-VERIFICATION.md human item 2).

    `gate_evidence is None` means this system-level dispatch is NOT an
    executor-floor evaluation — plain SYS-01, which renders none of the 8
    executor-floor tokens — so `decision` is returned UNCHANGED, preserving the
    T-57-08-04 mixed-fleet byte-for-byte guarantee for every non-
    executor-floor path.

    Otherwise, dominance only ever pulls the verdict DOWN, never up
    (T-60-12-03's negative-preservation guarantee): a candidate gate result
    of exactly "PASS" leaves `decision.verdict`/`decision.findings`
    untouched — only the audit annotation is appended to `summary`, so a
    genuine PASS stays independently auditable without ever being
    over-downgraded. Any OTHER candidate gate result — FAIL, a timeout,
    "unavailable — ...", or a defensive None/missing capture — downgrades
    APPROVED/REPAIRABLE to REPAIRABLE (BLOCKED stays BLOCKED, mirroring
    `_assemble_verdict`'s own never-past-BLOCKED floor) and appends an
    explicit `dimension="gate-command"`, `severity="blocker"` Finding
    naming the contradiction.
    """
    if gate_evidence is None:
        return decision

    audit = _executor_floor_gate_audit_line(gate_evidence)
    annotated_summary = f"{decision.summary} {audit}".strip()

    if gate_evidence.candidate_gate_result == "PASS":
        return verdict.GateDecision(verdict=decision.verdict, summary=annotated_summary, findings=decision.findings)

    final = verdict.Verdict.BLOCKED if decision.verdict == verdict.Verdict.BLOCKED else verdict.Verdict.REPAIRABLE
    dominance_finding = verdict.Finding(
        dimension="gate-command",
        severity="blocker",
        evidence=(
            f"deterministic candidate gate result was {gate_evidence.candidate_gate_result!r}, not PASS — "
            "this structurally overrides the LLM judge's own verdict narration"
        ),
    )
    return verdict.GateDecision(verdict=final, summary=annotated_summary, findings=[*decision.findings, dominance_finding])


def _assemble_usage(env: EnvelopeIn, raw_usage: dict[str, Any]) -> dict[str, Any]:
    """The SINGLE site in this image where a dispatch's raw token usage is
    priced into the EnvelopeOut/TerminationStub `usage` block (D-1, plan
    64-06 — completing the wiring plan 64-04's pricing.build_usage and plan
    64-05's agent.run_agent usage_sink each delivered independently).

    Resolves env.provider_vendor's effective price table — the compiled
    table plus any TIDE_PRICING_OVERRIDES_JSON override, re-validated
    pod-side by pricing.effective_table — then prices `raw_usage` (the
    flattened sink agent.run_agent populated in place, or an empty dict
    when the caller has no aggregation to report) against it via
    pricing.build_usage. Never raises: both pricing.effective_table and
    pricing.build_usage are total over their inputs.

    Called once per dispatch that reached the model (all four run_agent_fn
    call sites in main(), and their except arms per plan 64-06 Task 2) —
    never for a pre-model failure, which passes no usage at all so a
    genuine zero-cost run and an unreported one stay distinguishable on the
    wire (see main()'s pre-model failure sites)."""
    overrides_json = os.environ.get(PRICING_OVERRIDES_ENV, "")
    named_usage = inference.usage(env, raw_usage)
    if named_usage is not None:
        return named_usage
    price_table = pricing.effective_table(env.provider_vendor, overrides_json)
    return pricing.build_usage(env.provider_vendor, env.provider_model, raw_usage, price_table)


def _cents(env: EnvelopeIn, tokens: dict[str, int]) -> int | None:
    """What the tokens of a run cost so far, or nothing for a service without a price."""
    usage = _assemble_usage(env, {**tokens, "iterations": 1, "usage_complete": True})
    return None if usage.get("costUnknown") else usage["estimatedCostCents"]


def main(
    argv: list[str] | None = None,
    *,
    in_path: str | None = None,
    termination_message_path: str | None = None,
    build_model: Callable[[EnvelopeIn], Any] | None = None,
    run_agent_fn: Callable[..., str] = _default_run_agent,
) -> int:
    """Entry point. `in_path`/`termination_message_path`/`build_model` are
    injectable seams so tests can drive the full flow offline with a fake
    chat model and tmp-path envelope dirs; production callers pass none of
    them and the paths resolve from the pod's env (D-03)."""
    del argv  # no CLI flags this phase; the entrypoint is entirely env/file-driven
    with run_budget.signals():
        return _dispatch(in_path, termination_message_path, build_model, run_agent_fn)


def _dispatch(
    in_path: str | None, termination_message_path: str | None, build_model: Callable[[EnvelopeIn], Any] | None, run_agent_fn: Callable[..., str],
) -> int:
    resolved_in_path = in_path or _default_envelope_path()
    stub_path = termination_message_path or _default_termination_message_path()

    # D-1 (plan 64-06): every _fail(...) call between here and the
    # build_model try/except below is a PRE-MODEL failure — the dispatch
    # never reached a provider, so none of them pass usage= (defaults to
    # None). Do not "fix" this by threading a fabricated zero; see
    # [_assemble_usage]'s docstring and T-64-22.
    # Stage Jobs transport the envelope in the worker's environment. It leaves
    # the environment before any subprocess (Git, gate commands) can inherit it.
    try:
        transported = envelope.take_transported(os.environ)
        if transported is not None:
            envelope.write_envelope_in(resolved_in_path, transported)
    except envelope.EnvelopeError as exc:
        return _fail(resolved_in_path, stub_path, f"envelope-invalid: {exc}")
    try:
        env = envelope.read_envelope_in(resolved_in_path)
    except envelope.EnvelopeMissingError:
        return _fail(resolved_in_path, stub_path, "envelope-missing")
    except envelope.EnvelopeError as exc:
        return _fail(resolved_in_path, stub_path, f"envelope-invalid: {exc}")
    caps = env.raw.get("caps") or {}
    wall_clock = caps.get("wallClockSeconds")
    tools.begin_gate_commands(wall_clock, run_budget.finish_seconds(wall_clock, caps.get("finishSeconds"), env.role))
    run_budget.current().limit_spending(caps, lambda tokens: _cents(env, tokens))
    agent.begin_model_rounds(caps.get("iterations"))

    if "mcp" in env.raw:
        original_run_agent = run_agent_fn
        def run_agent_fn(*args, **kwargs):
            receipts = []
            try:
                return original_run_agent(*args, **kwargs, mcp_grant=env.raw["mcp"], mcp_receipts=receipts)
            finally:
                # Only bounded metadata; no arguments, result content or bearer.
                receipt_path = Path(resolved_in_path).with_name("mcp-receipts.json")
                receipt_path.write_text(json.dumps({"receipts": receipts}), encoding="utf-8")

    # OBS-05/D-11: register OpenInference LangChain instrumentation + a
    # redacting OTLP exporter BEFORE build_model/run_agent so every span the
    # agent run produces is born under the extracted TRACEPARENT context.
    # Tracing-dark pods (no OTLP endpoint) never import the exporter stack,
    # which costs seconds of CPU.
    otlp_endpoint = os.environ.get("OTEL_EXPORTER_OTLP_ENDPOINT", "")
    if otlp_endpoint:
        from verifier import tracing
        tracing.setup(otlp_endpoint)

    if env.provider_vendor not in SUPPORTED_VENDORS:
        return _fail(
            resolved_in_path,
            stub_path,
            f"unsupported-vendor: expected one of {sorted(SUPPORTED_VENDORS)!r}, got {env.provider_vendor!r}",
            stage_env=env,
        )

    # D-11: resolve Role EXACTLY ONCE, immediately after the vendor gate and
    # before any model is built — mirrors agent.build_agent_for_role's own
    # ROLE_REGISTRY lookup without constructing an agent here. A role that is
    # not a registry key (including "" and None, the shapes a malformed or
    # absent envelope Role produces) fails closed: the process must never
    # reach build_model with an unresolved role.
    role = env.role
    if role not in agent.ROLE_REGISTRY or role == agent.COMPARE:
        return _fail(resolved_in_path, stub_path, f"unknown-role: {role!r}", stage_env=env)
    # The controller dispatches planners only at level "stage"
    # (internal/stage/planner_input.go); the Stage proposal is the only
    # planner contract. Any other level fails closed here, before a worktree
    # or model exists.
    if role == "planner" and env.level != "stage":
        return _fail(resolved_in_path, stub_path, f"unsupported-planner-level: {env.level!r}", stage_env=env)
    if build_model is None:
        _prewarm_provider(env.provider_vendor)

    # T-57-14: a write-capable dispatch needs its worktree materialized
    # BEFORE the agent loop runs — write_file/edit_file confine to it during
    # the loop, and commit_worktree assumes it exists afterward. See
    # commit.ensure_worktree's docstring for why this can't be a
    # model-invoked tool call.
    #
    # Gated on env.is_repo_write_capable(): an executor dispatch is
    # unconditionally write-capable. A Stage planner and every verifier stay
    # read-only-of-repo (D-A4) and carry no branch — calling ensure_worktree
    # for them fails on "empty branch".
    if env.is_repo_write_capable():
        try:
            commit.ensure_worktree(env.task_uid, env.raw.get("branch", ""), tools._worktree_dir())
        except commit.CommitError as exc:
            return _fail(resolved_in_path, stub_path, f"worktree-setup-failed: {exc}", stage_env=env)

    try:
        sandbox.check()
    except OSError as exc:
        return _fail(resolved_in_path, stub_path, str(exc), stage_env=env)

    try:
        task_check = stage_task_check.begin(env, tools._worktree_dir())
    except stage_task_check.CheckError as exc:
        return _fail(resolved_in_path, stub_path, f"stage-task-check: {exc}", stage_env=env)

    try:
        outcome_check = stage_outcome_check.begin(env, tools._worktree_dir())
    except stage_task_check.CheckError as exc:
        return _fail(resolved_in_path, stub_path, f"stage-outcome-check: {exc}", stage_env=env)

    if task_check is not None or outcome_check is not None:
        agent.begin_check_rounds()

    # MIG-01: read the prompt from promptPath when the envelope carries no
    # inline prompt. promptPath is manager-authored, never model-authored,
    # but is still resolved+confined against the workspace root before
    # reading — the same confinement discipline the write tools use. A
    # missing/unreadable/escaping promptPath fails closed; it is never a
    # fallback to an empty-prompt dispatch.
    prompt = env.prompt
    prompt_path = env.raw.get("promptPath") or ""
    if not prompt and prompt_path:
        resolved_prompt_path = _resolve_prompt_path(prompt_path)
        if resolved_prompt_path is None:
            return _fail(resolved_in_path, stub_path, f"prompt-unresolved: {prompt_path}", stage_env=env)
        try:
            raw_prompt_content = Path(resolved_prompt_path).read_text(encoding="utf-8")
        except OSError as exc:
            return _fail(resolved_in_path, stub_path, f"prompt-unresolved: {prompt_path}: {exc}", stage_env=env)
        # Phase 63 plan 63-14: a promptPath file in the promptArtifact shape
        # ({"spec":{"prompt":...}}) resolves to its inner .spec.prompt text;
        # a non-JSON promptPath file resolves to its raw text unchanged (see
        # _resolve_prompt_artifact_content's docstring for the full shape).
        prompt, is_artifact = _resolve_prompt_artifact_content(raw_prompt_content)
        if is_artifact and not prompt:
            return _fail(resolved_in_path, stub_path, f"prompt-unresolved: {prompt_path}: empty .spec.prompt in promptArtifact", stage_env=env)

    # Phase 60 MIG-05 plan 05 (D-07): a deterministic, non-agentic pre-step —
    # substitutes the 8 executor-floor evidence tokens
    # (diff/gate-result/run-evidence/tool-loop-trace per shadow-pair
    # sibling) with REAL content read from each sibling's own worktree/
    # envelope, pod-side, keyed by TIDE_SHADOW_CANDIDATE_UID/
    # TIDE_SHADOW_REFERENCE_UID. executor_evidence.py's own token-presence
    # check keeps this a true no-op — no subprocess runs at all — for any
    # prompt that carries none of the 8 tokens.
    prompt, executor_floor_gate_evidence = executor_evidence.substitute_executor_evidence(prompt, _workspace_root())

    # D-06: TIDE_GATE_COMMAND is set from the canonical gateCommand BEFORE
    # the agent runs, so the LLM's run_gate_command tool still functions —
    # advisory narration only, never the authoritative result (that's the
    # out-of-band capture below).
    command_results: list[tuple[str, int, str]] | None = None
    integration_results: list[tuple[str, int, str]] = []
    mechanical_check = task_check or outcome_check
    # A planning seat judges one proposal. It cannot produce an outcome
    # check or claim execution of the eventual plan's acceptance commands.
    proposal_review = (
        role == "verifier" and env.level == "stage" and mechanical_check is None
        and env.verify is None and bool(env.task_uid) and env.raw.get("loopRunID") == env.task_uid
        and isinstance(env.raw.get("attemptID"), str)
        and re.fullmatch(r"tide-stage-plan-[a-f0-9]{40}", env.raw["attemptID"]) is not None
    )
    if mechanical_check is not None and "integrationGate" in mechanical_check.context:
        integration_results = _run_commands_out_of_band([mechanical_check.context["integrationGate"]], tools._worktree_dir())
    if env.verify is not None:
        gate_command = env.verify.get("gateCommand", "")
        if gate_command:
            os.environ[tools.GATE_COMMAND_ENV] = gate_command
        if role != "executor":  # Its worktree does not hold its work yet.
            command_results = _run_commands_out_of_band(env.verify.get("commands") or [], tools._worktree_dir())
        if role == "verifier":
            # Receipt ordinals follow declaration order, with integration last,
            # regardless of execution order. Never collapse duplicate commands.
            extra = integration_results if task_check is not None and "commandDigests" in task_check.context else []
            for n, (command, _exit_code, output) in enumerate([*command_results, *extra], 1):
                tools.record_gate_result(command, output, exit_code=_exit_code,
                                         checkpoint=getattr(mechanical_check, "checkpoint", ""),
                                         attempt=env.raw.get("attemptID", ""), integration=n > len(command_results))

    # The sidecar starts ungated beside the init containers in Stage pods; by
    # now imports and the pre-model steps have usually outlasted its bind.
    try:
        inference.await_credproxy(os.environ.get(inference.CREDPROXY_ADDR_ENV, ""))
    except OSError as exc:
        return _fail(resolved_in_path, stub_path, f"credproxy-unavailable: {exc}", stage_env=env)

    try:
        model = (build_model or _build_default_model)(env)
    except Exception as exc:  # noqa: BLE001 — fail-closed: a build_model failure is a structured, nonzero exit
        # D-1 (plan 64-06): NO usage — the model was never successfully
        # constructed, so no dispatch to a provider ever happened. Passing
        # nothing (rather than a fabricated zero) keeps this genuinely
        # never-attempted case distinguishable from a real zero-cost run.
        return _fail(resolved_in_path, stub_path, f"agent-error: {exc}", stage_env=env)

    # D-1 (plan 64-06): ONE raw usage-aggregation sink for this dispatch.
    # agent.run_agent populates it in place (plan 64-05's usage_sink
    # contract) regardless of which role branch below runs, and even on the
    # exception path (try/finally inside run_agent) — priced exactly once
    # via _assemble_usage immediately before each terminal write.
    raw_usage: dict[str, Any] = {}

    if role == "planner":
        # HARDENING (c): a planner run that uses its last model round without
        # a schema-valid emission converts to agent.EmissionExhaustedError
        # (agent.run_agent) and routes here as a structured invalid_output —
        # NOT the generic agent-error crash path below. This except clause
        # takes precedence over any broader catch; any OTHER planner
        # agent-loop exception still falls through to agent-error, unchanged.
        schema = stage_emission.bind_emission(prompt, tools._worktree_dir())
        try:
            with run_budget.interruptible():
                result_text = run_agent_fn(model, prompt, role=role, level=env.level, usage_sink=raw_usage,
                                           response_format=agent.ToolStrategy(schema))
        except agent.EmissionExhaustedError as exc:
            # D-1 (plan 64-06): the model ran (and burned real tokens)
            # before exhausting the recursion limit without a schema-valid
            # emission — assemble and report usage on this failure too.
            return _fail_emission_miss(
                resolved_in_path,
                stub_path,
                f"{EMISSION_MISS_REASON}: recursion limit reached without a schema-valid emission: {exc}",
                usage=_assemble_usage(env, raw_usage),
                stage_env=env,
                execution=_execution_report(env, exc.__cause__),
            )
        except (Exception, run_budget.Interrupt) as exc:  # noqa: BLE001 — fail-closed: any other planner agent-loop failure is a structured, nonzero exit
            error = exc.error if isinstance(exc, run_budget.Interrupt) else exc
            return _fail(
                resolved_in_path, stub_path, failures.reason(error), usage=_assemble_usage(env, raw_usage),
                terminal_reason=failures.terminal_reason(error), stage_env=env, execution=_execution_report(env, error),
            )
        return _handle_planner_result(
            resolved_in_path, stub_path, env, result_text, schema, usage=_assemble_usage(env, raw_usage), execution=_execution_report(env, None)
        )

    if role == "executor":
        # However the loop ends, the work in the worktree outlives it: as a
        # commit for the independent check, or as a checkpoint that a further
        # attempt starts from.
        #
        # Phase 60 D-15 (plan 60-08): reset the in-process run_command
        # trace BEFORE the agent loop runs, so this dispatch's evidence is
        # isolated from any prior dispatch in the same process (relevant to
        # pytest and any future warm-pod reuse alike).
        tools.reset_command_trace()
        error: Exception | None = None
        start_sha, result_text = "", ""
        progress = _begin_progress(env)
        try:
            if env.raw.get("repairFindings"):
                start_sha = commit.worktree_head_sha(tools._worktree_dir())
            hooks = {} if progress is None else {"after_round": progress.after_round}
            checks = _DeclaredChecks(env, progress)
            with run_budget.interruptible():
                result_text = run_agent_fn(model, _executor_prompt(env, prompt), role=role, level=env.level, usage_sink=raw_usage,
                                           finish_problem=lambda: _executor_finish_problem(env, start_sha, checks), **hooks)
        except run_budget.Interrupt as stop:
            error = stop.error
        except Exception as exc:  # noqa: BLE001 — fail-closed: any executor agent-loop failure is a structured, nonzero exit
            error = exc
        if progress is not None:
            progress.save(final=True)
        usage = _assemble_usage(env, raw_usage)
        execution = _execution_report(env, error, start=progress.start if progress else "", progress=progress)
        if error is not None:
            if not _leaves_work_to_check(env, error, start_sha):
                return _fail(
                    resolved_in_path, stub_path, failures.reason(error), usage=usage, terminal_reason=failures.terminal_reason(error),
                    stage_env=env, run_evidence=_attempt_evidence(env), execution=execution,
                )
            result_text = f"Stopped before it finished: {error}. The independent check decides about the work it left."
        return _handle_executor_result(
            resolved_in_path, stub_path, env, result_text, start_sha=start_sha, usage=usage, execution=execution
        )

    if role == "reduce":
        # Phase 63 plan 08 (MIG-06's removal prerequisite): fail closed
        # BEFORE the agent ever runs when env.reduce is absent or carries no
        # siblings — a reduce dispatch with no sibling table is a caller bug
        # (task_controller.go's buildReduceEnvelopeIn always populates it for
        # a real dispatch), never a legitimate zero-candidate judge run.
        # This is distinct from an INVALID winner (handled by
        # _handle_reduce_result below, exit_code stays 0 — the controller's
        # own fail-closed membership check owns that case, D-08/D-09): a
        # missing reduce context means there is no sibling table to even
        # attempt judging from.
        #
        # This also closes the latent defect the generic fall-through below
        # carried for a reduce envelope: `run_agent_fn(model, prompt)` omits
        # the role, so a reduce dispatch that fell through would build a
        # VERIFIER agent with git_read/run_gate_command tools — the exact
        # opposite of Phase 56 D-06's zero-tool reducer. This branch removes
        # reduce from that path entirely (a defect closed, not merely a
        # feature added).
        reduce_context = env.reduce
        reduce_siblings = (reduce_context or {}).get("siblings") or []
        if not reduce_context or not reduce_siblings:
            # D-1 (plan 64-06): NO usage — this check fires BEFORE
            # run_agent_fn is ever called for this dispatch, so no tokens
            # were burned (a caller bug, not a judged-but-invalid run).
            return _fail(
                resolved_in_path,
                stub_path,
                "reduce-context-missing: env.reduce carries no siblings",
                terminal_reason="invalid_output",
                stage_env=env,
            )
        sibling_names = [s.get("name", "") for s in reduce_siblings]
        reduce_system_prompt = reduce_prompt.render_reduce_system_prompt(
            reduce_context, env.task_uid
        )
        try:
            result_text = run_agent_fn(
                model,
                prompt,
                role=role,
                level=env.level,
                system_prompt=reduce_system_prompt,
                usage_sink=raw_usage,
            )
        except Exception as exc:  # noqa: BLE001 — fail-closed: any reduce agent-loop failure is a structured, nonzero exit
            return _fail(
                resolved_in_path, stub_path, failures.reason(exc), usage=_assemble_usage(env, raw_usage),
                terminal_reason=failures.terminal_reason(exc), stage_env=env,
            )
        return _handle_reduce_result(
            resolved_in_path, stub_path, sibling_names, result_text, usage=_assemble_usage(env, raw_usage)
        )

    checklist: observations.Checklist | None = None
    try:
        outputs = "\n".join(f"{command}\n{output}" for command, _, output in [*integration_results, *(command_results or [])])
        if (outcome_check is not None or task_check is not None) and tools.gate_catalog():
            prompt = tools.gate_catalog() + "\n\n" + prompt
        if outcome_check is not None:
            checklist = observations.Checklist.of_stage(outcome_check, outputs)
            checklist.bind_commands(command_results or [], integration_results)
            result_text = run_agent_fn(model, outcome_check.prompt(prompt), role="verifier", level="stage", usage_sink=raw_usage,
                                       response_format=outcome_check.response_format(), checklist=checklist)
        elif task_check is not None:
            checklist = observations.Checklist.of_task(task_check, prompt, outputs)
            checklist.bind_commands(command_results or [], integration_results)
            result_text = run_agent_fn(model, prompt, usage_sink=raw_usage, checklist=checklist)
        else:
            result_text = run_agent_fn(model, prompt, usage_sink=raw_usage)
        if checklist is not None:
            if problem := checklist.missing():
                raise stage_task_check.CheckError(problem)
            reported = verdict.parse_gate_decision(result_text).findings + (outcome_check.open_findings() if outcome_check is not None else [])
            _compare(checklist, _asker(model, run_agent_fn, raw_usage), reported, _comparisons_at_once(env), raw_usage)
    except Exception as exc:  # noqa: BLE001 — fail-closed: any agent-loop failure is a structured, nonzero exit
        incomplete = checklist is not None and isinstance(exc, stage_task_check.CheckError)
        reason = f"{'stage-outcome-check' if outcome_check is not None else 'stage-task-check'}: {exc}" if incomplete else failures.reason(exc)
        failure = None
        if task_check is not None:
            try:
                if failure := task_check.transport_failure(exc):
                    reason = "inference transport failed"
                elif incomplete or isinstance(exc, (*agent.LOOP_ENDED, agent.UnreadReplyError)):
                    failure = task_check.stopped()
            except stage_task_check.CheckError as changed:
                exc, reason, incomplete = changed, failures.reason(changed), False
        usage = _assemble_usage(env, raw_usage)
        if failure and raw_usage.get("usage_complete") is not True:
            # Direct providers can report partial tokens before a timeout.
            # Preserve them and let settlement apply the reservation floor.
            usage["costUnknown"] = True
        return _fail(
            resolved_in_path, stub_path, reason,
            usage=usage, terminal_reason="" if failure else "invalid_output" if incomplete else failures.terminal_reason(exc), stage_env=env, check_failure=failure,
        )

    # Everything below is the verifier/system path — Phase 51's T-51-02
    # command-dominance verdict assembly and the Phase 55 System-loop
    # pure-judgment branch (keyed on env.level below).
    verdict_out: dict[str, Any] | None = None
    if proposal_review:
        verdict_out = verdict.parse_gate_decision(result_text).model_dump(by_alias=True)
    elif command_results is not None:
        assembled = _assemble_verdict(result_text, integration_results + command_results)
        if task_check is not None:
            assembled = observations.reconcile_gates(assembled, command_results)
            assembled = observations.lowered(checklist.weighed(assembled), checklist.problems())
        verdict_out = assembled.model_dump(by_alias=True)
    elif env.level == "system":
        # Phase 55 System-loop pure-judgment dispatch: env.verify is never
        # populated for this dispatch shape (a candidate-vs-baseline
        # comparison has no out-of-band gate command to run at all — SYS-01
        # compares declared candidate metadata against a declared baseline,
        # never executes a shell command), so command_results above stays
        # None and _assemble_verdict's command-dominance model (built for
        # the Task loop, T-51-02) does not apply here. Without this branch
        # verdict_out stays None unconditionally and NO verdict is EVER
        # written for a System-loop dispatch, regardless of what the LLM
        # judge decided — found live on kind during the Phase 55 SC1 proof
        # (every dispatch fail-closed to BLOCKED with an empty gateDecision,
        # not because the judgment was bad, but because it was never read).
        # Trust the LLM's own structured GateDecision directly as the
        # BASELINE — still fail-closed exactly like every other verdict
        # path, since verdict.parse_gate_decision's enum is backed by
        # classify_verdict.
        #
        # Phase 60 plan 12 (T-60-12-01/02): on an executor-FLOOR dispatch
        # (executor_floor_gate_evidence is not None), the pod-side
        # deterministic gate result captured by
        # executor_evidence.substitute_executor_evidence structurally
        # DOMINATES this baseline — mirroring _assemble_verdict's own
        # Task-loop command-dominance, which this level=="system" branch
        # previously never applied (the exact gap relap-5 hit live: an
        # APPROVED narrated over a gate that could only have read
        # FAIL/unavailable). A non-executor-floor level=="system" dispatch
        # (plain SYS-01 — executor_floor_gate_evidence is None) is unaffected:
        # _apply_executor_floor_gate_dominance returns the baseline
        # decision UNCHANGED.
        baseline_decision = verdict.parse_gate_decision(result_text)
        final_decision = _apply_executor_floor_gate_dominance(baseline_decision, executor_floor_gate_evidence)
        # T-60-12-02: print a bounded audit line (PASS/FAIL/unavailable
        # SUMMARY tokens only, never raw gate stdout) so the evaluator
        # pod's own log is non-empty and the captured gate result is
        # independently auditable outside out.json — relap-5's own
        # evaluator-pod-log.txt was 0 bytes, so no captured pod-side gate
        # value existed anywhere to rehabilitate the axis.
        print(
            f"[gate-command] executor-floor dominance check {_executor_floor_gate_audit_line(executor_floor_gate_evidence)}",
            flush=True,
        )
        verdict_out = final_decision.model_dump(by_alias=True)

    outcome_result = None
    if outcome_check is not None:
        try:
            outcome_result, outcome_decision = outcome_check.finish(command_results or [], integration_results, result_text, checklist)
            verdict_out = outcome_decision.model_dump(by_alias=True)
        except stage_task_check.CheckError as exc:
            return _fail(resolved_in_path, stub_path, f"stage-outcome-check: {exc}", usage=_assemble_usage(env, raw_usage), terminal_reason="invalid_output", stage_env=env)

    # T-53-28: findings.json is written iff a parseable verdict was
    # assembled — the EXACT condition applyLoopStatus's LastEvaluation
    # predicate reads through the role-aware ReadVerifierOut relay
    # (out.Verdict != nil), so disk presence tracks the controller's
    # taskFindingsStageable predicate 1:1. A write failure here is the sole
    # permitted divergence and must NEVER mask the out.json/stub relay below
    # — it is exactly the case tide-push's fail-closed staging guard
    # (cmd/tide-push/main.go:1242-1252) exists to catch, deliberately not
    # softened.
    if verdict_out is not None:
        try:
            envelope.write_findings(_findings_path_for(resolved_in_path), verdict=verdict_out)
        except OSError as exc:
            print(f"findings.json write failed: {exc}", file=sys.stderr)

        # Phase 63 plan 63-14: write the gate-command output artifact at the
        # SAME site, under the SAME fail-soft posture as findings.json above
        # — the artifact is evidence, and losing evidence must not turn a
        # real verdict into a crash. Gated on command_results (not just
        # verdict_out) so a System-loop dispatch with no out-of-band command
        # at all (command_results stays None; verdict_out is set via the
        # LLM-trusted-baseline branch instead) writes no artifact — mirrors
        # this function's other "no gate command at all" no-op guarantees.
        if command_results is not None:
            try:
                envelope.write_gate_output(
                    _gate_output_path_for(resolved_in_path),
                    entries=[
                        {"command": command, "exitCode": exit_code, "output": output}
                        for command, exit_code, output in command_results
                    ],
                )
            except OSError as exc:
                print(f"{GATE_OUTPUT_FILENAME} write failed: {exc}", file=sys.stderr)

    usage = _assemble_usage(env, raw_usage)
    check_result = None
    if task_check is not None:
        try:
            check_result = task_check.finish(command_results or [], integration_results, checklist.records())
        except stage_task_check.CheckError as exc:
            return _fail(resolved_in_path, stub_path, f"stage-task-check: {exc}", usage=usage, stage_env=env)
    envelope.write_envelope_out(
        _out_path_for(resolved_in_path),
        exit_code=0,
        result=_one_line(result_text),
        verdict=verdict_out,
        usage=usage,
        terminal_reason="completed" if mechanical_check is not None or proposal_review else "",
        git={"headSHA": mechanical_check.checkpoint} if mechanical_check is not None else None,
        stage_task_check=check_result,
        stage_outcome_check=outcome_result,
        **(_stage_output_identity(env) if mechanical_check is not None or proposal_review else {}),
    )
    envelope.write_termination_stub(
        stub_path,
        exit_code=0,
        gate_decision=verdict_out["verdict"] if verdict_out else "",
        findings_count=len(verdict_out["findings"]) if verdict_out else 0,
        high_severity_count=(
            sum(1 for f in verdict_out["findings"] if f["severity"] == "blocker") if verdict_out else 0
        ),
        usage=usage,
    )
    return 0


def _fail(
    in_path: str,
    stub_path: str,
    reason: str,
    *,
    terminal_reason: str = "",
    usage: dict[str, Any] | None = None,
    stage_env: EnvelopeIn | None = None,
    check_failure: dict[str, Any] | None = None,
    run_evidence: dict[str, Any] | None = None,
    execution: dict[str, Any] | None = None,
) -> int:
    """Write a structured failure TerminationStub and (best-effort)
    EnvelopeOut, then return exit code 1 — fail-closed, never a silent
    success.

    terminal_reason defaults to "" (unset), preserving every pre-Phase-60
    call site's byte-identical behavior. Phase 60 MIG-05 callers pass an
    explicit pkg/dispatch.TerminalReason value (e.g. "blocked" for a
    DeclaredOutputPaths violation, "tool_failure" for a commit failure) so
    a failure this specific gets classified precisely rather than left in
    the generic unset bucket.

    usage (D-1, plan 64-06) defaults to None, preserving every pre-D-1 call
    site's byte-identical stub/envelope shape: a caller passes the
    assembled usage dict ONLY when the model actually ran before this
    failure (main()'s dispatch-branch except arms, and the _handle_*
    helpers' post-dispatch commit failures) — every PRE-model failure site
    (envelope-missing, unsupported-vendor, unknown-role, worktree-setup,
    prompt-unresolved, build_model itself, reduce-context-missing) passes
    nothing, so a genuine zero-cost run and a never-attempted one stay
    distinguishable on the wire (T-64-22).
    """
    identity = _stage_output_identity(stage_env)
    if identity and not terminal_reason:
        terminal_reason = "tool_failure"
    envelope.write_termination_stub(
        stub_path, exit_code=1, reason=reason, terminal_reason=terminal_reason, usage=usage
    )
    try:
        envelope.write_envelope_out(
            _out_path_for(in_path),
            exit_code=1,
            result="",
            reason=reason,
            terminal_reason=terminal_reason,
            usage=usage,
            stage_task_check=check_failure,
            run_evidence=run_evidence,
            execution=execution,
            **identity,
        )
    except OSError:
        pass  # in.json's own directory may not exist at all (envelope-missing)
    return 1


def _exit(code: int) -> None:
    """End the process without interpreter teardown, which spends seconds of
    CPU freeing the SDK object graph. Every terminal artifact is already
    written and closed; registered spans and buffered output are flushed
    here because os._exit skips atexit handlers and stream finalizers. A
    failed flush never changes the dispatch's exit status."""
    try:
        if "verifier.tracing" in sys.modules:
            sys.modules["verifier.tracing"].shutdown()
        sys.stdout.flush()
        sys.stderr.flush()
    finally:
        os._exit(code)


if __name__ == "__main__":
    _exit(main(sys.argv[1:]))
