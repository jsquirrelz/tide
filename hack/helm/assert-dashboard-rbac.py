#!/usr/bin/env python3
"""Assert the rendered dashboard RBAC is read-only AND complete.

Phase 4 plan 04-14 / T-04-D2 mitigation, extended by Phase 62-17 and
hardened by the Phase 62 review (WR-05). Resolves the audited ClusterRoles
THROUGH THE BINDING — every ClusterRoleBinding whose subject is a
"dashboard" ServiceAccount contributes its roleRef ClusterRole — and checks
two invariants against exactly those bound roles in the same run:

  - CEILING (original, T-04-D2): every `rules[].verbs[]` entry is in the
    allow-list {get, list, watch}. Stops privilege escalation — a future PR
    that widens a bound role (e.g. adds `patch` so the dashboard could write
    back annotations directly, bypassing the CLI-only mutation rule from
    DASH-05) would silently ship read-write RBAC without this check.
  - FLOOR (Phase 62-17): every (apiGroup, resource) pair in REQUIRED_RULES
    is granted at least its minimum verb set. Stops the chart silently
    drifting BEHIND the binary's read surface — the Phase 62 UAT blocker
    was exactly this: `cmd/dashboard/` gained a `batch/jobs` List (Phase
    62-11's SubtreeSpendIndex) with no corresponding chart rule. Adding a
    read to `cmd/dashboard/` means adding its (apiGroup, resource) pair to
    REQUIRED_RULES in the SAME commit.

Binding resolution (WR-05a): rules in a "dashboard"-named ClusterRole that
is NOT bound to the dashboard ServiceAccount grant nothing at runtime, so
they must not satisfy the floor — a second dashboard-named role could
otherwise carry the required pairs while the actually-bound role misses
them, reproducing the exact silent drift (green gate in CI, broken read at
runtime) this gate exists to prevent.

resourceNames handling (WR-05b): Kubernetes does not authorize `list`/
`watch` through resourceNames-scoped rules, so a rule carrying
resourceNames credits only its non-list/watch verbs toward the floor — a
PR "narrowing" the batch/jobs rule with resourceNames would otherwise pass
the gate and still break the read at runtime.

Any deviation from either invariant exits non-zero, naming every offending
pair from both classes in one run so a single invocation surfaces every
problem.

Invocation: `python3 hack/helm/assert-dashboard-rbac.py <rendered-yaml>`
Driven by the `make helm-rbac-assert` Makefile target.
"""

import sys
import yaml

ALLOWED_VERBS = {"get", "list", "watch"}

# Verbs a resourceNames-scoped rule can never grant (WR-05b): the RBAC
# authorizer evaluates list/watch as collection-level requests, which
# resourceNames cannot match.
RESOURCE_NAMES_INEFFECTIVE_VERBS = {"list", "watch"}

# REQUIRED_RULES is the FLOOR: every (apiGroup, resource) pair the dashboard
# binary reads today, mapped to its minimum required verb set. Core-group
# resources use "" as the apiGroup (matches the rendered YAML's own
# convention). Keep this in sync with cmd/dashboard/ — a new List/Get call
# against a resource not in this map means the map is now stale.
REQUIRED_RULES = {
    ("tideproject.k8s", "projects"): {"get", "list", "watch"},
    ("tideproject.k8s", "stages"): {"get", "list", "watch"},
    ("tideproject.k8s", "milestones"): {"get", "list", "watch"},
    ("tideproject.k8s", "phases"): {"get", "list", "watch"},
    ("tideproject.k8s", "plans"): {"get", "list", "watch"},
    ("tideproject.k8s", "tasks"): {"get", "list", "watch"},
    ("tideproject.k8s", "waves"): {"get", "list", "watch"},
    ("", "pods"): {"get", "list", "watch"},
    ("", "pods/log"): {"get"},
    ("", "events"): {"list"},
    ("", "secrets"): {"get"},
    ("batch", "jobs"): {"get", "list", "watch"},
}


