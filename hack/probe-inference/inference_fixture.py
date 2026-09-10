"""Deterministic OpenAI chat fixture; never forwards requests or calls a model."""
import json
import ssl
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        if self.path != "/api/v1/chat/completions" or self.headers.get("Authorization") != "Bearer fixture-only-key":
            self.send_error(403)
            return
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if body.get("model") != "fixture-coder":
            self.send_error(403)
            return
        tools = {t["function"]["name"] for t in body.get("tools", [])}
        completed_tool = any(m.get("role") == "tool" for m in body["messages"])
        call = None
        if not completed_tool:
            call = ("git_read", {"git_args": "show HEAD:README.md"})
            if "GateDecision" not in tools and "ChildCRDEmission" not in tools:
                call = ("write_file", {"path": "result.txt", "content": "fixture result"})
        elif "GateDecision" in tools:
            call = ("GateDecision", {"verdict": "APPROVED", "summary": "deterministic fixture", "findings": []})
        elif "ChildCRDEmission" in tools:
            call = ("ChildCRDEmission", {"planning_markdown": "# Fixture plan\n", "children": [{"kind": "Task", "name": "fixture-task", "prompt": "write result", "spec": {"planRef": "fixture-plan", "promptPath": "children/task.json", "declaredOutputPaths": ["result.txt"], "filesTouched": ["result.txt"]}}]})
        message = {"role": "assistant", "content": "completed"}
        if call:
            name, args = call
            message = {"role": "assistant", "content": None, "tool_calls": [{"id": "fixture_call", "type": "function", "function": {"name": name, "arguments": json.dumps(args)}}]}
        response = {"id": "fixture", "object": "chat.completion", "created": 1, "model": "fixture-coder", "choices": [{"index": 0, "message": message, "finish_reason": "tool_calls" if call else "stop"}], "usage": {"prompt_tokens": 8, "completion_tokens": 2, "total_tokens": 10}}
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(response).encode())
        print(json.dumps({"event": "fixture-request", "tool": call[0] if call else "final", "tokens": 10}), flush=True)


server = ThreadingHTTPServer(("0.0.0.0", 9443), Handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("/tls/tls.crt", "/tls/tls.key")
server.socket = context.wrap_socket(server.socket, server_side=True)
server.serve_forever()
