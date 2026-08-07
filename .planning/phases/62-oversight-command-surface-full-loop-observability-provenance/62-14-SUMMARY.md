---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 14
subsystem: testing
tags: [kind, phoenix, otel, cull, rescope, budget-envelope, tournament, system-experiment, oversight]

# Dependency graph
requires:
  - phase: 62-03
    provides: the cull cascade + refund arithmetic (cull_cascade.go, cull_refund.go)
  - phase: 62-05
    provides: the OBS-06 Phoenix query recipes (docs/observability.md)
  - phase: 62-06
    provides: rescope hold/re-plan (rescope_hold.go)
  - phase: 62-09
    provides: rescope artifact-push + supersede-on-approval (rescope_supersede.go)
  - phase: 62-10
    provides: budget envelope breach + checkOversightHolds
  - phase: 62-12
    provides: dashboard Oversight section + copy-command templates
  - phase: 62-13
    provides: the Layer B real-pod cull/budget/rescope-hold proofs this plan builds the full
      re-plan/supersede/resume narrative on top of
provides:
  - Live, stub-only (D-14) proof of all three Oversight verbs on a real kind cluster with exact
    quoted evidence (mid-flight cull + refund arithmetic, budget breach + D-12a stickiness +
    resume-clears, rescope hold + re-plan-parks-despite-auto)
  - Live Phoenix provenance proof for all three OBS-06 query recipes (oversight verb spans,
    a System-loop promotion span, a tidepool sibling-group span), with docs/observability.md's
    documented filter_condition= syntax corrected to the verified-working attribute=key:value
    REST form after live confirmation the documented syntax is silently ignored
  - A root-fixed, regression-locked production deadlock (checkOversightHolds' self rescope-hold)
    that made the ENTIRE rescope-approve flow unreachable — the first time this path has ever
    run end-to-end
  - Two further genuine defects found and recorded (not fixed, per the orchestrator's standing
    "root-cause fix before closing" decision, routed to gap-closure plans instead of rushed
    in-session): applyCullRollUp's approve-time self-cull race, and tide resume's missing
    oversight-span emission
  - A complete ci.yaml-only gate sweep for the whole phase (make lint, verify-dashboard-freshness,
    every verify-* check, the helm-lint job, the langgraph-verifier job, and a full make test-int
    at MAKE_EXIT=0 with zero FAIL matches)
affects: [62-gap-closure-defect-2, 62-gap-closure-defect-3, 62-verification]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "checkOversightHolds' three hold-checks (culled/rescope-hold/budget-exhausted) do not all
       walk the same ancestor-chain scope: rescope-hold is deliberately ancestors-only
       (chain[1:]) because the rescoped node's own next required step (re-dispatching its own
       planner) is gated by the SAME condition that only clears on operator approval of that
       re-dispatch's own result — a self-referential hold that must exclude self to ever
       resolve. Culled and budget-exhausted keep the full including-self chain; neither has
       this circular property."
    - "Live fixture hierarchies applied via kubectl apply -f must go leaf-to-root (Task -> Plan
       -> Phase -> Milestone -> Project), never root-to-leaf: a parent's reconciler can fire its
       first reconcile before kubectl's later documents create its children, dispatching a real
       extra planner on top of a fixture's own pre-made ones. kubectl apply -f's sequential,
       synchronous per-document API calls guarantee every earlier document is durably
       List-visible by the time a later one is admitted."
    - "Per-Project-namespace live fixtures need the tide-push/tide-reporter SA+RBAC the chart
       only templates into .Release.Namespace by design (test/integration/kind/failure_test.go's
       ensurePushSARBAC/ensureReporterSARBAC is the copy-paste source), not just tide-subagent."
    - "Phoenix's REST GET /v1/projects/{id}/spans endpoint's real, live-verified filter
       mechanism is the attribute=key:value query parameter (AND-combined across repeats); its
       filter_condition=<python-expr> parameter is accepted (200 OK) but silently ignored on
       this chart version — confirmed with a deliberately-nonexistent attribute key still
       returning the full unfiltered span set, a worse failure mode than an error."

key-files:
  created:
    - .planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-14-oversight-live-proof/RESULT.md
    - .planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-14-oversight-live-proof/ci-gates.log
    - .planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-14-oversight-live-proof/run.log
  modified:
    - Makefile
    - internal/controller/oversight_holds.go
    - internal/controller/oversight_holds_test.go
    - docs/observability.md

