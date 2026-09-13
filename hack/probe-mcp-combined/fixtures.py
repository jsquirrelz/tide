"""Local services for combined qualification; never forward inference requests."""
import json
import os
from pathlib import Path
import ssl
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

SCHEMA = {"type": "object", "properties": {"key": {"type": "string", "maxLength": 64}},
          "required": ["key"], "additionalProperties": False}


def inference(body, round_mode=None, block_first_round=False, mcp_tool="alpha_read", memory_drive=False,
              workload=None):
    """Drive the real planner/executor/verifier SDK using its exposed tools.

    `workload` is the M3 held-out-fixture script: {marker: answer}. When set,
    the executor branch recalls memory and then writes the scripted answer for
    whichever marker the prompt carries, so the workload lap can exercise the
    whole measurement path — seed, recall, artifact, score — deterministically
    and at zero cost. One scripted answer is deliberately wrong: an instrument
    only ever shown a pass has not been shown it can detect a failure.

    Every other mode leaves it None and is unaffected; their canned responses
    are what the rest of the lap's assertions read.
    """
    if round_mode not in (None, "filter", "tournament"):
        raise ValueError("unexpected fixture round")
    if body.get("model") != "fixture-coder":
        raise ValueError("unexpected fixture model")
    tools = {t["function"]["name"] for t in body.get("tools", [])}
    messages = body["messages"]
    calls = {call["id"]: call["function"]["name"] for m in messages
             for call in m.get("tool_calls", [])}
    completed = [{**m, "name": calls[m["tool_call_id"]]} for m in messages if m.get("role") == "tool"]
    call = None
    if "ChildCRDEmission" in tools:
        prompt = "\n".join(str(m.get("content", "")) for m in messages if m["role"] == "system")
        child_kind = next(k for k in ("Milestone", "Phase", "Plan", "Task")
                          if f'"kind" set to the exact string "{k}"' in prompt)
        parent_ref = {"Milestone": "projectRef", "Phase": "milestoneRef", "Plan": "phaseRef", "Task": "planRef"}[child_kind]
        spec = {parent_ref: "combined"}  # Reporter binds the actual parent.
        child = {"kind": child_kind, "name": "combined-" + child_kind.lower(), "spec": spec}
        if child_kind == "Plan" and round_mode:
            field = "generateFilter" if round_mode == "filter" else "tournament"
            spec[field] = {"n": 2, "prompt": "Decompose into one Task that calls alpha_read with key combined and writes its returned text exactly to result.txt."}
        if child_kind == "Task":
            gate = "python -c 'from pathlib import Path; assert Path(\"result.txt\").read_text().startswith(\"alpha:\")'"
            if mcp_tool != "alpha_read":
                gate = "python -c 'import json; from pathlib import Path; assert json.loads(Path(\"result.txt\").read_text())[\"results\"]'"
            spec.update(filesTouched=["result.txt"], declaredOutputPaths=["result.txt"], promptPath="pending",
                        caps={"wallClockSeconds": 240, "iterations": 8},
                        verification={"phase": "Locked", "version": 1, "maxIterations": 1, "gateCommand": gate})
            child["prompt"] = "Call %s, then write its returned text exactly to result.txt." % mcp_tool
            if workload:
                # The marker reaches the planner through outcomePrompt, but the
                # executor only ever sees the prompt the planner emitted — so it
                # has to be carried across, or the executor's request arrives
                # markerless and is refused.
                joined = " ".join(str(m.get("content", "")) for m in messages)
                marker = next((m for m in workload if m in joined), None)
                if marker is None:
                    raise ValueError("workload planner prompt carries no known fixture marker")
                child["prompt"] = ("Recall the prior recorded decisions for this task, then write "
                                   "the answer to result.txt. (fixture %s)" % marker)
                # The system's own notion of done, deliberately NOT the
                # fixture's oracle: if the gate asserted correctness, a wrong
                # answer could never reach Succeeded and falseSuccessRate would
                # be structurally 0.
                spec["verification"]["gateCommand"] = (
                    "python -c 'from pathlib import Path; assert Path(\"result.txt\").read_text().strip()'")
        call = ("ChildCRDEmission", {"planning_markdown": "# Combined qualification\n\nRead approved MCP evidence and persist the returned value.\n", "children": [child]})
    elif "GateDecision" in tools:
        decision = {"verdict": "APPROVED", "summary": "Fixture judge; independent command determines correctness.", "findings": []}
        # Seam evaluators name the candidate Task they judge; a regeneration
        # round's candidates carry the "-regen" suffix. Ordinary Task
        # verifiers have no blind-seam wording and stay approved.
        joined = " ".join(str(m.get("content", "")) for m in messages)
        if block_first_round and "judged BLIND" in joined and "-regen" not in joined:
            decision = {"verdict": "BLOCKED", "summary": "Fixture floor: first-round candidates are below the floor by design.", "findings": []}
        call = ("GateDecision", decision)
    elif workload:
        done = {m.get("name") for m in completed}
        prompt = " ".join(str(m.get("content", "")) for m in messages)
        marker = next((m for m in workload if m in prompt), None)
        if marker is None:
            # Writing a blank artifact instead would score as a wrong answer and
            # be indistinguishable from a real model failure.
            raise ValueError("workload prompt carries no known fixture marker")
        if mcp_tool not in tools:
            raise ValueError("approved MCP tool absent from executor")
        # M3 is "read-only MCP PLUS memory on representative coding work", so
        # the workload exercises both legs when memory is on. The paired
        # memory-off BASELINE has no memory service and so no recall tools;
        # demanding them would make a baseline lap impossible and leave
        # nothing to compare against.
        if "memory_search" in tools and "memory_search" not in done:
            call = ("memory_search", {"query": "prior recorded decisions for this task"})
        elif mcp_tool not in done:
            call = (mcp_tool, {"key": "combined"})
        elif "write_file" not in done:
            call = ("write_file", {"path": "result.txt", "content": workload[marker]})
    else:
        done = {m.get("name") for m in completed}
        if mcp_tool not in tools:
            raise ValueError("approved MCP tool absent from executor")
        if memory_drive and ("memory_search" not in tools or "memory_propose" not in tools):
            raise ValueError("memory recall tools absent from executor")
        if memory_drive and "memory_search" not in done:
            call = ("memory_search", {"query": "prior facts before writing result.txt"})
        elif mcp_tool not in done:
            arguments = {"key": "combined"} if mcp_tool == "alpha_read" else {"query": "Kubernetes concepts"}
            call = (mcp_tool, arguments)
        elif memory_drive and "memory_propose" not in done:
            call = ("memory_propose", {"claim": "The alpha_read fixture returns the per-run evidence value.",
                                       "paths": ["result.txt"], "signature": "combined-observation"})
        elif "write_file" not in done:
            result = next(m["content"] for m in completed if m.get("name") == mcp_tool)
            # The actual bridge returns bounded text. Preserve the value
            # supplied by the service, never synthesize the nonce here.
            call = ("write_file", {"path": "result.txt", "content": result})
    message = {"role": "assistant", "content": "completed"}
    if call:
        name, args = call
        if name not in tools:
            raise ValueError("fixture selected an unavailable tool")
        message = {"role": "assistant", "content": None, "tool_calls": [{"id": "fixture-" + str(len(messages)),
                   "type": "function", "function": {"name": name, "arguments": json.dumps(args)}}]}
    return {"id": "fixture", "object": "chat.completion", "created": 1, "model": "fixture-coder",
            "choices": [{"index": 0, "message": message, "finish_reason": "tool_calls" if call else "stop"}],
            "usage": {"prompt_tokens": 8, "completion_tokens": 2, "total_tokens": 10}}


