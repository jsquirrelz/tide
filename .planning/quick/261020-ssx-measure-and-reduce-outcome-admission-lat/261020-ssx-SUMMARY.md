---
phase: quick-261020-ssx
plan: "01"
subsystem: performance
tags: [stage, native-observation, admission, race, qualification]
requires:
  - phase: quick-261020-m9s
    provides: Original Linux admission-headroom failure and protected-state witnesses
provides:
  - Bounded immutable Task proof reuse inside one native observation
  - Original-request-relative before/after measurements and mutation regressions
  - Honest final-source normal and complete race gate outcomes
affects: [outcome-admission, native-acceptance, stage-qualification]
tech-stack:
  added: []
  patterns: [Canonical receipt keys, observation-owned inventory, independently owned returned inputs]
key-files:
  created:
    - internal/controller/stage_outcome_admission_profile_test.go
  modified:
    - internal/stage/native_observation.go
    - internal/stage/task_acceptance.go
    - internal/stage/native_observation_test.go
key-decisions:
  - Preserve independent current API and uncached Git object/reference fences
  - Keep the original 120-second loop, 30-second worker and 60-second Job grace
  - Retain incomplete race gates without advancing acceptance requirements
patterns-established:
  - Share canonical immutable proofs only inside their synchronous observation
requirements-completed: []
duration: measured commands retained individually
completed: 2026-10-20
qualification: incomplete
---

# Quick 261020-ssx: measured outcome admission optimization

The measured native admission decreases from 26.818 to 18.237 seconds (32.0%) in one comparable race-enabled before/after pair. The fourteen independent input verifications remain; their inclusive cost decreases from 19.016 to 10.931 seconds. These nested durations are not additive or a repeated-trial performance guarantee. The warm baseline already passed; historical failing runs remain retained.

## Implementation and boundaries

The production change in `internal/stage/native_observation.go` and `internal/stage/task_acceptance.go` avoids repeating fully validated immutable Task input, settlement, output, integration and verification proofs inside one synchronous native read. The key covers the full canonical receipt plus inventory and recursive validation path. A canonical round-trip guard prevents lossy timestamp encoding from hiding receipt mutations. Memo hits replay inventory obligations and return fresh owned TaskInput values. Object/reference/byte limits, cancellation and uncached final Git object/catalog checks remain. Buffers clear on success, error and panic. Fresh API membership/resourceVersion, approval, branch/policy, Lease, writer-callback and financial checks still execute at their original independent boundaries.

The default acceptance inventory belongs to one observation; explicit contexts keep their inventory and path. Independent public and wrapped observations do not inherit proof buffers. Tests cover returned-input mutation, full receipt and subsecond timestamp mutation, fresh API mutation, conflicting inventories, cancellation, scope boundaries, forwarding wrappers, buffer lifetime and existing limits/fallback behavior.

## Measurement

The original RequestedAt capture position is unchanged, immediately before intent persistence. Stored timestamps have second precision; the immediately following timing boundary bounds that rounding uncertainty. Baseline activation finishes 26.858 seconds after stored RequestedAt; after activation finishes at18.311 seconds. Fixture restoration is separately measured at0.758/0.763 seconds. Intent persistence4.851→4.561 seconds, loop append1.540→1.461, reservation2.431→1.518, claim1.211→0.758, binding14.789→8.469 and activation1.397→0.938. Labels are bounded and opt-in; observer overhead is included. Whole-test duration and overlapping CPU samples are not post-request wall savings.

The first memo implementation did not improve end-to-end latency because independently derived contexts fragmented the inventory. The retained background-inventory RED test exposed this; observation-owned sharing produced the measured result. A direct object-traversal regression observes30 initial reads and zero duplicate reads. The unsafe lossy-timestamp key fails its mutation regression. All earlier red attempts remain in the packet.

## Task commits

