"""Shared pytest fixtures for the tide-langgraph-verifier test suite.

Every test that needs a git worktree or a wire-shape envelope should consume
`fixture_worktree` / `envelope_in_dict` rather than building its own.
"""

from __future__ import annotations

import shutil
import subprocess
from pathlib import Path
from typing import Any, Callable

import pytest


@pytest.fixture(autouse=True)
def command_sandbox_unit_seam(monkeypatch, request):
    """Portable unit tests exercise tool semantics; Linux isolation has its own
    real-container probe. This test-only seam is never shipped in the image.
    Sandbox-specific tests opt out and exercise the production wrapper.
    """
    if request.node.path.name == "test_sandbox.py":
        return
    from verifier import sandbox
    monkeypatch.setattr(sandbox, "wrap", lambda argv, cwd, **kwargs: argv)
    monkeypatch.setattr(sandbox, "check", lambda: None)


def plan_calls(document: dict[str, Any]) -> list[tuple[str, dict[str, Any]]]:
    """The tool calls that send one Stage proposal: each child, then the final call."""
    prompts = document.get("taskPrompts")
    calls = [("submit_stage", child) if prompts is None else
             ("submit_task", {**child, "prompt": prompts[child["spec"]["promptPath"]]})
             for child in document["manifest"]["children"]]
    final = {key: document[key] for key in ("planningMarkdown", "acceptance", "noWork") if key in document}
    return [*calls, ("StagePlannerEmission", final)]


@pytest.fixture(autouse=True)
def fresh_gate_budget(monkeypatch):
    """main() leaves its gate deadline and recorded results in the process. No test
    waits for a provider that is busy."""
    from verifier import agent, run_budget, tools
    monkeypatch.setattr(run_budget, "pause", lambda seconds: None)
    tools.begin_gate_commands(0)
    agent.begin_model_rounds(None)


# Wire-contract constants (48-RESEARCH.md <interfaces>; pkg/dispatch/envelope.go).
# The verbatim discriminator values a TaskEnvelopeIn document must carry.
API_VERSION = "dispatch.tideproject.k8s/v1alpha1"
KIND_TASK_ENVELOPE_IN = "TaskEnvelopeIn"


def observe_everything(checklist: Any) -> None:
    """Record one observation for each sentence, quoted from a committed file."""
    from verifier.stage_task_check import _git
    path = _git(checklist.worktree, "ls-tree", "-r", "--name-only", checklist.checkpoint, limit=1 << 20).decode().splitlines()[0]
    quote = _git(checklist.worktree, "show", f"{checklist.checkpoint}:{path}", limit=1 << 20).decode().strip().splitlines()[0]
    if not checklist.listed:
        checklist.list([] if checklist.requirements else [checklist.instructions])
    from verifier.observations import Observation
    for item in checklist.requirements.values():
        for start in range(0, len(item.sentences), 8):
            numbers = list(range(start + 1, min(start + 8, len(item.sentences)) + 1))
            checklist.record(item.id, [Observation(sentences=numbers, situation="the finished work", result="as demanded", kind="untested", path=path, quote=quote)])


def agreeing(infer: Callable[..., str]) -> Callable[..., str]:
    """A checker that observes everything and whose every record agrees with the requirement."""
    def run(model: Any, prompt: str, **kwargs: Any) -> str:
        if kwargs.get("role") == "compare":
            kwargs["usage_sink"].update(input_tokens=0, output_tokens=0, iterations=1, usage_complete=True)
            if "Name such a thing only if" in prompt:
                return '{"things": []}'
            return '{"outcome": "agrees", "sentence": 1, "demanded": "this"}'
        result = infer(model, prompt, **kwargs)
        if kwargs.get("checklist") is not None:
            observe_everything(kwargs["checklist"])
        return result

    return run


def _repo_root() -> Path:
    """Walk up from this file until go.mod is found (repo root marker).

    make test-langgraph-verifier cd's into cmd/tide-langgraph-verifier
    before invoking pytest, so a fixed Path(__file__).parents[N] is fragile
    against directory-depth changes — walk to the go.mod marker instead.

    Lives in the test package, never the runtime modules: the shipped image
    has no go.mod above /app/verifier/, so repo-root walking at import time
    crashed the entrypoint (the Phase 51 live-proof blocker).
    """
    here = Path(__file__).resolve()
    for parent in here.parents:
        if (parent / "go.mod").exists():
            return parent
    raise RuntimeError(f"could not locate repo root (no go.mod found above {here})")


