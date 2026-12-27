# Stage API and admission contract

Version: stage-contract/1, 2026-09-14. Concrete policy/status/action members:
[Stage schema detail](stage-schema.md). Implementation design under the
[adoption specification](stage-adoption-spec.md); not a claim that these API
fields are served. This record fixes the schema and semantics to review before
Kubebuilder scaffolding. The [adoption record](adoption-record.md) owns results.
Amended 2026-12-22: the legacy hierarchy is removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). Stage mode is the
only mode; the rows and paragraphs below that name legacy behaviour describe
how stored objects of the removed hierarchy are classified and refused.

## API and identity

Use namespaced `tideproject.k8s/v1alpha3`, kind `Stage`, plural `stages`.
The repository serves this version for Project, Stage and Task. Milestone,
Phase, Plan and Wave are no longer served.
Scaffold Stage and its webhook with Kubebuilder; never hand-write generated
CRDs, DeepCopy code or PROJECT entries. Stage has the status subresource.

A `ScopeRef` is `{kind: Project|Stage|Task, name: DNS-subdomain, uid: string}`.
UID is required and nonempty; namespace is the referring object's namespace.
References are checked against actual objects, not labels. An object with the
same name and a different UID is a different scope. UI keys additionally carry
namespace and Project UID. Metadata UID is assigned by Kubernetes, never
copied from an import. Titles are mutable display fields, not identity.

| Field | Schema and meaning |
| --- | --- |
| `Project.spec.topologyMode` | Must be `stages` on create; immutable. `legacy`, or absence, only classifies a stored Project of the removed hierarchy, which is refused with `LegacyTopologyUnsupported` |
| `Project.spec.stageDefaults` | Optional `StagePolicy`; used only in Stage mode |
| `Project.spec.stageLimits` | Optional tighter bounds from the limits table below |
| `Project.spec.stageRootManifest` | Optional ArtifactRef declaring initial root proposals; absent produces one root from outcomePrompt without a Project planner Job |
| `Stage.spec.projectRef` | Required immutable ScopeRef of kind Project |
| `Stage.spec.parentRef` | Required immutable ScopeRef of kind Project or Stage; root parent must equal projectRef |
| `Stage.spec.parentAdmission` | Required immutable `{revision, planDigest, childKey}` of the parent's admitted manifest, including Project root admission |
| `Stage.spec.title` | Required UTF-8 string, 1–160 characters; display-only rename does not invalidate approval |
| `Stage.spec.goal` | Required string, 1–16384 characters; material planning input |
| `Stage.spec.contextRefs` | At most 32 immutable artifact references for current planning input |
| `Stage.spec.policy` | Optional StagePolicy, resolved as below |
| `Stage.spec.planningPrerequisites` | At most 32 typed prerequisite records |
| `Stage.spec.executionDependencies` | At most 32 typed prerequisite records, separate from planning |
| `Stage.spec.plan` | Optional current PlanBinding; absence means no accepted plan proposal |
| `Stage.spec.budget` | Existing BudgetEnvelope shape and executor-only metering semantics |
| `Stage.spec.concurrency` | Optional integer executor/planner/verifier ceilings, each 1–32; ancestor limits all bind |
| `Stage.spec.cull`, `Stage.spec.rescope` | Revision-targeted cull/rescope records in stage-schema.md |
| `Task.spec.stageRef` | Immutable `{name, uid, revision, planDigest, childKey}`; required on create |
| `Task.spec.projectRef` | Required immutable ScopeRef whenever `stageRef` is present; absent only on stored legacy Tasks |
| `Task.spec.planRef` | Retained only so stored legacy Tasks still describe their former parent; admission rejects a new Task that carries it |

Task schema admits exactly one of `planRef` or `stageRef`; admission rejects
a new Task without `stageRef`, and a stored Task without it is refused with
`LegacyTopologyUnsupported`.
Task retains existing prompts, file declarations, verifier contracts, repair,
tidepool and durable execution identities. A Stage-mode Task's material
proposal fields cannot be edited after admission; repair changes execution
attempts, rescope replaces work.
Controllers must test topology mode before claiming work, and admission must
fail closed if the owning Project or referenced parent cannot be resolved.

