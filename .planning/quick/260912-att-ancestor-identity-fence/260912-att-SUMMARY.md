---
quick: 260912-att
title: Fence historical Project attribution against mutable ancestor identity
status: complete
---

# What happened

The 260910-jvl arc left one open finding: every level resolver walked NAME
references (spec refs, the project label, ownerRef names) with no identity
validation. An ancestor deleted-and-recreated under the same name — orphan
cascade, import, operator action — or a re-pointed mutable spec ref resolved
to an imposter, handing it gate policy, budget caps, memory scope and git
push targets. Receipt settlement was already UID-fenced at the Job layer;
the CRD layer never got the same anchor.

# The fix (RED-first, commit 6738e57b)

Two halves of one identity contract:

1. **WHO the ancestor was — the project-uid anchor.**
   `owner.LabelProjectUID` (same key dispatch Jobs carry) +
   `StampProjectUIDLabel` (no-op on empty, overwrites LLM-authored values per
   T-15-01). Stamped ONLY where the code authoritatively holds the Project:
   reporter materialization (children inherit the parent's anchor;
   parent-is-Project uses its live UID), the Project controller's global
   task-label back-fill, hosting chains, tidepool expansion. Name walks never
   stamp — that would launder the imposter's identity into an anchor.
   Shared fence `projectIdentityMismatch` (internal/controller/ancestry.go):
   a resolved Project whose UID contradicts the child's anchor is refused —
   nil result, existing unresolved handling, fail closed. All five
   decision-feeding resolvers fenced: task (label fast path AND owner-chain
   walk), phase, plan, milestone (resolver newly extracted, fenced from
   birth), oversight-span budget. `walkOwnerChainToProject` additionally
   validates `fetched.UID == ref.UID` per hop. Anchorless legacy objects keep
   name behavior and anchor progressively via the back-fill.

2. **WHERE the child points — CEL immutability.**
   `self == oldSelf` on Milestone.ProjectRef, Phase.MilestoneRef,
   Plan.PhaseRef, Task.PlanRef, Wave.ProjectRef; CRDs and chart regenerated
   via `make manifests generate helm`. Production only sets these at
   creation; rescope/import create fresh subtrees. Wave's rule sits as
   defense-in-depth behind the D-B1 reject-all-client-Waves webhook.

# Tests

- `ancestry_test.go` (new): recreated-ancestor walk refusal (direct Project
  hop + recreated intermediate Plan hop), task label-fast-path imposter
  refusal, phase/plan/milestone resolver refusal, matching-anchor acceptance
  (the fence must never refuse the true parent), stamp helper semantics.
- `test/integration/envtest/ref_immutability_test.go` (new): CEL rejection
  of post-create ref mutation for milestone/phase/plan/task, with
  conflict-retry around live reconcilers.
- `materialize_test.go`: anchor-inheritance cases; `plan_webhook_test.go`
  no-op vehicle moved off the now-immutable PhaseRef onto an annotation.

All RED on HEAD before the fix, green after. Fast tier MAKE_EXIT=0
(45 packages), lint clean, `make test-int` lap 5 fully green (62/62 heavy,
37/37 kind, MAKE_EXIT=0). F-74 recorded in docs/development-findings.md.
