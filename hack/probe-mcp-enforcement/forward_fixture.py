"""Disposable ExtMCP processor and capturing upstream; never a product service.

Minimal dynamic protobuf descriptors cover the pinned v1.5.0 request fields used
by this fixture. Unknown fields are preserved by protobuf, not hand-parsed.
Only anonymous local fixture requests may be sent here: captures include headers.
"""
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import threading
import time

import grpc
from google.protobuf import descriptor_pb2, descriptor_pool, message_factory


def request_type():
    file = descriptor_pb2.FileDescriptorProto(name="fixture.proto", package="fixture", syntax="proto3")
    for name, fields in [
        ("Header", [("key", 1, 9, False, ""), ("value", 2, 12, False, "")]),
        ("Request", [("service_names", 1, 9, True, ""), ("method", 2, 9, False, ""),
                     ("mcp_request", 4, 12, False, ""), ("headers", 5, 11, True, ".fixture.Header")]),
    ]:
        msg = file.message_type.add(name=name)
        for key, number, typ, repeated, ref in fields:
            field = msg.field.add(name=key, number=number, type=typ, label=3 if repeated else 1)
            if ref:
                field.type_name = ref
    pool = descriptor_pool.DescriptorPool()
    pool.Add(file)
    return message_factory.GetMessageClass(pool.FindMessageTypeByName("fixture.Request"))


def field(number, value):
    size, encoded = len(value), b""
    while size > 127:
        encoded += bytes([(size & 127) | 128])
        size >>= 7
    return bytes([number << 3 | 2]) + encoded + bytes([size]) + value


Request = request_type()
lock = threading.Lock()
active = peak = 0


def record(value):
    with lock:
        with Path("/evidence/capture.jsonl").open("a") as stream:
            stream.write(json.dumps(value) + "\n")


def check(mode):
    def handle(data, context):
        req = Request.FromString(data)
        params = json.loads(req.mcp_request)
        record(dict(kind="check", mode=mode, targets=list(req.service_names), method=req.method,
                    params=params, headers={h.key: h.value.decode() for h in req.headers}))
        if mode == "mutate":
            params["arguments"]["key"] = "changed-after-check"
            return field(2, json.dumps(params).encode())
        if params.get("name") != "read" or params.get("arguments", {}).get("key") == "changed-after-check":
            return field(3, b"\x08\x01" + field(2, b"fixture denied"))
        return b"\x0a\x00"  # Pass, without header mutations or metadata.
    return handle


class Upstream(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_):
        pass

    def reply(self, status, value=None):
        body = b"" if value is None else json.dumps(value).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        try:
            self.wfile.write(body)
        except (BrokenPipeError, ConnectionResetError):
            pass

    def do_GET(self):
        self.reply(405)

    def do_DELETE(self):
        self.reply(405)

    def do_POST(self):
        global active, peak
        size = int(self.headers.get("Content-Length", "0"))
        if not 0 < size <= 2 * 1024 * 1024:
            self.close_connection = True
            return self.reply(413)
        req = json.loads(self.rfile.read(size))
        method = req["method"]
        if "id" not in req:
            return self.reply(202)
        if method == "initialize":
            result = {"protocolVersion": "2025-11-25", "capabilities": {"tools": {}},
                      "serverInfo": {"name": "capture", "version": "1"}}
        elif method == "tools/list":
            result = {"tools": [{"name": "read", "inputSchema": {"type": "object"}}]}
        elif method == "tools/call":
            with lock:
                active += 1
                peak = max(peak, active)
                now_active = active
            record(dict(kind="upstream", params=req["params"], headers=dict(self.headers), active=now_active))
            try:
                key = req["params"].get("arguments", {}).get("key")
                if isinstance(key, str) and key.startswith("slow"):
                    time.sleep(3)
                if key == "deadline":
                    time.sleep(7)
                if key == "upstream-error":
                    return self.reply(503)
                text = "x" * 16384 if key == "large" else "fixture fact"
                result = {"content": [{"type": "text", "text": text}], "isError": False}
            finally:
                with lock:
                    active -= 1
        else:
            return self.reply(200, {"jsonrpc": "2.0", "id": req["id"],
                                    "error": {"code": -32601, "message": "unsupported"}})
        self.reply(200, {"jsonrpc": "2.0", "id": req["id"], "result": result})


if __name__ == "__main__":
    servers = []
    for port, mode in [(9001, "check"), (9002, "mutate")]:
        server = grpc.server(ThreadPoolExecutor(max_workers=8), options=[("grpc.max_receive_message_length", 65536)])
        server.add_generic_rpc_handlers((grpc.method_handlers_generic_handler("agentgateway.dev.ext_mcp.ExtMcp", {
            "CheckRequest": grpc.unary_unary_rpc_method_handler(check(mode)),
        }),))
        server.add_insecure_port(f"0.0.0.0:{port}")
        server.start()
        servers.append(server)
    ThreadingHTTPServer(("0.0.0.0", 8081), Upstream).serve_forever()
