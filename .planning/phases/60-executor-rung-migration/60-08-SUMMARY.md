---
phase: 60-executor-rung-migration
plan: 08
subsystem: infra
tags: [docker, langgraph, go-toolchain, run-evidence, redaction, floor-evaluator]

# Dependency graph
requires:
  - phase: 60-executor-rung-migration
    provides: "plan 60-07's REAL billable N=2 shadow-pair lap and its REPAIRABLE floor-verdict.json, which named both findings this plan closes at the root"
provides:
  - "a pinned Go 1.26.x toolchain layer in the tide-langgraph-verifier evaluator image (digest-pinned golang:1.26-bookworm, glibc-matched to the python:3.13-slim-bookworm base), proven to run `go build`/`go test` to green as uid 1000 with writable GOCACHE/GOPATH"
  - "RunEvidence.Commands populated from the LangGraph executor's real run_command tool-loop invocations (redact-before-record, bounded to 10 entries / 256 bytes, reset-per-dispatch isolation)"
affects: [60-07-billable-proof-re-lap, executor-rung-migration-verification]

# Tech tracking
tech-stack:
  added: ["golang:1.26-bookworm@sha256:1ecb7edf62a0408027bd5729dfd6b1b8766e578e8df93995b225dfd0944eb651 (build-stage-only toolchain layer, no new Python/pip dependency)"]
  patterns:
    - "Non-agentic module-level accumulator (reset before an agent loop, drained by the deterministic post-loop result builder) — mirrors commit.py's changed_file_manifest bounding shape, now also used by tools.py's command trace"
    - "Redact-before-record (D-09 ordering) applied at a new chokepoint: a model-chosen run_command invocation is scrubbed via redact.string BEFORE it ever reaches an in-process accumulator, not just before it reaches a span/log"

key-files:
  created:
    - cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke/go.mod
    - cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke/smoke_test.go
  modified:
    - cmd/tide-langgraph-verifier/Dockerfile
    - cmd/tide-langgraph-verifier/verifier/tools.py
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_tools.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py

key-decisions:
  - "Go-only toolchain scope (no Node, no build-essential) — operator-approved 2026-08-03, supersedes the Dockerfile's prior 'pure Python, no Go build stage needed' posture"
  - "golang:1.26-bookworm (glibc), not golang:1.26-alpine (musl) — matched to the image's own python:3.13-slim-bookworm (Debian/glibc) base ABI"
  - "GOCACHE/GOPATH pinned to /tmp (uid-1000-writable) + GOTOOLCHAIN=local + CGO_ENABLED=0, so fixing the exit-127 (missing toolchain) doesn't just trade it for a cache-write-permission-denied successor failure"
  - "Command-trace entries are plain compact strings (\"<redacted-cmd> | exit=<rc> | <secs>s\") so they drop straight into the existing commands: list[str] wire shape with zero envelope/golden change"

requirements-completed: [MIG-05]

# Metrics
duration: ~55min
completed: 2026-08-03
---

# Phase 60 Plan 08: Go Toolchain Layer + RunEvidence Command Trace Summary

**Root-closed both actionable floor findings from plan 60-07's REPAIRABLE billable lap — the evaluator image now runs `go build`/`go test` gate commands as uid 1000, and RunEvidence.Commands carries a real, redacted, bounded per-command trace instead of always being empty.**

## Performance

- **Duration:** ~55 min
- **Started:** 2026-08-03T18:01:00Z
- **Completed:** 2026-08-03T18:45:00Z
- **Tasks:** 2 completed (Task 2 was `tdd="true"`: RED test commit, then GREEN implementation commit)
- **Files modified:** 7 (2 created, 5 modified)

## Accomplishments

