---
status: verified
integration_gate: BLOCKED
trigger: Resume from the handoff docs; lap 16 admitted three verifier Jobs against cap two
created: 2026-09-13
updated: 2026-09-13
workflow: gsd-debug
---

## Current Focus

Hypothesis: cached List followed by independent Create admits concurrent
verifier dispatches against the same free capacity. There is no verifier pool
semaphore; all single/panel/level/filter/tournament admission paths need the
same exclusion and authoritative Job reads through creation.

Next action: investigate the separate lap-18 release-writer failure using
[chaos-release-writer.md](chaos-release-writer.md). F-92 passed its live cap
case; the whole integration gate remains BLOCKED.

## Evidence

- Lap 16 `/tmp/tide-testint-16.log`: heavy 62/62; kind 36/37;
  verifier_concurrency_test.go:193 observed 3 against 2.
- Exported manager log in `kind-logs-tide-test/spec-1789331185124904000`:
  verify-task-0 dispatched at 20:26:05.843Z, verify-task-2 at
  20:26:06.022Z, verify-task-1 at 20:26:06.025Z.
- Source: dispatchVerifier reads verifierInFlightCount through r.Client
  (cached), then creates independently. Same structure at other verifier tiers.
- Lap 17 passed this spec (max observed 2), but make was terminated by signal 15
  during the tournament spec. No complete green integration result exists.
- Gauge timing causality remains unproven. Neither a successful retry nor the
  source race alone establishes whether the gauges affected this lap's timing.

## Scope

Fix the observed verifier admission race. Signing-key lifecycle and production
deployment decisions remain separate. No paid calls required for this defect.

## Verified fix (F-92)

A shared per-project admission lock now spans authoritative Job reads through
creation at Task, Plan, higher-level, panel, filter and tournament dispatch.
The manager already wires CompletionReader to GetAPIReader for every tier;
that reader now also supplies admission counts and filter/tournament existence
checks. Waiting and active dispatches retain the lock entry; the last caller
removes it. Jobs remain the durable capacity records across restart.

Verification:
- Initial RED: cache lag and concurrent dispatch each admitted 3 against 2.
- Independent mutations: removing locks reproduces concurrent over-admission;
  restoring cached reads fails Task/Plan/level/panel/filter/tournament cases.
  Logs: `/tmp/tide-verifier-cap-mutation-{no-lock,cached-reader}.log`.
- `go test -race ./internal/controller -run '^TestVerifierAdmission' -count=1`
  passed (`/tmp/tide-verifier-cap-race.log`).
- `make test`: MAKE_EXIT=0; controller package 153.622s, 78.8% coverage
  (`/tmp/tide-verifier-cap-unit.log`).
- `make lint-fix`: 0 issues (`/tmp/tide-verifier-cap-lint-final.log`);
  reused the installed pinned custom linter via make's `-o` on its binary.
- Source history: Task count gate dates to `5c3cb803`, filter to `b8493685`;
  both predate the gauges. Gauge influence on lap 16 timing remains unproven.

Integration lap 18: `/tmp/tide-testint-18.log`, fresh dedicated `tide-test`
cluster after preserving the interrupted lap's logs. Layer A 62/62; heavy
controller package passed (126.496s); all plain Go/Helm contract tests passed;
Kind 36/37, 0 skipped, MAKE_EXIT=2. The sole failure was
`chaos_resume_test.go:456`: the fixture's release-writer Job did not report
Complete within 120s. This is recorded separately as F-93, NOT dismissed as
unrelated and NOT counted as a green full run.

The F-92 live verifier case PASSED: max observed in-flight 2 (cap 2), drained
to zero, no Task stranded in Verifying. Three-seat panels, tournaments and
all-level generate/filter also passed. The actual running manager Pod
`tide-controller-manager-8dbfb77d9-tm7km` (created 22:09:27Z) reported image ID
`sha256:91199cd6396f4bab6bdebb82e458e185a2e8e686bbdb6aee9905bceebe054f3a`,
matching the rebuilt image exactly. The suite deleted its owned cluster.
Production and the whole integration gate remain BLOCKED.