def main() -> int:
    if len(sys.argv) != 2:
        print(f"usage: {sys.argv[0]} <rendered-chart.yaml>", file=sys.stderr)
        return 2

    with open(sys.argv[1]) as f:
        docs = [d for d in yaml.safe_load_all(f) if d]

    # 1. The dashboard ServiceAccount(s) rendered by the chart.
    dashboard_sas = {
        doc.get("metadata", {}).get("name", "")
        for doc in docs
        if doc.get("kind") == "ServiceAccount"
        and "dashboard" in doc.get("metadata", {}).get("name", "")
    }
    if not dashboard_sas:
        print("FAIL: no dashboard ServiceAccount found in rendered chart", file=sys.stderr)
        return 1

    # 2. Resolve the audited ClusterRoles THROUGH the binding (WR-05a):
    #    only a role a ClusterRoleBinding actually attaches to the dashboard
    #    ServiceAccount grants anything at runtime.
    bound_role_names = set()
    for doc in docs:
        if doc.get("kind") != "ClusterRoleBinding":
            continue
        subjects = doc.get("subjects") or []
        binds_dashboard_sa = any(
            s.get("kind") == "ServiceAccount" and s.get("name") in dashboard_sas
            for s in subjects
        )
        if not binds_dashboard_sa:
            continue
        role_ref = doc.get("roleRef", {})
        if role_ref.get("kind") == "ClusterRole":
            bound_role_names.add(role_ref.get("name", ""))
    if not bound_role_names:
        print(
            "FAIL: no ClusterRoleBinding binds the dashboard ServiceAccount "
            f"({', '.join(sorted(dashboard_sas))}) to any ClusterRole",
            file=sys.stderr,
        )
        return 1

    cluster_roles = {
        doc.get("metadata", {}).get("name", ""): doc
        for doc in docs
        if doc.get("kind") == "ClusterRole"
    }
    dangling = sorted(bound_role_names - set(cluster_roles))
    if dangling:
        print(
            "FAIL: dashboard ClusterRoleBinding references ClusterRole(s) "
            f"absent from the render: {', '.join(dangling)}",
            file=sys.stderr,
        )
        return 1

    # 3. Ceiling + floor over exactly the bound roles.
    ceiling_violations = []
    granted = {}  # (apiGroup, resource) -> set of effective verbs, across every bound rule
    for name in sorted(bound_role_names):
        for rule in cluster_roles[name].get("rules", []):
            verbs = rule.get("verbs", [])
            for verb in verbs:
                if verb not in ALLOWED_VERBS:
                    ceiling_violations.append((name, verb))
            # A resourceNames-scoped rule cannot grant list/watch (WR-05b);
            # credit only the verbs Kubernetes would actually authorize.
            effective_verbs = set(verbs)
            if rule.get("resourceNames"):
                effective_verbs -= RESOURCE_NAMES_INEFFECTIVE_VERBS
            # Expand apiGroups x resources so the floor check sees every
            # (apiGroup, resource) pair this rule actually grants, matching
            # how Kubernetes RBAC itself evaluates a rule.
            for api_group in rule.get("apiGroups", [""]):
                for resource in rule.get("resources", []):
                    granted.setdefault((api_group, resource), set()).update(effective_verbs)

    floor_violations = []
    for (api_group, resource), min_verbs in REQUIRED_RULES.items():
        have = granted.get((api_group, resource), set())
        missing = min_verbs - have
        if missing:
            floor_violations.append((api_group, resource, sorted(missing)))

    ok = True

    if ceiling_violations:
        ok = False
        print("FAIL: dashboard ClusterRole has non-read-only verbs (T-04-D2 violation):", file=sys.stderr)
        for name, verb in ceiling_violations:
            print(f"  {name}: verb={verb!r} (allowed: {sorted(ALLOWED_VERBS)})", file=sys.stderr)

    if floor_violations:
        ok = False
        print(
            "FAIL: the BOUND dashboard ClusterRole(s) "
            f"({', '.join(sorted(bound_role_names))}) are missing required read rules "
            "(chart drifted behind the binary; Phase 62-17):",
            file=sys.stderr,
        )
        for api_group, resource, missing in floor_violations:
            group_disp = api_group or "core"
            required = sorted(REQUIRED_RULES[(api_group, resource)])
            print(f"  {group_disp}/{resource}: missing verbs={missing} (required: {required})", file=sys.stderr)

    if not ok:
        return 1

    print("PASS: dashboard RBAC is read-only")
    return 0


if __name__ == "__main__":
    sys.exit(main())
