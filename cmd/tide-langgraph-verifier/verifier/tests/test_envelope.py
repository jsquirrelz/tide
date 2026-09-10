"""Tests for verifier.envelope — the wire-shape re-implementation + strict
validation (D-03)."""

from __future__ import annotations

import json
import stat
import threading
from pathlib import Path

import pytest

from verifier import envelope, redact
from verifier.tests.conftest import ENVELOPE_IN_GOLDEN_FIXTURE, ENVELOPE_OUT_GOLDEN_FIXTURE


def _write_stub_with_timeout(timeout: float = 8.0, **kwargs) -> bool:
    """Run write_termination_stub on a daemon thread and join with a timeout.

    Returns True if it returned, False if it was still running at `timeout` —
    the direct regression proof for WR-01 (a spinning truncation loop never
    joins). Duplicated from test_verdict.py's identical helper — no
    cross-test-module imports exist in this package today, so this module
    carries its own copy rather than establishing a new import edge."""
    done = threading.Event()

    def _run() -> None:
        envelope.write_termination_stub(**kwargs)
        done.set()

    worker = threading.Thread(target=_run, daemon=True)
    worker.start()
    worker.join(timeout)
    return done.is_set()


def test_read_envelope_in_valid_round_trip(tmp_path: Path, envelope_in_dict) -> None:
    payload = envelope_in_dict()
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.task_uid == payload["taskUID"]
    assert env.role == payload["role"]
    assert env.level == payload["level"]
    assert env.prompt == payload["prompt"]
    assert env.provider_vendor == payload["provider"]["vendor"]
    assert env.provider_model == payload["provider"]["model"]
    # No "rung" key in the default fixture -> the never-KeyError, never-None
    # default (Phase 57 D-G1).
    assert env.rung == ""


def test_read_envelope_in_rejects_skewed_api_version(tmp_path: Path, envelope_in_dict) -> None:
    payload = envelope_in_dict(apiVersion="dispatch.tideproject.k8s/v1alpha2")
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    with pytest.raises(envelope.EnvelopeError, match="v1alpha1"):
        envelope.read_envelope_in(in_path)


def test_read_envelope_in_rejects_wrong_kind(tmp_path: Path, envelope_in_dict) -> None:
    payload = envelope_in_dict(kind="TaskEnvelopeOut")
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    with pytest.raises(envelope.EnvelopeError, match="TaskEnvelopeIn"):
        envelope.read_envelope_in(in_path)


def test_read_envelope_in_rejects_malformed_json(tmp_path: Path) -> None:
    in_path = tmp_path / "in.json"
    in_path.write_text("{not valid json")

    with pytest.raises(envelope.EnvelopeError):
        envelope.read_envelope_in(in_path)


def test_read_envelope_in_missing_file_raises_missing_error(tmp_path: Path) -> None:
    missing_path = tmp_path / "does-not-exist.json"

    with pytest.raises(envelope.EnvelopeMissingError):
        envelope.read_envelope_in(missing_path)


@pytest.mark.parametrize("bad_provider", ["anthropic", 42, ["anthropic"]])
def test_read_envelope_in_rejects_non_object_provider(
    tmp_path: Path, envelope_in_dict, bad_provider
) -> None:
    """WR-01 regression: a non-object `provider` (string/number/array) must
    raise EnvelopeError (the fail-closed path), never an uncaught
    AttributeError that skips the structured termination stub."""
    payload = envelope_in_dict(provider=bad_provider)
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    with pytest.raises(envelope.EnvelopeError, match="provider"):
        envelope.read_envelope_in(in_path)


def test_read_envelope_in_rung_populated(tmp_path: Path, envelope_in_dict) -> None:
    """Phase 57 D-G1: a rung-marked shadow-pair sibling's in.json carries the
    rung on the same wire key ("rung") the Go side emits."""
    payload = envelope_in_dict(role="planner", level="plan", rung="plan")
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.rung == "plan"


