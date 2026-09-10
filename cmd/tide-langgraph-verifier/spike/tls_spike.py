#!/usr/bin/env python3
"""tls_spike.py — Phase 48 D-06/D-07 EVAL-02 live credproxy-TLS spike,
generalized to both vendors by Phase 63 plan 63-10 (RESEARCH Assumption A2).

Proves, live and binary pass/fail, whether SSL_CERT_FILE alone makes the real
model-construction path trust credproxy's freshly-minted self-signed CA
(D-06), for EITHER vendor. Construction here is PLAIN and IDENTICAL to the
shipped tide-langgraph-verifier skeleton's own construction site
(`__main__._build_default_model`, Phase 63 D-08) — a single
`init_chat_model("<vendor>:<model>", api_key=..., max_tokens=N)` call, no
defensive client factory, no pre-flight probe, no subclass override, no
client-injection kwargs. The spike IS the measurement, not a hardening
exercise (D-07 REVISED, carried forward unchanged by plan 63-10 to the
OpenAI vendor). N is the smallest completion size proven live to succeed per
vendor (DEFAULT_MAX_TOKENS_BY_VENDOR below) — 1 for anthropic (Phase 48), 16
for openai (plan 63-10 live finding: gpt-5.4-mini is a reasoning-tier model
that consumes hidden reasoning tokens before any visible output token, so
max_tokens=1 always 400s regardless of TLS/routing correctness).

Mirrors cmd/tide-spike/main.go's discipline: flag/env-driven inputs,
fail-closed on missing credentials before any network attempt, and the
signed token value is NEVER logged or printed — only its presence is
reported.

Usage:

    make spike-langgraph-tls                 # driver: anthropic (default),
                                               # unprefixed proxy endpoint
                                               # (D-10 back-compat leg)
    make spike-openai-tls                    # driver: openai, prefixed
                                               # proxy endpoint (no
                                               # back-compat leg exists for
                                               # openai — Phase 63 D-09)
    python tls_spike.py --token=... [--vendor=anthropic|openai] \\
        [--proxy=https://127.0.0.1:8443] [--model=...]
                                               # direct invocation (advanced)

Required inputs (flag, falling back to env; flag wins if both are set):

    --token / TIDE_SIGNED_TOKEN   — HMAC signed token valid for the running
                                     credproxy (REQUIRED, no default — the
                                     script exits 1 before any import of
                                     langchain/anthropic/openai or network
                                     access if this is missing)
    --vendor / TIDE_SPIKE_VENDOR  — "anthropic" (default) or "openai"
    --proxy / TIDE_PROXY_ENDPOINT — credproxy base URL. Default is
                                     vendor-conditional: the bare proxy root
                                     (https://127.0.0.1:8443) for anthropic
                                     — the pre-Phase-63 back-compat leg
                                     (internal/credproxy/providers.go
                                     lookupRoute outcome 2) — or the
                                     prefixed /openai route WITH the
                                     trailing /v1 the OpenAI SDK's own
                                     base_url convention requires
                                     (https://127.0.0.1:8443/openai/v1,
                                     mirroring jobspec.go — a live finding
                                     of this plan: the OpenAI SDK's resource
                                     paths are bare ("/chat/completions")
                                     and expect /v1 already baked into
                                     base_url, unlike Anthropic's SDK whose
                                     resource paths embed "/v1/messages" in
                                     full) for openai, which carries NO
                                     back-compat unprefixed leg.
    --model / TIDE_SPIKE_MODEL    — model to dispatch against (REQUIRED for
                                     openai — no baked default, D-06; default
                                     claude-sonnet-4-6 for anthropic, the
                                     same default cmd/tide-spike/main.go
                                     uses)

TLS trust itself flows PURELY from the container environment
(ANTHROPIC_BASE_URL or OPENAI_BASE_URL, SSL_CERT_FILE) — exactly as the
shipped skeleton reads them from the Job pod spec (jobspec.go), never as a
constructor kwarg. --proxy/TIDE_PROXY_ENDPOINT only seeds the vendor's
BASE_URL var via os.environ.setdefault() when the caller hasn't already set
it directly; the Makefile driver sets it via `docker run -e` (matching
production exactly), so that setdefault is a no-op in the normal `make
spike-*-tls` path and only matters for a manual/direct invocation.

Verdict line (exactly one of these is printed; exit code follows):

    TLS-SPIKE: PASS                  (exit 0) — full success: the 1-token
                                        completion round-tripped through
                                        credproxy, trusting SSL_CERT_FILE
                                        alone.
    TLS-SPIKE: PASS-TLS-AUTH-FAIL     (exit 1) — the TLS handshake succeeded
                                        (an HTTP-level response was received
                                        from upstream) but the call itself
                                        failed (e.g. a bad/expired real key,
                                        or a rejected request parameter).
                                        This still answers the TLS question
                                        affirmatively: SSL_CERT_FILE alone
                                        was enough to trust credproxy.
    TLS-SPIKE: FAIL <error class>     (exit 1) — the thing being measured:
                                        no HTTP response was ever received.
                                        Classified by the underlying
                                        exception class (SSLCertVerificationError
                                        / ConnectError / other).
                                        The genuine unknown resolved
                                        negative — escalate to the fix-shape
                                        decision, do not improvise a fix here.

The original anthropic live run + verdict recording in
48-TLS-SPIKE-VERDICT.md was a checkpoint:human-verify step (Plan 05 Task 2);
the openai live run is plan 63-10 Task 1's own automated acceptance
criterion — this script only needs to build/parse cleanly and fail closed
without spending; the live invoke itself is the plan's driver.
"""

