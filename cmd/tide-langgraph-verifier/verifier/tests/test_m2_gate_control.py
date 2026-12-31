"""Regression controls for the K5 false rejection and independent failures."""

import json
import hashlib

import pytest

from verifier import tools
from verifier.tests.conftest import observe_everything
from verifier.tests.test_observations import check
from verifier.tests.test_stage_task_check import check_input  # noqa: F401


@pytest.mark.parametrize("other", [False, True])
def test_missing_command_finding_against_two_recorded_successes(check_input, monkeypatch, other):  # noqa: F811
    path, _, body = check_input
    commands = ["echo first-check", "echo second-check"]
    monkeypatch.setenv(tools.GATE_COMMAND_ENV, "")
    body["verify"].update(gateCommand=commands[0], commands=commands)
    body["stageTaskCheck"]["commandDigests"] = [hashlib.sha256(c.encode()).hexdigest() for c in commands]
    path.write_text(json.dumps(body))
    reads = []

    def observe(checklist, variant):
        reads.append(tools.run_gate_command.invoke({}))
        reads.append(tools.run_gate_command.invoke({"command": commands[1]}))
        observe_everything(checklist)

    claim = "Only the first declared command ran. The second declared command did not run."
    decision = {
        "verdict": "REPAIRABLE",
        "summary": "Missing second gate",
        "findings": [{"dimension": "requirement", "severity": "blocker", "confidence": "high", "evidence": claim}],
    }
    if other:
        decision["findings"].append({"dimension": "storage", "severity": "blocker", "evidence": "The old writer truncated the prefix."})
    code, out = check(path, "K5", decision=decision, observer=observe)
    assert code == 0
    results = out["stageTaskCheck"]["commands"]
    assert [(r["command"], r["exitCode"]) for r in results] == [(cmd, 0) for cmd in commands]
    assert "gate 2" in reads[0] and "second-check" in reads[1] and "first-check" not in reads[1]
    assert [r["ordinal"] for r in results] == [1, 2]
    assert all(len(r["receiptSHA256"]) == len(r["outputSHA256"]) == 64 for r in results)
    assert any(f["severity"] == "blocker" and f["dimension"] == "storage" for f in out["verdict"]["findings"]) == other
    assert out["verdict"]["verdict"] == ("REPAIRABLE" if other else "BLOCKED")
    # Suppress only this disproved finding. Other findings can still block approval.
    assert not any(f["severity"] == "blocker" and claim in f["evidence"]
                   for f in out["verdict"]["findings"]), (reads, results)
