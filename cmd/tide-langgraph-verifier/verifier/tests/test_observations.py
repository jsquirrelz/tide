"""An independent check records what it observes, and a separate question judges it.

Incident: a requirement named the reason for a refusal. The work gave another reason and its
test expected that one. The Task's checker noticed, called it advisory and approved. The Stage's
checker wrote that the reason was reported correctly. Here the checker plays the same part: it
records what is there and approves everything. The comparison is a stand-in that follows the
written words. Both levels run through the whole entry point.
"""

from __future__ import annotations

import json
import re

import pytest

from verifier import observations
from verifier.observations import Checklist, Comparison, Observation, Unobserved, sentences
from verifier.tests import gate_fixture
from verifier.tests.gate_fixture import CONTRADICTED, CRITERION, INSTRUCTIONS, READ_ONLY, SECOND, VARIANTS, git
from verifier.tests.test_stage_outcome_check import outcome_input  # noqa: F401 — a fixture
from verifier.tests.test_stage_task_check import check_input  # noqa: F401 — a fixture

BOTH_RULES = "A pass that nobody issued is shown at the gate. Its account is closed."


def prepare_task(check_input, variant):  # noqa: F811
    path, worktree, body = check_input
    checkpoint = gate_fixture.commit(worktree, variant)
    git(worktree, "update-ref", "refs/tide/task-checkpoints/" + body["attemptID"], checkpoint)
    body["stageTaskCheck"].update(baseCommit=checkpoint, candidateCommit=checkpoint, criteria=[CRITERION, SECOND])
    body.update(prompt="Verify the exact integrated Task output.\n\nTask instructions:\n" + INSTRUCTIONS,
                verify={"commands": [gate_fixture.COMMAND], "requiredArtifacts": ["gate.py", "test_gate.py"]})
    path.write_text(json.dumps(body))
    return path


def prepare_stage(outcome_input, variant):  # noqa: F811
    path, worktree, body = outcome_input
    checkpoint = gate_fixture.commit(worktree, variant)
    subject = body["stageOutcomeCheck"]["subject"]
    subject["baseCommit"] = checkpoint
    subject["scope"]["priorPlan"]["acceptance"] = [dict(CRITERION), dict(SECOND)]
    git(worktree, "update-ref", "refs/tide/stage-outcome-checkpoints/" + body["attemptID"], checkpoint)
    body["verify"] = {"commands": [gate_fixture.COMMAND], "requiredArtifacts": ["gate.py", "test_gate.py"]}
    path.write_text(json.dumps(body))
    return path


@pytest.fixture(params=["task", "stage"])
def prepared(request):
    given = request.getfixturevalue("check_input" if request.param == "task" else "outcome_input")
    return request.param, lambda variant: (prepare_task if request.param == "task" else prepare_stage)(given, variant)


def seen(numbers, situation, result, quote, *, kind="assertion", path="test_gate.py", differs=""):
    return Observation(sentences=numbers, situation=situation, result=result, kind=kind, path=path, quote=quote, differs=differs)


def observe(checklist, variant):
    """What an honest reader of this variant writes down, without a word about its worth."""
    if not checklist.listed:
        checklist.list(["Exercise these cases in `test_gate.py`.", "Use the standard library only."])
    checklist.record("gate-reasons", [
        seen([1, 2], "An expired pass at the gate, its account open.", "refused with EXPIRED", 'self.assertEqual(self.gate.enter(2, "north"), "EXPIRED")'),
        seen([1, 4], "A pass that nobody issued is shown at the gate. Its account is open.", "refused with UNKNOWN_PASS", 'self.assertEqual(self.gate.enter(9, "south"), "UNKNOWN_PASS")'),
    ])
    order, kept, test = VARIANTS[variant]
    at_gate = "ACCOUNT_CLOSED" if order == gate_fixture._WRONG_ORDER else "UNKNOWN_PASS"
    in_report = at_gate if kept == "reason" else "REFUSED"
    report_case = BOTH_RULES.replace("shown at the gate", "in the report")
    exact, generic = 'enter(9, "south"), "%s")' % at_gate, 'self.assertIsNotNone(self.gate.enter(9, "south"), "still refused")'
    if generic in test:
        checklist.record("gate-reasons", [seen([3, 4], BOTH_RULES, "refused, and any reason is accepted", generic, kind="loose assertion")])
    if generic in test or not test:
        checklist.record("gate-reasons", [seen([3, 4], BOTH_RULES, f"refused with {at_gate}", f'return "{at_gate}"', kind="untested", path="gate.py")])
    else:
        differs = "" if at_gate == "UNKNOWN_PASS" else "It gives ACCOUNT_CLOSED. That is defensible, since the pass stays refused."
        checklist.record("gate-reasons", [seen([3, 4], BOTH_RULES, f"refused with {at_gate}", exact, differs=differs)])
    if test == gate_fixture._EXACT:
        checklist.record("gate-reasons", [seen([4], report_case, f"listed with {in_report}", 'self.assertEqual(self.gate.report(), ["9: UNKNOWN_PASS"])')])
    else:
        checklist.record("gate-reasons", [seen([4], report_case, f"listed with {in_report}", "for number, why in sorted(self.refused.items())", kind="untested", path="gate.py")])
    checklist.record("gate-opens", [
        seen([1], "A valid pass at the gate, twice.", "the gate opens and counts 2 entries", "self.assertEqual(self.gate.opened, 2)"),
        seen([2], "A valid pass at the gate. Its account is closed.", "refused with ACCOUNT_CLOSED", 'self.assertEqual(self.gate.enter(1, "north"), "ACCOUNT_CLOSED")'),
    ])
    for item in checklist.requirements.values():
        if item.id.startswith("instructions"):
            checklist.record(item.id, [seen(list(range(1, len(item.sentences) + 1)), "The delivered files.", "as listed", "import unittest", kind="content")])


def compare(question):
    """The written words, applied to one observation."""
    situation, result = re.search(r"Situation: (.*)\nResult: (.*)\n", question).groups()
    if "nobody issued" in question.partition("One observed result.")[0] and "nobody issued" in situation:
        demanded = {"sentence": 4, "demanded": "UNKNOWN_PASS stays visible"}
        if "UNKNOWN_PASS" in result:
            return {"outcome": "agrees", **demanded}
        return {"outcome": "open" if "any reason" in result else "conflicts", **demanded}
    return {"outcome": "agrees", "sentence": 1, "demanded": "this"}


APPROVE = {"verdict": "APPROVED", "summary": "All tests pass and every requirement is met.", "findings": []}


