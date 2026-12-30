"""Named endpoint SDK and accounting contract. No direct upstream SDK fallback."""
from __future__ import annotations

import hashlib
import json
import re
import socket
import threading
import time
from urllib.parse import urlsplit

# Stage pods start the credential sidecar without a kubelet startup gate; the
# Job spec names its loopback listener here and the worker waits for it.
CREDPROXY_ADDR_ENV = "TIDE_CREDPROXY_ADDR"
# Matches the legacy startup gate's budget (30 probes, one second apart).
CREDPROXY_READY_TIMEOUT_SECONDS = 30.0

# One reply can hold a whole plan or a whole source file, and a reply cut off
# at the limit loses its tool call. The timeout fits a full reply from a server
# that generates 30 tokens a second; a profile for a slower one sets its own.
MAX_OUTPUT_TOKENS = 16384
REQUEST_TIMEOUT_SECONDS = 600
MAX_REQUEST_TIMEOUT_SECONDS = 86400

# Canonical Go struct order, pinned by the Go-emitted wire fixture.
_FIELDS = ("name", "namespaces", "protocol", "baseURL", "model", "revision", "secretName",
           "secretKey", "caSecretName", "maxConcurrent", "reserveCents", "usageMode",
           "inputCentsPerMillion", "outputCentsPerMillion", "openRouterProvider", "capacityGroup",
           "requestTimeoutSeconds")


def profile(env):
    provider = env.raw.get("provider") or {}
    ref, endpoint = provider.get("endpointRef"), provider.get("endpoint")
    if not ref and endpoint is None:
        return None
    if not isinstance(endpoint, dict) or ref != endpoint.get("name"):
        raise ValueError("unresolved inference endpoint")
    if set(endpoint) - {*_FIELDS, "digest"}:
        raise ValueError("unknown inference endpoint field")
    canonical = {k: endpoint[k] for k in _FIELDS if k in endpoint}
    encoded = json.dumps(canonical, ensure_ascii=False, separators=(",", ":")).encode()
    # Go encoding/json's HTML escaping is part of the digest wire contract.
    encoded = encoded.replace(b"&", b"\\u0026").replace(b"<", b"\\u003c").replace(b">", b"\\u003e")
    encoded = encoded.replace(b"\xe2\x80\xa8", b"\\u2028").replace(b"\xe2\x80\xa9", b"\\u2029")
    if hashlib.sha256(encoded).hexdigest() != endpoint.get("digest"):
        raise ValueError("inference endpoint digest mismatch")
    protocol = endpoint.get("protocol")
    vendor = {"anthropic": "anthropic", "openai-chat": "openai"}.get(protocol)
    if vendor is None or vendor != env.provider_vendor or endpoint.get("model") != env.provider_model:
        raise ValueError("inference endpoint protocol/model mismatch")
    url = urlsplit(endpoint["baseURL"])
    if url.scheme != "https" or not url.hostname or url.username or url.query or url.fragment:
        raise ValueError("invalid inference endpoint destination")
    if endpoint.get("usageMode") not in ("fixed", "unknown"):
        raise ValueError("invalid inference usage mode")
    if not isinstance(endpoint.get("reserveCents"), int) or endpoint["reserveCents"] < 1:
        raise ValueError("invalid inference reservation")
    seconds = endpoint.get("requestTimeoutSeconds", REQUEST_TIMEOUT_SECONDS)
    if type(seconds) is not int or not 1 <= seconds <= MAX_REQUEST_TIMEOUT_SECONDS:
        raise ValueError("invalid inference request timeout")
    return endpoint


