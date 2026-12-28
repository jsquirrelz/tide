"""The time that one dispatch has: when it must finish, and where its time went.

The controller sends one limit, caps.wallClockSeconds, and Kubernetes kills the
Job a minute after it. A worker that is still asking its model at the limit
loses what it did, so the last part of the limit, caps.finishSeconds, is kept
back: no request and no command runs into it.
"""

from __future__ import annotations

import signal
import statistics
import threading
import time
from collections.abc import Callable, Iterator
from contextlib import contextmanager

from verifier import command_capture

# An executor has to commit its work and write its evidence. Git answers in
# milliseconds, but a loaded node can take many seconds.
FINISH_SHARE = 20
MIN_FINISH_SECONDS, MAX_FINISH_SECONDS = 10, 60
# A reply that is cut off is paid for and lost. Below this, or below the time that
# even the quickest of the last replies took, nothing is asked any more.
MIN_REQUEST_SECONDS = 15
RECENT_REPLIES = 5
# The model hears once that it should finish, with this part of the limit left or
# the time of this many of its rounds, and once more shortly before the end.
WRAP_UP_SHARE = 5
MIN_WRAP_UP_SECONDS, WRAP_UP_ROUNDS = 60, 3
LAST_CALL_SECONDS = 30
# Requests and commands respect the limit. One that does not is interrupted.
OVERRUN_SECONDS = 5


def now() -> float:
    return time.monotonic()


def pause(seconds: float) -> None:
    time.sleep(seconds)


class DeadlineReached(Exception):
    """The worker ended its own loop because its time was nearly over. This is
    no failure of the provider, whatever the last request raised."""


class SpendingLimitReached(Exception):
    """The worker ended its own loop because another reply would cost more than
    it may spend."""

    def __init__(self, message: str, *, money: bool) -> None:
        super().__init__(message)
        self.money = money


class Terminated(Exception):
    """Kubernetes asked the worker to stop."""


class Interrupt(BaseException):
    """Carries one of the two out of a request or a tool. Provider SDKs turn an
    Exception raised below them into a connection error and try again."""

    def __init__(self, error: Exception) -> None:
        super().__init__(str(error))
        self.error = error