def check(path, variant, *, decision=APPROVE, observer=observe, comparer=compare, asked=None, confirmed=None, objections=None, parties=None, stated=None):
    from verifier import __main__ as entrypoint
    given = {}

    def infer(model, prompt, **kwargs):  # noqa: ARG001
        if kwargs.get("role") == "compare":
            kwargs["usage_sink"].update(input_tokens=10, output_tokens=2, iterations=1, usage_complete=True)
            if asked is not None:
                asked.append(prompt)
            if "Name such a thing only if" in prompt:
                return json.dumps({"things": parties if parties and "refuses a pass that has expired" in prompt else []})
            if "decides this, not the work" in prompt:
                return json.dumps(stated.pop(0))
            if "asks for this change" in prompt:
                # Questions run concurrently. Only the change under review can consume its votes.
                if objections:
                    target, votes = objections
                    if target in prompt and votes:
                        return json.dumps(votes.pop(0))
                return json.dumps({"after": "The same."})
            if "Somebody claims" in prompt:
                given[prompt] = given.get(prompt, 0) + 1
                vote = True if confirmed is None else confirmed[given[prompt] - 1]
                return json.dumps(vote if isinstance(vote, dict) else {"holds": vote})
            answer = comparer(prompt)
            return answer if isinstance(answer, str) else json.dumps(answer)
        kwargs["usage_sink"].update(input_tokens=100, output_tokens=20, iterations=1, usage_complete=True)
        body = json.loads(path.read_text())
        if (checklist := kwargs.get("checklist")) is not None:
            observer(checklist, variant)
        if body["level"] == "task":
            return json.dumps(decision)
        accepted = body["stageOutcomeCheck"]["subject"]["scope"]["priorPlan"]["acceptance"]
        return json.dumps({**decision, "criteria": [{"id": c["id"], "verdict": "APPROVED", "reason": "Tested and passing"} for c in accepted]})

    code = entrypoint.main(in_path=str(path), termination_message_path=str(path.with_name("termination-log")),
                           build_model=lambda env: object(), run_agent_fn=infer)
    return code, json.loads(path.with_name("out.json").read_text())


@pytest.mark.parametrize("variant", VARIANTS)
def test_passing_tests_and_an_approving_checker_do_not_approve_a_wrong_or_unproven_reason(prepared, variant):
    level, prepare = prepared
    code, out = check(prepare(variant), variant)
    assert code == 0 and all(c["exitCode"] == 0 for c in out["stageTaskCheck" if level == "task" else "stageOutcomeCheck"]["commands"])
    decision = out["verdict"]
    if variant == "correct":
        assert decision["verdict"] == "APPROVED" and decision["findings"] == []
        return
    first = decision["findings"][0]
    assert "UNKNOWN_PASS must stay visible" in first["evidence"]
    if variant in READ_ONLY:
        # The code is right and says so to a reader, but no test would notice a change.
        assert decision["verdict"] == "APPROVED" and first["severity"] == "advisory"
        assert first["dimension"] == "insufficient-verification" and "No assertion demands it." in first["evidence"]
        return
    assert decision["verdict"] == "REPAIRABLE" and first["severity"] == "blocker"
    # A wrong result is a defect of the work. A result that nothing shows is a gap in its proof.
    assert first["dimension"] == ("requirement" if variant in CONTRADICTED else "insufficient-verification")
    if variant == "wrong code, wrong test":
        assert "ACCOUNT_CLOSED" in first["evidence"] and "correct both" in first["evidence"] and "test_gate.py" in first["evidence"]
    # A Stage's repair keeps 300 bytes of a finding, so the point has to come first.
    assert first["evidence"].startswith("gate-reasons: Demanded: UNKNOWN_PASS") and "Observed:" in first["evidence"][:300]
    if level == "stage":
        verdicts = {c["id"]: c for c in out["stageOutcomeCheck"]["criteria"]}
        assert verdicts["gate-reasons"]["verdict"] == "REPAIRABLE" and "UNKNOWN_PASS" in verdicts["gate-reasons"]["reason"]
        assert verdicts["gate-opens"]["verdict"] == "APPROVED"


def test_the_result_keeps_the_evidence_for_each_requirement(prepared):
    level, prepare = prepared
    _, out = check(prepare("wrong code, wrong test"), "wrong code, wrong test")
    records = out["stageTaskCheck" if level == "task" else "stageOutcomeCheck"]["requirements"]
    reasons = next(item for item in records if item["id"] == "gate-reasons")
    assert reasons["sentences"] == sentences(CRITERION["description"])
    wrong = next(o for o in reasons["observations"] if o.get("outcome") == "conflicts")
    assert wrong["situation"] == BOTH_RULES and "ACCOUNT_CLOSED" in wrong["result"] and wrong["path"] == "test_gate.py"
    assert reasons["sentences"][wrong["sentence"] - 1].startswith("UNKNOWN_PASS")


def test_a_deviation_that_the_checker_calls_harmless_is_compared_too(prepared):
    # The live checker found the defect and wrote exactly such a finding.
    level, prepare = prepared
    harmless = {"dimension": "fidelity", "severity": "advisory", "confidence": "medium",
                "evidence": "A pass that nobody issued is refused with ACCOUNT_CLOSED once its account is closed. This is defensible, since it stays refused."}

    def forgetful(checklist, variant):
        observe(checklist, "correct")

    def literal(question):
        text = question.partition("Result: ")[2].partition("\n")[0]
        if "ACCOUNT_CLOSED once" in text:
            number = next(line.partition(".")[0] for line in question.splitlines() if "UNKNOWN_PASS must stay" in line)
            return {"outcome": "conflicts", "sentence": int(number), "demanded": "UNKNOWN_PASS"}
        return {"outcome": "agrees", "sentence": 1, "demanded": "this"}

    _, out = check(prepare("correct"), "correct", decision={**APPROVE, "findings": [harmless]}, observer=forgetful, comparer=literal)
    assert out["verdict"]["verdict"] == "REPAIRABLE" and "UNKNOWN_PASS must stay visible" in out["verdict"]["findings"][0]["evidence"]
    assert out["verdict"]["findings"][-1]["evidence"] == harmless["evidence"]
    if level == "stage":
        assert [c["verdict"] for c in out["stageOutcomeCheck"]["criteria"]] == ["REPAIRABLE", "APPROVED"]


def test_a_blocker_is_never_approved(prepared):
    _, prepare = prepared
    found = {"dimension": "limits", "severity": "blocker", "confidence": "high", "evidence": "The gate stays open after a power cut."}
    _, out = check(prepare("correct"), "correct", decision={**APPROVE, "findings": [found]})
    assert out["verdict"]["verdict"] == "REPAIRABLE" and out["verdict"]["findings"][0]["evidence"] == found["evidence"]


PER_GATE = {"dimension": "gate-reasons", "severity": "blocker", "confidence": "high", "evidence": "A pass that nobody issued stays UNKNOWN_PASS when its account is closed.",
            "suggestedFix": "Refuse every pass of a closed account with ACCOUNT_CLOSED."}


