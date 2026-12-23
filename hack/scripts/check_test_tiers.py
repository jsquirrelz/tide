#!/usr/bin/env python3
"""Audit TEST-01/TEST-02 routing without starting any test fixtures.

Read selectors from Makefile, then partition Go's complete top-level inventory.
Unsupported recipe shapes fail closed so changes cannot silently evade the audit.
"""

import argparse
import collections
import json
import pathlib
import re
import subprocess
import sys


ROOT = pathlib.Path(__file__).resolve().parents[2]
TARGETS = (
    "test-envtest",
    "test-stage-protocol",
    "test-native-git-protocol",
    "test-financial-protocol",
    "test-controller-stage-protocol",
    "test-controller-outcome-protocol",
    "test-controller-outcome-completion",
    "test-controller-task-protocol",
    "test-controller-api",
)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def recipe(makefile, target):
    match = re.search(r"^" + re.escape(target) + r":[^\n]*\n((?:\t[^\n]*\n|\n)*)", makefile, re.M)
    require(match is not None, f"missing Makefile target: {target}")
    return match.group(1)


def selector(command, flag):
    matches = re.findall(r"-" + flag + r" '([^']+)'", command)
    require(len(re.findall(r"(?:^|\s)-" + flag + r"(?:[ =]|$)", command)) == len(matches),
            f"unsupported {flag} flag syntax")
    require(len(matches) <= 1, f"multiple {flag} selectors")
    require(not matches or re.fullmatch(r"[A-Za-z^$()|]+", matches[0]), f"unsupported {flag} regex")
    return re.compile(matches[0].replace("$$", "$")) if matches else None


def runs_selector(command):
    """The test-name selector of a go test (-run) or ginkgo CLI (-test.run) invocation."""
    plain, ginkgo = selector(command, "run"), selector(command, r"test\.run")
    require(not (plain and ginkgo), "both -run and -test.run selectors")
    return plain or ginkgo


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--makefile", type=pathlib.Path, default=ROOT / "Makefile")
    parser.add_argument("--ci", type=pathlib.Path, default=ROOT / ".github/workflows/ci.yaml")
    parser.add_argument("--inventory", type=pathlib.Path, help="reuse go test -list . -json output")
    parser.add_argument("--output", type=pathlib.Path, help="write the audited assignment inventory")
    args = parser.parse_args()
    makefile = args.makefile.read_text()
    unit = recipe(makefile, "test-only")
    commands = [line for line in unit.splitlines() if " go test " in line]
    require(len(commands) == 2, "test-only must have the package and controller-helper invocations")
    require("$$(go list ./..." in commands[0], "unit package inventory must use go list ./...")
    filters = re.findall(r"grep -v ([^ |)]+)", commands[0])
    package_filter = re.findall(r"grep -Ev '([^']+)'", commands[0])
    require(filters == ["/e2e", "/test/integration"] and len(package_filter) == 1,
            "unsupported unit package filters")
    excluded = re.compile(package_filter[0].replace("$$", "$"))
    require(selector(commands[0], "run") is None, "unit package invocation must not restrict run names")
    package_skip = selector(commands[0], "skip")
    require(package_skip is not None and package_skip.pattern == "^TestVerificationLoopAccounting",
            "unit invocation must route only native financial protocols by name")
    require("./internal/controller/..." in commands[1], "missing controller-helper unit invocation")
    require(selector(commands[1], "run") is None, "unsupported controller-helper run selector")
    unit_skip = selector(commands[1], "skip")
    require(unit_skip is not None, "missing controller-helper skip selector")

    rules = {}
    for target in TARGETS:
        body = recipe(makefile, target)
        require(body.count(" go test ") + body.count(" $(GINKGO) ") == 1,
                f"{target} must have one Go test or ginkgo CLI invocation")
        packages = re.findall(r"\./([A-Za-z0-9_/]+)/\.\.\.", body)
        require(len(packages) == 1, f"unsupported package selector in {target}")
        require("-short" not in body and "flake-attempts" not in body, f"restricted integration suite: {target}")
        rules[target] = (packages[0], runs_selector(body), selector(body, "skip"))
    api = recipe(makefile, "test-controller-api")
    require(not re.search(r"(?:ginkgo\.|--)(?:label-filter|focus|skip)", api) and selector(api, "skip") is None,
            "controller API suite must include every spec and label")
    # hack/scripts/run_int_fast.py runs make for every target in TARGETS.
    for parent in ("test-int-fast", "test-int"):
        body = recipe(makefile, parent)
        require(body.count("python3 hack/scripts/run_int_fast.py") == 1 and "$(MAKE) test-" not in body,
                f"{parent} must run every TEST-02 group through hack/scripts/run_int_fast.py")
    ci = args.ci.read_text()
    matrix = re.findall(r"^\s+target: (test-[a-z-]+)\s*$", ci, re.M)
    require(collections.Counter(matrix) == collections.Counter(TARGETS), "CI matrix must invoke every TEST-02 group exactly once")
    require("run: make ${{ matrix.target }}" in ci, "CI must execute its test-tier matrix target")

    if args.inventory:
        raw = args.inventory.read_text()
    else:
        packages = subprocess.check_output(["go", "list", "./..."], cwd=ROOT, text=True).splitlines()
        packages = [p for p in packages if "/e2e" not in p and "/test/integration" not in p]
        packages.append("./test/integration/envtest/...")
        raw = subprocess.check_output(["go", "test", "-list", ".", "-json", *packages], cwd=ROOT, text=True)
    tests = set()
    for line in raw.splitlines():
        event = json.loads(line)
        require(event.get("Action") != "fail", f"inventory failed for {event.get('Package')}")
        if event.get("Action") == "output":
            name = event.get("Output", "").strip()
            if re.fullmatch(r"(?:Test|Example|Fuzz)\w*", name):
                tests.add((event["Package"], name))
    require(tests, "empty Go test inventory")
    groups = collections.defaultdict(list)
    errors = []
    for package, name in sorted(tests):
        assignments = []
        if not any(f in package for f in filters) and not excluded.search(package) and not package_skip.search(name):
            assignments.append("unit")
        if package.endswith("/internal/controller") and not unit_skip.search(name):
            assignments.append("unit")
        for target, (path, run, skip) in rules.items():
            if (package.endswith("/" + path) or "/" + path + "/" in package) and (run is None or run.search(name)) and (skip is None or not skip.search(name)):
                assignments.append(target)
        if len(assignments) != 1:
            errors.append(f"{package}:{name}: {assignments}")
        else:
            groups[assignments[0]].append({"package": package, "test": name})
    require(not errors, "missing or duplicate assignments:\n" + "\n".join(errors[:30]))
    for group in ("unit", *TARGETS):
        require(groups[group], f"zero tests assigned to {group}")
    report = {"total": len(tests), "counts": {k: len(v) for k, v in sorted(groups.items())}, "assignments": dict(groups)}
    if args.output:
        args.output.write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps({"total": report["total"], "counts": report["counts"], "completeAndDisjoint": True}))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, subprocess.CalledProcessError) as error:
        print(f"test tier audit failed: {error}", file=sys.stderr)
        sys.exit(1)