def test_envelope_in_rung_golden_fixture_parity() -> None:
    """Phase 57 D-G1/T-57-16-03: read the SAME Go-emitted
    pkg/dispatch/testdata/envelope_in_golden.json a Go test
    (TestEnvelopeIn_RungGoldenFixtureRoundTrip) also reads — the
    cross-language parity proof that the "rung" wire key cannot drift by a
    rename on either side without turning the other side red.

    Plan 63-03 (T-63-03-01) extends this same parity proof to the
    provider.params and reduce blocks the fixture now also carries — the
    second sibling entry deliberately omits "verdict" (the omitempty case)
    and must parse without raising."""
    env = envelope.read_envelope_in(ENVELOPE_IN_GOLDEN_FIXTURE)

    assert env.rung == "plan"
    assert env.role == "planner"
    assert env.level == "plan"
    assert env.provider_params == {"temperature": "0.2", "top_p": "0.9"}
    assert env.reduce is not None
    assert env.reduce["minSuccess"] == 2
    assert env.reduce["strategy"] == "judge"
    assert len(env.reduce["siblings"]) == 2
    assert "verdict" not in env.reduce["siblings"][1]


def test_read_envelope_in_provider_params_defaults_to_empty_dict(
    tmp_path: Path, envelope_in_dict
) -> None:
    """Phase 63 D-08/T-63-03-01: an envelope with no provider.params key
    (every existing anthropic-only dispatch) yields provider_params == {},
    never None — the never-KeyError, never-None default matching `rung`'s
    own absent-key contract."""
    payload = envelope_in_dict()
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.provider_params == {}


def test_read_envelope_in_provider_params_populated(tmp_path: Path, envelope_in_dict) -> None:
    payload = envelope_in_dict(
        provider={"vendor": "anthropic", "model": "claude-sonnet-4-6", "params": {"temperature": "0.2"}}
    )
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.provider_params == {"temperature": "0.2"}


def test_read_envelope_in_reduce_defaults_to_none(tmp_path: Path, envelope_in_dict) -> None:
    """Phase 63 D-08/T-63-03-01: an envelope with no top-level reduce key
    (every non-judge dispatch) yields reduce is None."""
    payload = envelope_in_dict()
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.reduce is None


def test_read_envelope_in_reduce_null_value_coerces_to_none(
    tmp_path: Path, envelope_in_dict
) -> None:
    """An explicit JSON null for the top-level "reduce" key must coerce to
    None, never raise or leak the null through."""
    payload = envelope_in_dict(reduce=None)
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.reduce is None


def test_read_envelope_in_reduce_sibling_missing_verdict_parses(
    tmp_path: Path, envelope_in_dict
) -> None:
    """A sibling entry lacking "verdict" (the D-14.1 stub-image
    ceiling-prong compatibility case) parses without raising."""
    payload = envelope_in_dict(
        reduce={
            "minSuccess": 1,
            "strategy": "judge",
            "siblings": [
                {"name": "task-a", "branch": "tide/wt-uid-a", "status": "Succeeded"}
            ],
        }
    )
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.reduce is not None
    assert "verdict" not in env.reduce["siblings"][0]


def _make_envelope_in(*, role: str, rung: str = "") -> envelope.EnvelopeIn:
    return envelope.EnvelopeIn(
        api_version=envelope.API_VERSION,
        kind=envelope.KIND_IN,
        task_uid="00000000-0000-0000-0000-000000000001",
        role=role,
        level="task",
        prompt="",
        provider_vendor="anthropic",
        provider_model="claude-sonnet-4-6",
        rung=rung,
    )


