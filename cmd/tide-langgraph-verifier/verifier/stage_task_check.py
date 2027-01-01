"""Exact-checkpoint evidence captured by the independent native verifier.

No model tool can author this record. The manager still authenticates the
stopped Job and its input, settles usage and publishes acceptance separately.
"""

from __future__ import annotations

import hashlib
import json
import os
import re
import subprocess
from dataclasses import dataclass
from pathlib import PurePosixPath
from typing import Any

from .envelope import EnvelopeIn
from .failures import TRANSPORT_ERRORS
from .run_budget import DeadlineReached

COMMIT = re.compile(r"[a-f0-9]{40}\Z")
DIGEST = re.compile(r"[a-f0-9]{64}\Z")
CHECK_ID = re.compile(r"tide-stage-check-[a-f0-9]{40}\Z")
EXECUTOR_ID = re.compile(r"tide-stage-task-[a-f0-9]{40}\Z")


class CheckError(Exception):
    """Missing or conflicting independent check evidence, always fail closed."""


def _text(value: Any, limit: int) -> bool:
    return isinstance(value, str) and bool(value.strip()) and "\0" not in value and len(value.encode("utf-8")) <= limit


def _shown(values: list[str], limit: int = 4) -> str:
    # Model-authored IDs reach termination messages: escape and bound them.
    shown = [json.dumps(value[:64]) for value in values[:limit]]
    shown = [item if len(item) <= 72 else item[:68] + '..."' for item in shown]
    if len(values) > limit:
        shown.append(f"+{len(values) - limit} more")
    return "[" + ", ".join(shown) + "]"


def _duplicates(values: list[str]) -> list[str]:
    return list(dict.fromkeys(value for n, value in enumerate(values) if value in values[:n]))