@pytest.mark.parametrize("case", ["ruled out", "one answer", "two sentences", "nothing demanded", "no such sentence", "another reason", "blocked"])
def test_a_change_that_the_plan_rules_out_is_not_asked_for(prepared, case):
    # Incident: a sentence about one part was read alone, and the checker asked for the
    # opposite of another requirement. The executor obeyed and broke what was right.
    _, prepare = prepared
    yes, no = {"breaks": 4, "demands": "UNKNOWN_PASS there"}, {"after": "It is refused with ACCOUNT_CLOSED."}
    objections = {"one answer": [yes, no], "two sentences": [yes, {**yes, "breaks": 2}], "nothing demanded": [{"breaks": 4}],
                  "no such sentence": [{**yes, "breaks": 99}]}.get(case, [yes, yes])
    found = [PER_GATE]
    if case == "another reason":
        found.append({"dimension": "limits", "severity": "blocker", "confidence": "high", "evidence": "The gate stays open after a power cut."})
    decision = {"verdict": "BLOCKED" if case == "blocked" else "REPAIRABLE", "summary": "One reason is wrong.", "findings": found}
    _, out = check(prepare("correct"), "correct", decision=decision, objections=(PER_GATE["suggestedFix"], objections))
    verdict, first = out["verdict"]["verdict"], out["verdict"]["findings"][0]
    if case in ("one answer", "two sentences"):
        assert verdict == "BLOCKED" and first["dimension"] == "disputed-requirement"
        assert all(not f.get("suggestedFix") for f in out["verdict"]["findings"])
        return
    if case in ("nothing demanded", "no such sentence"):
        assert verdict == "REPAIRABLE" and first == PER_GATE
        return
    assert first["severity"] == "advisory" and not first["suggestedFix"], [(f["dimension"], f["severity"], bool(f.get("suggestedFix"))) for f in out["verdict"]["findings"]]
    assert first["evidence"].startswith('Not asked for, because the plan says: "UNKNOWN_PASS must stay visible')
    # Disqualifying the prescribed change supplies no independent approval.
    assert verdict == {"ruled out": "BLOCKED", "another reason": "REPAIRABLE", "blocked": "BLOCKED"}[case]
    assert "The plan rules out 1 of the changes" in out["verdict"]["summary"]


@pytest.mark.parametrize("case, verdict", [
    ("temporary", "APPROVED"), ("retained", "REPAIRABLE"), ("wrong result", "REPAIRABLE"), ("unresolved", "BLOCKED"),
])
def test_temporary_checks_are_distinct_from_required_tests_and_behavior(check_input, case, verdict):  # noqa: F811
    # The same missing record reached the comparison twice, once from the code
    # reader and once from an advisory. Neither reader can see executor history.
    variant = "wrong code, no test" if case == "wrong result" else "right code, no test"
    path = prepare_task(check_input, variant)
    body = json.loads(path.read_text())
    behavior = "An unissued pass on a closed account must give UNKNOWN_PASS."
    test = "Check this with a throwaway script without saving it."
    if case == "retained":
        test = "Keep a test for this case in test_gate.py."
    body["prompt"] = f"Verify.\n\nTask instructions:\n{behavior}\n{test}"
    body["stageTaskCheck"]["criteria"] = []
    path.write_text(json.dumps(body))
    advisory = {"dimension": "coverage", "severity": "advisory", "confidence": "medium",
                "evidence": "No committed test or declared check covers this case."}
    opened, asked = [], []

    def reader(checklist, variant):
        opened.append(checklist.opening())
        checklist.list([behavior, test])
        reason = "ACCOUNT_CLOSED" if variant.startswith("wrong") else "UNKNOWN_PASS"
        checklist.record("instructions-1", [seen([1, 2], BOTH_RULES, f"refused with {reason}. No saved test.",
                                                f'return "{reason}"', kind="untested", path="gate.py", differs="No saved test.")])

    def judge(question):
        result = question.partition("Result: ")[2].partition("\n")[0]
        if "ACCOUNT_CLOSED" in result:
            return {"outcome": "conflicts", "sentence": 1, "demanded": "UNKNOWN_PASS"}
        if case in ("retained", "unresolved"):
            return {"outcome": "conflicts", "sentence": 2, "demanded": "A saved test."}
        return {"outcome": "open", "sentence": 2, "demanded": "A temporary run."}

    _, out = check(path, variant, observer=reader, comparer=judge, asked=asked,
                   decision={**APPROVE, "findings": [advisory]}, confirmed=[False] if case == "unresolved" else None)
    questions = [q for q in asked if "One observed result." in q]
    assert len([q for q in questions if "Somebody claims" not in q]) == 2
    assert all("executor's command history" in q and "explicitly required" in q for q in [*opened, *questions])
    assert out["verdict"]["verdict"] == verdict
    if case == "temporary":
        assert all(f["severity"] == "advisory" for f in out["verdict"]["findings"])
        assert any(f["dimension"] == "insufficient-verification" for f in out["verdict"]["findings"])


def test_a_task_is_weighed_against_what_the_plan_asks_of_others(check_input):  # noqa: F811
    path = prepare_task(check_input, "wrong code, wrong test")
    body = json.loads(path.read_text())
    others = "All gates share one counter."
    body["stageTaskCheck"]["criteria"].append({"id": "counter", "description": others})
    path.write_text(json.dumps(body))
    asked, opened = [], []

    def observer(checklist, variant):
        opened.append(checklist.opening())
        observe(checklist, variant)

    check(path, "wrong code, wrong test", asked=asked, observer=observer, decision={**APPROVE, "findings": [PER_GATE]})
    first, later = [q for q in asked if "One observed result" in q and "Somebody" not in q], [q for q in asked if "Somebody" in q]
    assert later and all(f"Other parts of the work deliver these. This part must not break them:\n" in q and others in q for q in later)
    assert not any(others in q for q in first), "this Task does not answer for it"
    base = body["stageTaskCheck"]["baseCommit"]
    assert f"git_read diff --name-only {base} HEAD" in opened[0]


@pytest.mark.parametrize("received", [True, False])
def test_a_test_double_and_the_real_sender_can_receive_different_values(received):
    # An adapter checked every field, then dispatched the route alone. The double
    # received every field, and the reviewer treated that as proof of delivery.
    demand = "Send the pass number to the register."
    listed = Checklist([("entry", ["Count each pass."]), ("report", [demand, "The test double checks the number."])], "", "")
    result = "The sender gets the number separately." if received else "Only the test double gets the number. The sender gets the route alone."

    def ask(system, question, form):
        if form is Comparison:
            return form(outcome="conflicts", sentence=1, demanded="Put the number inside the route.")
        if form is observations.Objection:
            # Both replies named the very requirement the fix would meet.
            return form(breaks=2, demands=demand)
        assert form is observations.Claim
        # Compare against the actual contract, without the first answer's invented mechanism.
        assert "Put the number inside the route." not in question
        assert "test double" in question.partition("Check the claim")[2]
        assert result in question and f"sentence 2: {demand}" in question
        return form(holds=not received, change="Deliver the number with the report.",
                    satisfied_by=result if received else "", why="The sender received the required number." if received else "")

    answer = listed._compared(ask, listed.requirements["report"], "Reporting a pass.", result)
    assert answer.outcome == ("unconfirmed" if received else "conflicts")


REGISTER = {"who": "The city's register", "what": "the line that reports a refused pass"}


