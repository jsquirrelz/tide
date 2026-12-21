"""Python re-implementation of the TIDE dispatch envelope wire contract.

Field-for-field port of pkg/dispatch/envelope.go's JSON shapes (D-03). The
Python image cannot import the Go package (import-firewalled, see
pkg/dispatch/doc.go), so this module independently re-implements the JSON
wire shapes this image reads (EnvelopeIn) and writes (EnvelopeOut,
TerminationStub) directly from the Go struct tags — the tags are the frozen
contract, not this module.

Phase 50 (D-02/D-03) extends both writers with the mirrored
TerminalReason/RunEvidence/loopRunID/attemptID fields hand-ported from
pkg/dispatch/terminal_reason.go and pkg/dispatch/run_evidence.go — proven
against the shared pkg/dispatch/testdata/envelope_out_golden.json fixture
(tests/conftest.py:ENVELOPE_OUT_GOLDEN_FIXTURE).
"""

from __future__ import annotations

import json
import os
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

# Wire-contract discriminators (pkg/dispatch/envelope.go:21-38). Consumers
# MUST reject any envelope whose apiVersion/kind does not match these exactly
# — the same invariant ValidateAPIVersionKind (:446) enforces on the Go side.
API_VERSION = "dispatch.tideproject.k8s/v1alpha1"
KIND_IN = "TaskEnvelopeIn"
KIND_OUT = "TaskEnvelopeOut"

# TerminationStub (pkg/dispatch/envelope.go:394) must stay under this many
# serialized bytes — it is written to the Job's 4 KB termination message.
TERMINATION_STUB_MAX_BYTES = 4096


class EnvelopeError(Exception):
    """Raised when in.json is malformed or fails strict apiVersion/kind
    validation. Never partially processed — a hard failure, mirroring
    harness.ReadEnvelopeIn's contract (D-A3)."""


class EnvelopeMissingError(EnvelopeError):
    """Raised when the envelope file at the given path does not exist."""