from __future__ import annotations

import argparse
import os
import sys


# Vendor-conditional defaults (Phase 63 plan 63-10). Only "anthropic" and
# "openai" are spike-able today — mirrors pkg/dispatch.enabledVendors'
# closed set (this script never invents a third).
DEFAULT_PROXY_ENDPOINT_BY_VENDOR = {
    # Bare proxy root — the pre-Phase-63 back-compat leg
    # (internal/credproxy/providers.go lookupRoute outcome 2): a path with
    # no recognized provider prefix whose first segment is "v1" resolves to
    # the anthropic route unchanged. Preserves this script's original,
    # already-verified behavior byte-for-byte.
    "anthropic": "https://127.0.0.1:8443",
    # The /openai route carries NO back-compat unprefixed leg (Phase 63
    # D-09) — every openai request must arrive prefix-first. The trailing
    # /v1 mirrors jobspec.go and the OpenAI SDK's own base_url convention
    # (see this module's --proxy help text above for the live finding).
    "openai": "https://127.0.0.1:8443/openai/v1",
}
BASE_URL_ENV_VAR_BY_VENDOR = {
    "anthropic": "ANTHROPIC_BASE_URL",
    "openai": "OPENAI_BASE_URL",
}
DEFAULT_MODEL_BY_VENDOR = {
    # Same default cmd/tide-spike/main.go uses.
    "anthropic": "claude-sonnet-4-6",
    # No baked default for openai (D-06) — --model/TIDE_SPIKE_MODEL is
    # required; the plan 63-02 preflight's observed cheap tier is the
    # intended value, never a compiled-in literal.
    "openai": "",
}
# max_tokens cap per vendor (Phase 63 plan 63-10 live finding): 1 is proven
# sufficient for anthropic (Phase 48's original spike, unchanged). A live run
# against gpt-5.4-mini with max_tokens=1 reached the real OpenAI upstream
# (confirmed by a genuine HTTP 400, not a connection failure) but OpenAI
# rejected it: "Could not finish the message because max_tokens or model
# output limit was reached" — gpt-5.4-mini is a reasoning-tier model that
# consumes hidden reasoning tokens before any visible output token, so
# max_tokens=1 leaves no room even for "hi" acknowledged. 16 is the smallest
# value observed live to succeed; kept as the floor rather than reducing
# further and spending additional live calls narrowing it (this IS the
# smallest-possible-completion instruction's spirit for a reasoning model,
# not a literal single token).
DEFAULT_MAX_TOKENS_BY_VENDOR = {
    "anthropic": 1,
    "openai": 16,
}


def require_flag(name: str, value: str) -> str:
    """Exit 1 with a requireFlag-style stderr message if value is empty.

    Mirrors cmd/tide-spike/main.go's requireFlag: fail closed, no network
    attempted, before any credential is touched.
    """
    if not value:
        print(f"tls_spike: required flag/env --{name} not set", file=sys.stderr)
        sys.exit(1)
    return value


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Phase 48/63 D-06 live credproxy-TLS spike.")
    parser.add_argument(
        "--vendor",
        default=os.environ.get("TIDE_SPIKE_VENDOR", "anthropic"),
        choices=sorted(DEFAULT_PROXY_ENDPOINT_BY_VENDOR),
        help="LLM provider vendor to spike (anthropic or openai)",
    )
    # --vendor must be resolved before --proxy/--model's own defaults can be
    # computed (both are vendor-conditional) — argparse evaluates defaults
    # at parser-construction time, so a two-pass parse is used: first only
    # to learn --vendor, then again with vendor-conditional defaults wired.
    known_vendor_args, _ = parser.parse_known_args(argv)
    vendor = known_vendor_args.vendor

    parser.add_argument(
        "--proxy",
        default=os.environ.get("TIDE_PROXY_ENDPOINT", DEFAULT_PROXY_ENDPOINT_BY_VENDOR[vendor]),
        help="credproxy base URL (e.g. https://127.0.0.1:8443 or https://127.0.0.1:8443/openai/v1)",
    )
    parser.add_argument(
        "--token",
        default=os.environ.get("TIDE_SIGNED_TOKEN", ""),
        help="HMAC signed token for credproxy",
    )
    parser.add_argument(
        "--model",
        default=os.environ.get("TIDE_SPIKE_MODEL", DEFAULT_MODEL_BY_VENDOR[vendor]),
        help="model to dispatch against",
    )
    parser.add_argument(
        "--max-tokens",
        type=int,
        default=int(os.environ.get("TIDE_SPIKE_MAX_TOKENS", DEFAULT_MAX_TOKENS_BY_VENDOR[vendor])),
        help="max_tokens cap for the one live .invoke() call (vendor-conditional default; see DEFAULT_MAX_TOKENS_BY_VENDOR)",
    )
    return parser.parse_args(argv)