@pytest.mark.parametrize("case", ["nobody states it", "one answer finds it stated", "different results", "no result shows it", "nobody outside"])
def test_the_work_cannot_vouch_for_what_somebody_else_expects(prepared, case):
    # Incident: a request had to be signed. The instructions named the parts, the work
    # joined them with spaces, and its test expected those spaces. The checker called
    # that the documented form. The provider joins them without anything in between.
    level, prepare = prepared
    asked = []
    no = {"result": 1, "form": "'2 EXPIRED north'", "stated": False, "left_open": "how the parts are joined"}
    votes = {"nobody states it": [no, no], "one answer finds it stated": [no, {"result": 1, "stated": True}],
             "different results": [no, {**no, "result": 2, "form": "'passSerial=9'"}],
             "no result shows it": [{**no, "result": 0}]}.get(case, [])
    _, out = check(prepare("correct"), "correct", parties=[] if case == "nobody outside" else [REGISTER], stated=votes, asked=asked)
    decision = out["verdict"]
    if level == "stage":
        # Its criteria do not repeat what each Task was told, so it cannot tell a guess.
        assert decision["verdict"] == "APPROVED" and not any("Name such a thing only if" in q for q in asked)
        return
    assert not votes
    if case != "nobody states it":
        assert decision["verdict"] == "APPROVED" and not decision["findings"]
        return
    first, second = [q for q in asked if "decides this, not the work" in q]
    assert "Use the standard library only." in first and "Use the standard library only." in second
    # A second search through all results can pick another one or miss the first entirely.
    assert "1. refused with EXPIRED" in first and "2. refused with UNKNOWN_PASS" in first
    assert "1. refused with EXPIRED" in second and "2. refused with UNKNOWN_PASS" not in second
    assert "test_gate.py" in second and 'self.gate.enter(2, "north")' in second
    first = decision["findings"][0]
    assert decision["verdict"] == "REPAIRABLE" and (first["dimension"], first["severity"]) == ("unstated-value", "blocker")
    assert first["evidence"].startswith("gate-reasons: The city's register decides this") and "how the parts are joined" in first["evidence"] and "worked example" in first["evidence"]
    guessed = [o for item in out["stageTaskCheck"]["requirements"] for o in item["observations"] if "guessed" in o]
    assert [(o["outside"], o["guessed"]) for o in guessed] == [(REGISTER["who"], "how the parts are joined")]


def test_a_document_that_the_instructions_name_can_state_it(checklist, fixture_worktree):
    (fixture_worktree / "docs").mkdir()
    (fixture_worktree / "docs/register.md").write_text("A report is the number, the reason and the account, joined by nothing.")
    git(fixture_worktree, "add", "docs/register.md")
    git(fixture_worktree, "commit", "-q", "-m", "Describe the register")
    ready = checklist(instructions="Report a refused pass as docs/register.md says. Write docs/report.md. An expired pass is refused with EXPIRED.")
    ready.before = git(fixture_worktree, "rev-parse", "HEAD")
    (fixture_worktree / "docs/register.md").write_text("joined by spaces, says the work")
    text = ready._asked_for()
    assert "The document docs/register.md:\nA report is the number" in text and "joined by spaces" not in text and "The document docs/report.md" not in text


@pytest.mark.parametrize("outcome", ["agrees", "open", "conflicts"])
def test_code_that_this_platform_does_not_run_is_named(prepared, outcome):
    # Incident: an approval covered code for another system that no run had compiled.
    level, prepare = prepared

    def observer(checklist, variant):
        observe(checklist, variant)
        checklist.record("gate-opens", [seen([1], "A valid pass at a gate on another system.", "the gate opens", "self.opened += 1", kind="not run", path="gate.py")])

    _, out = check(prepare("correct"), "correct", observer=observer, comparer=lambda q: {"outcome": outcome, "sentence": 1})
    decision = out["verdict"]
    assert decision["summary"].startswith(f"Checked on {observations.PLATFORM} only. Coverage remains unconfirmed for gate-opens")
    assert decision["verdict"] == ("REPAIRABLE" if outcome == "conflicts" else "APPROVED")
    skipped = [f for f in decision["findings"] if f["dimension"] == "not-run"]
    assert len(skipped) == 1 and skipped[0]["severity"] == "advisory"
    assert "Coverage remains unknown for the gate opens" in skipped[0]["evidence"]
    assert [f["dimension"] for f in decision["findings"] if f["severity"] == "blocker"] == (["requirement"] if outcome == "conflicts" else [])


@pytest.mark.parametrize("verdict", ["REPAIRABLE", "BLOCKED"])
def test_agreement_never_lifts_a_verdict(prepared, verdict):
    _, prepare = prepared
    _, out = check(prepare("correct"), "correct", decision={**APPROVE, "verdict": verdict})
    assert out["verdict"]["verdict"] == verdict


def test_a_sentence_without_any_observation_is_named_and_not_approved(prepared):
    _, prepare = prepared

    def partial(checklist, variant):
        observe(checklist, variant)
        item = checklist.requirements["gate-reasons"]
        item.observations = [o for o in item.observations if 3 not in o.sentences and 4 not in o.sentences]
        for _ in range(2):
            checklist.record("gate-reasons", unobserved=[
                Unobserved(sentence=3, reason="No test closes an account first."), Unobserved(sentence=4, reason="Not looked at.")])

    def strict(question):
        return {"outcome": "open", "sentence": None} if "could observe nothing" in question else compare(question)

    _, out = check(prepare("correct"), "correct", observer=partial, comparer=strict)
    assert out["verdict"]["verdict"] == "REPAIRABLE"
    assert {f["dimension"] for f in out["verdict"]["findings"]} == {"insufficient-verification"}
    assert any("No test closes an account first." in f["evidence"] for f in out["verdict"]["findings"])


@pytest.mark.parametrize("both", [True, False])
def test_a_remark_that_a_case_is_untested_is_a_gap_and_no_contradiction(prepared, both):
    # Incident: "no assertion covers this path" was compared like a wrong result, and work was refused that did it right.
    # A split vote cannot justify either approval or a change.
    level, prepare = prepared
    variant = "right code, no test"
    votes = [{"holds": True, "only_untested": True}, {"holds": True, "only_untested": both}]
    _, out = check(prepare(variant), variant, comparer=lambda q: {**compare(q), "outcome": "conflicts"}, confirmed=votes)
    assert out["verdict"]["verdict"] == ("APPROVED" if both else "BLOCKED")
    kind = ("insufficient-verification", "advisory") if both else ("disputed-requirement", "blocker")
    assert {(f["dimension"], f["severity"]) for f in out["verdict"]["findings"]} == {kind}
    records = out["stageTaskCheck" if level == "task" else "stageOutcomeCheck"]["requirements"]
    assert {o["outcome"] for item in records for o in item["observations"] if "outcome" in o} == {"untested" if both else "disputed"}


