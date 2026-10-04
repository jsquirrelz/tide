"""Stage executor terminal output must be attributable without losing usage."""

import json
from datetime import datetime

import pytest

from verifier import __main__ as entrypoint
from verifier.tests.test_executor_dispatch import _executor_envelope


@pytest.mark.parametrize("outcome", ["completed", "empty", "scope", "agent-error", "build-error"])
def test_stage_executor_terminal_identity_and_usage(
    tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, outcome,
):
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    body = _executor_envelope(envelope_in_dict, attemptID="tide-stage-task-" + "a" * 40)
    body["loopRunID"] = body["taskUID"]
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(body))
    stub_path = tmp_path / "termination-log"

    def build(env):
        if outcome == "build-error":
            raise RuntimeError("fixture build failure")
        return object()

    def infer(model, prompt, **kwargs):
        kwargs["usage_sink"].update(input_tokens=7, output_tokens=3, iterations=1)
        if outcome == "agent-error":
            raise RuntimeError("fixture inference failure")
        if outcome in ("completed", "scope"):
            path = "EXECUTOR_WROTE_THIS.txt" if outcome == "completed" else "outside.txt"
            (fixture_worktree / path).write_text("fixture result")
        return "completed"

    code = entrypoint.main(
        in_path=str(in_path), termination_message_path=str(stub_path),
        build_model=build, run_agent_fn=infer,
    )
    assert code == (0 if outcome == "completed" else 1)
    out = json.loads(in_path.with_name("out.json").read_text())
    stub = json.loads(stub_path.read_text())
    assert out["taskUID"] == body["taskUID"]
    assert out["attemptID"] == body["attemptID"]
    assert datetime.fromisoformat(out["completedAt"].replace("Z", "+00:00")).tzinfo
    assert out["terminalReason"] == {
        "completed": "completed", "empty": "blocked", "scope": "blocked",
        "agent-error": "tool_failure", "build-error": "tool_failure",
    }[outcome]
    assert out["terminalReason"] == stub["terminalReason"]
    if outcome == "build-error":
        assert "usage" not in out and "usage" not in stub
    else:
        assert out["usage"] == stub["usage"]
        assert out["usage"]["inputTokens"] == 7
        assert out["usage"]["outputTokens"] == 3
    if outcome == "completed":
        assert out["artifacts"] == ["EXECUTOR_WROTE_THIS.txt"]
        assert len(out["git"]["headSHA"]) == 40


@pytest.mark.parametrize("attempt", ["", "legacy-attempt", "tide-stage-task-" + "a" * 39,
                                   "tide-stage-task-" + "A" * 40, "tide-stage-task-" + "a" * 40 + "\n"])
def test_legacy_executor_identity_shape_is_preserved(
    tmp_path, monkeypatch, fixture_worktree, envelope_in_dict, attempt,
):
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    body = _executor_envelope(envelope_in_dict, attemptID=attempt)
    body["loopRunID"] = body["taskUID"]
    (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("fixture result")
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(body))
    assert entrypoint.main(
        in_path=str(in_path), termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: object(), run_agent_fn=lambda *args, **kwargs: "completed",
    ) == 0
    out = json.loads(in_path.with_name("out.json").read_text())
    assert not {"taskUID", "attemptID", "completedAt", "loopRunID"}.intersection(out)
