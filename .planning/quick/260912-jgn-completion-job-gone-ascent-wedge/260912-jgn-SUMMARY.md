---
quick: 260912-jgn
title: Nil/deleted completion Job wedges level ascent after receipt binding
status: in-progress
---

# What happened

The first post-settlement kind lap (`make test-int`, /tmp/tide-testint-2.log)
failed 3 of 37 specs — integ-miss single-wave, import-resume Tier a, Tier c —
all one class: the hierarchy stuck Running above a Succeeded Plan for the
full 480–600s timeout, no boundary push ever dispatched, no Succeeded stamp.

Root cause: 260910-jvl's receipt binding (bf1c0431) classifies "original
completion Job absent" as retryable-forever. The nil-Job completion path is
DESIGNED behavior (planner Job TTL-GC'd → "fall through to completion so
succession fires instead of parking"; stub hierarchies; imported/adopted
levels), but `readBoundReceipt` returned ErrEnvelopeReadUnavailable("missing
dispatch identity") for it and `retryableReceiptRead` said retry — so every
reconcile errored, exponential backoff spaced them out to minutes, and
succession never fired. Production exposure: a manager outage longer than a
Job TTL wedges every in-flight completion permanently. The fast tier never
saw it because envtest fixtures' readers don't implement
CompletedEnvelopeReader — only the kind layer runs the production bound
reader.

# The fix (RED-first, all seams of the class)

New sentinel `podjob.ErrCompletionJobGone` = AUTHORITATIVE absence: caller
passed no Job, or the uncached completion reader answered NotFound.
`retryableReceiptRead` returns false for it (checked first — the wrapped
NotFound would otherwise re-classify via the apierrors arm).

Three seams carried the class; each degrades to its designed no-receipt
fallback, which all existed already:

1. `readBoundReceipt` (planner/executor/single-verifier receipts):
   nil Job and uncached NotFound → gone. Callers fall through to
   children-based succession (milestone/phase/plan/project) or synthesized
   missing-usage settlement (task). API failures, config gaps, and identity
   MISMATCHES stay retryable/fail-closed exactly as jvl pinned them.
2. `readTaskVerifierPanel`: nil original panel Job → gone (was
   ErrPanelSeatsUnreadable=retryable); handleMissingVerifierReceipt
   synthesizes the unknown debit and halts fail-closed.
3. `readHigherVerifierCompletion` bound arm: non-retryable receipt →
   degrade like the unbound arm (synthesized envelope, UnknownCompletionUsage,
   job-less so the stale cached Job can never supply the debit) → caller
   settles + exhausts fail-closed instead of erroring forever.

Billing invariants preserved: no unverified receipt is ever charged; where
the Job still exists its estimated-cost label still supplies the retained
obligation; where it is gone the debit is recorded unknown — never zero,
never from stale cache.

# Tests

- completed_receipt_test.go: `missing_job` flipped to gone+non-retryable,
  new `nil_job` scenario (both × 5 kinds × single/verifier), new
  TestNilJobCompletionStillAscends reproducing the incident at the
  reconciler level (handleJobCompletion(level, nil) with a bound reader must
  reach Succeeded, not error).
- higher_verifier_settlement_test.go: TestHigherVerifierBoundReceiptGone
  (nil_job/deleted_job → degrade, stale-label debit fence).
- task_missing_usage_test.go: TestPanelCompletionRequiresOriginalJob updated
  to the new classification, fence meaning intact.

All RED on HEAD before the fix, green after. Lint clean.