@dataclass
class EnvelopeIn:
    """Field-for-field port of pkg/dispatch/envelope.go's EnvelopeIn (:45).

    Only the fields this image's runtime consumes are typed explicitly.
    `raw` carries the full decoded document so unknown/future fields
    round-trip untouched (accept-and-ignore) instead of being rejected.

    `verify` mirrors the Go EnvelopeIn.Verify *VerifyContext pointer+omitempty
    field (D-03): None when absent, a plain dict when present. Kept as an
    untyped dict here — Phase 51 is the consumer that reads the concrete
    `gateCommand` (canonical primary) and `commands` (the resolved ordered
    pass-criteria list, `[gateCommand] ++ commands` per Plan 06) fields
    directly off this raw dict; the field itself stays an untyped passthrough
    rather than growing a typed VerifyContext dataclass.

    `rung` mirrors the Go EnvelopeIn.Rung field (Phase 57 D-G1) — the
    shadow-pair DISPATCH level ("project"|"milestone"|"phase"|"plan"|"task"),
    empty on every non-rung dispatch. It is the same kind of dispatch-shape
    field as `role`/`level` (conceptually adjacent to them), but is declared
    with the other defaulted fields below to satisfy Python dataclass field
    ordering (fields without defaults must precede fields with one).

    `provider_params` mirrors the Go EnvelopeIn.Provider.Params field
    (pkg/dispatch/provider.go, Phase 63 D-08/T-63-03-01) — a plain
    str-to-str passthrough map of per-vendor model tuning knobs (e.g.
    temperature/top_p). Always a dict, never None: absent or null on the
    wire coerces to `{}` so an existing anthropic-only dispatch without a
    `provider.params` key keeps parsing unchanged. This is the wire layer
    only — no key validation or normalization happens here (that is plan
    63-06's job at the single model-construction site).

    `reduce` mirrors the Go EnvelopeIn.Reduce *ReduceDispatchContext field
    (pkg/dispatch/envelope.go, Phase 63 D-08/T-63-03-01) — the sibling table
    + shape context a tidepool judge reduce dispatch needs to select a
    winner. `None` on every non-reduce dispatch (absent or explicit null on
    the wire); a plain untyped dict when present, mirroring `verify`'s own
    untyped-passthrough treatment above rather than growing a typed
    dataclass for a single Phase-63 consumer.
    """

    api_version: str
    kind: str
    task_uid: str
    role: str
    level: str
    prompt: str
    provider_vendor: str
    provider_model: str
    rung: str = ""
    verify: dict[str, Any] | None = None
    provider_params: dict[str, str] = field(default_factory=dict)
    reduce: dict[str, Any] | None = None
    raw: dict[str, Any] = field(default_factory=dict)

    def is_repo_write_capable(self) -> bool:
        """Byte-for-byte mirror of pkg/dispatch.EnvelopeIn.IsRepoWriteCapable
        (envelope.go, Phase 60 D-G1, corrected Phase 61 61-08): true for an
        executor Task (role=="executor") and true for a Phase-57 rung-marked
        shadow-pair PLANNER sibling (role=="planner" and rung != ""). False
        for an ordinary hierarchy planner (role=="planner", rung=="") and
        for a verifier dispatch of any rung — all three keep the D-A4
        zero-repo-write invariant.

        Phase 61 61-08 live-lap regression (fixed here): the prior
        `self.role == "executor" or bool(self.rung)` made ANY role
        write-capable once rung was non-empty — including "verifier". A
        filter/tournament-panel verifier's own envelope copies its
        candidate sibling's rung for tracking
        (buildFilterVerifierEnvelopeIn/buildTournamentVerifierEnvelopeIn,
        Go side), never to grant write capability, so a real verifier
        dispatch against a rung-carrying candidate incorrectly evaluated
        true here and this module's own worktree pre-step
        (commit.ensure_worktree) failed closed with "empty branch" on
        every seat. Requiring role=="planner" alongside a non-empty rung
        restores the documented intent.

        This is the SINGLE definition of write-capability on the Python
        side, mirroring the Go doc comment's own reasoning: every call site
        (the __main__.py worktree pre-step gate and its commit call) should
        read this one predicate instead of hand-spelling `self.rung`
        truthiness independently, so the two never drift apart.
        """
        return self.role == "executor" or (self.role == "planner" and bool(self.rung))


# The variable a Stage Job's worker receives its envelope in. The worker writes
# in.json itself, in place of a legacy pod's envelope-writer init container.
ENVELOPE_IN_B64_ENV = "ENVELOPE_IN_B64"


def write_envelope_in(path: str | os.PathLike[str], encoded: str) -> None:
    """Write a transported (base64) EnvelopeIn document to path, replacing
    any earlier copy whole. The bytes are written as received; validation
    stays with read_envelope_in, exactly as for an init-container write.

    Raises:
        EnvelopeError: the value is not base64 or the file cannot be written.
    """
    import base64
    import binascii

    try:
        data = base64.b64decode(encoded, validate=True)
    except (binascii.Error, ValueError) as exc:
        raise EnvelopeError(f"transported envelope is not base64: {exc}") from exc
    target = Path(path)
    partial = target.with_name(target.name + ".partial")
    try:
        target.parent.mkdir(parents=True, exist_ok=True)
        partial.write_bytes(data)
        os.replace(partial, target)
    except OSError as exc:
        raise EnvelopeError(f"write envelope {target!s}: {exc}") from exc