@pytest.mark.parametrize(
    ("role", "rung", "expected"),
    [
        # Phase 60 D-G1/MIG-05: an ordinary executor Task dispatch is
        # unconditionally write-capable, rung or not.
        ("executor", "", True),
        # Phase 57 D-G1: a rung-marked planner sibling (any of the four
        # planner rungs) is write-capable.
        ("planner", "plan", True),
        # An ordinary hierarchy planner (D-A4 zero-repo-write invariant).
        ("planner", "", False),
        # A verifier dispatch is never write-capable.
        ("verifier", "", False),
        # Phase 61 61-08 live-lap regression: a filter/tournament-panel
        # verifier's own envelope copies its candidate sibling's Rung for
        # tracking (buildFilterVerifierEnvelopeIn/
        # buildTournamentVerifierEnvelopeIn), never to grant write
        # capability. Before this fix `role == "executor" or bool(rung)`
        # made ANY role write-capable once rung was non-empty, so a real
        # panel-seat verifier dispatch against a rung-carrying candidate
        # tripped ensure_worktree() with an empty branch and failed every
        # seat closed.
        ("verifier", "plan", False),
    ],
)
def test_envelope_in_is_repo_write_capable_matches_go_predicate(
    role: str, rung: str, expected: bool
) -> None:
    """Byte-for-byte mirror of pkg/dispatch.EnvelopeIn.IsRepoWriteCapable()
    (role == "executor" or bool(rung)) — the SINGLE shared definition of
    write-capability the two __main__.py call sites (worktree pre-step gate
    + commit call) should both read instead of hand-spelling env.rung
    truthiness independently."""
    env = _make_envelope_in(role=role, rung=rung)

    assert env.is_repo_write_capable() is expected


def test_read_envelope_in_tolerates_unknown_fields(tmp_path: Path, envelope_in_dict) -> None:
    payload = envelope_in_dict(futureField="something-phase-49-adds")
    in_path = tmp_path / "in.json"
    in_path.write_text(json.dumps(payload))

    env = envelope.read_envelope_in(in_path)

    assert env.task_uid == payload["taskUID"]
    assert env.raw["futureField"] == "something-phase-49-adds"


def test_write_envelope_out_trivial_shape(tmp_path: Path) -> None:
    out_path = tmp_path / "out.json"

    envelope.write_envelope_out(out_path, exit_code=0, result="ran the gate command")

    data = json.loads(out_path.read_text())
    assert data == {
        "apiVersion": envelope.API_VERSION,
        "kind": envelope.KIND_OUT,
        "exitCode": 0,
        "result": "ran the gate command",
        "terminalReason": "",
    }
    assert "git" not in data
    assert "childCRDs" not in data
    assert "loopRunID" not in data
    assert "attemptID" not in data
    assert "runEvidence" not in data
    assert stat.S_IMODE(out_path.stat().st_mode) == 0o644


def test_write_envelope_out_git_and_artifacts_omitted_when_none(tmp_path: Path) -> None:
    """Phase 60 D-G2: git/artifacts default to None and both keys are
    absent entirely — matches every other optional field's `is not None`
    gating in this function (verdict, run_evidence, child_crds)."""
    out_path = tmp_path / "out.json"

    envelope.write_envelope_out(out_path, exit_code=0, result="ran the gate command")

    data = json.loads(out_path.read_text())
    assert "git" not in data
    assert "artifacts" not in data


def test_write_envelope_out_git_joins_head_sha(tmp_path: Path) -> None:
    """Mirrors EnvelopeOut.Git *GitOutput{HeadSHA string}, pointer+omitempty
    (pkg/dispatch/envelope.go:419-424)."""
    out_path = tmp_path / "out.json"

    envelope.write_envelope_out(
        out_path,
        exit_code=0,
        result="committed worktree changes",
        git={"headSHA": "abc123def456"},
    )

    data = json.loads(out_path.read_text())
    assert data["git"] == {"headSHA": "abc123def456"}


def test_write_envelope_out_artifacts_joins_list(tmp_path: Path) -> None:
    """Mirrors EnvelopeOut.Artifacts []string (pkg/dispatch/envelope.go:403)."""
    out_path = tmp_path / "out.json"

    envelope.write_envelope_out(
        out_path,
        exit_code=0,
        result="committed worktree changes",
        artifacts=["main.go", "main_test.go"],
    )

    data = json.loads(out_path.read_text())
    assert data["artifacts"] == ["main.go", "main_test.go"]


def test_write_envelope_out_includes_reason_when_nonzero(tmp_path: Path) -> None:
    out_path = tmp_path / "out.json"

    envelope.write_envelope_out(out_path, exit_code=1, result="agent failed", reason="tool-error")

    data = json.loads(out_path.read_text())
    assert data["reason"] == "tool-error"