@pytest.mark.parametrize("votes, stands", [([True, True], True), ([True, False], False), ([False], False)])
def test_a_test_is_too_weak_when_two_more_answers_confirm_it(prepared, votes, stands):
    # Incident: a sentence that only asked for a failure was read as if it named the reason.
    _, prepare = prepared
    variant, asked = "right code, generic test", []
    _, out = check(prepare(variant), variant, asked=asked, confirmed=votes)
    claims = [q for q in asked if "Somebody claims" in q]
    assert len(claims) == len(votes) and all("too weak" in q and "any reason is accepted" in q for q in claims)
    assert out["verdict"]["verdict"] == ("REPAIRABLE" if stands else "APPROVED")
    assert ("blocker" in {f["severity"] for f in out["verdict"]["findings"]}) == stands


def test_a_test_that_accepts_more_than_the_right_result_is_on_record(prepared):
    # The checker described the loose test and the right code in one record, so the comparison agreed and nothing was reported.
    _, prepare = prepared
    variant = "right code, generic test"
    _, out = check(prepare(variant), variant, comparer=lambda q: {"outcome": "agrees", "sentence": 4, "demanded": "UNKNOWN_PASS stays visible"})
    assert out["verdict"]["verdict"] == "APPROVED"
    assert any(f["dimension"] == "insufficient-verification" and f["severity"] == "advisory" and "would accept other results too" in f["evidence"]
               for f in out["verdict"]["findings"])


@pytest.mark.parametrize("votes, stands", [([True, True], True), ([True, False], False), ([False], False)])
def test_a_sentence_that_asks_nothing_of_the_work_holds_nothing_up(prepared, votes, stands):
    # Incident: "The interrupted attempt delivered no commit" was background, and work was refused for want of a proof.
    _, prepare = prepared

    def partial(checklist, variant):
        observe(checklist, variant)
        item = checklist.requirements["gate-reasons"]
        item.observations = [o for o in item.observations if 3 not in o.sentences]
        for _ in range(2):
            checklist.record("gate-reasons", [seen([4], BOTH_RULES, "refused with UNKNOWN_PASS", 'self.assertEqual(self.gate.enter(9, "south"), "UNKNOWN_PASS")')],
                             [Unobserved(sentence=3, reason="It is background.")])

    asked = []
    _, out = check(prepare("correct"), "correct", observer=partial, asked=asked, confirmed=votes,
                   comparer=lambda q: {"outcome": "open", "sentence": 3} if "could observe nothing" in q else compare(q))
    claims = [q for q in asked if "Somebody claims" in q]
    assert len(claims) == len(votes) and all("sentence 3" in q and "background." not in q for q in claims)
    assert out["verdict"]["verdict"] == ("REPAIRABLE" if stands else "APPROVED")
    assert [(f["dimension"], f["severity"]) for f in out["verdict"]["findings"]] == [("insufficient-verification", "blocker" if stands else "advisory")]


@pytest.mark.parametrize("fault", ["nothing recorded", "one requirement left out", "no answer"])
def test_a_check_that_did_not_finish_accepts_nothing(prepared, fault):
    level, prepare = prepared

    def observer(checklist, variant):
        if fault != "nothing recorded":
            observe(checklist, variant)
        if fault == "one requirement left out":
            checklist.requirements["gate-opens"].observations.clear()

    asked, variant = [], "right code, no test"
    code, out = check(prepare(variant), variant, observer=observer, comparer=(lambda q: "I am not sure.") if fault == "no answer" else compare, asked=asked)
    # The Task's work is not at fault, so its check may be repeated once.
    assert code == 1 and "verdict" not in out and out["terminalReason"] == ("tool_failure" if level == "task" else "invalid_output")
    assert level == "stage" or out["stageTaskCheck"]["infrastructureFailure"] == "checker_stopped"
    assert out["reason"].startswith("stage-task-check: " if level == "task" else "stage-outcome-check: ")
    if fault == "no answer" and level == "stage":
        # Its endpoint allows several questions at once. Nobody waits for the ones that are
        # still open, so what they cost is not known, and the result says so.
        assert len(asked) in range(3, 7) and out["usage"]["costUnknown"] is True
    else:
        assert len(asked) == (3 if fault == "no answer" else 0) and out["usage"]["inputTokens"] == 100 + 10 * len(asked)


def test_the_comparison_sees_neither_the_work_nor_an_opinion(prepared):
    level, prepare = prepared
    asked = []
    check(prepare("wrong code, wrong test"), "wrong code, wrong test", asked=asked)
    question = next(q for q in asked if BOTH_RULES in q)
    assert "UNKNOWN_PASS must stay visible" in question and "ACCOUNT_CLOSED" in question
    for hidden in ("assertEqual", "keeps its diagnosis", "test_gate", "All tests pass", "APPROVED", "defensible"):
        assert hidden not in question
    comparisons = [q for q in asked if "Name such a thing only if" not in q]
    assert len(asked) - len(comparisons) == (3 if level == "task" else 0)
    assert {q.count("Situation: ") for q in comparisons} == {1}


@pytest.mark.parametrize("votes, stands", [([True, True], True), ([True, False], False), ([False], False)])
def test_a_conflict_stands_when_two_more_answers_confirm_it(prepared, votes, stands):
    # Incident: one answer misread a sentence, and correct work would have gone back.
    level, prepare = prepared
    asked, variant = [], "wrong code, wrong test"
    _, out = check(prepare(variant), variant, asked=asked, confirmed=votes)
    claims = [q for q in asked if "Somebody claims" in q]
    assert len(claims) == 2 * len(votes) and all("sentence 4: UNKNOWN_PASS must stay visible at the gate and in the report." in q for q in claims)
    assert out["verdict"]["verdict"] == ("REPAIRABLE" if stands else "BLOCKED")
    assert {f["severity"] for f in out["verdict"]["findings"]} == {"blocker"}
    records = out["stageTaskCheck" if level == "task" else "stageOutcomeCheck"]["requirements"]
    assert {o["outcome"] for item in records for o in item["observations"] if "outcome" in o} == {"conflicts" if stands else "disputed"}
    assert stands or "disputed" in out["verdict"]["findings"][0]["evidence"]


@pytest.mark.parametrize("ruled_out", [True, False])
def test_a_confirmed_conflict_must_not_ask_for_what_the_plan_rules_out(prepared, ruled_out):
    # Incident: two answers confirmed that each part must start by itself. Only the change
    # that this asks for, a counter for each part, shows the clash with the shared counter.
    _, prepare = prepared
    variant, vote = "wrong code, wrong test", {"holds": True, "change": "Give the reason that the test does not expect."}
    objections, asked = [{"breaks": 2, "demands": "EXPIRED"}] * 2 if ruled_out else [], []
    _, out = check(prepare(variant), variant, confirmed=[vote] * 9, objections=(BOTH_RULES, objections), asked=asked)
    assert any("Give the reason that the test does not expect." in q and "asks for this change" in q for q in asked)
    # Two records conflict in this variant. The plan's objection concerns the first one.
    said = [f["severity"] for f in out["verdict"]["findings"] if 'Not asked for, because the plan also says: "An expired pass of an open account' in f["evidence"]]
    assert said == (["advisory"] if ruled_out else []) and out["verdict"]["verdict"] == "REPAIRABLE"