def read_envelope_in(path: str | os.PathLike[str]) -> EnvelopeIn:
    """Read and strictly validate a TaskEnvelopeIn document at path.

    Strict apiVersion/kind equality is the FIRST check performed, before any
    other field is read — mirrors ValidateAPIVersionKind
    (pkg/dispatch/envelope.go:446): a skewed apiVersion/kind or malformed
    JSON is a hard failure, never partial processing.

    Raises:
        EnvelopeMissingError: the file at path does not exist.
        EnvelopeError: the file is unreadable, not valid JSON, not a JSON
            object, or its apiVersion/kind does not match exactly.
    """
    try:
        with open(path, encoding="utf-8") as f:
            raw = json.load(f)
    except FileNotFoundError as exc:
        raise EnvelopeMissingError(f"envelope not found: {path!s}") from exc
    except (OSError, json.JSONDecodeError) as exc:
        raise EnvelopeError(f"read envelope {path!s}: {exc}") from exc

    if not isinstance(raw, dict):
        raise EnvelopeError(
            f"read envelope {path!s}: expected a JSON object, got {type(raw).__name__}"
        )

    got_api_version = raw.get("apiVersion")
    if got_api_version != API_VERSION:
        raise EnvelopeError(
            f"unrecognized apiVersion: expected {API_VERSION!r}, got {got_api_version!r}"
        )

    got_kind = raw.get("kind")
    if got_kind != KIND_IN:
        raise EnvelopeError(f"unrecognized kind: expected {KIND_IN!r}, got {got_kind!r}")

    if "mcp" in raw:
        from .mcp_client import MCPError, validate_grant
        try:
            if raw.get("reduce") is not None:
                raise MCPError("mcp reducer denied")
            raw["mcp"] = validate_grant(raw["mcp"], raw.get("role"))
        except MCPError:
            raise EnvelopeError("invalid MCP grant") from None

    provider = raw.get("provider")
    if provider is None:
        provider = {}
    elif not isinstance(provider, dict):
        raise EnvelopeError(
            f"read envelope {path!s}: 'provider' must be a JSON object, got {type(provider).__name__}"
        )

    verify = raw.get("verify")
    if verify is not None and not isinstance(verify, dict):
        raise EnvelopeError(
            f"read envelope {path!s}: 'verify' must be a JSON object, got {type(verify).__name__}"
        )

    if raw.get("level") == "stage" and raw.get("rung"):
        raise EnvelopeError("Stage planners cannot use legacy rung dispatch")

    env = EnvelopeIn(
        api_version=got_api_version,
        kind=got_kind,
        task_uid=raw.get("taskUID", ""),
        role=raw.get("role", ""),
        level=raw.get("level", ""),
        prompt=raw.get("prompt", ""),
        provider_vendor=provider.get("vendor", ""),
        provider_model=provider.get("model", ""),
        rung=raw.get("rung", ""),
        verify=verify,
        provider_params=provider.get("params") or {},
        reduce=raw.get("reduce") or None,
        raw=raw,
    )
    from . import inference
    try:
        inference.profile(env)
    except (ValueError, KeyError, TypeError) as exc:
        raise EnvelopeError("invalid inference endpoint contract") from exc
    return env


