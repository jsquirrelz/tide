"""End-to-end offline coverage for the planner dispatch branch, driving
`main()` fully offline via the existing injection seams — no network, no
real model. Planners dispatch only at level "stage"; any other level fails
closed before a worktree or model exists."""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from verifier import __main__ as entrypoint
from verifier import agent


def _stage_proposal() -> dict:
    return {
        "version": 1,
        "planningMarkdown": "# Deliver the outcome",
        "acceptance": [{"id": "done", "description": "The output passes its check"}],
        "manifest": {
            "manifestVersion": 1,
            "childMode": "tasks",
            "children": [
                {
                    "childKey": "work",
                    "spec": {
                        "promptPath": "prompts/work.md",
                        "filesTouched": ["out.txt"],
                        "declaredOutputPaths": ["out.txt"],
                    },
                }
            ],
        },
        "taskPrompts": {"prompts/work.md": "Produce out.txt and verify its contents"},
    }


def _fake_run_agent(text: str, *, usage: dict | None = None, captured: dict | None = None):
    """Build a run_agent_fn double accepting both call conventions main()
    uses: `(model, prompt)` for non-planner roles and `(model, prompt,
    role=..., level=...)` for the planner branch. Fills the D-1
    `usage_sink` with `usage` when given and records the call's keyword
    arguments into `captured`."""

    def _fn(model, prompt, role: str = "verifier", level: str = "", *, usage_sink: dict | None = None, response_format=None):  # noqa: ARG001
        if captured is not None:
            captured.update(role=role, level=level, prompt=prompt)
        if usage is not None and usage_sink is not None:
            usage_sink.update(usage)
        return text

    return _fn


def _planner_envelope(envelope_in_dict, **overrides):
    defaults = dict(
        role="planner",
        level="stage",
        provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
    )
    defaults.update(overrides)
    return envelope_in_dict(**defaults)


def _run(tmp_path: Path, envelope: dict, run_agent_fn, **kwargs) -> tuple[int, Path, Path]:
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(envelope))
    stub_path = tmp_path / "termination-log"
    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=kwargs.pop("build_model", lambda env: object()),
        run_agent_fn=run_agent_fn,
    )
    return exit_code, tmp_path / "out.json", stub_path


# ---------------------------------------------------------------------------
# Fail closed: a planner at any level other than "stage" has no emission
# contract. It resolves to a structured failure before a worktree, model or
# agent exists — never a silent success.
# ---------------------------------------------------------------------------


@pytest.mark.parametrize("level", ["plan", "phase", "milestone", "project", "task", "system", ""])
def test_non_stage_planner_level_fails_closed_before_model(
    tmp_path: Path, monkeypatch, envelope_in_dict, level: str
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(tmp_path / "no-such-worktree"))

    def forbidden_model(env):
        raise AssertionError("a non-stage planner reached model construction")

    def forbidden_agent(*args, **kwargs):
        raise AssertionError("a non-stage planner reached the agent loop")

    exit_code, out_path, stub_path = _run(
        tmp_path, _planner_envelope(envelope_in_dict, level=level), forbidden_agent, build_model=forbidden_model
    )

    assert exit_code == 1
    out = json.loads(out_path.read_text())
    assert out["exitCode"] == 1
    assert "unsupported-planner-level" in out["reason"]
    assert "stageProposal" not in out and "childCRDs" not in out
    stub = json.loads(stub_path.read_text())
    assert stub["exitCode"] == 1
    assert "unsupported-planner-level" in stub["reason"]
    assert not (tmp_path / "no-such-worktree").exists()


# ---------------------------------------------------------------------------
# D-1 (plan 64-06): the planner branch's success terminal writes carry a
# real, priced usage block on BOTH out.json and the termination stub.
# ---------------------------------------------------------------------------


def test_planner_dispatch_writes_priced_usage_on_out_and_stub(tmp_path: Path, envelope_in_dict) -> None:
    usage = {
        "input_tokens": 1_000_000,
        "output_tokens": 200_000,
        "cache_read_tokens": 0,
        "cache_creation_tokens": 0,
        "iterations": 3,
    }
    exit_code, out_path, stub_path = _run(
        tmp_path, _planner_envelope(envelope_in_dict), _fake_run_agent(json.dumps(_stage_proposal()), usage=usage)
    )

    assert exit_code == 0
    # Hand-computed from claude-sonnet-4-6's compiled rates (300/1500 cents
    # per MTok input/output): (1_000_000*300 + 200_000*1500) / 1_000_000 =
    # (300_000_000 + 300_000_000) / 1_000_000 = 600, exact — no ceiling
    # rounding to second-guess.
    expected_usage = {
        "inputTokens": 1_000_000,
        "outputTokens": 200_000,
        "estimatedCostCents": 600,
        "iterations": 3,
        "cacheReadTokens": 0,
        "cacheCreationTokens": 0,
    }
    assert json.loads(out_path.read_text())["usage"] == expected_usage
    assert json.loads(stub_path.read_text())["usage"] == expected_usage


