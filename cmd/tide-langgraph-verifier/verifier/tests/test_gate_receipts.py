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
    check = SimpleNamespace(context={"id": "check", "baseCommit": "base", "commandDigests": digests, "integrationGate": "integration"},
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
    check = SimpleNamespace(context={"id": "check", "baseCommit": "base", "commandDigests": digests},
                            worktree=".", checkpoint="tip", paths=())
    instructions = f"Run {redacted}\nRun {large}\nRun test files."
    checklist = obs.Checklist.of_task(check, instructions, "")
    checklist.bind_commands(ledger, [])
    key = checklist._command_key(instructions)
    assert "gate 4" in key
    assert len(key.encode()) < 4096
    for hidden in (private, redacted, large, "never repeat this output"):
        assert hidden not in key
    assert "receipt=" in checklist._command_key("another requirement")
    assert "command=" not in checklist._command_key("another requirement")
    with pytest.raises(obs.CheckError, match="inventory"):
        checklist.bind_commands(ledger[::-1], [])
    assert not checklist._command_key(instructions)
    del check.context["commandDigests"]
    legacy = obs.Checklist.of_task(check, instructions, "")
    legacy.bind_commands(ledger, [])
    assert "command_sha256" not in legacy.opening()


def test_invocation_is_not_standard_output():
    from verifier.stage_task_check import bound_result

    ordered = [("isolate -- " + name, 0, "all passed") for name in ("check", "test", "build", "lint")]
    commands = [c for c, _, _ in ordered]
    integration = ordered[1]
    check = SimpleNamespace(context={"id": "attempt", "baseCommit": "base",
                                     "commandDigests": [hashlib.sha256(c.encode()).hexdigest() for c in commands],
                                     "integrationGate": integration[0]},
                            worktree=".", checkpoint="tip", paths=())
    checklist = obs.Checklist.of_task(check, "Run " + " and ".join(commands), "")
    checklist.bind_commands(ordered, [integration])
    item = obs.Requirement("rule", ["Use the exact declared commands."])
    questions = []

    def ask(_system, question, _response):
        questions.append(question)
        return obs.Comparison(outcome="agrees", sentence=1, demanded="run checks")

    checklist._compared(ask, item, "run the checks", "the output did not echo the prefix", "command")
    entries = [bound_result(c, "attempt", "tip", i) for i, c in enumerate([*ordered, integration], 1)]
    assert entries[1]["receiptSHA256"] != entries[4]["receiptSHA256"]
    for text in (checklist.opening(), *questions):
        assert "need not echo" in text
        for entry in entries:
            assert f"gate {entry['ordinal']} " in text and entry["receiptSHA256"] in text
        assert "integration" in text and "all passed" not in text
    quote = obs.Observation(sentences=[1], situation="run", result="ok", kind="command", quote="isolate --", ordinal=2)
    assert checklist._unusable(item, quote)
    assert not checklist._unusable(item, quote.model_copy(update={"ordinal": 5, "quote": "all passed"}))
    receipt = obs.Observation(sentences=[1], situation="integration", result="run", kind="invocation", quote="gate 5", ordinal=5)
    assert not checklist._unusable(item, receipt)
    assert receipt.quote == "receipt=" + entries[4]["receiptSHA256"]
    assert receipt.result == "gate 5 command_sha256=" + check.context["commandDigests"][1] + " exit=0"
    assert receipt.in_question()
    assert checklist._unusable(item, receipt.model_copy(update={"ordinal": 2}))
    for bad in ([], [("different", 0, "")], [integration, integration]):
        with pytest.raises(obs.CheckError, match="integration"):
            checklist.bind_commands(ordered, bad)
        assert not checklist._command_key("Run checks")


def test_maximum_inventory_reserves_all_receipts_before_command_text():
    commands = [("verbose-" + str(n) + "-" + "x" * 1000, 0, "") for n in range(17)]
    digests = [hashlib.sha256(cmd.encode()).hexdigest() for cmd, _, _ in commands]
    check = SimpleNamespace(context={"id": "check", "baseCommit": "base", "commandDigests": digests,
                                     "integrationGate": commands[0][0]},
                            worktree=".", checkpoint="tip", paths=())
    instructions = "\n".join(cmd for cmd, _, _ in commands)
    checklist = obs.Checklist.of_task(check, instructions, "")
    checklist.bind_commands(commands, [commands[0]])
    key = checklist._command_key(instructions)
    assert len(key.encode()) <= 4096 and key.count("receipt=") == 18 and "gate 18 " in key
    assert "verbose-" not in key
    tools.record_gate_result("ok", "", exit_code=0, attempt="check", checkpoint="tip")
    assert "gate 1 " in tools.run_gate_command.invoke({"ordinal": 1})