def test_write_termination_stub_enforces_size_cap(tmp_path: Path) -> None:
    stub_path = tmp_path / "termination-log"

    envelope.write_termination_stub(stub_path, exit_code=1, reason="x" * 10_000)

    data = stub_path.read_bytes()
    assert len(data) <= envelope.TERMINATION_STUB_MAX_BYTES
    parsed = json.loads(data)
    assert parsed["exitCode"] == 1


def test_write_envelope_out_mirrors_go_camelcase_keys(tmp_path: Path) -> None:
    """Phase 50 D-02/D-03: terminal_reason/loop_run_id/attempt_id/run_evidence
    join the JSON document under the exact Go camelCase spellings —
    terminalReason/loopRunID/attemptID/runEvidence."""
    out_path = tmp_path / "out.json"

    envelope.write_envelope_out(
        out_path,
        exit_code=1,
        result="cap-exceeded during agent loop",
        terminal_reason="blocked",
        loop_run_id="uid-0001",
        attempt_id="uid-0001-2",
        run_evidence={"specID": "spec-001", "commands": ["go test ./..."]},
    )

    data = json.loads(out_path.read_text())
    assert data["terminalReason"] == "blocked"
    assert data["loopRunID"] == "uid-0001"
    assert data["attemptID"] == "uid-0001-2"
    assert data["runEvidence"] == {"specID": "spec-001", "commands": ["go test ./..."]}


def test_write_envelope_out_terminal_reason_never_defaults(tmp_path: Path) -> None:
    """Phase 50 D-02: an unset terminal_reason writes as "" — NEVER silently
    defaults to "completed" (fail-closed, mirroring verdict.classify_verdict)."""
    out_path = tmp_path / "out.json"

    envelope.write_envelope_out(out_path, exit_code=0, result="ran the gate command")

    data = json.loads(out_path.read_text())
    assert data["terminalReason"] == ""
    assert data["terminalReason"] != "completed"


def test_write_termination_stub_with_loop_fields_stays_small(tmp_path: Path) -> None:
    """Phase 50 D-02/D-03 + WR-01/WR-02 shape: terminal_reason +
    changed_file_count join the stub unconditionally and survive truncation
    of a 10KB reason, staying strictly under the 4096-byte termination-
    message budget. Uses the daemon-thread timeout guard so a regression to
    the WR-01 infinite-truncation-loop bug fails fast instead of hanging the
    whole suite."""
    stub_path = tmp_path / "termination-log"

    returned = _write_stub_with_timeout(
        path=stub_path,
        exit_code=1,
        reason="x" * 10_000,
        terminal_reason="cap_exceeded",
        changed_file_count=500,
    )

    assert returned, "write_termination_stub hung (WR-01 infinite truncation loop)"
    data = stub_path.read_bytes()
    assert len(data) < envelope.TERMINATION_STUB_MAX_BYTES
    parsed = json.loads(data)
    assert parsed["terminalReason"] == "cap_exceeded"
    assert parsed["changedFileCount"] == 500
    # The 10KB reason must have actually been truncated (never left intact).
    assert len(parsed["reason"]) < 10_000


def test_write_envelope_out_usage_none_omits_key(tmp_path: Path) -> None:
    """D-1: a caller that passes no usage produces a document byte-identical
    to the pre-D-1 shape — proven in a test, not by inspection."""
    baseline_path = tmp_path / "baseline.json"
    explicit_path = tmp_path / "explicit.json"

    envelope.write_envelope_out(baseline_path, exit_code=0, result="ran the gate command")
    envelope.write_envelope_out(
        explicit_path, exit_code=0, result="ran the gate command", usage=None
    )

    assert baseline_path.read_bytes() == explicit_path.read_bytes()
    data = json.loads(explicit_path.read_text())
    assert "usage" not in data


def test_write_termination_stub_usage_none_is_byte_identical(tmp_path: Path) -> None:
    """D-1: a caller that passes no usage produces a stub byte-identical to
    the pre-D-1 shape — proven in a test, not by inspection."""
    baseline_path = tmp_path / "baseline"
    explicit_path = tmp_path / "explicit"

    envelope.write_termination_stub(baseline_path, exit_code=0)
    envelope.write_termination_stub(explicit_path, exit_code=0, usage=None)

    assert baseline_path.read_bytes() == explicit_path.read_bytes()
    data = json.loads(explicit_path.read_text())
    assert "usage" not in data