key-decisions:
  - "checkOversightHolds' rescope-hold check walks chain[1:] (ancestors only), never the node
     itself — the minimal, well-scoped fix for the self-deadlock, verified not to weaken the
     existing ancestor-hold-blocks-descendant contract (its own paired regression test still
     passes unchanged)."
  - "The applyCullRollUp approve-time self-cull race and the missing tide-resume span were
     NOT fixed in this same session, per the orchestrator's applied standing operator decision
     (root-cause fix, not ship-with-known-issue) routed to dedicated gap-closure plans rather
     than rushed alongside the checkOversightHolds fix under time pressure."
  - "A contaminated first live-proof attempt (mixing the genuine deadlock fix with a fixture
     namespace-RBAC gap and a root-to-leaf apply-order race) was discarded and re-run cleanly
     on the SAME cluster/Phoenix/fixed-controller-image rather than patched together into an
     ambiguous evidence narrative."
  - "docs/observability.md's three Phoenix query recipes corrected from the documented
     attributes[\"k\"]==\"v\" filter_condition= syntax (live-confirmed silently ignored) to the
     verified-working attribute=key:value REST form; the resume-gap and
     loop.kind-requires-AttemptID caveats were added inline."

requirements-completed: [OVR-05, OBS-06]

# Metrics
duration: ~1h50m
completed: 2026-08-07
---

# Phase 62 Plan 14: Live Oversight Three-Verb Proof + Phoenix Provenance Summary

**Live stub-only proof of cull/rescope/budget on a real kind cluster with exact refund
arithmetic and live Phoenix span queries — found and root-fixed a production deadlock that
made the entire rescope-approve flow unreachable, and surfaced two further genuine defects
routed to gap-closure rather than rushed in-session.**

## Performance

- **Duration:** ~1h50m
- **Started:** 2026-08-07T07:04:43Z (Task 1 ci-gate sweep start)
- **Completed:** 2026-08-07T08:46:36Z
- **Tasks:** 2 of 3 (Task 3 is the operator checkpoint; verdict applied by the orchestrator
  from standing decisions — see `RESULT.md`'s `## Operator verdict`)
- **Files modified:** 6 (3 created, 4 modified, excluding this SUMMARY)

## Accomplishments

- **Every ci.yaml-only gate green inside the phase** — `make lint`, `verify-dashboard-freshness`,
  every `verify-*` check, the helm-lint job (chart regen + reproducibility + `helm-assert`), the
  langgraph-verifier job (287 pytest + image build + adversarial read-only proof), and a full
  `make test-int` (Layer A envtest 56/56, Layer A2 heavy specs, Layer B kind 37/37 Ginkgo specs
  plus every plain go-test contract test) at `MAKE_EXIT=0` with zero `^--- FAIL|^FAIL\s` matches.
  Closed a live-discovered gap in `verify-no-legacy-api-refs`'s sanctioned exclusion list
  (the Python mirror of `pkg/dispatch/envelope_test.go`'s own sanctioned drift-boundary test
  was never added to the exclusion list).
- **Leg 1 (cull) — clean pass.** Dry-run preview, force cull, real dispatch pod killed, sibling
  Task's pod stayed Running, a cross-milestone dependent Phase (linked via declared
  `dependsOn`) reached `Culled`, and the refund arithmetic is exact:
  `200000 + (50000 - 100) = 249900` on the ancestor Milestone's envelope, the culled Phase's
  own envelope retired to `100` (= committed).
- **Leg 2 (rescope) — found and root-fixed a genuine production deadlock.** The rescope hold +
  in-flight kill worked, but the fresh re-plan could never dispatch: `checkOversightHolds`
  checked the rescoped node's OWN not-yet-cleared `RescopeHold` condition against itself,
  permanently blocking the exact re-dispatch that condition's own clearing depends on. RED-first
  regression (`TestOversightHolds_SelfRescopeHold_DoesNotBlockOwnPlannerRedispatch`), fixed
  (`chain[1:]` — ancestors only, for the rescope-hold check specifically), controller image
  rebuilt and redeployed, re-verified live: the re-plan then parked at `AwaitingApproval`
  despite the project's `auto` gate profile within ~9 seconds. This is the first time the
  rescope-approve flow has ever run end-to-end (62-13 explicitly deferred it to this plan).
  A SECOND defect then surfaced during the same leg: the approve-triggered supersede cascade
  incorrectly culled the just-approved `phase-c1` itself (not just its superseded old subtree)
  in a narrow timing race — `applyCullRollUp` saw the node's only visible member (its old,
  now-culled Task) as "100% culled" before the fresh re-planned Task had materialized. Per the
  orchestrator's applied standing decision, this was recorded (not fixed) and routed to
  gap-closure.
