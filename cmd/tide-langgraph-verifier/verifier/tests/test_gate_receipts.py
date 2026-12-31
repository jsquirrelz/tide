"""Recorded checks are read-only, invocation-specific evidence."""
import pytest

from verifier import tools, observations as obs
from verifier.verdict import Finding, GateDecision, Verdict


@pytest.fixture(autouse=True)
def receipts(monkeypatch):
    tools.begin_gate_commands(600)
    monkeypatch.setenv(tools.GATE_COMMAND_ENV, "one")
    monkeypatch.setattr(tools, "run_command_in_staged_copy", lambda *_: pytest.fail("reran a command"))
    yield
    tools.begin_gate_commands(0)


@pytest.mark.parametrize("order", [("one", "two"), ("two", "one")])
def test_recorded_gate_selection(order):
    for i, name in enumerate(order):
        tools.record_gate_result(name, f"output-{name}", exit_code=i, checkpoint="tree", attempt="test")
    read = tools.run_gate_command.invoke
    assert "gate 2" in read({})
    for i, name in enumerate(order, 1):
        assert f"output-{name}" in read({"ordinal": i}) == read({"command": name})
    for invalid in [{"ordinal": 3}, {"ordinal": 0}, {"command": order[1], "ordinal": 1}, {"command": "cat unknown"}]:
        assert "Nothing ran" in read(invalid)
    tools.record_gate_result("one", "different", exit_code=0)
    assert "Nothing ran" in read({"command": "one"})
    assert "different" in read({"ordinal": 3})
    tools.begin_gate_commands(0)
    assert "Nothing ran" in read({"ordinal": 1})


def test_redact_before_limiting():
    secret = "sk-" + "x" * 50
    tools.record_gate_result("one", "a" * 16370 + secret + " " + "b" * 32000 + " end", exit_code=0)
    text = tools.run_gate_command.invoke({"ordinal": 1})
    assert "sk-" not in text and "x" * 20 not in text and "truncated=True" in text


def test_invocation_specific_quotes():
    checklist = obs.Checklist([("rule", ["check both"])], ".", "commit", outputs="")
    checklist.bind_commands([("cmd1", 0, "first check shared"), ("cmd2", 0, "second check shared")], [])
    item = checklist.requirements["rule"]
    entry = obs.Observation(sentences=[1], situation="run two", result="done", kind="command", quote="second check", ordinal=1)
    assert checklist._unusable(item, entry)
    assert not checklist._unusable(item, entry.model_copy(update={"ordinal": 2}))
    for quote in ["cmd1", "shared", "sharedsecond"]:
        assert checklist._unusable(item, entry.model_copy(update={"ordinal": None, "quote": quote}))


def test_mixed_dispute_preserves_separate_confirmed_guidance():
    original = GateDecision(verdict=Verdict.REPAIRABLE, summary="Independent findings", findings=[
        Finding(dimension=k, severity="blocker", evidence=k, suggested_fix="review " + k, confidence="high")
        for k in ("first", "second")])
    result = obs.lowered(original, [obs.Problem("first", "dispute", True, "split"),
                                    obs.Problem("second", "contradiction", True, "wrong value")])
    assert result.verdict == Verdict.BLOCKED
    assert [f.suggested_fix for f in result.findings if f.suggested_fix] == ["review second"]