def test_write_termination_stub_joins_usage(tmp_path: Path) -> None:
    stub_path = tmp_path / "termination-log"
    usage = {
        "inputTokens": 154000,
        "outputTokens": 8200,
        "estimatedCostCents": 42,
        "iterations": 50,
        "cacheReadTokens": 12000,
        "cacheCreationTokens": 4000,
    }

    envelope.write_termination_stub(stub_path, exit_code=0, usage=usage)

    data = json.loads(stub_path.read_text())
    assert data["usage"] == usage


def test_write_termination_stub_with_usage_and_oversized_reason_stays_small(
    tmp_path: Path,
) -> None:
    """T-64-18: usage joins BEFORE the reason-truncation loop, so the
    strictly-under-4096-byte invariant accounts for it — a full usage block
    survives alongside a 10KB reason, intact and untruncated (usage is
    bounded by construction, never a truncation-loop shrink target)."""
    stub_path = tmp_path / "termination-log"
    usage = {
        "inputTokens": 154000,
        "outputTokens": 8200,
        "estimatedCostCents": 42,
        "iterations": 50,
        "cacheReadTokens": 12000,
        "cacheCreationTokens": 4000,
    }

    returned = _write_stub_with_timeout(
        path=stub_path,
        exit_code=1,
        reason="x" * 10_000,
        terminal_reason="cap_exceeded",
        usage=usage,
    )

    assert returned, "write_termination_stub hung (WR-01 infinite truncation loop)"
    data = stub_path.read_bytes()
    assert len(data) < envelope.TERMINATION_STUB_MAX_BYTES
    parsed = json.loads(data)
    assert parsed["usage"] == usage
    # The 10KB reason must have actually been truncated (never left intact).
    assert len(parsed["reason"]) < 10_000


def test_write_envelope_out_child_crds_none_matches_trivial_shape(tmp_path: Path) -> None:
    """child_crds=None (the default, and the explicit value) must produce a
    document byte-identical to the pre-Phase-57 no-children shape — neither
    childCRDs nor childCount ever appears, provably unchanged by the new
    parameter's addition."""
    baseline_path = tmp_path / "baseline.json"
    explicit_path = tmp_path / "explicit.json"

    envelope.write_envelope_out(baseline_path, exit_code=0, result="ran the gate command")
    envelope.write_envelope_out(
        explicit_path, exit_code=0, result="ran the gate command", child_crds=None
    )

    assert baseline_path.read_bytes() == explicit_path.read_bytes()
    data = json.loads(explicit_path.read_text())
    assert "childCRDs" not in data
    assert "childCount" not in data


def test_write_envelope_out_child_crds_joins_count_and_list(tmp_path: Path) -> None:
    out_path = tmp_path / "out.json"
    children = [
        {"kind": "Plan", "name": "plan-a", "spec": {}},
        {"kind": "Task", "name": "task-b", "spec": {}},
    ]

    envelope.write_envelope_out(
        out_path, exit_code=0, result="authored 2 children", child_crds=children
    )

    data = json.loads(out_path.read_text())
    assert data["childCount"] == 2
    assert data["childCRDs"] == children


def test_write_children_dir_writes_one_file_per_child(tmp_path: Path) -> None:
    dir_path = tmp_path / "children"
    children = [
        {"kind": "Plan", "name": "plan-a", "spec": {"x": 1}},
        {"kind": "Task", "name": "task-b", "spec": {"y": 2}},
    ]

    written = envelope.write_children_dir(dir_path, children=children)

    assert len(written) == 2
    for path_str, child in zip(written, children):
        written_path = Path(path_str)
        assert json.loads(written_path.read_text()) == child
        assert stat.S_IMODE(written_path.stat().st_mode) == 0o644


@pytest.mark.parametrize("bad_name", ["../escape", "a/b", "a\\b", ""])
def test_write_children_dir_rejects_unsafe_name(tmp_path: Path, bad_name: str) -> None:
    dir_path = tmp_path / "children"

    with pytest.raises(envelope.ChildWriteError):
        envelope.write_children_dir(
            dir_path, children=[{"kind": "Plan", "name": bad_name, "spec": {}}]
        )