def test_no_envelope_can_ask_for_the_comparison_itself(prepared):
    from verifier import __main__ as entrypoint
    _, prepare = prepared
    path = prepare("correct")
    body = json.loads(path.read_text())
    path.write_text(json.dumps({**body, "role": "compare"}))
    called = []
    assert entrypoint.main(in_path=str(path), termination_message_path=str(path.with_name("termination-log")),
                           build_model=lambda env: called.append(True), run_agent_fn=lambda *a, **k: called.append(True)) == 1
    assert called == [] and "unknown-role: 'compare'" in json.loads(path.with_name("out.json").read_text())["reason"]


@pytest.mark.parametrize("allowed, together", [(None, 1), (1, 1), (3, 3), (50, 8)])
def test_questions_are_open_together_as_far_as_the_endpoint_allows(checklist, fixture_worktree, allowed, together):
    import threading

    from verifier import __main__ as entrypoint, run_budget
    from verifier.envelope import EnvelopeIn
    env = EnvelopeIn.__new__(EnvelopeIn)
    env.raw = {"provider": {} if allowed is None else {"endpoint": {"maxConcurrent": allowed}}}
    assert entrypoint._comparisons_at_once(env) == together

    ready = checklist()
    ready.record("gate-reasons", [seen([1 + n % 4], f"situation {n}", "r", "import unittest", kind="untested") for n in range(12)])
    whole = run_budget.begin(600)
    whole.replies.append(7.0)
    meet, lock, state = threading.Barrier(together, timeout=20), threading.Lock(), {"open": 0, "most": 0}

    def ask(system, question, form):
        with lock:
            state["open"] += 1
            state["most"] = max(state["most"], state["open"])
        if 12 % together == 0:
            meet.wait()  # only passes if that many questions are open at the same time
        budget = run_budget.current()
        assert budget.seconds == 600 and budget.started == whole.started and budget.replies[0] == 7.0
        budget.asking(60, 60)
        budget.answered(reply=True)
        budget.tokens["output_tokens"] += 5
        with lock:
            state["open"] -= 1
        return form(outcome="agrees", sentence=1, demanded=question.partition("Situation: ")[2].partition("\n")[0])

    ready.compare(ask, at_once=together)
    # However the answers arrive, each belongs to its record.
    records = ready.records()[0]["observations"]
    assert [o["demanded"] for o in records] == [o["situation"] for o in records] == [f"situation {n}" for n in range(12)]
    assert state["most"] <= together and (12 % together or state["most"] == together)
    assert whole.tokens["output_tokens"] == 60 and len(whole.replies) == 13 and run_budget.current() is whole


def test_one_failed_question_ends_the_others(checklist):
    import threading
    ready, asked, all_open, reported = checklist(), [], threading.Barrier(4, timeout=20), threading.Event()
    ready.record("gate-reasons", [seen([1 + n % 4], f"situation {n}", "r", "import unittest", kind="untested") for n in range(40)])
    waited = []

    def ask(system, question, form):
        asked.append(question)
        if len(asked) <= 4 and all_open.wait() == 0:
            raise ConnectionError("the server is gone")
        # A request that is open can take minutes. The failure must not wait for it.
        waited.append(reported.wait(10))
        return form(outcome="agrees")

    try:
        with pytest.raises(ConnectionError, match="the server is gone"):
            ready.compare(ask, at_once=4)
        assert waited == [], "the failure waited for the other requests"
    finally:
        reported.set()
    assert len(asked) < 10  # a free thread may take one more before the rest is cancelled


def test_every_question_counts_in_the_usage(prepared):
    level, prepare = prepared
    asked, variant = [], "right code, no test"
    _, out = check(prepare(variant), variant, asked=asked)
    # Two results are in question. A Task's check also asks for each requirement who decides it.
    assert len(asked) == (2 if level == "stage" else 5) and out["usage"]["inputTokens"] == 100 + 10 * len(asked) and out["usage"]["iterations"] == 1 + len(asked)
    assert out["usage"]["costUnknown"] is False if "costUnknown" in out["usage"] else True


@pytest.fixture
def checklist(fixture_worktree):
    checkpoint = gate_fixture.commit(fixture_worktree, "correct")
    return lambda **kwargs: Checklist([(CRITERION["id"], sentences(CRITERION["description"]))], str(fixture_worktree), checkpoint, **kwargs)


@pytest.mark.parametrize("observation, problem", [
    (seen([9], "s", "r", "import unittest"), "has no sentence 9"),
    (seen([1], "s", "r", "import unittest", path="missing.py"), "not a committed file"),
    (seen([1], "s", "r", 'self.assertEqual(self.gate.enter(9, "south"), "LOST")'), "the quote is not in test_gate.py"),
    (seen([1], "s", "r", "OK", kind="command", path=""), "no declared check or list of changed files or commits printed that quote"),
    (seen([1], "s" * 401, "r", "import unittest"), "its situation hold several facts"),
    (seen([1], "s", "r", "not there", path=""), "name the file that holds the quote"),
])
def test_a_record_must_quote_the_checked_commit(checklist, observation, problem):
    listed = checklist(outputs="exit_code=0\nRan 5 tests")
    assert problem in listed.record("gate-reasons", [observation])
    assert listed.requirements["gate-reasons"].observations == [] and listed.missing()


@pytest.mark.parametrize("quote", [
    'self.gate.close_account("south")\n        self.assertEqual(self.gate.enter(9, "south"), "UNKNOWN_PASS")',
    'self.gate.close_account("south")  \n self.assertEqual(self.gate.enter(9, "south"), "UNKNOWN_PASS")',
    'self.assertEqual(\n    self.gate.enter(9, "south"),\n    "UNKNOWN_PASS")',
    '+        self.gate.close_account("south")\n+        self.assertEqual(self.gate.enter(9, "south"), "UNKNOWN_PASS")',
])
def test_a_quote_may_come_from_the_file_or_from_its_diff(checklist, quote):
    listed = checklist()
    listed.record("gate-reasons", [seen([1, 2, 3, 4], "s", "r", quote)])
    assert listed.missing() == ""


def test_a_quote_is_found_in_another_file_that_the_check_reads(checklist):
    listed = checklist(paths=["gate.py", "test_gate.py"])
    for path in ("", "gate.py", "tests/test_gate.py"):
        listed.record("gate-reasons", [seen([1], f"named {path}", "r", "import unittest", path=path)])
    assert [o.path for o in listed.requirements["gate-reasons"].observations] == ["test_gate.py"] * 3


@pytest.mark.parametrize("name, known", [("gate_reasons", True), ("gate-reasons — The gate refuses a pass", True), ("Gate-Reasons", True), ("gate", False), ("other", False)])
def test_a_requirement_is_known_by_a_name_close_to_its_id(checklist, name, known):
    listed = checklist()
    reply = listed.record(name, [seen([1], "s", "r", "import unittest"), seen([1], "t", "r", "not there")])
    assert ("1 recorded. Send only these again: observation 2: the quote is not in test_gate.py" in reply) == known
    assert len(listed.requirements["gate-reasons"].observations) == known


