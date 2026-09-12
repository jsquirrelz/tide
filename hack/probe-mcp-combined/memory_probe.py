"""Minimal in-cluster memory service caller: one request per invocation.

All assertions live runner-side; this primitive only reports status and body.
Tokens are disposable per-check credentials minted by the owned runner.
"""
import json
import ssl
import sys
import urllib.error
import urllib.request

URL = "https://memory.mcp-work.svc.cluster.local:9443"


def main():
    token, path, raw = sys.argv[1], sys.argv[2], sys.argv[3]
    tls = ssl.create_default_context(cafile="/trust/ca.crt")
    headers = {"Content-Type": "application/json"}
    if token != "-":
        headers["Authorization"] = "Bearer " + token
    request = urllib.request.Request(URL + path, data=raw.encode(), headers=headers)
    try:
        response = urllib.request.urlopen(request, timeout=15, context=tls)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        body = response.read(262144)
        try:
            parsed = json.loads(body)
        except ValueError:
            parsed = {"raw": body.decode(errors="replace")[:512]}
        print(json.dumps({"status": response.status, "body": parsed}))


if __name__ == "__main__":
    main()
