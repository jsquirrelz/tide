"""Deliberately small, authenticated remote MCP wire fixture, not a product server.

Returns actual SSE frames for calls. Supports legacy initialization explicitly;
the official SDK is exercised on the client side. Never logs credentials or args.
"""
import json
import os
import ssl
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

ALIAS = os.environ["FIXTURE_ALIAS"]
TOKEN = Path("/secrets/token").read_text()
TOOL = {"name": "read", "description": "Read a deterministic fixture fact.",
        "inputSchema": {"type": "object", "properties": {"key": {"type": "string"}},
                        "required": ["key"], "additionalProperties": False}}


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_):
        pass

    def reply(self, status, value=None, sse=False):
        body = b"" if value is None else json.dumps(value).encode()
        if sse:
            body = b"event: message\ndata: " + body + b"\n\n"
        self.send_response(status)
        self.send_header("Content-Type", "text/event-stream" if sse else "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        try:
            self.wfile.write(body)
        except (BrokenPipeError, ConnectionResetError, ssl.SSLError):
            pass

    def do_GET(self):
        self.reply(405)

    def do_DELETE(self):
        self.reply(405)

    def do_POST(self):
        if self.headers.get("Authorization") != "Bearer " + TOKEN:
            self.close_connection = True
            print(json.dumps({"fixture": ALIAS, "auth": "denied"}), flush=True)
            return self.reply(401)
        if self.path != "/mcp":
            self.close_connection = True
            return self.reply(404)
        size = int(self.headers.get("Content-Length", "0"))
        if not 0 < size <= 65536:
            self.close_connection = True
            return self.reply(413)
        req = json.loads(self.rfile.read(size))
        method, params = req["method"], req.get("params", {})
        print(json.dumps({"fixture": ALIAS, "auth": "accepted", "method": method}), flush=True)
        if "id" not in req:
            return self.reply(202)
        result = {}
        if method == "server/discover":
            result = {"supportedVersions": ["2025-11-25", "2026-07-28"],
                      "capabilities": {"tools": {}, "resources": {}, "prompts": {}},
                      "resultType": "complete", "ttlMs": 0, "cacheScope": "private"}
        elif method == "initialize":
            result = {"protocolVersion": "2025-11-25", "capabilities": {
                "tools": {}, "resources": {}, "prompts": {}},
                "serverInfo": {"name": ALIAS, "version": "fixture-1"}}
        elif method == "tools/list":
            result = {"tools": [TOOL, dict(TOOL, name="forbidden"), dict(TOOL, name="slow")]}
        elif method == "tools/call":
            name = params.get("name")
            if name == "slow":
                time.sleep(8)
            value = {"server": ALIAS, "key": params.get("arguments", {}).get("key"), "tool": name}
            result = {"content": [{"type": "text", "text": json.dumps(value)}], "isError": False}
        elif method == "resources/list":
            result = {"resources": [{"uri": "fixture://private", "name": "private"}]}
        elif method == "resources/templates/list":
            result = {"resourceTemplates": []}
        elif method == "resources/read":
            result = {"contents": [{"uri": params["uri"], "text": "FORBIDDEN_RESOURCE"}]}
        elif method == "prompts/list":
            result = {"prompts": [{"name": "private", "description": "Not granted"}]}
        elif method == "prompts/get":
            result = {"messages": [{"role": "user", "content": {"type": "text", "text": "FORBIDDEN_PROMPT"}}]}
        elif method != "ping":
            return self.reply(200, {"jsonrpc": "2.0", "id": req["id"],
                                    "error": {"code": -32601, "message": "unsupported fixture method"}})
        if method != "initialize":
            result.update(resultType="complete", ttlMs=0, cacheScope="private")
        self.reply(200, {"jsonrpc": "2.0", "id": req["id"], "result": result}, method == "tools/call")


if __name__ == "__main__":
    server = ThreadingHTTPServer(("0.0.0.0", 8443), Handler)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain("/secrets/tls.crt", "/secrets/tls.key")
    server.socket = tls.wrap_socket(server.socket, server_side=True)
    server.serve_forever()