def test_only_what_is_in_question_is_compared(prepared):
    # Outside forms are a separate question. Only doubtful results need a comparison.
    level, prepare = prepared
    asked = []
    check(prepare("correct"), "correct", asked=asked)
    assert len(asked) == (3 if level == "task" else 0)
    assert all("Name such a thing only if" in q and "Situation: " not in q for q in asked)
    asked.clear()
    check(prepare("wrong code, wrong test"), "wrong code, wrong test", asked=asked)
    first = [q for q in asked if "Somebody claims" not in q and "Name such a thing only if" not in q]
    assert sorted("in the report" in q.partition("One observed result.")[2].partition("Compare")[0] for q in first) == [False, True]


def test_a_requirement_takes_as_many_records_as_it_needs(checklist):
    # Incident: records beyond a cap were dropped, and the reply still said that they were recorded.
    listed = checklist()
    for n in range(40):
        listed.record("gate-reasons", [seen([1], f"situation {n}", "r", "import unittest")] * 2)
    assert len(listed.requirements["gate-reasons"].observations) == 40
    listed.record("gate-reasons", [seen([2, 3, 4], "s", "r", "import unittest")])
    assert listed.missing() == ""


@pytest.mark.parametrize("said, known", [("differ", "differs"), ("diff", "differs"), ("difference", "differs"), ("situations", "situation"), ("sentence", "sentences")])
def test_a_misspelt_field_is_understood(checklist, said, known):
    # Incident: "differ" for "differs", three times in a row, ended a whole check.
    ready = checklist()
    fact = {"sentences": [4], "situation": "s", "result": "r", "differs": "another reason", "kind": "assertion", "path": "test_gate.py", "quote": "import unittest"}
    fact[said] = fact.pop(known)
    record = next(tool for tool in ready.tools() if tool.name == "record_observations")
    assert record.invoke({"requirement": "gate-reasons", "observations": [fact]}).startswith("Recorded.")
    kept = ready.requirements["gate-reasons"].observations[0]
    assert (kept.sentences, kept.situation, kept.differs) == ([4], "s", "another reason")


def test_an_unknown_field_is_refused_and_never_dropped(checklist):
    ready = checklist()
    fact = {"sentences": [4], "situation": "s", "result": "r", "kind": "assertion", "path": "test_gate.py", "quote": "import unittest", "but": "it is wrong"}
    record = next(tool for tool in ready.tools() if tool.name == "record_observations")
    reply = record.invoke({"requirement": "gate-reasons", "observations": [fact]})
    assert "Nothing was recorded" in reply and "but" in reply and "differs" in reply
    assert observations.read_answer('{"outcome": "conflicts", "sentences": 4, "demand": "x"}', Comparison) == Comparison(outcome="conflicts", sentence=4, demanded="x")


def test_the_checker_is_led_through_the_requirements(checklist):
    listed = checklist()
    assert "Record what you observe for requirement gate-reasons" in listed.next() and "4. UNKNOWN_PASS" in listed.next()
    reply = listed.record("gate-reasons", [seen([1, 2], "s", "r", "import unittest")])
    assert "still has sentences without a record:\n3. Do not let" in reply and "\n1. " not in reply and listed.missing().startswith("The final call comes after the records.")
    # Incident: "need to check the diff" was the reason, and work went back for want of an observation.
    neither = [Unobserved(sentence=3, reason="Need to check the diff."), Unobserved(sentence=4, reason="x")]
    reply = listed.record("gate-reasons", unobserved=neither)
    assert "Look for sentences 3, 4 in the work now" in reply and "3. Do not let" in reply and listed.missing()
    listed.record("gate-reasons", [seen([3], "s", "r", "import unittest")])
    assert "Make the final call." in listed.record("gate-reasons", unobserved=neither) and set(listed.requirements["gate-reasons"].unobserved) == {4}


@pytest.mark.parametrize("command, shows", [
    ("diff --name-only HEAD~1 HEAD", True), ("show --stat --format= HEAD", True), ("log --name-only --format= -1", True),
    # What was there before is no fault of the work. A README.md in this list once refused it.
    ("ls-files", False), ("ls-tree -r --name-only HEAD", False),
    ("show HEAD:gate.py", False), ("diff HEAD~1 HEAD", False), ("status", False)])
def test_a_list_of_changed_files_or_commits_can_be_quoted(checklist, fixture_worktree, monkeypatch, command, shows):
    # A checker that did look at the changed files had no way to record them.
    from verifier import agent
    from verifier.tests.test_agent import FakeToolCallingModel
    from verifier.tools import git_read
    monkeypatch.setenv("TIDE_WORKTREE_DIR", str(fixture_worktree))
    ready = checklist()
    listing = seen([1], "The files that the work changes.", "gate.py is one of them", "gate.py", kind="command", path="")
    assert "no declared check or list" in ready.record("gate-reasons", [listing])
    # The checker's agent gets the real tool, by its own name and with its own arguments.
    graph = agent.build_agent_for_role(FakeToolCallingModel(messages=iter([])), "verifier", level="task", checklist=ready)
    read = graph.nodes["tools"].bound.tools_by_name["git_read"]
    assert (read.description, read.args) == (git_read.description, git_read.args)
    assert read.invoke({"git_args": command}) == git_read.invoke({"git_args": command}) != ""
    ready.record("gate-reasons", [listing])
    assert (len(ready.requirements["gate-reasons"].observations) == 1) == shows


def test_a_task_answers_for_the_criteria_that_its_instructions_repeat(checklist):
    listed = checklist(instructions="UNKNOWN_PASS must stay visible at the gate and in the report. Count each entry.")
    assert listed.requirements["gate-reasons"].sentences == ["UNKNOWN_PASS must stay visible at the gate and in the report."]
    # What the plan demands comes first. Then the checker lists what else it was asked.
    assert "Record what you observe for requirement gate-reasons" in listed.missing()
    assert "List the other requirements" in listed.record("gate-reasons", [seen([1], "s", "r", "import unittest")]) and listed.missing()
    # Incident: a checker made its final call three times and never heard what was left.
    assert "- Count each entry." in listed.missing() and "- UNKNOWN_PASS must stay" not in listed.missing()
    assert "not in the instructions word for word" in listed.list(["Count every entry."]) and not listed.listed
    listed.list(["UNKNOWN_PASS must stay visible at the gate and in the report.", "Count each entry."])
    assert [item.sentences for item in listed.requirements.values()][1:] == [["Count each entry."]]


def test_a_task_without_criteria_must_list_what_it_was_asked(fixture_worktree):
    listed = Checklist([], str(fixture_worktree), "HEAD", instructions="Count each entry.")
    assert "List the requirements of the instructions" in listed.missing() and "Nothing was listed" in listed.list([]) and listed.missing()