- **Leg 3 (budget) — clean pass.** Breach scoped to exactly one Phase, sibling Phase's Task
  reached `Succeeded` unaffected, a second Task under the same parked Phase never dispatched a
  Job, raising the envelope alone left the park sticky (D-12a), and `tide resume` cleared it.
- **Both remaining OBS-06 provenance shapes proven live, zero spend.** A config-declared
  plan-level tournament round (N=3 siblings + reduce, all stub) produced real
  `tide.tidepool.group`/`role`/`index` spans; a `SystemCandidate`+`SystemExperiment` promotion
  (stub-repointed verifier, deterministic `APPROVED` verdict) applied
  `Levels.task.model=obs06-promoted-marker` and produced a real `system.promote` span.
- **A real Phoenix query-recipe defect found and fixed in the docs.** The documented
  `attributes["k"] == "v"` / `filter_condition=` syntax is accepted (200 OK) but silently
  ignored by this Phoenix chart version — confirmed with a deliberately bogus attribute key,
  which still returned the full unfiltered span set. Corrected `docs/observability.md` to the
  verified-working `attribute=key:value` REST query form for all three recipes, and documented
  the `tide resume` span gap and the `loop.kind`-requires-`AttemptID` stub-tier caveat inline.
- **Zero spend, clean credential scan, cluster torn down.** Every dispatch across all three legs
  plus the tournament round and the SystemExperiment evaluator resolved to the stub subagent
  image; no real `ANTHROPIC_API_KEY` was ever configured.

## Task Commits

1. **Task 1: ci-gate sweep + CRANK-07 sanctioned-set fix** - `4c74a2c2` (test)
2. **In-plan defect fix: checkOversightHolds self rescope-hold deadlock** - `a6b3e8c5` (fix)
3. **Task 2: live three-verb proof + Phoenix OBS-06 provenance leg** - `d53bd4ca` (test)

**Plan metadata:** committed separately after this SUMMARY (docs: complete plan).

## Files Created/Modified

- `.planning/phases/62-.../62-14-oversight-live-proof/ci-gates.log` - full ci.yaml gate sweep transcript
- `.planning/phases/62-.../62-14-oversight-live-proof/RESULT.md` - the full OVR-05/OBS-06 evidence record, including the operator verdict
- `.planning/phases/62-.../62-14-oversight-live-proof/run.log` - full command-by-command live-cluster transcript
- `Makefile` - `verify-no-legacy-api-refs`'s sanctioned exclusion list extended for `test_envelope.py`'s legitimate skewed-apiVersion test
- `internal/controller/oversight_holds.go` - `checkOversightHolds`' rescope-hold check now walks `chain[1:]` (ancestors only)
- `internal/controller/oversight_holds_test.go` - RED-first regression `TestOversightHolds_SelfRescopeHold_DoesNotBlockOwnPlannerRedispatch`, paired with the existing ancestor-hold test
- `docs/observability.md` - the three Phoenix query recipes corrected to the verified-working `attribute=key:value` form; resume-gap and `AttemptID` caveats added

## Decisions Made

- Fixed the `checkOversightHolds` self-deadlock in-session (Rule 1 — a minimal, well-scoped bug
  fix to a single shared chokepoint, not architectural): it 100%-reproducibly blocked the entire
  rescope-approve flow, and a clear, correct, narrowly-scoped fix was available with an existing
  paired test proving no regression.
- Did NOT fix the `applyCullRollUp` race or the missing `tide resume` span in-session: both
  require an architectural decision about fix shape (Rule 4) — this was independently confirmed
  by root-causing the resume-span gap far enough to learn the CLI has no OTel export
  infrastructure at all, meaning a "quick" fix there was never actually available. The
  orchestrator's checkpoint verdict confirms this judgment and specifies the recommended shape
  for defect #2 (manager-side emission at the resume-reconcile edge, mirroring the D-16
  retroactive-span pattern) — routed to gap-closure plans rather than rushed here.