# The single source-of-truth fixtures pkg/dispatch's Go test suite also reads
# — the cross-language round-trip proofs (D-02/D-03), never Python-local
# copies.
GOLDEN_FIXTURE = _repo_root() / "pkg" / "dispatch" / "testdata" / "gate_decision_golden.json"
ENVELOPE_OUT_GOLDEN_FIXTURE = _repo_root() / "pkg" / "dispatch" / "testdata" / "envelope_out_golden.json"

# Phase 57 D-G1/T-57-16-03: the shared Go-emitted EnvelopeIn golden carrying
# a "rung" — a Go test AND a Python test both read this ONE file, so a
# rename of the "rung" wire key on either side turns the other side red at
# unit speed instead of silently drifting.
ENVELOPE_IN_GOLDEN_FIXTURE = _repo_root() / "pkg" / "dispatch" / "testdata" / "envelope_in_golden.json"

# The credproxy billing marker and the EnvelopeOut.Reason prefix the controller
# halts a Project on — pkg/dispatch/billing_test.go's TestBillingHaltGolden.
EXECUTION_REPORT_GOLDEN_FIXTURE = _repo_root() / "pkg" / "dispatch" / "testdata" / "execution_report_golden.json"
BILLING_HALT_GOLDEN_FIXTURE = _repo_root() / "pkg" / "dispatch" / "testdata" / "billing_halt_golden.json"

# D-10: the redact-then-truncate golden fixture. Its Go reader went with
# internal/reporter; only test_tracing.py reads it now.
MESSAGE_REDACTION_GOLDEN_FIXTURE = (
    _repo_root() / "pkg" / "dispatch" / "testdata" / "message_redaction_golden.json"
)

# Phase 64 D-1: the shared Go-emitted price-table golden — the Go side is
# internal/pricing/pricing_test.go's TestPricingTableGolden_MatchesCompiledTables,
# regenerated via `go test ./internal/pricing/... -run TestPricingTableGolden
# -update`. A price-row edit on either side of the language boundary turns
# the other side red.
PRICING_TABLE_GOLDEN_FIXTURE = (
    _repo_root() / "internal" / "pricing" / "testdata" / "pricing_table_golden.json"
)


def _run_git(args: list[str], cwd: Path) -> None:
    subprocess.run(
        ["git", "-C", str(cwd)] + args,
        capture_output=True,
        text=True,
        check=True,
        timeout=30,
    )


# The branch names fixture_worktree models production's two-ref topology
# with: ensure_worktree checks the task branch (tide/wt-<uid>) out FROM the
# envelope's base branch, so the two are DISTINCT refs — a commit made on
# the task branch never moves the base branch. CR-01 (60-REVIEW.md)'s
# committed-delta scope check depends on exactly this separation; a
# single-branch fixture would make base..HEAD vacuously empty.
FIXTURE_BASE_BRANCH = "tide/run-base"
FIXTURE_TASK_BRANCH = "tide/wt-fixture"


@pytest.fixture(scope="session")
def _fixture_worktree_template(tmp_path_factory: pytest.TempPathFactory) -> Path:
    """Build fixture_worktree's repository once per session; each test gets a copy."""
    worktree_dir = tmp_path_factory.mktemp("worktree-template") / "worktree"
    worktree_dir.mkdir()

    _run_git(["init"], worktree_dir)
    _run_git(["config", "user.name", "tide-langgraph-verifier-test"], worktree_dir)
    _run_git(["config", "user.email", "verifier-test@example.invalid"], worktree_dir)

    tracked_file = worktree_dir / "README.md"
    tracked_file.write_text("fixture worktree for tide-langgraph-verifier tests\n")

    _run_git(["add", "README.md"], worktree_dir)
    _run_git(["commit", "-m", "initial commit"], worktree_dir)

    _run_git(["branch", FIXTURE_BASE_BRANCH], worktree_dir)
    _run_git(["checkout", "-q", "-b", FIXTURE_TASK_BRANCH], worktree_dir)

    return worktree_dir


