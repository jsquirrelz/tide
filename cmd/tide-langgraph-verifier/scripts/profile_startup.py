"""Reproducible CPU profile of one worker dispatch, from interpreter start to
the first model request, against a local stub chat endpoint.

Runs the production entrypoint (verifier.__main__.main) in a fresh
interpreter per sample with the provider SDK pointed at a stub HTTP server on
127.0.0.1, so no credential, credential proxy, cluster or network is needed.
Bubblewrap is stubbed out the same way the unit suite does it; nothing else
is patched.

Reports cumulative process CPU (user+system, every thread) at each phase
boundary, the median over --runs samples:

  imports        interpreter start through "import verifier.__main__"
  pre-model      envelope, role gate, worktree and check steps (and the
                 provider prewarm thread running beside them)
  model          _build_default_model (init_chat_model and the SDK client)
  agent          build_agent_for_role (tool schemas, graph compilation)
  first-request  invoke until the first socket connect to the stub
  total          the whole process, including the reply and terminal writes

--importtime appends the heaviest imports (python -X importtime, cumulative)
and --cprofile the heaviest functions on the main thread.

  python scripts/profile_startup.py --role executor --vendor openai --runs 5

--package-root profiles another checkout of this directory against the same
interpreter, for before/after comparisons:

  git archive BASE cmd/tide-langgraph-verifier | tar -x -C /tmp/base
  python scripts/profile_startup.py --package-root /tmp/base/cmd/tide-langgraph-verifier
"""
from __future__ import annotations

import argparse
import functools
import json
import os
import statistics
import subprocess
import sys
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

PACKAGE_ROOT = Path(__file__).resolve().parents[1]
PHASES = ("imports", "pre-model", "model", "agent", "first-request", "total")

# The child records process CPU at each boundary. The first-request mark comes
# from the socket.connect audit event, so it needs no HTTP-library patch.
CHILD = r'''
import json, os, sys, time
marks = {}
out = os.environ["PROFILE_MARKS"]
port = int(os.environ["PROFILE_STUB_PORT"])
def mark(name):
    marks.setdefault(name, time.process_time())
def audit(event, args):
    if event == "socket.connect" and "first-request" not in marks:
        address = args[1]
        if isinstance(address, tuple) and address[1:2] == (port,):
            mark("first-request")
sys.addaudithook(audit)
profiler = None
if os.environ.get("PROFILE_CPROFILE"):
    import cProfile
    profiler = cProfile.Profile()
    profiler.enable()
import verifier.__main__ as entry
mark("imports")
from verifier import agent, sandbox
sandbox.check = lambda: None
sandbox.wrap = lambda argv, cwd, **kwargs: argv
build_model, build_agent = entry._build_default_model, agent.build_agent_for_role
def timed_model(env):
    mark("pre-model")
    try:
        return build_model(env)
    finally:
        mark("model")
def timed_agent(*args, **kwargs):
    try:
        return build_agent(*args, **kwargs)
    finally:
        mark("agent")
entry._build_default_model, agent.build_agent_for_role = timed_model, timed_agent
code = entry.main([])
mark("total")
if profiler is not None:
    profiler.disable()
    profiler.dump_stats(os.environ["PROFILE_CPROFILE"])
with open(out, "w") as f:
    json.dump({"marks": marks, "exit": code, "modules": sorted(sys.modules)}, f)
entry._exit(code)
'''


def _reply(vendor: str) -> dict:
    if vendor == "anthropic":
        return {"id": "msg_stub", "type": "message", "role": "assistant", "model": "stub",
                "content": [{"type": "text", "text": "done"}], "stop_reason": "end_turn",
                "stop_sequence": None, "usage": {"input_tokens": 8, "output_tokens": 2}}
    return {"id": "stub", "object": "chat.completion", "created": 1, "model": "stub",
            "choices": [{"index": 0, "message": {"role": "assistant", "content": "done"}, "finish_reason": "stop"}],
            "usage": {"prompt_tokens": 8, "completion_tokens": 2, "total_tokens": 10}}


def _stub_server(vendor: str) -> ThreadingHTTPServer:
    body = json.dumps(_reply(vendor)).encode()

    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):  # noqa: N802 — http.server's handler name
            self.rfile.read(int(self.headers.get("Content-Length", 0)))
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *args):
            pass

    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server


def _git(cwd: Path, *args: str) -> None:
    subprocess.run(["git", "-C", str(cwd), *args], check=True, capture_output=True)


def _workspace(root: Path, role: str, vendor: str) -> Path:
    worktree = root / "worktree"
    worktree.mkdir()
    _git(worktree, "init", "-q")
    _git(worktree, "config", "user.name", "profile")
    _git(worktree, "config", "user.email", "profile@example.invalid")
    (worktree / "README.md").write_text("profile fixture\n")
    _git(worktree, "add", "README.md")
    _git(worktree, "commit", "-q", "-m", "initial")
    _git(worktree, "branch", "tide/run-base")
    model = "claude-sonnet-4-6" if vendor == "anthropic" else "gpt-4.1"
    envelope = {
        "apiVersion": "dispatch.tideproject.k8s/v1alpha1", "kind": "TaskEnvelopeIn",
        "taskUID": "00000000-0000-0000-0000-000000000001", "role": role,
        "level": "stage" if role == "planner" else "task", "branch": "tide/run-base",
        "prompt": "Profile the dispatch startup.", "filesTouched": [], "declaredOutputPaths": [],
        "caps": {"wallClockSeconds": 60, "iterations": 10, "inputTokens": 100000, "outputTokens": 20000},
        "proxyEndpoint": "https://127.0.0.1:8443", "signedToken": "profile-token",
        "provider": {"vendor": vendor, "model": model},
    }
    if role == "verifier":
        envelope["verify"] = {"commands": ["test -f README.md"], "gateCommand": "test -f README.md"}
    envelope_dir = root / "envelope"
    envelope_dir.mkdir()
    (envelope_dir / "in.json").write_text(json.dumps(envelope))
    return worktree