def model_kwargs(env):
    endpoint = profile(env)
    if endpoint is None:
        return None
    if not env.raw.get("signedToken"):
        raise ValueError("named endpoint requires a dispatch token")
    wall_clock = (env.raw.get("caps") or {}).get("wallClockSeconds")
    known = type(wall_clock) is int and wall_clock > 0
    timeout = endpoint.get("requestTimeoutSeconds", REQUEST_TIMEOUT_SECONDS)
    timeout = min(timeout, wall_clock) if known else timeout
    # Fixed loopback listener: never accept an upstream URL in SDK env vars.
    # The sidecar holds upstream credentials and enforces the resolved profile.
    kwargs = {"base_url": "https://127.0.0.1:8443/" + env.provider_vendor,
              "max_retries": 0, "timeout": timeout, "max_tokens": MAX_OUTPUT_TOKENS}
    if endpoint["protocol"] == "openai-chat":
        kwargs.update(base_url=kwargs["base_url"] + "/v1", use_responses_api=False, stream_usage=True)
    if pin := endpoint.get("openRouterProvider"):
        kwargs["extra_body"] = {"provider": {"order": [pin], "only": [pin],
                                  "allow_fallbacks": False, "require_parameters": True}}
    return kwargs


_thoughts = threading.local()


def _note_thoughts(response):
    _thoughts.text = ""
    if "json" not in response.headers.get("content-type", ""):
        return
    response.read()
    try:
        message = response.json()["choices"][0]["message"]
        text = message.get("reasoning") or message.get("reasoning_content")
    except (ValueError, KeyError, IndexError, TypeError, AttributeError):
        return
    _thoughts.text = text if isinstance(text, str) else ""


def keep_thoughts(model):
    """Notes what a server reports of its model's thoughts beside each reply. The OpenAI
    client drops them, and in a reply that ended while the model was thinking there is
    nothing else."""
    client = getattr(getattr(model, "root_client", None), "_client", None)
    hooks = getattr(client, "event_hooks", None)
    if hooks is not None and _note_thoughts not in hooks["response"]:
        client.event_hooks = {**hooks, "response": [*hooks["response"], _note_thoughts]}
    return model


def thoughts():
    """The thoughts of the last reply that this thread received, or nothing."""
    return getattr(_thoughts, "text", "")


def usage(env, raw):
    e = profile(env)
    if e is None:
        return None
    counts = {wire: raw.get(key, 0) for wire, key in (
        ("inputTokens", "input_tokens"), ("outputTokens", "output_tokens"),
        ("cacheReadTokens", "cache_read_tokens"), ("cacheCreationTokens", "cache_creation_tokens"),
        ("iterations", "iterations"))}
    for key, count in counts.items():
        if type(count) is not int or count < 0:
            counts[key] = 0
    # Missing token counts do not make the bill uncertain when both rates are explicitly zero.
    free = e.get("inputCentsPerMillion") == 0 and e.get("outputCentsPerMillion") == 0
    known = e["usageMode"] == "fixed" and (free or raw.get("usage_complete") is True)
    if known:
        # Named rates include cached tokens at the stated input rate. Never
        # consult a service/vendor table for an API-compatible endpoint.
        input_count = counts["inputTokens"]  # SDK totals already include cached input
        numerator = input_count * e["inputCentsPerMillion"] + counts["outputTokens"] * e["outputCentsPerMillion"]
        cents = (numerator + 999999) // 1000000
    else:
        # Budget debit, not fabricated monetary settlement. Keep the positive
        # conservative reservation charged when cost cannot be established.
        cents = e["reserveCents"]
    return {**counts, "estimatedCostCents": cents, "endpointName": e["name"],
            "endpointDigest": e["digest"], "costUnknown": not known,
            "costSource": "endpoint-fixed-rate" if known else "reservation-unsettled"}


def await_credproxy(addr, timeout=None):
    """Block until the sidecar's listener accepts a TCP connection.

    A bound listener implies the minted CA is on disk (credproxy writes it
    before listening), the same proof the legacy startup probe used. An empty
    address means kubelet already gated the worker's start. Raises OSError when
    the listener never binds; callers fail closed before model construction.
    """
    if not addr:
        return
    host, sep, port = addr.rpartition(":")
    if not sep or not host or not port.isdigit():
        raise OSError(f"invalid credential proxy address {addr!r}")
    budget = CREDPROXY_READY_TIMEOUT_SECONDS if timeout is None else timeout
    deadline = time.monotonic() + budget
    while True:
        try:
            socket.create_connection((host, int(port)), timeout=1).close()
            return
        except OSError as exc:
            if time.monotonic() >= deadline:
                raise OSError(f"{addr} not reachable within {budget:g}s: {exc}") from exc
        time.sleep(0.05)