def test_write_children_dir_rejects_duplicate_name(tmp_path: Path) -> None:
    dir_path = tmp_path / "children"
    children = [
        {"kind": "Plan", "name": "dup", "spec": {"x": 1}},
        {"kind": "Plan", "name": "dup", "spec": {"x": 2}},
    ]

    with pytest.raises(envelope.ChildWriteError):
        envelope.write_children_dir(dir_path, children=children)


def test_write_termination_stub_child_count_present_and_default_zero(tmp_path: Path) -> None:
    stub_path = tmp_path / "termination-log"

    envelope.write_termination_stub(stub_path, exit_code=0, child_count=2)

    data = json.loads(stub_path.read_text())
    assert data["childCount"] == 2


def test_write_termination_stub_child_count_defaults_to_zero(tmp_path: Path) -> None:
    """The key is always present, mirroring Go's non-omitempty tag — a
    caller that never mentions children still gets childCount: 0, never an
    absent key."""
    stub_path = tmp_path / "termination-log"

    envelope.write_termination_stub(stub_path, exit_code=0)

    data = json.loads(stub_path.read_text())
    assert data["childCount"] == 0


@pytest.mark.parametrize(
    ("children", "expected"),
    [
        # Two plain (non-Task) children -> 2.
        (
            [
                {"kind": "Plan", "name": "a", "spec": {}},
                {"kind": "Phase", "name": "b", "spec": {}},
            ],
            2,
        ),
        # One Plan (1) + one Task carrying tidepool.n=3 (3+1=4) -> 5.
        (
            [
                {"kind": "Plan", "name": "a", "spec": {}},
                {"kind": "Task", "name": "b", "spec": {"tidepool": {"n": 3}}},
            ],
            5,
        ),
        # Task with tidepool.n=1 -- not a real tidepool (N>=2 required) -> 1.
        ([{"kind": "Task", "name": "a", "spec": {"tidepool": {"n": 1}}}], 1),
        # Task with no tidepool block -> 1.
        ([{"kind": "Task", "name": "a", "spec": {}}], 1),
        # A non-Task child carrying a tidepool block still counts 1 -- the
        # expansion only ever applies to Task children.
        ([{"kind": "Plan", "name": "a", "spec": {"tidepool": {"n": 5}}}], 1),
        # Malformed spec -> 1, no exception.
        ([{"kind": "Task", "name": "a", "spec": "not-a-dict"}], 1),
    ],
)
def test_expanded_child_count_matches_go_childExpansionCount(
    children: list[dict], expected: int
) -> None:
    """Go/Python parity record: pkg/dispatch/envelope.go's
    childExpansionCount (Task w/ tidepool.n>=2 -> n+1, else 1) is what this
    table pins against."""
    assert envelope.expanded_child_count(children) == expected


def test_write_envelope_out_and_stub_child_count_are_distinct(tmp_path: Path) -> None:
    """For [Plan, Task(tidepool.n=3)], write_envelope_out's childCount is 2
    (unexpanded -- IsEnvelopeComplete requires len(childCRDs)==childCount),
    while write_termination_stub's childCount is 5 (expanded -- succession
    gating counts materialized CRs). Pinning both in one test is what stops
    a future "consistency" edit from collapsing them."""
    children = [
        {"kind": "Plan", "name": "a", "spec": {}},
        {"kind": "Task", "name": "b", "spec": {"tidepool": {"n": 3}}},
    ]
    out_path = tmp_path / "out.json"
    stub_path = tmp_path / "termination-log"

    envelope.write_envelope_out(
        out_path, exit_code=0, result="authored children", child_crds=children
    )
    envelope.write_termination_stub(
        stub_path, exit_code=0, child_count=envelope.expanded_child_count(children)
    )

    out_data = json.loads(out_path.read_text())
    stub_data = json.loads(stub_path.read_text())
    assert out_data["childCount"] == 2
    assert stub_data["childCount"] == 5