@pytest.fixture
def fixture_worktree(tmp_path: Path, _fixture_worktree_template: Path) -> Path:
    """A real git repository representing an ALREADY-MATERIALIZED Task
    worktree (RESEARCH.md Pitfall D): git init, local (not global)
    user.name/user.email, one committed tracked file, and production's
    two-ref topology — the base branch (FIXTURE_BASE_BRANCH, what an
    envelope's `branch` field names) marking the checkout base, with the
    task branch (FIXTURE_TASK_BRANCH, ensure_worktree's tide/wt-<uid>
    shape) checked out from it.

    The repository is built once per session and copied into each test's
    tmp_path, so a test may commit to or dirty its copy without affecting
    another test.

    Downstream tests must treat this directory the way the verifier's
    git_read tool treats `/workspace/worktrees/{task-uid}/` in production —
    read-only, already checked out by the executor. Tests must never call
    `git worktree add` against it; that mutates `.git` admin state and would
    fail under the real ReadOnly mount this fixture stands in for.
    """
    worktree_dir = tmp_path / "worktree"
    shutil.copytree(_fixture_worktree_template, worktree_dir, symlinks=True)
    return worktree_dir


@pytest.fixture
def envelope_in_dict() -> Callable[..., dict[str, Any]]:
    """Factory returning a valid TaskEnvelopeIn dict using the verbatim field
    names and discriminator values pkg/dispatch/envelope.go defines (D-03 —
    the Python image re-implements this JSON shape independently since it
    cannot import the Go package).

    Call with no arguments for a minimal-but-valid executor-level envelope,
    or pass keyword overrides to customize individual top-level fields.
    """

    def _build(**overrides: Any) -> dict[str, Any]:
        envelope: dict[str, Any] = {
            "apiVersion": API_VERSION,
            "kind": KIND_TASK_ENVELOPE_IN,
            "taskUID": "00000000-0000-0000-0000-000000000001",
            # D-11 (plan 57-08): __main__.main() resolves Role once,
            # fail-closed against agent.ROLE_REGISTRY, before any model is
            # built; the default envelope here must be a registry-valid role
            # or every test that doesn't explicitly override role fails
            # closed at that gate before reaching the behavior under test.
            "role": "verifier",
            "level": "task",
            "prompt": "Run the declared read-only gate command and report the result.",
            "filesTouched": [],
            "declaredOutputPaths": [],
            "caps": {
                "wallClockSeconds": 60,
                "iterations": 10,
                "inputTokens": 100_000,
                "outputTokens": 20_000,
            },
            "proxyEndpoint": "https://127.0.0.1:8443",
            "signedToken": "test-signed-token",
            "provider": {
                "vendor": "anthropic",
                "model": "claude-sonnet-4-6",
            },
        }
        envelope.update(overrides)
        return envelope

    return _build


@pytest.fixture
def gate_decision_dict() -> Callable[..., dict[str, Any]]:
    """Factory returning a valid GateDecision dict using the verbatim field
    names pkg/dispatch/verdict.go defines (D-02 — the Python image
    re-implements this JSON shape independently since it cannot import the
    Go package).

    Call with no arguments for a minimal-but-valid REPAIRABLE verdict with
    one full finding, or pass keyword overrides to customize individual
    top-level fields.
    """

    def _build(**overrides: Any) -> dict[str, Any]:
        decision: dict[str, Any] = {
            "verdict": "REPAIRABLE",
            "summary": "One deviation found: a missing null check.",
            "findings": [
                {
                    "dimension": "correctness",
                    "severity": "blocker",
                    "confidence": "high",
                    "evidence": (
                        "pkg/example/handler.go:42 dereferences req.User "
                        "without a prior nil check"
                    ),
                    "suggestedFix": (
                        "Add `if req.User == nil { return ErrMissingUser }` "
                        "before the dereference at line 42"
                    ),
                }
            ],
        }
        decision.update(overrides)
        return decision

    return _build
