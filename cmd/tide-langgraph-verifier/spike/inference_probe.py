#!/usr/bin/env python3
"""Bounded, opt-in protocol probe. Does not enable a TIDE dispatch provider.

Three requests: tool selection, tool-result round trip, and streaming.
Reports contain only fixed check names and measurements, never URLs, keys,
model output, or exception messages. Run without --execute to validate only.
"""
from __future__ import annotations

import argparse
import json
import math
import os
import re
import sys
import time
from dataclasses import dataclass
from pathlib import Path
from urllib.parse import urlsplit


@dataclass(frozen=True)
class Endpoint:
    name: str
    base_url: str
    api_key_env: str | None
    provider_order: tuple[str, ...]


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate configuration field")
        result[key] = value
    return result


def load_endpoint(path: Path, name: str) -> Endpoint:
    if path.stat().st_size > 65536:
        raise ValueError("configuration exceeds size limit")
    config = json.loads(path.read_text(), object_pairs_hook=unique_object)
    if (not isinstance(config, dict) or set(config) != {"schemaVersion", "endpoints"}
            or type(config["schemaVersion"]) is not int or config["schemaVersion"] != 1):
        raise ValueError("unsupported configuration schema")
    profiles = config["endpoints"]
    if not isinstance(profiles, list) or not profiles:
        raise ValueError("endpoints must be a nonempty list")
    seen = set()
    selected = None
    for profile in profiles:
        if not isinstance(profile, dict) or set(profile) - {"name", "protocol", "baseURL", "apiKeyEnv", "providerOrder"}:
            raise ValueError("unsupported endpoint field")
        alias = profile.get("name")
        if not isinstance(alias, str) or not re.fullmatch(r"[a-z][a-z0-9-]{0,31}", alias) or alias in seen:
            raise ValueError("invalid or duplicate endpoint name")
        seen.add(alias)
        if alias == name:
            selected = profile
    if selected is None or selected.get("protocol") != "openai-chat":
        raise ValueError("endpoint missing or unsupported protocol")
    base_url = selected.get("baseURL")
    if not isinstance(base_url, str):
        raise ValueError("explicit baseURL required")
    url = urlsplit(base_url)
    loopback = url.hostname in {"localhost", "127.0.0.1", "::1"}
    if (url.scheme not in {"https", "http"} or not url.hostname or url.username is not None
            or url.password is not None or "?" in base_url or "#" in base_url
            or (url.scheme == "http" and not loopback)
            or not url.path.rstrip("/").endswith("/v1")
            or "//" in url.path or "%" in url.path
            or any(part in {".", ".."} for part in url.path.split("/"))):
        raise ValueError("baseURL must be HTTPS (or loopback HTTP) with a canonical /v1 path")
    _ = url.port  # Reject malformed ports before constructing a client.
    key_env = selected.get("apiKeyEnv")
    if key_env is not None and (not isinstance(key_env, str) or not re.fullmatch(r"[A-Z][A-Z0-9_]*", key_env)):
        raise ValueError("apiKeyEnv must name an environment variable")
    if key_env is None and not loopback:
        raise ValueError("remote endpoints require a credential binding")
    order = selected.get("providerOrder", [])
    if not isinstance(order, list) or not all(isinstance(item, str) and item.strip() == item and item for item in order):
        raise ValueError("invalid provider order")
    if url.hostname == "openrouter.ai" and not order:
        raise ValueError("OpenRouter comparisons require an explicit provider order")
    if order and url.hostname != "openrouter.ai":
        raise ValueError("provider order is only supported for OpenRouter")
    return Endpoint(name, base_url, key_env, tuple(order))


def metrics(message) -> dict:
    usage = getattr(message, "usage_metadata", None) or {}
    result = {}
    for key in ("input_tokens", "output_tokens", "total_tokens"):
        value = usage.get(key)
        if type(value) is int and value >= 0:
            result[key] = value
    # Missing accounting is unknown, never a zero-cost inference.
    return result


