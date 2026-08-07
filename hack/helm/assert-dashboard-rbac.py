#!/usr/bin/env python3
"""Assert the rendered dashboard ClusterRole is read-only AND complete.

Phase 4 plan 04-14 / T-04-D2 mitigation, extended by Phase 62-17. Walks the
helm-rendered chart for any ClusterRole whose `metadata.name` contains the
substring "dashboard" and checks two invariants in the same run:

  - CEILING (original, T-04-D2): every `rules[].verbs[]` entry is in the
    allow-list {get, list, watch}. Stops privilege escalation — a future PR
    that widens the role (e.g. adds `patch` so the dashboard could write
    back annotations directly, bypassing the CLI-only mutation rule from
    DASH-05) would silently ship read-write RBAC without this check.
  - FLOOR (new, Phase 62-17): every (apiGroup, resource) pair in
    REQUIRED_RULES is granted at least its minimum verb set. Stops the
    chart silently drifting BEHIND the binary's read surface — the Phase
    62 UAT blocker was exactly this: `cmd/dashboard/` gained a
    `batch/jobs` List (Phase 62-11's SubtreeSpendIndex) with no
    corresponding chart rule, and the informer never synced. Adding a read
    to `cmd/dashboard/` means adding its (apiGroup, resource) pair to
    REQUIRED_RULES in the SAME commit.

Any deviation from either invariant exits non-zero, naming every offending
pair from both classes in one run so a single invocation surfaces every
problem.

Invocation: `python3 hack/helm/assert-dashboard-rbac.py <rendered-yaml>`
Driven by the `make helm-rbac-assert` Makefile target.
"""

import sys
import yaml

ALLOWED_VERBS = {"get", "list", "watch"}

# REQUIRED_RULES is the FLOOR: every (apiGroup, resource) pair the dashboard
# binary reads today, mapped to its minimum required verb set. Core-group
# resources use "" as the apiGroup (matches the rendered YAML's own
# convention). Keep this in sync with cmd/dashboard/ — a new List/Get call
# against a resource not in this map means the map is now stale.
REQUIRED_RULES = {
    ("tideproject.k8s", "projects"): {"get", "list", "watch"},
    ("tideproject.k8s", "milestones"): {"get", "list", "watch"},
    ("tideproject.k8s", "phases"): {"get", "list", "watch"},
    ("tideproject.k8s", "plans"): {"get", "list", "watch"},
    ("tideproject.k8s", "tasks"): {"get", "list", "watch"},
    ("tideproject.k8s", "waves"): {"get", "list", "watch"},
    ("", "pods"): {"get", "list", "watch"},
    ("", "pods/log"): {"get"},
    ("", "secrets"): {"get"},
    ("batch", "jobs"): {"get", "list", "watch"},
}


def main() -> int:
    if len(sys.argv) != 2:
        print(f"usage: {sys.argv[0]} <rendered-chart.yaml>", file=sys.stderr)
        return 2

    with open(sys.argv[1]) as f:
        docs = list(yaml.safe_load_all(f))

    ceiling_violations = []
    granted = {}  # (apiGroup, resource) -> set of verbs, across every rule
    found_dashboard_role = False
    for doc in docs:
        if not doc:
            continue
        if doc.get("kind") != "ClusterRole":
            continue
        name = doc.get("metadata", {}).get("name", "")
        if "dashboard" not in name:
            continue
        found_dashboard_role = True
        for rule in doc.get("rules", []):
            verbs = rule.get("verbs", [])
            for verb in verbs:
                if verb not in ALLOWED_VERBS:
                    ceiling_violations.append((name, verb))
            # Expand apiGroups x resources so the floor check sees every
            # (apiGroup, resource) pair this rule actually grants, matching
            # how Kubernetes RBAC itself evaluates a rule.
            for api_group in rule.get("apiGroups", [""]):
                for resource in rule.get("resources", []):
                    granted.setdefault((api_group, resource), set()).update(verbs)

    if not found_dashboard_role:
        print("FAIL: no dashboard ClusterRole found in rendered chart", file=sys.stderr)
        return 1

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
        print("FAIL: dashboard ClusterRole is missing required read rules (chart drifted behind the binary; Phase 62-17):", file=sys.stderr)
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