def _child_env(root: Path, worktree: Path, port: int, package_root: Path) -> dict:
    env = {k: v for k, v in os.environ.items()
           if not k.startswith(("OPENAI_", "ANTHROPIC_", "OTEL_", "TIDE_", "PYTHON"))}
    base = f"http://127.0.0.1:{port}"
    env.update({
        "PYTHONPATH": str(package_root),
        "TIDE_ENVELOPE_PATH": str(root / "envelope" / "in.json"),
        "TIDE_TERMINATION_MESSAGE_PATH": str(root / "termination-log"),
        "TIDE_WORKTREE_DIR": str(worktree), "TIDE_WORKSPACE_ROOT": str(root),
        "PROFILE_STUB_PORT": str(port), "PROFILE_MARKS": str(root / "marks.json"),
        "OPENAI_BASE_URL": base + "/v1", "ANTHROPIC_BASE_URL": base,
    })
    return env


def sample(role: str, vendor: str, *, flags: tuple[str, ...] = (), cprofile: str = "",
           package_root: Path = PACKAGE_ROOT) -> dict:
    server = _stub_server(vendor)
    try:
        with tempfile.TemporaryDirectory(prefix="tide-profile-") as tmp:
            root = Path(tmp)
            worktree = _workspace(root, role, vendor)
            env = _child_env(root, worktree, server.server_address[1], package_root)
            if cprofile:
                env["PROFILE_CPROFILE"] = cprofile
            stderr = root / "stderr"
            with open(stderr, "wb") as err:
                child = subprocess.Popen([sys.executable, *flags, "-c", CHILD], cwd=str(root), env=env,
                                         stdout=subprocess.DEVNULL, stderr=err)
                _, status, usage = os.wait4(child.pid, 0)
            if not (root / "marks.json").exists():
                code = os.waitstatus_to_exitcode(status)
                raise RuntimeError(f"profile child failed ({code}):\n{stderr.read_text()[-4000:]}")
            report = json.loads((root / "marks.json").read_text())
            report["cpu"] = usage.ru_utime + usage.ru_stime
            report["stderr"] = stderr.read_text()
            report["termination"] = (root / "termination-log").read_text()
            return report
    finally:
        server.shutdown()


def _importtime(stderr: str, top: int) -> list[str]:
    rows = []
    for line in stderr.splitlines():
        if not line.startswith("import time:") or "self [us]" in line:
            continue
        self_us, cumulative_us, name = (part.strip() for part in line[len("import time:"):].split("|"))
        rows.append((int(cumulative_us), int(self_us), name))
    rows.sort(reverse=True)
    return [f"{c / 1e6:7.3f}s cum {s / 1e6:7.3f}s self  {n}" for c, s, n in rows[:top]]


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--role", default="executor", choices=("executor", "planner", "verifier"))
    parser.add_argument("--vendor", default="openai", choices=("openai", "anthropic"))
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--importtime", type=int, default=0, metavar="N", help="list the N heaviest imports")
    parser.add_argument("--cprofile", type=int, default=0, metavar="N", help="list the N heaviest functions")
    parser.add_argument("--json", action="store_true", help="print the medians as JSON")
    parser.add_argument("--package-root", type=Path, default=PACKAGE_ROOT, help="directory holding verifier/")
    args = parser.parse_args(argv)
    run = functools.partial(sample, args.role, args.vendor, package_root=args.package_root.resolve())

    run()  # warm the bytecode caches, as the image build does
    runs = [run() for _ in range(args.runs)]
    for report in runs:
        missing = [p for p in PHASES[:-1] if p not in report["marks"]]
        if missing:
            raise SystemExit(f"phase marks missing {missing}; exit {report['exit']}\n{report['stderr'][-4000:]}")
    cumulative = {p: statistics.median(r["marks"][p] for r in runs) for p in PHASES[:-1]}
    cumulative["total"] = statistics.median(r["cpu"] for r in runs)
    result = {"role": args.role, "vendor": args.vendor, "runs": args.runs, "cumulative_cpu_s": cumulative,
              "phase_cpu_s": {p: cumulative[p] - (cumulative[PHASES[i - 1]] if i else 0.0) for i, p in enumerate(PHASES)},
              "exit": sorted({r["exit"] for r in runs}), "modules": len(runs[-1]["modules"])}
    if args.json:
        print(json.dumps(result, indent=2))
    else:
        print(f"role={args.role} vendor={args.vendor} runs={args.runs} exit={result['exit']} modules={result['modules']}")
        print(f"{'phase':<14}{'phase cpu':>11}{'cumulative':>12}")
        for p in PHASES:
            print(f"{p:<14}{result['phase_cpu_s'][p]:>10.3f}s{cumulative[p]:>11.3f}s")
    if args.importtime:
        print("\nheaviest imports (-X importtime):")
        print("\n".join(_importtime(run(flags=("-X", "importtime"))["stderr"], args.importtime)))
    if args.cprofile:
        import pstats
        with tempfile.TemporaryDirectory(prefix="tide-cprofile-") as tmp:
            path = str(Path(tmp) / "stats")
            run(cprofile=path)
            print("\nheaviest functions (cProfile, main thread, cumulative):")
            pstats.Stats(path, stream=sys.stdout).sort_stats("cumulative").print_stats(args.cprofile)
    return 0


if __name__ == "__main__":
    sys.exit(main())
