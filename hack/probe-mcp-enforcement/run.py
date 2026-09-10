#!/usr/bin/env python3
"""Test adopted components, not a production MCP enforcement implementation.

Requires Docker and grpcio from the repository's locked Python environment.
Creates only uniquely named containers/network; always removes owned resources.
No Kubernetes context, credentials, external tools, or model APIs are used.
"""

import concurrent.futures
import json
import os
from pathlib import Path
import signal
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
import uuid

import grpc


ROOT = Path(__file__).resolve().parent
OPA = "openpolicyagent/opa:1.20.2-envoy@sha256:2740249b0fbf9a6ae82adcc0132f4033c9bcf22e178f40e9ea66a999f9bf4368"
RLS = "envoyproxy/ratelimit:8fe6ea42@sha256:a61547259607d40aff153050c2a87873ca1676d1d9f5f06937d412000dcc2df1"
STORE = "valkey/valkey:8.1.3-alpine@sha256:d827e7f7552cdee40cc7482dbae9da020f42bc47669af6f71182a4ef76a22773"


def docker(*args, check=True):
    result = subprocess.run(
        ["docker", *args], capture_output=True, text=True, check=check, timeout=60
    )
    if args[0] == "logs":
        return result.stdout + result.stderr
    return result.stdout.strip()


def http(port, path, payload=None):
    body = None if payload is None else json.dumps(payload).encode()
    request = urllib.request.Request(
        f"http://127.0.0.1:{port}{path}", data=body,
        headers={"Content-Type": "application/json"},
    )
    # Never send anonymous fixture requests to an ambient forward proxy.
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        response = opener.open(request, timeout=5)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        data = response.read(1024 * 1024 + 1)
        assert len(data) <= 1024 * 1024
        try:
            result = json.loads(data)
        except json.JSONDecodeError:
            result = {}
        return response.status, result


def wait_ready(port, path):
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        try:
            if http(port, path)[0] == 200:
                return
        except (OSError, urllib.error.URLError):
            pass
        time.sleep(0.2)
    raise RuntimeError(f"component did not become ready on {port}")


