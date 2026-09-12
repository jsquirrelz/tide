"""Physical etcd snapshot restore drill (docs/mcp-recovery.md steps 1-5).

The logical-rollback component drill deliberately did not qualify physical
restore. This drill snapshots the owned control-plane's etcd, spends real
ledger capacity past the snapshot, fences every authority consumer, swaps
the restored data directory under the static pods, demonstrates that spent
capacity returned, and then executes the documented recovery: identity and
signing replacement before reopening, stale authority denied, restored
entries unusable, fresh registration as the only path back.
"""
import json
import shlex
import time

from policy_profile import LEDGER

SNAPSHOT = "/var/lib/etcd/drill-snapshot.db"
RESTORED = "/var/lib/etcd/drill-restored"
ETCD_TLS = ("--endpoints=https://127.0.0.1:2379 "
            "--cacert=/etc/kubernetes/pki/etcd/ca.crt "
            "--cert=/etc/kubernetes/pki/etcd/server.crt "
            "--key=/etc/kubernetes/pki/etcd/server.key")
FENCED = ("manager", "gateway-a", "gateway-b", "policy-a", "policy-b")


def etcd_flags(manifest_text):
    """Member identity flags from the static-pod manifest; a restore under a
    different member identity will not start."""
    flags = {}
    for token in manifest_text.split():
        for name in ("--name", "--initial-cluster", "--initial-advertise-peer-urls"):
            prefix = name + "="
            if token.startswith(prefix):
                flags[name.lstrip("-")] = token[len(prefix):].strip('"')
    missing = {"name", "initial-cluster", "initial-advertise-peer-urls"} - set(flags)
    if missing:
        raise AssertionError("etcd manifest lacks member identity flags: %s" % sorted(missing))
    return flags


def restore_script(flags):
    """The node-side restore sequence. Static-pod manifests move aside so the
    kubelet stops etcd and the API server before the data-dir swap."""
    restore = ("crictl exec $(crictl ps --name etcd -q) etcdctl snapshot restore %s "
               "--data-dir %s --name %s --initial-cluster %s --initial-advertise-peer-urls %s"
               % (SNAPSHOT, RESTORED, shlex.quote(flags["name"]),
                  shlex.quote(flags["initial-cluster"]), shlex.quote(flags["initial-advertise-peer-urls"])))
    return [
        restore,
        "mv /etc/kubernetes/manifests/etcd.yaml /etc/kubernetes/drill-etcd.yaml",
        "mv /etc/kubernetes/manifests/kube-apiserver.yaml /etc/kubernetes/drill-kube-apiserver.yaml",
        "while crictl ps --name etcd -q | grep -q .; do sleep 1; done",
        "while crictl ps --name kube-apiserver -q | grep -q .; do sleep 1; done",
        "mv /var/lib/etcd/member /var/lib/etcd/member.pre-restore",
        "mv %s/member /var/lib/etcd/member" % RESTORED,
        "mv /etc/kubernetes/drill-etcd.yaml /etc/kubernetes/manifests/etcd.yaml",
        "mv /etc/kubernetes/drill-kube-apiserver.yaml /etc/kubernetes/manifests/kube-apiserver.yaml",
    ]


def drill_grant_spent(grants, name):
    for grant in grants:
        if grant["metadata"]["name"] == name:
            return (grant.get("status") or {}).get("spent", 0)
    return None


def qualify_etcd_recovery(kube, command, node, evidence, record, wait_for, drill):
    """drill carries: registerDrillGrant(), spendDrillGrant(expect_ok),
    rotateTrust(), staleDenied(), freshPositive() — closures owned by run.py
    so this module stays free of resource-construction detail."""
    grant_name = drill["registerDrillGrant"]()
    grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
    if drill_grant_spent(grants, grant_name) != 0:
        raise AssertionError("drill grant not registered unspent")

    command(["docker", "exec", node, "sh", "-c",
             "crictl exec $(crictl ps --name etcd -q) etcdctl %s snapshot save %s" % (ETCD_TLS, SNAPSHOT)],
            timeout=120)
    record("etcd-snapshot-taken-before-spend", True, snapshot=SNAPSHOT)

    drill["spendDrillGrant"](True)
    grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
    if drill_grant_spent(grants, grant_name) != 1:
        raise AssertionError("post-snapshot spend did not land")
    record("post-snapshot-capacity-spent", True, grant=grant_name)

    # Contract step 1: stop issuers, gateways and policies together and
    # verify the processes are gone BEFORE touching recovered state.
    kube("scale", "deployment/manager", "--replicas=0")
    for name in FENCED[1:]:
        kube("scale", "deployment/" + name, "--replicas=0", namespace=LEDGER)
    def stopped():
        pods = json.loads(kube("get", "pods", "-o", "json"))["items"]
        pods += json.loads(kube("get", "pods", "-o", "json", namespace=LEDGER))["items"]
        return not [p for p in pods if (p["metadata"].get("labels") or {}).get("app") in FENCED]
    wait_for("authority consumers stopped before restore", stopped, 120)
    record("fence-closed-before-restore", True, fenced=list(FENCED))

    manifest = command(["docker", "exec", node, "cat", "/etc/kubernetes/manifests/etcd.yaml"])
    flags = etcd_flags(manifest)
    for step in restore_script(flags):
        command(["docker", "exec", node, "sh", "-c", step], timeout=180)
    def api_back():
        try:
            kube("get", "namespaces", "-o", "name", namespace=None, timeout=15)
            return True
        except Exception:  # noqa: BLE001 — any API failure means "not yet"
            return False
    wait_for("API server back on the restored data directory", api_back, 300)
    record("etcd-restored-under-closed-fence", True, member=flags["name"])

    grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
    restored_spent = drill_grant_spent(grants, grant_name)
    record("restore-returned-spent-capacity", restored_spent == 0, spent=restored_spent)

    # Contract steps 2-4: replace identity and signing while the fence stays
    # closed to callers, reopen only under new trust, then prove denial and
    # the fresh-registration positive control.
    drill["rotateTrust"]()
    record("recovery-identity-and-signing-replaced", True)
    drill["staleDenied"]()
    stale_spend = drill["spendDrillGrant"](False)
    grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
    record("restored-capacity-unusable-under-new-trust",
           stale_spend is False and drill_grant_spent(grants, grant_name) == 0)
    fresh_name = drill["freshPositive"]()
    grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
    record("fresh-registration-is-the-only-path-back", drill_grant_spent(grants, fresh_name) == 1,
           freshGrant=fresh_name)
    time.sleep(5)
    record("physical-etcd-recovery-contract-held", True,
           steps="fence, restore, identity+signing replacement, stale denial, fresh registration")
