---
id: 260912-att
status: complete
gate_decision: APPROVED
production_gate: BLOCKED
---

# Ancestor identity fence verified — 2026-09-13

`make test-int` lap 5 (/tmp/tide-testint-5.log): MAKE_EXIT=0, zero
`^--- FAIL|^FAIL\s` lines, heavy envtest tier 62/62 (the four new parent-ref
CEL immutability specs included), kind tier 37/37. Fast tier MAKE_EXIT=0
(45 packages) and lint 0 issues were recorded before the commit landed.

Fix commit `6738e57b` (fence ancestor identity against name reuse and
re-pointing), RED-first at every level:

- `owner.LabelProjectUID` ("tideproject.k8s/project-uid" — the same key
  dispatch Jobs already carry) anchors WHO the ancestor was, stamped only
  from authoritative contexts (reporter materialization inheriting the
  parent's anchor, Project-side wave-label back-fill, hosting chains,
  tidepool expansion) — never from name walks, so an imposter can't launder
  an anchor onto itself.
- `projectIdentityMismatch` fences all five decision-feeding resolvers
  (task fast path + walk, phase, plan, milestone, oversight-span budget):
  an anchor-contradicting Project resolves to nil → existing unresolved
  handling (park/requeue), never imposter gates/budget/push targets.
- `walkOwnerChainToProject` validates `fetched.UID == ref.UID` at every hop
  — the ownerRef always carried the original identity and never checked it.
- CEL `self == oldSelf` on the five parent-ref fields pins WHERE the child
  points; CRDs/chart regenerated through repo targets only. Wave's rule is
  defense-in-depth behind the D-B1 webhook (which rejects all client Waves).
- Anchorless legacy objects keep name behavior and anchor progressively via
  the Project-controller back-fill.

Coverage: imposter regressions at every resolver (`ancestry_test.go` —
recreated-ancestor walk refusal direct + intermediate hop, label fast path,
phase/plan/milestone, accept-matching-anchor, stamp no-op-on-empty), envtest
CEL rejection specs (`ref_immutability_test.go`), reporter inheritance
asserts (`materialize_test.go`), F-74 row appended to
docs/development-findings.md closing F-63's open historical-attribution item.

gate_decision APPROVED refers to this task's own verification only;
production remains BLOCKED behind the live M3 lap (explicit paid-call
authorization) and the deployment-environment gates.
