---
quick: 260910-jvl
title: Harden cross-object usage settlement and rolling-budget recovery
status: in-progress
mode: quick-validate-inline
production_gate: BLOCKED
---

<objective>
Prevent duplicate or lost usage across stale completion snapshots, uncertain
API writes, controller restart and rolling-window reset. Keep accounting state
bounded. This is a prerequisite to the remaining combined recovery matrix in
260910-hvk; neither task closes M0–M3 or authorizes production.
</objective>

<context>
Read AGENTS.md, CLAUDE.md, STATE.md, docs/development-findings.md, the current
combined qualification artifacts, internal/budget/tally.go and every production
RollUpUsage caller. F-61 fixes only the root planner's single-object transaction.
Do not assume a status marker on another object supplies atomic settlement.
</context>

<tasks>
<task type="auto">
  <name>1. Reproduce accounting recovery failures and repair window reset</name>
  <files>internal/budget/tally.go; internal/budget/tally_test.go; internal/controller/child_rollup_idempotency_test.go; docs/development-findings.md</files>
  <action>
    Add deterministic stale-window, interleaved reset/charge and uncertain-write
    regressions before changing the reset. Re-read current persisted state and
    use optimistic concurrency; preserve new-window usage and completion
    markers, fence object replacement, and do not mutate the caller on a failed
    write. Audit unknown-cost counter semantics explicitly. Reproduce stale
    child-planner completions and interrupted charge/marker writes. Extend the
    inventory to executor, verifier and reduce paths; distinguish observed
    failures from source-level risks. Commit verified fixes atomically.
  </action>
  <verify>Focused regressions fail before and pass after the relevant fix; make lint-fix and make test pass before committing Go changes.</verify>
</task>

<task type="auto">
  <name>2. Introduce bounded recoverable cross-object settlement</name>
  <files>api/v1alpha3/*_types.go; internal/budget/; internal/controller/; internal/dispatch/podjob/; cmd/manager/main.go; cmd/tide/budget.go; cmd/tide/describe_budget_run.go; generated CRDs/deepcopies through make only</files>
  <action>
    Specify the transaction and fault boundaries before implementation. Carry
    source UID, dispatch identity and an authoritative completion fence. Prefer
    a bounded pending transaction on the Project plus durable source markers
    over an unbounded Project dispatch history or another mandatory database.
    Qualify stale cache, concurrent requests, failed/uncertain writes at each
    boundary, source deletion/recreation and delayed older attempts. Do not
    release reservations or advance terminal state while usage can be lost.
    Migrate all production RollUpUsage sites and preserve known/unknown cost,
    loop iteration semantics and existing execution/evidence boundaries. If a
    proposed mechanism cannot prove these properties, revise it before rollout.
    Include F-67/F-68: gate all production reconcilers and shared Job admission until an uncached
    reconstruction succeeds; publish the recovered map atomically and prove
    ReserveGroup snapshots cannot be partially observed. Recover outstanding
    reservations before dispatch starts,
    and derive missing-receipt unknown usage from the original Job's scoped
    identity, estimate and pinned endpoint rather than current configuration.
    Keep transient API/transport failures retryable. Qualify absent Pods,
    malformed receipts, verifier panels and interrupted fallback settlement.
    Bind Task panel evidence to the current completed Job UIDs; preserve each
    readable seat usage and estimate only missing receipts. Reject ambiguous
    duplicate Pods, old-attempt evidence and transport failures. Quorum may
    reduce valid dissent but must not approve unavailable outcome receipts.
    Resolve the observed F-71 runtime prerequisite before filter/tournament
    receipt qualification: planner-rung Task Jobs use executor lifecycle labels,
    while MCP admission requires equal runtime roles. Reproduce locally, bind
    authorization to validated runtime/source identity, preserve accounting and
    forbid executor-only grants to planners. Run required Go checks and a fresh
    owned round baseline before injecting receipt faults.
    Resolve the observed F-72 schema prerequisite through the existing model
    generator: preserve authored round requests in SDK validation, reproduce
    all three child kinds and both request types, verify generation and the
    runtime Python suite, then rebuild the runtime image for the next baseline.
    Resolve observed F-73 evaluator transport wiring as a runtime prerequisite:
    reproduce missing proxy settings at filter/tournament Job construction,
    forward the configured endpoint without changing egress policy, verify
    configured/disabled cases and required Go checks, then rebuild the manager.
    Track F-70 separately: reproduce interrupted rung-filter regeneration
    after parent iteration changes and before next-round creation/old-round
    parking. Persist a bounded source/target decision before progressing the
    iteration and qualify retries without extra rounds or silent holds.
  </action>
  <verify>Fault-injection tests cover tally/marker/ack boundaries and every migrated family; API generation, lint and full Go tests pass.</verify>
</task>

<task type="auto">
  <name>3. Verify integration and update the open qualification gates</name>
  <files>hack/probe-mcp-combined/; docs/development-findings.md; docs/inference-endpoints.md; docs/mcp-qualification.md; docs/mcp-memory-design.md; .planning/STATE.md; this task's artifacts</files>
  <action>
    Rebuild the manager and run the affected combined accounting/restart path
    in an owned isolated Kind/Cilium cluster. Record exact observed usage and
    dispatch identities. Remove only owned test resources. Keep production
    blocked and accurately identify remaining combined, third-party, memory
    and live-inference gates. Record any partial verification without claiming
    the full task complete. Record the user's requested turbovec assessment as
    an optional future memory-index experiment, with adoption evidence required;
    do not install it or make it another deployment prerequisite.
  </action>
  <verify>Shipped-path evidence agrees with durable usage; offline and required checks pass; tracked work is committed and user-owned files untouched.</verify>
</task>
</tasks>

<plan_validation>
Inline review: PASS for execution. The plan explicitly distinguishes the root
atomic fix from cross-object settlement, requires RED evidence and bounded
state, and treats terminal transitions/reservation release as transaction
participants. Task 2's mechanism remains provisional until fault-boundary tests
are specified. No cloud resources, account access or paid calls are authorized.
</plan_validation>
