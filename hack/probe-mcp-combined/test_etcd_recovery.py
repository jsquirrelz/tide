import unittest

from etcd_recovery import RESTORED, SNAPSHOT, drill_grant_spent, etcd_flags, restore_script

MANIFEST = """
spec:
  containers:
  - command:
    - etcd
    - --name=drill-control-plane
    - --initial-cluster=drill-control-plane=https://10.0.0.1:2380
    - --initial-advertise-peer-urls=https://10.0.0.1:2380
    - --data-dir=/var/lib/etcd
"""


class EtcdFlagTests(unittest.TestCase):
    def test_member_identity_flags_extracted(self):
        flags = etcd_flags(MANIFEST)
        self.assertEqual(flags["name"], "drill-control-plane")
        self.assertEqual(flags["initial-cluster"], "drill-control-plane=https://10.0.0.1:2380")
        self.assertEqual(flags["initial-advertise-peer-urls"], "https://10.0.0.1:2380")

    def test_missing_identity_flag_raises(self):
        with self.assertRaises(AssertionError):
            etcd_flags(MANIFEST.replace("--name=drill-control-plane\n    - ", ""))


class RestoreScriptTests(unittest.TestCase):
    def test_restore_precedes_stop_and_swap_precedes_restart(self):
        steps = restore_script(etcd_flags(MANIFEST))
        joined = "\n".join(steps)
        self.assertIn(SNAPSHOT, steps[0])
        self.assertIn(RESTORED, steps[0])
        self.assertIn("--name drill-control-plane", steps[0])
        self.assertLess(joined.index("snapshot restore"), joined.index("mv /etc/kubernetes/manifests/etcd.yaml"))
        self.assertLess(joined.index("member.pre-restore"), joined.index("drill-etcd.yaml /etc/kubernetes/manifests"))
        self.assertIn("while crictl ps --name etcd -q", joined)
        self.assertIn("while crictl ps --name kube-apiserver -q", joined)


class DrillGrantTests(unittest.TestCase):
    def test_spent_lookup(self):
        grants = [{"metadata": {"name": "a"}, "status": {"spent": 1}}, {"metadata": {"name": "b"}}]
        self.assertEqual(drill_grant_spent(grants, "a"), 1)
        self.assertEqual(drill_grant_spent(grants, "b"), 0)
        self.assertIsNone(drill_grant_spent(grants, "missing"))


if __name__ == "__main__":
    unittest.main()