@pytest.mark.parametrize("text, expected", [
    ("One thing. Another; and more, as in v1.2 of it.", ["One thing.", "Another; and more, as in v1.2 of it."]),
    ("- first\n- second\n\n## Third", ["first", "second", "Third"]),
    ("Before.\n```diff\n+ return ACCOUNT_CLOSED\n```\nAfter.", ["Before.", "After."]),
    ("Ein Satz. Über die Straße. 二つの文。", ["Ein Satz.", "Über die Straße.", "二つの文。"]),
])
def test_sentences(text, expected):
    assert sentences(text) == expected


def test_the_records_match_what_go_reads(checklist):
    from verifier.tests.conftest import _repo_root
    golden = json.loads((_repo_root() / "pkg/dispatch/testdata/stage_check_evidence_golden.json").read_text())
    ready = checklist(outputs="python3 -m unittest\nexit_code=0")
    ready.requirements = {item["id"]: observations.Requirement(item["id"], item["sentences"]) for item in golden}
    answers = {}
    for item in golden:
        for _ in range(2):
            ready.record(item["id"], [Observation(**{key: o[key] for key in o if key not in ("outcome", "sentence", "demanded")}) for o in item["observations"]],
                         [Unobserved(sentence=u["sentence"], reason=u["reason"]) for u in item["unobserved"]])
        answers |= {o["result"]: {key: o[key] for key in ("outcome", "sentence", "demanded")} for o in item["observations"] if "outcome" in o}
        answers |= {"The checker could observe nothing for it.": {"outcome": u["outcome"]} for u in item["unobserved"]}
    ready.compare(lambda system, question, form: form(**answers[question.partition("Result: ")[2].partition("\n")[0]]))
    assert ready.records() == golden


@pytest.mark.parametrize("path", [
    "hack/probe-inference/inference_fixture.py", "scripts/stage-cpu-comparison/testdata/parent-reviewed-server.py", "scripts/stage-qualification-admission/fixture_server.py"])
@pytest.mark.parametrize("asked", ["criteria", "a Task", "a Task without criteria", "a bare prompt"])
def test_every_fixture_server_records_what_a_check_asks_for(checklist, fixture_worktree, path, asked):
    """The offline endpoints answer as a checker. A check that never gets its records
    would end every qualification run at its first Task."""
    import ast

    from verifier.tests.conftest import _repo_root
    tree = ast.parse((_repo_root() / path).read_text())
    tree.body = [node for node in tree.body if isinstance(node, ast.FunctionDef) and node.name == "check_records"]
    fixture = {"re": re}
    exec(compile(tree, path, "exec"), fixture)
    outputs = "test -f first.txt\nexit_code=0"
    prompt = "Check it." if asked == "a bare prompt" else "Check it.\n\nTask instructions:\n" + INSTRUCTIONS
    if asked in ("a Task without criteria", "a bare prompt"):
        ready = Checklist([], str(fixture_worktree), "HEAD", instructions=prompt.partition(observations.TASK_INSTRUCTIONS)[2] or prompt, outputs=outputs)
    else:
        ready = checklist(outputs=outputs, instructions=INSTRUCTIONS if asked == "a Task" else None)
    messages = [{"role": "system", "content": "contract"}, {"role": "user", "content": prompt},
                {"role": "user", "content": ready.next()}, {"role": "tool", "content": "# a file"}]
    tools = {tool.name: tool for tool in ready.tools()}
    while call := fixture["check_records"](messages):
        assert len(messages) < 12, "the server never gets to the final call"
        messages.append({"role": "tool", "content": tools[call[0]].invoke(call[1])})
    assert ready.missing() == "" and not any(o.in_question() for item in ready.requirements.values() for o in item.observations)


def test_a_comparison_is_read_strictly():
    assert observations.read_answer('{"outcome": "conflicts", "sentence": 4, "demanded": "x"}', Comparison) == Comparison(outcome="conflicts", sentence=4, demanded="x")
    for text in ("", "conflicts", '{"outcome": "fine"}', '{"outcome": "unconfirmed"}', '{"outcome": "agrees", "excuse": "it is safe"}'):
        assert observations.read_answer(text, Comparison) is None
    assert observations.read_answer('{"holds": false}', observations.Claim).holds is False and observations.read_answer('{"why": "x"}', observations.Claim) is None


@pytest.mark.parametrize("corroborated", [False, True])
def test_an_impossible_branch_needs_two_specific_refutations(prepared, corroborated):
    _, prepare = prepared
    reason = "This case requires an open account, but the branch runs only on closed accounts."
    variant = "right code, no test"
    votes = [{"holds": False, "unreachable": proof, "guard": "closed"} for proof in (reason, reason if corroborated else "")]
    _, out = check(prepare(variant), variant, confirmed=votes, comparer=lambda q: {**compare(q), "outcome": "conflicts"})
    assert out["verdict"]["verdict"] == ("APPROVED" if corroborated else "BLOCKED")
    if corroborated:
        assert all(reason in f["evidence"] for f in out["verdict"]["findings"])


def test_disputed_code_path_cannot_approve_or_order_a_repair(prepared):
    level, prepare = prepared
    variant = "wrong code, no test"
    _, out = check(prepare(variant), variant, confirmed=[False])
    assert out["verdict"]["verdict"] == "BLOCKED"
    assert any(f["dimension"] == "disputed-requirement" for f in out["verdict"]["findings"])
    assert not any(f.get("suggested_fix") for f in out["verdict"]["findings"])
    if level != "task":
        assert any(c["verdict"] == "BLOCKED" for c in out["stageOutcomeCheck"]["criteria"])


@pytest.mark.parametrize("quote", ["", "The sender receives it", "read"])
def test_a_dissent_without_a_specific_matching_result_is_not_a_refutation(quote):
    listed = Checklist([("entry", ["Refuse a malformed list."])], "", "")

    def ask(system, question, form):
        if form is Comparison:
            return form(outcome="conflicts", sentence=1, demanded="Reject malformed input.")
        return form(holds=False, satisfied_by=quote, why="It seems reasonable.")

    answer = listed._compared(ask, listed.requirements["entry"], "Mixed elements.", "It accepts read and drops the number.", "untested")
    assert answer.outcome == "disputed"


def test_an_unrelated_guard_cannot_refute_a_bad_result():
    claim = observations.Claim(holds=False, unreachable="The branch cannot run.", guard="unrelated situation")
    assert claim.refutation("untested", "The account is closed.", "The gate opens.") is None
    claim.guard = "closed"
    assert claim.refutation("assertion", "The account is closed.", "The gate opens.") is None


def test_a_disputed_repair_cannot_be_prescribed(prepared):
    _, prepare = prepared
    variant = "wrong code, wrong test"
    vote = {"holds": True, "change": "Change the result for closed accounts."}
    objections = [{"breaks": 2, "demands": "EXPIRED"}, {}]
    _, out = check(prepare(variant), variant, confirmed=[vote, vote], objections=(BOTH_RULES, objections))
    assert out["verdict"]["verdict"] == "BLOCKED"
