---
quick: 260912-jgn
title: Nil/deleted completion Job wedges level ascent after receipt binding
status: in-progress
mode: quick-validate-inline
production_gate: BLOCKED
---

<objective>
Root-fix the ascent wedge the first post-settlement kind lap exposed
(/tmp/tide-testint-2.log, MAKE_EXIT=2): three full-drain specs timed out
with the hierarchy stuck Running above a Succeeded Plan. The 260910-jvl
receipt binding (bf1c0431) classifies "original completion Job absent" as
retryable-forever, so every nil-Job completion path — the DESIGNED
fall-through for TTL-GC'd planner Jobs, stub hierarchies, and imported
(salvage/adopted) levels — errors on every reconcile and succession never
fires. In production, any manager outage longer than a Job TTL would wedge
every in-flight completion permanently.
</objective>

<evidence>
- integ-miss single-wave: Tasks/Wave/Plan Succeeded, Phase/Milestone/Project
  Running for 600s; no boundary push Job ever created; no Succeeded stamp.
- import-resume Tier a (milestone) and Tier c (project): same class, one and
  two levels up.
- Chain: reconcilePlannerDispatch Running branch → Get(planner Job) NotFound
  → handleJobCompletion(level, nil) → readBoundReceipt job==nil →
  ErrEnvelopeReadUnavailable("missing dispatch identity") →
  retryableReceiptRead=true → return err → exponential backoff forever.
- make test stayed green because envtest fixtures' readers don't implement
  CompletedEnvelopeReader; only the kind layer runs the production bound
  reader (PodStatusEnvelopeReader + mgr.GetAPIReader()).
</evidence>

<tasks>
<task type="auto">
  <name>1. RED-first regression + classification fix</name>
  <files>internal/dispatch/podjob/completed_single.go; internal/controller/completed_receipt.go; internal/controller/task_missing_usage.go; internal/controller/completed_receipt_test.go</files>
  <action>
    New sentinel podjob.ErrCompletionJobGone for AUTHORITATIVE absence:
    caller-side nil Job (TTL'd/never dispatched) and uncached-reader
    NotFound. retryableReceiptRead returns false for it (checked first — a
    wrapped NotFound would otherwise trip the apierrors reason arm). API
    failures, config gaps, and identity MISMATCHES (something exists that
    isn't ours) stay retryable/fail-closed exactly as jvl pinned. Callers
    already carry the correct non-retryable fallbacks: children-based
    succession at planner levels, synthesized missing-usage settlement at
    task/verifier — no caller changes. RED first: extend the
    completed_receipt_test.go table (missing_job → gone+non-retryable, new
    nil_job scenario) and add a reconciler-level regression driving
    handleJobCompletion(level, nil) with a bound reader to Succeeded.
  </action>
  <verify>New tests RED on HEAD, green after; fast tier + lint clean.</verify>
</task>

<task type="auto">
  <name>2. Full make test-int rerun</name>
  <files>—</files>
  <action>Fresh kind lap; read MAKE_EXIT AND FAIL grep per protocol.</action>
  <verify>MAKE_EXIT=0, zero FAIL lines, all three wedged specs green.</verify>
</task>
</tasks>

<plan_validation>
Inline review: PASS. Single-seam classification fix at the root; preserves
the settlement arc's fail-closed billing invariants (no unverified receipt
is ever charged; obligations retained where the Job still exists); restores
the pre-arc liveness contract for authoritative absence.
</plan_validation>
