---
status: resolved
trigger: "Plan 57-22 Task 2's kind full-path test (shadow_winner_carry_test.go),
  run AFTER both DEFECT 1 (floor-evidence) and DEFECT 2 (reporter Job-name
  collision) were fixed and independently verified GREEN: the quorum reduce
  converged Succeeded via a DISTINCT, correctly-named winner-carry reporter
  Job (tide-reporter-winner-<winnerSiblingUID>, proving DEFECT 2's fix is
  real and the collision no longer fires) — yet the winner's decomposed
  child ('stub-task-1') never materialized under the Plan. A THIRD,
  previously-masked defect."
created: 2026-07-29
updated: 2026-07-29
---

## Current Focus

hypothesis: CONFIRMED. `cmd/tide-reporter/main.go`'s materialization path
(step 7, main.go:389-397) calls
`reporter.ChildrenAlreadyMaterialized(ctx, c, parent)`
(`internal/reporter/materialize.go:163`) BEFORE ever calling
`MaterializeChildCRDs`. For a `*Plan` parent, that function lists EVERY
Task in the namespace and returns `true` the moment it finds even ONE
whose `Spec.PlanRef` equals the parent Plan's name
(`materialize.go:198-206`) — with no further discrimination. For a
Rung="plan" tidepool group, `winnerSibling.Spec.PlanRef` (the winner-carry
target, `tidepool.go`'s `ensureRungWinnerCarried`, `parentName =
winnerSibling.Spec.PlanRef`) is, BY CONSTRUCTION, the SAME Plan that
already contains the tidepool's own reduce CR + N sibling Tasks — every
one of which ALSO carries `Spec.PlanRef` == that same Plan name (they are
ordinary wave-0 Tasks of that Plan; this is not a fixture artifact, it is
how `expandConfigDeclaredTidepool`/`ExpandTidepool` construct EVERY
tidepool group). So `ChildrenAlreadyMaterialized` returns `true` for
EVERY winner-carry dispatch against a "plan" rung, unconditionally,
regardless of whether the winner's own decomposition has ever actually
been materialized. The reporter logs `"children already materialized for
Plan/<name> — idempotent skip"` and exits 0 without calling
`MaterializeChildCRDs` at all. The K8s Job reports Complete;
`ensureRungWinnerCarried`'s next reconcile sees `isJobSucceeded == true`
and returns `carryDone` — the reduce converges Succeeded
("TidepoolQuorumApproved") having carried forward ZERO of the winner's
real children. This is the SAME OBSERVABLE SHAPE as DEFECT 2 (a false
`carryDone` with zero materialized children) but reached through a
COMPLETELY DIFFERENT mechanism (the reporter's own idempotency guard,
not a Job-name collision) — DEFECT 2 masked this defect completely: with
DEFECT 2 unfixed, the winner-carry reporter Job never ran AT ALL (the
stale colliding Job pre-empted it), so this idempotency false-positive
never had a chance to fire until now.

test: DONE — live kind cluster evidence. The pre-seeded colliding Job
(`tide-reporter-<planUID>`) and the REAL winner-carry Job
(`tide-reporter-winner-<winnerSiblingUID>`) both exist as DISTINCT Jobs
(proving DEFECT 2's fix), both Complete. The winner-carry Job's pod log
reads verbatim: `"tide-reporter: children already materialized for
Plan/wc-plan — idempotent skip"`. `kubectl get task stub-task-1` returns
NotFound. The Plan's owned Tasks after convergence are exactly the
pre-existing `wc-group`/`wc-group-s0`/`wc-group-s1` — no new child.
expecting: n/a (diagnosis complete; fix NOT applied — Rule 4,
architectural: `ChildrenAlreadyMaterialized` is a widely-shared Phase 09
idempotency primitive used by ALL FOUR parent kinds' ordinary hierarchy
materialization, not something specific to winner-carry; safely
distinguishing "this Plan's pre-existing ordinary Tasks" from "this
winner's already-materialized decomposition" requires a real design
decision — see Resolution).
next_action: a dedicated gap-closure plan for THIS defect (candidate
number in the phase's running defect count — the "sixth" cascade item
across Plan 57-15's laps + this plan's own two). Until fixed, NO
Rung="plan" tidepool winner has ever successfully carried its
decomposition forward in this codebase — the winner-carrier guardrail
Plan 57-19 built to close the 57-18 false-green has itself never
succeeded end-to-end against a real (non-faked) reporter Job.

## Symptoms

expected: once DEFECT 1 and DEFECT 2 are both fixed, a Rung="plan"
quorum winner's real decomposition (`stub-task-1` in the stub-subagent
fixture; real planner-authored children in production) materializes as a
Task CRD owned by the target Plan, and the quorum reduce converges
Succeeded only once that materialization is real.
actual: the reduce converges Succeeded on schedule (both siblings
Succeeded, quorum met, winner-carry Job created under its OWN
collision-free name and reaches Complete) — but ZERO children
materialize. The false-green is now caused by the reporter's OWN
idempotency pre-check silently treating the tidepool's own scaffolding
Tasks as prior evidence of materialization.
errors: none surfaced to the reduce or the controller — the reporter
process exits 0 (a deliberate, "idempotent skip" exit path), so nothing
in the K8s object graph signals failure. Silent exactly like DEFECT 2's
silent false-carryDone.
reproduction: `test/integration/kind/shadow_winner_carry_test.go`, kind
`tide-test`, 2026-07-29, namespace `shadow-winner-carry-test`. 100%
reproducible on this exact spec, with BOTH DEFECT 1 and DEFECT 2 fixes
applied (commits present in working tree at diagnosis time). Reproducible
on ANY Rung="plan" tidepool group with a real (non-faked) tide-reporter
image — i.e. would ALSO have fired on Plan 57-15's live billable lap 3 had
DEFECT 2 not masked it first.
started: first observable now — this is the first time in the codebase's
history that a REAL tide-reporter binary has run against a real
Rung="plan" winner-carry dispatch on a Plan that already has sibling
Tasks (every prior test either faked the Job terminal directly
(`makeFakeJobTerminal`, the 57-19 unit tests) or never reached a
completed winner-carry Job at all (DEFECT 2, lap 3)).

## Eliminated

- NOT a recurrence of DEFECT 2: the winner-carry Job's NAME is correct
  and distinct (`tide-reporter-winner-<winnerSiblingUID>`, verified via
  `kubectl get jobs` — two separate Job objects, the stale colliding one
  and the real winner-carry one, both present). DEFECT 2's fix is proven
  live and correct.
- NOT a `--require-children` / zero-ChildCRDs guardrail failure: the
  reporter's stderr shows no `"refusing a silent zero-carry"` message —
  it never reached that branch's alternative; it exited via the
  idempotency skip specifically, BEFORE the require-children check would
  even matter (idempotency is checked at main.go step 7, AFTER the
  require-children check at step 5b — so require-children's own guardrail
  is fine, this is a step further down the same function).
- NOT an RBAC/permission failure: the reporter pod logs show no
  Forbidden/Unauthorized errors; `resolveParent` succeeded (no exit code
  from that step); the idempotency List call itself succeeded (returned a
  clean `true`, not an error) — RBAC was sufficient to even perform the
  (mis-)diagnosis.
- NOT specific to the stub-subagent fixture: `ChildrenAlreadyMaterialized`
  is oblivious to WHICH runtime authored the envelope — its List/match
  logic operates purely on `Spec.PlanRef` string equality and
  `IsControlledBy`, neither of which differs between the stub and a real
  CLI/LangGraph planner.

## Evidence

- timestamp: 2026-07-29T13:58:48Z (kind pod log,
  `tide-reporter-winner-634b2cad-...-zwpms`, container `reporter`)
  checked: the real winner-carry reporter's own stderr
  found: `"tide-reporter: children already materialized for Plan/wc-plan
  — idempotent skip"`
  implication: `ChildrenAlreadyMaterialized` returned true; the
  materialize call was never attempted.
- timestamp: 2026-07-29 (live cluster read, `kubectl get jobs -o wide`)
  checked: the full Job list in the test namespace
  found: THREE distinct reporter-role Jobs —
  `tide-reporter-08749aea-...` (the pre-seeded stale collision, Complete),
  `tide-reporter-f9da1740-...` (an ordinary trace-only reporter from the
  Plan's own dispatch, Complete), `tide-reporter-winner-634b2cad-...`
  (the REAL winner-carry Job, Complete) — all three coexist with distinct
  names, proving DEFECT 2's naming fix works exactly as designed.
  implication: the false-green is now isolated entirely to the winner-carry
  Job's OWN internal logic (the idempotency pre-check), not a naming
  collision.
- timestamp: 2026-07-29 (code read, `internal/reporter/materialize.go:198-215`)
  checked: `ChildrenAlreadyMaterialized`'s exact `*Plan` case
  found: lists ALL Tasks in the namespace, returns true on the FIRST Task
  whose `Spec.PlanRef == parent.GetName()` OR `IsControlledBy(parent)` —
  no filter distinguishing "a Task materialized by THIS reporter dispatch"
  from "any ordinary Task that happens to belong to this Plan".
  implication: for a Rung="plan" winner-carry target (always a Plan that
  already owns the tidepool's own reduce+sibling Tasks), this predicate is
  vacuously true before any winner-carry materialization has ever run.
- timestamp: 2026-07-29 (code read, `internal/controller/tidepool.go`'s
  `ensureRungWinnerCarried`, "plan" case)
  checked: what Plan the winner-carry path actually targets
  found: `parentName = winnerSibling.Spec.PlanRef` — the SAME Plan the
  tidepool group's own reduce/siblings were created under
  (`expandConfigDeclaredTidepool`/`ExpandTidepool` always set the
  siblings' `PlanRef` to the group's own owning Plan).
  implication: this is not a fixture-specific coincidence — it is the
  ONLY shape a "plan"-rung tidepool group takes anywhere in this
  codebase, so the false idempotent-skip is structurally universal to
  this rung, not a corner case.
- timestamp: 2026-07-29 (code read,
  `internal/reporter/materialize.go:137-159`, the function's own doc
  comment)
  checked: the documented invariant `ChildrenAlreadyMaterialized` relies on
  found: `"bare-Project / genuine self-bootstrap is unaffected: at the
  first materialize the parent has 0 existing children of the expected
  kind"` — an invariant TRUE for ordinary hierarchy planner dispatches (a
  freshly-authored Plan has zero Tasks before its own planner's first
  materialization) but FALSE for winner-carry (the target Plan already
  has the tidepool's own Tasks before the winner-carry reporter ever
  runs).
  implication: Phase 09's idempotency design (cascade-11) was never
  updated when Phase 57-19 repurposed the SAME machinery for a target
  that can legitimately already have unrelated children — the two
  features' invariants silently conflict.

## Resolution

root_cause: |
  `ChildrenAlreadyMaterialized` (Phase 09 cascade-11) idempotency-guards
  MaterializeChildCRDs by checking "does the parent already have ANY
  child of the expected kind" — a correct proxy ONLY when the parent's
  materialization is its very first Task/Phase/Plan/Milestone ever (true
  for every ordinary hierarchy planner dispatch). Plan 57-19 reused the
  SAME MaterializeChildCRDs/ChildrenAlreadyMaterialized machinery for the
  winner-carry path, whose target Plan is, by construction, the SAME
  Plan that already hosts the tidepool group's own reduce+sibling Tasks
  — so the "any existing child" proxy is vacuously true before the
  winner's decomposition has ever been materialized. The reporter exits 0
  via its idempotent-skip branch, the Job reports Complete, and
  ensureRungWinnerCarried's isJobSucceeded check reads that as carryDone
  — a false green identical in shape to (but structurally distinct from)
  DEFECT 2.
fix: NOT APPLIED (diagnose-only, discovered live during Plan 57-22's own
  GREEN verification of DEFECT 1/DEFECT 2; Rule 4 — architectural,
  `ChildrenAlreadyMaterialized` is a shared idempotency primitive used by
  ALL FOUR parent kinds' ordinary hierarchy materialization, not
  winner-carry-specific code — any fix must not regress cascade-11's
  original ordinary-hierarchy guarantee). Candidate fix directions:
    (a) Give the winner-carry reporter dispatch a DIFFERENT idempotency
        signal than "any existing child of this parent" — e.g. a
        dedicated label stamped on materialized children
        (`tideproject.k8s/materialized-from=<winnerSiblingUID>`) that
        `ChildrenAlreadyMaterialized` (or a winner-carry-specific sibling
        function) checks for INSTEAD of the generic PlanRef/IsControlledBy
        match, when called from the winner-carry path specifically.
    (b) Compare the SET of expected child names (from `envOut.ChildCRDs`)
        against the SET of already-existing children rather than a bare
        existence check — idempotent-skip only when EVERY expected child
        by name already exists, not merely "at least one child of any
        kind exists". Requires threading `envOut.ChildCRDs` into the
        idempotency check (a signature change touching all 4 parent-kind
        cases, though only the Plan/winner-carry case would ever actually
        differ in practice today).
    (c) Skip the pre-flight `ChildrenAlreadyMaterialized` check entirely
        for the winner-carry path (opts.WinnerCarrySiblingUID != "" — a
        seam BuildReporterJob already threads through as an Arg the
        reporter binary could consume) and rely purely on
        MaterializeChildCRDs's own per-child Create + AlreadyExists
        idempotency, which is genuinely retry-safe without needing the
        higher-level pre-check at all.
  Any fix needs its own regression test reproducing this EXACT false-
  positive shape: a Plan with pre-existing ordinary Tasks (mirroring a
  tidepool group's own reduce+siblings) whose winner-carry reporter must
  NOT treat those pre-existing Tasks as evidence its own materialization
  already ran — ideally exercised against the REAL tide-reporter binary
  (a fake-terminal-Job unit test, like Plan 57-19's own (a)/(b)/(d)
  specs, CANNOT catch this class at all, since it never invokes the real
  binary).
verification: |
  Root-caused by (1) live kind-cluster pod log evidence (verbatim
  "idempotent skip" message), (2) live Job-list evidence proving DEFECT
  2's fix holds (three distinct, non-colliding reporter Jobs), (3) exact
  code read of `ChildrenAlreadyMaterialized`'s Plan case and its own
  documented invariant, (4) exact code read of `ensureRungWinnerCarried`
  confirming the winner-carry target Plan is structurally always the
  SAME Plan hosting the tidepool's own Tasks. Fix itself is unverified —
  belongs to a future gap-closure plan; this plan's kind spec
  (shadow_winner_carry_test.go) is left authored and RED, its failure
  now attributable entirely to this defect (not DEFECT 1 or DEFECT 2,
  both independently confirmed fixed).
files_changed: []

## Closure (2026-08-13, v1.0.10 milestone-close triage)

Fix verified landed at HEAD: internal/controller/winner_carry_collision_test.go — Plan 57-22 DEFECT 2 controller unit; require-children materialization path fixed in Phase 57-22.
