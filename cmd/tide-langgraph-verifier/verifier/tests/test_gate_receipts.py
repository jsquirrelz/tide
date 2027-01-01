"""Recorded checks are read-only, invocation-specific evidence."""
import hashlib
import json
from types import SimpleNamespace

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


def test_reader_and_comparer_can_identify_the_fourth_invocation():
    shell = r"check $(find src -type f \( -name '*.txt' -o -name '*.md' \) | sort)"
    instructions = f"Run {shell} and preserve the existing rejection reasons."
    ledger = [("first", 0, "out"), ("second", 1, "out"), ("third", 0, "out"),
              (shell, 0, "exit_code=0"), (shell, 3, "exit_code=3")]
    digests = [hashlib.sha256(cmd.encode()).hexdigest() for cmd, _, _ in ledger]
    check = SimpleNamespace(context={"baseCommit": "base", "commandDigests": digests},
                            worktree=".", checkpoint="tip", paths=())
    checklist = obs.Checklist.of_task(check, "Verify.\nTask instructions:\n" + instructions, "")
    checklist.bind_commands(ledger, [("integration", 0, "different pass")])
    item = obs.Requirement("rule", [instructions])
    questions = []

    def ask(_system, question, _response):
        questions.append(question)
        return obs.Comparison(outcome="agrees", sentence=1, demanded="run the approved check")

    checklist._compared(ask, item, "recorded checks", "could not identify invocation four", "command")
    assert len(questions) == 1
    for text in [checklist.opening(), *questions]:
        assert f"gate 4 command_sha256={digests[3]} exit=0 command={json.dumps(shell)}" in text
        assert f"gate 5 command_sha256={digests[4]} exit=3 command={json.dumps(shell)}" in text
        assert "different pass" not in text
        assert "command=\"first\"" not in text
    assert "unchanged files" in checklist.opening()
    assert "git_read ls-files" in checklist.opening()
    assert "TIDE" in questions[0] and "executor's command history" in questions[0]
    # Seeing the declaration still cannot substantiate a quote of an output.
    quote = obs.Observation(sentences=[1], situation="run", result="ok", kind="command", quote=shell, ordinal=4)
    assert checklist._unusable(item, quote)


def test_gate_index_requires_a_bound_inventory_and_limits_disclosure():
    private = "outside instructions"
    redacted = "sk-" + "x" * 50
    large = "echo " + "a" * 4090
    ledger = [(cmd, 0, "never repeat this output") for cmd in (private, redacted, large, "test files")]
    digests = [hashlib.sha256(cmd.encode()).hexdigest() for cmd, _, _ in ledger]
    check = SimpleNamespace(context={"baseCommit": "base", "commandDigests": digests},
                            worktree=".", checkpoint="tip", paths=())
    instructions = f"Run {redacted}\nRun {large}\nRun test files."
    checklist = obs.Checklist.of_task(check, instructions, "")
    checklist.bind_commands(ledger, [])
    key = checklist._command_key(instructions)
    assert "gate 4" in key
    assert len(key.encode()) < 4096
    for hidden in (private, redacted, large, "never repeat this output"):
        assert hidden not in key
    assert not checklist._command_key("another requirement")
    with pytest.raises(obs.CheckError, match="inventory"):
        checklist.bind_commands(ledger[::-1], [])
    assert not checklist._command_key(instructions)
    del check.context["commandDigests"]
    legacy = obs.Checklist.of_task(check, instructions, "")
    legacy.bind_commands(ledger, [])
    assert "command_sha256" not in legacy.opening()
