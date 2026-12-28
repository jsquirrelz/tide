"""Stage executor terminal output must be attributable without losing usage."""

import base64
import json
import os
from datetime import datetime

import httpx
import pytest

from verifier import __main__ as entrypoint
from verifier.tests.conftest import BILLING_HALT_GOLDEN_FIXTURE, _repo_root
from verifier.tests.test_executor_dispatch import _executor_envelope

BILLING_HALT = json.loads(BILLING_HALT_GOLDEN_FIXTURE.read_text())


class _ProviderResponse:
    def __init__(self, headers, status_code):
        self.headers, self.status_code = headers, status_code


class _ProviderError(Exception):
    """The shape provider SDK status errors share: the HTTP response rides along."""

    def __init__(self, headers, status_code=400):
        super().__init__(f"Error code: {status_code}")
        self.response = _ProviderResponse(headers, status_code)


# Failures of the provider and not of the work: the controller spends no repair on them.
PROVIDER_FAILURES = {
    "rate-limit": _ProviderError({}, 429),
    "server-error": _ProviderError({}, 503),
    "lost-connection": httpx.ConnectError("connection refused"),
    "timeout": httpx.ReadTimeout("read timed out"),
}


@pytest.mark.parametrize("outcome", [
    "completed", "empty", "scope", "agent-error", "build-error", "billing-exhaustion", "bad-request", *PROVIDER_FAILURES,
])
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
        if outcome in ("agent-error", *PROVIDER_FAILURES):
            # Work that was cut off is not handed in: only a loop that ended itself stopped between two edits.
            (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("half a resu")
        if outcome == "agent-error":
            raise RuntimeError("fixture inference failure")
        if outcome == "billing-exhaustion":
            # LangChain may wrap the SDK error; the marker survives in the cause.
            raise RuntimeError("model call failed") from _ProviderError({BILLING_HALT["header"]: BILLING_HALT["headerValue"]})
        if outcome == "bad-request":
            raise _ProviderError({})
        if outcome in PROVIDER_FAILURES:
            raise RuntimeError("model call failed") from PROVIDER_FAILURES[outcome]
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
    }.get(outcome, "tool_failure")
    # The controller halts the Project only on this prefix (billing_halt_golden.json).
    billing = out.get("reason", "").startswith(BILLING_HALT["reasonPrefix"])
    assert billing == (outcome == "billing-exhaustion")
    assert stub.get("reason", "").startswith(BILLING_HALT["reasonPrefix"]) == billing
    assert out.get("reason", "").startswith(BILLING_HALT["providerPrefix"]) == (outcome in PROVIDER_FAILURES)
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


def test_stage_worker_writes_transported_envelope_before_reading_it(
    tmp_path, monkeypatch, fixture_worktree, envelope_in_dict,
):
    """A Stage Job carries the envelope in the worker's environment; the worker
    writes in.json itself, and no subprocess inherits the variable."""
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    body = _executor_envelope(envelope_in_dict, attemptID="tide-stage-task-" + "a" * 40)
    body["loopRunID"] = body["taskUID"]
    document = json.dumps(body).encode()
    monkeypatch.setenv("ENVELOPE_IN_B64", base64.b64encode(document).decode())
    in_path = tmp_path / "envelopes" / "attempt" / "in.json"
    seen = {}

    def infer(model, prompt, **kwargs):
        seen["inherited"] = "ENVELOPE_IN_B64" in os.environ
        (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("fixture result")
        return "completed"

    assert entrypoint.main(
        in_path=str(in_path), termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: object(), run_agent_fn=infer,
    ) == 0
    assert in_path.read_bytes() == document
    assert seen == {"inherited": False}
    assert json.loads(in_path.with_name("out.json").read_text())["attemptID"] == body["attemptID"]


def test_stage_worker_joins_an_envelope_that_needs_several_variables(
    tmp_path, monkeypatch, fixture_worktree, envelope_in_dict,
):
    names = json.loads((_repo_root() / "pkg/dispatch/testdata/envelope_variables_golden.json").read_text())
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    body = _executor_envelope(envelope_in_dict, attemptID="tide-stage-task-" + "a" * 40)
    body["loopRunID"], body["prompt"] = body["taskUID"], 'if a < b && c > "d" {}\n' * 9000
    document = json.dumps(body).encode()
    encoded = base64.b64encode(document).decode()
    size = -(-len(encoded) // len(names))
    for n, name in enumerate(names):
        monkeypatch.setenv(name, encoded[n * size:(n + 1) * size])
    in_path = tmp_path / "envelopes" / "attempt" / "in.json"
    seen = {}

    def infer(model, prompt, **kwargs):
        seen.update(prompt=body["prompt"] in prompt, inherited=[name for name in names if name in os.environ])
        (fixture_worktree / "EXECUTOR_WROTE_THIS.txt").write_text("fixture result")
        return "completed"

    assert entrypoint.main(
        in_path=str(in_path), termination_message_path=str(tmp_path / "termination-log"),
        build_model=lambda env: object(), run_agent_fn=infer,
    ) == 0
    assert in_path.read_bytes() == document
    assert seen == {"prompt": True, "inherited": []}


@pytest.mark.parametrize("present", [["ENVELOPE_IN_B64", "ENVELOPE_IN_B64_3"], ["ENVELOPE_IN_B64_2"], ["ENVELOPE_IN_B64", "ENVELOPE_IN_B64_X"]])
def test_stage_worker_refuses_an_incomplete_transport(tmp_path, monkeypatch, present):
    for name in present:
        monkeypatch.setenv(name, base64.b64encode(b"{}\n").decode())
    stub_path = tmp_path / "termination-log"
    assert entrypoint.main(in_path=str(tmp_path / "in.json"), termination_message_path=str(stub_path), build_model=lambda env: pytest.fail("model built")) == 1
    assert "incomplete" in json.loads(stub_path.read_text())["reason"]


@pytest.mark.parametrize("transported", ["not base64!", base64.b64encode(b"{}").decode()])
def test_stage_worker_fails_closed_on_an_unusable_transported_envelope(tmp_path, monkeypatch, transported):
    monkeypatch.setenv("ENVELOPE_IN_B64", transported)
    in_path = tmp_path / "envelopes" / "attempt" / "in.json"
    stub_path = tmp_path / "termination-log"

    def forbidden(env):
        pytest.fail("model constructed from an unusable envelope")

    assert entrypoint.main(in_path=str(in_path), termination_message_path=str(stub_path), build_model=forbidden) == 1
    assert "envelope-invalid" in json.loads(stub_path.read_text())["reason"]
