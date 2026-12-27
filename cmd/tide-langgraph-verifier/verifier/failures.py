"""Why a model loop ended. The controller decides from this whether another
attempt may follow, so a limit of the worker must never look like a provider's
failure, and the other way round."""

from __future__ import annotations

from collections.abc import Iterator

import httpx
from langgraph.errors import GraphRecursionError

from verifier import run_budget

# credproxy's route classifier marks a provider credit or quota exhaustion with
# this response header; the controller halts the Project on a failure reason
# that starts with the prefix. pkg/dispatch/testdata/billing_halt_golden.json
# pins both against the Go side.
BILLING_HALT_HEADER = "X-Tide-Billing-Halt"
BILLING_HALT_REASON_PREFIX = "billing-halt:"
# The controller does not count an executor failure with this prefix as the
# Task's own, so it asks for no repair. The same golden pins it.
PROVIDER_FAILURE_REASON_PREFIX = "provider-failure:"
DEADLINE_REASON_PREFIX = "wall-clock-exhausted:"
TERMINATED_REASON_PREFIX = "terminated:"
LIMIT_REASON_PREFIX = "limit-exhausted:"

# An interrupted model call. Provider SDKs can wrap one of these, so callers
# search the cause chain and never match model output or exception messages.
TRANSPORT_ERRORS = (httpx.NetworkError, httpx.TimeoutException, httpx.RemoteProtocolError)

# EnvelopeOut.execution.endedBy (pkg/dispatch.RunEnd).
FINISHED, WALL_CLOCK, MODEL_ROUNDS = "finished", "wall-clock", "model-rounds"
REPEATED_CALLS, NO_PROGRESS = "repeated-calls", "no-progress"
PROVIDER_TIMEOUT, PROVIDER_UNAVAILABLE, BILLING = "provider-timeout", "provider-unavailable", "billing"
TERMINATED, ERROR = "terminated", "error"
BUDGET, TOKEN_LIMIT = "budget", "token-limit"


def cause_chain(exc: BaseException) -> Iterator[BaseException]:
    """LangChain may wrap a provider SDK's error, so callers search every cause."""
    seen: set[int] = set()
    current: BaseException | None = exc
    while current is not None and id(current) not in seen:
        seen.add(id(current))
        yield current
        current = current.__cause__ or current.__context__


def _status(exc: BaseException) -> int:
    status = getattr(getattr(exc, "response", None), "status_code", None)
    return status if type(status) is int else 0


def provider_failed(exc: BaseException) -> bool:
    """A lost connection, a rate limit or a server error: nothing the dispatched
    work did or can fix. Other responses can come from what the model sent."""
    return any(isinstance(current, TRANSPORT_ERRORS) or _status(current) == 429 or _status(current) >= 500 for current in cause_chain(exc))


def timed_out(exc: BaseException) -> bool:
    return any(isinstance(current, httpx.TimeoutException) and not isinstance(current, httpx.ConnectTimeout) for current in cause_chain(exc))


def billing_exhausted(exc: BaseException) -> bool:
    """Provider SDK status errors keep their HTTP response. Only the credproxy
    header counts, never provider wording."""
    for current in cause_chain(exc):
        headers = getattr(getattr(current, "response", None), "headers", None)
        if headers is not None:
            try:
                value = headers.get(BILLING_HALT_HEADER) or headers.get(BILLING_HALT_HEADER.lower())
            except Exception:  # noqa: BLE001 — an unreadable header is no evidence
                value = None
            if isinstance(value, str) and value.strip().lower() == "true":
                return True
    return False


def refused_for_now(exc: BaseException) -> bool:
    """Whether the provider certainly did not start on this request: it said that
    it is busy, or nothing answered the connection. Asking again costs nothing.
    A request that timed out may have been served and paid for."""
    return not billing_exhausted(exc) and any(
        isinstance(current, (httpx.ConnectError, httpx.ConnectTimeout)) or _status(current) in (429, 503, 529) for current in cause_chain(exc))


def retry_after(exc: BaseException) -> float:
    """The seconds a refusal asks to wait, or zero."""
    for current in cause_chain(exc):
        headers = getattr(getattr(current, "response", None), "headers", None)
        try:
            return max(0.0, float(headers.get("retry-after")))
        except (AttributeError, TypeError, ValueError):
            continue
    return 0.0


def ended_by(exc: BaseException | None) -> str:
    # The worker's own reasons first: they are certain, whatever caused them.
    from verifier import agent

    if exc is None:
        return FINISHED
    for kind, name in ((run_budget.DeadlineReached, WALL_CLOCK), (run_budget.Terminated, TERMINATED), (GraphRecursionError, MODEL_ROUNDS),
                       ((agent.RepeatedToolError, agent.RepeatedCallError), REPEATED_CALLS), (agent.NoProgressError, NO_PROGRESS)):
        if isinstance(exc, kind):
            return name
    if isinstance(exc, run_budget.SpendingLimitReached):
        return BUDGET if exc.money else TOKEN_LIMIT
    if billing_exhausted(exc):
        return BILLING
    if not provider_failed(exc):
        return ERROR
    return PROVIDER_TIMEOUT if timed_out(exc) else PROVIDER_UNAVAILABLE


def reason(exc: BaseException) -> str:
    """The failure reason of a model-calling loop. Exhausted credit is marked so
    the controller holds all new Project work, any other provider failure so it
    is not taken for a fault in the work."""
    ended = ended_by(exc)
    if ended == WALL_CLOCK:
        return f"{DEADLINE_REASON_PREFIX} {exc}"
    if ended == TERMINATED:
        return f"{TERMINATED_REASON_PREFIX} {exc}"
    if ended in (BUDGET, TOKEN_LIMIT):
        return f"{LIMIT_REASON_PREFIX} {exc}"
    text = f"agent-error: {exc}"
    if ended == BILLING:
        return f"{BILLING_HALT_REASON_PREFIX} {text}"
    return f"{PROVIDER_FAILURE_REASON_PREFIX} {text}" if ended in (PROVIDER_TIMEOUT, PROVIDER_UNAVAILABLE) else text


def terminal_reason(exc: BaseException) -> str:
    """The pkg/dispatch.TerminalReason of a loop that ended itself. Any other
    agent-loop exception keeps the caller's default."""
    ended = ended_by(exc)
    if ended in (WALL_CLOCK, MODEL_ROUNDS, BUDGET, TOKEN_LIMIT):
        return "cap_exceeded"
    return "tool_failure" if ended in (REPEATED_CALLS, NO_PROGRESS) else ""