def test_write_termination_stub_with_child_count_stays_small(tmp_path: Path) -> None:
    """child_count must not be dragged into the truncation loop -- reuses
    the WR-01 daemon-thread timeout guard."""
    stub_path = tmp_path / "termination-log"

    returned = _write_stub_with_timeout(
        path=stub_path,
        exit_code=1,
        reason="x" * 10_000,
        child_count=5,
    )

    assert returned, "write_termination_stub hung (WR-01 infinite truncation loop)"
    data = stub_path.read_bytes()
    assert len(data) < envelope.TERMINATION_STUB_MAX_BYTES
    parsed = json.loads(data)
    assert parsed["childCount"] == 5
    # The 10KB reason must have actually been truncated (never left intact).
    assert len(parsed["reason"]) < 10_000


def test_envelope_out_golden_fixture_parity(tmp_path: Path) -> None:
    """Phase 50 D-02/D-03: read the SAME Go-authored
    pkg/dispatch/testdata/envelope_out_golden.json Plan 50-01 wrote — the
    cross-language parity proof. The fixture deliberately pins a
    non-"completed" terminalReason so a silent-default bug in either
    language surfaces as a value mismatch here."""
    golden = json.loads(ENVELOPE_OUT_GOLDEN_FIXTURE.read_bytes())

    assert golden["terminalReason"] == "cap_exceeded"
    assert golden["loopRunID"]
    assert golden["attemptID"]
    assert golden["attemptID"].rsplit("-", 1)[-1].isdigit(), (
        "attemptID must end in a '-<digit>' attempt suffix"
    )

    run_evidence = golden["runEvidence"]
    for key in (
        "specID",
        "lockingCommit",
        "commands",
        "evaluatorVersions",
        "changedFiles",
        "changedFileTotal",
        "model",
        "promptVersion",
        "runtimeVersion",
    ):
        assert run_evidence.get(key), f"runEvidence.{key} must be non-empty/non-zero"

    first_changed_file = run_evidence["changedFiles"][0]
    assert "path" in first_changed_file
    assert "status" in first_changed_file

    # Round-trip: pass the fixture's own values through write_envelope_out
    # and assert the re-read JSON is value-equivalent for every mirrored key
    # — never a byte compare, since key order differs across serializers.
    out_path = tmp_path / "out.json"
    envelope.write_envelope_out(
        out_path,
        exit_code=golden["exitCode"],
        result=golden["result"],
        reason=golden.get("reason", ""),
        terminal_reason=golden["terminalReason"],
        loop_run_id=golden["loopRunID"],
        attempt_id=golden["attemptID"],
        run_evidence=run_evidence,
        usage=golden["usage"],
    )
    reread = json.loads(out_path.read_text())
    assert reread["terminalReason"] == golden["terminalReason"]
    assert reread["loopRunID"] == golden["loopRunID"]
    assert reread["attemptID"] == golden["attemptID"]
    assert reread["runEvidence"] == golden["runEvidence"]
    assert reread["usage"] == golden["usage"]


def test_envelope_out_golden_fixture_child_crds_carry_inline_prompt(tmp_path: Path) -> None:
    """Phase 63 plan 63-14: the golden fixture's one childCRDs entry carries
    a non-empty inline `prompt` — the wire-contract parity anchor for
    pkg/dispatch.ChildCRDSpec.Prompt / verifier.childcrd.ChildCRDSpec.prompt,
    read by BOTH pkg/dispatch/terminal_reason_test.go (Go) and this test
    (Python) from the SAME Go-emitted golden — never two independently-typed
    literals."""
    golden = json.loads(ENVELOPE_OUT_GOLDEN_FIXTURE.read_bytes())

    child_crds = golden["childCRDs"]
    assert len(child_crds) == 1
    assert child_crds[0]["kind"] == "Task"
    assert child_crds[0]["prompt"], "the golden fixture's childCRDs[0].prompt must be non-empty"

    # Round-trip through the SAME write_envelope_out writer, proving the
    # Python side can carry childCRDs (including the inline prompt) all the
    # way to a persisted out.json unchanged.
    out_path_2 = tmp_path / "out.json"
    envelope.write_envelope_out(
        out_path_2,
        exit_code=golden["exitCode"],
        result=golden["result"],
        terminal_reason=golden["terminalReason"],
        child_crds=child_crds,
    )
    reread = json.loads(out_path_2.read_text())
    assert reread["childCRDs"] == child_crds
    assert reread["childCount"] == len(child_crds)