def test_main_threads_envelope_role_and_level_to_run_agent_fn(tmp_path: Path, envelope_in_dict) -> None:
    captured: dict = {}
    exit_code, _, _ = _run(
        tmp_path, _planner_envelope(envelope_in_dict), _fake_run_agent(json.dumps(_stage_proposal()), captured=captured)
    )

    assert exit_code == 0
    assert captured["role"] == "planner"
    assert captured["level"] == "stage"


# ---------------------------------------------------------------------------
# promptPath resolution.
# ---------------------------------------------------------------------------


def test_prompt_path_resolution_reads_referenced_file(
    tmp_path: Path, monkeypatch, envelope_in_dict
) -> None:
    workspace_root = tmp_path / "workspace"
    workspace_root.mkdir()
    prompt_file = workspace_root / "envelopes" / "parent-uid" / "children" / "task-01.json"
    prompt_file.parent.mkdir(parents=True)
    prompt_text = "the referenced prompt text for this dispatch"
    prompt_file.write_text(prompt_text)

    monkeypatch.setenv("TIDE_WORKSPACE_ROOT", str(workspace_root))

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="task",
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                prompt="",
                promptPath="envelopes/parent-uid/children/task-01.json",
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    captured: dict = {}

    def _capture_run_agent(model, prompt, *, usage_sink: dict | None = None):  # noqa: ARG001
        captured["prompt"] = prompt
        return "the gate command passed"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_capture_run_agent,
    )

    assert exit_code == 0
    assert captured["prompt"] == prompt_text


def test_prompt_path_promptartifact_shape_resolves_to_inner_prompt(
    tmp_path: Path, monkeypatch, envelope_in_dict
) -> None:
    """Phase 63 plan 63-14: a promptPath file written in the promptArtifact
    shape ({"spec":{"prompt":...}}) resolves to its inner .spec.prompt text,
    not the literal JSON wrapper."""
    workspace_root = tmp_path / "workspace"
    workspace_root.mkdir()
    prompt_file = workspace_root / "envelopes" / "planner-uid" / "prompts" / "task-01.json"
    prompt_file.parent.mkdir(parents=True)
    inner_prompt = "the real executor instruction, not the JSON wrapper"
    prompt_file.write_text(json.dumps({"spec": {"prompt": inner_prompt}}))

    monkeypatch.setenv("TIDE_WORKSPACE_ROOT", str(workspace_root))

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="task",
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                prompt="",
                promptPath="envelopes/planner-uid/prompts/task-01.json",
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    captured: dict = {}

    def _capture_run_agent(model, prompt, *, usage_sink: dict | None = None):  # noqa: ARG001
        captured["prompt"] = prompt
        return "the gate command passed"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_capture_run_agent,
    )

    assert exit_code == 0
    assert captured["prompt"] == inner_prompt


def test_prompt_path_promptartifact_with_empty_inner_prompt_fails_closed(
    tmp_path: Path, monkeypatch, envelope_in_dict
) -> None:
    """A promptArtifact whose .spec.prompt is empty fails closed — mirrors
    the CLI's readPromptArtifact's own empty-.spec.prompt guard — never a
    silent empty-prompt dispatch."""
    workspace_root = tmp_path / "workspace"
    workspace_root.mkdir()
    prompt_file = workspace_root / "envelopes" / "planner-uid" / "prompts" / "task-02.json"
    prompt_file.parent.mkdir(parents=True)
    prompt_file.write_text(json.dumps({"spec": {"prompt": ""}}))

    monkeypatch.setenv("TIDE_WORKSPACE_ROOT", str(workspace_root))

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="task",
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                prompt="",
                promptPath="envelopes/planner-uid/prompts/task-02.json",
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(in_path=str(in_path), termination_message_path=str(stub_path))

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert "prompt-unresolved" in stub["reason"]


def test_prompt_path_non_json_file_still_resolves_to_raw_text_unchanged(
    tmp_path: Path, monkeypatch, envelope_in_dict
) -> None:
    """A non-JSON promptPath file (a hand-seeded fixture or any legacy raw
    prompt file) still resolves to its raw text unchanged — the pre-63-14
    behavior test_prompt_path_resolution_reads_referenced_file already pins,
    restated here explicitly against the promptArtifact-detection branch."""
    workspace_root = tmp_path / "workspace"
    workspace_root.mkdir()
    prompt_file = workspace_root / "envelopes" / "parent-uid" / "children" / "task-03.json"
    prompt_file.parent.mkdir(parents=True)
    raw_text = "not JSON at all — a hand-seeded legacy fixture prompt"
    prompt_file.write_text(raw_text)

    monkeypatch.setenv("TIDE_WORKSPACE_ROOT", str(workspace_root))

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="task",
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                prompt="",
                promptPath="envelopes/parent-uid/children/task-03.json",
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    captured: dict = {}

    def _capture_run_agent(model, prompt, *, usage_sink: dict | None = None):  # noqa: ARG001
        captured["prompt"] = prompt
        return "the gate command passed"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_capture_run_agent,
    )

    assert exit_code == 0
    assert captured["prompt"] == raw_text


