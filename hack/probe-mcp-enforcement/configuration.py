"""Pinned anonymous qualification profile, not a general gateway policy compiler.

Only two policy targets and the explicitly tested local image may vary. Changes
to the profile itself require pin review and fresh runtime qualification.
"""
from copy import deepcopy
import hashlib
import json
from pathlib import Path
import re

PROFILE = Path(__file__).resolve().parents[2] / "config/mcp/qualification"
PINS = {
    "gateway.json": "d91a6110c4be90b263b6077c75d3a9117319e4f6092301dd383785cf0774f532",
    "workloads.json": "e6a621b525c3c8af3cbcc8fac9591ff847c365139edd6b5149b0fbb8778b7db8",
}
MAX_BYTES = 131072
GATEWAY_REPLICAS = 2


def unique_pairs(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate qualification JSON key")
        result[key] = value
    return result


def invalid_constant(_):
    raise ValueError("invalid qualification JSON constant")


def parse(raw):
    if not raw or len(raw) > MAX_BYTES:
        raise ValueError("invalid qualification file size")
    try:
        return json.loads(raw, object_pairs_hook=unique_pairs, parse_constant=invalid_constant)
    except (ValueError, RecursionError, UnicodeError):
        raise ValueError("invalid qualification JSON") from None


def load(name):
    if name not in PINS:
        raise ValueError("unknown qualification profile")
    with (PROFILE / name).open("rb") as source:
        raw = source.read(MAX_BYTES + 1)
    document = parse(raw)
    if hashlib.sha256(raw).hexdigest() != PINS[name]:
        raise ValueError("qualification profile changed; review pin and requalify")
    return document


def equal(actual, expected):
    # JSON equality distinguishes bool/int, unlike Python dict equality.
    try:
        return json.dumps(actual, sort_keys=True, allow_nan=False) == json.dumps(expected, sort_keys=True, allow_nan=False)
    except (ValueError, TypeError, RecursionError):
        return False


def render_gateway(suffix):
    if suffix not in ("a", "b"):
        raise ValueError("unknown qualification policy target")
    config = load("gateway.json")
    processor = config["binds"][0]["listeners"][0]["routes"][0]["policies"]["mcpGuardrails"]["processors"][0]
    host = f"policy-{suffix}.mcp-ledger.svc.cluster.local"
    processor["host"] = host + ":9443"
    processor["policies"]["backendTLS"]["hostname"] = host
    return config


def validate_gateway(actual, suffix):
    if not equal(actual, render_gateway(suffix)):
        raise ValueError("rendered gateway differs from qualified profile")


def render_workloads(image):
    # The probe loads this existing Docker image into its owned Kind cluster and
    # records its identity. A local tag is not a production image qualification.
    if not isinstance(image, str) or re.fullmatch(r"[a-z0-9][a-z0-9._/-]*:[a-zA-Z0-9._-]+", image) is None:
        raise ValueError("invalid local qualification image")
    templates = load("workloads.json")["items"]
    result = []
    for original in templates:
        kind = original["kind"]
        if kind in ("Deployment", "Service"):
            # Distinct Services deliberately exercise both policy processes.
            for suffix in ("a", "b"):
                item = deepcopy(original)
                name = "policy-" + suffix
                item["metadata"]["name"] = name
                if kind == "Deployment":
                    item["spec"]["replicas"] = 1
                    item["spec"]["selector"]["matchLabels"]["app"] = name
                    item["spec"]["template"]["metadata"]["labels"]["app"] = name
                    item["spec"]["template"]["spec"]["containers"][0]["image"] = image
                else:
                    item["spec"]["selector"]["app"] = name
                result.append(item)
        else:
            item = deepcopy(original)
            if kind == "CronJob":
                item["spec"]["jobTemplate"]["spec"]["template"]["spec"]["containers"][0]["image"] = image
            result.append(item)
    return result


def validate_workloads(actual, image):
    if not equal(actual, render_workloads(image)):
        raise ValueError("rendered policy lifecycle differs from qualified profile")


def validate_gateway_replicas(deployments):
    if not isinstance(deployments, list) or len(deployments) != GATEWAY_REPLICAS:
        raise ValueError("invalid gateway replica count")
    names = {d["metadata"]["name"] for d in deployments}
    if names != {"gateway-a", "gateway-b"} or any(not equal(d["spec"].get("replicas"), 1) or d["spec"].get("strategy") != {"type": "Recreate"} for d in deployments):
        raise ValueError("invalid gateway replica allocation")


if __name__ == "__main__":
    for name in PINS:
        load(name)
    for suffix in ("a", "b"):
        validate_gateway(render_gateway(suffix), suffix)
    validate_workloads(render_workloads("tide-mcp-policy:local"), "tide-mcp-policy:local")
    print("qualification configuration: passed; production remains BLOCKED")
