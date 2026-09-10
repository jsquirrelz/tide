"""Tests for verifier.params — the provider-scoped `provider.params`
allowlist + validation (Phase 63 D-08, PROV-01), successor to the retired Go
`paramsAllowList` in `internal/subagent/anthropic/subagent.go`."""

from __future__ import annotations

import warnings

import pytest

from verifier.params import ParamsError, validate_provider_params


def test_empty_params_validates_to_empty_kwargs() -> None:
    assert validate_provider_params("anthropic", {}) == {}
    assert validate_provider_params("openai", {}) == {}
    assert validate_provider_params("unknown-vendor", {}) == {}


@pytest.mark.parametrize(
    ("key", "raw_value", "expected"),
    [
        ("temperature", "0.7", 0.7),
        ("top_p", "0.9", 0.9),
        ("top_k", "40", 40),
    ],
)
def test_anthropic_allows_temperature_top_p_top_k(key: str, raw_value: str, expected: object) -> None:
    kwargs = validate_provider_params("anthropic", {key: raw_value})

    assert kwargs == {key: expected}


@pytest.mark.parametrize(
    ("key", "raw_value", "expected"),
    [
        ("temperature", "0.5", 0.5),
        ("top_p", "0.8", 0.8),
    ],
)
def test_openai_allows_temperature_top_p(key: str, raw_value: str, expected: object) -> None:
    kwargs = validate_provider_params("openai", {key: raw_value})

    assert kwargs == {key: expected}


def test_thinking_budget_translates_to_thinking_object_for_anthropic() -> None:
    """WR-02 (Phase 63 code review): langchain-anthropic's ChatAnthropic has
    no `thinking_budget` constructor field — extended thinking is configured
    via a `thinking={"type": "enabled", "budget_tokens": N}` object. A scalar
    `thinking_budget` kwarg is shunted into `model_kwargs` (with only a
    UserWarning) and forwarded to the API as an unknown top-level request
    field the Anthropic API rejects with a 400 — the budget never applied,
    every such dispatch failing closed. The allowlist keeps the operator-
    facing `provider.params.thinking_budget` wire key; the translation to
    the constructor's shape happens here, at the validation boundary."""
    kwargs = validate_provider_params("anthropic", {"thinking_budget": "1024"})

    assert kwargs == {"thinking": {"type": "enabled", "budget_tokens": 1024}}
    assert "thinking_budget" not in kwargs


def test_thinking_budget_rejected_for_openai() -> None:
    """thinking_budget is an Anthropic-only concept — forwarding it to an
    OpenAI constructor is a hard, controlled error, never a silent pass or
    an opaque provider-SDK TypeError."""
    with pytest.raises(ParamsError) as excinfo:
        validate_provider_params("openai", {"thinking_budget": "1024"})

    message = str(excinfo.value)
    assert "thinking_budget" in message
    assert "openai" in message


def test_unknown_key_rejected_for_known_vendor_names_key_and_allowed_set() -> None:
    with pytest.raises(ParamsError) as excinfo:
        validate_provider_params("anthropic", {"frobnicate": "1"})

    message = str(excinfo.value)
    assert "frobnicate" in message
    assert "temperature" in message
    assert "top_p" in message
    assert "top_k" in message
    assert "thinking_budget" in message


def test_unknown_key_rejected_for_every_vendor() -> None:
    with pytest.raises(ParamsError):
        validate_provider_params("anthropic", {"bogus": "1"})
    with pytest.raises(ParamsError):
        validate_provider_params("openai", {"bogus": "1"})


def test_unknown_vendor_rejects_a_key_valid_for_a_known_vendor() -> None:
    """A key valid under anthropic/openai must still be rejected outright
    for an unrecognized vendor — never passed through unchecked."""
    with pytest.raises(ParamsError) as excinfo:
        validate_provider_params("some-future-vendor", {"temperature": "0.7"})

    assert "temperature" in str(excinfo.value)
    assert "some-future-vendor" in str(excinfo.value)


def test_unknown_vendor_rejects_every_key_in_a_multi_key_mapping() -> None:
    with pytest.raises(ParamsError):
        validate_provider_params("some-future-vendor", {"temperature": "0.7", "top_p": "0.9"})


def test_non_coercible_value_rejected_with_named_error() -> None:
    with pytest.raises(ParamsError) as excinfo:
        validate_provider_params("anthropic", {"temperature": "not-a-number"})

    message = str(excinfo.value)
    assert "temperature" in message
    assert "not-a-number" in message


def test_non_coercible_int_value_rejected_for_top_k() -> None:
    with pytest.raises(ParamsError) as excinfo:
        validate_provider_params("anthropic", {"top_k": "3.5"})

    assert "top_k" in str(excinfo.value)


def test_validated_values_are_coerced_off_wire_strings_not_left_as_strings() -> None:
    kwargs = validate_provider_params("anthropic", {"temperature": "0.7", "top_k": "40"})

    assert isinstance(kwargs["temperature"], float)
    assert isinstance(kwargs["top_k"], int)
    assert kwargs["temperature"] == 0.7
    assert kwargs["top_k"] == 40


def test_multiple_valid_keys_all_returned() -> None:
    kwargs = validate_provider_params(
        "anthropic", {"temperature": "0.5", "top_p": "0.9", "top_k": "20", "thinking_budget": "2048"}
    )

    assert kwargs == {
        "temperature": 0.5,
        "top_p": 0.9,
        "top_k": 20,
        "thinking": {"type": "enabled", "budget_tokens": 2048},
    }


# ---------- constructor contract (Phase 63 code review WR-02) ----------
#
# validate_provider_params' return value is documented as "ready to splat
# into the vendor's chat-model constructor" — these tests hold it to that
# contract against the PINNED langchain constructors (the exact splat
# `__main__._build_default_model` performs), not just as a dict shape.
# `warnings.simplefilter("error")` is load-bearing: langchain-core does NOT
# raise on an unknown constructor kwarg — it warns and shunts the kwarg into
# `model_kwargs`, silently forwarding it to the API as an unknown top-level
# request field the provider rejects. Escalating the warning plus asserting
# `model_kwargs` stays empty is what catches a kwarg-shape break (the
# original `thinking_budget=N` scalar) at test time instead of live.


def _construct_model(vendor: str, model: str, kwargs: dict) -> object:
    from langchain.chat_models import init_chat_model

    with warnings.catch_warnings():
        warnings.simplefilter("error")
        return init_chat_model(f"{vendor}:{model}", api_key="test-key", **kwargs)


def test_anthropic_validated_params_construct_with_no_model_kwargs_shunt() -> None:
    kwargs = validate_provider_params(
        "anthropic",
        {"temperature": "1.0", "top_p": "0.9", "top_k": "20", "thinking_budget": "1024"},
    )

    model = _construct_model("anthropic", "claude-haiku-4-5", kwargs)

    assert model.model_kwargs == {}
    assert model.thinking == {"type": "enabled", "budget_tokens": 1024}
    assert model.top_k == 20
    assert model.top_p == 0.9


def test_openai_validated_params_construct_with_no_model_kwargs_shunt() -> None:
    kwargs = validate_provider_params("openai", {"temperature": "0.5", "top_p": "0.8"})

    model = _construct_model("openai", "gpt-5.4-mini", kwargs)

    assert model.model_kwargs == {}
    assert model.top_p == 0.8
