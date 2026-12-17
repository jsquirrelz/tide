#!/usr/bin/env python3
"""Check the shipping Stage switches and the manager permissions used during rollback."""
from itertools import product
from pathlib import Path
import json
import subprocess
import sys

import yaml


CHART = Path(__file__).resolve().parents[2] / "charts/tide"
NAMESPACE = "stage-qualification"


def render(settings, refusal=None):
    result = subprocess.run(
        ["helm", "template", "review", str(CHART), "-n", "tide-system",
         "--set", "dashboard.enabled=true", *settings],
        capture_output=True, text=True, check=False,
    )
    if refusal:
        if result.returncode == 0 or refusal not in result.stderr:
            sys.exit(f"Expected Helm refusal containing {refusal!r}")
        return
    result.check_returncode()
    return [obj for obj in yaml.safe_load_all(result.stdout) if obj]


def check_manager(objects, admit, dispatch, namespace, planning=None):
    (pod, manager), = [(spec, container) for obj in objects if obj["kind"] == "Deployment"
                       for spec in [obj["spec"]["template"]["spec"]]
                       for container in spec["containers"] if container["name"] == "manager"]
    # The runtime can resolve the image's numeric user to its private group.
    # Git must retain setgid on directories shared with clone and worker Jobs.
    security = pod.get("securityContext", {})
    container = manager.get("securityContext", {})
    if (container.get("runAsUser", security.get("runAsUser")) != 65532 or
            container.get("runAsGroup", security.get("runAsGroup")) != 1000 or
            security.get("fsGroup") != 1000):
        sys.exit("Manager must use UID 65532 and workspace primary group and fsGroup 1000")
    (dashboard, reader), = [(spec, c) for obj in objects if obj["kind"] == "Deployment"
                            for spec in [obj["spec"]["template"]["spec"]]
                            for c in spec["containers"] if c["name"] == "dashboard"]
    mount, = [v for v in reader["volumeMounts"] if v["mountPath"] == "/workspaces"]
    volume, = [v for v in dashboard["volumes"] if v["name"] == mount["name"]]
    if (dashboard.get("securityContext", {}).get("fsGroup") != 1000 or
            mount.get("readOnly") is not True or volume["persistentVolumeClaim"].get("readOnly") is not True):
        sys.exit("Dashboard must use workspace fsGroup 1000 with a read-only volume and mount")
    args = manager["args"]
    for strategy, flag in (("generateFilter", "--generate-filter-levels-json="),
                           ("tournament", "--tournament-levels-json=")):
        levels, = [json.loads(arg[len(flag):]) for arg in args if arg.startswith(flag)]
        if levels.get("stage") != (planning or {}).get(strategy):
            sys.exit(f"Unexpected Stage planning configuration for {strategy}")
        if any(levels[name]["enabled"] for name in ("plan", "phase", "milestone", "project")):
            sys.exit(f"Stage settings enabled a legacy {strategy} level")
    switches = [arg for arg in args if arg.startswith(("--stage-admission-", "--stage-dispatch-"))]
    if sorted(switches) != [f"--stage-admission-enabled={admit}", f"--stage-dispatch-enabled={dispatch}"]:
        sys.exit("Expected exactly one explicit manager flag per Stage switch")
    if namespace:
        watched = [v.get("value") for v in manager["env"] if v["name"] == "WATCH_NAMESPACE"]
        if watched != [namespace] or "--watch-namespace=$(WATCH_NAMESPACE)" not in args:
            sys.exit("Stage switches require the configured watch namespace")

    # Check the manager's bound ClusterRoles. The leader-election Role in
    # tide-system cannot grant Lease access in the watched namespace.
    roles = {obj["roleRef"]["name"] for obj in objects if obj["kind"] == "ClusterRoleBinding"
             and any(s["kind"] == "ServiceAccount" and s["name"] == pod["serviceAccountName"]
                     and s.get("namespace") == "tide-system" for s in obj.get("subjects", []))}
    grants = {(group, resource, verb) for obj in objects
              if obj["kind"] == "ClusterRole" and obj["metadata"]["name"] in roles
              for rule in obj["rules"] if not rule.get("resourceNames")
              for group, resource, verb in product(rule.get("apiGroups", []), rule.get("resources", []), rule["verbs"])}
    for group, resources, verbs in [
        ("tideproject.k8s", ["projects", "stages", "tasks"], ["get", "list", "watch", "create", "update", "patch"]),
        ("tideproject.k8s", ["projects/status", "stages/status", "tasks/status"], ["get", "update", "patch"]),
        ("coordination.k8s.io", ["leases"], ["get", "create", "update"]),
        ("batch", ["jobs"], ["get", "list", "watch", "create", "delete"]),
        ("", ["pods"], ["get", "list", "watch"]),
    ]:
        for resource, verb in product(resources, verbs):
            if (group, resource, verb) not in grants:
                sys.exit(f"Missing manager permission {verb} {group}/{resource}")


if __name__ == "__main__":
    check_manager(render([]), "false", "false", None)
    for admission, dispatch in product(("false", "true"), repeat=2):
        flags = ["--set", f"stageAdmissionEnabled={admission},stageDispatchEnabled={dispatch}"]
        if "true" in (admission, dispatch):
            render(flags, "Stage runtime requires controllerManager.manager.env.watchNamespace")
        scoped = flags + ["--set", f"controllerManager.manager.env.watchNamespace={NAMESPACE}"]
        check_manager(render(scoped), admission, dispatch, NAMESPACE)
    planning = {
        "generateFilter": {"enabled": True, "n": 3},
        "tournament": {"enabled": True, "n": 2, "panel": {
            "k": 2, "seats": [{"model": "one"}, {"model": "two"}],
            "reduce": {"strategy": "dominance", "minSuccess": 1},
        }},
    }
    settings = []
    for strategy, config in planning.items():
        settings.extend(["--set-json", f"subagent.{strategy}.levels.stage={json.dumps(config)}"])
    check_manager(render(settings), "false", "false", None, planning)
    print("Stage defaults, four scoped switch combinations, namespace refusals, planner settings and manager RBAC passed")
