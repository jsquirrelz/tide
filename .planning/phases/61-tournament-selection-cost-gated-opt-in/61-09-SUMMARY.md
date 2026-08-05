---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 09
subsystem: infra
tags: [kubernetes, native-sidecar, probes, credproxy, startup-race, tdd]

# Dependency graph
requires:
  - phase: 61-tournament-selection-cost-gated-opt-in
    provides: "61-08's live billable proof + the root-caused credproxy startup race debug note (.planning/debug/credproxy-loopback-bind-readiness-probe-unreachable-61-08.md)"
provides:
  - "credproxy sidecar ReadinessProbe/StartupProbe as ExecActions reaching the loopback-only bind (127.0.0.1:8443)"
  - "credproxy binary -check-ready mode (fail-closed TCP dial, no server start, no required-env read)"
  - "internal/credproxy.CheckReady(addr, timeout) — reusable fail-closed readiness primitive"
  - "removal of the dead TIDE_PROXY_LISTEN env var from the credproxy container spec"
affects: [61-10, "any future phase touching internal/dispatch/podjob/jobspec.go's credproxy container spec"]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "K8s 1.33 native-sidecar StartupProbe is the real ordering gate (RestartPolicy: Always + StartupProbe, not a bare ReadinessProbe) for anything the main container must wait on"
    - "ExecAction probes for loopback-only listeners — TCPSocketAction is dialed by kubelet from the node against the Pod IP and can never reach 127.0.0.1; ExecAction runs in-container-netns"
    - "distroless sidecar images expose a -check-ready self-probe subcommand on the same binary instead of shelling out to nc/curl (no shell in the image)"

key-files:
  created:
    - internal/credproxy/readycheck.go
    - internal/credproxy/readycheck_test.go
  modified:
    - internal/dispatch/podjob/jobspec.go
    - internal/dispatch/podjob/jobspec_test.go
    - cmd/credproxy/main.go

key-decisions:
  - "ExecAction (not reviving TIDE_PROXY_LISTEN to bind 0.0.0.0) — preserves the deliberate loopback-only security property per the debug note's recommended fix shape (a)"
  - "StartupProbe timing (PeriodSeconds:1, FailureThreshold:30, TimeoutSeconds:2 — ~30s bind budget) stays a jobspec.go code constant, not a chart knob — values.yaml is a FIXED contract"
  - "-check-ready exits before requireEnv() calls so the probe never needs ANTHROPIC_API_KEY/TIDE_SIGNING_KEY in its own exec context"

patterns-established:
  - "Pattern: RED-first regression tests extend the existing TestBuildJobSpec_Credproxy* test group in jobspec_test.go rather than forking a new file"

requirements-completed: [FAN-05]

# Metrics
duration: 9min
completed: 2026-08-05
---

# Phase 61 Plan 09: Credproxy Sidecar Startup Race Fix Summary

**ExecAction StartupProbe/ReadinessProbe (invoking `credproxy -check-ready` in-container-netns) replace the structurally-broken node-dialed TCPSocketAction, closing the ECONNREFUSED startup race that blocked 61-08's D-15 assertions 4-5; the loopback-only bind and the dead `TIDE_PROXY_LISTEN` env var are resolved (preserved / removed respectively).**

## Performance

- **Duration:** 9 min
- **Started:** 2026-08-05T02:55:30Z
- **Completed:** 2026-08-05T03:03:11Z
- **Tasks:** 2 completed
- **Files modified:** 5 (2 created, 3 modified)

## Accomplishments

- Closed the structural credproxy startup race root-caused in `.planning/debug/credproxy-loopback-bind-readiness-probe-unreachable-61-08.md`: the sidecar's `ReadinessProbe` is now an `ExecAction` that runs inside the container's own network namespace, so it can actually reach the loopback-only bind (a `TCPSocketAction` dialed by kubelet from the node structurally never could).
- Added a `StartupProbe` — the real K8s 1.33 native-sidecar ordering gate — so the main subagent container's start is now blocked until credproxy's TLS listener is genuinely bound, instead of merely until its process has begun running.
- Removed the dead `TIDE_PROXY_LISTEN=0.0.0.0:8443` env var (never read by `cmd/credproxy/main.go`); the loopback-only bind (`--listen-addr` default `127.0.0.1:8443`) is preserved unchanged and can no longer be misread as silently overridable.
- Added a reusable, fail-closed `credproxy.CheckReady(addr, timeout)` primitive plus a `-check-ready` CLI mode that exits 0/1 without starting the server or reading any required env vars.