- Layered a digest-pinned Go 1.26.x toolchain (`golang:1.26-bookworm`, glibc-matched to the image's Debian python base) into `cmd/tide-langgraph-verifier/Dockerfile`, closing the blocker `fixture_gate_command_result` finding (exit 127, "command not found") from plan 60-07's real billable lap — verified live with a real `docker build`, `go version` printing `go1.26.5`, and a stdlib-only smoke fixture running `go test ./...` to green as uid 1000 with writable `GOCACHE`/`GOPATH`.
- Instrumented `run_command` (the LangGraph executor's one model-chosen-command tool) to record each invocation — redacted BEFORE recording, bounded to `RunEvidence.Bounded` parity (≤10 entries, ≤256 bytes each) — into an in-process trace that `_handle_executor_result` drains into `run_evidence["commands"]`, closing the major `tool_loop_observability` finding (RunEvidence.Commands was always empty).
- Zero wire-shape change: `commands` already existed in `pkg/dispatch.RunEvidence` and the Go-emitted golden (`envelope_out_golden.json`); this plan only populates a previously-empty field. `git diff pkg/dispatch/testdata/` is empty for this plan.

## Task Commits

Each task was committed atomically:

1. **Task 1: Layer a pinned Go toolchain into the evaluator image** - `998b16ef` (feat)
2. **Task 2: Instrument run_command to record into RunEvidence.Commands** - RED `42581b98` (test) → GREEN `29784993` (feat)

**Plan metadata:** (this commit, docs: complete plan)

## Files Created/Modified

- `cmd/tide-langgraph-verifier/Dockerfile` - adds the digest-pinned `golang:1.26-bookworm` toolchain stage, `COPY --from` into `/usr/local/go`, uid-1000-safe `GOPATH`/`GOCACHE`/`GOTOOLCHAIN`/`CGO_ENABLED` env, and rewrites the header comment to record the operator-approved Go-toolchain decision (superseding "pure Python")
- `cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke/go.mod` - new stdlib-only smoke fixture module (`go 1.26.0`), never `COPY`'d into the shipped image
- `cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke/smoke_test.go` - one trivial table test proving `go test ./...` runs to green as uid 1000 inside the image
- `cmd/tide-langgraph-verifier/verifier/tools.py` - adds `_command_trace` (module-level accumulator), `reset_command_trace`/`drain_command_trace`/`_record_command_trace` helpers, and instruments `run_command` to redact-then-record every invocation (success, timeout, and OSError paths alike) — additive only, return value/confinement/timeout/OSError handling byte-unchanged
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - resets the command trace before the executor's agent loop runs; drains it into `run_evidence["commands"]` (omitted when empty) after building `changedFiles`/`changedFileTotal`
- `cmd/tide-langgraph-verifier/verifier/tests/test_tools.py` - 7 new tests: redact-before-record, non-zero exit recording, timeout/OSError recording, 10-entry/256-byte bounding, reset-isolation
- `cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py` - 2 new end-to-end tests (real `run_command` invocations flowing into the executor envelope's `run_evidence.commands`, and isolation between two sequential dispatches) + a `"commands" not in out["runEvidence"]` assertion added to the existing zero-command test

## Decisions Made

- **Go-only toolchain scope** (no Node, no build-essential) — operator-approved 2026-08-03 at plan 60-07's Task 2 SYS-01 checkpoint; the header comment now records this explicitly, superseding the prior "pure Python, no Go build stage needed" posture.
- **glibc `golang:1.26-bookworm`, not the musl `golang:1.26-alpine` variant** `images/claude-subagent/Dockerfile` uses — matched to this image's own `python:3.13-slim-bookworm` (Debian) base ABI; the alpine variant would not run against it.
- **`GOTOOLCHAIN=local` + `CGO_ENABLED=0`** — prevents a target module's own `go` directive from triggering an unallowlisted egress toolchain download, and keeps the "Go-only, no build-essential" scope honest.
- **Command-trace entries are plain strings** (`"<redacted-cmd> | exit=<rc> | <secs>s"`), matching the existing `commands: list[str]` wire shape exactly — no envelope/golden change needed.

## Deviations from Plan

None — plan executed exactly as written, including both plan-checker corrections called out in the executor prompt (the executor branch is at `__main__.py:603-613`, confirmed by grep before editing; the real `docker build` ran in the foreground per the plan-checker's explicit instruction, not backgrounded).

## Issues Encountered

- **Local Docker Desktop `credsStore` hang (environmental, worked around).** `docker pull golang:1.26-bookworm` hung indefinitely — `~/.docker/config.json`'s `"credsStore": "desktop"` invokes `docker-credential-desktop get` on every pull/build, and that helper was wedged on this host (dozens of multi-day-stuck helper processes found via `ps aux`, confirming a pre-existing host condition, not something this plan caused). Network reachability to the registry was independently confirmed fine. Worked around by killing the stuck processes and re-running both the digest-resolution pull and the Task 1 `docker build` with `DOCKER_CONFIG` pointed at a minimal `{"auths": {}}` config (no `credsStore`) — both completed in under a minute. Documented in `deferred-items.md` for future sessions on this host.
- **`make lint` fails on the SAME pre-existing `goconst` finding already documented at plan 60-01** (`internal/controller/span_emission.go:208:10: string "executor" has 3 occurrences`). Re-confirmed unrelated to this plan's diff: `git diff 31a5ca0a..HEAD -- internal/controller/span_emission.go` is empty — this plan touches zero Go files in `internal/`; its only Go-adjacent artifact is the standalone `testdata/go-toolchain-smoke/` fixture module (its own `go.mod`, outside the repo module's `./...` and never picked up by `golangci-lint run`). No new action taken here per the executor's scope boundary and the existing deferred-items.md entry; the recommended follow-up (extract a shared `RoleExecutor` constant across the ~8 call sites) remains open from plan 60-01.

## Egress Note (from plan `<verification>`, documentation only — not a build change)

In-pod `go build` on a general repo needs Go module egress (`proxy.golang.org`) via the existing `subagent.egress.allowedHosts` config surface. The 60-07 fixture (the Phase-51 Farewell task) is stdlib-only, so the re-lap needs no egress change; `GOTOOLCHAIN=local` also avoids a toolchain-download egress attempt. A future non-stdlib fixture will need `allowedHosts` widened.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

Plan 60-07 can resume from Task 1 with a fresh billable sibling run: the evaluator image now has a working in-pod Go gate command AND a real instrumented command trace, so a fresh lap should clear both the `fixture_gate_command_result` blocker and the `tool_loop_observability` major finding. The advisory `diff_functional_correctness` finding needs no further code change — it will be served by the re-lap re-reading the corrected evidence, as already confirmed by the evaluator's own high-confidence advisory in `60-07-billable-proof/floor-verdict.json`.

## TDD Gate Compliance

Task 2 (`tdd="true"`) followed the RED → GREEN gate sequence:
- RED: `42581b98` `test(60-08): add failing tests for RunEvidence.Commands trace (D-15)` — confirmed failing (`AttributeError: module 'verifier.tools' has no attribute 'reset_command_trace'`) before the implementation existed, by temporarily reverting `tools.py`/`__main__.py` to HEAD and running pytest.
- GREEN: `29784993` `feat(60-08): populate RunEvidence.Commands from run_command's trace (D-15)` — full pytest suite green (259/259) after re-applying the implementation.
- No REFACTOR commit was needed (no post-green cleanup required).

## Self-Check: PASSED

- Files: `cmd/tide-langgraph-verifier/Dockerfile`, `cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke/go.mod`, `cmd/tide-langgraph-verifier/testdata/go-toolchain-smoke/smoke_test.go`, `cmd/tide-langgraph-verifier/verifier/tools.py`, `cmd/tide-langgraph-verifier/verifier/__main__.py`, and this SUMMARY.md — all FOUND on disk.
- Commits: `42581b98`, `29784993`, `998b16ef` — all FOUND in `git log --oneline --all`.

---
*Phase: 60-executor-rung-migration*
*Completed: 2026-08-03*