def _git(worktree: str, *args: str, limit: int = 65536) -> bytes:
    env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}
    env.update(GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1", GIT_NO_REPLACE_OBJECTS="1")
    try:
        result = subprocess.run(
            ["git", "--literal-pathspecs", "-C", worktree, "-c", f"safe.directory={worktree}", *args],
            capture_output=True, check=False, timeout=30, env=env,
        )
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise CheckError("checkpoint Git read failed") from exc
    if result.returncode != 0 or len(result.stdout) > limit or len(result.stderr) > 65536:
        raise CheckError("checkpoint Git read failed or exceeded limit")
    return result.stdout


def _artifacts(worktree: str, checkpoint: str, paths: list[str], limit: int = 2 * 1024 * 1024) -> list[dict[str, str]]:
    artifacts = []
    for path in paths:
        entry = _git(worktree, "ls-tree", "-z", "--full-tree", checkpoint, "--", path)
        entries = entry.rstrip(b"\0").split(b"\0")
        if len(entries) != 1 or b"\t" not in entries[0]:
            raise CheckError("required artifact is missing or is not a regular committed file")
        metadata, actual_path = entries[0].split(b"\t", 1)
        fields = metadata.split(b" ")
        if len(fields) != 3 or fields[0] not in (b"100644", b"100755") or fields[1] != b"blob" or actual_path != path.encode("utf-8"):
            raise CheckError("required artifact is not a regular committed file")
        blob = fields[2].decode("ascii")
        size = int(_git(worktree, "cat-file", "-s", blob))
        if size > limit:
            raise CheckError("required artifact exceeded limit")
        data = _git(worktree, "cat-file", "blob", blob, limit=limit)
        if len(data) != size:
            raise CheckError("required artifact size changed")
        artifacts.append({"path": path, "sha256": hashlib.sha256(data).hexdigest()})
    return artifacts


# The end of a failed command's output holds the reason. Whoever repairs the work gets
# no other copy of it (pkg/dispatch.StageTaskCommandResult).
OUTPUT_TAIL_BYTES = 2048


def command_result(command: str, code: int, output: str) -> dict[str, Any]:
    result: dict[str, Any] = {"command": command, "exitCode": code}
    if code and (tail := output.encode(errors="ignore")[-OUTPUT_TAIL_BYTES:].decode(errors="ignore").strip()):
        result["outputTail"] = tail
    return result


def bound_result(entry: tuple[str, int, str], check_id: str, commit: str, ordinal: int) -> dict[str, Any]:
    """Bind the exact redacted invocation, including two identical commands at different positions."""
    command, code, output = entry
    result = command_result(*entry)
    digest = hashlib.sha256(command.encode()).hexdigest()
    output_digest = hashlib.sha256(output.encode()).hexdigest()
    tail_digest = hashlib.sha256(result.get("outputTail", "").encode()).hexdigest()
    receipt = f"{check_id}/{commit}/{ordinal}/{digest}/{code}/{output_digest}/{tail_digest}"
    result.update(ordinal=ordinal, outputSHA256=output_digest, receiptSHA256=hashlib.sha256(receipt.encode()).hexdigest())
    return result


def invocation_identity(entry: tuple[str, int, str], attempt: str, checkpoint: str, ordinal: int) -> tuple[str, str]:
    """The command and exit are machine facts. Bind the final receipt before any model reads it."""
    record = bound_result(entry, attempt, checkpoint, ordinal)
    digest = hashlib.sha256(entry[0].encode()).hexdigest()
    return f"gate {ordinal} command_sha256={digest} exit={entry[1]}", "receipt=" + record["receiptSHA256"]


@dataclass
class TaskCheck:
    context: dict[str, Any]
    worktree: str
    job_uid: str
    checkpoint: str
    commands: list[str]
    paths: list[str]
    artifacts: list[dict[str, str]]

    def validate_checkpoint(self) -> None:
        if _git(self.worktree, "rev-parse", "HEAD").decode().strip() != self.checkpoint:
            raise CheckError("checkpoint changed during verification")
        if _git(self.worktree, "rev-parse", "--symbolic-full-name", "HEAD").strip() != b"HEAD":
            raise CheckError("checkpoint checkout must be detached")
        if _git(self.worktree, "status", "--porcelain=v1", "--untracked-files=all", "--ignored=matching"):
            raise CheckError("checkpoint checkout contains uncommitted or ignored content")
        ref = "refs/tide/task-checkpoints/" + self.context["id"]
        if _git(self.worktree, "rev-parse", "--verify", ref).decode().strip() != self.checkpoint:
            raise CheckError("retained checkpoint identity changed")
        base, candidate = self.context["baseCommit"], self.context["candidateCommit"]
        if base == candidate:
            if self.checkpoint != base:
                raise CheckError("checkpoint differs from exact no-change inputs")
        elif _git(self.worktree, "show", "-s", "--format=%P", self.checkpoint).decode().strip() != base + " " + candidate:
            raise CheckError("checkpoint does not retain the exact integration parents")

    def transport_failure(self, error: BaseException) -> dict[str, Any] | None:
        # Provider SDKs can wrap the network exception. Never classify by
        # matching model output, exception messages or a generic tool failure.
        # The credential relay aborts its connection when its upstream round
        # trip fails, which reaches the worker as a remote protocol error. A
        # request that the check's own time cut off judged nothing either.
        for _ in range(8):
            if isinstance(error, (*TRANSPORT_ERRORS, DeadlineReached)):
                self.validate_checkpoint()
                return dict(self.context, jobUID=self.job_uid, checkedCommit=self.checkpoint,
                            infrastructureFailure="inference_transport", commands=[], artifacts=[])
            if error.__cause__ is None:
                break
            error = error.__cause__
        return None

    def stopped(self) -> dict[str, Any]:
        """The receipt of a check that ended itself without a verdict. It judged nothing, so
        the work is not at fault and the controller may check it once more."""
        self.validate_checkpoint()
        return dict(self.context, jobUID=self.job_uid, checkedCommit=self.checkpoint,
                    infrastructureFailure="checker_stopped", commands=[], artifacts=[])

    def finish(self, commands: list[tuple[str, int, str]], gate: list[tuple[str, int, str]], requirements: list[dict[str, Any]]) -> dict[str, Any]:
        self.validate_checkpoint()
        if _artifacts(self.worktree, self.checkpoint, self.paths) != self.artifacts:
            raise CheckError("committed artifact evidence changed")
        if [entry[0] for entry in commands] != self.commands:
            raise CheckError("command evidence does not cover the exact contract")
        result = dict(self.context)
        result.update(
            jobUID=self.job_uid, checkedCommit=self.checkpoint,
            commands=[command_result(*entry) for entry in commands],
            artifacts=self.artifacts, requirements=requirements,
        )
        if "integrationGate" in self.context:
            if len(gate) != 1 or gate[0][0] != self.context["integrationGate"]:
                raise CheckError("integration gate evidence is missing")
            result["integrationGateResult"] = command_result(*gate[0])
        elif gate:
            raise CheckError("undeclared integration gate evidence")
        if "commandDigests" in self.context:
            result["commands"] = [bound_result(entry, self.context["id"], self.checkpoint, n)
                                  for n, entry in enumerate(commands, 1)]
            if gate:
                result["integrationGateResult"] = bound_result(gate[0], self.context["id"], self.checkpoint, len(commands) + 1)
        return result


def begin(env: EnvelopeIn, worktree: str) -> TaskCheck | None:
    if "stageTaskCheck" not in env.raw:
        return None
    context = env.raw["stageTaskCheck"]
    required = {"version", "id", "executorID", "executorJobUID", "inputDigest", "baseCommit", "candidateCommit"}
    if not isinstance(context, dict) or not required <= context.keys() or context.keys() - required - {"integrationGate", "criteria", "commandDigests"}:
        raise CheckError("invalid Stage Task check context")
    if type(context["version"]) is not int or context["version"] != 1 or env.role != "verifier" or env.level != "task" or env.rung:
        raise CheckError("invalid Stage Task check role or version")
    for key, pattern in (("id", CHECK_ID), ("executorID", EXECUTOR_ID), ("inputDigest", DIGEST), ("baseCommit", COMMIT), ("candidateCommit", COMMIT)):
        if not isinstance(context[key], str) or not pattern.fullmatch(context[key]):
            raise CheckError("invalid Stage Task check identity or commit")
    job_uid = os.environ.get("TIDE_CHECK_JOB_UID", "")
    if not _text(job_uid, 128) or not _text(context["executorJobUID"], 128) or job_uid == context["executorJobUID"]:
        raise CheckError("Stage Task check requires a distinct Job incarnation")
    if env.raw.get("attemptID") != context["id"] or env.raw.get("loopRunID") != env.task_uid or not _text(env.task_uid, 128):
        raise CheckError("Stage Task check envelope identity changed")
    if "integrationGate" in context and not _text(context["integrationGate"], 4096):
        raise CheckError("invalid Stage Task integration gate")
    criteria = context.get("criteria", [])
    if not isinstance(criteria, list) or len(criteria) > 32 or any(
            not isinstance(item, dict) or item.keys() != {"id", "description"} or not _text(item["id"], 64) or not _text(item["description"], 4096) for item in criteria):
        raise CheckError("invalid Stage Task check criteria")
    verify = env.verify
    if not isinstance(verify, dict):
        raise CheckError("Stage Task check requires a verification contract")
    commands, paths = verify.get("commands"), verify.get("requiredArtifacts", [])
    if not isinstance(commands, list) or not 1 <= len(commands) <= 17 or any(not _text(cmd, 4096) for cmd in commands):
        raise CheckError("Stage Task check requires bounded nonempty commands")
    if "commandDigests" in context:
        if context["commandDigests"] != [hashlib.sha256(cmd.encode()).hexdigest() for cmd in commands]:
            raise CheckError("declared command inventory differs from retained independent check")
    if not isinstance(paths, list) or len(paths) > 64:
        raise CheckError("invalid Stage Task artifact contract")
    for path in paths:
        if not _text(path, 4096) or PurePosixPath(path).is_absolute() or any(part in ("", ".", "..") for part in path.split("/")) or "\\" in path:
            raise CheckError("invalid Stage Task artifact path")
    if len(set(paths)) != len(paths):
        raise CheckError("duplicate Stage Task artifact paths")
    checkpoint = _git(worktree, "rev-parse", "HEAD").decode().strip()
    if not COMMIT.fullmatch(checkpoint):
        raise CheckError("invalid Stage Task checkpoint")
    check = TaskCheck(dict(context), worktree, job_uid, checkpoint, list(commands), list(paths), [])
    check.validate_checkpoint()
    check.artifacts = _artifacts(worktree, checkpoint, paths)
    return check