An artifact reference is `{path, commit, sha256, sourceUID, executionID?}`:
workspace-relative path without traversal, full Git object ID when committed,
SHA-256 content digest and producer UID. Uncommitted materializing artifacts
are represented in reads as materializing, not as a committed reference.
Context may refer to retained source-project artifacts through explicit import
provenance; ownership and dependency refs cannot cross Projects.

## Plan identity, batches and approval

`PlanBinding` contains `revision` (positive int64), `digest` (64 lowercase hex),
`artifact`, `childrenManifest` (artifact ref), `childMode` (`stages` or `tasks`),
`acceptance` (1–32 criterion records), and optional `noWork`.
A criterion is `{id, description, checkRefs[]}` with a stable 1–64 character ID,
a 1–4096 character description and at most 16 immutable check references.
Required check results must bind the same Project UID, Stage UID and revision.
`noWork` is `{reason, evidenceRefs[]}` with a nonempty reason and at least one
verifiable evidence reference; it still requires acceptance verification.

The digest is SHA-256 of canonical JSON: object keys sorted, UTF-8, no
insignificant whitespace, array order preserved except set-valued dependencies
and child keys sorted before encoding. Hash the goal/context bindings, child
mode, complete declared child manifest, both dependency sets, acceptance and
resolved behavioral policy. Exclude display title, runtime counters, timestamps
and computed waves. Artifacts retain their content hashes separately.

A new material proposal increments revision and changes the digest. A reused
revision with different content is rejected. Once admitted, its binding is
immutable. Rescope publishes a new revision after draining or culling the
superseded branch according to the explicit rescope action. Old artifacts and
native objects remain available with supersession provenance.