def probe(endpoint: Endpoint, model_name: str, max_tokens: int, timeout: float, factory=None) -> dict:
    from langchain.chat_models import init_chat_model
    from langchain_core.messages import HumanMessage, ToolMessage

    if any(item.startswith("REPLACE_") for item in endpoint.provider_order):
        raise ValueError("select a provider before executing the probe")
    api_key = os.environ.get(endpoint.api_key_env, "") if endpoint.api_key_env else "local-probe-only"
    if not api_key:
        raise ValueError("configured credential is missing")
    kwargs = dict(api_key=api_key, base_url=endpoint.base_url, max_tokens=max_tokens,
                  timeout=timeout, max_retries=0, stream_usage=True, use_responses_api=False)
    if endpoint.provider_order:
        kwargs["extra_body"] = {"provider": {"order": list(endpoint.provider_order),
                                            "allow_fallbacks": False, "require_parameters": True}}
    model = (factory or init_chat_model)(f"openai:{model_name}", **kwargs)
    tool = {"type": "function", "function": {"name": "multiply", "description": "Multiply two integers.",
        "parameters": {"type": "object", "properties": {"a": {"type": "integer"}, "b": {"type": "integer"}},
                       "required": ["a", "b"], "additionalProperties": False}}}
    bound = model.bind_tools([tool])
    messages = [HumanMessage(content="Use the multiply tool to multiply 6 by 7. After its result, reply with only the number.")]
    start = time.monotonic()
    first = bound.invoke(messages)
    calls = first.tool_calls
    valid = (len(calls) == 1 and calls[0].get("name") == "multiply"
             and calls[0].get("args") == {"a": 6, "b": 7} and bool(calls[0].get("id")))
    report = {"scope": "protocol-only", "requests": 1, "checks": {"tool_call": valid},
              "usage": [metrics(first)], "cost_usd": None}
    if not valid:
        report["passed"] = False
        return report
    second = bound.invoke(messages + [first, ToolMessage(content="42", tool_call_id=calls[0]["id"])])
    report["requests"] += 1
    report["usage"].append(metrics(second))
    report["checks"]["tool_round_trip"] = second.text.strip() == "42" and not second.tool_calls
    report["tool_round_trip_seconds"] = round(time.monotonic() - start, 3)
    start = time.monotonic()
    first_content = None
    combined = None
    stream = model.stream("Reply with only the number 42.")
    try:
        for index, chunk in enumerate(stream):
            if index >= 4096 or time.monotonic() - start > timeout:
                raise TimeoutError("stream bound exceeded")
            if chunk.text and first_content is None:
                first_content = time.monotonic() - start
            combined = chunk if combined is None else combined + chunk
    finally:
        stream.close()
    report["requests"] += 1
    report["checks"]["stream"] = combined is not None and combined.text.strip() == "42"
    report["stream_seconds"] = round(time.monotonic() - start, 3)
    report["first_content_seconds"] = round(first_content, 3) if first_content is not None else None
    report["usage"].append(metrics(combined))
    report["checks"]["usage"] = all("input_tokens" in item and "output_tokens" in item for item in report["usage"])
    report["passed"] = all(report["checks"].values())
    return report


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--profiles", type=Path, required=True)
    parser.add_argument("--endpoint", required=True)
    parser.add_argument("--model", required=True)
    parser.add_argument("--execute", action="store_true", help="make up to three model requests")
    parser.add_argument("--max-tokens", type=int, default=128)
    parser.add_argument("--timeout", type=float, default=60)
    args = parser.parse_args(argv)
    try:
        if not 1 <= args.max_tokens <= 1024 or not math.isfinite(args.timeout) or not 1 <= args.timeout <= 300:
            raise ValueError("invalid token or timeout bound")
        if not args.model.strip() or args.model != args.model.strip():
            raise ValueError("explicit model ID required")
        endpoint = load_endpoint(args.profiles, args.endpoint)
        if not args.execute:
            print(json.dumps({"scope": "configuration-only", "valid": True, "requests": 0}))
            return 0
        report = probe(endpoint, args.model, args.max_tokens, args.timeout)
        print(json.dumps(report, sort_keys=True, allow_nan=False))
        return 0 if report["passed"] else 1
    except Exception as exc:
        # SDK exceptions can contain credentials, endpoint URLs, and request data.
        print(json.dumps({"scope": "protocol-only" if args.execute else "configuration-only",
                          "passed": False, "error_type": type(exc).__name__}), file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
