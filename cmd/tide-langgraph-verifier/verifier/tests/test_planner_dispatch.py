"""End-to-end offline coverage for the planner dispatch branch (Phase 57
MIG-01/MIG-02/D-13), driving `main()` fully offline via the existing
injection seams — no network, no real model."""

from __future__ import annotations

import json
import subprocess
from pathlib import Path

from verifier import __main__ as entrypoint
from verifier import agent, commit


def _plan_child(name: str = "child-plan") -> dict:
    return {"kind": "Plan", "name": name, "spec": {"phaseRef": "phase-1"}}


def _task_child(name: str = "child-task", *, tidepool_n: int | None = None) -> dict:
    spec: dict = {
        "planRef": "plan-1",
        "promptPath": "envelopes/parent-uid/children/task-01.json",
        "declaredOutputPaths": ["out.txt"],
        "filesTouched": ["out.txt"],
    }
    if tidepool_n is not None:
        spec["tidepool"] = {"n": tidepool_n}
    return {"kind": "Task", "name": name, "spec": spec}


def _emission_json(children: list[dict], planning_markdown: str = "# planning notes\n") -> str:
    """planning_markdown defaults to a non-empty placeholder (63-14 relap
    gap-closure): __main__._handle_planner_result fail-closes an ordinary
    planner (env.rung=="") whose emission carries no planning_markdown, so
    every EXISTING ordinary-planner fixture needs one to keep exercising
    what it originally tested. Pass planning_markdown="" explicitly to
    reach that new fail-closed path."""
    return json.dumps({"children": children, "planning_markdown": planning_markdown})


def _fake_run_agent(text: str):
    """Build a run_agent_fn double accepting both call conventions main()
    uses: `(model, prompt)` for non-planner roles and `(model, prompt,
    role=..., level=..., rung=...)` for the planner branch (Phase 57.1
    plan 03 generalized the planner branch's call to also pass `level`;
    63-14 relap gap-closure added `rung`). Accepts (and ignores) the D-1
    `usage_sink` keyword every main() call site now passes (plan 64-06) —
    this double reports no usage."""

    def _fn(
        model,
        prompt,
        role: str = "verifier",
        level: str = "plan",
        rung: str = "",
        *,
        usage_sink: dict | None = None,
    ):  # noqa: ARG001
        return text

    return _fn


def _fake_run_agent_with_usage(
    text: str,
    *,
    input_tokens: int,
    output_tokens: int,
    cache_read_tokens: int = 0,
    cache_creation_tokens: int = 0,
    iterations: int = 1,
):
    """D-1 (plan 64-06): a run_agent_fn double that populates usage_sink
    with fixed integers — proving the planner branch's terminal writes
    carry a real, caller-supplied usage block through to both out.json and
    the termination stub."""

    def _fn(
        model,
        prompt,
        role: str = "verifier",
        level: str = "plan",
        rung: str = "",
        *,
        usage_sink: dict | None = None,
    ):  # noqa: ARG001
        if usage_sink is not None:
            usage_sink.update(
                {
                    "input_tokens": input_tokens,
                    "output_tokens": output_tokens,
                    "cache_read_tokens": cache_read_tokens,
                    "cache_creation_tokens": cache_creation_tokens,
                    "iterations": iterations,
                }
            )
        return text

    return _fn


def _planner_envelope(envelope_in_dict, **overrides):
    defaults = dict(
        role="planner",
        level="plan",
        provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
    )
    defaults.update(overrides)
    return envelope_in_dict(**defaults)


# ---------------------------------------------------------------------------
# Happy path: two plain children, one serialization, two destinations.
# ---------------------------------------------------------------------------