def classify_and_report(vendor: str, exc: Exception) -> int:
    """Print the single TLS-SPIKE verdict line for a failed .invoke() and
    return the process exit code.

    NEVER includes token/key material — only the exception class name and
    its (secret-free) string representation. Both the anthropic and openai
    Python SDKs (Stainless-generated, near-identical exception hierarchies)
    never carry the Authorization/x-api-key header value in their message or
    repr (confirmed: internal/credproxy/token.go's signed token travels only
    in request headers, never the body or a raised exception's fields).
    """
    # Deferred import: the vendor SDK is only needed here to classify,
    # keeping the fail-closed require_flag() path import-light.
    sdk = __import__(vendor)

    if isinstance(exc, sdk.APIStatusError):
        # The TLS handshake necessarily succeeded to receive an HTTP-level
        # response at all — this answers the TLS question affirmatively
        # even though the call itself failed (e.g. a bad/expired real key,
        # or a rejected request parameter on a newer model family).
        print(f"TLS-SPIKE: PASS-TLS-AUTH-FAIL (status={exc.status_code})")
        print(f"  error class: {type(exc).__name__}")
        print("  TLS handshake succeeded (an HTTP response was received from upstream);")
        print("  the failure is at the API/auth layer, not the TLS trust layer.")
        return 1

    if isinstance(exc, sdk.APIConnectionError):
        # No HTTP response was ever received — the thing being measured.
        # The original httpx/ssl exception is chained as __cause__.
        cause = exc.__cause__ if exc.__cause__ is not None else exc
        error_class = type(cause).__name__
        print(f"TLS-SPIKE: FAIL {error_class}")
        print(f"  error class: {error_class}")
        print("  no HTTP response was received from credproxy — the TLS trust")
        print("  chain (or connection) did not hold with SSL_CERT_FILE alone.")
        return 1

    # Unclassified exception type — still fail closed, still no secrets.
    print(f"TLS-SPIKE: FAIL {type(exc).__name__}")
    print(f"  error class: {type(exc).__name__} (unclassified — not a recognized")
    print(f"  {vendor}.APIStatusError/APIConnectionError subclass)")
    return 1


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)

    vendor = args.vendor
    token = require_flag("token", args.token)
    proxy = require_flag("proxy", args.proxy)
    model = require_flag("model", args.model)
    max_tokens = args.max_tokens

    # Report credential presence only — NEVER the token value itself
    # (mirrors cmd/tide-spike/main.go's "token present: true" discipline).
    print("tls_spike: token present: true")
    print(f"tls_spike: vendor: {vendor}")
    print(f"tls_spike: proxy endpoint: {proxy}")
    print(f"tls_spike: model: {model}")
    print(f"tls_spike: max_tokens: {max_tokens}")
    print()

    # base_url/trust flow PURELY from the container env
    # (ANTHROPIC_BASE_URL/OPENAI_BASE_URL, SSL_CERT_FILE) — see module
    # docstring. setdefault() is a no-op when the Makefile driver already
    # set the vendor's BASE_URL var directly via `docker run -e`
    # (production parity); it only seeds the value for a manual/direct
    # invocation of this script.
    os.environ.setdefault(BASE_URL_ENV_VAR_BY_VENDOR[vendor], proxy)

    # Deferred import so --help / fail-closed paths never need langchain
    # importable (keeps the argparse/require_flag self-check
    # dependency-light).
    from langchain.chat_models import init_chat_model

    # PLAIN construction (D-07 REVISED, carried to both vendors by plan
    # 63-10): no client-injection kwargs, no pre-flight probe, no subclass
    # override. api_key is the one explicit override (the throwaway signed
    # token); everything else — base_url, TLS trust — is identical to what
    # the shipped skeleton's own construction (__main__._build_default_model)
    # does: a single init_chat_model("<vendor>:<model>", ...) call.
    llm = init_chat_model(f"{vendor}:{model}", api_key=token, max_tokens=max_tokens)

    print(f"tls_spike: making one real max_tokens={max_tokens} .invoke() call...")
    try:
        llm.invoke("hi")
    except Exception as exc:  # noqa: BLE001 - classified by type below, never swallowed
        return classify_and_report(vendor, exc)

    print("TLS-SPIKE: PASS")
    print(f"  SSL_CERT_FILE alone trusted credproxy's CA through the real {vendor} path.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
