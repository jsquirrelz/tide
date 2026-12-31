import unittest
from restore import restore, sha


class TestRecovery(unittest.TestCase):
    def test_reviewed_hunks(self):
        path = "src/store"
        patch = b"--- a/src/store\n+++ b/src/store\n@@ -1,0 +2 @@\n+lock\n@@ -2 +3 @@\n-check\n+check owner\n"
        before = b"start\ncheck\n"
        after = b"start\nlock\ncheck owner\n"
        spec = dict(path=path, hunks=2, baseSHA256=sha(before), patchSHA256=sha(patch), restoredSHA256=sha(after))
        self.assertEqual(restore(path, before, patch, spec), after)
        for change in ((path, before, patch+b"!"), (path, b"other", patch), ("other", before, patch)):
            with self.assertRaises(ValueError):
                restore(*change, spec)
        for changed in (patch + patch, patch.replace(b"-2 ", b"-3 "), patch.replace(b"-check", b"-old")):
            with self.assertRaises(ValueError):
                restore(path, before, changed, dict(spec, patchSHA256=sha(changed)))
