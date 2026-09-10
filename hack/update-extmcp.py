#!/usr/bin/env python3
"""Refresh exact published ExtMCP stubs after verifying every pinned file."""
import hashlib
from pathlib import Path
import urllib.request

REVISION = "fe6732474a96a0363dfb9822859af4e9bab360fa"
FILES = {
    "api/ext_mcp.pb.go": "f4829f8c2491b4ce087fe53e43f4dab60c2fd49f778c19a1e90e995908190547",
    "api/ext_mcp_grpc.pb.go": "0fe1b843801226cb1fb38eb4d5245e6b006cb4f7b0c374a621baef772bdfe89a",
    "crates/protos/proto/ext_mcp.proto": "4ba750cca44e9ba68de2ad04e6d507b67f44b1728f09840b78d9e32f3f563584",
}

def main():
    received = {}
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    for source, expected in FILES.items():
        with opener.open(f"https://raw.githubusercontent.com/agentgateway/agentgateway/{REVISION}/{source}", timeout=15) as response:
            data = response.read(262145)
            if len(data) > 262144 or hashlib.sha256(data).hexdigest() != expected:
                raise RuntimeError("upstream ExtMCP hash mismatch")
            received[Path(source).name] = data
    target = Path(__file__).resolve().parents[1] / "internal/mcp/extmcp"
    for name, data in received.items():
        (target / name).write_bytes(data)

if __name__ == "__main__":
    main()