def write_envelope_out(
    path: str | os.PathLike[str],
    *,
    exit_code: int,
    result: str,
    reason: str = "",
    terminal_reason: str = "",
    loop_run_id: str = "",
    attempt_id: str = "",
    task_uid: str = "",
    completed_at: str = "",
    run_evidence: dict[str, Any] | None = None,
    verdict: dict[str, Any] | None = None,
    child_crds: list[dict[str, Any]] | None = None,
    git: dict[str, str] | None = None,
    artifacts: list[str] | None = None,
    reduce_winner: str = "",
    planning_artifact: str = "",
    stage_proposal: dict[str, Any] | None = None,
    stage_task_check: dict[str, Any] | None = None,
    stage_outcome_check: dict[str, Any] | None = None,
    usage: dict[str, Any] | None = None,
) -> None:
    """Write an EnvelopeOut document to path (D-01 scope, extended by
    Phase 50 D-02/D-03, Phase 51 D-06, Phase 57 D-14/MIG-02).

    Emits apiVersion/kind/exitCode/result/terminalReason (+reason when
    exit_code is nonzero). Per pkg/dispatch/envelope.go IsEnvelopeComplete
    (:445), a complete envelope has ExitCode==0 AND
    len(ChildCRDs)==ChildCount; omitting both `childCRDs`/`childCount` keys
    leaves ChildCount implicitly 0, which is complete for an executor-level
    dispatch. Written 0o644 (harness.WriteEnvelopeOut's own permission).

    terminal_reason mirrors pkg/dispatch.TerminalReason (D-02) — the closed
    5-value enum `completed | cap_exceeded | blocked | tool_failure |
    invalid_output`. The empty string is the unset sentinel and is written
    verbatim as `terminalReason` UNCONDITIONALLY (never gated, mirroring
    Go's field with no `omitempty` tag) — it is NEVER silently defaulted to
    `"completed"`; consumers MUST treat an unset terminalReason as NOT
    completed (fail-closed, matching verdict.classify_verdict's discipline).

    loop_run_id/attempt_id mirror EnvelopeOut.LoopRunID/AttemptID (D-01) —
    joined as `loopRunID`/`attemptID` only when non-empty, mirroring Go's
    `omitempty` tag on both fields.

    run_evidence mirrors EnvelopeOut.RunEvidence (D-03) — joined as
    `runEvidence` only when not None, mirroring Go's `omitempty` tag. The
    CALLER owns bounding the dict before passing it in (this function does
    no truncation) — see pkg/dispatch.RunEvidence.Bounded's consts:
    at most 100 changedFiles entries (256 bytes per path), at most 10
    commands entries (256 bytes each), and at most 64 bytes each for
    model/promptVersion/runtimeVersion/specID/lockingCommit.

    verdict mirrors EnvelopeOut.Verdict *GateDecision (D-06) — joined as
    `verdict` only when not None, mirroring Go's pointer+`omitempty` tag.
    Populated only by verifier dispatches (the caller's responsibility to
    assemble the dict, e.g. via `GateDecision.model_dump(by_alias=True)`);
    non-verify dispatches pass None and never serialize a "verdict" key.

    child_crds mirrors EnvelopeOut.ChildCRDs (Phase 57 D-14) — when not
    None, joins BOTH `childCRDs` (the list, verbatim) and `childCount`
    (`len(child_crds)`, UNEXPANDED) in the same branch; both keys are
    omitted entirely when child_crds is None, mirroring Go's `omitempty` on
    both fields. Never emit one without the other: Go's IsEnvelopeComplete
    requires len(ChildCRDs)==ChildCount, so a mismatch is an incomplete
    envelope. This `childCount` is DISTINCT from
    [write_termination_stub]'s `child_count` — this one is unexpanded
    because the producer-side completeness check compares it against
    len(childCRDs) on THIS document, while the stub's is tidepool-expanded
    because the controller compares it against materialized CRs. Getting
    these backwards is the easy mistake; see [expanded_child_count]'s
    docstring for the full contrast.

    git mirrors EnvelopeOut.Git *GitOutput{HeadSHA string} (Phase 60
    MIG-05, pkg/dispatch/envelope.go:419-424) — joined as `git` only when
    not None, mirroring Go's pointer+`omitempty` tag. Populated by an
    executor dispatch after a non-empty worktree commit (the caller passes
    `{"headSHA": <sha>}`); a dispatch whose product is child-CRD
    materialization (an ordinary planner) never sets this.

    artifacts mirrors EnvelopeOut.Artifacts []string (Phase 60 MIG-05,
    pkg/dispatch/envelope.go:400-403) — joined as `artifacts` only when not
    None, mirroring the same optional-field discipline every other
    parameter here follows. The CALLER owns populating the list (e.g. the
    executor's changed-file paths); this function does no derivation.

    reduce_winner mirrors EnvelopeOut.Reduce.Winner (Phase 63 plan 08,
    pkg/dispatch/envelope.go:504/512-519) — joined as a `reduce` object
    (`{"winner": reduce_winner}`) only when reduce_winner is NON-EMPTY,
    mirroring Go's pointer+`omitempty` tag on EnvelopeOut.Reduce: an empty
    or unvalidated winner (agent.validate_reduce_winner's fail-closed
    return) omits the `reduce` key ENTIRELY rather than serializing a
    "reduce": {"winner": ""} placeholder — task_controller.go's
    handleTidepoolJudgeCompletion treats a nil Reduce and an empty winner
    identically (D-08/D-09), so which shape is written doesn't change
    controller behavior, but omitting keeps this writer's optional-field
    discipline consistent with every other parameter above.

    planning_artifact mirrors EnvelopeOut.PlanningArtifact (63-14 relap
    gap-closure, pkg/dispatch/envelope.go) — joined as `planningArtifact`
    only when non-empty, mirroring Go's `omitempty` tag. Populated only by
    an ordinary (non-rung) planner dispatch (__main__._handle_planner_result
    passes `emission.planning_markdown`); every other dispatch shape passes
    the default "" and never serializes the key.

    usage mirrors EnvelopeOut.Usage (D-1, plan 64-05, pkg/dispatch.Usage) —
    joined as `usage` only when not None, the same optional-dict discipline
    run_evidence/verdict/git/artifacts already follow. The six always-present
    keys are `inputTokens`/`outputTokens`/`estimatedCostCents`/`iterations`/
    `cacheReadTokens`/`cacheCreationTokens`; `cacheSavingsCents` and
    `pricingFallbackModel` are `omitempty` on the Go side and absent from the
    shared golden's usage block, so the CALLER omits them too when zero/empty
    rather than this writer stripping them. The CALLER assembles the dict
    (verifier.pricing.build_usage, plan 64-04) — this function passes it
    through VERBATIM, no computation here, exactly like every other
    structured-field parameter above. Shape pinned by the shared golden:
    pkg/dispatch/testdata/envelope_out_golden.json's `usage` block, read by
    both `go test` (pkg/dispatch/terminal_reason_test.go) and this module's
    own test_envelope_out_golden_fixture_parity — never a second,
    independently-typed fixture.
    """
    out: dict[str, Any] = {
        "apiVersion": API_VERSION,
        "kind": KIND_OUT,
        "exitCode": exit_code,
        "result": result,
        "terminalReason": terminal_reason,
    }
    if exit_code != 0:
        out["reason"] = reason
    if task_uid:
        out["taskUID"] = task_uid
    if completed_at:
        out["completedAt"] = completed_at
    if loop_run_id:
        out["loopRunID"] = loop_run_id
    if attempt_id:
        out["attemptID"] = attempt_id
    if run_evidence is not None:
        out["runEvidence"] = run_evidence
    if verdict is not None:
        out["verdict"] = verdict
    if child_crds is not None:
        out["childCRDs"] = child_crds
        out["childCount"] = len(child_crds)
    if git is not None:
        out["git"] = git
    if stage_task_check is not None:
        out["stageTaskCheck"] = stage_task_check
    if stage_outcome_check is not None:
        out["stageOutcomeCheck"] = stage_outcome_check
    if artifacts is not None:
        out["artifacts"] = artifacts
    if reduce_winner:
        out["reduce"] = {"winner": reduce_winner}
    if stage_proposal is not None:
        out["stageProposal"] = stage_proposal
    if planning_artifact:
        out["planningArtifact"] = planning_artifact
    if usage is not None:
        out["usage"] = usage

    target = Path(path)
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_bytes(json.dumps(out, ensure_ascii=stage_proposal is None).encode("utf-8"))
    os.chmod(target, 0o644)


