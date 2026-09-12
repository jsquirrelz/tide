import unittest

from trust_recovery import round2_captures, spent_grants


def grant(name, spent=0):
    return {"metadata": {"name": name}, "status": {"spent": spent}}


def forward(key, mode="alpha"):
    return {"mode": mode, "method": "tools/call", "params": {"name": "read", "arguments": {"key": key}}}


class SpentGrantsTests(unittest.TestCase):
    def test_only_debited_entries_are_snapshotted(self):
        grants = [grant("settled", 1), grant("candidate"), grant("double", 2)]
        self.assertEqual(spent_grants(grants), {"settled": 1, "double": 2})

    def test_missing_status_counts_as_unspent(self):
        self.assertEqual(spent_grants([{"metadata": {"name": "raw"}}]), {})


class Round2CaptureTests(unittest.TestCase):
    def test_exactly_one_forward_per_round_passes(self):
        self.assertTrue(round2_captures([forward("combined"), forward("combined"),
                                         {"method": "initialize", "mode": "alpha"}], []))

    def test_missing_or_extra_round_forward_raises(self):
        with self.assertRaises(AssertionError):
            round2_captures([forward("combined")], [])
        with self.assertRaises(AssertionError):
            round2_captures([forward("combined")] * 3, [])

    def test_any_beta_call_raises(self):
        with self.assertRaises(AssertionError):
            round2_captures([forward("combined"), forward("combined")], [forward("combined", mode="beta")])


if __name__ == "__main__":
    unittest.main()