## Task Commits

Each task was committed atomically:

1. **Task 1: RED — regression tests reproducing the credproxy sidecar wiring defect** - `01d61a5f` (test)
2. **Task 2: GREEN — add -check-ready to credproxy, rewire the sidecar probes, remove the dead env var** - `730e3bcd` (fix)

**Plan metadata:** (SUMMARY commit, made after this file)

## Files Created/Modified

- `internal/credproxy/readycheck.go` - `CheckReady(addr, timeout)`, the fail-closed TCP-dial readiness check
- `internal/credproxy/readycheck_test.go` - RED-first behavior tests for `CheckReady` (listener bound → nil; nothing listening → non-nil)
- `internal/dispatch/podjob/jobspec.go` - credproxy container spec: ExecAction ReadinessProbe + new StartupProbe, dead `TIDE_PROXY_LISTEN` env removed, now-unused `intstr` import dropped
- `internal/dispatch/podjob/jobspec_test.go` - three RED-first regression tests extending the existing `TestBuildJobSpec_Credproxy*` group
- `cmd/credproxy/main.go` - `-check-ready` flag; early-exits (before `requireEnv`/cert-mint/server-start) by dialing `--listen-addr` via `credproxy.CheckReady`

## Decisions Made

- Chose the debug note's fix shape (a) — ExecAction probes — over shape (b) (reviving `TIDE_PROXY_LISTEN` to bind `0.0.0.0`), which would have widened the pod-network attack surface and contradicted the deliberate loopback-only security property (T-61-09-01).
- Probe timing (`PeriodSeconds:1`, `FailureThreshold:30`, `TimeoutSeconds:2`) is a `jobspec.go` code constant rather than a new chart knob, consistent with `values.yaml` being a FIXED contract and the threat register's T-61-09-04 disposition (accept — no operator-tunable weakening surface).
- `-check-ready` runs before `requireEnv()` so the readiness probe itself never requires `ANTHROPIC_API_KEY`/`TIDE_SIGNING_KEY` to be present in its own exec invocation (T-61-09-02).

## Deviations from Plan

None — plan executed exactly as written. Both tasks matched their `<action>`/`<behavior>` specs; no Rule 1-4 deviations were needed.

One environment note (not a deviation from plan scope): `cmd/tide-demo-init` failed `go build ./...` in this worktree because its gitignored `//go:embed all:fixture` directory hadn't been materialized yet (`make demo-fixture` / `go generate ./cmd/tide-demo-init/...`). This is unrelated to any file this plan touches; it was resolved by running the generate step (a build-prerequisite, not a code change) so `make lint`/`make manifests` could run to completion, and left no untracked artifacts (the fixture dir is gitignored).

## Issues Encountered

None beyond the environment note above.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The structural fix is asserted by unit tests only (`go build`/`go vet`/`golangci-lint` clean; `make manifests` zero diff; all RED tests now GREEN). It has NOT yet been proven live against the real startup race under host contention — that is 61-10's explicit job (a live billable re-lap, per the plan's own `<success_criteria>`: "asserted structurally (unit tests) here, and proven live in 61-10").
- No blockers. `internal/dispatch/podjob/jobspec.go`'s credproxy container spec, `cmd/credproxy/main.go`, and `internal/credproxy/` are all in a clean, lint-clean state ready for the image rebuild 61-10 will need (the fix lives in both the `tide-credproxy` image and the controller-authored Job spec — both must be rebuilt from HEAD before the re-lap).

## Threat Flags

None — all four threat-register entries scoped to this plan (T-61-09-01..04, T-61-09-SC) were addressed as `mitigate`/`accept` dispositions in the fix itself; no new unaddressed security-relevant surface was introduced.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-05*

## Self-Check: PASSED

- FOUND: internal/credproxy/readycheck.go
- FOUND: internal/credproxy/readycheck_test.go
- FOUND: .planning/phases/61-tournament-selection-cost-gated-opt-in/61-09-SUMMARY.md
- FOUND commit: 01d61a5f (RED)
- FOUND commit: 730e3bcd (GREEN)
- FOUND commit: fe09b1d4 (SUMMARY)