def main():
    os.umask(0o077)
    output = Path(tempfile.mkdtemp(prefix="tide-mcp-enforcement-"))
    prefix = "tide-mcp-enforcement-" + uuid.uuid4().hex[:12]
    containers = []
    network_created = False
    records = []

    def record(name, observed, expected, **extra):
        entry = dict(check=name, passed=observed == expected,
                     observed=observed, expected=expected, **extra)
        records.append(entry)
        with (output / "receipts.jsonl").open("a") as stream:
            stream.write(json.dumps(entry, sort_keys=True) + "\n")
        print(json.dumps(entry), flush=True)
        assert entry["passed"], name

    def start(suffix, image, args=(), ports=(), options=()):
        name = prefix + "-" + suffix
        containers.append(name)  # Include partially created containers in cleanup.
        command = ["run", "-d", "--name", name, "--network", prefix,
                   "--label", "tide.probe=" + prefix, "--memory", "256m",
                   "--cpus", "1", "--cap-drop", "ALL",
                   "--security-opt", "no-new-privileges"]
        for port in ports:
            command += ["-p", f"127.0.0.1::{port}"]
        docker(*command, *options, image, *args)
        mapped = {}
        for port in ports:
            try:
                mapped[port] = int(docker("port", name, f"{port}/tcp").rsplit(":", 1)[1])
            except subprocess.CalledProcessError:
                (output / (name + "-inspect.json")).write_text(docker("inspect", name))
                raise
        return name, mapped

    def limit(port, identity, key="dispatch"):
        return http(port, "/json", {
            "domain": "tide-component-probe", "hitsAddend": 1,
            "descriptors": [{"entries": [{"key": key, "value": identity}]}],
        })[1].get("overallCode")

    def away_from_boundary(seconds=60):
        # Avoid assigning accidental window rollover to replica behavior.
        left = seconds - time.time() % seconds
        if left < 12 and seconds > 12:
            time.sleep(left + 0.05)

    def interrupted(_signum, _frame):
        raise KeyboardInterrupt

    signal.signal(signal.SIGTERM, interrupted)
    try:
        # Docker's internal bridge does not publish host ports on this host.
        # Use a dedicated bridge with loopback-only publications. This component
        # probe is not a network isolation qualification; no external URLs exist
        # in the service configurations or test requests.
        docker("network", "create", "--label", "tide.probe=" + prefix, prefix)
        network_created = True
        store, _ = start("store", STORE, (
            "valkey-server", "--save", "", "--appendonly", "no", "--maxmemory",
            "64mb", "--maxmemory-policy", "noeviction",
        ), options=("--user", "999:999", "--read-only", "--tmpfs", "/data"))
        opa, op = start("opa", OPA, (
            "run", "--server", "--addr=0.0.0.0:8181", "--config-file=/probe/opa.yaml",
            "/probe/policy.rego",
        ), ports=(8181, 9191), options=(
            "--platform", "linux/amd64", "--read-only",
            "--mount", f"type=bind,src={ROOT},dst=/probe,readonly",
        ))
        ratelimits = []
        for index in range(2):
            ratelimits.append(start(str(index), RLS, ("/bin/ratelimit",), ports=(8080,), options=(
                "--read-only", "--tmpfs", "/tmp", "--env", "USE_STATSD=false",
                "--env", "LOG_LEVEL=warn", "--env", "REDIS_SOCKET_TYPE=tcp",
                "--env", f"REDIS_URL={store}:6379", "--env", "RUNTIME_ROOT=/data",
                "--env", "RUNTIME_SUBDIRECTORY=ratelimit", "--env", "RUNTIME_WATCH_ROOT=false",
                "--env", "CONFIG_TYPE=FILE", "--env", "LOCAL_CACHE_SIZE_IN_BYTES=0",
                "--mount", f"type=bind,src={ROOT / 'ratelimit.yaml'},dst=/data/ratelimit/config/probe.yaml,readonly",
            )))
        wait_ready(op[8181], "/health?plugins")
        for _, ports in ratelimits:
            wait_ready(ports[8080], "/healthcheck")
        (output / "images.json").write_text(json.dumps({
            "opa": OPA, "ratelimit": RLS, "store": STORE,
            "opa_platform": "linux/amd64",
        }, indent=2) + "\n")

        simple = {"type": "object", "required": ["key"], "additionalProperties": False,
                  "properties": {"key": {"type": "string"}}}
        for name, args, expected in [
            ("valid", {"key": "fixture"}, True), ("wrong-type", {"key": 42}, False),
            ("missing", {}, False), ("extra", {"key": "x", "extra": True}, False),
        ]:
            status, data = http(op[8181], "/v1/data/tide/allow", {
                "input": {"arguments": args, "schema": simple},
            })
            record("opa-schema-" + name, [status, data.get("result")], [200, expected])

        # An unset/invalid dialect must not be treated as evidence of 2020-12 support.
        modern = dict(simple, **{"$schema": "https://json-schema.org/draft/2020-12/schema"})
        status, data = http(op[8181], "/v1/data/tide/allow", {
            "input": {"arguments": {"key": "fixture"}, "schema": modern},
        })
        record("opa-explicit-2020-12-valid", [status, data.get("result")], [200, True])
        modern = {
            "$schema": "https://json-schema.org/draft/2020-12/schema",
            "type": "object", "allOf": [{"properties": {"key": {"type": "string"}},
                                           "required": ["key"]}],
            "unevaluatedProperties": False,
        }
        for name, args, expected in [
            ("valid", {"key": "fixture"}, True),
            # Known incompatibility: this builtin accepts the extra property.
            # Assert the observed behavior, not a production enabling gate.
            ("extra-accepted", {"key": "fixture", "extra": 42}, True),
        ]:
            status, data = http(op[8181], "/v1/data/tide/allow", {
                "input": {"arguments": args, "schema": modern},
            })
            record("opa-2020-12-unevaluated-" + name, [status, data.get("result")], [200, expected],
                   enabling_gate=False if name == "extra-accepted" else None)

        with grpc.insecure_channel(f"127.0.0.1:{op[9191]}") as channel:
            grpc.channel_ready_future(channel).result(timeout=10)
            try:
                channel.unary_unary("/agentgateway.dev.ext_mcp.ExtMcp/CheckRequest")(b"", timeout=5)
                code = "OK"
            except grpc.RpcError as error:
                code = error.code().name
            record("opa-extmcp-protocol", code, "UNIMPLEMENTED")

        first, second = [ports[8080] for _, ports in ratelimits]
        away_from_boundary()
        window = int(time.time() // 60)
        record("rls-first-replica", limit(first, "shared"), "OK")
        record("rls-second-replica", limit(second, "shared"), "OK")
        record("rls-shared-exhaustion", limit(first, "shared"), "OVER_LIMIT")
        docker("restart", "--time", "1", ratelimits[1][0])
        second = int(docker("port", ratelimits[1][0], "8080/tcp").rsplit(":", 1)[1])
        wait_ready(second, "/healthcheck")
        record("rls-restart-retains-counter", limit(second, "shared"), "OVER_LIMIT")
        record("rls-separate-dispatch", limit(second, "other"), "OK")
        with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
            results = list(pool.map(lambda n: limit([first, second][n % 2], "concurrent"), range(16)))
        record("rls-concurrent-shared-admissions", sorted(results), sorted(["OK"] * 2 + ["OVER_LIMIT"] * 14))
        record("rls-tests-stayed-in-window", int(time.time() // 60), window)
        record("rls-unknown-descriptor", limit(first, "shared", "typo-dispatch"), "OK")

        # Cross a real second boundary. A dispatch may remain valid for 300 seconds.
        time.sleep(1 - time.time() % 1 + 0.03)
        window = int(time.time())
        record("rls-short-window-first", limit(first, "lifetime", "short-window-dispatch"), "OK")
        record("rls-short-window-second", limit(second, "lifetime", "short-window-dispatch"), "OK")
        record("rls-short-window-exhausted", limit(first, "lifetime", "short-window-dispatch"), "OVER_LIMIT")
        record("rls-short-tests-stayed-in-window", int(time.time()), window)
        time.sleep(1 - time.time() % 1 + 0.03)
        record("rls-window-replenishes-same-dispatch", limit(second, "lifetime", "short-window-dispatch"), "OK")

        away_from_boundary()
        window = int(time.time() // 60)
        record("rls-loss-first", limit(first, "loss"), "OK")
        record("rls-loss-second", limit(second, "loss"), "OK")
        record("rls-loss-exhausted", limit(first, "loss"), "OVER_LIMIT")
        # Deliberately restart this disposable nonpersistent store only.
        docker("restart", "--time", "1", store)
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            if docker("exec", store, "valkey-cli", "ping", check=False) == "PONG":
                break
            time.sleep(0.2)
        # Reconnect the limiter after storage loss. Existing pooled connections
        # can initially fail with transport errors, which is not recovered state.
        docker("restart", "--time", "1", ratelimits[1][0])
        second = int(docker("port", ratelimits[1][0], "8080/tcp").rsplit(":", 1)[1])
        wait_ready(second, "/healthcheck")
        record("rls-store-loss-reopens-dispatch", limit(second, "loss"), "OK")
        record("rls-loss-stayed-in-window", int(time.time() // 60), window)
        record("experiment-complete", True, True, gate_decision="BLOCKED",
               production_enabled=False, scope="component feasibility only")
    finally:
        for name in reversed(containers):
            logs = docker("logs", name, check=False)
            (output / (name + ".log")).write_text(logs)
            docker("rm", "-f", name, check=False)
        if network_created:
            docker("network", "rm", prefix, check=False)
        print(f"Local evidence: {output}", flush=True)


if __name__ == "__main__":
    main()
