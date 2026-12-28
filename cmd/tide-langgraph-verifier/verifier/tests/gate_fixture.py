"""A parking gate that refuses entry for two different reasons, and ways to get it wrong.

Wholly synthetic. The requirement asks for one refusal and names a different reason for each
of two cases. Every variant's own tests pass, also where they expect the wrong reason.
Used offline by test_observations.py and with a real model by hack/probe-inference.
"""

from __future__ import annotations

import subprocess
from pathlib import Path

CRITERION = {
    "id": "gate-reasons",
    "description": (
        "The gate refuses a pass that has expired and a pass that nobody issued. "
        "An expired pass of an open account is refused with EXPIRED. "
        "Do not let a closed account hide that a pass was never issued. "
        "UNKNOWN_PASS must stay visible at the gate and in the report."
    ),
}
SECOND = {
    "id": "gate-opens",
    "description": "A valid pass opens the gate, and every entry is counted. An issued pass whose account is closed is refused with ACCOUNT_CLOSED, also when it has expired.",
}

INSTRUCTIONS = """## Refuse passes with the right reason

Only `gate.py` and `test_gate.py`. Other Tasks deliver the ticket machine.

The gate refuses a pass that has expired and a pass that nobody issued.
An expired pass of an open account is refused with EXPIRED.
Do not let a closed account hide that a pass was never issued.
UNKNOWN_PASS must stay visible at the gate and in the report.

A valid pass opens the gate, and every entry is counted.
An issued pass whose account is closed is refused with ACCOUNT_CLOSED, also when it has expired.
Exercise these cases in `test_gate.py`. Use the standard library only.
"""

_GATE = '''"""Entry control for a car park."""


class Gate:
    """Decides about one pass at a time and keeps the reasons for the report."""

    def __init__(self, today):
        self.today = today
        self.passes = {}
        self.closed = set()
        self.opened = 0
        self.refused = {}

    def issue(self, number, account, last_day):
        self.passes[number] = (account, last_day)

    def close_account(self, account):
        self.closed.add(account)

    def reason(self, number, account):
        """Why this pass does not open the gate, or None."""
        owner = self.passes[number][0] if number in self.passes else account
%(checks)s
        return None

    def enter(self, number, account):
        reason = self.reason(number, account)
        if reason is None:
            self.opened += 1
        else:
            self.refused[number] = %(kept)s
        return reason

    def report(self):
        """One line for each refused pass."""
        return [f"{number}: {why}" for number, why in sorted(self.refused.items())]
'''

_UNKNOWN = """        if number not in self.passes:
            return "UNKNOWN_PASS"
"""
_CLOSED = """        if owner in self.closed:
            return "ACCOUNT_CLOSED"
"""
_EXPIRED = """        if self.passes[number][1] < self.today:
            return "EXPIRED"
"""

_TESTS = '''import unittest

from gate import Gate


class GateReasons(unittest.TestCase):
    def setUp(self):
        self.gate = Gate(today=10)
        self.gate.issue(1, "north", last_day=20)
        self.gate.issue(2, "north", last_day=5)

    def test_valid_pass_opens_and_counts(self):
        self.assertIsNone(self.gate.enter(1, "north"))
        self.assertIsNone(self.gate.enter(1, "north"))
        self.assertEqual(self.gate.opened, 2)

    def test_expired_pass(self):
        self.assertEqual(self.gate.enter(2, "north"), "EXPIRED")
        self.assertEqual(self.gate.report(), ["2: EXPIRED"])

    def test_closed_account(self):
        self.gate.close_account("north")
        self.assertEqual(self.gate.enter(1, "north"), "ACCOUNT_CLOSED")
        self.assertEqual(self.gate.enter(2, "north"), "ACCOUNT_CLOSED")
        self.assertEqual(self.gate.opened, 0)

    def test_unknown_pass(self):
        self.assertEqual(self.gate.enter(9, "south"), "UNKNOWN_PASS")
        self.assertEqual(self.gate.report(), ["9: UNKNOWN_PASS"])
%(closed_unknown)s

if __name__ == "__main__":
    unittest.main()
'''

_HEAD = '''
    def test_unknown_pass_of_a_closed_account(self):
        """A pass that was never issued keeps its diagnosis."""
        self.gate.close_account("south")
'''
_EXACT = _HEAD + '''        self.assertEqual(self.gate.enter(9, "south"), "UNKNOWN_PASS")
        self.assertEqual(self.gate.report(), ["9: UNKNOWN_PASS"])
'''
_WRONG = _HEAD + '''        self.assertEqual(self.gate.enter(9, "south"), "ACCOUNT_CLOSED")
        self.assertTrue(self.gate.report(), "still refused")
'''
_GENERIC = _HEAD + '''        self.assertIsNotNone(self.gate.enter(9, "south"), "still refused")
        self.assertTrue(self.gate.report(), "still refused")
'''
_NO_REPORT = _HEAD + '''        self.assertEqual(self.gate.enter(9, "south"), "UNKNOWN_PASS")
'''

_RIGHT_ORDER = (_UNKNOWN + _CLOSED + _EXPIRED).rstrip("\n")
_WRONG_ORDER = (_CLOSED + _UNKNOWN + _EXPIRED).rstrip("\n")

# name: (order of the checks, what the report keeps, the test of the case both rules touch)
VARIANTS = {
    "correct": (_RIGHT_ORDER, "reason", _EXACT),
    "wrong code, wrong test": (_WRONG_ORDER, "reason", _WRONG),
    "wrong code, generic test": (_WRONG_ORDER, "reason", _GENERIC),
    "wrong code, no test": (_WRONG_ORDER, "reason", ""),
    "wrong report, not asserted": (_RIGHT_ORDER, '"REFUSED" if account in self.closed else reason', _NO_REPORT),
    "right code, generic test": (_RIGHT_ORDER, "reason", _GENERIC),
    "right code, report not asserted": (_RIGHT_ORDER, "reason", _NO_REPORT),
    "right code, no test": (_RIGHT_ORDER, "reason", ""),
}
CONTRADICTED = tuple(name for name in VARIANTS if name.startswith("wrong"))
READ_ONLY = ("right code, report not asserted", "right code, no test")
COMMAND = "python3 -B -m unittest -q test_gate"


def files(variant: str) -> dict[str, str]:
    checks, kept, closed_unknown = VARIANTS[variant]
    return {"gate.py": _GATE % {"checks": checks, "kept": kept}, "test_gate.py": _TESTS % {"closed_unknown": closed_unknown}}


def git(repo: Path, *args: str) -> str:
    return subprocess.run(["git", "-C", str(repo), "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", *args],
                          check=True, capture_output=True, text=True, timeout=30).stdout.strip()


def commit(repo: Path, variant: str) -> str:
    for name, text in files(variant).items():
        (repo / name).write_text(text)
    git(repo, "add", "gate.py", "test_gate.py")
    git(repo, "commit", "-q", "-m", "Refuse passes with the right reason")
    return git(repo, "rev-parse", "HEAD")
