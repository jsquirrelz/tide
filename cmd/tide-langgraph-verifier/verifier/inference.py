"""Named endpoint SDK and accounting contract. No direct upstream SDK fallback."""
from __future__ import annotations

import hashlib
import json
import re
from urllib.parse import urlsplit

# Canonical Go struct order, pinned by the Go-emitted wire fixture.
_FIELDS = ("name", "namespaces", "protocol", "baseURL", "model", "revision", "secretName",
           "secretKey", "caSecretName", "maxConcurrent", "reserveCents", "usageMode",
           "inputCentsPerMillion", "outputCentsPerMillion", "openRouterProvider")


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
    return endpoint


def model_kwargs(env):
    endpoint = profile(env)
    if endpoint is None:
        return None
    if not env.raw.get("signedToken"):
        raise ValueError("named endpoint requires a dispatch token")
    # Fixed loopback listener: never accept an upstream URL in SDK env vars.
    # The sidecar holds upstream credentials and enforces the resolved profile.
    kwargs = {"base_url": "https://127.0.0.1:8443/" + env.provider_vendor,
              "max_retries": 0, "timeout": 60, "max_tokens": 4096}
    if endpoint["protocol"] == "openai-chat":
        kwargs.update(base_url=kwargs["base_url"] + "/v1", use_responses_api=False, stream_usage=True)
    if pin := endpoint.get("openRouterProvider"):
        kwargs["extra_body"] = {"provider": {"order": [pin], "only": [pin],
                                  "allow_fallbacks": False, "require_parameters": True}}
    return kwargs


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
    known = e["usageMode"] == "fixed" and raw.get("usage_complete") is True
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
