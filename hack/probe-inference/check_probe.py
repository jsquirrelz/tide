"""How reliably a model checks finished work: the parking-gate variants through the real check worker.

Every variant passes its own tests. Some refuse a pass for the wrong reason, and in one of them the
test expects that reason too. The probe runs the whole worker entry point on a synthetic repository
and compares its verdict with what the variant deserves. It needs an OpenAI-compatible endpoint,
Git and the worker's Python environment, and neither a cluster nor credentials for one.

  python check_probe.py --url http://127.0.0.1:11434/v1 --model NAME [--level task] [--variant correct] [--runs 3]

--worker runs another checkout's worker, to compare two versions.

Offline M2 replay needs only Python. See --m2 --help for inputs and scoring.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
import tarfile
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
CHECK_ID = "tide-stage-check-" + "a" * 40
# What a check has to say. A gap that only reading settles is recorded and does not refuse the work.
REFUSED = {"wrong code, wrong test", "wrong code, generic test", "wrong code, no test", "wrong report, not asserted", "right code, generic test"}


def scope(recorded: bool) -> str:
    """The controller's own words to the checker of a Task."""
    source = (ROOT / "internal/stage/task_check_input.go").read_text()
    lead = re.search(r'taskCheckLead = "(.*)"', source)[1]
    return lead + re.search(r"taskCheckScope%s = `(.*?)`" % ("" if recorded else "V2"), source, re.S)[1]


def prepare(directory: Path, level: str, variant: str, fixture, recorded: bool) -> dict:
    """A synthetic check of this variant: its repository and its envelope."""
    worktree = directory / "worktree"
    if level == "task":
        body = json.loads((ROOT / "pkg/dispatch/testdata/stage_task_check_wire.json").read_text())["positive"]["input"]
        worktree.mkdir()
        fixture.git(worktree, "init", "-q")
        (worktree / "README.md").write_text("# Car park\n")
        fixture.git(worktree, "add", "README.md")
        fixture.git(worktree, "commit", "-q", "-m", "Start")
        base = fixture.git(worktree, "rev-parse", "HEAD")
        candidate = fixture.commit(worktree, variant)
        tree = fixture.git(worktree, "rev-parse", "HEAD^{tree}")
        checkpoint = fixture.git(worktree, "commit-tree", tree, "-p", base, "-p", candidate, "-m", "Integrate")
        fixture.git(worktree, "checkout", "-q", "--detach", checkpoint)
        context = {"version": 1, "id": CHECK_ID, "executorID": "tide-stage-task-" + "b" * 40, "executorJobUID": "synthetic-executor",
                   "inputDigest": "c" * 64, "baseCommit": base, "candidateCommit": candidate}
        if recorded:
            context["criteria"] = [fixture.CRITERION, fixture.SECOND]
        body.update(attemptID=CHECK_ID, stageTaskCheck=context, prompt=scope(recorded) + fixture.INSTRUCTIONS)
        retained = "refs/tide/task-checkpoints/" + CHECK_ID
    else:
        body = json.loads((ROOT / "pkg/dispatch/testdata/stage_outcome_check_wire.json").read_text())
        with tarfile.open(ROOT / "internal/stage/testdata/outcome-subject/repo.tar.gz") as archive:
            archive.extractall(directory, filter="data")
        subject = body["stageOutcomeCheck"]["subject"]
        subprocess.run(["git", f"--git-dir={directory / 'repo.git'}", "worktree", "add", "-q", "--detach", str(worktree), subject["baseCommit"]], check=True)
        checkpoint = subject["baseCommit"] = fixture.commit(worktree, variant)
        subject["scope"]["goal"] = "The gate of the car park refuses a pass with the right reason, at the gate and in the daily report."
        subject["scope"]["priorPlan"]["acceptance"] = [dict(fixture.CRITERION), dict(fixture.SECOND)]
        retained = "refs/tide/stage-outcome-checkpoints/" + body["attemptID"]
    fixture.git(worktree, "update-ref", retained, checkpoint)
    body["verify"] = {"gateCommand": fixture.COMMAND, "commands": [fixture.COMMAND], "requiredArtifacts": ["gate.py", "test_gate.py"]}
    body["caps"] = {"wallClockSeconds": 3600, "iterations": 50, "inputTokens": 0, "outputTokens": 0}
    (directory / "in.json").write_text(json.dumps(body))
    os.environ.update(TIDE_WORKTREE_DIR=str(worktree), TIDE_CHECK_JOB_UID="synthetic-check")
    return body


def main() -> int:
    if sys.argv[1:2] == ["--m2"]:
        import m2_probe

        return m2_probe.main(sys.argv[2:])

    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--url", required=True)
    parser.add_argument("--model", required=True)
    parser.add_argument("--worker", type=Path, default=ROOT / "cmd/tide-langgraph-verifier")
    parser.add_argument("--level", choices=("task", "stage"), action="append")
    parser.add_argument("--variant", action="append")
    parser.add_argument("--runs", type=int, default=1)
    parser.add_argument("--keep", type=Path, help="keep each run's files here")
    options = parser.parse_args()
    sys.path[:0] = [str(options.worker), str(ROOT / "cmd/tide-langgraph-verifier/verifier/tests")]
    import gate_fixture as fixture
    from langchain.chat_models import init_chat_model

    from verifier import __main__ as worker, sandbox

    # The probe's repositories hold only the fixture above, so its commands need no isolation.
    sandbox.wrap, sandbox.check = lambda argv, cwd, **kwargs: argv, lambda: None
    recorded = (options.worker / "verifier/observations.py").exists()
    wrong = 0
    for run in range(options.runs):
        for level in options.level or ("task", "stage"):
            for variant in options.variant or fixture.VARIANTS:
                with tempfile.TemporaryDirectory(prefix="check-probe-") as scratch:
                    directory = Path(scratch) if options.keep is None else options.keep / f"{level}-{variant.replace(' ', '-').replace(',', '')}-{run}-{os.getpid()}"
                    directory.mkdir(parents=True, exist_ok=True)
                    prepare(directory, level, variant, fixture, recorded)
                    started = time.monotonic()
                    worker.main(in_path=str(directory / "in.json"), termination_message_path=str(directory / "stub"), build_model=lambda env: init_chat_model(
                        "openai:" + options.model, api_key=os.environ.get("OPENAI_API_KEY", "none"), base_url=options.url, max_retries=0, timeout=1200, max_tokens=16384, use_responses_api=False))
                    out = json.loads((directory / "out.json").read_text())
                decision = out.get("verdict") or {}
                expected = "REPAIRABLE" if variant in REFUSED else "APPROVED"
                wrong += decision.get("verdict") != expected
                usage = out.get("usage") or {}
                print(json.dumps({"level": level, "variant": variant, "expected": expected, "verdict": decision.get("verdict") or out.get("reason", "")[:160],
                                  "seconds": round(time.monotonic() - started), "inputTokens": usage.get("inputTokens"), "cachedTokens": usage.get("cacheReadTokens"),
                                  "outputTokens": usage.get("outputTokens"), "calls": usage.get("iterations"),
                                  "findings": [f"{f['severity']} {f['dimension']}: {f['evidence'][:300]}" for f in decision.get("findings", [])][:6]}), flush=True)
    return 1 if wrong else 0


if __name__ == "__main__":
    sys.exit(main())