def test_envelope_out_golden_fixture_carries_planning_artifact(tmp_path: Path) -> None:
    """63-14 relap gap-closure: the golden fixture's planningArtifact is
    non-empty — the wire-contract parity anchor for
    pkg/dispatch.EnvelopeOut.PlanningArtifact /
    envelope.write_envelope_out's planning_artifact parameter, read by BOTH
    pkg/dispatch/terminal_reason_test.go (Go) and this test (Python) from
    the SAME Go-emitted golden — never two independently-typed literals."""
    golden = json.loads(ENVELOPE_OUT_GOLDEN_FIXTURE.read_bytes())

    assert golden["planningArtifact"], "the golden fixture's planningArtifact must be non-empty"

    # Round-trip through the SAME write_envelope_out writer.
    out_path_3 = tmp_path / "out.json"
    envelope.write_envelope_out(
        out_path_3,
        exit_code=golden["exitCode"],
        result=golden["result"],
        terminal_reason=golden["terminalReason"],
        planning_artifact=golden["planningArtifact"],
    )
    reread = json.loads(out_path_3.read_text())
    assert reread["planningArtifact"] == golden["planningArtifact"]


# ---------------------------------------------------------------------------
# write_gate_output (Phase 63 plan 63-14) — the gate-command output artifact.
# ---------------------------------------------------------------------------


def test_write_gate_output_writes_one_entry_per_command(tmp_path: Path) -> None:
    """write_gate_output writes a JSON document listing one entry per
    command, each carrying its command string, exit code, and captured
    output — mirroring write_findings' writer idiom (mkdir-parents,
    write_bytes, chmod 0o644)."""
    target = tmp_path / "gate_output.json"
    entries = [
        {"command": "go build ./...", "exitCode": 0, "output": "exit_code=0\nstdout:\n\nstderr:\n"},
        {"command": "go test ./...", "exitCode": 1, "output": "exit_code=1\nstdout:\n\nstderr:\nFAIL"},
    ]

    envelope.write_gate_output(target, entries=entries)

    assert target.exists()
    written = json.loads(target.read_text())
    assert written == {"commands": entries}
    assert stat.S_IMODE(target.stat().st_mode) == 0o644


def test_write_gate_output_creates_parent_directories(tmp_path: Path) -> None:
    target = tmp_path / "nested" / "envelope-dir" / "gate_output.json"

    envelope.write_gate_output(target, entries=[{"command": "true", "exitCode": 0, "output": "exit_code=0"}])

    assert target.exists()


def test_write_gate_output_content_is_redacted_before_persistence(tmp_path: Path) -> None:
    """A synthetic secret matching one of redact.SECRET_PATTERNS planted in
    a captured command's output does NOT appear in the written artifact
    (this test's caller — mirroring __main__._run_commands_out_of_band's own
    call-site discipline — redacts BEFORE persistence, never after); the
    redaction marker "[REDACTED]" does."""
    secret = "sk-ant-api03-" + "a" * 40
    raw_output = f"exit_code=1\nstdout:\nleaked key: {secret}\nstderr:\n"
    redacted_output = redact.redact_truncate(raw_output)
    assert secret not in redacted_output
    assert "[REDACTED]" in redacted_output

    target = tmp_path / "gate_output.json"
    envelope.write_gate_output(
        target, entries=[{"command": "leak-secret", "exitCode": 1, "output": redacted_output}]
    )
    written_bytes = target.read_bytes()
    assert secret.encode() not in written_bytes
    assert b"[REDACTED]" in written_bytes


@pytest.mark.parametrize("grant", [None, {}, {"gateway": "tools"}])
def test_unqualified_runtime_rejects_mcp_before_model_use(tmp_path, envelope_in_dict, grant):
    payload = envelope_in_dict()
    payload["mcp"] = grant
    path = tmp_path / "in.json"
    path.write_text(json.dumps(payload))
    with pytest.raises(envelope.EnvelopeError, match="qualified bounded client"):
        envelope.read_envelope_in(path)
