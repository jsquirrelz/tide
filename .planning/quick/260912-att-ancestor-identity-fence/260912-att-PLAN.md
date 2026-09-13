---
quick: 260912-att
title: Fence historical Project attribution against mutable ancestor identity
status: in-progress
mode: quick-validate-inline
production_gate: BLOCKED
---

<objective>
Close the open 260910-jvl finding "historical Project attribution under
mutable ancestor references": every level resolver walks NAME references
(spec refs, the project label, ownerRef names) without validating identity,
so an ancestor deleted-and-recreated under the same name (orphan cascade,
import, operator action) — or a re-pointed mutable spec ref — resolves to an
imposter. Receipt settlement is already UID-fenced at the Job layer
(tideproject.k8s/project-uid labels); the CRD layer never got the same
anchor, leaving gate policy, budget caps, memory scope and git push targets
(artifact/boundary pushes toward the WRONG repo) exposed.
</objective>

<tasks>
<task type="auto">
  <name>1. project-uid anchor on child CRDs + fenced resolvers (RED-first)</name>
  <files>internal/owner/label.go; internal/reporter/materialize.go; internal/controller/{task_controller,phase_controller,plan_controller,milestone_controller,budget_envelope,tidepool,hosting_chain,tournament_merge}.go; new internal/controller/ancestry.go; tests</files>
  <action>
    New owner.LabelProjectUID ("tideproject.k8s/project-uid" — same key the
    dispatch Jobs already carry) + StampProjectUIDLabel, stamped alongside
    every StampProjectLabel site that holds the Project (reporter children
    inherit the parent's value, same propagation as the name label).
    Shared fence: a resolver that resolved a Project must refuse it when the
    child carries LabelProjectUID and it mismatches (fail closed to the
    existing unresolved handling — park/requeue, never imposter decisions).
    walkOwnerChainToProject additionally validates fetched.UID == ref.UID at
    every hop — the ownerRef carries the anchor today and never checked it.
    Absent labels/refs keep legacy behavior (benign creation windows,
    pre-fence objects).
  </action>
  <verify>Imposter-resolution regressions RED on HEAD, green after.</verify>
</task>

<task type="auto">
  <name>2. CEL immutability on parent reference fields</name>
  <files>api/v1alpha3/{milestone,phase,plan,task,wave}_types.go; generated CRDs via repo targets</files>
  <action>
    XValidation self == oldSelf on Milestone.Spec.ProjectRef,
    Phase.Spec.MilestoneRef, Plan.Spec.PhaseRef, Task.Spec.PlanRef,
    Wave.Spec.ProjectRef (precedent: mcpgrant "registration is immutable").
    Production only sets these at creation (reporter materialization /
    wave controller); rescope/import create fresh subtrees. If any
    legitimate mutation surfaces in the tiers, drop the marker for that
    field and record the rejection.
  </action>
  <verify>envtest rejects post-create ref mutation; full tiers green.</verify>
</task>

<task type="auto">
  <name>3. Records</name>
  <files>docs/development-findings.md; .planning/</files>
  <action>New finding row (name-trusting resolvers) with fix evidence;
  close the "historical attribution" open item on F-63's tail; update
  handoff/STATE.</action>
  <verify>make test green, full make test-int green, artifacts committed.</verify>
</task>
</tasks>

<plan_validation>
Inline review: PASS. Uses the repo's own established anchor convention
(project-uid labels, ownerRef UIDs) — no schema additions beyond CEL
markers; fail-closed semantics route through existing unresolved handling;
backward compatible with unlabeled legacy objects.
</plan_validation>
