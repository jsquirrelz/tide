"""Stale registrar fencing and cold trust replacement on the combined path.

The first real dispatch completes under the original trust. The fence stops
the manager, both gateways and both policy replicas together; signing trust,
the registrar identity and the gateway-to-policy authority are then replaced,
the superseded Project is removed, and a second full shipped dispatch must
complete under only the new trust while stale credentials deny.
"""
import json
import subprocess

import yaml

from policy_profile import LEDGER

FENCED = ("manager", "gateway-a", "gateway-b", "policy-a", "policy-b")


def spent_grants(grants):
    return {g["metadata"]["name"]: (g.get("status") or {}).get("spent", 0)
            for g in grants if (g.get("status") or {}).get("spent", 0) > 0}


def begin_rotation(kube, evidence, record, wait_for):
    """Capture stale credentials, then stop issuance, signing and forwarding."""
    old_token = kube("create", "token", "manager", "--duration=15m").strip()
    grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
    settled = spent_grants(grants)
    if len(settled) != 1:
        raise AssertionError("expected exactly one settled debit before rotation")
    old_sa_uid = json.loads(kube("get", "serviceaccount", "manager", "-o", "json"))["metadata"]["uid"]
    kube("scale", "deployment/manager", "--replicas=0")
    for name in FENCED[1:]:
        kube("scale", "deployment/" + name, "--replicas=0", namespace=LEDGER)
    def stopped():
        pods = json.loads(kube("get", "pods", "-o", "json"))["items"]
        pods += json.loads(kube("get", "pods", "-o", "json", namespace=LEDGER))["items"]
        return not [p for p in pods if (p["metadata"].get("labels") or {}).get("app") in FENCED]
    wait_for("issuance, signing and forwarding stopped together", stopped, 120)
    record("trust-fence-stopped-all-authority-consumers", True, fenced=list(FENCED))
    state = {"oldToken": old_token, "settledGrants": settled, "oldServiceAccountUID": old_sa_uid}
    (evidence / "trust-before.json").write_text(json.dumps(
        {k: v for k, v in state.items() if k != "oldToken"}, indent=2))
    return state


def replace_registrar(kube, record, state):
    """Recreate the manager ServiceAccount so every stale token is invalid."""
    kube("delete", "serviceaccount", "manager")
    kube("create", "serviceaccount", "manager")
    new_uid = json.loads(kube("get", "serviceaccount", "manager", "-o", "json"))["metadata"]["uid"]
    record("registrar-identity-replaced", new_uid != state["oldServiceAccountUID"],
           previousUID=state["oldServiceAccountUID"], currentUID=new_uid)


def qualify_stale_registrar(kube, evidence, record, kubeconfig, state):
    """A fenced registrar token must not create ledger entries."""
    stale = yaml.safe_load(kubeconfig.read_text())
    stale["users"] = [{"name": "stale", "user": {"token": state["oldToken"]}}]
    for context in stale["contexts"]:
        context["context"]["user"] = "stale"
    path = evidence / "stale-registrar.kubeconfig"
    path.write_text(yaml.safe_dump(stale))
    entry = {"apiVersion": "tideproject.k8s/v1alpha3", "kind": "MCPGrant",
             "metadata": {"name": "stale-registrar-attempt", "namespace": LEDGER},
             "spec": {"issuer": "https://issuer.invalid", "snapshot": "{}", "digest": "a" * 64, "limit": 1,
                      "issuedAt": "2026-01-01T00:00:00Z", "expiresAt": "2026-01-01T00:05:00Z"}}
    manifest = evidence / "stale-registrar-attempt.json"
    manifest.write_text(json.dumps(entry))
    # Client-side validation would fail first on the fenced token's denied
    # openapi download; disable it so the create itself reaches the API and
    # returns the canonical Unauthorized denial.
    attempt = subprocess.run(["kubectl", "--kubeconfig", str(path), "create", "--validate=false", "-f", str(manifest)],
                             capture_output=True, text=True, timeout=30)
    denied = attempt.returncode != 0 and ("Unauthorized" in attempt.stderr or "401" in attempt.stderr
                                          or "provide credentials" in attempt.stderr)
    grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
    absent = all(g["metadata"]["name"] != "stale-registrar-attempt" for g in grants)
    record("stale-registrar-token-cannot-register", denied and absent, stderr=attempt.stderr[-300:])


def superseded_project_removed(kube):
    """The cascade must clear every child CRD and Job before the second round."""
    projects = json.loads(kube("get", "projects", "-o", "json"))["items"]
    if any(p["metadata"]["name"] == "combined" for p in projects):
        return False
    for kind in ("milestones", "phases", "plans", "tasks", "jobs"):
        if json.loads(kube("get", kind, "-o", "json"))["items"]:
            return False
    return True


def qualify_settled_history(kube, record, state):
    """Rotation must not disturb or re-spend the pre-rotation debit."""
    grants = json.loads(kube("get", "mcpgrants", "-o", "json", namespace=LEDGER))["items"]
    settled = spent_grants(grants)
    preserved = all(settled.get(name) == count for name, count in state["settledGrants"].items())
    fresh = {name: count for name, count in settled.items() if name not in state["settledGrants"]}
    record("post-rotation-ledger-history-and-fresh-debit", preserved and list(fresh.values()) == [1],
           preRotation=state["settledGrants"], postRotation=settled)


def round2_captures(alpha, beta):
    """Exactly one authorized forward per dispatch round, nothing to beta."""
    calls = [r for r in alpha if r["method"] == "tools/call"]
    keys = sorted(((r.get("params") or {}).get("arguments") or {}).get("key") for r in calls)
    if keys != ["combined", "combined"]:
        raise AssertionError("unexpected alpha forwards across rotation rounds: %r" % keys)
    if any(r["method"] == "tools/call" for r in beta):
        raise AssertionError("an unauthorized call reached the beta upstream")
    return True