# T-57-06-04: filename sanitization for write_children_dir. Mirrors the
# confinement discipline verifier/tools.py's _resolve_in_worktree
# establishes for the write tools — allowlist the character set, then
# re-confirm containment with os.path.realpath so a symlink cannot smuggle
# an escape past the character check.
_SAFE_CHILD_NAME_CHARS = frozenset(
    "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-"
)


class ChildWriteError(Exception):
    """Raised by [write_children_dir] when a child's name is unsafe
    (escapes dir_path or contains a disallowed character) or collides with
    a name already written in this call."""


def write_children_dir(
    dir_path: str | os.PathLike[str], *, children: list[dict[str, Any]]
) -> list[str]:
    """Write one `<dir_path>/<sanitized-name>.json` file per child, each
    containing that child's dict VERBATIM (Phase 57 D-14) — the same dicts
    `serialize_children` produced for `out.json`'s `childCRDs`, never a
    re-derivation. Mirrors [write_findings]'s writer idiom (mkdir-parents,
    write_bytes, chmod 0o644).

    These files are a SERIALIZATION of already-validated structured
    output and are NEVER a parse source — that distinction is what
    separates D-14 from the prompt-and-parse mechanism MIG-02 replaces.

    Returns the list of paths written (as strings, workspace-relative to
    dir_path's own path shape), in the same order `children` was given, so
    the caller can stamp them.

    Raises ChildWriteError when a child's `name` contains any character
    outside `_SAFE_CHILD_NAME_CHARS`, when the resulting path does not
    resolve (via os.path.realpath) inside dir_path, or when two children
    resolve to the same filename — a planner contract violation, never
    silently coalesced by overwriting.
    """
    target_dir = Path(dir_path)
    target_dir.mkdir(parents=True, exist_ok=True)
    root = os.path.realpath(target_dir)

    written: list[str] = []
    seen_names: set[str] = set()
    for child in children:
        name = child.get("name", "")
        if not name or any(ch not in _SAFE_CHILD_NAME_CHARS for ch in name):
            raise ChildWriteError(f"child name {name!r} contains a disallowed character")

        filename = f"{name}.json"
        if filename in seen_names:
            raise ChildWriteError(f"duplicate child filename {filename!r}; refusing to overwrite")

        candidate = os.path.realpath(os.path.join(root, filename))
        if candidate != root and not candidate.startswith(root + os.sep):
            raise ChildWriteError(f"child name {name!r} escapes {dir_path!s}")

        target = Path(candidate)
        target.write_bytes(json.dumps(child).encode("utf-8"))
        os.chmod(target, 0o644)
        seen_names.add(filename)
        written.append(str(target))

    return written