- Discarded and cleanly re-ran the first live-proof attempt after it became contaminated by a
  fixture-setup gap (missing per-namespace SA/RBAC) and a root-to-leaf apply-order race,
  rather than stitching together an ambiguous evidence narrative — evidence integrity over
  session-time economy.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] `verify-no-legacy-api-refs` sanctioned-set gap**
- **Found during:** Task 1's ci-gate sweep
- **Issue:** the gate failed on `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py`,
  the Python mirror of `pkg/dispatch/envelope_test.go`'s own sanctioned drift-boundary test
  (both legitimately test rejection of a skewed CRD apiVersion) — the sanctioned exclusion list
  had never been extended to cover the Python mirror.
- **Fix:** extended the exclusion with two line-scoped `grep -v` patterns matching the existing
  precedent's convention.
- **Files modified:** `Makefile`.
- **Verification:** gate re-run green; the fresh `make test-int` full sweep also passed clean.
- **Committed in:** `4c74a2c2`.

**2. [Rule 1 - Bug] `checkOversightHolds` self rescope-hold deadlock**
- **Found during:** Task 2's Leg 2 (rescope) — the first live end-to-end exercise of the full
  hold → re-plan → AwaitingApproval → approve → supersede sequence.
- **Issue:** every dispatch reconciler checks its own node against `checkOversightHolds`'
  rescope-hold pass before dispatching; a rescoped node's own not-yet-cleared `RescopeHold`
  condition blocked its own required re-dispatch forever (the condition only clears on
  approval, which requires that same re-dispatch to succeed first).
- **Fix:** the rescope-hold check walks `chain[1:]` (ancestors only), never the node itself.
  Culled and budget-exhausted checks unchanged (full chain, including self).
- **Files modified:** `internal/controller/oversight_holds.go`,
  `internal/controller/oversight_holds_test.go` (RED-first regression, paired with the existing
  ancestor-hold test which still passes unchanged).
- **Verification:** new test RED before the fix, GREEN after; full `internal/controller`
  package green; re-verified live end-to-end on the fixed, redeployed controller image
  (re-plan reached `AwaitingApproval` within ~9 seconds).
- **Committed in:** `a6b3e8c5`.

---

**Total deviations:** 2 auto-fixed (1× Rule 3, 1× Rule 1).
**Impact on plan:** Both were necessary for correctness and for Task 2 to reach a completable
state at all — the second is the exact "found because we finally ran the real path" outcome
Phase 62 Plan 14 exists to produce. No scope creep beyond what the live proof's own
acceptance criteria demanded.

## Issues Encountered

- **Two further genuine defects surfaced and were NOT fixed** (per the orchestrator's applied
  standing operator decision, "root-cause fix before closing, not ship-with-known-issue" —
  routed to dedicated gap-closure plans instead of a rushed in-session fix): the
  `applyCullRollUp` approve-time self-cull race, and `tide resume`'s missing oversight-span
  emission. Full root-cause analysis and the orchestrator-specified recommended fix shape for
  each are in `RESULT.md` §2c/§6 and the `## Operator verdict` section.
- **Dashboard visual checks were not performed** — no browser-automation/screenshot tool was
  available in this session. Only API-level checks (config endpoint, HTTP reachability) were
  done. Per the orchestrator's verdict, this is recorded for HUMAN-UAT, not silently dropped.
- **The first live-proof attempt was discarded** after becoming contaminated by a fixture
  namespace-RBAC gap (missing `tide-push`/`tide-reporter` ServiceAccounts) and a root-to-leaf
  `kubectl apply` ordering race against the reconcilers' own idempotency guards, both fixed in
  the fixture itself (not the product) before the clean re-run. Full writeup in `RESULT.md` §0
  and §2a.

## User Setup Required

None — no external service configuration required.

## Next Phase Readiness

- **Gap-closure plans needed before Phase 62 verification** for defects #2 and #3 (see
  `RESULT.md`'s `## Operator verdict` for the exact scope and recommended fix shape for each).
- **Dashboard visual checks** (dimmed culled subtree, envelope gauge, paste-a-copied-command)
  are recorded as an open HUMAN-UAT item, not closed.
- Defect #1 (`checkOversightHolds` self-deadlock) is fully closed — root-fixed,
  regression-locked, re-verified live. No further action needed.
- OVR-05 and OBS-06 requirements are evidenced but not yet fully clean — Phase 62 verification
  should read `RESULT.md` in full before considering the phase closeable.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Plan: 14*
*Completed: 2026-08-07*
