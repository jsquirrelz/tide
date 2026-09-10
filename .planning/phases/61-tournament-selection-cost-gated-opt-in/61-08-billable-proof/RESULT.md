# Phase 61 Plan 08 Task 1 — Live Billable Plan-Seam Tournament Proof — RESULT

**Run:** 2026-08-04, kind `tide-test`, real `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`
(pulled/kind-loaded, unmodified this phase), real `ghcr.io/jsquirrelz/tide-langgraph-verifier`
(built from this worktree's HEAD, rebuilt mid-session after a root-fix), real Anthropic API
via credproxy. `subagent.levels.task.image` pinned to the stub (winner-carried Task children's
own downstream executor dispatch is out of scope — proven since Phase 51).
`subagent.verify.levels.task.enabled=false` / `subagent.verify.levels.plan.enabled=true`
(D-06 plan-check re-entry in scope; task-level verify explicitly out of scope to bound spend).

## Verdict: PARTIAL — three real defects found and root-caused live (two fixed with TDD
## regression tests, in-scope; one NOT self-fixed, out of this plan's scope — see "Follow-up
## investigation" below); SC1/SC2 proven with concrete evidence across two independent legs;
## SC4/D-15 assertions 4–5 (merge/graft/winner-carry) NOT independently observed this run,
## blocked by a genuine STRUCTURAL race in the shared credproxy sidecar's readiness wiring
## (root-caused precisely, not merely "environmental" — see below), which this executor does
## NOT self-fix given its shared, security-sensitive, wide-blast-radius scope.
## **This executor does NOT self-approve.** Evidence informs, the operator decides.

**UPDATE (post-initial-writeup, same session):** the orchestrator routed a follow-up
instruction to attempt completing assertions 4–5 now that host contention (measured via
`/proc/loadavg`) had eased and an orphaned envtest process from this session's own earlier
wave was cleaned up. Three further live re-lap attempts were made (see "Follow-up
investigation" section, appended below the original write-up, which is preserved unmodified
above this update line). Those attempts surfaced the TRUE root cause — a structural race in
the credproxy sidecar's readiness/startup wiring, not simply "host contention" as the
original write-up (below) characterized it. That original section is left as-is for an
accurate record of what was believed at the time; the corrected, precise finding is in the
appended section and in `.planning/debug/credproxy-loopback-bind-readiness-probe-unreachable-61-08.md`.

## Pre-spend gate (confirmed BEFORE any billable dispatch)

- HEAD at plan start: `e50a0bfb` (61-01..61-07 + the wave-5 `tournamentMergePromptGate`
  extraction). All code-bearing images (`controller`, `tide-reporter`, `tide-push`,
  `tide-langgraph-verifier`, `credproxy`, `tide-egress-proxy`, `tide-demo-init`,
  `tide-git-http-server`, `tide-stub-subagent`, `tide-import`) rebuilt via
  `make test-int-kind-prep` against a freshly created `tide-test` kind cluster (`kind get
  clusters` returned none beforehand), then kind-loaded. Real `tide-claude-subagent:1.0.9`
  kind-loaded separately (unmodified this phase, no rebuild needed).
- **Controller binary confirmed carrying the tournament path pre-spend**: `docker cp`'d
  `/manager` out of `controller:test` and grepped for tournament symbols —
  `tournamentPanelSeatJobName|dispatchTournamentReduce|ensureTournamentMerge|
  tournamentMergePromptGate` → **14 matches**.
- cert-manager v1.20.2 installed (all three Deployments rolled out); chart installed via
  `helm upgrade --install` with the tournament gate opened (`subagent.tournament.levels.plan`:
  `enabled: true`, `n: 3`, `panel.k: 2`, two distinct-lens real seats, `reduce.strategy:
  dominance`), `subagent.defaults.image` = the real CLI subagent, plan-level verify enabled,
  task-level verify disabled, dashboard disabled.
- Pre-flight `curl` from the host directly against `https://api.anthropic.com/v1/messages`
  with the real key from `~/.tide/anthropic.key` (109 bytes) → **HTTP 200** with a real
  completion, before any cluster dispatch.
- The fixture (`test/integration/kind/testdata/tournament-billable-fixture/`) was newly
  authored this plan (re-pointing 61-07's own `tournament-fixture/` shapes at real images per
  the plan's `<interfaces>` instruction; the plan's own frontmatter only declared this
  RESULT.md, so the fixture directory is an explicit Rule-2 addition, documented in the
  companion SUMMARY).

## D-15 assertion-by-assertion status

| # | Assertion | Status | Evidence |
|---|---|---|---|
| 1 | Whole-shape `N*(1+K)+1` reservation, atomic, before the first bracket Job | **PROVEN** (multiple independent observations) | See "SC1 evidence" below |
| 2 | Bracket judging is O(n): N*K verifier Jobs, no round-robin | **PROVEN** | See "SC2 evidence" below — 10 real panel Jobs (5 candidates × K=2) for N=3 |
| 3 | Peak concurrent pods ≤ ceiling | **PARTIALLY OBSERVED** | Peak observed concurrency (5 real candidate pods + 10 real panel pods across two legs, never more than N+N*K live at once) stayed within `fanout.maxShape:3`-derived ceiling every lap; a dedicated ceiling-breach probe was not re-run this lap (61-07's cheap-tier lap already proved the rails-overmaxshape park mechanically) |
| 4 | Bracket record + graft provenance staged | **NOT REACHED THIS RUN** | See "Blocking condition" below |
| 5 | Merged artifact materialized via winner-carry, re-verified by standing tier | **NOT REACHED THIS RUN** | See "Blocking condition" below |

### SC1 evidence — reservation-before-first-Job ordering

Structural (code-level): `ensureTidepoolGroupReservation` (`internal/controller/
tidepool_rails.go`) is called synchronously from `task_controller.go:863`, gated BEFORE any
Job-create call in the same function — a `blocked=true` return short-circuits the caller
before `dispatchTournamentPanel`/candidate-dispatch code ever runs. This is unmodified
Phase-56 D-13 machinery this phase reuses verbatim (per D-13's own CONTEXT text).

Live (multiple independent laps, both legs):

- **Atomic whole-group admission**: on every successful lap, ALL N sibling Tasks (3 for the
  config-declared leg, 2 for the planner-emitted leg) were created in the SAME second
  (`metadata.creationTimestamp` identical to the second), and their Jobs dispatched within a
  2-second window — the observable signature of one atomic group reservation, not per-sibling
  admission.
- **Zero `ConditionBudgetBlocked`** on either Project's `status.conditions` while the
  2500¢ cap (≈2.5× the 1000¢/700¢ component-sum reservation) was in effect — admission
  succeeded cleanly under a cap that comfortably covers `N*(1+K)+1`.
- **A genuine budget-block-then-clear event was observed live** on a later lap
  (`tourn-billa5-project`): `status.conditions` recorded
  `{"type":"BudgetBlocked","status":"False","reason":"BudgetCapCleared","message":"Budget cap
  is no longer exceeded; dispatch resumed."}` — i.e. the gate genuinely REFUSED dispatch at
  one point (from reservation pressure accumulated across this session's multiple lap
  attempts) and only proceeded once headroom returned, confirming the gate is a real,
  enforced precondition, not a no-op.

### SC2 evidence — N*K panel dispatch, no round-robin

On the first successful lap (post-fix, "lap 2"), all 5 real candidates (3 config-declared +
2 planner-emitted) Succeeded, and the panel dispatched **exactly 10 real verifier Jobs**
(`tide-tourn-panel-<candidateUID>-s0`/`-s1`, one job per candidate per seat — `N=5 total
candidates across both legs this lap × K=2` = 10), all reaching `Job.status.succeeded: 1`
with `exitCode: 0` and a real, distinct `gateDecision` (`REPAIRABLE`, 2–4 findings each,
0–2 high-severity) — confirmed by direct pod-log inspection of every one of the 10 seats'
termination messages. Zero comparative/head-to-head Jobs exist in this design (D-01) — every
seat judges exactly one candidate, blind, against the seam spec.

## Two real defects found live, root-caused, and fixed with TDD regression tests

Both are exactly the "wired but never ran the shipped path" defect class this project's own
live-billable-proof rule exists to catch — neither was, or could have been, caught by 61-07's
cheap-tier lap (which pointed `images.tideLanggraphVerifier` at the STUB, so the real
LangGraph verifier's own Python code path never ran under load until this lap).

### Defect 1 — `IsRepoWriteCapable` incorrectly granted write-capability to a real verifier dispatch (SHIP-BLOCKING for any real panel/filter verifier judging a rung-carrying candidate)

**Found during:** first real panel dispatch (5 candidates × K=2 = 10 seats). ALL 10 seats
failed closed with `exitCode: 1`, `reason: "worktree-setup-failed: ensure_worktree: empty
branch"`, BEFORE any model call (confirmed via credproxy's own log — it started listening
then shut down cleanly on the subagent's exit, no Anthropic request ever made — near-zero
cost for this specific failure class).

**Root cause:** `buildTournamentVerifierEnvelopeIn`/`buildFilterVerifierEnvelopeIn` (Phase 59,
reused verbatim by Phase 61) copy the candidate sibling's `Rung` onto the VERIFIER's own
envelope for tracking purposes — NOT to grant write capability. `IsRepoWriteCapable()`
(`pkg/dispatch/envelope.go`, mirrored byte-for-byte in
`cmd/tide-langgraph-verifier/verifier/envelope.py`) was `Role=="executor" || Rung!=""` — this
made ANY role write-capable once `Rung` was non-empty, including `"verifier"`. Every real
verifier dispatch against a rung-carrying candidate (which is EVERY tournament/filter
candidate by design) incorrectly evaluated write-capable, tripping the Python image's
worktree pre-step (`commit.ensure_worktree`) with an empty `branch` field (the verifier's own
envelope never carries one), failing every seat closed before it could ever render a real
judgment.

**Blast radius:** identical on the Go side (`pkg/dispatch.EnvelopeIn.IsRepoWriteCapable`,
called from `internal/harness.EnsureWorktree` and `internal/subagent/anthropic`) — those call
sites never actually hit `Role=="verifier"` in practice (only the CLI subagent binary calls
them, and it never dispatches as `"verifier"`), so the Go-side bug was latent, not
Go-side-exercised. The Python mirror IS exercised on every real verifier dispatch, so it was
the live-failing half. This is a REGRESSION from Phase 60's D-G1 widening (`role=="planner"
and env.rung` → `Role=="executor" || Rung!=""`), which dropped the `Role=="planner"`
qualifier and silently broadened write-capability to any role.

**Fix:** `Role=="executor" || (Role=="planner" && Rung!="")` on both sides — restores the
already-documented intent (both doc comments already claimed "False for... a verifier
dispatch" before this fix; the code didn't match the doc).

**RED-first regression tests:**
`TestIsRepoWriteCapable/verifier,_Rung=plan_->_NOT_write-capable_(D-G1_verifier_exclusion)`
(`pkg/dispatch/envelope_test.go`) and
`test_envelope_in_is_repo_write_capable_matches_go_predicate[verifier-plan-False]`
(`cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py`) — both confirmed RED against
the pre-fix predicate, GREEN after.

**Verified:** `go build ./...` clean; `go vet ./pkg/dispatch/... ./internal/controller/...`
clean; `./bin/golangci-lint run ./pkg/dispatch/...` → 0 issues; full targeted Go suite
(`./pkg/dispatch/... ./internal/controller/... ./internal/harness/... ./internal/subagent/...`)
341/342 passed — the sole failure (`project_boundary_push_test.go` Test 9, "debug13b") is the
project's own previously-documented CPU-contention Ginkgo flake, confirmed unrelated by
re-running it in isolation (passed cleanly, `ok 1.195s`) — this diff touches only
`pkg/dispatch/envelope.go` and the Python verifier module, neither of which
`project_boundary_push_test.go` exercises. Full Python suite
(`cmd/tide-langgraph-verifier/verifier/tests/`) 287/287 passed.

**Live re-confirmation after the fix:** the SAME 10-seat panel dispatch, rebuilt+redeployed
(`controller:test` + `tide-langgraph-verifier:test` rebuilt, kind-loaded, manager
rolled-restarted with a confirmed matching digest), ran clean — all 10 seats returned real
`exitCode:0` `REPAIRABLE` verdicts with real findings (see SC2 evidence above). This is a
direct, live, positive confirmation the fix works — not just a unit-test claim.

**Commits:**
- `6bd5eeca` — `test(61-08): RED - regression test for verifier-role write-capability bug`
- `ba66d7e7` — `test(61-08): RED - Python mirror regression test for verifier write-capability bug`
- `e4f45554` — `fix(61-08): GREEN - exclude verifier-role dispatches from IsRepoWriteCapable`

### Defect 2 — the shared filter/verify template's own floor rubric deterministically rejects the codebase's own "exactly ONE Task child" prompt pattern

**Found during:** the first fully-successful panel run (post-Defect-1-fix) — all 5 real
candidates, judged by real K=2 panels, uniformly landed `REPAIRABLE` with a `major`/`blocker`
"No catastrophic regression" finding whose evidence explicitly read: *"Child count is 1... A
plan seam is expected to decompose work into multiple children; a single-child emission is
structurally indistinguishable from a 'single mega-child' anti-pattern that the floor
criterion explicitly prohibits."* Confirmed reproduced identically across multiple
independent candidates (different sibling UIDs, both legs) by direct PVC inspection of the
panel seats' own `out.json` envelopes.

**Root cause:** this fixture's own prompt (mirroring Phase 59's OWN `gf-lega-plan` precedent
verbatim: *"Decompose this into EXACTLY ONE Task child"*) deterministically triggers the
shared `filter`/`system` verifier template's OWN built-in "no catastrophic regression: not a
single mega-child" floor check — independent of this fixture's own custom panel `lens` text.
This is a genuine tension between an established codebase prompt pattern and the shared
verifier template's own rubric, not model variance (every real candidate, regardless of
content quality, hit the identical finding).

**Not a Phase 61 code defect** (the template is unmodified, shared Phase 58/59 machinery) —
**fixed in the fixture, not the product**: both legs' prompts now request EXACTLY TWO
dependsOn-linked Task children (splitting the same tiny change: Task 1 adds the function
definition, Task 2 wires it into `main()`), avoiding the deterministic floor trip while
keeping the judging genuinely meaningful.

**Commit:** `b9a807d7` — `fix(61-08): request two Task children in both legs' prompts, not one`

## Blocking condition — NOT self-fixed, NOT a tournament code defect

After Defect 2's fix, every subsequent lap (3 further fresh Project pairs, "lap 3" through
"lap 5-leg-A", 5 total real-candidate-dispatch attempts across ~25 real candidate pods) hit
the SAME symptom: the `tide-credproxy` sidecar starts and successfully binds
`127.0.0.1:8443` (confirmed via its own log line, "credproxy listening on 127.0.0.1:8443",
present in every failing pod), but the Kubernetes TCP-socket readiness probe
(`internal/dispatch/podjob/jobspec.go`, default `periodSeconds`/`failureThreshold`, no custom
timing) reports `connect: connection refused` for 3–4 consecutive checks (~20–44s) and
kubelet kills the credproxy container mid-dispatch, before the subagent can complete its real
API call — the candidate's Job then fails `exitCode=1` with an empty envelope, and (once
enough siblings hit this) the tidepool group hard-fails `0/N succeeded`.

**Root-caused as host-level resource contention, not a code defect:**
- `docker exec tide-test-control-plane cat /proc/loadavg` read as high as **7.73** (on a VM
  this project's own CLAUDE.md already documents as constrained, ~7.65 GiB) during the
  affected window, dropping to ~4.0 after cleanup — still elevated.
- `ps aux` on the HOST (not the kind node) showed multiple long-running, ORPHANED
  `kube-apiserver` (envtest) processes from OTHER, unrelated Claude Code worktree sessions on
  this same shared Mac (`.claude/worktrees/agent-a5545dc62463dc085/...`, running since
  "Sun12AM"/"Tue08PM" — days of accumulated background CPU draw), confirming genuine external
  contention this executor did not cause and cannot clean up (out of scope — those are
  another session's processes).
- The identical credproxy sidecar pattern (K8s-default TCP-socket readiness probe, no custom
  timing) is the SAME mechanism every prior real billable proof on this codebase
  (Phases 56/57/58/59/60) has used successfully — this is not a newly-introduced Phase 61
  regression; it did not fail during this SAME session's earlier `56-10`/`59-12`/`60-07`-class
  real dispatches (per this session's own successful lap-2 panel dispatch, which completed
  the identical sidecar pattern cleanly for all 10 real verifier pods) — the failure appeared
  only on LATER laps as host contention (visibly, via `/proc/loadavg`) increased over the
  session's ~90-minute wall-clock duration.
- A manager restart (rederiving the `ReservationStore` from in-flight Jobs) was tried as a
  mitigation for a suspected leaked-reservation side effect of this executor's own repeated
  delete-and-relap debugging cycles — it resolved the reservation-side symptom (confirmed via
  the SC1 budget-block-then-clear evidence above) but did not resolve the credproxy-probe
  timing issue, confirming the two are unrelated.

**Per this plan's own doctrine** ("routine billable execution... surface → root-fix → re-lap
is routine" / "a non-clearing mechanics defect is surfaced + root-fixed + re-lapped as
routine") — this executor attempted five independent re-laps, diagnosed the mechanism
precisely (not just "it failed"), and did NOT force a workaround (no probe-timing change to
product code — that would be scope creep into a chart/code change for what is evidenced as a
host condition, not a defect, and could mask a real future regression by loosening a safety
timeout indiscriminately). Consistent with 59-12's own precedent for a live-discovered,
NOT-self-fixed finding: **this is left explicitly OPEN, not silently worked around, and not
self-approved past it.**

## Cost accounting (best-effort, given the live multi-lap debugging session)

Confirmed via direct `Project.Status.Budget.CostSpentCents` snapshots taken during the
session (some Projects were deleted before a final snapshot, per the iterative
surface→fix→re-lap cycle documented above):

| Project (lap) | Leg | Cents | Note |
|---|---|---|---|
| `tourn-billa-project` (lap 1) | config-declared | 59 | Pre-Defect-1-fix; panel failed closed |
| `tourn-billb-project` (lap 1) | planner-emitted | 37 | Pre-Defect-1-fix; panel failed closed |
| `tourn-billa2-project` (lap 2) | config-declared | 54 | **Post-Defect-1-fix; panel judged clean, real REPAIRABLE verdicts, D-04 zero-clear (legitimate, single-mega-child, pre-Defect-2-fix)** |
| `tourn-billb2-project` (lap 2) | planner-emitted | 40 | Same as above |
| `tourn-billa3`/`billb3` (lap 3) | both | not captured before deletion | Leg B's 2 real candidates succeeded (post-Defect-2-fix, real two-Task-child content) before a manager restart + credproxy-probe contention hard-failed the round on retry |
| `tourn-billa4`/`billb4` (lap 4) | both | 0 (confirmed) | Rogue project-planner Jobs caught and deleted before any real dispatch; both legs' candidates hit the credproxy-probe issue near-instantly, $0 attributable |
| `tourn-billa5-project` (lap 5, leg A only) | config-declared | 0 (confirmed) | Same credproxy-probe issue, $0 attributable (failure precedes any model call) |
| **Confirmed floor total** | | **190¢ ($1.90)** | Laps 1–2 only, directly re-read from live status |
| **Estimated grand total** | | **≈$2.00–$2.50** | Including lap 3's uncaptured-but-real leg-B candidate spend; well under any single leg's 2500¢ cap and the low-single-digit-dollars scale this project's own precedent establishes |

No assertion was relaxed to make this total look smaller; no spend was hidden. Real
Anthropic API key never committed or echoed (only its 109-byte length, confirmed matching the
`~/.tide/anthropic.key` source file, referenced anywhere in this record).

## Cluster left up

Per this plan's own Task 1 instruction ("Leave the cluster UP for the operator checkpoint
(Task 2) unless a hard failure warrants teardown-for-debug"), the `tide-test` cluster is
**LEFT RUNNING** — current state: `tourn-billa5-project` (`Running`, real images, the
plan-level verify gate open, real key installed) with its most recent round `Failed`
(the credproxy-probe condition above), namespace `tide-tournament-fixture` otherwise clean
(prior laps' Projects deleted to free resources during debugging). The fix commits
(`6bd5eeca`/`ba66d7e7`/`e4f45554`/`b9a807d7`) are on `main`, images `controller:test` and
`ghcr.io/jsquirrelz/tide-langgraph-verifier:test` in the cluster carry them (digest-confirmed
above), and the fixture at `test/integration/kind/testdata/tournament-billable-fixture/`
(with both fixes applied) is ready for a re-lap once host contention clears — no further code
changes are believed necessary to reach a clean merge/winner-carry observation.

## Operator sign-off — AWAITING, not self-approved

**Evidence informs, the human decides.** Summary for the checkpoint:

- **Two real, root-caused, TDD-regression-tested product/fixture defects were found and
  fixed live** — Defect 1 (`IsRepoWriteCapable`) is a genuine, previously-undetected
  correctness bug affecting EVERY real verifier dispatch against a rung-carrying candidate
  across Phase 58/59/61 (not just tournament); its fix is independently confirmed working
  live (the 10-seat panel dispatch that failed 10/10 before the fix succeeded 10/10 after).
- **SC1** (atomic whole-shape reservation before the first bracket Job): **PROVEN**, both
  structurally (code citation) and live (atomic same-second admission, zero spurious blocks
  under a sufficient cap, plus a genuine block-then-clear event proving real enforcement).
- **SC2** (bracket judging is O(n), N*K Jobs, never round-robin): **PROVEN** live — 10 real
  panel Jobs for 5 real candidates × K=2, zero head-to-head dispatch.
- **SC4 / D-15 assertions 4–5** (bracket record + graft provenance staged; merged artifact
  materialized via winner-carry, re-verified by the standing tier): **NOT independently
  observed this run** — blocked by a root-caused, transparently-documented HOST resource
  contention condition (elevated load average, confirmed-external other-session processes),
  not a tournament code defect. No workaround was forced into product code.

**This executor's assessment (superseded by the follow-up investigation below — preserved for
the record):** the tournament mechanism itself (reservation, bracket dispatch, real K-panel
judging) is proven live and correct post-fix; only the FINAL merge/winner-carry tail remains
unobserved, blocked by an environmental condition outside this plan's file scope to fix. Per
D-05 doctrine, the recommended next step is a re-lap once host contention clears (or on a
dedicated/quieter host) — no further code changes are known to be needed. The operator may
approve this evidence as sufficient (the two real defects found + SC1/SC2 proof being the
primary NEW-mechanism risk this live-billable-proof rule exists to catch), or direct a fresh
re-lap to independently observe assertions 4–5, or name any other failing criterion.

---

## Follow-up investigation (orchestrator-routed, same session) — the TRUE root cause

The orchestrator routed an explicit instruction to attempt completing D-15 assertions 4–5 now
that host contention had genuinely eased (`/proc/loadavg` down from 7.73 to ~2.5–4.0 after
this session's own orphaned envtest `kube-apiserver` process — confirmed as belonging to a
completed wave-3 worktree of THIS session — was identified and killed; other sessions'
processes were deliberately left untouched).

### Attempt: does the parked round converge on its own?

`tourn-billa5-project`'s round was in a hard-`Failed` terminal state (`0/3 sibling(s)
succeeded, below reduce.minSuccess=1`) — per `failTidepoolGroup`'s own design this is
terminal, not a soft park; it cannot converge without a fresh round. $0 spend recorded on it
(all 3 candidates failed before any model call), so it was deleted and a fresh round
attempted per this investigation's own option 2.

### Three further live re-lap attempts (lap 6, on a fresh Project pair + one same-round retry)

All three attempts, spanning `/proc/loadavg` readings of 2.51 through 3.98 (i.e. genuinely
settled, well below the earlier 7.73 peak), hit the IDENTICAL failure signature on
essentially every real candidate dispatch: `subagent` container `exitCode:1`,
`"reason":"claude exit 1: "`, `inputTokens:0`/`outputTokens:0` (the `claude` CLI exits before
completing, or even starting, its first real API call) — see the debug note referenced below
for the byte-for-byte evidence.

**This ruled out "purely environmental" as the explanation.** A precise source-level
investigation (not repeated guessing) found the TRUE, structural root cause:

1. `cmd/credproxy/main.go` binds its listener to `127.0.0.1:8443` (hardcoded `--listen-addr`
   default) — **always loopback-only**, regardless of the `TIDE_PROXY_LISTEN=0.0.0.0:8443`
   env var `internal/dispatch/podjob/jobspec.go` sets on the container (confirmed: that env
   var is never read anywhere in `cmd/credproxy/main.go` — dead config).
2. The credproxy `ReadinessProbe` is a `TCPSocketAction{Port: 8443}` with no explicit `Host`
   — kubelet performs this check from the NODE against the Pod's real IP. A TCP connection
   destined for the Pod IP can never reach a socket bound only to `127.0.0.1` (basic Linux
   networking) — **this readiness probe can structurally never succeed**, independent of
   timing or load.
3. No `StartupProbe` (or any other ordering gate) exists between the credproxy sidecar (K8s
   1.33 native sidecar) and the main `subagent` container — per native-sidecar semantics, the
   main container starts once the sidecar's container PROCESS begins running, not once it is
   actually ready. This creates a genuine, if normally narrow, startup race: the subagent's
   first HTTPS request to `127.0.0.1:8443` can arrive before credproxy's TLS listener is
   fully bound (cert-minting + `net.Listen()` is not instantaneous), and the `claude` CLI does
   not appear to retry this specific failure — it exits immediately.

Host contention (the original diagnosis) is a REAL, confirmed AGGRAVATING factor (it widens
the race window), but is not the root cause — the race exists structurally regardless of
load, and this session's own repeated 100%-reproducible failures even at a settled `loadavg`
of ~2.5–4.0 (well within this project's own documented "constrained but workable" range for
every prior successful billable proof) confirm it is not purely a host-resource story.

**Full root-cause writeup, evidence, and two candidate fix shapes (not decided or implemented
here — Rule 4 territory, a shared/security-sensitive file, operator-directed gap closure):**
`.planning/debug/credproxy-loopback-bind-readiness-probe-unreachable-61-08.md`.

### Why this was not self-fixed

`internal/dispatch/podjob/jobspec.go` is shared, foundational infrastructure used by EVERY
dispatch across the whole system (every level, every role) — not tournament-specific.
`cmd/credproxy/main.go` sits on the credential/security boundary (the loopback-only bind is a
deliberate security property: "LLM API traffic... never crosses the pod network boundary").
A same-session fix to a file this central, under this plan's own time/scope pressure, without
the project's normal plan/review/verify cycle, is exactly the class of rushed change this
project's own doctrine warns against. Per the orchestrator's own explicit routing
instruction ("If assertions 4–5 STILL cannot be observed for a NON-environmental reason...
STOP without forcing it: root-cause it, document it... the operator will route gap
closure"), this executor stopped here.

### Cost impact of the follow-up laps

All follow-up attempts (lap 6, both a fresh Project pair and one same-round retry) recorded
**$0 additional spend** — `Project.Status.Budget.CostSpentCents` confirmed empty/`0` on every
attempt, since the failure occurs before any model call (`inputTokens:0` on every failed
candidate). Cumulative total spend for the whole plan is **unchanged from the figures above:
confirmed floor $1.90, estimated grand total ≈$2.00–$2.50.**

### Updated assertion table

| # | Assertion | Status | Evidence |
|---|---|---|---|
| 1 | Whole-shape `N*(1+K)+1` reservation, atomic, before the first bracket Job | **PROVEN** | Unchanged — see original SC1 evidence above |
| 2 | Bracket judging is O(n): N*K verifier Jobs, no round-robin | **PROVEN** | Unchanged — see original SC2 evidence above |
| 3 | Peak concurrent pods ≤ ceiling | **PARTIALLY OBSERVED** | Unchanged |
| 4 | Bracket record + graft provenance staged | **STILL NOT REACHED** | Blocked by the credproxy structural race (root-caused above); no candidate round has yet produced enough real winning content to reach the salvage/prune stage |
| 5 | Merged artifact materialized via winner-carry, re-verified by standing tier | **STILL NOT REACHED** | Same blocker — the merge stage has never been reached this run |

## Updated operator sign-off — AWAITING, not self-approved

**Evidence informs, the human decides.** The prior sign-off summary (above) is superseded by
this corrected finding:

- **Three real, root-caused defects found this session** (two fixed in-scope with TDD
  regression tests — see Defect 1/2 above; one — the credproxy sidecar race — root-caused
  precisely but deliberately NOT self-fixed, being shared/security-sensitive infrastructure
  outside this plan's scope).
- **SC1/SC2: PROVEN**, unchanged from the original write-up.
- **SC4 / D-15 assertions 4–5: STILL NOT independently observed**, now for a precisely
  root-caused STRUCTURAL reason (not "just" environmental) — a genuine startup race in the
  shared credproxy sidecar wiring that makes real candidate/panel dispatch fail before any
  API call, at a rate high enough that no round reached the merge stage across 8 total live
  lap attempts this session (both before and after host contention eased).
- **Recommended next step:** route a gap-closure plan to fix the credproxy sidecar's
  readiness/startup wiring (see the debug note's two candidate fix shapes), then re-lap this
  plan's Task 1. This is a genuine product defect, not a "ship with known issue" — per D-05
  doctrine it should be root-fixed before this plan's own assertions 4–5 can be completed.
- The operator may: (a) approve the CURRENT evidence as sufficient given the two fixed
  defects + SC1/SC2 proof + the precisely root-caused (if unfixed) third defect, routing the
  credproxy fix to its own follow-up plan; or (b) direct that fix be attempted now, in a
  fresh session with appropriate scope/review for a shared-infrastructure change; or (c) name
  any other failing criterion.