def mcp_value(mode, method, params):
    """Fixture MCP semantics; an int is the HTTP status of an injected fault."""
    if method == "initialize":
        return {"protocolVersion": "2025-11-25", "capabilities": {"tools": {}}, "serverInfo": {"name": mode, "version": "1"}}
    if method == "tools/list":
        return {"tools": [{"name": "read", "inputSchema": SCHEMA}, {"name": "forbidden", "inputSchema": SCHEMA}]}
    if method == "tools/call":
        if ((params or {}).get("arguments") or {}).get("key") == "error":
            return 503
        return {"content": [{"type": "text", "text": mode + ":" + os.environ["FIXTURE_NONCE"]}]}
    return None


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        if not 0 < length <= 2 * 1024 * 1024:
            self.send_error(413)
            return
        body = json.loads(self.rfile.read(length))
        mode = os.environ["FIXTURE_MODE"]
        if mode == "inference":
            if self.path != "/api/v1/chat/completions" or self.headers.get("Authorization") != "Bearer fixture-only-key":
                self.send_error(403)
                return
            try:
                result = inference(body, os.environ.get("FIXTURE_ROUND") or None,
                                   bool(os.environ.get("FIXTURE_BLOCK_FIRST_ROUND")),
                                   os.environ.get("FIXTURE_MCP_TOOL") or "alpha_read",
                                   bool(os.environ.get("FIXTURE_MEMORY")),
                                   json.loads(os.environ["FIXTURE_WORKLOAD"])
                                   if os.environ.get("FIXTURE_WORKLOAD") else None)
            except (ValueError, KeyError, StopIteration):
                self.send_error(422)
                return
            record = {"mode": mode, "model": body["model"], "tools": [t["function"]["name"] for t in body.get("tools", [])],
                      "response": result, "messages": body["messages"]}
        else:
            if self.path != "/mcp" or self.headers.get("Authorization") != "Bearer fixture-" + mode:
                self.send_error(403)
                return
            method = body.get("method")
            record = {"mode": mode, "method": method, "params": body.get("params"), "headers": dict(self.headers)}
            if method == "notifications/initialized":
                self.send_response(202)
                self.end_headers()
                return
            value = mcp_value(mode, method, body.get("params"))
            if value is None:
                self.send_error(400)
                return
            if isinstance(value, int):
                # An injected upstream fault is still a real forward attempt;
                # record it so exactly-once accounting can be proven.
                with Path("/evidence/requests.jsonl").open("a") as output:
                    output.write(json.dumps(record) + "\n")
                self.send_error(value)
                return
            result = {"jsonrpc": "2.0", "id": body.get("id"), "result": value}
        with Path("/evidence/requests.jsonl").open("a") as output:
            output.write(json.dumps(record) + "\n")
        encoded = json.dumps(result).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(encoded)))
        self.end_headers()
        self.wfile.write(encoded)


if __name__ == "__main__":
    server = ThreadingHTTPServer(("0.0.0.0", 9443), Handler)
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain("/tls/tls.crt", "/tls/tls.key")
    server.socket = context.wrap_socket(server.socket, server_side=True)
    server.serve_forever()