def finish_seconds(wall_clock: object, configured: object, role: str) -> int:
    """How much of the limit is kept back to finish."""
    if type(wall_clock) is not int or wall_clock < 1:
        return 0
    if type(configured) is int and configured > 0:
        return min(configured, wall_clock // 2)
    if role != "executor":
        return 0  # Its result is one file, which the Job's grace period covers.
    return min(max(MIN_FINISH_SECONDS, min(MAX_FINISH_SECONDS, wall_clock // FINISH_SHARE)), wall_clock // 2)


# What a run may spend: the key in its caps, and how the model and the operator hear of it.
_SPENDING = {
    "costCents": "of the {limit} cents that the Project's budget had left for it",
    "inputTokens": "of its {limit} input tokens (caps.inputTokens)",
    "outputTokens": "of its {limit} output tokens (caps.outputTokens)",
}


class RunBudget:
    def __init__(self, seconds: object = 0, finish: int = 0) -> None:
        self.seconds: int = seconds if type(seconds) is int and seconds > 0 else 0
        self.finish = finish if self.seconds else 0
        self.started = now()
        self.replies: list[float] = []
        self.model_seconds = self.tool_seconds = self.waited_seconds = 0.0
        self.last_request: dict[str, float] = {}
        self._mark: float | None = None
        self._asking = False
        self._said: set[str] = set()
        self.limits: dict[str, int] = {}
        self.spent = dict.fromkeys(_SPENDING, 0)
        self._last_reply = dict.fromkeys(_SPENDING, 0)
        self.price: Callable[[dict[str, int]], int | None] = lambda tokens: None
        self.tokens = {"input_tokens": 0, "output_tokens": 0, "cache_read_tokens": 0, "cache_creation_tokens": 0}

    def limit_spending(self, caps: dict, price: Callable[[dict[str, int]], int | None]) -> None:
        """price turns the tokens of a run into cents, or nothing when nobody
        knows what they cost."""
        self.limits = {name: caps[name] for name in _SPENDING if type(caps.get(name)) is int and caps[name] > 0}
        self.price = price

    def count_tokens(self) -> None:
        """self.tokens holds one more reply."""
        cents = self.price(self.tokens) if "costCents" in self.limits else None
        spent = {"costCents": cents or 0, "inputTokens": self.tokens["input_tokens"], "outputTokens": self.tokens["output_tokens"]}
        self._last_reply = {name: spent[name] - self.spent[name] for name in spent}
        self.spent = spent

    def _affordable(self) -> tuple[float, str]:
        """How many replies like the last one, or like the average one if that is
        more, fit into the tightest limit, and which limit that is."""
        tightest, which = float("inf"), ""
        for name, limit in self.limits.items():
            each = max(self._last_reply[name], self.spent[name] / max(1, len(self.replies)))
            if each > 0 and (limit - self.spent[name]) / each < tightest:
                tightest, which = (limit - self.spent[name]) / each, name
        return tightest, which

    def check_spending(self, rounds_left: int) -> int:
        """The replies that are left, by rounds and by money."""
        affordable, which = self._affordable()
        if affordable < 1:
            raise SpendingLimitReached(
                f"used {self.spent[which]} {_SPENDING[which].format(limit=self.limits[which])}, and another reply costs about {self._last_reply[which]}",
                money=which == "costCents")
        return int(min(rounds_left, affordable))

    def elapsed(self) -> float:
        return now() - self.started

    def left(self) -> float:
        """Seconds until the limit, or infinity without one."""
        return self.seconds - self.elapsed() if self.seconds else float("inf")

    def working(self) -> float:
        """Seconds until the worker has to finish."""
        return self.left() - self.finish

    def within(self, limit: float) -> float:
        """How long a request or a command may run that would otherwise get `limit`."""
        return min(limit, max(1, self.working()))

    def typical_reply(self) -> float:
        return statistics.median(self.replies[-RECENT_REPLIES:]) if self.replies else 0.0

    def too_late(self) -> str:
        """Why another request is pointless, or nothing. Only the time of the last
        replies counts, not that of commands: the next reply may be the summary
        that ends the run."""
        if not self.seconds:
            return ""
        needed = max(min(MIN_REQUEST_SECONDS, self.seconds / FINISH_SHARE), min(self.replies[-RECENT_REPLIES:])) if self.replies else 0
        if self.working() > needed:
            return ""
        return (f"used {self.elapsed():.0f} of its {self.seconds} seconds (caps.wallClockSeconds). "
                f"Another reply takes {needed:.0f} or more, and the last {self.finish} are kept to finish")

    def notice(self, rounds_left: int, rounds: int) -> str:
        """What to tell the model about the time that is left, once per threshold."""
        spent = (self.model_seconds + self.tool_seconds) / len(self.replies) if self.replies else 0
        soon = min(max(MIN_WRAP_UP_SECONDS, self.seconds / WRAP_UP_SHARE, WRAP_UP_ROUNDS * spent), self.seconds / 2)
        last = min(max(LAST_CALL_SECONDS, 2 * self.typical_reply()), soon / 2)
        few = max(WRAP_UP_ROUNDS, rounds // 10)
        working = self.working()
        for name, late in (("last", working <= last or rounds_left <= 1), ("soon", working <= soon or rounds_left <= few)):
            if late and rounds_left < rounds and name not in self._said:
                self._said |= {name, "soon"}
                left = f"{rounds_left} {'reply' if rounds_left == 1 else 'replies'}"
                if working != float("inf"):
                    left = f"{_spoken(working)} and at most {left}"
                return f"{'This is close to your last reply. ' if name == 'last' else ''}This run ends soon: {left} are left."
        return ""

    def asking(self, limit: float, timeout: float) -> None:
        """A request starts. The time since the last reply went into tools."""
        started = now()
        if self._mark is not None:
            self.tool_seconds += started - self._mark
        self._mark, self._asking = started, True
        self.last_request = {"remaining": self.left(), "limit": limit, "timeout": timeout, "seconds": 0.0}

    def answered(self, *, reply: bool) -> float:
        ended = now()
        took = ended - (self._mark if self._mark is not None else ended)
        self._mark, self._asking = ended, False
        self.model_seconds += took
        self.last_request["seconds"] = took
        if reply:
            self.replies.append(took)
        return took

    def stop(self) -> None:
        """The loop is over. What passed since the last reply went into its tools,
        unless a request was cut off."""
        if self._asking:
            self.answered(reply=False)
        if self._mark is not None:
            self.tool_seconds += now() - self._mark
            self._mark = None

    def wait(self, seconds: float) -> None:
        pause(seconds)
        ended = now()
        self.waited_seconds += ended - (self._mark if self._mark is not None else ended)
        self._mark = ended


def _spoken(seconds: float) -> str:
    return f"about {max(1, round(seconds / 60))} minutes" if seconds >= 90 else f"about {max(1, int(seconds))} seconds"


_current = RunBudget()
_beside = threading.local()
_merging = threading.Lock()
_terminated = False
_interruptible = False


def current() -> RunBudget:
    return getattr(_beside, "budget", None) or _current


@contextmanager
def beside() -> Iterator[None]:
    """For requests of this thread that run beside others of the same dispatch.

    They have the dispatch's clock and limits and books of their own, since the books
    know one open request. What they hold is added to the dispatch's when they end."""
    whole = _current
    own = _beside.budget = RunBudget(whole.seconds, whole.finish)
    own.started, own.limits, own.price, own.replies = whole.started, whole.limits, whole.price, list(whole.replies)
    known = len(own.replies)
    try:
        yield
    finally:
        _beside.budget = None
        own.stop()
        with _merging:
            whole.replies += own.replies[known:]
            whole.model_seconds += own.model_seconds
            whole.waited_seconds += own.waited_seconds
            for key, count in own.tokens.items():
                whole.tokens[key] += count
            whole.count_tokens()


def begin(seconds: object, finish: int = 0) -> RunBudget:
    """Start one dispatch's clock."""
    global _current
    command_capture.allow()
    _current = RunBudget(seconds, finish)
    return _current


def _stop(error: Exception) -> None:
    interrupt = Interrupt(error)
    if not command_capture.stop(interrupt):
        raise interrupt


def _on_terminate(signum: int, frame: object) -> None:  # noqa: ARG001
    global _terminated
    _terminated = True
    if _interruptible:
        _stop(Terminated(f"stopped from outside after {_current.elapsed():.0f} seconds"))


def _on_overrun(signum: int, frame: object) -> None:  # noqa: ARG001
    if _interruptible:
        _stop(DeadlineReached(f"used {_current.elapsed():.0f} of its {_current.seconds} seconds (caps.wallClockSeconds): a request or a command ran past its own limit"))


@contextmanager
def signals() -> Iterator[None]:
    """Hear SIGTERM for as long as the process works. As the container's first
    process it would not get one at all otherwise, only the SIGKILL that follows.
    Outside [interruptible] the signal is noted: the worker is finishing already."""
    global _terminated
    _terminated = False
    if threading.current_thread() is not threading.main_thread():
        yield
        return
    before = signal.signal(signal.SIGTERM, _on_terminate), signal.signal(signal.SIGALRM, _on_overrun)
    try:
        yield
    finally:
        signal.signal(signal.SIGTERM, before[0])
        signal.signal(signal.SIGALRM, before[1])


@contextmanager
def uninterrupted() -> Iterator[None]:
    """A step inside the loop that must not stop halfway, such as a Git write,
    which would leave its lock behind. A signal that arrives meanwhile counts
    once the step is done."""
    global _interruptible
    before, _interruptible = _interruptible, False
    try:
        yield
    finally:
        _interruptible = before
    if before and _terminated:
        raise Interrupt(Terminated(f"stopped from outside after {_current.elapsed():.0f} seconds"))


@contextmanager
def interruptible() -> Iterator[None]:
    """The model loop. SIGTERM ends it, and so does the clock when a request or a
    command does not keep to the time it was given."""
    global _interruptible
    if threading.current_thread() is not threading.main_thread():
        try:
            yield
        finally:
            _current.stop()
        return
    if _terminated:
        raise Interrupt(Terminated("stopped from outside before its first request"))
    if _current.seconds:
        signal.setitimer(signal.ITIMER_REAL, max(1, _current.working()) + OVERRUN_SECONDS)
    _interruptible = True
    try:
        yield
    finally:
        _interruptible = False
        signal.setitimer(signal.ITIMER_REAL, 0)
        _current.stop()
