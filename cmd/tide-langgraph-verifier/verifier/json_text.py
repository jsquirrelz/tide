"""Nested model output that arrives as JSON text."""

from __future__ import annotations

import json
import re
from typing import Any

_SHOWN_CHARS = 80
_STRING = re.compile(r'"(?:[^"\\]|\\.)*"')


def _unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"sent as JSON text with a duplicate key {json.dumps(key[:64])}")
        result[key] = value
    return result


def _where(text: str, pos: int) -> str:
    """What a model needs to find the mistake. The text is valid up to pos, so a
    string that ends there took a quote that was not its own."""
    start = text.find('"', 0, pos)
    # Stop at the first string that does not close, or a long one is scanned
    # again from every quote inside it.
    while start >= 0 and (string := _STRING.match(text, start, pos)):
        if string.end() == pos and len(string[0]) > 2:
            return (
                f"The string there starts with\n{string[0][1:_SHOWN_CHARS]}\nand was read up to\n{string[0][-_SHOWN_CHARS:]}\n"
                "Its own closing quote is missing, or a quote inside it is not escaped. "
                "Correct that, or write the string without quotes inside it"
            )
        start = text.find('"', string.end(), pos)
    return f"The text before it:\n{text[max(0, pos - _SHOWN_CHARS):pos]}\nand from there:\n{text[pos:pos + _SHOWN_CHARS]}"


def decoded(value: Any) -> Any:
    """The value itself, or what its JSON text holds.

    A model can write a nested object or list as text, and a server that cannot
    parse an argument passes it on as text. A schema then says only that text is
    not an object, which does not lead a model to the quote it left out. Use this
    on fields that never hold plain text.
    """
    if not isinstance(value, str):
        return value
    try:
        return json.loads(value, object_pairs_hook=_unique_object)
    except RecursionError as exc:
        raise ValueError("sent as JSON text whose nesting exceeds the parser limit") from exc
    except json.JSONDecodeError as exc:
        raise ValueError(
            f"sent as text that is not valid JSON: {exc.msg} at character {exc.pos}. {_where(value, exc.pos)}"
        ) from None