def test_happy_path_writes_children_and_stamps_expanded_stub(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    emission = _emission_json([_plan_child(), _task_child()])

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(emission),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 0
    assert out["terminalReason"] == "completed"
    assert out["childCount"] == 2
    assert len(out["childCRDs"]) == 2

    children_dir = tmp_path / "children"
    written_files = sorted(children_dir.iterdir())
    assert len(written_files) == 2
    written_by_name = {json.loads(f.read_text())["name"]: json.loads(f.read_text()) for f in written_files}
    for child in out["childCRDs"]:
        assert written_by_name[child["name"]] == child

    stub = json.loads(stub_path.read_text())
    assert stub["exitCode"] == 0
    assert stub["terminalReason"] == "completed"
    assert stub["childCount"] == 2


# ---------------------------------------------------------------------------
# D-1 (plan 64-06): the planner branch's success terminal writes carry a
# real, priced usage block on BOTH out.json and the termination stub.
# ---------------------------------------------------------------------------


def test_planner_dispatch_writes_priced_usage_on_out_and_stub(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    emission = _emission_json([_plan_child()])

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent_with_usage(
            emission, input_tokens=1_000_000, output_tokens=200_000, iterations=3
        ),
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

    out = json.loads((tmp_path / "out.json").read_text())
    assert out["usage"] == expected_usage

    stub = json.loads(stub_path.read_text())
    assert stub["usage"] == expected_usage


def test_main_threads_envelope_level_to_run_agent_fn(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """Phase 57.1 plan 03 (first live exercise of the phase rung): a
    phase-level planner dispatch (env.level=="phase") must receive
    level="phase" at the run_agent_fn call site — the ONLY signal that lets
    the LangGraph planner emit Plan children instead of the plan rung's
    Task children."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict, level="phase", rung="phase")))
    stub_path = tmp_path / "termination-log"

    captured: dict = {}

    def _capture_level_run_agent(
        model,
        prompt,
        role: str = "verifier",
        level: str = "plan",
        rung: str = "",
        *,
        usage_sink: dict | None = None,
    ):  # noqa: ARG001
        captured["level"] = level
        return _emission_json([_plan_child()])

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_capture_level_run_agent,
    )

    assert exit_code == 0
    assert captured["level"] == "phase"


# ---------------------------------------------------------------------------
# Tidepool expansion: unexpanded childCount on out.json diverges from the
# tidepool-expanded childCount on the termination stub.
# ---------------------------------------------------------------------------


def test_tidepool_expansion_diverges_stub_from_envelope_childcount(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    emission = _emission_json([_plan_child(), _task_child(tidepool_n=3)])

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(emission),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    # Unexpanded: 1 Plan child (counts 1) + 1 Task child (counts 1, raw).
    assert out["childCount"] == 2

    stub = json.loads(stub_path.read_text())
    # Expanded: 1 (Plan) + (3 + 1) (the tidepool Task's n siblings + reduce).
    assert stub["childCount"] == 5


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
    shape ({"spec":{"prompt":...}}) — the SAME shape
    internal/reporter/materialize.go now writes for a Task child carrying an
    inline ChildCRDSpec.Prompt, and WriteRoundPrompt already writes for
    every generate-filter/tournament round — resolves to its inner
    .spec.prompt text, not the literal JSON wrapper."""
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
# Emission miss: prose result and an invalid Kind both fail closed with
# terminalReason="invalid_output" and zero children/childCRDs artifacts.
# ---------------------------------------------------------------------------


def test_emission_miss_prose_result_fails_closed(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent("I looked at the repo and decided not to create any children."),
    )

    assert exit_code == 1
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 1
    assert out["terminalReason"] == "invalid_output"
    assert "childCRDs" not in out
    assert entrypoint.EMISSION_MISS_REASON in out["reason"]

    stub = json.loads(stub_path.read_text())
    assert stub["terminalReason"] == "invalid_output"
    assert entrypoint.EMISSION_MISS_REASON in stub["reason"]

    assert not (tmp_path / "children").exists()


def test_emission_miss_invalid_kind_fails_closed(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    bad_emission = json.dumps({"children": [{"kind": "ConfigMap", "name": "x", "spec": {}}]})

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(bad_emission),
    )

    assert exit_code == 1
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["terminalReason"] == "invalid_output"
    assert "childCRDs" not in out
    assert not (tmp_path / "children").exists()


def test_emission_miss_empty_children_list_fails_closed(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(_emission_json([])),
    )

    assert exit_code == 1
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["terminalReason"] == "invalid_output"
    assert not (tmp_path / "children").exists()


def test_emission_miss_missing_planning_markdown_on_ordinary_planner_fails_closed(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """63-14 relap gap-closure: an ORDINARY planner (env.rung=="", the
    default _planner_envelope shape) whose emission carries children but NO
    planning_markdown fails closed exactly like the zero-children case —
    the deterministic regression for the class of defect RESULT.md
    recorded live (a planner-completed level with no planning *.md
    anywhere)."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    emission = _emission_json([_plan_child()], planning_markdown="")

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(emission),
    )

    assert exit_code == 1
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["terminalReason"] == "invalid_output"
    assert "childCRDs" not in out
    assert "planning_markdown" in out["reason"]
    assert not (tmp_path / "children").exists()


def test_rung_planner_with_no_planning_markdown_still_succeeds(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """A rung-marked write-capable planner sibling (env.rung != "") already
    writes its own real *.md via its worktree — the 63-14 relap
    planning_markdown requirement is scoped to ordinary planners only and
    must NOT regress this shape."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict, rung="plan")))
    stub_path = tmp_path / "termination-log"

    emission = _emission_json([_plan_child()], planning_markdown="")

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(emission),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 0
    assert "planningArtifact" not in out


def test_emission_exhausted_recursion_limit_fails_closed(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """Plan 57-20 HARDENING (c): a planner run_agent_fn that raises
    agent.EmissionExhaustedError (the deterministic reclassification of a
    GraphRecursionError) must exit 1 with terminalReason="invalid_output",
    NOT crash and NOT read as a generic "agent-error" — mirrors
    test_emission_miss_prose_result_fails_closed's assertions."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    def _raising_run_agent(
        model,
        prompt,
        role: str = "verifier",
        level: str = "plan",
        rung: str = "",
        *,
        usage_sink: dict | None = None,
    ):  # noqa: ARG001
        raise agent.EmissionExhaustedError(
            "Recursion limit of 100 reached without hitting a stop condition."
        )

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_raising_run_agent,
    )

    assert exit_code == 1
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 1
    assert out["terminalReason"] == "invalid_output"
    assert "childCRDs" not in out
    assert entrypoint.EMISSION_MISS_REASON in out["reason"]
    assert "agent-error" not in out["reason"]

    stub = json.loads(stub_path.read_text())
    assert stub["terminalReason"] == "invalid_output"
    assert entrypoint.EMISSION_MISS_REASON in stub["reason"]

    assert not (tmp_path / "children").exists()


def test_emission_exhausted_recursion_limit_carries_burned_token_usage(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    """T-64-21 (D-1, plan 64-06): a recursion-exhausted planner still
    burned real tokens before exhausting — the fail-closed invalid_output
    path carries a non-zero usage block on BOTH documents, never a silent
    zero."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    def _raising_run_agent_with_usage(
        model,
        prompt,
        role: str = "verifier",
        level: str = "plan",
        rung: str = "",
        *,
        usage_sink: dict | None = None,
    ):  # noqa: ARG001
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
        raise agent.EmissionExhaustedError(
            "Recursion limit of 100 reached without hitting a stop condition."
        )

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_raising_run_agent_with_usage,
    )

    assert exit_code == 1
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["terminalReason"] == "invalid_output"
    assert out["usage"]["inputTokens"] == 500_000
    assert out["usage"]["inputTokens"] > 0

    stub = json.loads(stub_path.read_text())
    assert stub["usage"]["inputTokens"] == 500_000


# ---------------------------------------------------------------------------
# Commit: dirty worktree commits exactly once under the compiled agent
# identity; a clean worktree still exits 0 with no commit.
# ---------------------------------------------------------------------------


def _commit_count(worktree: Path) -> int:
    log = subprocess.run(
        ["git", "-C", str(worktree), "log", "--oneline"],
        capture_output=True,
        text=True,
        check=True,
    )
    return len(log.stdout.strip().splitlines())


def test_commit_dirty_worktree_creates_exactly_one_commit(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    assert _commit_count(fixture_worktree) == 1
    (fixture_worktree / "PLANNER_WROTE_THIS.txt").write_text("authored content\n")

    # rung="plan": the post-loop commit is gated on D-G1's write-capability
    # discriminant (env.rung), so this write-capable-path test must declare
    # itself a rung sibling — an ordinary planner (rung=="") never commits.
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(_planner_envelope(envelope_in_dict, taskUID="commit-test-uid", rung="plan"))
    )
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(_emission_json([_plan_child()])),
    )

    assert exit_code == 0
    assert _commit_count(fixture_worktree) == 2

    author = subprocess.run(
        ["git", "-C", str(fixture_worktree), "log", "-1", "--format=%an <%ae>"],
        capture_output=True,
        text=True,
        check=True,
    ).stdout
    name, email = commit.agent_identity()
    assert name in author
    assert email in author


def test_commit_clean_worktree_exits_zero_without_commit(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    assert _commit_count(fixture_worktree) == 1

    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(_emission_json([_plan_child()])),
    )

    assert exit_code == 0
    assert _commit_count(fixture_worktree) == 1


# ---------------------------------------------------------------------------
# Role gating: a verifier-role dispatch never takes the planner branch, even
# given an envelope shaped identically to a planner dispatch — the
# mixed-fleet regression pin.
# ---------------------------------------------------------------------------


def test_role_gating_verifier_role_never_takes_planner_branch(
    tmp_path: Path, monkeypatch, fixture_worktree: Path, envelope_in_dict
) -> None:
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    monkeypatch.setenv("TIDE_GATE_COMMAND", "true")
    in_path = tmp_path / "in.json"
    in_path.write_text(
        json.dumps(
            envelope_in_dict(
                role="verifier",
                level="task",
                provider={"vendor": "anthropic", "model": "claude-sonnet-4-6"},
                verify={"gateCommand": "true", "commands": ["true"]},
            )
        )
    )
    stub_path = tmp_path / "termination-log"

    # The LLM's raw text happens to look like a valid child-CRD emission —
    # proving role, not result shape, gates the planner branch.
    emission = _emission_json([_plan_child(), _task_child()])

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(emission),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert "childCRDs" not in out
    assert "childCount" not in out
    assert "verdict" in out
    assert not (tmp_path / "children").exists()


# ---------------------------------------------------------------------------
# D-G1 write-capability gating: an ORDINARY hierarchy planner (rung=="")
# must succeed with NO worktree at all — no ensure_worktree, no post-loop
# commit; its children hand off via the envelope alone. Regression for the
# 57-15 post-promotion live failure ("worktree-setup-failed: ensure_worktree:
# empty branch"), the first ordinary-planner dispatch this image ever ran.
# ---------------------------------------------------------------------------


def test_ordinary_planner_no_rung_needs_no_worktree(
    tmp_path: Path, monkeypatch, envelope_in_dict
) -> None:
    # Point the worktree dir at a path that DOES NOT EXIST — the live pod's
    # state for an ordinary planner. Any worktree touch fails loudly.
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(tmp_path / "no-such-worktree"))

    in_path = tmp_path / "in.json"
    # No rung, no branch — the ordinary hierarchy-planner envelope shape.
    in_path.write_text(json.dumps(_planner_envelope(envelope_in_dict)))
    stub_path = tmp_path / "termination-log"

    const_planning_markdown = "# ordinary planner plan\n\nDecomposed into two children.\n"
    emission = _emission_json([_plan_child(), _task_child()], planning_markdown=const_planning_markdown)

    exit_code = entrypoint.main(
        in_path=str(in_path),
        termination_message_path=str(stub_path),
        build_model=lambda env: object(),
        run_agent_fn=_fake_run_agent(emission),
    )

    assert exit_code == 0
    out = json.loads((tmp_path / "out.json").read_text())
    assert out["exitCode"] == 0
    assert len(out["childCRDs"]) == 2
    # 63-14 relap gap-closure: an ordinary planner's inline planning_markdown
    # rides the envelope as planningArtifact — the trusted in-namespace
    # reporter (not this pod) writes it to the shared PVC at materialization.
    assert out["planningArtifact"] == const_planning_markdown
    # The envelope is the ONLY hand-off channel: children/*.json written,
    # worktree never created.
    assert (tmp_path / "children").exists()
    assert not (tmp_path / "no-such-worktree").exists()