def test_prompt_path_escape_fails_closed(tmp_path: Path, monkeypatch, envelope_in_dict) -> None:
    workspace_root = tmp_path / "workspace"
    workspace_root.mkdir()
    monkeypatch.setenv("TIDE_WORKSPACE_ROOT", str(workspace_root))

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="task",
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                prompt="",
                promptPath="../outside-the-workspace.txt",
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(in_path=str(in_path), termination_message_path=str(stub_path))

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert "prompt-unresolved" in stub["reason"]


def test_prompt_path_missing_file_fails_closed(tmp_path: Path, monkeypatch, envelope_in_dict) -> None:
    workspace_root = tmp_path / "workspace"
    workspace_root.mkdir()
    monkeypatch.setenv("TIDE_WORKSPACE_ROOT", str(workspace_root))

    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="task",
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                prompt="",
                promptPath="envelopes/does-not-exist.json",
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(in_path=str(in_path), termination_message_path=str(stub_path))

    assert exit_code != 0
    stub = json.loads(stub_path.read_text())
    assert "prompt-unresolved" in stub["reason"]


# ---------------------------------------------------------------------------
# Emission miss: a prose result and a recursion-exhausted loop both fail
# closed with terminalReason="invalid_output" and no stageProposal.
# ---------------------------------------------------------------------------


def test_emission_miss_prose_result_fails_closed(tmp_path: Path, envelope_in_dict) -> None:
    exit_code, out_path, stub_path = _run(
        tmp_path,
        _planner_envelope(envelope_in_dict),
        _fake_run_agent("I looked at the repo and decided not to propose anything."),
    )

    assert exit_code == 1
    out = json.loads(out_path.read_text())
    assert out["exitCode"] == 1
    assert out["terminalReason"] == "invalid_output"
    assert "stageProposal" not in out
    assert entrypoint.EMISSION_MISS_REASON in out["reason"]

    stub = json.loads(stub_path.read_text())
    assert stub["terminalReason"] == "invalid_output"
    assert entrypoint.EMISSION_MISS_REASON in stub["reason"]


def test_emission_exhausted_recursion_limit_fails_closed_with_burned_usage(tmp_path: Path, envelope_in_dict) -> None:
    """Plan 57-20 HARDENING (c) and T-64-21: a planner run_agent_fn that
    raises agent.EmissionExhaustedError (the deterministic reclassification
    of a GraphRecursionError) must exit 1 with terminalReason=
    "invalid_output", NOT read as a generic "agent-error", and still carry
    the tokens it burned on BOTH documents."""

    def _raising_run_agent(model, prompt, role: str = "verifier", level: str = "", *, usage_sink: dict | None = None, response_format=None):  # noqa: ARG001
        if usage_sink is not None:
            usage_sink.update(
                {
                    "input_tokens": 500_000,
                    "output_tokens": 100_000,
                    "cache_read_tokens": 0,
                    "cache_creation_tokens": 0,
                    "iterations": 100,
                }
            )
        raise agent.EmissionExhaustedError("Recursion limit of 100 reached without hitting a stop condition.")

    exit_code, out_path, stub_path = _run(tmp_path, _planner_envelope(envelope_in_dict), _raising_run_agent)

    assert exit_code == 1
    out = json.loads(out_path.read_text())
    assert out["terminalReason"] == "invalid_output"
    assert entrypoint.EMISSION_MISS_REASON in out["reason"]
    assert "agent-error" not in out["reason"]
    assert out["usage"]["inputTokens"] == 500_000

    stub = json.loads(stub_path.read_text())
    assert stub["terminalReason"] == "invalid_output"
    assert stub["usage"]["inputTokens"] == 500_000


# ---------------------------------------------------------------------------
# Role gating: a verifier-role dispatch never takes the planner branch, even
# when the model's text happens to be a valid Stage proposal.
# ---------------------------------------------------------------------------


def test_role_gating_verifier_role_never_takes_planner_branch(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    envelope = envelope_in_dict(
        role="verifier",
        level="task",
        provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
        verify={"gateCommand": "true", "commands": ["true"]},
    )

    exit_code, out_path, _ = _run(tmp_path, envelope, _fake_run_agent(json.dumps(_stage_proposal())))

    assert exit_code == 0
    out = json.loads(out_path.read_text())
    assert "stageProposal" not in out
    assert "verdict" in out


# ---------------------------------------------------------------------------
# D-A4: a Stage planner is read-only-of-repo. It succeeds with NO worktree
# at all — no ensure_worktree, no commit; its proposal hands off via
# out.json alone.
# ---------------------------------------------------------------------------


def test_stage_planner_needs_no_worktree(tmp_path: Path, monkeypatch, envelope_in_dict) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(tmp_path / "no-such-worktree"))

    exit_code, out_path, _ = _run(
        tmp_path, _planner_envelope(envelope_in_dict), _fake_run_agent(json.dumps(_stage_proposal()))
    )

    assert exit_code == 0
    out = json.loads(out_path.read_text())
    assert out["stageProposal"] == _stage_proposal()
    assert not (tmp_path / "no-such-worktree").exists()