1. `8efeb56f` — faithful opt-in phase diagnostic and bounded timing labels.
2. `22c48b3a` — RED regression for repeated immutable Task proof traversal.
3. `bb745a43` — bounded canonical proof and observation inventory reuse, adversarial tests.
4. `be544f8e` — normal lint correction to the timestamp mutation test; post-lint regression passes.

## Qualification

Installed Go1.26.3 Darwin/amd64, GOMAXPROCS2, GOFLAGS-p=1, offline module resolution and owned UID501/GID20 GOTMPDIR/TMPDIR remain unchanged. Tool bytes, symlinks and mtimes authenticate. Required installed-tool `make lint-fix` passes with0 issues; required `make test` exits0 in728.776 seconds with47 package passes, zero cached successes and both original test recipes plus coverage merge. Its existing heavy exclusions remain; it is not the full race gate. Initial lint failure on missing generated embedded fixtures remains recorded, followed by the established fixture preparation and successful required target. No tool install or recipe replacement occurs.

Focused native/timing/intent adversarial checks and four controller boundary regressions pass. Final production inputs match those runs; the only subsequent source difference is the committed promoted timestamp method in the mutation test, which passes a separate post-lint regression and the full Stage run. Original acceptance-test bytes are unchanged. The unchanged acceptance regression also passes during the complete controller attempt.

The exact final-source complete commands execute serially, once each, with-count=1, race enabled, no-short or narrowed substitute and the original20m watchdog/1500s outer bound:

    go test -race -count=1 -v -json -timeout=20m ./internal/stage/...
    go test -race -count=1 -v -json -timeout=20m ./internal/controller/... -run '^Test(Stage|Native)'

Stage exits1 on its package watchdog after1207.083 guarded seconds:292 top-level and1,341 subtest passes, one existing optional Python-worker skip, one unfinished top-level test and21 unstarted tests from315 inventoried. No assertion or DATA RACE report occurs. The unfinished cohort test has four unterminated subtests. All18 TestNative inventory names complete. This is INCOMPLETE, not a passing race gate.

Controller exits1 after1222.427 guarded seconds: top-level{'pass': 47, 'fail': 0, 'skip': 0}, subtests{'pass': 154, 'fail': 0, 'skip': 0}; 140 unstarted top-level tests from188 inventoried; 7 missing test terminal events. Watchdog=True; detector warnings=0; detector failures=0; completePass=False. Exact failed/unfinished/unstarted names and skip reasons are retained in durable evidence. Broader source qualification remains incomplete because Stage did not complete.

## Resumption, evidence and closure

The prior executor turn was interrupted while its guarded Stage process continued. The continuing root recovered its original manifest and worktree, preserved that exact active run, then completed serial qualification without spawning another agent or replacing its immutable base. Source and all final test inputs are authenticated; no uncommitted source remains.

Durable evidence is `docs/design/tide-reimagined/evidence/outcome-admission-optimization-20261020.json`, with compressed complete raw logs and original-request-relative measurements. Private packet:/tmp/tide-outcome-admission-20261020-ssx. final-gates.json and closure-verification.json retain full process/capacity evidence; handoff.json authenticates the private packet and exact SUMMARY. Both owned test groups are closed, and protected hashes/modes/tool identities plus three unrelated heads match. No runtime image or Docker/Kind change was made during this delivery/resumption; current cluster internals were not independently reaudited. Existing caches, evidence and unrelated work remain.

Parent rescues this exact uncommitted SUMMARY before the original-manifest scoped SDK merge/removal. Parent owns the SUMMARY commit, current qualification/adoption notes and STATE reconciliation. No A01–A19 requirement, different-depth concurrency, accepted browser/session/growing-stream/accessibility or representative coding criterion is completed by this focused source improvement. Next work must qualify the remaining tests and runtime/UI requirements without extending original windows or weakening fresh authority.

## Self-Check

PASS: source commits, unchanged original regression bytes, exact measurements, raw gate receipts, file integrity and safe process closure are verified. This check covers delivery integrity only.
