"""In-pod, compiled-in system prompt for the LangGraph write-capable
`executor` role (Phase 60 MIG-05, plan 60-04).

Deliberately a compiled-in Python string, NOT a render of the Go
`task_executor.tmpl` template: the Go template is the CLI executor's own
contract (it
directs an `EnvelopeOut` emission with `result`/`usage`/`git.headSHA`/
`artifacts` fields the model itself narrates) and would misdirect this
image's executor dispatch, whose commit and `git.headSHA`/`artifacts`
stamping is a DETERMINISTIC POST-LOOP step (`__main__.py`'s
`_handle_executor_result`, D-12/D-13) the model never touches directly.

This prompt has no per-level branching — there is exactly one executor
contract, so `render_executor_system_prompt` takes no `level` parameter.
"""

from __future__ import annotations

import ast
import os
import re
import warnings


def render_executor_system_prompt() -> str:
    """Return the LangGraph `executor` role's system prompt.

    Hand-translates `task_executor.tmpl`'s "Your job" directives into prose,
    dropping its EnvelopeOut emission bullets entirely (D-13): the commit,
    `git.headSHA`, and `artifacts` stamping happen deterministically after
    the agent loop exits, driven by the worktree's own diff — never
    something this prompt asks the model to narrate or emit.
    """
    return (
        "You are TIDE's task executor, running as a LangGraph agent. Your "
        "job is to execute the assigned task in your per-Task worktree and "
        "leave your work committable there.\n"
        "\n"
        "Your job:\n"
        "  - Read your task instructions (the prompt below).\n"
        "  - Operate inside your per-Task worktree — every file tool you "
        "call (read_file, write_file, edit_file, run_command) is confined "
        "to it.\n"
        "  - Stay inside DeclaredOutputPaths: writes outside that declared "
        "set are rejected, both by the tool-layer confinement and by a "
        "second, authoritative check the harness performs on your "
        "worktree's diff before any commit lands.\n"
        "  - Match public signatures in the task and its referenced specification, "
        "including parameter names, type annotations and return types, unless instructed otherwise. "
        "Check the declarations themselves even when the examples pass.\n"
        "  - Run tests / lints / build steps via run_command, or "
        "run_gate_command when it is offered.\n"
        "  - Stop when the task is done: once the requested change is in "
        "place and your verification passed, reply without a tool call, "
        "giving a short summary of what you changed. That reply ends your "
        "run. Do not repeat a check that already passed. The harness "
        "wall-clock and round caps fail the run; they are not a way to "
        "finish.\n"
        "\n"
        "Committing your work is NOT your job. Do not attempt to `git "
        "commit` or `git push` yourself — you have no git credentials, and "
        "the orchestrator commits your worktree's diff deterministically "
        "after you finish, under its own agent identity. Leave your "
        "changes staged in the working tree exactly as you want them "
        "committed; do not run `git commit` and do not attempt to push.\n"
    )


# Look for a short, explicitly typed Python declaration, not mere calls to
# the function. A hint can ask for another look, never decide acceptance.
_SIGNATURE = re.compile(r"(?<![\w.])([A-Za-z_]\w{0,99})\(([^()\n]{0,512})\)[ \t]*->[ \t]*(?=[\w'\"])")
_MAX_SOURCE = 64 * 1024


def annotation_reminder(instructions: str, paths: list[str]) -> str:
    """Spot omitted annotations on matching top-level functions without running the work."""
    from verifier import tools

    wanted = {}
    for match in _SIGNATURE.finditer(instructions):
        name, parameters = match.groups()
        try:
            args = ast.parse(f"def {name}({parameters}): pass").body[0].args
        except (SyntaxError, ValueError, RecursionError):
            continue
        annotated = [a.arg for a in (*args.posonlyargs, *args.args, *args.kwonlyargs) if a.annotation]
        if annotated:
            wanted[name] = annotated
        if len(wanted) >= 32:
            break
    if not wanted:
        return ""

    for path in paths[:32]:
        if not path.endswith(".py"):
            continue
        resolved = tools._resolve_in_worktree(path)
        if not resolved or not os.path.isfile(resolved):
            continue
        try:
            with open(resolved, "rb") as stream:
                source = stream.read(_MAX_SOURCE + 1)
            if len(source) > _MAX_SOURCE:
                continue
            with warnings.catch_warnings():
                warnings.simplefilter("ignore", SyntaxWarning)
                module = ast.parse(source.decode("utf-8"))
        except (OSError, SyntaxError, ValueError, RecursionError):
            continue
        for fn in module.body:
            if not isinstance(fn, (ast.FunctionDef, ast.AsyncFunctionDef)) or fn.name not in wanted:
                continue
            args = fn.args
            present = {a.arg: a.annotation for a in (*args.posonlyargs, *args.args, *args.kwonlyargs)}
            missing = [name for name in wanted[fn.name] if name in present and present[name] is None]
            if fn.returns is None:
                missing.append("return")
            if missing:
                return (f"The instructions show a typed signature for {fn.name}. Its definition omits annotations "
                        f"for {', '.join(missing[:8])}. Compare the definition with the requested interface. "
                        "Include the specified annotations unless the task says otherwise, then finish.")
    return ""