def expanded_child_count(children: list[dict[str, Any]]) -> int:
    """Sum the tidepool-expanded materialization count over `children` —
    the Python mirror of pkg/dispatch/envelope.go's `expandedChildCount`
    (which sums `childExpansionCount` over each ChildCRDSpec).

    A child whose `kind` is not `"Task"` counts 1. A `Task` child whose
    `spec.tidepool.n` is present and an int `>= 2` counts `n + 1` (n
    siblings + 1 reduce, Phase 56 SC2). Anything else — no `tidepool`
    block, `n < 2`, a non-integer `n`, or a malformed `spec` — falls back
    to 1, exactly matching childExpansionCount's malformed/N<2 fallback.

    Never raises: this is a best-effort expected-count projection for
    succession gating, never a validation gate (validation lives at
    materialization, in internal/reporter.MaterializeChildCRDs)."""
    count = 0
    for child in children:
        if not isinstance(child, dict) or child.get("kind") != "Task":
            count += 1
            continue
        spec = child.get("spec")
        if not isinstance(spec, dict):
            count += 1
            continue
        tidepool = spec.get("tidepool")
        if not isinstance(tidepool, dict):
            count += 1
            continue
        n = tidepool.get("n")
        if not isinstance(n, int) or isinstance(n, bool) or n < 2:
            count += 1
            continue
        count += n + 1
    return count


