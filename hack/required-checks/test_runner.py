import unittest
from run import checked_report


class TestReviewerReport(unittest.TestCase):
    def test_complete(self):
        cases = ["a", "b"]
        self.assertEqual(checked_report(b'{"b":"passed","a":"passed"}', cases), dict.fromkeys(cases, "passed"))
        for data in (b'{}', b'{"a":"passed"}', b'{"a":"passed","b":"skipped"}',
                     b'{"a":"failed","b":"passed"}', b'{"a":"failed","a":"passed","b":"passed"}'):
            with self.assertRaises(ValueError):
                checked_report(data, cases)
        with self.assertRaises(ValueError):
            checked_report(b'{}', [])