Approval binds `(Project UID, Stage UID, revision, planDigest,
effectivePolicyDigest)` and the exact reviewed artifact hash. The CLI fetches
current state and fences what was reviewed (identities, generation, pending
revision), never the resourceVersion that controller status writes move.
Ambiguous commands list candidates and fail; they never approve the first match. Proposed command:
`tide approve stage/NAME --namespace NS --revision N --digest SHA256`.
The CLI now implements this explicit Stage target with additional required
`--expected-uid`, `--project-uid`, `--generation` and `--actor` flags.
A plan that is not approved can go back to its planner with
`tide request-changes stage/NAME` and the same flags plus the feedback; the
answer is a new revision with its own approval. `tide approve`
records review only; Stage dispatch qualification remains pending. See
[CLI guidance](../../cli.md#36-approve--signal-approval-of-a-human-gated-checkpoint).
Policy changes affecting behavior invalidate future dispatch approval until the
new material proposal is reviewed. Ancestor budget/hold changes bind immediately
without pretending to be a new accepted plan. Parent approval grants no implicit
approval of separately gated children. Browser copy only copies a command.

The Stage controller reads and validates the entire bounded manifest before
creating children. Validate all declared references, modes, expanded dependencies and
limits using authoritative reads under Project admission serialization.
Persist a pending revision binding before writes. Child names are deterministic
hashes of `(Project UID, parent Stage UID, revision, childKey)`; already existing
children must match exact parent UID/revision and canonical proposal content.
A mismatch fails the batch instead of adopting unrelated work.

Every child dispatch checks the parent's admitted revision and materialization
seal. Pending batches can create objects but cannot dispatch them. After every
intended child exists and matches the validated immutable manifest, atomically
publish the admitted revision and seal in one status patch. On restart, recover
from the same manifest and pending binding; never derive intent from whichever
children happened to survive. No persisted schedule or duplicate child inventory
is needed: the manifest is the artifact of record, child counts are read views.
A response lost after sealing must be idempotent. Later child edits cannot
mutate sealed proposal content; an admission bypass is detected again before
Job creation. Project serialization and resource-version fencing must cover
concurrent batches and whole-project limits, not just each batch separately.

## Limits and dependency semantics

Initial product ceilings and defaults are identical; Project configuration may
lower them. Raising these ceilings is a separately qualified product change.
These are workload bounds, not depth-specific behavior switches.

| Limit | Default/ceiling | Counting and rejection |
| --- | --- | --- |
| Stage depth | 4 | Root Stage has depth 1; reject proposed depth 5 |
| Direct children | 16 | Includes Project's root Stages; rejects 17 before dispatch |
| Active Stages per Project | 64 | Counts admitted and pending current work, including all concurrent batches |
| Active Tasks per Project | 256 | Includes pending children and reducer/sibling Tasks; superseded retained work does not acquire new slots |
| Dependency declarations per object per graph | 32 | Reject excess or duplicates; never truncate |
| Expanded edges per graph | 4096 | Unique dependency edges after scope-to-leaf expansion; structural containment/plan-ready edges are excluded from this count but included in cycle detection |
| Manifest payload | 256 KiB | Exact UTF-8 bytes before parse; reject oversized input |

Historical native records are not deleted to meet active bounds. Retained work
cannot dispatch or be reactivated to bypass the active inventory check. Read
services paginate/bound historical results independently.

The fixture inventory has tiny (1 Stage/2 Tasks), depth-4, parallel, gated,
failed and rescoped shapes, plus a historical legacy shape. Boundary fixtures explicitly exercise 16
children and 256 Tasks and reject the first excess. They justify a finite,
inspectable initial contract, not a claim of production throughput. Kind must
qualify representative bounded parallel execution before enabling Stage mode.

A prerequisite is `{target: ScopeRef, revision: int64, evidence: plan|accepted}`.
Planning dependencies require a validated plan artifact (`plan`) or accepted
outcome (`accepted`) before authoring; execution dependencies require accepted
outcome and integration before dependent execution. They remain separate DAGs.
Within an unmaterialized manifest, symbolic `childKey` references resolve to
actual UIDs before the seal; unresolved symbolic refs never reach dispatch.
A newly created, unplanned Stage targets its first proposal revision, 1. A Stage
with a supplied plan targets that plan's own revision; neither uses the containing
parent's revision. A Task targets its owning Stage plan revision.

References to an existing scope pin its revision. A pin is set before the target
has a plan, so it means that Stage's work from the named revision on. Who replaces
the plan decides what happens to the pin:

- **The Stage's own planner**, because an operator sent the plan back unapproved or
  because the independent check refused its result. The pin follows to the new
  revision. Neither plan was accepted, and the goal the dependent relies on is the
  same. The dependent's declaration stays as it was reviewed.
- **A rescope.** It brings new work, so it invalidates the edge until the dependent
  is revised. The same holds for every earlier revision. An admitted dependent needs
  a rescope of its own. One that was never admitted moves its pin to the new revision
  when it is about to plan: at once if it has no plan, or after an operator sent back
  the plan that was written from the old work. No other write changes a pin.

A supplied plan answers for its own revision only. A pin to a revision that the
target has not reached is an error.

The containing manifest keeps the pin as it was reviewed. Its owner accepts a child
whose pin moved forward to a revision that replaced the named one.

Rejected: rewriting the pin of a dependent whose plan is approved or waits for a
decision, because a person reviewed that plan against the old work; and a pin that
names no revision, because a rescope could then
change what an approved plan depends on without anybody seeing it.

For each graph, expand Stage references over the required descendant work and
include completion barriers. Reject self edges, cycles after expansion,
ancestor/descendant completion dependencies (which deadlock a parent's required
completion), UID mismatch and cross-Project/namespace references. A planning
edge to an ancestor's already validated plan may be allowed: it does not await
that ancestor's completion. Derive Kahn waves from accepted execution edges;
never persist an authored wave list. Independent branches continue when only a
dependent branch is blocked, unless an explicit broader hold applies.

## Policies and completion

`StagePolicy` has optional `planning`, `approval`, `verification` and
`integration` objects. Planning uses `enabled` (bool) and `strategy`
(`single|generateAndFilter|tournament` with existing bounded strategy settings).
Approval uses `mode: automatic|required`. Verification uses `enabled` plus the
existing command/artifact checks and LoopPolicy concepts, with bounded attempts;
concrete Stage fields and revision immutability are defined in stage-schema.md.
Integration uses `enabled` and existing integration gate/strategy settings.
A failure holds only the work that depends on it; no policy widens it.
Concrete reused Go members keep their current validated schemas; adapters may
not infer defaults from a Stage's depth or origin kind.

Resolve each authored leaf from Project defaults, outer-to-inner ancestor
Stage policies, then local policy. Missing means inherit; explicit false means
disabled and is never overwritten by a default. An explicitly disabled
planning policy requires a supplied validated plan; it does not imply no-work
or success. Disabled verification/integration does not waive acceptance:
required checks must still have valid evidence. A plan requiring a disabled
capability without a supported evidence path is rejected before dispatch.
Default Stage planning is single, approval automatic, verification enabled
and integration enabled. Absence of a usable verification
contract blocks admission; it never turns into an implicit pass.

Holds are additive; concurrency and executor budgets are independent ceilings
across the complete ancestor chain. A local override cannot disable these
constraints or installation/Project total-spend limits. Preserve executor-only
envelopes, all-role Project accounting, unknown settlement reservations,
authoritative admission, durable dispatch identities and atomic settlement.
A Stage outcome held on an absent acceptance receipt of one of its own checked
child Tasks reports that hold, not the verifier limit, and never takes the
Project Lease to measure verifier capacity first.

Example: Project verification enabled; outer Stage sets false; inner omits it
=> disabled, source outer Stage. Inner sets true with a contract => enabled,
source inner Stage. Project executor concurrency 8; outer 4; inner 12 => 4.
Project total limit 10000 cents; outer executor envelope 3000; inner 5000 =>
both envelope constraints apply, so inner cannot consume more than the outer's
available executor headroom. Parent settlement rollups are views, not charges.

Status uses `metav1.Condition` with observedGeneration. Required condition
families: PlanReady, TopologyValid, ChildrenMaterialized, Approved, Progressing,
IntegrationReady, AcceptanceReady, Ready, Held, Superseded. A False condition
carries an exact reason and blocker ref; Unknown is not False or success.
`Ready=True` requires the current admitted revision, sealed materialization,
all required child dispositions, integration evidence and satisfied acceptance.
Empty children, planner exit, artifact presence or approval alone cannot set it.
A no-work revision follows the same acceptance rule without child execution.

Bounded status records hold pending/admitted revision bindings, current planner
or verifier execution identity, current LoopStatus and current blockers/evidence
refs. Retain history in artifacts/native records, not growing status arrays.
Use existing condition vocabulary for billing/verification/budget/rescope holds
and surface exact reasons. Provider credit or quota exhaustion in any Stage
dispatch role sets the Project's `BillingHalt`; only the operator's
`tide resume <project> --namespace <namespace> --billing --project-uid <uid>` clears it (stage-schema.md,
"Provider billing halt"). Failed children remain visible. Culling a required
child blocks the current acceptance until rescope explicitly changes the
contract; it does not silently waive that child. Infrastructure retry, quality
repair, integration retry and operator acceptance are distinct bounded actions.

Delivery follows Project acceptance and never feeds back into it. Once
`StageReady` reports `StageProjectAccepted`, one in-namespace tide-push Job per
accepted commit pushes the integration commit the root outcomes checked to the
Project remote's run branch, leased on `status.delivery.commit`. The Project's
`Delivered` condition and `status.delivery` report the push; a failed or
unverifiable delivery is a parked hold the operator clears by deleting the kept
Job (stage-schema.md, "Accepted result delivery").

## Legacy read mapping (removed)

This section specified a one-to-one read adapter from Milestone, Phase, Plan
and Wave to Stage views. The hierarchy and its adapter are removed
([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)): the dashboard answers a legacy-topology Project with 422 and the
workbench picker disables it. Stored legacy objects keep their native records
and recorded spend; nothing reinterprets them as Stages.

Agent rows deduplicate durable dispatch identities across
planner/executor/verifier/reducer; ancestor membership never adds
agents. Read policy sources name the native source and capability, rather than
applying defaults retroactively.

## Review and qualification

No departure from the accepted optional-nesting outcome is intended. The
matrix in `acceptance-verification.md` maps A01–A19 to intended procedures;
results belong only in the adoption record. Design fixtures are not CRDs and
cannot be applied with kubectl. Scaffolding is gated on completing that review,
not on repeatedly asking permission for these routine schema decisions.