def write_findings(path: str | os.PathLike[str], *, verdict: dict[str, Any]) -> None:
    """Write the FULL findings.json artifact beside out.json (Phase 53-11,
    closing the 53-03-surfaced gap: `tide-push`'s fail-closed task-kind
    staging guard, cmd/tide-push/main.go:1242-1252, hard-fails the entire
    cumulative push when a task envelope dir that recorded LastEvaluation
    lacks this file).

    The document written is the verdict dict VERBATIM — the full
    gate_decision (verdict/summary/findings[]), already shaped by
    `GateDecision.model_dump(by_alias=True)` at the call site; this function
    adds and drops nothing. Per the Phase-49 size×locality rule this is the
    FULL findings artifact — PVC + run-branch destined (tide-push stages it
    to `.tide/planning/task/<name>/findings.json`), NEVER etcd; the bounded
    projection lives in the TerminationStub
    (gateDecision/findingsCount/highSeverityCount), so no truncation loop
    applies here. Mirrors write_envelope_out's writer idiom exactly
    (mkdir-parents, write_bytes, chmod 0o644).
    """
    target = Path(path)
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_bytes(json.dumps(verdict).encode("utf-8"))
    os.chmod(target, 0o644)


def write_gate_output(path: str | os.PathLike[str], *, entries: list[dict[str, Any]]) -> None:
    """Write the FULL gate-command output artifact beside out.json/
    findings.json (Phase 63 plan 63-14) — a JSON document listing one entry
    per command, each carrying its command string, exit code, and captured
    output.

    Mirrors [write_findings]'s writer idiom exactly (mkdir-parents,
    write_bytes, chmod 0o644) and the SAME size×locality reasoning: PVC +
    run-branch destined, NEVER etcd. This artifact exists because 63-09's
    root-cause investigation stalled precisely because a failing gate
    command's own captured stdout/stderr was not persisted anywhere
    retrievable beyond the one-line findings.json evidence string — the
    bounded projection stays in the Finding's evidence tail and the
    TerminationStub; this is the unbounded (redacted-but-not-tail-truncated
    beyond redact_truncate's own per-message ceiling) full record. The
    caller (`__main__._run_commands_out_of_band`) owns redacting each
    entry's output BEFORE it ever reaches this function — this function
    performs no redaction of its own, mirroring write_findings taking its
    verdict dict verbatim.
    """
    target = Path(path)
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_bytes(json.dumps({"commands": entries}).encode("utf-8"))
    os.chmod(target, 0o644)


