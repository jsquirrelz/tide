"""Provider-scoped `provider.params` validation (Phase 63 D-08, PROV-01).

Successor to `internal/subagent/anthropic/subagent.go`'s `paramsAllowList` —
that Go map (`temperature`/`thinking_budget`/`top_p`/`top_k`, all four valid
only under the CLI's single Anthropic-only dispatch) dies with the
`internal/subagent/anthropic/` package this phase's CLI-deprecation removal
deletes. The fail-fast-before-construction posture is deliberately
preserved: a typo in `provider.params` is caught here, before
`init_chat_model` is ever called, with a controlled and testable error
message — never left to surface as an opaque provider-SDK `TypeError` once
the unvalidated kwarg reaches the constructor (63-RESEARCH.md §Open
Questions item 3).

Per-vendor scoping matters because these knobs are not vendor-neutral:
`thinking_budget` is an Anthropic-only concept (extended-thinking token
budget) with no OpenAI equivalent, so forwarding it to an OpenAI constructor
is a hard error here, not a silently-ignored no-op.

This module validates which KEYS may cross into a constructor, coerces
each wire-string value to the type the constructor expects, and — where the
constructor's own surface differs from the operator-facing wire key —
translates the validated value into the exact kwarg shape the pinned
constructor accepts (WR-02, Phase 63 code review: `thinking_budget` becomes
ChatAnthropic's `thinking={"type": "enabled", "budget_tokens": N}` object;
a scalar `thinking_budget` kwarg is not a ChatAnthropic field and would be
shunted into `model_kwargs`, reaching the API as an unknown top-level
request field it rejects with a 400). It deliberately does NOT validate
value RANGES (e.g. clamping temperature to 0..1) — that semantics differs
per vendor and per model and belongs to the provider SDK's own constructor,
not this allowlist.
"""

from __future__ import annotations

from typing import Any, Callable

# One entry per (vendor, param key): the coercion callable that turns the
# wire string value into the type the underlying provider constructor
# expects. A key absent from a vendor's table is not valid for that vendor,
# regardless of whether it is valid for another one — thinking_budget is the
# deliberate example: present under "anthropic", absent under "openai".
_VENDOR_PARAMS: dict[str, dict[str, Callable[[str], Any]]] = {
    "anthropic": {
        "temperature": float,
        "top_p": float,
        "top_k": int,
        "thinking_budget": int,
    },
    "openai": {
        "temperature": float,
        "top_p": float,
    },
}


class ParamsError(Exception):
    """Raised by [validate_provider_params] when a `provider.params` key is
    not allowlisted for the resolved vendor, the vendor itself is
    unrecognized, or a value cannot be coerced to its expected type. Always
    names the offending key (and, where applicable, the allowed set for the
    vendor) so the fail-fast message is controlled and testable rather than
    an incidental SDK `TypeError` surfacing after construction."""


def validate_provider_params(vendor: str, raw_params: dict[str, str]) -> dict[str, Any]:
    """Validate `raw_params` (an `EnvelopeIn.provider_params` str-to-str
    mapping) against `vendor`'s allowlist and return a kwargs mapping ready
    to splat into the vendor's chat-model constructor.

    "Ready to splat" includes kwarg-shape translation (WR-02): the
    operator-facing `thinking_budget` wire key (Anthropic-only) returns as
    ChatAnthropic's `thinking={"type": "enabled", "budget_tokens": N}`
    constructor object — the returned mapping never carries a scalar
    `thinking_budget` key, which is not a constructor field and would be
    silently shunted into `model_kwargs` (test_params.py's constructor
    contract tests pin this against the pinned langchain constructors).

    An empty `raw_params` mapping always validates successfully and returns
    `{}`, regardless of vendor — there is nothing to check.

    An unrecognized `vendor` rejects EVERY key in a non-empty `raw_params`
    (never passes them through unchecked) — `_VENDOR_PARAMS.get(vendor)`
    returns None, and the per-key loop below raises on the first key with no
    matching vendor table.

    Raises:
        ParamsError: a key is not allowlisted for `vendor` (message names
            the key and, when the vendor itself is recognized, the vendor's
            full allowed-key set), or a value fails to coerce to its
            expected type (message names the key and the raw value).
    """
    if not raw_params:
        return {}

    vendor_table = _VENDOR_PARAMS.get(vendor)

    kwargs: dict[str, Any] = {}
    for key, raw_value in raw_params.items():
        coerce = vendor_table.get(key) if vendor_table is not None else None
        if coerce is None:
            allowed = sorted(vendor_table) if vendor_table is not None else []
            raise ParamsError(
                f"param {key!r} is not allowlisted for vendor {vendor!r} "
                f"(allowed for {vendor!r}: {allowed})"
            )
        try:
            kwargs[key] = coerce(raw_value)
        except (TypeError, ValueError) as exc:
            raise ParamsError(
                f"param {key!r} value {raw_value!r} could not be coerced "
                f"for vendor {vendor!r}: {exc}"
            ) from exc

    # WR-02 kwarg-shape translation. Only ever present under "anthropic" —
    # the openai table has no thinking_budget entry, so an openai mapping
    # carrying it already raised above (the per-vendor scoping is the
    # rejection path; this is purely the accepted-key's constructor shape).
    if "thinking_budget" in kwargs:
        kwargs["thinking"] = {"type": "enabled", "budget_tokens": kwargs.pop("thinking_budget")}

    return kwargs