def write_termination_stub(
    path: str | os.PathLike[str],
    *,
    exit_code: int,
    reason: str = "",
    gate_decision: str = "",
    findings_count: int = 0,
    high_severity_count: int = 0,
    terminal_reason: str = "",
    changed_file_count: int = 0,
    child_count: int = 0,
    reduce_winner: str = "",
    usage: dict[str, Any] | None = None,
) -> None:
    """Write a TerminationStub (pkg/dispatch/envelope.go:394) to path.

    Enforces the strictly <4096-byte serialized-size invariant (matching Go's
    TestNewTerminationStub_StaysSmall, which fails on `len(data) >= 4096`, not
    `> 4096`): reason is progressively truncated — and dropped entirely once
    even the truncation marker no longer fits — until the document is strictly
    under the cap. This stub is written to the Job's termination message, which
    is hard-capped by Kubernetes at 4 KB.

    gate_decision/findings_count/high_severity_count (EVAL-05/D-05a) mirror
    TerminationStub's bounded verdict summary — an enum string + two ints,
    joined into the dict unconditionally since they are bounded by
    construction. terminal_reason/changed_file_count (Phase 50 D-02/D-03)
    mirror TerminationStub.TerminalReason/ChangedFileCount the same way —
    joined unconditionally, never subject to the truncation loop below. Only
    `reason` is unbounded free text and needs the truncation loop; the loop
    terminates by emptying `reason` (never spinning) even if a caller
    mis-sizes a bounded field past the cap.

    child_count (Phase 57 D-14/MIG-02) mirrors TerminationStub.ChildCount —
    joined into the dict UNCONDITIONALLY under the Go key `childCount`,
    matching Go's non-`omitempty` `json:"childCount"` tag (never gated,
    never dragged into the reason-truncation loop; an int is bounded by
    construction). The CALLER is responsible for passing the
    tidepool-EXPANDED count (see [expanded_child_count]), never
    `len(childCRDs)` — `plan_controller.go` reads this field as `expected`
    when the full envelope read fails (`envReadOK=false`), so a caller that
    passes the unexpanded count here would under-report a tidepool child's
    materialized fan-out and let a level Succeed before its children exist.
    This is the same producer-never-populates-a-fallback-field shape as the
    P51 verdict-relay defect — root-fixed here, not deferred to a live run
    surfacing it.

    reduce_winner (Phase 63 plan 08) mirrors TerminationStub.ReduceWinner
    (pkg/dispatch/envelope.go:781, `json:"reduceWinner,omitempty"`) — joined
    under the Go key `reduceWinner` ONLY when non-empty, the same
    omit-when-empty rule [write_envelope_out]'s `reduce_winner` follows
    (unlike `childCount` above, which is unconditional). A winner is one
    short sibling name, so this never threatens the 4 KB stub budget in
    practice — noted rather than adding truncation machinery for it.

    usage (D-1, plan 64-05) mirrors TerminationStub.Usage
    (pkg/dispatch/envelope.go:758, `json:"usage"` — note: NO `omitempty` tag
    on the Go struct field). Joined under the Go key `usage` ONLY when not
    None — unlike the Go field's own unconditional tag, this writer omits
    the key entirely when the caller passes nothing, because a MISSING
    `usage` key unmarshals to the same Go zero-value `Usage{}` a present-
    but-empty-object key would, so the two are wire-equivalent; omitting
    keeps this writer's optional-field discipline consistent with every
    other structured parameter and leaves every pre-D-1 caller's stub
    byte-identical to today. Joined BEFORE the reason-truncation loop below
    begins, so the loop's size accounting includes it. `usage` is bounded by
    construction — six integers plus at most one short model-ID string (see
    [write_envelope_out]'s docstring for the exact key shape) — so it never
    enters the truncation loop as a shrink target; only `reason` shrinks.
    """
    stub: dict[str, Any] = {
        "exitCode": exit_code,
        "reason": reason,
        "gateDecision": gate_decision,
        "findingsCount": findings_count,
        "highSeverityCount": high_severity_count,
        "terminalReason": terminal_reason,
        "changedFileCount": changed_file_count,
        "childCount": child_count,
    }
    if reduce_winner:
        stub["reduceWinner"] = reduce_winner
    if usage is not None:
        stub["usage"] = usage
    data = json.dumps(stub).encode("utf-8")

    # Shrink until strictly under the cap (>=, matching Go's `< 4096`), never
    # just to the cap. Each pass sheds at least one byte past the cap so the
    # doc makes strict progress; when the "...(truncated)" marker can no longer
    # fit, reason is dropped to "" — which both trips the `and reason` guard
    # (terminating the loop) and, since gateDecision is a bounded enum + two
    # ints by construction, leaves a doc that always fits.
    while len(data) >= TERMINATION_STUB_MAX_BYTES and reason:
        overflow = len(data) - TERMINATION_STUB_MAX_BYTES + 1
        keep = len(reason) - overflow - len("...(truncated)")
        if keep > 0:
            reason = reason[:keep] + "...(truncated)"
        else:
            reason = ""
        stub["reason"] = reason
        data = json.dumps(stub).encode("utf-8")

    target = Path(path)
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_bytes(data)
