# Stage schema detail, contract/1

Implementation schema record, not a served CRD. Read with
[Stage contract](stage-contract.md). This fills its policy, current-status and
revision-action schemas. Unknown fields are rejected. Strings below are UTF-8;
paths are workspace-relative with traversal forbidden. Durations use
`metav1.Duration`, timestamps use `metav1.Time`, conditions use
`metav1.Condition`. Use optional pointer scalars and pointer/specified arrays
where absent differs from explicit zero, false or empty. Do not default a leaf
in admission before inheritance resolution: that would erase its source.

Amended 2026-12-22: the legacy hierarchy is removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). Stage mode is the
only mode and no legacy adapter exists. The implementation record from
"Controller planning preparation" onward describes legacy behaviour as it stood
when each entry was written.

## StagePolicy

Every top-level object below is optional. Resolve leaves outer-to-inner;
arrays replace as a whole, never concatenate. The table states the compiled
fallback after inheritance. Mandatory ancestor constraints remain independent.

| Path under policy | Schema | Fallback |
| --- | --- | --- |
| `planning.enabled` | bool | true |
| `planning.strategy` | `single|generateAndFilter|tournament` | single |
| `planning.candidates` | int32, minimum 2; bounded by installation capability rails and active-work admission | absent for single; required after resolution for other strategies |
| `planning.prompt` | string, maximum 16384; optional replacement strategy prompt | Stage goal/context |
| `approval.mode` | `automatic|required` | automatic |
| `verification.enabled` | bool | true |
| `verification.gateCommand` | string, 1–4096 when present | no implicit command; plan must supply usable checks |
| `verification.commands` | at most 16 strings, each 1–4096 | [] |
| `verification.requiredArtifacts` | at most 32 paths, each 1–1024 | [] |
| `verification.maxRepairAttempts` | int32 0–5, additional quality attempts after the first evaluation | 0 |
| `verification.maxDuration` | duration, positive and at most 24h | 1h |
| `verification.budgetCents` | int64, minimum 0; zero permits no paid verification/repair-loop dispatch | Project/installation loop limit; if both absent, no extra loop-specific cap |
| `verification.onExhaustion` | `escalate|requireApproval` | escalate |
| `integration.enabled` | bool | true |
| `integration.gateCommand` | string, 1–4096 when present | Project integration gate, if configured |
| `integration.maxInfrastructureAttempts` | int32 1–3 | 3 |

These verification fields reuse the existing VerificationSpec command/artifact
and LoopPolicy semantics, **not** the legacy per-field Locked/Superseded CEL
lifecycle. Stage contract immutability is per PlanBinding revision/digest;
embedding the old locked struct and editing it in place would prevent rescope.
The initial evaluation is distinct from maxRepairAttempts. Stage LoopStatus
iteration counts evaluator attempts starting at 1; effectiveMaxIterations is
1 + resolved maxRepairAttempts. This explicit conversion must be covered by A07.
Task's current VerificationSpec and its locking semantics remain unchanged.

A Task repairs within its revision. A settled executor failure with a result
or a `REPAIRABLE` Task check normally requests another executor attempt.
`Project.spec.maxAttemptsPerTask` counts the first attempt and defaults to 3.
An `unstated-value` blocker stops further attempts even with a `REPAIRABLE`
verdict. The plan must supply the missing information.

The Task input binds the predecessor's archived receipts, the bounded findings
and the starting commit. A repair starts from the rejected commit, the failed
attempt's checkpoint or that attempt's starting point. The approved base commit,
prompt, paths and criteria stay fixed. A new independent check judges the whole
change. The repair gets the end of each failed command's output and the check's
blockers. Advisories stay out of the repair instructions.

A `BLOCKED` verdict, an Unknown receipt, a provider or billing failure and a hold
request no repair. A killed executor without a result needs a valid checkpoint
to request another attempt. Tasks planned by a Stage repair get one attempt
because the Stage loop records one executor for each.

The executor receives the rest of the plan's requirements so it can preserve
what other Tasks rely on. When it finishes with enough time left, its worker
runs the Task's declared commands on a copy of the work and reports the first
failure. This lets the executor fix a formatting error in the same attempt.
Only the independent check's own run counts as evidence. TIDE leaves formatting
to the repository's tools because even a whitespace change can break a fixture.

A reply can reach its output limit while the model is still thinking. If the
endpoint returns a substantial draft and no tool call, the worker gives the draft
back to the same model for its next reply. It keeps up to 80,000 characters
(the first 20,000 and last 60,000 for a longer draft). The draft authorizes no
action and supplies no evidence. An unreadable tool call has to be sent again.

### What a check records

Passing commands show what their assertions demand and nothing more, and a test can
expect the wrong result. A model that reads the work and judges it in one go notices
such a deviation and then excuses it: the request is still refused, so a wrong reason
becomes a remark. Both checks therefore keep observing apart from judging.

1. **Requirements.** Code splits a Stage's criteria into sentences. A Task answers for
   the sentences of its plan's criteria that its instructions repeat, and its checker
   lists the others word for word. Each sentence needs a record, or a reason why there
   is nothing to observe. The first such reason is answered with the request to look for
   it. The final call is refused before that.

   A Task can ask its executor to check a case with a temporary script. The
   checker still judges the behavior in that case. An absent script or log
   tells it nothing about whether the executor ran the check. The executor's
   command history is diagnostic only. Explicit requirements to deliver a
   test, provide a report or pass a declared check still apply.
2. **Records.** For each requirement the checker records a situation, the exact result,
   and the line that shows it: an assertion, a loose assertion that would accept other
   results too, a file's content, a command's output, or `untested` where it followed
   the code. The checker marks code or tests skipped by the recorded run as
   `not run` and names the condition that excluded them. It records the exact
   bytes, field names or units the work builds or reads for an outside party.
   Code checks quotes against the checked commit or the recorded command output.
3. **Comparison.** Each named difference, loose assertion, untested result or
   `not run` record gets a separate question. It shows the requirement, situation
   and result. It hides the code and the checker's opinion. Deviations dismissed
   as harmless by the checker or an accepted child's check get the same comparison.
4. **Confirmation.** Two further answers must confirm a conflict against the
   whole plan, including requirements assigned to other Tasks. They see the
   original sentence. Evidence from a test double cannot establish what the
   real implementation delivered. A missing test
   alone is a gap. A weak assertion or a missing observation needs confirmation
   too. A proposed correction that would break another requirement becomes an
   advisory when two answers name the same sentence it would break. This also
   applies to the checker's own blockers. Removing the last such blocker can
   lift `REPAIRABLE`, but never `BLOCKED`.

   When the first comparison finds a contradiction, disagreement alone leaves
   it disputed. Both follow-up answers can refute the claim by quoting the
   entire recorded result and explaining how it meets the requirement. For a
   path inferred from code alone they can instead cite the same condition in
   the recorded situation or result and explain why it excludes the path.
   A split decision about whether a proposed fix violates a plan sentence
   also blocks automation. A general rule still covers malformed members of a
   collection unless the plan makes an exception. A disputed result blocks
   the check even if a different finding would justify an automated repair.
5. **Outside values.** A Task check asks which forms an outside party decides
   and the Task itself must build or read. It checks the observed form against
   the instructions and the documents they name at the base commit. An example
   or a named standard can settle it. Listing the parts of a message can leave
   their order or separators open. A test added with the code can repeat the
   same guess. The second answer checks the first observation and its quoted
   evidence. Internal fields alone say nothing about the wire format.
   If both answers find the same form unstated, the record names the
   party in `outside` and what is missing in `guessed`. The Task waits for the
   plan to state it. Another executor attempt would have to guess again.
6. **Verdict.** The comparison can lower the remaining verdict. A passing
   command cannot override a blocker.

| Answer | Finding | Effect |
|---|---|---|
| An outside value left open | `unstated-value`, blocker | Refused. No further Task attempt starts |
| `not run`, even alongside a conflict | `not-run`, advisory | The summary names the platform and limits the claim to what ran |
| `disputed` | `disputed-requirement`, blocker | `BLOCKED` until the conflict is resolved. No repair is prescribed |
| `conflicts` | `requirement`, blocker | Refused. The work is wrong, or its test expects the wrong result |
| `open` for a test, or a demanded sentence without a record | `insufficient-verification`, blocker | Refused. Nothing shows which result it is |
| `agrees`, but only read in the code or shown by a test that accepts more, or `open` and only read | `insufficient-verification`, advisory | Accepted, with the gap on record |
| `untested` | `insufficient-verification`, advisory | Accepted, with the gap on record |
| `unconfirmed` | `requirement`, or `insufficient-verification` for a test, advisory | A refuted conflict or an unconfirmed verification gap stays visible. Historical checks keep their recorded verdict |
| `agrees` or `silent` | none | |

A comparison gets up to three attempts to produce a usable answer. An unanswered
comparison or a checker that exhausts its model rounds yields no verdict. With an intact
Task checkpoint the worker records `checker_stopped`. After settlement the
controller may repeat the check once, within the original time, cost and
infrastructure attempt limits. It keeps the same executor result and quality
iteration. A transport failure has its own receipt and uses the original
infrastructure limit. The controller refuses an approval that contradicts
the evidence retained under `requirements`.

Rejected: a stricter prompt alone, because the model saw the deviation and excused it
under every wording that asked for a verdict. Several records in one question, because
the model then missed conflicts or never finished. Refusing every result that is only
read in the code, because most of those are about structure and need no test. A model
that writes and runs tests of its own, because the same model would misread the same
sentence; a Project can bring held-out commands instead.

Limits: the checker has to notice a situation before anything can be compared, and one
model does both steps. The records show what it looked at.

A repairable independent Stage verdict can request the next revision
of a planner-authored plan. The planner input binds the original loop ID,
the exact retained verdict artifact and bounded findings. The proposal
must preserve the original goal, policy and acceptance criteria. Work
that it plans starts from the integrated commit the verdict judged, not
from the Project base, because it edits that work. A
parent-supplied plan requires parent rescope. The old seal remains in
the retained evaluator input and a stale approval cannot authorize the
new revision. At exhaustion, `requireApproval` and `escalate` produce
distinct holds. Neither launches another attempt.

An operator can send a planner's first plan back while required approval holds
it. `Stage.spec.planChanges` is `{target: RevisionKey, feedback:
string[1..16384], actor: string[1..253], requestedAt: Time}`. The request names
the exact pending revision and voids any approval of it: `ApprovalMatches` is
false while the target is the current plan. The next planner attempt targets the
next revision. Its input binds the request and the refused proposal, read from the
settlement of the planner that wrote it. No work of the refused plan started, so
the planner reads the same [planning base](#planning-base) as a first plan does. The new revision needs its own approval. The
webhook admits a request that changes nothing else, refuses one after approval or
admission, and refuses to withdraw or rewrite one while its planner works. A
planner that ends without a revision permits another request for the same target.
The planner inputs are the history; no list is kept on the Stage.

A nested Stage can be sent back too. Its sealed membership does not change: the
parent's check ignores the child's own plan and the request to revise it, records
the revision that was accepted, and resolves sibling pins against the revision in
its manifest. Dependents [follow to the new revision](stage-contract.md). The same
applies when a Stage repair replaces a nested plan.

Limits: a plan under automatic approval, a supplied plan and a plan that repairs
judged work are refused. The last one shares a verification window and a sealed
membership chain with the failed evaluation, which a planner outside that chain
would break. There is no separate bound on requests: each is a human decision
that costs one planner run within the Project budget.

Alternatives considered and rejected:

- **Extend `rescope` to pending revisions.** It needs the operator to author the
  complete replacement. The planner already holds the plan, and a correction is
  often one sentence.
- **Replan the same revision.** A revision with two contents breaks the rule that
  a revision names one plan, on which approvals and retained artifacts rely.
- **Reuse `tide reject`.** Its Project form halts nothing in Stage mode, and a
  rejection does not say what should happen next.

The original evaluation starts `loopStartedAt`. The retained membership
chain connects its paid replacement planner, direct repair Task executors
and checks, and subsequent independent evaluation. The chain supplies the
original deadline and budget. `loopStatus` projects the current iteration,
limit, most recent evaluation and settled cost. Financial and admission
checks authenticate the original records independently of this display.

Native Task integration-head rechecks and verifier inference transport
retries count as infrastructure attempts. Quality repairs use a separate
counter. The shared infrastructure window begins at the first independent
check for the same settled executor. Its retained resolved
`verification.maxDuration`, optional `verification.budgetCents` and
`integration.maxInfrastructureAttempts` bind the entire sequence,
including the first check. Paid predecessors remain immutable. Missing,
conflicting or noncontiguous history holds new work. A new check retains
the executor candidate and checks the same or a descendant integration
base. Its worker cap may shrink to fit the remaining original window,
with Job grace and bounded activation headroom. Project headroom, original
ancestry, current gates and stopped predecessor work remain independent
requirements. All-role Stage budgets and the Stage outcome loop also apply.

A verifier can report `stageTaskCheck.infrastructureFailure` with value
`inference_transport` after a typed network error or timeout during
inference. The credential relay aborts its worker connection when its
upstream round trip fails with a network error or truncated exchange, so the
interruption stays typed; a deterministic refusal such as denied egress
remains an HTTP error that never earns a retry. It first revalidates the clean
Git checkpoint. The result binds
the original check and Job UID and carries no verdict, commands, artifacts,
integration result or Git promotion. The controller authenticates the
failure and checkpoint under the Project Lease before replacing the intent.
A generic tool failure, unknown execution or missing receipt cannot authorize
a retry. When the cost of a confirmed failure is unknown, settlement charges
at least the reservation and preserves the unknown-cost count. The entire
debit counts against the original window. Only the ordinary dispatch path
can reserve and start a replacement Job.

Models, images and provider reference names continue to resolve from Project's
existing SubagentConfig and operator configuration. StagePolicy introduces no
new credential/model override map. The read model must show those actual
Project/config sources. Generate/filter and tournament use the existing bounded
strategies; an explicit Stage capability/config entry replaces the legacy level
selector. `Project.spec.subagent.levels.stage` is the explicit Stage dispatch
slot for model, vendor, image, endpoint reference and provider parameters, at
all nesting depths. It uses the existing LevelConfig schema and the same
Project-wide/operator fallback rules. The removed `milestone`/`phase`/`plan`
level slots no longer exist. No fallback to "phase"/"plan" based on depth is permitted. Tournament
panel seat count is operator configuration, never planner-authored. An
unconfigured/disabled requested capability rejects the proposal with
CapabilityUnavailable; it must not silently fall back to single planning.

Planning may create an unadmitted proposal before a verification contract
exists. Child admission and dispatch require a complete validated acceptance
contract. A supplied plan is required when planning is explicitly disabled.
An enabled integration policy uses the existing deterministic merge/completeness
checks even without an additional custom gate. Disabled integration is valid
only if the proposal declares no outputs needing integration, or carries a
supported independently verified integration-evidence path. It never turns
unmerged Task outputs into accepted deliverables.

Changes to goal, context, behavioral policy, dependency declarations, child
mode or acceptance after a revision is admitted require the rescope operation
below. A title-only rename does not. Parent policy changes hold affected
unadmitted future dispatch until its binding is refreshed; already admitted
Jobs drain, except an explicit cull. Dynamic holds/budget ceilings always bind.

### Planning base

A planner reads, and its input records as `baseCommit`, the newest accepted commit
that its Stage builds on: the work of each planning prerequisite with evidence
`accepted`, and the commit that the plan of each containing Stage was written from.
Without either it is the Project base. A prerequisite that is not accepted holds the
planner; it never plans from less. Evidence of the Project may name any commit from
the Project base to the tip of the run branch, because a planner cites files at the
commit it read. A plan stays publishable when the current planning base contains the
commit it was written from.

The Tasks of a plan start from the same commit. Those of a repair start from the
commit that was judged. Those of a rescoped Stage start from the newest accepted
commit of the replaced revisions: the last one an independent check evaluated, or a
Task accepted after it.

Rejected: the tip of the run branch as the planning base. It moves with unrelated
work, so the same Stage would get another plan from one minute to the next and its
retained input could not be checked again.

## Common records

- `RevisionKey`: `{revision: int64>=1, planDigest: SHA256}`.
- `ExecutionRef`: `{id: string[1..253], role: planner|executor|verifier|reducer|integration,
  ownerUID: string[1..128], revision: RevisionKey, attempt: int32>=1,
  jobRef?: {name,uid}, startedAt?: Time}`. Job absence/TTL does not erase id.
  Read services can derive a current Pod ref; do not freeze it into identity.
- `PlannerExecution`: `{id: string[1..253], ownerUID: string[1..128],
  targetRevision: int64>=1, input: ArtifactRef, attempt: int32[1..2147483647],
  jobName: DNS-label[1..63], jobUID?: string[1..128],
  state: Requested|Running|Completed|Failed|Unknown, requestedAt: Time,
  finishedAt?: Time, output?: ArtifactRef, settled?: bool}`. Planner role is
  implicit. The input artifact binds the exact credential-free authoring snapshot; the final
  material plan digest is an output and cannot identify the initial request.
  The snapshot excludes runtime attempt IDs and credentials: the dispatched
  envelope is derived from it plus the durable attempt identity and ephemeral
  authentication. In particular, EnvelopeIn.signedToken must never enter Git;
  deriving an attempt ID from an input containing that ID would also be circular.
  Requested has no Job UID; Running requires its observed UID. Terminal states
  require finishedAt; Completed additionally requires an output envelope artifact
  bound to this owner/execution. Authoring completion is not plan admission or
  acceptance. API timestamps use second precision. Input identity, the first
  observed Job UID and terminal receipts cannot be rewritten. Unknown preserves
  missing terminal evidence and does not authorize a replacement Job. The current
  record cannot be erased; replacement requires a settled terminal predecessor,
  a new ID, the next attempt counter and a nondecreasing target revision. Settled
  is a monotonic acknowledgement of durable Project accounting, not an inferred
  property of Job completion. Authoritative provenance, accounting and dispatch
  permission are controller checks beyond structural schema validation.
- `ArtifactRef`: `{path: string[1..1024], commit: full Git object ID,
  sha256: SHA256, sourceUID: string[1..128], executionID?: string[1..253]}`.
  A SHA256 is exactly 64 lowercase hexadecimal characters. Validate commit
  against the repository's object format; never assume every repository uses
  SHA-1. Reads distinguish missing/materializing artifacts from valid refs.
- `Prerequisite`: `{target: ScopeRef, revision: int64>=1,
  evidence: plan|accepted}`. A plan prerequisite targets a Stage plan artifact;
  accepted may target Stage or Task. Project completion is not a dependency
  target. For a Task, revision means its owning Stage plan revision.
- `Blocker`: `{scope: ScopeRef, revision?: RevisionKey, reason: string[1..128],
  message: string[1..4096], action: inspect|approve|resume|retry|rescope|configure}`.
  Action is a capability hint; the read service resolves exact supported CLI
  targets. No embedded command with credentials or executable browser action.

Stage-mode Task adds `spec.executionDependencies: []Prerequisite` (maximum 32),
with evidence `accepted` only. Stage Tasks reject populated `spec.dependsOn`
strings rather than guessing ambiguous names; the field survives only on stored
legacy Tasks, which are refused. Symbolic child-key dependencies in a planner
manifest are resolved to actual names/UIDs before the admission seal.

## StageStatus

Status is controller-owned except the RBAC-authorized CLI approval record below.
No schedule, waves array, child inventory, running
sum of ancestor spend or unbounded attempt history is persisted here.

| Field | Schema and ownership |
| --- | --- |
| `observedGeneration` | int64 >=0 |
| `conditions` | map-list keyed by type, maximum 32 metav1.Conditions; raw reasons retained |
| `pendingRevision` | optional AdmissionRecord; at most one unfinished materialization |
| `admittedRevision` | optional AdmissionRecord; the current sealed revision |
| `approval` | optional current ApprovalRecord |
| `plannerExecution` | optional PlannerExecution for current authoring attempt; input binding exists before a material plan digest |
| `planningRound` | optional `{id: string[1..128], strategy: generateAndFilter|tournament, revision: RevisionKey, state: Requested|Generating|Evaluating|Selected|Failed, winnerExecutionID?: string[1..253], evidence?: ArtifactRef}` |
| `verificationExecution` | optional ExecutionRef for current verifier attempt |
| `loopStatus` | existing bounded LoopStatus; no depth/legacy-level switch |
| `loopStartedAt` | optional Time, fixed at the first evaluation attempt of this revision; bounds the full verification/repair duration |
| `integration` | optional `{revision: RevisionKey, attempts: int32[0..3], execution?: ExecutionRef, lastAttemptTime?: Time, lastError?: string[0..4096], evidence?: ArtifactRef}` |
| `blockers` | at most 32 current Blockers; complete descendant blockers are paginated read views, not a status history |
| `rescope` | optional `{requestID, from: RevisionKey, toRevision: int64, state: Holding|Draining|Superseding|Planning|Complete, completedAt?: Time}` |
| `supersededBy` | optional `{scope: ScopeRef, revision: RevisionKey, artifact: ArtifactRef}` |
| `acceptedEvidence` | at most 32 ArtifactRefs bound to admittedRevision; checks are independently inspectable |
| `completedAt` | optional Time for current accepted/terminal disposition; never proof of acceptance alone |

`AdmissionRecord` is `{key: RevisionKey, artifact: ArtifactRef,
manifest: ArtifactRef, manifestDigest: SHA256, effectivePolicyDigest: SHA256,
childMode: stages|tasks, seal?: SHA256, admittedAt?: Time}`.
The version-1 seal hashes canonical JSON containing Project/parent scope identity,
revision key, the complete canonical manifest and child-key/name/UID bindings,
sorted by child key. ResourceVersions remain transient read fences. A nested
Stage's own current plan revision is excluded from its containing UID mapping;
authored initial plan bindings and pinned dependencies remain in the manifest.
Computing an empty-manifest fingerprint does not establish no-work acceptance.
Only the final atomic admission patch publishes seal/admittedAt. Pending work
is recoverable from its pinned manifest, not a count of observed children.

`ApprovalRecord` is `{projectUID, stageUID, key: RevisionKey,
artifactHash: SHA256, effectivePolicyDigest: SHA256, approvedAt: Time,
actor: string[1..253]}`. The authorized CLI's actor is recorded provenance,
not itself an authorization credential. RBAC authorizes the write. The CLI
patches only its approval record; controller owns other status and verifies
all bindings before interpreting approval as current. The approval fences what
the operator reviewed: Stage UID, Project UID, generation and the pending
revision key bound to the plan artifact, never the whole resourceVersion,
which controller status writes move every few seconds. The status patch carries
an optimistic lock on a fresh read; a racing status write rereads and retries,
bounded, while the fence holds. A revision no longer pending, a changed digest,
artifact or generation, or a policy digest changing mid-command refuses.
Fencing the whole resourceVersion was rejected: status churn the operator never
reviewed refused a running Stage indefinitely, and every reviewed fact it caught
is already carried by the generation, pending revision or pinned policy digest.
A stale record remains inspectable as stale, not silently cleared or effective.

The verification budget covers all executions in its verification/repair loop,
including the first evaluation. Zero never skips a required check: absent
supported non-billable evidence, admission/acceptance remains held. LoopStatus
costCents is an observed projection of settled receipts; admission also includes
reservations and does not use that projection as an independent money ledger.

Accounting reuses the existing Project settlement transaction/pending-usage
protocol and durable execution records. Stage ledger endpoints derive current
attribution from those records. Stage introduces no competing cost tally.
A reservation/charge is keyed by execution identity, never by title or
read-model membership. Any concrete additional recovery marker must be tied to
that existing transaction before implementation; no independent status counter
can stand in for durable acknowledgement.

## Rescope, cull, resume and import

`Stage.spec.rescope` is an optional immutable current request:
`{requestID: string[1..128], from: RevisionKey, toRevision: int64>from.revision,
mode: drain|cull, reason: string[1..4096], requestedAt: Time,
replacement: ArtifactRef}`. A new request replaces a completed one with a new
requestID and increasing toRevision; it cannot overwrite an unfinished request.
Reject stale from/digest before changing the branch. A replay of the same
request is idempotent. Operator rescope and cull writes fence the inspected
Stage UID, Project UID, generation and admitted revision key, never the
whole resourceVersion: controller status writes move it every few seconds,
so a resourceVersion fence could refuse a running Stage indefinitely. A spec
patch that races a status write rereads and retries, bounded; the Stage
webhook answers a refusal reached against a replaced old object with a
conflict, which storage would raise anyway, so the writer rereads instead. Replacement contains the complete proposed goal,
policy, dependencies and acceptance. Validation precedes new admission.

The operator supplies a Project-owned reference to a complete Stage proposal.
The controller verifies the path and hash at the reviewed commit. That
commit is anchored one of two ways — the Project's direct integration
branch contains it, or the Project retained it under
`refs/tide/rescope-proposals/<sha256(projectUID)>/<commit>`, a direct
reference naming exactly that commit, and the commit contains the
initialized base. The integration branch itself must still contain the
base; neither anchor moves it. This permits a later proposal to name the
exact sibling UIDs assigned by Kubernetes. The initial root manifest and
supplied plans remain bound to initialization. An admission keeps its
original member UIDs and child keys across replacement. A sibling's earlier
revision pin continues to identify the old work until the operator
explicitly revises the consumer. The independent check retains the
replacement reference and authenticates it again, by either anchor, when
reading historical evidence.

The integration branch is local to the manager in Stage mode and moves only
by Task acceptance, so the operator cannot place a replacement there.
Retention is how a replacement reaches the manager's repository. The
operator pushes the replacement to a `refs/heads/` branch of the Project
remote and sets the Project annotation
`tideproject.k8s/stage-rescope-proposal` to
`{"remoteRef": "refs/heads/...", "commit": "<40-hex>"}` (normally via
`tide rescope --replacement-ref`). With Stage admission enabled and the
workspace cloned, the controller creates one deterministic tide-push Job
per Project, branch and commit, with the clone Job's ServiceAccount,
credential Secret and workspace mount. Only that Job reads the credential.
It fetches the *named* branch — never a bare hash, never tags — into a
temporary reference, and retains the commit with create-only semantics only
when the fetched tip contains it, it descends from the base, and walking it
without passing the base visits at most 256 commits and never reaches a
root. That narrow-history bound keeps every later ancestry read inside the
8192-object observation bound. The controller then re-reads Git itself;
`StageProposalRetained=True` names the commit only when the retained
reference verifies, whatever the Job reported. Failures stay `False` with
`RefNotFound`, `CommitNotOnRef`, `NotDescendedFromBase`, `HistoryTooWide`,
`RetentionConflict`, `FetchFailed`, `TimedOut` or `RetentionUnverified`;
the failed Job is kept as that outcome until deleted to retry. Retention
grants nothing: the Stage webhook still authenticates the complete
replacement before any rescope is recorded. No ledger beyond Git and the Job
is kept.

Alternatives considered and rejected:

- **Adopt or merge the operator branch into the integration branch.**
  Moving the tip changes the subject of every in-flight acceptance and
  outcome check, forcing paid rechecks of sibling work the rescope never
  touched.
- **Carry the proposal in a ConfigMap pack, or have the manager build a
  bundle.** Both put blobs in etcd, need an overlay object store beside the
  Project repository, and couple admission to a byte-identical
  reconstruction of the operator's commit.

Hold new work in the selected branch immediately. Drain mode lets admitted
Jobs settle before supersession; cull mode invokes bounded cancellation and
settlement for admitted Jobs. Preserve superseded native records/artifacts.
Independent branches continue unless an explicit Project-wide hold applies.
Affected dependents remain blocked with a revision-mismatch reason until their
own proposal is revalidated. Mode changes require this same path.

When the replacement takes over, the Stage's status drops `verificationExecution`,
`loopStatus` and `loopStartedAt`. The replacement gets a first evaluation and a
repair window of its own, since the window of the replaced revision is spent. The CRD
allows this only for a settled evaluation and only in the write that moves
`rescope.state` from `Superseding` to `Planning`. The evaluation itself, its charge
and the loop stay in Git.

A dependent with an admitted revision revises its pin with a rescope of its own. One
that was never admitted has nothing to invalidate, so its pin
[moves](stage-contract.md): by itself before it has a plan, and after an operator
sent back a plan written from the old work. Until then that Stage reports
`PlanOutdated`, and neither an approval nor the controller admits the plan. The
controller moves the pin under the Project Lease before it starts the planner, and
the webhook recomputes the move and admits exactly that write. A rescope is refused
while a dependent's planner works. A dependent that was never admitted and waits with
a plan its parent supplied has no planner to write it again: `tide rescope` names it
and refuses unless the operator accepts the loss.

`Stage.spec.cull` is `{target: RevisionKey, reason: string[1..4096],
requestedAt: Time}`; immutable once accepted for that revision. It ends the
selected active subtree. Dependent work reports BlockedByCulledScope and needs
rescope; culling does not waive its acceptance contract. This explicit Stage
behavior preserves dependent evidence. Rescope creates new
work after a mistaken cull; it never resurrects old execution identities.

Resume targets exact Project/Stage UID and RevisionKey. It records an operator
resolution at that revision and the Project's existing time fence before
resetting the addressed hold. A stale halted object may finish a missing
Project-hold write but cannot undo a later applicable resume. Resume does not
approve a new plan revision or convert failed checks into verified acceptance.

Import is a review document, **not a new CRD**. Format `tide.stage-import/v1`:
`{sourceProject: {namespace,name,uid}, sourceCommit,
artifacts: [ArtifactRef] (1..256), target: {namespace,name,goal},
rootProposals: [ArtifactRef] (1..16),
mapping: [{source: ArtifactRef, targetChildKey: string[1..64],
use: context|candidateOutput}] (1..256)}`.
The CLI validates source UID/commit/content and emits a reviewable new Project
proposal with topologyMode stages and provenance. Destination credentials are
supplied by reference using existing Project creation, never embedded in the
mapping. A second explicit create starts a new run with new Kubernetes and
execution IDs. Imported checks/approvals/spend remain historical source facts;
new acceptance verifies reused candidate outputs and bills only new execution.
Malformed, ambiguous or inaccessible source provenance fails before creation.

The operator pause has two independent manager configuration gates:
`stageAdmissionEnabled` and `stageDispatchEnabled`, true in the chart. Set
false, they pause Stage work; they are not a rollback, because no other
execution model exists. Disabling admission blocks new Projects and new
revision seals; disabling dispatch blocks new billable Jobs. Neither disables
reconciliation, settlement, observation, cancellation or required recovery of
already admitted work. Do not uninstall CRDs or replace the manager with a
binary unable to read current Stage work. Configuration changes must be reflected in read capability
and condition reasons, not silently treated as an unavailable endpoint.

## Root creation and parent admission binding

A Stage needs both immutable parent identity and immutable parent revision
membership. `Stage.spec.parentAdmission` is `{revision: int64>=1,
planDigest: SHA256, childKey: string[1..64]}`. It is required for root Stages too;
Task's stageRef carries the equivalent binding. Parent UID alone would let a
superseded child dispatch against a later revision of the same parent.

In Stage mode, repository initialization reuses Project's existing bootstrap
path. The Project controller creates a deterministic root-proposal manifest
from outcomePrompt (one root) without dispatching a Project planning Job.
The optional `Project.spec.stageRootManifest: ArtifactRef` supplies an explicit
bounded initial root set, including reviewed imports. It is immutable once
admitted. Larger work can decompose that root into nested Stages; additional
mandatory planning container Jobs are not introduced.

Project status has `stageRootPending` and `stageRootAdmission`, each optional
AdmissionRecord of childMode stages, using the same validation/seal protocol.
The root manifest is an artifact, not a persisted root inventory or schedule.
Root Stage planning requires the Project's sealed matching admission and ready
repository workspace. Missing-write recovery repeats the same deterministic
root keys and never runs the legacy Project planner. Direct root creation must
match the admitted/pending root manifest; unrelated roots cannot self-admit by
sharing a Project name. Root count bounds cover the complete declared manifest
before any root dispatch. Creating another independent root set starts a new
Project; ordinary ongoing changes use Stage rescope.

## Remaining scalar bounds and auxiliary planning work

`Project.spec.stageLimits` has optional int32 members `maxDepth` (1..4),
`maxChildren` (1..16), `maxActiveStages` (1..64), `maxActiveTasks` (1..256),
`maxDependencies` (1..32), `maxExpandedEdges` (1..4096), and
`maxManifestBytes` (1..262144). Absence uses the ceiling. Admission resolves
all of them once per authoritative batch validation; a lower edited limit
blocks new admission without deleting existing work. Pending batches count
against active inventory until explicitly superseded or admitted.

ScopeRef names have Kubernetes DNS-subdomain length/format bounds; UIDs are
1..128 characters. Context, acceptance and check-ref arrays use the bounds in
stage-contract.md. LoopStatus's condition list is additionally capped at 32
in the Stage schema. Do not add legacy LoopPolicy.level as a Stage discriminator.

Generate/filter and tournament planning use auxiliary planner/verifier/reducer
Jobs owned by the Stage and keyed by `(Stage UID, plan revision, round ID,
role, candidate/seat, attempt)`. They do not create legacy hosting chains or
mix auxiliary Task CRs into a Stage's outcome children. The selected proposal
artifact is the input to ordinary Stage child admission. Every auxiliary
execution still has a durable receipt/reservation/settlement identity and a
normalized roster row, even if its Job is later removed by TTL. Winner evidence
is retained in the planning-round artifact; no candidate inventory is persisted
as an authored schedule. Existing strategy behavior/rails must be generalized
to this owner without adding depth-specific branches or hiding its cost.

## Child manifest transport

The materializer's JSON transport is `{manifestVersion: 1, childMode:
"stages"|"tasks", children: [{childKey, spec}]}`. The bound parent proposal
selects the expected mode and the corresponding typed child proposal schema;
it is not inferred from a child's apparent fields. Child keys are unique,
nonempty UTF-8 strings of at most64 characters. The envelope requires exact JSON struct field names (no case aliases) and rejects unknown
fields, duplicate object keys, malformed/trailing JSON, missing/null children,
and more than16 children. The exact payload limit is262144 UTF-8 bytes, checked
before parsing. The typed child validator must accept every proposal before a
caller can receive the decoded batch for materialization.

An explicit empty children array is a valid transport payload. Admission still
requires the parent proposal's evidence-backed no-work declaration; decoding
an empty manifest never implies acceptance. Transport validation is not Project
serialization, reference resolution, capability validation or a materialization
seal. Those checks remain mandatory before any child dispatch.

Concrete manifest specs separate authored work from materialized API membership.
Stage proposals carry title, goal, contextRefs, policy, optional supplied plan,
budget, concurrency and planning/execution prerequisites. Task proposals carry
promptPath, filesTouched, declaredOutputPaths, task gate, caps, verification,
dev fixture settings, sharedContext, tidepool and dispatchOverride plus execution
dependencies. They have no Project/parent reference, Kubernetes metadata/status,
cull marker or legacy depth selector. Admission derives those identities.

A proposal prerequisite selects exactly one of `childKey` or `target: ScopeRef`.
A sibling childKey omits revision, which is resolved from its target binding:
a Task uses its owning Stage's plan revision, while a Stage uses its own plan
revision (not the containing parent's revision);
an existing target requires a positive pinned revision. Both carry evidence
`plan|accepted`, with accepted only for execution. Symbolic names never become
runtime references until every child UID is known. The typed transport's shape
checks are supplemented by a mandatory semantic validator for API constraints,
effective policies, capability rails, references and expanded dependency graphs.

## Stage authoring transport

The LangGraph Stage planner sends its plan one child per tool call. The worker
assembles `StagePlannerEmission` version 1 from the accepted children and
carries it in `EnvelopeOut.stageProposal`:

| Call | Arguments |
|---|---|
| `submit_task` | `childKey`, `spec`, `prompt` |
| `submit_stage` | `childKey`, `spec` |
| `remove_child` | `childKey` |
| `StagePlannerEmission` (final) | `planningMarkdown`, `acceptance`, `noWork` |

- Every submission is checked at once, against the rules of a single child and
  the dispatch's own limits and evidence. A refusal names the field and leaves
  the accepted children in place. An accepted reply lists the children held.
- A `childKey` sent again replaces that child. A child whose last submission was
  refused blocks the final call until it is corrected or removed.
- The final call completes the plan. The worker writes `version`, `manifest` and
  `taskPrompts`, with children in the order first submitted, and validates the
  whole document. A refusal keeps the children.
- A complete and valid plan of Tasks goes back once when the worker doubts it. The
  planner corrects the plan or says in `planningMarkdown` why it is right. The
  worker asks when:
  - the goal or a prompt names a file that is not in the repository and that no Task
    writes;
  - a prompt tells its executor to change a file that is not among the Task's;
  - a Task uses a sibling's file or module without waiting for it;
  - a prompt asks its executor for a commit, a clean worktree or the integrated
    result. The executor works before the commit, which TIDE makes;
  - a criterion looks for uncommitted changes. Every check gets a clean checkout of
    committed work, so a criterion compares commits;
  - every Task sets its own checks, which the goal does not spell out, and none runs
    one of the Project's.
- These rules read prose, so the second answer always stands, and so does the plan if
  no answer comes. The worker does not ask when few rounds or little time are left.
  What it still doubts goes into `EnvelopeOut.planQuestions`, which never refuses a
  plan: [`tide plan show`](../../cli.md#read-a-plan-first-plan-show-and-plan-diff)
  puts it in front of the reviewer. The manager decodes planner output strictly, so
  one that does not know the field refuses the run: upgrade the manager before the
  worker image, and roll the worker image back first.
- The draft lives as long as one dispatch and is never persisted.

Rejected: the whole plan in one call, because one wrong character lost every
child; and one submit tool for both kinds, because its `spec` would be a union
of both schemas and a refusal would name fields of the kind not meant.

The assembled document is the same one a single call would carry:

- `planningMarkdown`: the human review document, at most 64 KiB UTF-8.
- `manifest`: the existing version-1 `stages` or `tasks` typed child manifest,
  at most 16 children and 256 KiB UTF-8.
- `acceptance`: 1–32 criteria using the Stage acceptance schema.
- `noWork`: required with evidence references for an empty manifest; absent
  for a nonempty manifest. This is proposed evidence, not acceptance.
- `taskPrompts`: exactly one complete prompt per Task promptPath, with unique
  relative paths and at most 64 KiB UTF-8 per prompt. Absent or empty for Stages.
  A plan within these limits can also run and be checked: a longer envelope reaches
  the worker in several variables, and the Stage's check reads and verifies every
  record of its accepted children. Its model sees at most 128 KiB of them, the longest
  texts shortened first and marked as such.

The full proposal is bounded to 1 MiB. Proposal models project authored fields
from generated CRD schemas, exclude server membership fields, and use symbolic
or bound dependencies rather than runtime identities chosen by the model.
Stage authoring uses read tools and cannot select legacy rung dispatch. The
terminal path preserves usage receipts and does not emit legacy ChildCRDs or
write a legacy children directory. The controller must validate the proposal,
persist its artifacts with execution provenance, enforce current Project limits
and capabilities, and publish revision admission before any child dispatch.
The transport implementation alone does not enable Stage planner Jobs.

`DecodePlannerEnvelope` now validates the complete successful Stage transport,
including exact field names, duplicate keys, byte bounds, acceptance/no-work
shape and the exact Task prompt mapping. A mandatory whole-batch callback must
validate capabilities, graph, references, policy and evidence before returning a
proposal. Execution identity and authoritative current-input checks remain the
controller's responsibility.

`PlannerArtifactWriter` persists a proposal in an immutable Git commit containing
`plan.md`, `manifest.json` and Task prompts. Persisted prompt paths become
`task-prompts/<sha256>.md`, hashing child key and prompt content; a prompt-only
change therefore changes the material plan digest. The original prompt paths
are authoring bindings, not retained workspace locations. The commit retains its
explicit base as parent and does not move HEAD or modify a worktree. Artifact
references bind the Stage UID, execution ID, commit and exact content hash.

A fixed `refs/tide/stage-proposals/<stage-uid-hash>/<execution-id-hash>` receipt
allows an identical retry after restart or lost response and rejects changed
output for the same execution. The writer requires current-input/Lease and
semantic validation callbacks. This helper has real-Git fault tests but is not
yet connected to production planner dispatch or revision publication; persisting
a proposal creates no children and conveys no admission or acceptance authority.

## Immutable planner input and intent

`PlannerInput` version 1 is a bounded (256 KiB UTF-8), strict JSON snapshot of
namespace/Stage identity, immutable Project/parent membership, goal, context and
dependency references, prior plan, local budget/concurrency, target revision,
base commit, resolved policy with sources, Project Stage-limit overrides,
resolved provider/profile, digest-pinned image and positive execution caps.
Absent limit overrides retain the version-1 product ceilings. Title and runtime
observations are excluded. Nested fields are copied; callers cannot change a
snapshot by later mutating provider maps or authored policy objects.

`PlannerIntentWriter` commits `planner-input.json` to the Project repository,
with the explicit base commit as parent, before publishing Requested intent.
It retains `refs/tide/stage-inputs/<stage-uid-hash>/<commit>` and reads back the
exact content hash. No branch or worktree is changed. Input references have no
execution ID, avoiding circular identity derivation. Identical retries read the
stored input and recover the current attempt, preserving its original requested
time and any later Running/terminal state. Changed inputs cannot silently reuse
that attempt. Recovery checks the derived execution ID, exact bytes, base
lineage and a final authoritative Stage resource version.

The derived input envelope carries role=planner, level=stage, the bound snapshot
as prompt, resolved provider/caps, owner loop ID and durable attempt ID. It has
no rung, repository write capability or authentication. Trusted Job admission
must add authentication and enforce the pinned image and current authority.
Unknown snapshot fields, including signedToken and attemptID, are rejected.
Model parameters remain model configuration; callers must validate provider
capabilities and must not put credentials in arbitrary text fields.

This persistence-to-intent composition is tested with real Git and a fake status
client. Production Stage dispatch does not call it yet. Its mandatory Check
callback must verify current Project/ancestry, containing admission, context
provenance, effective configuration, holds/capacity and exclusive Project Lease.
Those checks and supported MCP/tool authority still require dispatch integration;
valid snapshot bytes or a Requested record alone never authorize a Job.

## Controller planning preparation

The registered Stage reconciler now invokes planning preparation after verifying
containing admission. It resolves current Project/ancestor policy and the Stage
provider slot under a renewable Project Lease, then persists the input and
Requested execution through PlannerIntentWriter. Manager registration supplies
the same provider defaults and reservation store used by other controllers.

`PlannerIntentReady=True/PlannerIntentRecorded` means that immutable inputs and
an attempt exist. It does not authorize dispatch. `Ready` remains false with
StageRuntimeUnavailable. A supplied plan yields PlanAlreadySupplied and bypasses
authoring preparation. Missing containing admission invalidates preparation
readiness. Holds, unavailable prerequisites or configuration produce an explicit
false condition while retaining any already recorded execution for recovery.

Preparation checks Project billing/failure/verification/budget/import/rescope
holds, Stage ancestor billing/failure/verification/budget/rescope/cull conditions,
Project budget headroom/recovery state, and Stage ancestor planner-concurrency
ceilings. Current Requested/Running attempts count within the owning subtree;
terminal, unrelated and old-revision records do not. These observations reserve
neither money nor a global worker slot and must be repeated at Job admission.
Input caps use the existing planner wall-clock floor, 50 iterations, 50,000,000
input tokens and 2,000,000 output tokens; runtime qualification remains required.
An iteration is one model round.

Two limits bound a run, its wall clock and its rounds. For an executor both are
safety nets, 7200 seconds and 300 rounds, because working runs differ too much in
speed and size for one measure. What normally ends a run that gets nowhere is that
it changes nothing: after 30 rounds that left the declared files as they were the
model is told so, and after 60 the run ends. A planner changes no files, so its
1800 seconds and 50 rounds do the work. A check has 3600 seconds and 50 rounds. A
Task's `caps` win over the Project's `subagent.levels.{stage,task}.limits`, and
those over these defaults and over the installation's planner time per endpoint.

The worker finishes inside its wall clock. The last part, `finishSeconds`, is kept
to save and report the work. No request and no command gets time beyond it, and no
request is sent when less is left than even the quickest of the last five replies
took. The model hears about the end twice before it comes. A request that the
worker itself cut short ends the run as `wall-clock`, never as a provider's failure.
A provider that had its full time, or that answered nothing in the whole run, is
still blamed. A request that the provider certainly did not start on (429, 503 or no
connection) is sent again up to three times, after 5, 15 and 45 seconds. A request
that timed out may have been served and is not repeated. `out.json` records all this
under `execution`.

The budget bounds a planner or an executor while it runs. Its reservation records
`limitCents`: what the Project's tightest cap had left at that moment, after the
reservations of other running attempts. The worker prices every reply and ends the
run, as `budget`, before a reply that would exceed it. The same goes for the token
caps, as `token-limit`. The work that is there goes to its check, which waits for
headroom like every new dispatch. Attempts that run at the same time each see what
the estimates of the others leave, so together they can exceed the cap by what they
spend beyond their estimates. A service without a known price reports no cost, so
only the token caps bound it. Checks are bounded by time and rounds alone, because
one that stops early has judged nothing. A budget bypass lifts the limit.

An executor that is stopped by a limit, or for repeating itself, still hands in its
work when it changed only declared paths. The commit goes to the Task's independent
check like any other. The check alone accepts it, and what it sends back is
repaired from that commit. Without such a change the attempt fails, and its
`runEvidence` holds the last commands and the files it left changed. The calls of
one executor reply run in their order, so a later edit or command sees the earlier
ones.

While an executor works, its worker saves checkpoints: at most every 30 seconds
after a change, and once more at the end of the run and when Kubernetes stops the
Pod. A checkpoint is one commit on the attempt's start commit, with changes to
declared regular files only, named by
`refs/tide/task-progress/<sha256 of Task UID>/<sha256 of attempt ID>`. It uses a
separate index, so the worktree, its branch and the run branch do not change, and it
needs no inference. Files with the run's own credentials or with recognizable keys,
symbolic links, and more than 1000 files or 32 MiB are refused, and the report says
why. An attempt keeps one checkpoint for the Project's lifetime, like its receipts.

The manager reads a checkpoint only after its attempt is settled, and trusts nothing
the worker says about it: the parent, paths, file modes and sizes are verified again.
A checkpoint accepts nothing. It is no candidate, reaches no check and moves no
branch. The next attempt starts from it with the findings, its input says
`unchecked`, and it may hand the work in as it is if nothing is missing. The final
candidate is one commit on the Task's base again, and a new independent check judges
the whole change.

An earlier version rejected a repair that starts from unfinished work, because
nobody had judged it and its bytes were not evidence. That still holds, and the
checkpoint is therefore never evidence. But an attempt that started over spent its
whole limit again on the same work, and could end the same way each time.

Rejected: a longer wall clock alone, because each value so far was outgrown and the
work was still lost at the end; handing in the work after a stop from outside,
because whoever stopped the run may not want it; repeating a provider's failure
because work was saved, because that spends money on a provider that does not work;
and running only the Task's commands at the limit, because passing commands do not
show that the Task is done.

Project context currently binds regular files at the initialized Project base.
Stage context binds current published plan/document or manifest references.
Plan prerequisites require the exact current Stage revision, matching admission
record/policy, valid containing admission, readable hashed artifacts and a
recomputed plan digest. Accepted prerequisites remain held until acceptance
evidence is implemented. Single authoring is the connected strategy; requested
multi-candidate planning, planner MCP authority and enabled memory input binding
remain explicitly unqualified. Full semantic admission, source child-seal
qualification, pinned-image execution, global slots, reservation and settlement
are still required before enabling Stage Jobs.

Real API/Git tests cover root-to-Stage intent preparation, Project and ancestor
holds, occupied Lease, committed-intent lost response and stable retry, with
no Project/Stage-owned Jobs. Focused tests additionally cover subtree occupancy,
Project headroom, context hash/producer/base rejection and capability holds.
Positive nested plan-prerequisite runtime progression is not qualified by these
tests and remains part of the required nested Stage workflow gate.


#### Durable planner reservation receipt (2026-09-14)

A prepared Requested intent is not a financial reservation. Its optional `reservation` receipt binds a positive `cents` estimate, the `limitCents` that the attempt may spend and a `reservedAt` timestamp to the immutable execution identity. Once present, the receipt cannot change or disappear within that attempt. A separate sticky `dispatchStartedAt` records that Job creation may have been attempted; it requires a reservation and cannot precede it. Reserve before attempting dispatch; an absent Job after dispatch started is uncertain execution, never permission to recreate the same attempt. Receipts survive terminal status and may be replaced only with the existing settled-terminal/next-attempt transition.

Existing records without a receipt remain readable; future Stage Job admission must require both the receipt and deletion protection. Startup reconstruction now reads reservation-bearing Stages independently of retained Jobs, including terminal, deleting and superseded work. Each unsettled receipt requires the `tideproject.k8s/stage-accounting` finalizer and its original Stage/Project UID; duplicate keys, missing protection, read failures or an incomplete scan leave admission closed and the prior store unchanged. Planner reservations count against Project totals, never executor-only envelopes. The startup scan uses 128-record pages and a cluster-wide limit of 4096 retained Stage records/pages; exceeding it fails closed. This operational bound must be revisited for larger installations. No current dispatcher writes reservations or installs/releases this finalizer. Actual Job admission, retained-Job/source deduplication, settlement and finalizer cleanup remain required before Stage runtime enablement.


#### Planner settlement transaction (2026-09-14)

Stage planner settlement reuses the Project's atomic tally-plus-PendingUsage transaction with SourceKind=Stage and omitted planner lane. SourceUID and DispatchID must match the protected terminal execution before setting its Settled acknowledgement. An interrupted Project charge or Stage acknowledgement is recovered without recounting. Unknown execution/usage conservatively debits at least the durable reservation; negative or overflowing tallies are rejected. Attempt advancement and finalizer release must wait for the Project pending transaction to clear. Actual dispatch, output provenance validation and retained Stage Job acknowledgement remain separate required runtime integration.


#### Retained planner Job accounting (2026-09-14)

Stage planner Jobs use the execution ID as their deterministic name (`tide-stage-plan-` plus forty lowercase hexadecimal characters), controlling Stage UID, original Project UID, planner role, attempt and reserved-cost labels. Recovery validates these against the durable receipt, dispatch-start marker and observed Job UID before counting the obligation. A matching Job and source receipt collapse only when all accounting identity and amount fields agree. Settled terminal Jobs retain the existing UID-bound acknowledgement annotation before the Project transaction clears, so deleting or advancing the Stage does not reopen a paid reservation. This metadata contract does not authorize Job dispatch.


#### Accounting deletion lifecycle (2026-09-14)

Stage reconciliation installs accounting protection before preparing work. Stage-mode Projects retain their existing Project cleanup finalizer and, on deletion, request deletion of their Stages before releasing it. Stage deletion cancels an owned active planner Job with UID/resource-version preconditions, waits for remaining active Pods, and settles the durable attempt before removing accounting protection. Missing execution evidence after dispatch started is charged conservatively; an unstarted reserved attempt can be cancelled with zero usage. Existing terminal receipts remain immutable. Failure to read, validate, stop or settle retains protection without a timeout waiver. This does not yet qualify Stage Task execution or its deletion accounting.

#### Planner reservation admission (2026-09-14)

The reservation admission helper requires active Stage and Project accounting finalizers, completed recovery, a prepared Requested execution, fresh admission checks and an optimistic Stage version fence. Its controller composition holds the renewable Project admission Lease and verifies the retained Git input against current containing admission, policy, holds and capacity. Project headroom includes bounded authoritative Job and Stage receipt scans plus in-memory obligations; matching financial identities count once. A committed receipt survives a lost response and protects headroom even before process-local publication. Retrying recovers its original amount and timestamp. Budget bypass permits monetary admission without being consumed by preparation or reservation.

Reservation recovery is read-only financial reconstruction, not renewed dispatch authority. The controller requires a fresh Stage version before ancestry traversal. Normal reconciliation does not call this admission helper yet. Actual dispatch must repeat authority checks, consume bypass at the appropriate boundary, publish dispatch-start evidence and create the Job. Stage envelopes retain executor-only coverage, so they do not meter planner spend. Executor admission still requires ancestor envelope enforcement. General worker capacity, deletion-versus-dispatch fencing and runtime/failover qualification remain required before dispatch is enabled.


#### Planner Job transport (2026-09-14)

The Stage Job builder binds the deterministic execution name, controlling Stage UID, original Project UID, attempt and reserved amount to the stored input. It derives the planner envelope from that input, inserts the signed token only during trusted construction, preserves the image and caps, and rejects an endpoint estimate that would exceed the durable reservation. It requires active accounting protection and rejects unreserved, settled or already Job-bound attempts. The caller still owns fresh authority and credential-Secret verification.

A checkout init container materializes the exact input BaseCommit in an attempt-specific detached worktree. The planner receives a read-only workspace and root filesystem, with a separate scratch mount and an attempt-specific writable envelope directory. Stage UID remains the token identity; the worktree and envelope paths include the execution ID to prevent cross-attempt output reuse. This is a constructed Job contract, not observed runtime dispatch: production reconciliation still prepares intents only. Job admission, dispatch-start fencing, an attempt-aware output reader, completion, retained output validation and Kind qualification remain required.


#### Cleanup and admission coordination (2026-09-14)

Reserved Stage attempts now acquire the same renewable Project admission Lease before cancellation, settlement and finalizer removal. Cleanup re-reads the deleting Stage under that acquisition and retains its existing UID/resource-version fences. A Job already pending deletion is awaited without changing its propagation policy or releasing accounting protection. AcquireForCleanup permits the original deleting Project; ordinary Acquire still requires an active Project. This keeps normal admission and reserved-attempt cleanup from proceeding concurrently, including Project deletion. Unreserved cleanup retains its optimistic Stage fence because no Job may be admitted without a reservation.

This coordination is cooperative. It cannot revoke a request already accepted by Kubernetes after an old worker loses its Lease. Actual dispatch still requires Job-level creation/start fencing and missing-Job recovery before it is enabled; the Lease alone is not that proof.


#### One-time planner Job activation (2026-09-14)

Newly constructed Stage planner Jobs are suspended. The activation helper accepts only the current Running execution's exact Job UID, with an unsettled matching reservation, dispatch-start receipt and active Project/Stage accounting protection. A mandatory caller check owns the renewable Lease and validates actual input/Job contents, credentials, admission, holds, capacity and bypass semantics. Direct reads fence the Stage, Project and Job versions before activation.

Activation uses one JSON Patch that tests Job UID, resourceVersion and suspend=true, then sets suspend=false and a Job-UID-bound activation annotation atomically. A lost response is recovered by observing that same unsuspended incarnation and annotation, without another patch. A deleted or replaced Job is never created by this helper. A previously activated Job that becomes suspended again is refused, as is an unmarked active Job. Running on the Stage binds the observed Job UID; Job suspension and the activation annotation remain distinct from proof of running Pods or successful completion.

Production reconciliation still does not call this helper. Creation and UID binding now have the helper described below; production composition, expiry handling, full caller authority composition and completion/output recovery remain required. The real API fixture exercises the activation patch without a Job controller or running Pods.


#### Suspended Job creation and binding recovery (2026-09-14)

The binding helper requires the current protected reserved attempt and its canonical input-derived execution identity. Its caller owns the renewable Project admission Lease and supplies mandatory actual-input/Job/credential/holds/capacity validation plus the configured endpoint creation boundary. The helper directly reads the deterministic Job name before building. When absent and unbound, it validates a newly built suspended Job, durably records dispatch-start before creation, fences the Stage and Project, creates once and reads back the observed UID. Binding transitions the execution to Running while the Job remains suspended. Activation remains a separate guarded operation.

Lost responses are returned without an internal retry. A subsequent call reads existing state: an existing suspended Job is checked and bound without rebuilding credentials or creating another Job; a committed binding is recovered without rewriting timestamps. A missing already-bound Job or a changed UID requires execution recovery and never triggers replacement creation. A Job replaced during validation fails the direct UID/version fence. A previously activated matching Job can be observed without new admission authority. A late create racing Stage deletion remains suspended and cannot complete binding or activation through these helpers.

The real API fixture exercises a lost successful create response, durable UID binding and activation under the Lease. It uses a minimal fixture container, no Job controller and no running Pods. The helpers do not yet compose production credentials, endpoint admission, capacity/bypass policy or completion/output recovery, and normal reconciliation still only prepares planner intent.

#### Rechecking an admitted planner's headroom (2026-09-14)

Planner-input preparation adds the prospective estimate only before a reservation exists. Once the current attempt has a durable reservation, admission rechecks bounded authoritative Job/Stage obligations plus conservative in-memory reservations and adds no second estimate. The receipt and its Job are deduplicated by their existing accounting identity; larger memory amounts are retained. The check requires active original Project/Stage protection, current versions, an unsettled active receipt, completed startup recovery and no pending usage transaction. Final direct reads reject Stage/Project changes during the scan. It is read-only and must run under the caller's renewable admission Lease.

Budget bypass may waive cap headroom, but cannot waive recovery, identity, deletion, missing receipts, pending usage or invalid/overflowing totals. The strict existing cap boundary remains in force without bypass. This fixes prepared attempts getting stuck because their own reservation was counted twice; it does not grant Job creation or activation authority. Production credential, endpoint, capacity/bypass-consumption and completion composition remain required.

#### Retained planner token validity (2026-09-15)

Stage Job construction gives its token the full Job deadline plus a fixed five-minute activation window. Recovery never extends an existing token. The transport validator authenticates the token retained in the Job and requires its remaining validity, at check time, to cover the complete configured deadline. It reconstructs the envelope from the verified immutable input, permits only the retained token and configured proxy endpoint as runtime additions, and checks matching literal subagent token/owner environment values. Missing, duplicated, indirect, malformed, oversized and divergent transport is rejected without returning token contents in errors.

The validator is called by construction and is available for the mandatory production binding/activation callback. Those callbacks still need production composition: actual retained input verification, current Secret identity, full Pod content checks, endpoint admission, capacity, holds and bypass consumption. The bounded window is an allowance for suspension, not evidence of Pod scheduling or runtime success. Once an existing token has insufficient validity, suspended-attempt terminal/settlement recovery is required; silently renewing that Job's credential is not supported. Activated Job observation remains separate from permission to start new work.

#### Planner credential Secret references (2026-09-15)

The credential-aware Stage Job factory reads the signing Secret and every distinct configured provider Secret through the authoritative reader. It requires observed nondeleting identities, checks the signing key against the manager's authority, and rejects provider Secrets that override the signing key. The Job records an ordered snapshot of Secret names, UIDs and resourceVersions, never Secret values. Singular and per-provider references are deduplicated in the same order used by the credential proxy. The Stage provider UID label identifies the first provider source, including configurations using only per-provider references.

Read-only recovery compares fresh Secret identities to that retained snapshot, validates the proxy's exact required envFrom sources, and repeats identity/version reads after validation. Rotation, replacement, disappearance, optional/changed sources and concurrent changes fail closed. The factory performs this check after construction; production binding and activation still must compose it with the input/token, Pod, Lease and admission checks.

Kubernetes envFrom resolves names when containers start and does not pin Secret UID/version. These checks prove identity at validation time; they do not eliminate a later rotation/scheduling race. Runtime binding or immutable per-attempt credential materialization still requires qualification before Stage dispatch can be enabled. No production Stage activation is claimed by this helper or its API fixture.

#### Credential authority at proxy startup (2026-09-15)

The credential-aware factory now binds the effective provider-key map and named endpoint configuration to the Stage UID and attempt ID with a domain-separated HMAC under the signing key. It follows proxy startup precedence: ordered Secret envFrom values, then explicit environment values or required Secret-key references. Additional endpoint Secret references join the UID/version receipt. The binding contains no raw provider values and is not a bearer token.

Stage proxies receive a required startup flag plus literal attempt and binding markers. Before minting certificates or starting the server, the proxy recomputes the HMAC from its loaded keys and endpoint configuration. Changed signing/provider/endpoint keys, changed endpoint configuration, another attempt's binding or missing markers refuse startup. The required flag prevents removal of both markers from silently selecting legacy behavior. Admission-time validation also requires the flag and verifies the binding without renewing it. Legacy Jobs without the flag or markers retain existing startup semantics.

This closes the credential-content rotation gap between admission and container startup: identical content loaded from a replaced Secret confers the same attested authority, while identity changes remain rejected when observed by admission checks. It does not prove the Secret UID at container startup. Subprocess tests exercise the actual startup boundary without listening or contacting providers; deployed image/Kind qualification and full Stage dispatch composition remain required.

#### Retained Job execution specification (2026-09-15)

Stage construction explicitly supplies the execution defaults observed on the qualified Kubernetes 1.36.2 API: Job completion/parallelism/replacement settings and Pod pull, termination, DNS, scheduler, service-account alias and probe defaults. The complete typed Job spec can then be compared without treating empty expected fields as permission for arbitrary additions. Generated selector and Pod identity labels are removed from comparison only after their exact values bind the actual Job UID/name. All other spec fields, Pod metadata, Job labels/annotations and ownership remain part of the comparison.

The validator verifies retained input/token and current credential authority, reconstructs expected transport using the same retained token, and performs an exact semantic comparison. It issues no API writes and does not extend token validity. Unknown server-side behavior or future API fields require separate version qualification; this checks the typed Job template returned by the API, not admission mutations on subsequently created Pods.

The real API fixture persists a suspended Job and tests fifteen alterations, including credential exposure, privilege, workspace writes, added volumes, service account/token mounting, host network, resources, images/commands, proxy startup flags, selectors and metadata. It does not activate or run Pods. Production binding/activation must compose this validation with their existing identity/version fences and admission authority; full dispatch and runtime qualification remain required.

#### One-shot Stage budget grant claim (2026-09-15)

Before Job creation, monetary admission can atomically consume the Project's one-shot bypass annotation and record its exact Project UID, Stage UID and execution ID in one bounded Project annotation. The caller holds the renewable Project admission Lease and repeats the usual authority checks. A lost response is recovered by reading the same committed claim; retries do not consume a newly issued one-shot annotation or rewrite the Project. The claim authorizes financial cap bypass only for that active, unsettled, reserved attempt. Siblings, replacement attempts, settled work and recreated Projects cannot inherit it. TTL bypass behavior remains unchanged.

An existing different claim cannot be overwritten, so a new operator grant remains unconsumed until the previous slot is released. Automatic release/turnover with settlement and production dispatch composition are still required. A cancelled attempt does not automatically refund a consumed grant. Recovery/protection/pending-usage checks and nonfinancial holds remain mandatory; claiming a grant does not create or activate a Job.

#### Releasing settled bypass claims (2026-09-15)

Deletion cleanup now releases the exact settled attempt's bypass claim after the charge/ack transaction and before removing Stage accounting protection. Release requires the original Project/Stage identities, a terminal settled reserved execution, retained accounting finalizers and no pending usage. It fences the Stage version and patches the Project optimistically. Lost responses are recovered by observing an absent or different claim; a newly issued one-shot/TTL annotation is preserved and no consumed grant is refunded.

Claim admission can retire a previous settled owner's claim through a bounded authoritative Stage scan, then recheck the new one-shot grant and admission authority before claiming it. Active or unsettled owners remain protected. Missing, replaced or ambiguous owners fail closed rather than being assumed settled. An operator revocation during turnover prevents a replacement claim. This supports sequential grant turnover; concurrent claimed attempts and nondeletion completion integration remain part of the unfinished production dispatch work.


### Retained endpoint slot admission

Endpoint admission exposes a read-only check for an existing Job. It checks reservation-recovery readiness before API reads, fences the retained Job UID/resourceVersion and nonterminal/nondeleting state before and after validation, and rereads named-endpoint credentials, capacity and Project financial obligations. A retained suspended Job already occupies a slot: existing admission allows active count equal to the endpoint maximum; creation still requires an additional free slot. The check neither prepares scoped credentials nor creates or modifies a Job. The caller must separately validate the complete retained specification and current owner authority before activation.

Named-endpoint scans fail closed above 4,096 Jobs or on a continuation token. Labels must match the resolved endpoint profile, and obligation accumulation rejects negative values or int64 overflow. These shared checks apply to existing and newly created named-endpoint Jobs. Stage-specific consumed-bypass integration and production binding/activation composition remain unfinished; the helper does not enable normal Stage dispatch.


### Composed Stage planner dispatch boundary

`dispatchStagePlanner` now composes fresh attempt reads, one renewable Project admission Lease, reservation recovery/admission, one-shot bypass claiming, suspended Job construction/recovery, durable UID binding and one-time activation. Every admission callback verifies the retained Git input through the same planner-intent writer and repeats ancestry, policy, evidence, holds, capacity and financial checks against current Project identity/version. New reservation and bypass admission also require a currently bound, nondeleting workspace PVC. Creation goes through the configured endpoint admission boundary. Existing Jobs are read before construction; suspended recovery validates the retained token, credentials and full specification and checks the existing endpoint slot. An exact already-activated Job is observed without issuing a new token or repeating activation.

The credential-aware factory records the workspace PVC UID in Job annotations; reconstruction rejects a changed incarnation or unavailable PVC before activation. This is admission-time identity evidence, not a Kubernetes mount-by-UID mechanism or proof against later scheduling races.

The real API/Git fixture exercises bypass consumption under the Lease, a lost successful Job-create response, unavailable-workspace activation hold, same-UID recovery and mutation-free observation after activation with manager signing material unavailable. No Job controller, Pods or inference run. Normal Stage reconciliation remains preparation-only pending completion/output recovery and runtime qualification. Named-endpoint consumed-bypass support and full named-provider composition still require qualification before claiming those configurations work end to end.


### Missing Job after creation intent

The binder now enforces the existing sticky-dispatch contract even before Job UID acknowledgement: once `dispatchStartedAt` exists, an absent deterministic Job cannot authorize construction, credential renewal or another create. This covers a lost intent response, a failed create whose absence cannot prove its history, and a created Job removed before UID binding. Repeated checks preserve the receipt. An existing suspended Job after a lost successful create response remains recoverable and bindable. Missing-attempt terminal/unknown settlement still needs its completion recovery path; retrying the binder is intentionally insufficient.

### Dispatch commit unit and manager shutdown

Every binder lane (planner, outcome, Task executor, Task check) records `dispatchStartedAt` as its commit point: the execution store runs every check and the Project fence, then makes the status update the last step before Job Create. The update and the Create form one commit unit that a manager shutdown cannot split. Shutdown cancels every reconcile; cancellation is honored up to the commit update, so a cancelled reconcile that has not committed leaves the attempt unstarted. From the update on, each of the two requests ignores the cancellation for `DispatchCommitGrace` (3 s, `internal/stage/dispatch_commit.go`), so neither an in-flight update nor the Create that follows it is cut off. Only the Job readback after Create may fail; the next reconcile, in this manager or a replacement, binds the existing suspended Job. A Create that still fails (an API error, or the grace expiring) stays uncertain: the binder never rebuilds or recreates, and missing-Job recovery settles the attempt Unknown at the full reservation.

Invariant: no recovery settles an attempt Unknown while its commit unit may still run. Missing-Job recovery acquires the Project admission Lease the committing reconcile holds. A cancelled holder stops renewing but releases only after its work, Create included, returns. Until then a competitor can acquire the Lease only by expiry, at least a third of its 30 s duration after the holder's last renewal attempt. The commit unit's worst case after cancellation (2 × 3 s) stays below that remainder (`TestDispatchCommitUnitFitsInsideAdmissionLeaseRemainder`). The manager drains reconciles for 8 s (`GracefulShutdownTimeout`), longer than the commit unit and shorter than the Deployment's 10 s `terminationGracePeriodSeconds` (`TestManagerShutdownOptionsDrainDispatchCommit`). It keeps renewing leadership until the drain ends and does not release leadership on cancel, so a replacement leader starts only after the lease expires.

Rejected alternatives: re-creating after an uncertain Create breaks the never-recreate rule, and a lost success would then run the attempt twice. A fixed timeout on the commit requests also in normal operation would turn a slow API server into Unknown attempts that are not happening today. Detaching the whole intent, checks included, would keep pre-commit work running through shutdown. `LeaderElectionReleaseOnCancel` would speed up handover, but a drain that timed out would then hand leadership over while a reconcile still writes. Making the readback after Create uncancellable too gains nothing: the next reconcile binds the Job.


### Missing planner Job settlement

Normal Stage reconciliation now recovers a reserved attempt whose sticky dispatch-start receipt exists but whose deterministic Job is absent. Under the Project cleanup Lease, it fences the Stage and repeats direct Job absence and bounded Pod ownership checks. Live Pods or ambiguous owner identity block settlement; only absent or terminal matching Pods permit an Unknown terminal receipt. It retains the Stage and immutable attempt, charges at least the reserved estimate through the existing Project pending-usage/Stage acknowledgement protocol, releases the exact bypass claim, then releases the in-memory reservation. Interrupted writes recover from current durable state without another debit.

This recovery runs before current containing-plan or dispatch holds, so an old obligation does not depend on current credentials or desired graph. An existing Job is left to its separate completion path. Unknown without output is not plan acceptance or Stage success. Successful output capture, existing terminal Job recovery, explicit retry progression and runtime qualification remain required; normal new Stage dispatch remains gated.


### Durable planner terminal envelope

`PlannerOutputWriter` stores a canonical terminal envelope in a detached Git commit parented to the retained execution-input commit. One direct retained reference per Stage UID and execution ID makes changed output or usage a collision rather than a replacement. It checks transport owner/attempt, completion time, nonnegative and nonoverflowing usage, and a two-MiB output bound; mandatory caller checks own the original terminal Job and Lease authority. It does not move HEAD or publish a plan.

`ReadPlannerOutput` verifies the retained reference, pinned bytes, input lineage and transport identity. `RecoverPlannerOutput` discovers a committed receipt after an interrupted Stage status write without needing output bytes or surviving Job/Pod data. The existing manifest reader keeps its original Project byte limit; a shared private bounded blob reader supports the separate terminal-envelope ceiling. Canonical JSON normalizes embedded proposal whitespace while retaining its content. These APIs preserve evidence; proposal semantic validation, terminal-Job controller integration, status publication and settlement from this receipt remain required before complete successful-output recovery can be claimed.


### Retained output recovery precedes missing-Job fallback

Normal reconciliation now looks for a bound attempt's saved terminal envelope before interpreting a missing Job as unknown execution. Only an explicit initial retained-reference absence permits fallback; repository failures or errors after finding a receipt hold recovery. Consequently a bound attempt with an unavailable repository cannot be settled blindly as Unknown. Unbound attempts cannot have an output writer receipt and retain their separate absence recovery.

Under the Project cleanup Lease, output recovery fences protected Stage identity/version, verifies that the original Job is terminal or absent and matching Pods cannot still run, publishes the exact output reference plus Completed/Failed execution state and completion time, finishes pending usage, settles retained usage, releases the exact bypass claim and finally releases the reservation. Completed describes the planner execution, not Stage correctness or child-plan acceptance. The original Job's financial identity is validated when it remains present. Recovery works after a lost output-status response and later Job deletion.

The API fixture supplies a synthetic receipt, rejects settlement while the Job is active, marks the original Job terminal, injects loss after the terminal Stage write, deletes the Job and repeats normal reconciliation. Actual capture from runtime transport, complete semantic proposal validation/materialization and isolated runtime qualification remain required; this does not enable new Stage dispatch.


### Stage runtime output identity

The Python Stage planner now echoes the parsed input's task UID and attempt ID into full `out.json` and records a UTC completion timestamp. Success, invalid proposal, exhausted emission and generic failures reached after parsing the Stage input carry the same identity fields. Generic Stage failures receive an explicit `tool_failure` terminal reason when no more specific reason exists. Existing non-Stage callers keep their prior wire shape through optional writer fields and an empty identity mapping. Parse failures without a valid input still cannot invent execution identity, and pre-model failures preserve absent usage rather than fabricate zero cost.

Actual entrypoint tests invoke a deterministic agent substitute and check owner/attempt/time plus usage for both successful and rejected proposals and agent exceptions. They do not run inference or Pods. Bounded capture of full runtime output from the attempt-specific workspace path, absent/invalid-output fallback and end-to-end runtime qualification remain unfinished.


### Capture full runtime planner output

When no saved receipt exists, bound-attempt reconciliation now acquires the Project cleanup Lease and checks that the original Job is terminal or absent and matching Pods are stopped before reading full runtime output. The path is exactly `<workspace>/<project UID>/workspace/envelopes/<Stage UID>-<execution ID>/out.json`. A rooted reader rejects traversal, symlink directories/files, nonregular or oversized files, file-identity/size/time changes and omitted/null required transport or usage fields. Reads are bounded to two MiB. The decoded output retains existing owner/attempt/time/usage checks, and named-endpoint usage must match the retained input profile.

Capture commits the receipt through the existing immutable Git writer and immediately uses the same publication/settlement path. A missing runtime path permits missing-Job fallback after repository receipt absence was established; malformed data or an unavailable read holds recovery. Existing terminal Jobs without readable full output still require their conservative fallback path. The controller now watches owned Jobs for prompt completion updates.

The real API fixture writes a synthetic full runtime file at the exact attempt path, refuses capture while the Job is active, marks it terminal, interrupts the Stage status response, removes both runtime file and Job, then proves normal reconciliation settles captured usage once. This proves file/API/Git composition, not execution inside a deployed container; runtime qualification and proposal materialization remain unfinished.


### Terminal Job output fallback

Readable but invalid runtime content is now distinguished from filesystem access errors, unsafe paths and file-change races. Missing files and invalid transport/identity/time/usage fields can produce a conservative failed output only after revalidating the original terminal Job and stopped Pods. The synthetic receipt binds the same owner/attempt, contains an explicit invalid-output reason and uses the original Job's unknown-cost reservation/profile. Invalid terminal reasons or endpoint usage also take this path. A missing Job still uses its separate Unknown execution recovery. Unsafe filesystem/API failures remain holds.

Fallback receipts are persisted, published, acknowledged and settled through the same recovery sequence as valid runtime output. They cannot imply Stage success or publish a plan. Real API fixtures cover valid output at 37 cents and missing/invalid output at the 250-cent reservation, with interrupted status responses and removal of source file/Job before repeated reconciliation. Unknown usage remains explicit and is charged once. These are deterministic file/API fixtures; deployed-container qualification and proposal materialization remain unfinished.


### Late Job after Unknown publication

An already-published Unknown receipt without output bypasses output capture, including before settlement. Recovery preserves its state, output absence and finish time. If the original bound Job appears later, settlement requires its exact identity, terminal status, valid financial identity and stopped matching Pods. Active or replacement Jobs hold recovery. An unbound receipt cannot infer a later Job UID. A newly uncertain running attempt still requires Job absence before writing Unknown. These checks retain the cleanup Lease and shared accounting protocol; they do not permit redispatch.


### Planner plan publication transition

PlannerPlanStore publishes a validated binding to Stage spec.plan only for its completed, settled planner producer and exact target revision. Plan and manifest must share a commit and the execution/Stage producer identity, with fixed plan.md and manifest.json paths. Existing revisions cannot be replaced or rewound. The store requires a validator for retained evidence, immutable input, current policy/ancestry, complete proposal semantics and Project Lease ownership; it is not independently an authorization decision.

Publication uses direct reads, resource-version fencing, an optimistic patch and read-back. An explicit retry after an uncertain write recognizes the same binding without another patch, while still validating it. Status, approval and admission records remain preserved. This storage transition is not yet composed into normal controller reconciliation; complete semantic validation and child materialization remain required.


### Retained execution to plan composition

PlannerPlanPublication now reads and validates the saved planner input and output before deterministic artifact persistence and PlannerPlanStore publication. It checks the canonical execution ID, input path/owner/target revision, and current authored scope against the retained snapshot. Retry permits the same producer's already-published plan only for deterministic binding comparison; changed content still cannot replace the revision. Artifacts use the retained base commit and policy. Project and Stage reads are fenced throughout.

The coordinator requires current authorization and complete whole-batch semantic/graph validators from its caller. It does not create children, publish admission or enable normal controller execution. Fake-client tests now use actual Git input, output, plan and manifest objects, replacing the synthetic output provenance used in the earlier storage-only fixture. Controller composition, full validators and deployed-runtime qualification remain outstanding.


### Planner proposal graph preview

ValidatePlannerProposalGraph evaluates a complete decoded Task or Stage proposal before the parent plan is published. It requires the observed parent to be current in the authoritative Project graph, computes the same normalized manifest plan digest used by artifact persistence, and overlays the proposed parent revision in a private inventory copy. It constructs pending child shapes privately and applies the existing Project-wide dependency, containment-barrier and structural-limit validator. Unexpected children in the proposed revision are rejected. Hypothetical pending records and child UIDs never leave this validator.

This validates graph structure, not policy/capability validity, evidence, approval, active capacity or authority to rescope. Callers must still supply those checks and hold the Project Lease. The preview is not yet wired into normal controller plan publication. Focused cases cover Tasks, nested Stages, self/ancestor dependencies, absent targets, stale parents, fanout/depth limits and unexpected children.


### Proposal evidence source verification

Controller proposal evidence validation now collects and deduplicates references from parent acceptance criteria and no-work evidence, child Stage context, and supplied child-plan artifacts, manifests, acceptance criteria and no-work evidence. It uses the existing planner-context source rules: Project evidence must bind the initialized base commit, or accepted work on the run branch, without an execution ID. A Project-supplied plan may pin an earlier evidence commit in its own history if the identical path and content hash also verify at the initialized base. Stage evidence must match a current published plan binding and pass admitted-plan verification. Every accepted reference is read from Git with its exact content hash.

This verifies source and bytes, not the truth of acceptance/no-work claims or supplied-plan semantics. Those checks, capability validation and controller publication composition remain outstanding. The focused test exercises all seven reference locations against valid Project-base content and hash/commit/source/execution mutations. Positive published-Stage source composition is not newly qualified by that test.


### Embedded Stage proposal policy validation

Stage proposal decoding now validates embedded policy and concurrency values before invoking semantic admission. It applies the declared API enums, numeric/duration bounds, string lengths and array limits. Missing leaves remain inherited; explicit false, zero budgets/repairs, empty command/artifact arrays and an empty planning prompt retain their authored values. String lengths use Unicode code points to match API length constraints.

This closes the gap where nested proposal specs had not passed Kubernetes admission before artifact persistence. It validates legal values, not installed capabilities: supported planning strategies, candidate rails, verification/integration execution, and complete proposal semantics still require runtime validation. No generated API files changed.


### Embedded Task proposal settings

Task proposal decoding now rejects negative caps, invalid dev/verification/provider enums, negative verification counters, invalid tidepool width or reduce thresholds, and mismatched sibling override counts before semantic callbacks. Per-sibling vendor overrides receive the same checks as direct overrides. Existing optional scalar zero values keep the Task API's omitempty/default behavior; meaningful verification maxIterations zero remains serialized. The existing restriction to the task tidepool rung remains.

These checks mirror declared value/shape constraints rather than install runtime support. No fixed tidepool width ceiling is introduced: configured shape rails, provider/model resolution, verification execution and Stage tidepool materialization remain separate runtime checks. Valid defaults and group settings round-trip without changes.


### Task proposal configuration resolution

Controller proposal configuration checks now use resolveTaskProvider and ResolveTidepoolRails for Task children and per-sibling overrides. Resolved providers must have recognized vendors, models and consistent named-endpoint bindings. Vendor/model compatibility follows the existing explicit-model check. Group width is rejected when outside configured limits; Project and task-level overrides retain their existing precedence and no value is clamped. Planner-input provider validation and proposal checks share the same provider identity validator.

These are configuration checks only. They do not reserve endpoint slots, check credentials, enforce aggregate dispatch capacity, expand groups, or establish Stage Task runtime readiness. Production publication composition and runtime qualification remain required.


### Reconciliation publishes completed proposed plans

After successful output recovery and accounting, Stage reconciliation now acquires a fresh Project admission Lease and composes retained-input/output plan publication. Current ancestry, containing admission, holds, resolved policy, provider/image/base inputs, Project graph, proposal evidence and Task provider/shape configuration are rechecked. Proposal checks repeat before artifact retention and the optimistic plan patch. Authored scope comparison handles exact lost-response retries without confusing an already-published plan with changed planner input.

Usage settlement precedes this path: an invalid current Task provider can hold plan publication while accounting completes. Repairing the configuration permits publication from saved output. Plan publication is a proposal only; it creates no children, no pending/admitted revision seal, no approval and no accepted outcome. Production Stage admission remains disabled and the validating webhook still rejects new spec changes while disabled. The API fixture bypasses that production admission gate, so it proves controller/API/Git composition rather than deployed runtime enablement.

Child materialization must still validate supplied child-plan semantics, group expansion and aggregate capacity, credentials, runtime capabilities and acceptance before sealing or dispatch. These requirements are not satisfied by a published proposed plan.


### Pending Stage revision recording

After publishing a proposed plan, reconciliation now records its revision/digest, artifact, complete manifest, manifest hash, child mode and effective policy digest in status.pendingRevision under the same Project admission Lease. RevisionIntentStore requires current validation, direct reads, a resource-version fence, status write and read-back. Identical lost-response retries preserve the existing record without rewriting status. A different existing pending or admitted record requires explicit recovery/rescope; this store cannot silently replace it.

The record remains unsealed and has no admission timestamp. It grants neither approval nor child execution. Current controller checks repeat before the write, and supplied child-plan semantics, group expansion, capacity, runtime capabilities and exact child UID sealing still belong to the unfinished materialization/admission path.


### Reading pending child batches

ReadPendingPlanChildren reconstructs a complete dependency-free child batch from a matching unsealed pending record and pinned Git artifacts. It verifies policy digest, exact plan/manifest bindings, approval when required, plan content digest and explicit no-work/empty-batch consistency. Task prompts must exist as bounded regular UTF-8 files in the same commit. Dependencies remain authored references until the existing materializer resolves observed child UIDs. Any failure returns no partial batch and leaves the parent unchanged.

This is a read step, not materialization authority. The caller must hold the Project Lease, validate current ancestry, graph, capabilities and capacity, then use the child-write protocol and publish a UID seal separately. The new reader is not yet invoked by normal reconciliation; wiring the complete write/seal path remains required.


### Pending child creation in reconciliation

Normal Stage reconciliation now passes the pinned pending batch to PendingBatchMaterializer under the same Project admission Lease used for plan publication and pending intent. Parent UID/resource version, containing admission, policy, approval, immutable inputs, proposal evidence, graph and Task configuration are rechecked during the write protocol. The materializer creates or recovers exact children, resolves dependencies against observed UIDs, finalizes them and verifies the batch. The controller leaves the parent unsealed; this path grants no dispatch authority.

Tidepool Tasks and supplied child plans currently hold before any child creation because their expansion and recursive admission validation remain unfinished. Empty/no-work batches still require acceptance. Aggregate capacity, runtime capability and credentials qualification, complete Stage/dependency fault coverage, admission sealing, execution and production enablement remain required. The API/Git composition fixture uses the existing schema-only webhook bypass for generated Tasks; production Stage Task admission remains disabled.


### Multi-Task dependency recovery qualification

The controller API/Git fixture now publishes two Tasks, with the second depending on accepted evidence from the first. It injects lost responses after the first child creation and after the dependency update commits, then resumes normal reconciliation twice. Assertions pin both original child UIDs, the dependency target UID/kind and parent plan revision, exactly two creates, exactly one dependency update, once-only accounting and an unsealed parent. The Stage controller RBAC marker now explicitly includes Task update, which the dependency finalizer uses. This remains an envtest composition test with the explicit schema-only webhook bypass, not deployed runtime qualification. Nested Stage materialization, richer dependency/failure cases and final admission remain required.


### Current revision capacity enforcement

The complete proposed graph now checks maxActiveStages and maxActiveTasks after overlaying the entire batch. This counts observed pending children once, reserves missing children in the preview, includes containing Stages and excludes superseded historical membership. Empty/no-work graph previews also check the current inventory. The check repeats through normal proposal publication and materialization validation under the Project admission Lease. Lowering a limit holds new admission without deleting existing children.

Until the Stage terminal disposition protocol is implemented, current revision members retain capacity; planner completion, failure conditions and deletion requests do not reclaim slots. Future terminal reclamation must be tied to verified disposition and settlement. Group/auxiliary expansion remains unfinished and must account for every expanded active member before admission. Capacity checking alone does not authorize a seal, acceptance or dispatch.


### Nested Stage materialization qualification

The normal reconciliation API/Git fixture now covers a Stage manifest with two unplanned child Stages. One child pins planning to its sibling's first plan and execution to that sibling's accepted outcome. Lost committed plan, child-create and dependency-update responses recover the original child UIDs with one dependency update and once-only accounting. The fixture runs at a three-Stage limit, including the parent.

Reconciling each pending child leaves ContainingAdmissionReady false and PlannerExecution absent; no additional planner Job is created while the parent's revision is unsealed. This proves the pre-admission planning hold and persisted dependency bindings, not dependency execution or accepted outcomes. Fixtures retain the explicit schema-only webhook bypass. Supplied child plans, final sealing, enabled runtime and deployed qualification remain required.


### Gated planner dispatch in normal reconciliation

Stage reconciliation now routes requested/live planner attempts to the existing reservation, credential, suspended-Job creation, UID binding and activation coordinator when PlannerDispatchEnabled is explicitly enabled. The production manager leaves this internal runtime gate false pending qualification; it now supplies the configured shared workspace PVC name. New intents are still prepared through containing-admission validation before this route can dispatch them.

Already captured or terminal attempts bypass dispatch. A started attempt whose Job is absent, terminal or deleting falls through to existing output/missing-Job recovery; dispatch readiness cannot suppress that accounting path. API failures during Job inspection return an error. Live dispatch repeats the coordinator's existing Lease, input, budget, endpoint, credential, Job-spec and workspace checks. The API/Git fixture now drives dispatch through Reconcile, including unavailable recovery dependencies, lost Job-create response, lost workspace readiness, activation and read-only recovery without signing-key reconstruction.

This connects controller behavior but does not enable production admission or claim real Pod/provider qualification. Stage Task execution, child sealing, acceptance, auxiliary/group behavior and isolated deployed qualification remain required.


### Planning capability hold classification

Planning preparation validates the resolved policy before checking runtime support. The current single-planner implementation reports unsupported generate/filter or tournament requests as PlannerIntentReady=False with reason CapabilityUnavailable. The error remains a planning hold, so reconciliation records the condition and requeues without creating intent or a Job. It never substitutes single planning. Explicit planning disablement remains a separate supplied-plan requirement, and an explicit local single strategy can override an inherited strategy using normal leaf precedence.

This classifies the existing runtime limitation; it does not implement auxiliary planning, verification, integration or their complete admission capability checks. The API fixture verifies the condition on a sealed root inheriting Project planning policy.


### Binding and activation response-loss qualification

The controller API/Git fixture now loses a response after the planner Job UID binding commits to Stage status, verifies that the Job remains suspended, then resumes through normal reconciliation. It separately loses the response after the Job activation patch commits, verifies suspension is false and the activation annotation binds the original Job UID, and resumes again. The recovered Job resource version remains unchanged, proving that the activation retry is observational. Existing assertions retain one Job create, stable execution identity, no signing-key reconstruction on active recovery and once-only usage settlement.

This covers the persistence boundaries between creation, binding and activation; it does not claim real Pod/provider execution or enable production dispatch.


### Task containing-admission verification

VerifyTaskContainingAdmission adds the missing sealed-membership observation for Stage-owned Tasks. It verifies Task ancestry and every containing Stage seal, requires the immediate parent's matching admitted revision and effective policy digest, reads pinned plan/manifest and prompt content, recomputes the Task manifest digest and complete child UID seal, and checks every sibling's authored material and resolved dependencies. Current Task, ancestor and sibling identities/resource versions are fenced after reads.

Expected child content is reconstructed from a private parent copy with admission removed; the observed parent is never reopened or mutated. Canonical content comparison respects API omission of empty collections, while dependency comparison uses the resolver's canonical representation.

This helper is an observation, not dispatch authority. It is not yet connected to the Task controller, which still holds Stage-owned Tasks. Approval, prerequisite evidence, holds, runtime capabilities, budget/concurrency reservations and Task execution remain separate required work.


### Task reconciliation observes containing admission

Stage-owned Task reconciliation now uses VerifyTaskContainingAdmission to set ContainingAdmissionReady from authoritative API reads and pinned Git content. The manager supplies StageWorkspaceRoot and the existing uncached CompletionReader. Missing configuration or invalid evidence records an unverified condition; it cannot become a successful observation using a cached fallback. Status uses an optimistic resource-version patch and unchanged observations do not rewrite it. StageReady remains false with StageRuntimeUnavailable, and the Task never enters legacy Plan ownership or dispatch.

The API/Git fixture exercises an unsealed batch, explicitly seeds the complete admission seal for observer qualification, observes both Tasks as containing-admission verified, repeats without a status write, then changes one sibling and observes invalidation on the other. It asserts no Task Jobs or execution phase. This fixture seed does not implement the production seal writer or Task executor.

### Current ancestor approval before planning (2026-09-22)

Planner preparation and its existing reservation/dispatch input rechecks now require current approvals for every containing Stage whose effective approval policy is required. Each ancestor uses its own policy prefix; a descendant automatic override cannot waive an ancestor requirement. Matching includes revision, plan digest, artifact hash, immutable identities and effective policy digest. Existing authoritative ancestry resource-version fences remain in force. The local Stage is excluded while planning its proposal; its approval gates child admission after the plan exists.

CheckRequiredApprovals is a read-only snapshot check, not dispatch authority. The subsequent integration below adds Task approval observation and publication-time ancestor checks. Approval CLI workflows and production enablement remain unfinished. Task containing-seal observation still does not attest approval.

### Task approval observation and publication rechecks (2026-09-22)

Task reconciliation now reports ContainingApprovalReady separately from ContainingAdmissionReady. VerifyTaskRequiredApprovals reads current membership and ancestry, evaluates every containing Stage at its own effective policy prefix, and fences Task, Project and Stage identities/resource versions before reporting success. Required approval must match current revision, plan, artifact and policy. Automatic policy ignores historical approval records. Missing authoritative reader or failed validation yields an unverified condition. These observations grant no execution authority; StageReady remains false.

Recovered plan publication now checks required containing approvals alongside seals and holds. The local proposal remains excluded from this ancestor check so it can be published before its own approval; pending child materialization retains its existing local approval gate. The publication callback repeats during intent recording and materialization, under the Project admission Lease, with existing resource-version fences.

The API/Git fixture changes the parent to required approval, observes missing approval, records matching approval, makes its revision stale, then restores automatic policy. Approval can become valid while admission remains invalid after policy drift. No Task execution phase or Job is produced. Production Stage sealing still requires a controller recovery path for already-admitted revisions before the existing publisher can be connected safely.

### Read-only recovery of materialized revisions (2026-09-22)

VerifyStageMaterialization reconstructs the complete pinned proposal on a private parent copy, validates current approval and containing admission, checks actual child content and resolved dependencies, recomputes the UID seal, and fences the authoritative read set. It supports nonempty pending or admitted Task/Stage batches. Pending/admitted parent records and spec must match current API content; canonical serialization handles API timestamp normalization. Missing, unexpected, replaced or drifted children fail verification. An admitted child Stage can acquire its own plan when none was supplied by the parent; this does not change parent-authored material. The same change before admission fails verification.

Normal completed-planner reconciliation now recognizes an already-admitted parent and uses this read-only path under the Project Lease. It preserves the original admission record and avoids entering pending child mutation guards. The API/Git fixture still explicitly seeds its seal, then proves an unchanged parent resource version on recovery and rejection after sibling drift. Normal seal publication is not yet connected. No-work acceptance, supplied-plan evolution, capability/capacity admission and dispatch authority remain separate obligations.

### Normal controller admission seal publication (2026-09-22)

After complete child materialization, normal Stage reconciliation now recomputes the seal and publishes admittedRevision through AdmissionPublisher under the same Project Lease. Publication repeats the existing current-parent, approval, policy, graph, capacity, proposal configuration, evidence and hold checks, independently verifies the complete pinned batch and exact child resource versions, and resolves policy from authoritative ancestry. The publisher preserves pending intent and atomically records the seal and admission timestamp. Recovery of a committed seal uses the read-only admitted path introduced above.

The Task and nested Stage API/Git fixtures now obtain their seals from normal reconciliation. A committed admission status write deliberately returns an error; retries preserve the exact record and timestamp and perform only one seal write. The existing plan, child creation and dependency response-loss checks remain, as do single accounting settlement and no duplicate Job creation. Pending children remain unverified before sealing; Task observers recognize the resulting seal afterward. Nested child admission is verified without enabling their execution in this fixture.

Production Stage admission and planner-dispatch gates remain disabled. This seals the currently supported nonempty basic Task and unsupplied Stage batches. No-work acceptance, supplied child plans, group/auxiliary expansion, Task execution and deployed runtime qualification remain required for adoption. A valid seal is not accepted outcome or dispatch authority.

### Explicit no-work admission (2026-09-22)

An explicitly empty pinned manifest now follows normal seal publication without invoking child creation or dependency finalization. ReadPendingPlanChildren still requires the empty manifest to match a declared noWork reason and evidence, valid acceptance criteria, approval and plan digest. The existing publication callback validates referenced source identities and Git bytes before proposal/pending/seal writes. The materialization verifier accepts the empty read set only after those pinned proposal checks and still rejects unexpected current children through the inventory graph and manifest checks.

Admission does not establish acceptance. Ready and AcceptanceReady do not become true from no-work admission. Acceptance verification remains required by the contract and is not yet implemented. Valid no-work recovery preserves the original seal and resource version; invalid evidence leaves the proposal unpublished while accounting can settle. Production runtime gates remain disabled.

### Immutable Stage Task input construction (2026-09-23)

NewTaskInput constructs a credential-free versioned execution snapshot from authoritative Task/ancestry reads and the admitted Git manifest. It verifies complete Task batch admission and current required approvals, reads bounded regular UTF-8 prompt bytes from the parent manifest commit, and fences Task/Project/Stage versions before returning. The snapshot binds Task identity and authored spec, parent plan and admission record, prompt hash/source/commit/path, observed Project base/branch, resolved policy, provider, digest-pinned image and finite positive caps. Returned data is detached from caller-owned maps and objects.

DecodeTaskInput rejects unknown or duplicate fields, trailing JSON, invalid encoding/size, malformed bindings, prompt hash/commit changes, stale admission/revision/policy, mutable image tags and invalid caps. Prompt limits count bytes as well as characters. Pending-plan prompt validation shares the same bounded Git reader. A decoded snapshot only establishes internal consistency, not current authority.

This constructor is not yet connected to durable Task attempts or dispatch. Accepted-prerequisite evidence, integration base selection, current holds, runtime capabilities, financial admission and immutable attempt publication remain required before execution. The observed Project base is recorded data, not a claim that dependency integration has selected an executable base. Production gates remain disabled.

### Durable Task input artifacts (2026-09-23)

TaskInputWriter retains canonical task-input.json in a deterministic Git commit whose single parent is the recorded base commit. A Task-UID-derived reference under refs/tide/task-inputs keeps the snapshot reachable without moving the work branch. Publication requires an observed Task identity/version, exact current authored spec and a mandatory caller callback for current inputs, execution gates and Project ownership. The callback runs before object storage, immediately before reference retention and after read-back. It receives detached data so callback mutation cannot change persisted bytes.

ReadTaskInputArtifact verifies blob digest, strict snapshot shape, Task owner, fixed artifact path and base lineage. Interruption after retention returns no artifact result, but an explicit retry can recover the same retained commit. A retained artifact alone creates no attempt status or Job. Current approval, prerequisites, integration base, policy/capabilities and budget authority must still be rechecked before dispatch. Durable Task attempt status and normal-controller integration remain unfinished.

### Durable Stage-owned Task executor attempts (2026-09-23)

Task status now has one optional stageExecution record with deterministic executor/Job identity, immutable owning Stage membership, retained input reference, attempt number, request time, reservation/dispatch receipts, observed Job UID, terminal output/time and settlement acknowledgement. It uses the shared reservation value type and the same receipt/transition validation rules as planner executions, with Task-specific owner, input-path and deterministic-identity checks. Running requires reservation and dispatch receipts. Completed execution requires terminal output, but is not accepted outcome.

CRD CEL rules bind the record to Task.spec.stageRef field by field, forbid erasure and rewinds, preserve same-attempt inputs and receipts, and require a settled terminal predecessor before a consecutive replacement. TaskExecutionStore uses authoritative reads, optimistic status updates, mandatory transition checks and read-back. Lost responses are surfaced; explicit same-record retries recover without another write. Callback arguments are detached copies.

TaskIntentWriter composes retained input with the Requested record. It verifies existing attempts against saved input on retry and preserves their original request time even when the caller provides a newer timestamp. It creates no reservation or Job. The API/Git fixture uses normally materialized Tasks and controller-published containing seals, then directly drives this writer under a Project Lease. Normal Task reconciliation does not yet prepare or dispatch these attempts. Execution gates, job provenance, accounting integration and production runtime qualification remain unfinished.

### Stage-owned Task reservation reconstruction (2026-09-23)

Startup reservation recovery and live Stage planner headroom now include durable Task executor receipts, including deleting Tasks and unknown or terminal attempts awaiting settlement. Recovery validates exclusive Stage membership, receipt owner, positive estimate, reservation time, accounting finalizer and original Stage-mode Project identity. It does not require current parent membership: superseded work still owes settlement. A missing Job does not remove the obligation.

Task scans use 128-record pages, a 4096-record ceiling, snapshot-version checks and repeated-token rejection. Startup errors preserve the old reservation snapshot and keep recovery closed. Receipts are keyed by execution identity and classified using existing leaf-executor eligibility. This classification alone does not implement Stage subtree envelope enforcement: the legacy UID-based subtree read remains separate.

The `tideproject.k8s/stage-task-accounting` finalizer is required before a future Task reservation writer publishes a receipt. Normal Task reservation admission, finalizer installation/removal, executor Job provenance, settlement and controller dispatch are still unfinished. Production creation/dispatch gates remain disabled.

Before enabling Task reservation writes, Project deletion must also enumerate and wait for Stage-owned Tasks: `reconcileStageProjectDeletion` currently only enumerates Stages. A Task accounting finalizer alone cannot preserve the Project tally after its Stage parent has disappeared. This dependency remains open.

### Project deletion retains Stage-owned Tasks (2026-09-23)

Project cleanup now reads bounded Stage and Task inventories and validates all matching ownership before requesting child deletion. Tasks are selected by original Project UID regardless of whether their parent Stage still exists. Unsettled Task reservations require the Stage Task accounting finalizer; inconsistent ownership, missing protection, failed reads or incomplete inventories keep Project cleanup closed. Other Project UIDs are ignored.

Deletion requests carry observed UID/resourceVersion preconditions. Already-deleting children are left to their cleanup controllers, and a lost delete response recovers through authoritative re-reading. Any observed child keeps the Project accounting finalizer in place for another reconciliation. This closes the Task discovery gap identified above. Task settlement and finalizer release themselves remain unfinished; the new regression emulates completed child cleanup explicitly and does not claim end-to-end settlement.

### Stage Task Job obligation identity (2026-09-23)

Accounting recognizes the deterministic `tide-stage-task-<40 lowercase hex>` Job name with a Task controller owner and executor role. Classification requires the original Stage-mode Project, immutable Task membership, matching execution/attempt/Job identity, reservation estimate, dispatch-start receipt and Task accounting protection. It uses the same durable obligation as receipt-only recovery, so a retained Job and its Task receipt count once. A Job observed before its UID binding is recorded still consumes the prepared reservation.

Job deletion does not erase unsettled Task obligations. A settled source requires a terminal Job before its reservation disappears, and retained Job acknowledgements remain readable after source removal. These are accounting reads only: fixtures supply terminal/settled receipts and acknowledgement annotations. Production Task Job construction, full execution provenance, settlement writes, protection release and dispatch remain unfinished.

### Recoverable Stage Task settlement (2026-09-23)

Stage-owned Tasks now use the existing executor usage transaction with their durable StageExecution identity. Settlement requires exclusive Stage ownership, original Project identity, a protected terminal reserved receipt and the current execution snapshot. It records the Project charge and pending transaction, acknowledges StageExecution.Settled with cumulative Task cost, retains validated terminal Job acknowledgements, then clears the transaction. Legacy executor markers are not used for these attempts.

Unknown execution state forces unknown-cost accounting at least equal to the reservation. Negative usage, token/Project tally overflow and Task cumulative-cost overflow are rejected. Pending recovery binds the same execution ID and cannot acknowledge a replacement attempt. Lost responses at all six status-write boundaries and at Job acknowledgement recover through the existing transaction without another charge.

This implements settlement storage, not the normal controller completion path. Callers must still establish authentic output/usage and that original Jobs/Pods have stopped, hold the Project admission Lease, and manage reservation release and finalizer removal. Full Task dispatch, output capture and cleanup integration remain unfinished.

### Stage Task deletion coordination (2026-09-23)

Normal Task reconciliation now routes deleting Stage-owned Tasks to accounting cleanup before the legacy deletion path. Protected reservations acquire the renewable Project cleanup Lease, including when the Project is deleting. Cleanup reads bounded owned Job/Pod inventories, validates obligations against original receipts, records a recovered Job UID when necessary, cancels the original active Job with UID/resourceVersion preconditions, and waits for its nonterminal Pods. Missing Jobs never erase reservations.

After execution stops, unstarted attempts become Failed and settle zero known cost; started or otherwise unknown attempts settle conservatively through the Project transaction. The controller finishes pending usage, releases the execution reservation after acknowledgement and removes accounting protection only after a fresh identity/version check. Other finalizers remain intact, apart from the obsolete legacy Task cleanup finalizer if present.

Fake-client normal Project/Task reconciliation tests show the Project tally survives Job cancellation and active Pods, then records the conservative charge before Task and Project removal. Receipt-only, prepared, unstarted and Lease-contention cases also pass. Real API/Kind deletion qualification and normal Task admission/dispatch/completion remain unfinished.

### Task cleanup API qualification (2026-09-23)

Envtest now exercises normal Project/Task deletion reconciliation with real CRD schemas, status subresources, resource versions and Project Leases for three cases: unstarted reservation, started attempt without a Job, and an attempt with an original nonterminal Pod. Each case injects an error after the Project charge is persisted. The reservation remains held while that transaction is pending; a cleanup retry finishes acknowledgement and protection removal with exactly one charged transaction. Unstarted cleanup records zero cost, while started unknown cleanup retains the 250-cent estimate.

The Pod case creates API objects without running a workload: it verifies cleanup waits before charging and explicitly removes the remaining fixture Pod before retrying. Schema-only admission labels and fixture-authored Task intents/reservations are deliberate. This proves cleanup API behavior, not normal Task reservation admission, real Pod termination or isolated Kind execution. Those runtime qualifications remain open.

### Stage Task financial admission storage (2026-09-23)

StageTaskReservationAdmission now persists positive estimates for prepared Requested attempts before any Job exists. It requires observed Task identity/version, immutable membership, active Task/Project accounting protection, recovered reservation state, no pending Project usage and a mandatory caller gate callback. Project headroom includes authoritative Jobs, Stage receipts, Task receipts and conservative local reservations through a shared projection used by planner admission as well.

The callback receives detached snapshots and owns the renewable Project Lease plus fresh input, acceptance/prerequisite, policy, capability, hold, concurrency and ancestor executor-envelope checks. Project bypass applies only to Project headroom; it does not waive those caller gates. A durable existing receipt recovers its original amount/timestamp and lane after response loss or local memory loss. Recovery of that receipt is not new dispatch authority.

The API cleanup fixture now obtains its reservation through this writer under a Project Lease. Its callback checks the Lease only because this remains storage/cleanup qualification with fixture-authored input; it does not establish production execution admission. Normal Task controller preparation/dispatch and complete ancestor budget enforcement remain unfinished.

### Ancestor Task executor capacity observation (2026-09-23)

VerifyTaskExecutorCapacity reads Task ancestry and the bounded Project inventory, verifies current candidate graph membership, and checks each ancestor Stage executor ceiling. It counts Requested/Running attempts and terminal attempts awaiting settlement across the retained original containment chain, including historical and deleting Tasks. Settled attempts release occupancy; current revision selection alone cannot retire old running work. The candidate's existing occupied attempt counts once; a candidate without occupancy adds one prospective slot. Independent roots do not consume one another's local limits. Missing/cyclic/excessive historical ancestry fails closed.

Successful observations fence every Stage and Task inventory version and the candidate/Project ancestry. Normal Task reconciliation publishes ExecutorCapacityReady separately from containing admission and approval. StageReady remains false. This observation neither reserves a worker nor authorizes dispatch: a future intent/dispatch caller must repeat it while holding the Project admission Lease, along with global worker, budget and other gates.

Pure tests cover nested ceilings, historical unknown work, settlement, independent roots and invalid occupancy/ancestry. The API fixture verifies a one-slot ceiling accepts the already-requested child without double counting, holds its sibling, and rejects an injected changed sibling read before restoring observations. Zero was initially used in the fixture and correctly rejected by the CRD minimum of one; the fixture was corrected without changing schema.

### Inherited Task execution holds (2026-09-23)

See "Provider billing halt" below for what sets `BillingHalt`. VerifyTaskExecutionHolds reads the Project, all containing Stages and the authoritative Task status. BillingHalt, VerifyHalt, RescopeHold and Culled conditions block when True or Unknown; an older observed generation does not implicitly resume a hold. An explicit False (or absent condition) clears that condition. Project/Task VerifyHalted phase also blocks. Successful reads fence the complete ancestry before returning.

Normal Task reconciliation publishes ExecutionHoldsClear with the blocking scope and condition, separately from containing admission, approval and capacity. Task status supplied by a caller cannot hide a stored hold, even if it carries the current UID/resourceVersion. This checker does not mutate holds or implement operator resume. It does not check budget headroom, import completion, capabilities or accepted prerequisites; dispatch must recheck all gates under the Project Lease.

Unit coverage checks four hold types across Project, four Stage depths and Task, with active, unknown and clear statuses, plus forged caller status and halted verification phase. The normal API fixture toggles Project billing, parent verification and Task cull holds, observes the blocker, restores source conditions and verifies a clear observation. StageReady remains false.

### Reserved Task Project headroom (2026-09-23)

StageTaskReservationAdmission.CheckReservedHeadroom validates the existing active Task reservation against current Project accounting without adding a second estimate or rewriting the receipt. It requires recovered accounting, current protected Task/Project identities and versions, no pending usage transaction, and a Requested/Running unsettled receipt. The bounded Project projection merges durable Task/Stage receipts and Jobs with process-local reservations, counts matching evidence once and retains the larger local amount conservatively.

The check rejects invalid or overflowing totals and insufficient Project headroom, then fences the Task and Project again. Project budget bypass waives only the Project headroom limit; it cannot waive missing receipts, stale identity, recovery, pending settlement or overflow. Checking consumes no bypass. The caller must hold the Project Lease and separately enforce every ancestor executor envelope, prerequisites and all other execution gates. Normal Task dispatch remains unfinished.

The cleanup API fixture performs this check after reserving under the Lease, lowers the Project cap to the committed reservation to observe denial, restores the cap and verifies headroom again before its existing interrupted-cleanup cases. This qualifies the financial check with real CRDs/status writes; it does not qualify executor Job dispatch.

### Reservation projection executor coverage (2026-09-23)

The shared Project reservation projection preserves executor-lane classification when merging local reservations. A validated durable obligation determines coverage even when the local entry is unclassified or stale; local-only reservations retain their recorded lane. Amounts still use the conservative maximum and all-role Project totals are unchanged. This prevents planner and auxiliary Task reservations from being relabeled as leaf executor spend, while a stale auxiliary-memory marker cannot exclude a durable leaf executor.

This fixes the projection used by planner/Task financial admission and reserved-headroom checks. It does not complete ancestor executor-envelope enforcement. Current subtree settled-spend derivation depends on retained Task cost records; historical attribution after removal, attempt-key mapping and complete Stage containment accounting remain necessary before that enforcement can authorize dispatch.

### Immutable Task execution envelope (2026-09-23)

TaskInput.Envelope derives credential-free executor transport from the saved input and validates its exact content hash and deterministic execution receipt. Changed owner, parent membership, attempt, Job name or input digest is rejected. The result carries the retained plain-text prompt inline with no mutable PromptPath, exact attempt/loop identity, owned provider maps and path slices, declared outputs, dependency names, branch, caps, shared context and optional fixture behavior. Signed credentials remain a trusted Job-admission responsibility.

Auxiliary rung, Tidepool and dispatch-override shapes are rejected until their transport is implemented rather than flattened into ordinary executors. Envelope construction grants no execution authority. Input.BaseCommit must still bind an isolated checkout in the Job builder; current executor checkout/worktree plumbing needs attempt-specific integration. Accepted prerequisite base selection, credential/workspace provenance, full Task Job creation/activation and completion remain unfinished. The real API storage fixture derives this envelope after recovering the original execution receipt; it does not run a Pod.

### Writable Task attempt checkout (2026-09-23)

AddTaskAttemptWorktree and tide-push --mode=task-attempt-checkout create a writable branch named tide/wt-<execution-ID> at an exact saved commit, under worktrees/<execution-ID>. The execution ID must match the Stage Task identity format; the base must be a full lowercase commit SHA present in the original bare repository. Neither a moving branch name nor a path-like identity is accepted.

Retries accept only a clean checkout in that same repository, on the original attempt branch and still at the initial base. They never reset, clean, repoint or adopt another checkout. Changed HEAD, dirty/untracked/ignored contents, detached HEAD, another repository or symlinked checkout paths fail closed; authored work remains intact. Distinct attempts get distinct branches and worktrees. This command is init-time preparation, not restart/resume of already-authored work.

Task Job construction must still wire this mode, the saved base commit and attempt-specific envelope/runtime paths consistently, and qualify the chosen executor image. Credential/workspace provenance, Job binding/activation, accepted prerequisites and complete financial admission remain unfinished. No production Task Job invokes this checkout yet.

### Stage Task Job transport paths (2026-09-23)

The checked Pod Job builder now recognizes Stage Task executor receipts and validates Task owner/parent, attempt, deterministic-name format, Job name and envelope identity. It requires an exact checkout commit, writable executor mode, an available checkout image and no seat suffix. The inline prompt and signed-token value must agree with the supplied envelope; this transport check does not independently establish token validity or saved-input provenance.

Job names, envelope directories and runtime worktree directories use the execution ID. Task UID labels and TIDE_TASK_UID retain the controlling Task identity for credentials and accounting. The checkout init invokes tide-push task-attempt-checkout with that execution ID and pinned commit. The subagent receives explicit envelope/worktree paths. Checked Stage Task Jobs start suspended and require later binding/admission before activation. Legacy executors and Stage planner checkout behavior remain covered by the package tests.

This is low-level Job construction, not normal Task reconciliation. The controller still must derive these options from retained TaskInput, bind all caps/configuration, validate the full Job specification, credentials and PVC identity, persist dispatch-start/Job-UID receipts and implement activation/completion recovery. Real image/Pod runtime qualification, prerequisite integration-base selection and complete ancestor budgets remain unfinished.

### Controller construction of reserved Task Jobs (2026-09-23)

TaskReconciler now has a suspended Job constructor that binds the retained TaskInput to the full current Task spec, original Stage-mode Project, active Task/Project accounting protection and an unbound Requested positive reservation. It rejects settled/bound attempts, unsupported runtime cap sizes and unqualified MCP/memory configuration. The input envelope validates the saved content hash and deterministic execution identity.

The constructor applies resolved input caps to an owned Task transport copy, preserving the authored Task, and builds with the pinned image/base commit, durable estimate and execution-specific paths. Endpoint estimation may not increase the recorded reservation. Task owner references and explicit Job defaults are applied. Tokens bind the original Task UID and include the full runtime deadline plus bounded activation time; the retained-token helper checks exact envelope contents, deadline, authenticated validity and subagent credential environment without renewal.

The real API/Git storage fixture supplies a retained input/receipt, then copies accounting protection and a reservation into construction-only objects. It checks suspended Job identity, owner, caps, prompt, token and caller immutability, plus invalid input/protection/receipt/runtime and token mutations. No Job is submitted by this fixture. Normal financial admission, credential Secret/PVC provenance, full Job-spec verification, dispatch-start persistence, Job UID binding, activation and completion remain unfinished.

### Task credential and workspace binding (2026-09-23)

Stage planner and Task executor construction now share jobExecutionAuthority, which uses their authoritative readers and configured signing key. Existing Stage credential wire names and validation remain unchanged. Task construction reads bounded signing/provider/endpoint Secret identities, verifies manager signing authority, records UID/resourceVersion receipts, signs the owner/execution/provider-value binding and requires proxy startup verification. Secret values are never stored in Job receipts or errors. A bound active PVC UID is recorded separately.

Task retained-Job checks re-read credentials, validate startup binding/source identities and compare the current bound PVC incarnation with the recorded UID. Rotation, changed ownership or replacement requires recovery instead of silently rebinding the existing Job. Complete Job-spec comparison remains necessary to bind actual Pod contents and volume selection; these helpers alone do not authorize activation.

The construction fixture combines real API/Git Task input with fake credential/PVC reads and tests unchanged authority, provider rotation, owner-label mismatch and replacement PVC identity. Existing Stage credential regressions exercise the shared implementation. Normal Task admission, full retained-Job verification, binding/activation and real Pod qualification remain unfinished.

### Retained Task Job specification verification (2026-09-23)

checkStageTaskJobSpec reconstructs the suspended Job from the verified input/current configuration and the Job's original signed token. It revalidates credential and PVC identities, checks an already-bound Job UID, and compares exact owner references, labels, annotations and the complete Job/Pod specification. Normalization removes only verified API-generated selector/Pod identity labels, preserving every other field for comparison. The check performs no API writes, credential renewal or mutation of the observed Job.

The construction fixture now submits a suspended Job to the real envtest API and verifies the server-defaulted result. Credential/PVC reads still use a fake authority reader; no Pod runs. Fourteen altered transport/metadata cases fail, as does a mismatched bound Job UID. The existing no-Task-Job assertion caught default fixture deletion leaving the Job behind in envtest without a garbage collector; explicit background deletion removes the suspended fixture before subsequent checks.

This comparison qualifies suspended pre-activation transport, not activation or normal Task admission. The caller must hold the Project Lease, verify saved input/current gates and fence Task/Project/Job versions. Dispatch-start persistence, Job binding/activation, completion, prerequisite base selection and complete ancestor budgets remain unfinished.

### Declared Task cull hold (2026-09-23)

Task execution hold observation now rejects an authoritative non-nil spec.culled marker immediately, even before the Culled condition is written or while that condition remains False. It reads the marker from the current Task, preserving UID/resourceVersion validation and the successful-observation ancestry fences. A caller copy cannot hide the marker by omitting spec or status data.

This closes the intent-to-status interval in hold admission. It does not perform cull cancellation, settlement or acceptance, and normal Stage Task dispatch remains unfinished. The regression covers absent, False and True conditions and caller omission against fake-client authoritative reads.

### Current retained Task input verification (2026-09-23)

VerifyCurrentTaskInput reads the exact current Task incarnation/version and execution receipt, validates deterministic execution identity, and recovers the retained Git input with content/owner/base-lineage checks. It reconstructs fresh input using current containing admission, approvals, prompt, policy and Project Git base, plus independently supplied current provider/image/caps. Canonical comparison rejects drift. Successful reconstruction includes existing Task/ancestry version fences. Verification performs no status or Git writes and returns detached retained input.

Runtime arguments must be resolved from current configuration by the caller; passing saved values cannot establish configuration freshness. Holds, capacity, financial admission, accepted prerequisite integration and renewable Project ownership remain separate obligations. The API fixture covers retained identity, provider/image/cap drift, forged receipt/version, and changed/restored Project Git base. No Task Pod executes and normal dispatch remains unfinished.

### Task runtime resolution and admission composition (2026-09-23)

Stage Task runtime resolution now uses the existing Project/chart provider and image precedence, validates coherent vendor/model authority and a digest-pinned image, and rejects unqualified auxiliary/override shapes. Optional zero or absent caps resolve to the existing executor wall-clock floor (1200 seconds), 20 iterations, 1,000,000 input tokens and 131,072 output tokens. Explicit positive values are preserved; negative values fail. This gives Stage Tasks finite retained limits without rewriting their authored specs. Legacy Task resolution is unchanged.

The controller's verifyStageTaskDispatchInput composes runtime resolution, retained-input comparison, ancestry approvals/admission, execution holds and ancestor executor capacity under the caller's renewable Project Lease. It requires the original Project UID/version and fences the observed Task/Project/Stages before returning. The runtime parameters come from current Project/chart configuration, never from the retained snapshot.

This is a read-only admission component. It does not reserve funds, select accepted prerequisite integration bases, enforce global worker limits, create/bind/activate Jobs or complete Tasks. Normal Task dispatch and production enablement remain unfinished. The API fixture exercises successful composition, missing Lease, stale Project version, a durable billing hold and recovery; the saved input fixture now uses resolved runtime settings.

### Project-bound admission Lease verification (2026-09-23)

AdmissionLease.CheckProject now requires the exact namespace, Project name and immutable UID associated with the live acquisition. It then checks the existing Lease incarnation, holder, acquisition generation and expiry. Project resourceVersion is deliberately not a Lease identity: object-version and active/deleting-state fences remain the action's responsibility.

Task dispatch-input and Stage planner reservation/input verification call this stronger check at their entry and final boundaries (including planner revalidation callbacks). A live Lease belonging to another Project can no longer satisfy these gates. The API regression first demonstrated acceptance of another Project's live acquisition and now rejects it. Its second Project uses the existing schema-only fixture label, leaving production admission disabled.

This closes the cross-Project serialization boundary; it does not complete Task financial, prerequisite, worker-capacity, Job lifecycle or runtime qualification work.

### Suspended Task Job binding (2026-09-23)

stageTaskJobBinder now persists dispatch-start intent before creating a suspended Job, reads the observed original Job UID and records Running/JobUID through TaskExecutionStore. Running here is the durable bound-attempt state; the Job remains suspended and no execution or completion is implied. Binding requires a canonical current attempt, exact parent receipt, Task/Project accounting protection, original Project identity, no pending Project usage and one matching financial obligation. Owner, attempt, estimate and execution-name labels must match.

All build/create/check dependencies are mandatory. The caller supplies renewable Project ownership, current input/full Job/credential/PVC verification, holds, capacity, financial and prerequisite gates; creation must use endpoint admission. Callbacks receive detached objects. Project/Job version fences protect receipt writes, and Task storage retains its own version checks. Lost responses escape for later observation. Recovery reads an existing Job before building or creating, never renews credentials, and refuses to replace missing or changed Jobs once dispatch intent exists. Active Jobs are rejected by this binder; activation and active-Job recovery remain separate unfinished work.

Fake-client fault cases cover before/after intent/create/binding writes, unsafe creation, changed/deleted Jobs and idempotent retries. A real API fixture publishes a protected reservation under a Lease, commits then loses the Job-create response, commits then loses the UID-binding response, and recovers exactly one suspended Job without rewriting the receipt. Its transport and admission callbacks are fixture-only and its artifact reference is synthetic; it does not qualify current-input authority or Pod execution. Normal Task dispatch remains unintegrated and production gates remain disabled.

### Retrying a Task that never activated

After the activation window, the controller can record `activationExpired`
on a bound executor only while its original Job is still suspended and there
is no activation receipt, start, Pod or output. Cleanup stops the original
work, settles its `Unknown` receipt and archives it. Evidence of late work
prevents automatic replacement. An ordinary missing Job or an older
`Unknown` receipt without this marker cannot authorize a retry.

The next attempt uses the original starting commit and any existing repair
instructions. It consumes an attempt under the same revision and Project
limits. Normal admission must issue a new identity and reservation. It cannot
extend the old Job's activation authority.

### Bound Task Job activation and recovery (2026-09-23)

stageTaskJobStarter activates only the original observed Job UID of a protected canonical Running Task execution with an outstanding financial obligation. Before first activation it requires matching Task/Job versions, suspended transport, no consumed activation receipt, active accounting protection, caller admission checks and final Task/Project/Job fences. It reuses the existing conditional JSON patch: test UID/resourceVersion/suspend, then atomically unsuspend and record the activated Job UID. It never creates Jobs.

After a lost committed activation response, the starter and binder recognize the original active incarnation and receipt without reissuing a patch, rebuilding transport, renewing credentials or requesting new dispatch authority. This recovery is observational only. Missing/replaced Jobs, stale snapshots, terminal Jobs, unmarked active Jobs, and a previously activated Job suspended again fail closed. Caller callbacks still own current full input/spec/credential/PVC, financial, prerequisite, capacity and renewable Project Lease checks before any first activation.

Fault tests cover rejected activation, pre/post-commit interruption, deletion/replacement at patch time, and refusal to resume a consumed activation. The real API fixture now loses creation, binding and activation responses, recovers the same Job and receipt, and asserts exactly one build/create/activation patch. It uses fixture-only transport/admission and synthetic input provenance; envtest runs no scheduler or executor Pod. Normal Task dispatch/completion and real runtime qualification remain unfinished; production gates stay disabled.

### Retained Task completion output (2026-09-23)

TaskOutputWriter, ReadTaskOutput and RecoverTaskOutput retain and recover bounded terminal EnvelopeOut transport independently of Job/Pod lifetime. Planner and Task wrappers now share the existing immutable Git storage/reading machinery. Planner reference paths, commit content and missing-receipt sentinel remain compatible. Task references live separately under refs/tide/task-outputs/<owner-hash>/<attempt-hash>, with one immutable receipt per attempt and the retained input commit as their sole parent.

Task wrappers validate canonical execution membership/identity and coherent terminal reason; shared checks bind owner, attempt, dispatch time, nonnegative/overflow-safe usage, source/execution receipt, exact content hash and input lineage. Transport remains bounded to 2 MiB with duplicate/unknown/trailing JSON rejection. Writes require a caller authority callback before storage, before immutable reference retention and after readback. Recovery classifies absence only at the initial direct-reference lookup; corrupt objects and other repository failures remain errors. A conflicting retry cannot overwrite retained output or move the work branch.

Real Git tests cover reopen/recovery, exact retry, collision preservation, malformed receipts, post-retention response loss and corrupt-object handling, alongside existing planner/runtime-output regressions. Task test input references are synthetic lineage fixtures; stopped Job/Pod verification, runtime output capture, normal-controller recovery/settlement and Task acceptance/integration remain unfinished. Retention alone does not authorize settlement or imply accepted work. Production gates remain disabled.

### Stopped Task execution proof (2026-09-23)

checkStageTaskOutputStopped now observes the exact current protected Task UID/version/receipt and canonical bound attempt before output handling. An existing original Job must match owner/UID and financial provenance and have a true Complete or Failed condition. A missing Job is insufficient by itself. A bounded authoritative Pod scan rejects remaining nonterminal executor Pods, ambiguous owner identity, or orphaned Pods still labeled with the original controller UID. Original succeeded/failed Pods are permitted. The scan rejects pagination/oversize instead of accepting partial evidence.

After the scan, Task and existing Job versions are fenced; when the Job was absent, a fresh lookup must still prove absence. The helper is read-only and performs no cancellation, output publication or settlement. Project serialization and retained-output/financial authority remain caller responsibilities; unbound creation intents require a separate recovery path.

Unit checks cover active/terminal/missing/replaced Jobs, original/ambiguous/orphaned Pods, Job changes during scan, truncated results and stale Task snapshots. The real API fixture proves a remaining Pod blocks completion both before and after terminal Job deletion, and that removing the Pod clears the check. These are API objects without a scheduler or real executor process. Runtime output capture and normal completion/settlement composition remain unfinished; production gates stay disabled.

### Read Task runtime output conservatively (2026-09-23)

ReadRuntimeTaskOutput now reads only the canonical attempt path <workspace>/<ProjectUID>/workspace/envelopes/<executionID>/out.json. It shares bounded regular-file access with the existing planner reader while keeping their distinct path layouts and invalid-output sentinels. The reader rejects symlinked path components/files, unsafe identity components, oversized output, changed file identity/size/time, omitted/null required usage and malformed transport. Task decoding also requires canonical receipt identity and coherent terminal reason.

The controller readStageTaskCompletionOutput requires stopped original execution before reading and rechecks it after valid output. Missing or readable-invalid output produces conservative failure/unknown usage only from the original terminal Job after stopped-execution checks and a Job version fence. Its estimate cannot be lower than the durable reservation. Unsafe paths and other access errors remain errors. If both the Job and usable output are missing, a distinct missing-Job result leaves uncertain-execution recovery to the caller; no success or zero charge is inferred.

Filesystem/unit tests cover planner/Task readers and seven completion/fallback scenarios. The API fixture combines the actual bound terminal Job with a synthesized local output file, proves exact usage readback, then removes the file and verifies conservative failure usage. No actual executor writes this fixture file. Retained Git publication, endpoint binding against saved input, normal terminal status/settlement composition and missing-Job recovery remain unfinished. Production gates remain disabled.

### Publish retained Task output (2026-09-23)

`TaskOutputPublisher` recovers the immutable attempt output, derives Completed/Failed and the normalized completion timestamp, and publishes the output reference through `TaskExecutionStore`. It rereads retained bytes against the current owner during every authority check. A lost committed status response recovers without another write; missing or conflicting receipts and stale owners cannot publish. The caller must prove stopped execution, input/endpoint provenance, accounting protection and Project serialization. Publication preserves Task acceptance and cost fields and does not acknowledge settlement. Normal controller composition and actual API publication qualification remain outstanding.

### Qualify Task output publication through the API (2026-09-23)

The Job binding API fixture now retains output in real Git and publishes terminal Task execution status after removing the original Job and Pods. It injects a committed status response loss and verifies recovery without another write. API storage rejects changes to the terminal output digest, completion time and terminal state. A committed Project charge response loss retains 37 cents plus PendingUsage; recovery acknowledges Task settlement and a repeated rollup does not charge again. The fixture input/output are synthesized and checks are explicitly wired by the test, so this does not establish normal controller composition or input/endpoint authority.

### Bind Task output accounting to retained input (2026-09-23)

`ReadTaskExecutionInput` verifies the input artifact, owner/namespace/Project/Stage membership and canonical execution envelope without requiring current planning approval to authorize already executed work. `ValidateTaskOutputInput` rejects other attempt identities and enforces exact retained endpoint name/digest with a nonempty cost source. Native-provider snapshots cannot acquire endpoint attribution from output. Only attribution mismatch has a fallback sentinel; corrupt input and changed membership remain errors.

The controller's bound completion reader composes retained input, runtime/stopped-execution observation and attribution checks. Mismatch may use conservative original-terminal-Job usage, which must itself match the retained input. A final stopped-execution observation precedes return. This helper grants no Project serialization, publication or settlement authority and is not yet wired into normal Task completion.

### Compose normal Task completion (2026-09-23)

Stage Task reconciliation now handles bound reserved executions before observing current admission and approval. Under the original Project's renewable cleanup Lease, it finishes pending accounting, rereads the Task, recovers retained output before considering runtime capture, validates retained input/endpoint attribution and original stopped execution, publishes terminal execution status, then settles usage. Reservation release follows acknowledged settlement and pending-record recovery. A settled Task cannot bypass a still-pending Project record; this covers acknowledgement-before-clear failure. Active original Jobs/Pods return a bounded wait, while corrupt or ambiguous evidence remains an error.

Completed executor status does not change Task phase into acceptance or imply integration. Normal dispatch and uncertain unbound/missing-Job recovery remain unfinished. The API fixture exercises this normal completion path with real input/Git and API storage, but fixture dispatch callbacks and synthesized output.

### Recover bound Tasks without remaining output or Job (2026-09-23)

Normal completion now records Unknown for a bound original attempt when retained/runtime output is unavailable and the original Job is absent. Initial recovery rechecks retained-output absence, canonical bound execution, original Pod termination and Job absence under the Project Lease. It stores an immutable Unknown timestamp without fabricating an output artifact. Once Unknown is durable, retries preserve that decision and wait for any reappearing original Job to stop; replacement Jobs remain errors.

Unknown settlement uses at least the retained reservation and, for a retained custom endpoint, its reserve floor and exact endpoint identity. Interrupted terminal publication, charge and pending-record cleanup follow normal accounting recovery. This does not cover uncertain creation without an observed Job UID, authorize replacement dispatch or imply Task acceptance.

### Recover uncertain creation after Job disappearance (2026-09-23)

Normal completion also handles reserved attempts with a dispatch timestamp but no recorded Job UID. A bounded authoritative absence check verifies the canonical protected Task, checks Job absence twice and fences the Task version around the Pod scan. Candidate Pods match Job owner/name labels or Task identity plus the current/missing attempt label. Any candidate, even terminal, prevents claiming absence until identification or cleanup. A surviving unbound Job is an explicit error requiring separate identification; this path never adopts, activates or recreates it.

When both Job and candidates are absent, retained-input validation and the Project Lease permit the existing immutable Unknown/settlement recovery path. No Job UID or output artifact is fabricated. The API fixture exercises a lost committed suspended-Job create response, disappearance, delayed candidate cleanup and interrupted terminal/charge/pending-clear writes. Existing unbound-Job identification and normal dispatch remain unfinished.

### Recover surviving suspended Task Job identity (2026-09-23)

Before absent-unbound settlement, normal completion can identify a surviving unstarted suspended Job from the protected canonical attempt, exact Task owner/namespace/name, original accounting obligation and retained input. Under the original Project Lease it persists Job UID plus Running receipt through the execution store and fences the observed Job version. Lost identity-write responses recover through the bound execution path.

Recovery never creates or activates a Job and is not full transport/admission validation. Activation must still validate the Job spec, credentials and all current gates. The Job must have no activation annotation, start time, active/succeeded/failed counters or true condition other than Suspended. Started/deleting unbound Jobs and Jobs appearing after immutable Unknown remain held for separate recovery. Production dispatch remains disabled.

### Retain Task input ancestry (2026-09-23)

New Task input snapshots use version 2 and retain one immutable Stage/parent identity edge per ancestor, from the original Project through the containing Stage. Construction uses the authoritative admission ancestry and fences it before returning. Strict decoding requires one to four edges, unique Stage names and UIDs, no Project/Task UID reuse, exact parent continuity and the Task's original containing Stage at the leaf. The chain is covered by the existing input digest and immutable Git retention.

Version 1 inputs remain readable with no ancestry proof and retain their canonical encoding for historical execution envelopes and accounting. They cannot assert a nonempty ancestry chain. Current dispatch comparison builds version 2 inputs, so older snapshots do not establish current dispatch authority. Ancestry is retained ownership evidence only; historical usage indexing, ancestor budget enforcement and normal dispatch composition remain unfinished. Production dispatch remains disabled.

### Retain the exact Task attempt charge (2026-09-23)

`StageTaskExecution.settledCostCents` optionally retains the nonnegative charge for that one executor attempt. The existing Project pending-usage transaction supplies the amount; the Task acknowledgement patch writes it atomically with `settled` and the cumulative Task cost update. It is receipt evidence, not a new tally or second charge. Project recovery rejects a conflicting retained amount before clearing the pending transaction.

The field requires settlement acknowledgement and becomes immutable for the same execution identity. A new attempt starts without it. Older settled receipts may lack it; absence means unavailable attribution, while an explicit zero is a zero-cost charge. Recovery does not infer old amounts from cumulative Task cost or reservation estimates. Application validation and generated API validation enforce the receipt rules.

Git archival before deletion/replacement, durable historical enumeration and ancestor budget enforcement still require implementation. Retaining this current receipt alone does not preserve attribution after Task deletion. Production dispatch remains disabled.

### Archive acknowledged Task settlements (2026-09-23)

Normal completion retains `settlement.json` under `refs/tide/task-settlements/<sha256(Task UID)>/<sha256(execution ID)>` after the Project pending transaction clears. It contains the original namespace/Project/Task identities, input-bound ancestry and exact settled execution receipt, including its charged amount. The archive commit has the retained input commit as its sole parent and never moves the work branch. It is evidence of an existing charge, not another settlement.

The writer fences Task UID/resourceVersion/membership/execution around retention, requires a caller authority check and verifies readback. Normal completion supplies the original Project Lease, accounting protection and cleared-transaction checks. Lost post-retention responses recover the identical immutable reference; conflicting content fails closed. Settled completion retries recover missing archival before releasing local coverage. Historical receipts with no charged amount remain explicitly unattributed.

The strict bounded reader checks direct-reference identity, namespace/owner/execution binding, input lineage and canonical field names, and revalidates ownership against the retained input. It needs no live Task or Stage. Missing direct references are distinguished from corrupt or missing retained objects. Reads continue after owner deletion and repository reopen.

Deletion and attempt replacement still need to require archival before discarding the receipt. Historical enumeration, ancestor budget enforcement and broader production qualification remain unfinished. Production dispatch remains disabled.

### Require archival before Task attempt replacement (2026-09-23)

`TaskExecutionStore` requires a repository when changing an existing execution ID. After validating the settled terminal predecessor, it reads that attempt's settlement archive and compares the complete retained execution receipt to current status. It repeats the check after the caller's final authority check and immediately before status update. Missing, corrupt, differently charged or disappearing archives prevent replacement. First publication and updates within one attempt keep their existing requirements.

`TaskIntentWriter` supplies its repository to the store. Lost committed replacement responses recover the same new intent without another status write; the old charge remains in its archive, while the new Requested receipt starts without settlement cost or reservation. Archive existence does not authorize execution: current inputs, prerequisites, holds, budgets and the Project Lease remain caller obligations. Historical settled receipts without exact charged-cost attribution cannot silently be overwritten.

Deletion still needs an archival requirement before accounting-finalizer removal. Historical enumeration and ancestor budget enforcement remain unfinished; production dispatch remains disabled.

### Require archival before Task accounting-finalizer removal (2026-09-23)

Reserved Task deletion now carries its cleanup Project Lease through settlement and archival. After the existing pending transaction is acknowledged and cleared, it retains the exact settlement before releasing local coverage. Immediately before finalizer removal it re-reads the deleting Task, fences UID/resourceVersion, rechecks the complete archive against current execution, requires the original protected Project with no pending transaction and rechecks its Lease. Unreserved prepared work retains its existing cleanup path.

Unavailable or invalid archive/input evidence holds Task protection and therefore Project cleanup. Restoring storage resumes without another charge. The archived zero-cost receipt for unstarted work remains distinct from conservative Unknown charges for work that may have started. Existing matching archives are reused even if the configured Git author changed; conflicting or corrupt archives still fail closed. Historical receipts without reconstructible exact attribution are not silently erased.

Cleanup fixtures now retain internally valid input in real Git; they model cleanup after parent removal, not live admission or executor execution. API checks cover lost committed charges, archive-storage failure after acknowledgement, held Task/Project protection and eventual deletion with readable charges. Historical enumeration, ancestor budget enforcement and real executor/image qualification remain unfinished; production dispatch remains disabled.

### Enumerate retained Task charges and project ancestor views (2026-09-23)

`ReadTaskSettlementInventory` enumerates settlement references for one original namespace/Project, verifies each direct reference's canonical Task/execution name, strict receipt/input lineage and ownership, and returns detached receipts in stable reference-name order. It compares the full settlement reference map before and after loading; `Check` detects later additions, removals or changes. Errors never return a partial inventory. Accepted receipt limits are explicit, from 1 through 4096; processing rejects scans beyond 16384 total Git references.

`ExecutorCost` derives a Stage view by original ancestry, counting each retained attempt once. Ancestor views overlap and must never be added to Project spend or each other. Unknown legacy ancestry and integer overflow return errors with no partial cost. These are acknowledged archive views only: callers still need live/pending/unarchived charge reconciliation, outstanding reservations and Project Lease serialization before any admission decision.

The filesystem Git storer currently preloads its reference list. Thus processing/result bounds are enforced, but end-to-end allocation-bounded reference enumeration is not yet implemented or qualified. Historical inventory is not wired into dispatch admission. That storage bound, ancestor budget enforcement and real executor/image qualification remain unfinished; production dispatch remains disabled.

### Bound native settlement reference enumeration (2026-09-23)

Settlement inventory now opens the native Git reference root and never invokes the storer's preloading reference iterator. It verifies that the filesystem's directory identity matches the native root and rejects unsupported non-native storage, common-directory layouts and reftable storage. The production standalone filesystem repository is supported.

Loose settlement refs use fixed-depth UID/attempt hash directories, directory reads of 32 entries, at most 16384 directory entries and regular files of at most 41 bytes. `packed-refs` is streamed with a 4 MiB file/read bound, at most 16384 lines and a 4096-byte scanner token limit. Blank/comment lines count toward limits; well-formed peeled tag lines are accepted. Loose refs override packed refs as in Git. Duplicate packed settlement refs, malformed names/hashes, symbolic refs, symlinks and changed files/directories fail closed. The existing receipt-count limit and before/after effective-reference checks remain.

This closes the previously observed reference-list preallocation gap for the supported native layout; it does not assert a global bound on all Git object/pack decoding. Real cleanup fixtures verify identical historical receipts after Git reference packing. Admission integration, live/pending charge reconciliation and ancestor budget enforcement remain unfinished. Production dispatch remains disabled.

### Combine live and archived acknowledgments (2026-09-23)

`ReadTaskAcknowledgedCosts` reads the bounded Project membership inventory and retained settlement inventory, then forms a bounded union of acknowledged Task attempts. A current settled attempt is validated against its retained input and exact nonnegative charge. Matching archived/live records count once; conflicting records, an archived attempt claiming to be unsettled, missing exact live charge and pending Project usage reject the entire observation. Deleting Tasks remain visible, and archived receipts survive removed owners. The accepted receipt limit applies to the union, not separately to each source.

`ExecutorCost` uses original retained ancestry, preserving unknown-ancestry and overflow errors. `Check` rereads complete membership and verifies object identities/resourceVersions, Project identity/version and the effective archive reference map. It detects additions and removals even without a Project status change. Callers must serialize legitimate writers with the Project Lease throughout observation, recheck and action.

This is an acknowledged-cost view only. It does not prove completeness of unavailable historical charges, include unsettled reservations, finish pending usage, enforce an envelope or authorize dispatch. Reservation coverage, historical completeness and ancestor admission composition remain unfinished. Production dispatch stays disabled.

### Attribute outstanding executor reservations (2026-09-23)

`budget.ReadStageTaskExecutorReservations` reuses Project reservation reconciliation for protected Task receipts, retained Jobs and process-local amounts. Durable role classification wins; duplicate amounts use the conservative maximum. Each leaf reservation is attributed through its exact retained Task input, so ancestor membership survives current parent removal or revision changes. Old, terminal-but-unsettled and deleting Tasks remain covered. Nested ancestor views overlap and never change the Project ledger.

Unknown local leaf identities, missing durable/input evidence, legacy inputs without ancestry, pending Project usage, unrecovered accounting, identity conflicts and overflowing ancestor sums return errors without a partial result. Known non-executor reservations remain in Project accounting but are excluded from this view. A stale local copy of a validated, exactly acknowledged current attempt contributes no reservation; consumers must pair this with acknowledged costs. The view does not release or mutate the source reservation store.

`Check` repeats authoritative membership/accounting reads and input attribution and compares Project/member versions, amounts, role classification and per-ancestor totals. The caller must hold the Project Lease across read, check and action. API enumeration retains existing finite bounds; this is not a new global allocation bound for the existing process-local reservation store or Git object decoding.

This supplies outstanding reservation attribution, not a complete admission decision. Candidate estimates, historical charge completeness, current ancestor envelope enforcement and the remaining dispatch gates still require composition. Production dispatch remains disabled.

### Compose ancestor executor envelope checks (2026-09-23)

`budget.CheckStageTaskExecutorHeadroom` now combines acknowledged charges and original-ancestor reservations against every current ancestor's declared executor ceiling. A prepared candidate supplies a positive estimate; a reserved candidate supplies zero and must already appear in reservation coverage. Exact equality with a ceiling is permitted; over-limit, negative and overflowing commitments fail. Retained candidate ancestry must exactly match the current bounded ancestry. Final checks repeat acknowledged sources, reservations and current ancestor versions. Project total-spend admission remains a separate required gate.

Before deriving headroom, `TaskAcknowledgedCosts.VerifyCoverage` requires acknowledged attempts to be contiguous from one, unique per Task/attempt, and consistent with every retained Task's cumulative executor tally and current attempt. Zero-cost attempts still need receipts. Missing ancestry, gaps, conflicting identities, duplicate attempts, negative/overflowing costs and unexplained cumulative money hold the check. Deleted owners depend on the protected archive-before-deletion protocol: without a surviving source identifying the final attempt, a read-only projection cannot detect an entire deleted Task history or its trailing receipts removed from storage.

The controller's `verifyStageTaskDispatchInput` composes this executor-envelope gate with current input, holds and capacity under the renewable Project Lease. It requires an explicit estimate and recovered reservation dependency. This advances dispatch validation; it does not enable production dispatch, publish reservations, enforce the separate Project total gate, select accepted prerequisite bases or acquire global worker capacity. Those remaining composition and qualification steps stay required.

### Compose Project total-spend headroom (2026-09-23)

`StageTaskReservationAdmission.CheckProjectHeadroom` now supplies a shared read-only Project check for prepared and reserved attempts. Reservation publication and `verifyStageTaskDispatchInput` both use it; `CheckReservedHeadroom` delegates with zero estimate. Prepared candidates require a positive estimate, no durable/local duplicate and no started dispatch. Reserved candidates add zero and require their existing coverage. Both paths require active Task/Project accounting protection, current versions, recovered accounting and cleared pending usage.

The check preserves existing Project effective absolute/rolling caps, chart defaults and strict headroom boundary, includes all roles, and rejects invalid/saturated totals even under bypass. It reads the reconciled reservation amounts/classification twice and rechecks Task/Project identity/version before returning. One-shot/TTL bypass is observed without consumption or accounting writes. Project bypass does not waive the independent Stage executor ceilings.

The API fixture now first proves that its planner-only Project budget cannot admit another Task, explicitly funds subsequent Task validation, and restores the original cap afterward. This is validation evidence, not a production dispatch or a lasting funding change. Normal reservation/Job publication, bypass claim/consumption, accepted prerequisite integration and global worker acquisition still need complete composition and qualification. Production dispatch remains disabled.

Follow-up from source inspection: the existing-reservation recovery branch of `StageTaskReservationAdmission.Reserve` writes the durable amount directly into the local store. Its interaction with a larger pre-existing conservative local amount needs a regression before complete reservation/dispatch composition is considered qualified.

### Preserve conservative coverage during reservation recovery (2026-09-23)

The previously noted recovery gap was reproduced for both executor and Stage-planner reservations: recovering a 600-cent durable receipt replaced a 900-cent local amount with 600. Both roles now publish/recover durable reservations through an atomic maximum merge under the reservation-store write lock. The validated receipt establishes Project identity and role while the larger amount remains reserved. An unscoped local amount can be attributed to the original Project; a conflicting known Project or negative local amount rejects retention without changing local state. Ordinary reservation replacement methods retain their established semantics.

This merge also applies after successful receipt publication/readback, so neither successful publication nor lost-response recovery intentionally lowers conservative local coverage. It does not alter the durable estimate, acknowledge money or increase settled charges. Source settlement and archival continue to govern release. Normal dispatch composition and full qualification remain unfinished; production dispatch remains disabled.

### Compose normal Stage Task admission through activation (2026-09-30)

`TaskReconciler.StageTaskDispatchEnabled` now routes eligible Tasks through preparation, accounting protection, current-input checks, ancestor capacity and executor envelopes, Project headroom, durable reservation, shared planner/Task bypass arbitration, credential/PVC binding, suspended Job creation, UID binding and activation under one renewable original Project Lease. The manager leaves this gate false. This is an API-qualified development composition, not permission to enable production Stage dispatch.

Preparation validates the independent Task's exact Project base commit exists in the original repository. `NewTaskInput` rejects execution prerequisites declared on either the Task or its containing Stages until qualified accepted-outcome evidence can select their integrated base. This check runs before intent publication or money reservation and applies again during current-input validation. It deliberately does not treat executor exit, planner completion, a condition or an output artifact as accepted prerequisite evidence. Accepted-outcome receipts, dependency base assembly and their positive dispatch path remain required work.

The reserved estimate includes any larger named-endpoint reservation. Validation adds that estimate only before reservation; bypass claim and later Job checks count the durable reservation once. Every original ancestor executor envelope remains independently binding under Project bypass.

The shared `podjob.EndpointAdmission` now serializes executor count and Job creation for all Projects and both topology modes. The manager configures its ceiling from `ExecutorConcurrency`. Suspended/deleting Jobs retain their slots, and terminal Jobs with active Pods remain occupied. The bounded authoritative scan holds on incomplete inventory; retained-Job rechecks permit equality with the ceiling and reject overflow. This boundary complements the existing per-Project Lease and ancestor limits.

Activated, terminal, missing and deleting attempts still route to completion. Disabling new dispatch or holding billing cannot prevent original stopped-output accounting and immutable settlement archival. Admission failure after a prior creation intent also allows suspended-Job accounting identity recovery. `StageDispatchReady` records admission observations separately from `StageReady`, which remains false pending independent integration and acceptance. The retained [API run](evidence/stage-task-dispatch-api-run.json) uses fixture Job terminal status/output and has no executor Pod, inference, manager image or browser evidence; it does not pass runtime A01.

## Retained Task acceptance and accepted prerequisite inputs (2026-09-30)

The Stage package now separates executor output, exact usage settlement and Task
acceptance with an immutable `acceptance.json` receipt under
`refs/tide/task-acceptances/<sha256(TaskUID)>/<sha256(executionID)>`. Its two commit
parents retain the exact input artifact and integrated content checkpoint. It
contains the original Project/Task identity, terminal settled execution,
integration base/candidate/checkpoint, a separately identified check Job and
verdict, observed command exits and committed artifact hashes. This introduces
no second spend ledger and does not establish containing Stage acceptance.

Acceptance validates successful retained executor output, the executor's exact
candidate SHA, the existing immutable settlement archive, commit ancestry,
resolved integration gate, the complete resolved verification commands and
required/declared artifact bytes. A disabled verification policy still requires
independent passing checks. A disabled integration policy cannot accept produced
changes or declared outputs without a supported alternative evidence path.
Task-authored nonempty verification command/artifact lists override the Stage
contract; omitted legacy Task fields inherit. Stage explicit empty lists retain
their inheritance semantics. Required artifacts must be exact committed regular
files; symlinks and missing/mismatched bytes fail. Each artifact read is bounded
to 2 MiB. Commit ancestry observation is bounded to 8192 objects; exhaustion
holds work and never substitutes an implicit ancestry result.

The acceptance writer requires a current authoritative Task, complete sealed
containing membership, revision-bound approvals, matching effective policy and a
Project integration branch containing its checkpoint. Its mandatory authority
callback must fence the original Project Lease and authenticate the independent
stopped integration/check Jobs and their exact inputs/results. Tests supplying
that callback establish storage/admission behavior only. No production controller
currently supplies that Job path, and no Stage/Task success condition is inferred
from receipt storage alone. Stage-level child aggregation, criterion checks and
explicit accepted no-work outcomes remain separate unfinished runtime work.

New Task inputs use version 3 and pin every accepted Task prerequisite with its
declaring Task/ancestor Stage, exact target UID/revision, acceptance artifact and
integrated commit. Before any execution intent or reservation, preparation reads
current prerequisite membership, policy and approvals, verifies the retained
receipt and Project integration branch, selects an accepted checkpoint containing
all applicable prerequisites, then fences every observed prerequisite Task.
Task verification/rescope hold conditions, including Unknown holds and the
verification-halted phase, invalidate current prerequisite use while preserving
historical receipts.
Unrelated mutable branch advances are not adopted as a base. Incomparable
checkpoints hold until qualified integration provides a combined checkpoint.
Stage-targeted accepted prerequisites remain held pending Stage acceptance.

Version 1 and 2 inputs remain readable and round-trip without added fields or
changed hashes for accounting/recovery. Current input checks reject those older
prepared snapshots against the new version-3 preparation contract; already
activated original attempts retain their completion/settlement path. New Task
preparation also requires usable acceptance commands and rejects disabled
integration with declared outputs. The controller checks every proposed Task's
complete contract before plan publication and checks reconstructed Tasks again
before materialization or sealing. A held contract does not prevent the original
planner's accounting recovery. Connecting independent check Jobs and qualifying
the full runtime remain required before removing production gates.


### Native Task check producer (2026-10-01)

The native dispatch envelope now has an optional `stageTaskCheck` version-1
context. It pins a separate check ID, original executor ID/Job UID/input digest,
exact integration base and candidate commits, and optional authored integration
gate. It is absent from legacy dispatches. This worker transport contract grants
no dispatch authority; durable check intent is retained separately.

`tide-push --mode=task-check-checkout` merges the exact commits using native Git
without advancing the Project branch. A private `refs/tide/task-checkpoints/`
reference retains its deterministic checkpoint. The checkout is detached.
Retries preserve that checkpoint; conflicting parents, changed private refs,
dirty/ignored contents, attached or foreign checkouts, and unsafe paths hold
instead of resetting another attempt. A conflict produces no checkout or
retained success checkpoint. The native verifier mounts the checkout read-only
and records its actual checker Job UID through the controller-UID label.

The verifier captures the integration gate separately from the ordered
verification commands, verifies checkpoint identity/cleanliness before and after
model work, and hashes regular committed artifact bytes. Failed process exits
override an APPROVED model verdict. Missing/conflicting evidence fails closed;
a failure after inference preserves observed usage. The full output binds the
Task/run/check identity, checkpoint, command results and artifact hashes.
`TaskCheckEvidence` converts that output into provisional integration/verification
evidence and rechecks the original immutable input/output/settlement and Git
artifact history. It performs no writes.

A controller caller must still retain and authenticate the independent check
intent, reserve/count it under the original Project Lease, bind/activate its
suspended Job, authenticate its stopped Job/Pods and full output, settle its
exact verifier usage separately from executor-envelope coverage, and supply the
mandatory acceptance-writer authority callback. The current native Kind fixture
qualifies the worker with synthetic executor inputs; it does not satisfy those
controller/accounting requirements or establish Task/Stage acceptance.

### Retained independent Task check intent (2026-10-01)

`TaskCheckInput` version 1 pins the complete version-3 executor input, exact
completed executor receipt, immutable acknowledged settlement/output, integration
base/candidate and independently resolved provider, pinned image and finite caps.
Its bounded strict JSON format rejects credentials, unknown/duplicate fields,
changed executor bindings and incomplete historical ancestry. The caller selects
the authorized base and runtime; historical validation supplies no current gates.

`TaskCheckInputWriter` retains `task-check-input.json` on a private
`refs/tide/task-check-inputs/<owner-hash>/<input-digest>` reference, parented to
the original executor input commit. Retry after lost retention response or a
changed author configuration preserves the first retained commit. No input
write moves the Project branch or creates financial/execution authority.

`TaskCheckIntentWriter` publishes only an unreserved `StageCheckExecution` in
Requested state after retaining those bytes. Its deterministic ID pins the
original executor and independent artifact/counter. Lost status response recovers
the exact saved intent without changing its timestamp or executor receipt.
`TaskCheckExecutionStore` applies immutable subject and monotonic transition
rules, preserving executor status and requiring exact independent charged cost
with settlement acknowledgement. Its mandatory authority callback remains
responsible for actual accounting/Job provenance and the original Project Lease.
Replacement holds until independent settlement archive recovery is available.

`ReadTaskCheckExecutionInput` recovers original evidence despite changed new-work
admission content. Rendering its native envelope verifies the exact receipt and
all authored checks. Controller-owned preparation/reservation/binding/activation,
stopped output capture, settlement/archive and authenticated acceptance still
need composition; the intent helpers alone create no check Job or accepted work.


### Controller-owned independent Task check lane (2026-10-01)

Behind the existing Stage Task dispatch gate, Task reconciliation prepares an
independent check after the original executor output and charge are retained.
Preparation checks current sealed containment, approvals/policies/holds, accepted
prerequisites, the direct Project integration head, finite independent verifier
runtime, credentials and workspace identity. Durable intents count against all
ancestor verifier ceilings and the Project ceiling; executor caps/slots remain
separate. Financial reservation, shared bypass arbitration, suspended Job
creation, binding and guarded activation use the original renewable Project
Lease. Uncertain started work is never recreated merely because its Job is absent.

Stopped-output publication authenticates the original independent Job UID and
owned Pods, rejects a terminal Job with nonzero Active count, retains the full
output and settles its exact usage. Immutable check settlement archives are
parented to the retained check input and do not rewrite executor receipts or
executor-envelope coverage. Completion/recovery does not depend on new admission
readiness or dispatch flags. Missing/Unknown outcomes retain conservative financial
obligations; late/unbound/deleting cleanup and orphan verifier capacity still
require full qualification.

StageCheckReady reports observation only. Exit zero and any model verdict,
including APPROVED, do not independently establish Task acceptance or StageReady.
Task reconciliation now invokes the authenticated acceptance publisher after
independent check output, exact Project debit and immutable settlement recovery.
New acceptance requires the original renewable Project Lease, current sealed
membership/policy/approvals/holds and executor/check inputs, stopped original
Job/Pods, passing authored checks and exact artifact evidence. It promotes the
checked checkpoint and retains immutable acceptance before publishing StageReady
with reason TaskAccepted. A promoted branch without that receipt supplies no
accepted prerequisite. Interrupted promotion, receipt retention or status writes
recover without changing executor/check receipts or charging again.

Existing immutable acceptance remains observable when new dispatch is disabled,
a later billing hold applies, future verifier configuration changes or the
original check Job is removed after archival. It still validates current sealed
membership/policy/approval and exact retained independent evidence and charge.
StageReady on one Task does not establish aggregate Stage success. Current
API/Git evidence synthesizes worker results and terminal status; the real
CLI/manager/Kind/inference/browser accepted-Task milestone remains unqualified.


### Scope authoritative startup recovery to the installation (2026-10-01)

The production manager now supplies startup recovery with an authoritative reader
scoped to `--watch-namespace` when configured. The reader preserves pagination
and list options, rejects explicitly foreign Get/List requests, and covers Job,
Project, Stage and Task recovery inventories. With no namespace configured it
retains the complete cluster inventory and its fail-closed accounting checks.
This matches the manager cache boundary without using cached reads for recovery.

Actual dedicated Kind startup exposed the unscoped scan through a preserved
synthetic Job in another namespace. The corrected development manager reached
Ready and recovered zero local reservations while foreign evidence remained
available. Real CLI Project admission and workspace clone then succeeded. Root
Stage CREATE admission remains unqualified: a server-assigned UID currently
triggers an existing-child lookup before storage. Production Stage gates remain
false pending complete runtime/browser and adoption qualification.

### Independent Stage outcome subject and durable receipt (2026-10-02)

`Stage.status.verificationExecution` now has a separate `StageOutcomeExecution`
slot. It embeds the existing durable receipt mechanics and adds an immutable
`revision: {revision, planDigest}` and `settledCostCents`. It does not overwrite
`plannerExecution` or establish Stage acceptance. First and replacement intents
are unreserved Requested attempts; a new intent requires the current plan and
admitted revision. Running requires separate reservation and dispatch receipts.
Settlement acknowledges an exact nonnegative cost, which cannot subsequently
change. Same-attempt completion and accounting can survive a material revision
change. Schema checks supplement mandatory runtime provenance and original
Project Lease checks.

`ReadOutcomeSubject` reads the complete sealed batch and current immutable Task
acceptance before selecting the Project integration tip. It preserves original
Project/Stage ancestry, behavior-bearing scope fields, the admitted revision and
policy, every exact accepted child reference and integrated commit, and authored
context/check/no-work evidence bytes. It fences API UID/resourceVersion and Git
tip after observation. Executor completion, a Ready condition, absent children,
or a planner result cannot supply an accepted child. Empty decomposition needs
an explicit evidence-backed no-work proposal and still awaits independent
verification. Nested Stage children currently fail closed until their own
accepted-outcome reader is implemented.

`OutcomeCheckInput` adds the independently selected provider, digest-pinned image
and finite positive caps to that subject. Its bounded strict decoder rejects
unknown or duplicate fields, incomplete ancestry, unsealed revisions, missing
or changed evidence, implicit empty work, and credential injection. The complete
snapshot is retained in a private `refs/tide/stage-outcome-inputs` reference
before any financial reservation or worker creation. Publication repeats current
child acceptance, integration tip, configuration and Lease checks. Retention does
not advance the Project branch or write execution/acceptance status.

Historical input reads verify exact retention, commit lineage, behavioral plan
digest, complete child UID seal, immutable Task acceptance and authored evidence
without consulting later new-work holds. They preserve original ancestry for
completion/accounting during rescope and deletion. `NewOutcomeExecution` derives
`tide-stage-outcome-<40 hex>` from original Project and Stage identity, revision,
retained input and attempt counter. Its envelope is a read-only verifier at
`level: stage`, carrying `stageOutcomeCheck`; it carries no Task executor/check
claim or credential token. `OutcomeExecutionStore` writes only the independent
slot, uses authoritative UID/version fences, recovers an exact committed lost
response, and requires a separate predecessor archive check before replacement.
Its authority callbacks must authenticate real input/output, stopped Jobs,
charges and the original Project Lease; component callbacks are not runtime
qualification.

The worker checks every authored criterion against the pinned
subject and original accepted child inputs, as [What a check records](#what-a-check-records)
describes. Output carries exact criterion IDs, verdicts and nonblank reasons. Explicit no-work additionally requires a separate
`noWork: {verdict, reason}` judgment; empty children alone never suffice. Failed
process checks and repairable obligations prevent approval, and a blocked
obligation dominates the overall verdict. Worker component qualification does
not qualify its Linux image or live Job path.

`OutcomeOutputWriter` retains native terminal transport under the private
`refs/tide/stage-outcome-outputs` namespace. Readers authenticate the original
retained input, independent Job, exact subject and integration checkpoint,
command coverage, committed artifact hashes and every criterion/no-work
judgment. JSON field omission cannot manufacture process success or zero usage.
Tool failures retain usage even when native results are unavailable. Output
retention changes neither Project integration nor Stage acceptance. Protected
deleting-owner retention requires an explicit cleanup flag and mandatory
authority callback. Historical reads remain possible after rescope.

`OutcomeOutputPublisher` recovers retained output into the independent execution
slot and recognizes a committed status write whose response was lost. It leaves
planner state and settlement untouched. The caller must authenticate stopped
work, financial protection and the original Project Lease. Existing terminal
Unknown receipts remain immutable; a late output cannot rewrite them into
completion. Late-work accounting belongs to the settlement/recovery path.

Project obligation reads and startup recovery include both Stage planner and
outcome verification receipts, including original terminal/deleting owners.
Outcome verifier Jobs bind their separate deterministic identity, reservation,
attempt and observed Job UID. Job and source receipt count once; costs remain
outside executor envelopes, while the Project cap includes both roles and
retains its strict boundary. Invalid or conflicting evidence holds the entire
financial read. In-process coverage retains a larger conservative reservation.

`RollUpVerifierUsage` settles the original Stage outcome slot through the shared
Project pending transaction. It retains the exact charged cost on that slot,
preserves planner status, validates pending charge conflicts and copies the
acknowledgement onto terminal original Jobs. Lost responses recover once;
Unknown settlement retains conservative cost and rejects a late active Job.
This is accounting component behavior. It does not authorize dispatch, remove
deletion protection, archive a charge or accept the Stage.

`OutcomeSettlementWriter` now retains the verifier's original input, ancestry,
terminal receipt and exact acknowledged charge under
`refs/tide/stage-outcome-settlements/<owner hash>/<attempt hash>`. Native Git
create-only compare-and-swap publishes the direct reference; exact retry
recognizes the original archive. The writer requires the original Project
Lease, cleared pending transaction, exact charge and stopped work through a
mandatory callback, and fences source UID/version, original membership and both
Stage execution slots. Protected deleting owners can retain archives.

Archive readers authenticate retained original input and output, exact regular
receipt tree, lineage, bounded UTF-8 JSON, canonical field names and the precise
charge. Missing references are distinct from malformed or missing objects.
Priced output requires its exact charge; uncertain started work retains at least
the reservation and original usage. An unreserved zero charge requires an
unstarted receipt plus authoritative absence proof in the writer callback.
`ReadOutcomeExecutionSettlement` matches the current historical slot before
replacement or cleanup. It grants no stopped-work or new-admission authority.

The bounded `OutcomeSettlementInventory` reads only archived acknowledgements,
rejects partial/conflicting scans, detects reference changes and returns detached
records. It attributes each attempt once through original ancestry after source
deletion. Ancestor views overlap; they are not added to Project spend or each
other, and outcome costs stay outside Stage executor envelopes. Live reservation,
pending and unarchived charges still require separate accounting reconciliation.

`StageOutcomeReservationAdmission` now selects the actual verification receipt
through shared Stage financial admission. A reservation, retained Job and larger
process-local coverage count once toward strict Project headroom; this work stays
outside executor envelopes. The mandatory callback owns original-Lease/current
input and child-seal authority, non-financial holds and capacity. Callbacks receive
detached objects, and direct Stage/Project versions are rechecked after the final
callback before receipt publication. A lost response recovers the original receipt
without replacing its estimate or changing authoring status.

Outcome, planner, Task executor and Task check attempts share the existing one-shot
Project bypass slot. Consumed grants apply only to their exact active reserved role;
read-only headroom checks neither claim nor release them. Turnover refuses unsettled,
missing, replaced or ambiguous owners. Release requires the outcome's independent
protected terminal charge acknowledgement, with archive, stopped-work and original
cleanup-Lease authority still required of the caller. Lost claim/release responses
converge without refunding a consumed grant or removing a fresh operator grant.
Bypass cannot waive pending accounting, protection, recovery or non-financial gates.

Live admission/accounting/recovery composition and archive use during actual
replacement/cleanup, accepted Stage publication and Project acceptance remain
unfinished.
These components do not enable production Stage creation/dispatch or pass A01.
The adoption record owns component/schema verification and the still-open Helm
conversion namespace finding.


### Independent Stage outcome preparation and shared verifier capacity

`StageReconciler` now prepares a separate native `verificationExecution` through
`OutcomeIntentWriter` under the original renewable Project admission Lease.
Production `OutcomeDispatchEnabled` defaults false. The initial attempt retains
its exact accepted-child subject and pinned independent Stage verifier input
before Requested status; it creates no reservation, Job, charge or acceptance.
A lost status response can recover the same receipt without replacing its input,
identity or request timestamp. Planner output recovery continues to accounting
and plan publication first, then reaches independent preparation for an admitted
plan instead of returning indefinitely at historical planner recovery.

Current materialization and immutable child acceptance, integrated branch tip,
required approvals, Project/ancestor holds, accounting protection/recovery,
cleared pending usage, runtime configuration, credential identities and bound
workspace are rechecked at write boundaries. Unsettled planners and a different
pending revision hold preparation. The independent Stage verifier uses its own
level's provider/model, digest-pinned image and bounded caps, with the effective
verification duration further constraining its wall clock. Its positive initial
estimate must fit the effective verification budget; equality fits and explicit
zero holds. Project total-spend checks and reservation publication remain the
separate financial admission path.

Both native verifier roles now share Project and all ancestor Stage verifier
ceilings: Task checks and independent Stage outcomes. Requested unreserved,
running, terminal unsettled, superseded and deleting receipts occupy slots;
exact settlement releases receipt occupancy. Current candidate occupancy counts
once. Inventory checks fence every Stage/Task and the Project UID/resourceVersion,
and honor cancellation even when a reader ignores its context. This grants no
stopped-work proof: eventual Job dispatch must also validate original active or
late Jobs. Task events now wake the exact original containing Stage by immutable
Stage/Project references; the subsequent sealed-input check supplies authority.

`OutcomeIntentReady` describes preparation separately from Stage Ready. Stage
Ready remains false; accepted Tasks never independently accept their Stage.
Nested accepted Stage evidence, verifier Job admission/activation/completion,
original stop/cleanup/archive composition, Stage/Project acceptance and the
verification/repair loop ledger remain unfinished. The preparation controller
records or recovers only attempt one, and never replaces or repairs an outcome.
Descendant spend and outcome-only totals cannot substitute for a loop ledger.
Current positive composition evidence uses isolated copies of retained accepted
child receipts with a fake API and explicit synthetic Lease identity; it proves
no live Pod, inference, runtime acceptance or browser milestone.

### Native Stage outcome reservation and Job composition

The independent initial outcome attempt now composes retained-input preparation,
its own reservation and exact consumed Project bypass, suspended read-only Job
creation, UID binding and activation under the original renewable Project Lease.
The native Job uses `StageOutcomeCheck`, explicit independent verifier caps,
`stage-outcome-checkout` at the retained integrated commit, and the original
Stage owner. It never constructs a Task surrogate or stores outcome state in
`PlannerExecution`. Shared binding/start mechanics select the actual outcome
slot and persist transitions through `OutcomeExecutionStore`. Signed transport,
credential identities, workspace UID and the complete normalized suspended Job
specification must match before writes; recovery preserves the original token.

Receipt capacity remains shared between Task checks and Stage outcomes. New
native worker observations also retain nonterminal/deleting Jobs, active Pods,
late work after settlement and orphaned Pods. Original Project member UIDs and
retained Job names supply membership when mutable labels disappear. Current
protected workers do not count twice; ambiguous or settled late work holds new
admission. Job, Pod, Stage, Task and Project version fences and cancellation
remain mandatory. Terminal inactive history alone does not hold new admission.
These observations establish no future absence guarantee or repair authority.

Named endpoint capacity preflight runs before new outcome intent/reservation and
before later mutation checks. Suspended/deleting Jobs and live Pods, including
orphaned Pods and terminal Jobs with active Pods, occupy endpoint slots. Exact
existing Job UID may recover its own occupied slot. Endpoint labels or retained
profile annotations identify workers; the latter retain occupancy when labels
are missing. Endpoint financial validation honors only the consumed grant for
the exact protected native outcome attempt. It does not authorize an unclaimed
flag, another role's grant, a replaced owner, missing protection or pending usage.
The native Project cap remains strict at equality without its valid bypass;
Stage holds and worker limits remain independent of that financial grant.

Normal reconciliation observes `OutcomeDispatchReady` separately from retained
intent and Stage `Ready`. A started outcome Job does not accept its Stage.
Before/after write interruptions cover Requested, reservation, creation intent,
Job creation, binding, activation and bypass claim. A durable creation intent
without a retained Job never recreates that Job; original stopped-work recovery
remains necessary. Lost committed responses recover observed state and preserve
attempt identity, timestamps, token, reservation and planner status.

The new controller composition evidence still uses isolated original accepted
child Git receipts, a fake API, and explicit synthetic Lease/Job UID and API
Job defaults. It does not qualify live API Lease acquisition, worker Pods,
inference, actual monetary completion, runtime acceptance or browser behavior.
Production dispatch remains disabled. Native outcome completion and original
stop/cleanup/archive composition are described below. An immutable verification/repair loop ledger,
accepted Stage/Project publication, nested accepted Stage evidence and the full
runtime/UI/adoption/release matrix remain unfinished.

### Native Stage outcome completion and original accounting recovery

Normal reconciliation handles a dispatched outcome before new admission and
owner deletion. Completion uses its own verification slot, retained original
input and accepted-child evidence, and the original Project cleanup Lease.
Dispatch flags, endpoint readiness and new billing/admission holds cannot strand
that charge. A suspended, unactivated original Job remains on the independently
gated dispatch path; completion does not grant activation or renew credentials.

Original Job UID, owner, attempt, reservation labels and financial provenance
must match. Terminal conditions require zero active count and a bounded original
Pod inventory with terminal phases, unambiguous controller identity, object
UID/resourceVersion fences and a second membership observation. An appearing Pod
invalidates stopped-work or absence authority. These checks recur at output,
status and archive boundaries; they do not establish future absence guarantees.

A new revision counts check attempts from 1 again, and the Pods of the replaced
revision's check remain. A Pod is another run's only if its controlling Job and all
four labels that the Job controller sets name that other Stage or Task Job. With one
of them missing, or naming this run, it is ambiguous and holds the run.

Retained Git output wins over runtime transport. Missing or invalid runtime
transport for a terminal original Job retains a failed output with conservative
usage from its pinned reservation and endpoint. Missing original Job and output
retain Unknown without fabricating output, success or a Job UID. Lost binding
recovers original accounting identity, including terminal/deleting Jobs, without
activation. Pending usage recovery checks the original retained input and any
published output before acknowledgement; missing authority holds the transaction.

Exact outcome usage uses the shared Project pending transaction and original
ancestry. The immutable outcome charge archive must match the acknowledged own
receipt and prove original stopped work before releasing the consumed bypass or
memory reservation. Before/after interruptions exercise output publication,
Project pending debit, outcome acknowledgement, pending clearance and bypass
release. Newer grants survive release. Planner status remains separate.

Late original work after Unknown is authenticated and stopped under cleanup
authority with UID/version deletion preconditions. Its terminal receipt and
charge remain immutable. Started deleting owners retain the same cleanup and
archive authority. Outcome reservations prevent accounting finalizer removal
until settlement and exact archive proof. Unstarted reserved deletion, repair,
replacement and the verification/repair loop ledger still require further work.

## Reserved unstarted outcome cleanup and exact planner charges (2026-10-03)

Reserved outcome intent on a deleting Stage can settle at known zero only while
the original protected Project cleanup Lease remains held, the original retained
input remains readable, no retained output exists, and repeated bounded Job/Pod
observations positively prove absence. Any Job or matching Pod, including a
terminal one, holds this path. An already-recorded dispatch remains conservative.
The controller retains the zero-charge terminal receipt and immutable outcome
archive before releasing its reservation or removing accounting protection.
Interrupted terminal, pending-usage, acknowledgement and clear writes recover
through the original transaction. Unreserved intent cleanup remains unfinished.

`StagePlannerExecution.settledCostCents` now retains the exact charged Project
transaction amount. The shared embedded field preserves the outcome receipt's
existing JSON shape. Its value requires a terminal settlement acknowledgement,
is nonnegative and cannot change within an execution identity. Historical
planner receipts without this field remain readable; their missing charge does
not authorize an archive or imply zero cost.

New Stage pending transactions additionally retain `sourceCostRecorded: true`
with the exact source charge in the atomic Project debit. This distinguishes
an explicitly recorded zero from historical planner transactions whose missing
amount previously decoded as zero. Such historical pending transactions hold
acknowledgement and remain inspectable; recovery does not infer a charge from
the aggregate Project tally or silently clear missing history. Existing Task
and Stage outcome transaction formats retain their earlier recovery support.

New planner inputs use version 2 and retain the complete original Project-to-Stage
ancestry. Version 1 inputs remain readable without asserted ancestry. Attribution
requires the version 2 chain, including its final owner edge. Current planning
and publication reconstruct that chain from authoritative containment reads;
historical completion reads immutable ownership and retained input without
requiring a mutable goal or plan to remain current.

`planner-settlement.json` retains the exact authoring receipt and original
ancestry under a direct create-only reference in
`refs/tide/stage-planner-settlements/<owner-hash>/<execution-hash>`. Its commit
has the original input commit as its sole parent. Readers require exact regular
files, bounded canonical field names, complete input/output lineage and the
original charge, including conservative coverage of uncertain started work.
Normal started planner output completion retains this archive under the original
Lease after clearing pending usage and before releasing its consumed bypass
claim or reservation. Publication observes the archived original charge; neither
the archive nor planner completion establishes Stage acceptance.

An already settled historical planner without an exact charge can continue
recovery only when its execution ID, target revision and plan digest match the
producer of the currently admitted plan. Recovery preserves the original missing
charge and does not create an archive. Existing materialization checks still
apply. This compatibility path cannot authorize a new plan or contribute exact
cost evidence to a verification/repair loop.

Archive authority requires stopped original work with bounded Pod membership and
object identity fences. A contradictory terminal Job observation with a positive
active count holds output publication and accounting before either advances.
Kubernetes 1.36 rejects persisting that contradictory status; its regression
coverage therefore uses an explicitly synthetic reader fault over actual API
objects. These observations do not guarantee future absence or grant new work.

The immutable verification/repair loop ledger, loop-wide live coverage and exact
repair association remain unfinished. Planner Unknown-without-output and deleting
owner archive composition, predecessor replacement, historical charge gaps,
Stage acceptance, nested acceptance and the independent Project final-goal check
also require further work. The qualification packet is
[stage-outcome-unstarted-and-planner-charge.json](evidence/stage-outcome-unstarted-and-planner-charge.json).

Approved native criteria, commands and artifacts are retained as verifier
evidence. They do not independently accept the Stage. Current controller
composition qualification uses isolated original accepted-child Git evidence,
fake API objects and explicit synthetic Lease/Job identities. Actual API/Kind
outcome completion, worker inference, Stage/Project accepted publication, browser
behavior and the complete adoption/release matrix remain unqualified.

### Immutable verification-loop membership (development qualification)

`VerificationLoopWriter` retains the first independent evaluation's original
intent before its reservation, bypass claim or Job. Each canonical version 1
`verification-loop.json` adds one exact execution member through a create-only
reference in `refs/tide/stage-verification-loops/<loop-owner-hash>/<slot-hash>`.
The owner hash binds Stage UID and the first outcome execution ID; the slot hash
binds the sequence number. The first commit has its retained input as its sole
parent. Later commits have the preceding event and their own input as parents.
There is no mutable head or persisted financial tally.

Readers bound namespace inventory, individual and aggregate bytes, require a
gap-free sequence and exact native input identities, and reject malformed or
noncanonical JSON, indirect references, nonregular files and changed lineage.
Membership is detached from mutable desired scope. Its cost projection reads
only the exact members' immutable role settlement archives, once each; missing
charge evidence remains an error and unrelated descendant spend is excluded.
Financial admission, pending-usage recovery, stopped-work coverage and current
original Project Lease authority remain mandatory caller obligations.

Initial outcome controller preparation publishes membership after the retained
Requested intent and before financial admission. Reservation and all subsequent
Job mutation boundaries authenticate the same membership. A lost authority
observation after native publication returns no usable result; retry recovers
the original event, input, execution ID and start time before reserving once.
Time comparisons preserve API/Git timestamp equality across location decoding.

The storage reader also validates repair association with acknowledged retained
repairable findings, original ancestry and repair limits. Repair plans must
match their exact native planner proposal, input, terminal output, acknowledged
charge, behavioral digest, document, manifest, prompts and base lineage.
Isolated provenance checks and a native all-role repair storage cohort are
qualified. Original-loop financial projection and budget/duration admission now
have native component qualification with synthetic API publication cuts. Initial
outcome controller dispatch composes these constraints under its original Project
Lease. Repair dispatch and actual live financial qualification remain unfinished. Initial controller dispatch remains
limited to attempt one. Membership or its cost projection does not establish
Stage acceptance or complete A01. The qualification packet is
[stage-verification-loop-initial-membership.json](evidence/stage-verification-loop-initial-membership.json).

New membership also requires absence of its exact native output and charge
references for every role, before and after authority callbacks. Existing paid
membership retries preserve their original events. A native output or archive
cannot be retroactively assigned to a new loop member.

`StageVerificationLoopAccounting` reads original member inputs, charge archives,
protected API acknowledgements, Project reservation evidence and local coverage.
It counts each original charge once and covers live members conservatively by
the maximum of reservation evidence and authenticated retained terminal usage,
including usage that precedes API publication. Missing or conflicting original
evidence holds the complete projection. Project pending usage must first recover
through the existing protocol; this reader writes no reservation or cost tally.
Authority callbacks receive detached objects. All source UIDs and versions are
refetched after native projection and remaining time consumes the same original
deadline across both fenced reads.

Component admission permits equality with the first input's verification budget,
preserves durable retry coverage, rejects charged or deleting candidates and
requires the original worker cap plus explicitly supplied Job grace to fit the
remaining original duration. Mutable desired policy cannot enlarge either limit.
Project strict caps, executor envelopes and current gates remain caller obligations.
The financial fixture retains all five native roles with original charges of
5, 7, 11, 13 and 17 cents, a 53-cent loop budget and a one-hour duration. Its API
acknowledgements, Project aggregate tally, Jobs and authority remain synthetic;
publication cuts do not establish permitted API lifecycle rewinds.

Initial outcome dispatch now composes financial admission before reservation and
at bypass, Job construction, creation-intent publication, creation, UID binding
and activation checks. The clock used to retain the original intent also supplies
loop admission, with time.Now as the production default. Connected-clock tests
hold expiry before reservation, after reservation, after creation intent and after
binding. Retained coverage and conservative creation receipts remain intact, and
created Jobs remain suspended. Budget equality and nonmember reservations are
permitted; over-budget coverage and insufficient remaining time hold. An original
Project bypass does not waive the retained loop budget. Removing the financial
gate reproduces six admission failures while the positive cases remain admitted.

New initial inputs reserve activation time before pinning their worker cap. The
activation allowance is the lesser of the existing five-minute activation window
and one quarter of the whole-second loop duration. Job grace remains 60 seconds;
the worker cap is the lesser of its existing verifier default and the remaining
duration after those allowances. A two-minute loop therefore retains a 30-second
worker and a 90-second Job deadline, with 30 seconds left for activation. The
one-hour default leaves a check 3240 of the 3600 seconds that it may have. Durations without room for
a positive worker hold before creating intent. Existing retained inputs and Job
contracts remain immutable; completion continues to use their original evidence.

Expiry does not gate completion or charge recovery. An expired original loop can
still settle its exact retained terminal usage once through the existing pending
usage protocol. Accounting readiness is also checked at the beginning and end of
each projection so recovery starting during the authority callback holds admission.
Qualification uses native Git inputs and fake API/Lease/Job composition. Actual
API/Kind financial writes, repair, provider billing and Stage acceptance remain
unqualified. The earlier financial packet preserves the unconnected test-clock
scaffold as historical evidence; the connected clock and mutation checks supersede
that coverage gap. See
[stage-verification-loop-dispatch-finance.json](evidence/stage-verification-loop-dispatch-finance.json)
and the earlier component packet,
[stage-verification-loop-financial-admission.json](evidence/stage-verification-loop-financial-admission.json).

Repair executor and Task-check members additionally require the executor input's
exact direct native retention, sole regular snapshot and original pinned prompt
bytes. The native reference scanner preserves the Task input namespace's 40-digit
commit slot format and the other namespaces' 64-digit digest slots. Historical
Task input readers retain their existing compatibility behavior.

Repair Task material is reconstructed from the exact charged planner's native
proposal, including the derived name, child key and authored Task spec. Resolved
dependencies are checked separately against native accepted prerequisite inputs,
their exact acceptance references, revision and integrated commits contained in
the execution base. No-work outcome inputs round-trip their pinned evidence bytes
using encoding/json's byte-slice representation while preserving strict field
validation. The storage cohort retains five explicit members and their exact
charges: first outcome, repair planner, executor, Task check and second outcome.
Missing any role archive holds the cost projection; raising desired repair policy
does not rewrite the original zero-repair limit. These checks use real native Git
records with synthetic API charge acknowledgements and Job identities. They do
not qualify live repair dispatch, original Project debit or Lease ownership,
loop-wide financial admission, Stage acceptance or A01. The packet is
[stage-verification-loop-repair-cohort.json](evidence/stage-verification-loop-repair-cohort.json).

### Accepted result delivery (2026-12-23)

A Project accepted under Stages (`StageReady=True`, `StageProjectAccepted`)
delivers its result to the Project remote. Acceptance and delivery are
distinct facts: delivery reads acceptance, never changes it, and an accepted
Project that cannot deliver stays accepted.

- **What is pushed.** `ObserveAcceptedProject` returns the commit the root
  outcomes checked (each root record's `CheckedCommit`; the one containing
  every other, failing closed if they diverge). That exact commit is pushed to
  `refs/heads/<status.git.branchName>`, even if the integration branch has
  since moved.
- **One Job per accepted commit.** The Project reconciler creates
  `tide-deliver-<sha256(uid NUL commit)[:41]>`, owned by the Project, from the
  clone Job's pod boundary (tide-push ServiceAccount, Project credential
  Secret, workspace subPath, termination-message envelope), labelled
  `tideproject.k8s/delivery=true`, `backoffLimit: 2`, a 600 s deadline and a
  pod failure policy that fails the Job at once on a deterministic refusal
  (exit 2, 10, 11, 12). A restarted manager finds the same Job. New delivery
  Jobs need `stageDispatchEnabled`; a paused manager parks `DeliveryPaused`.
- **The push.** `tide-push --mode=deliver` requires the commit on the local
  run branch, scans every commit from the base or last delivered commit to it
  with gitleaks (each against its first parent, so a secret added and later
  removed still blocks), then pushes `<commit>:refs/heads/<branch>` without
  force. With a lease (`--last-pushed-sha`, the previous
  `status.delivery.commit`) the remote must name it, enforced server-side by
  the push; without one the remote branch must be absent. A remote already
  naming the commit reports `already-delivered`.
- **Recording.** Only a succeeded Job whose termination envelope is a
  `DeliveryResult` naming this Project UID, run branch and commit, with exit 0
  and no refusal reason, records `status.delivery` (commit, ref,
  deliveredAt) and `Delivered=True`, with an optimistic lock, then removes the
  Job. A running Job is `DeliveryPending` (a wait). A failed Job parks with
  `DeliveryLeaseRejected`, `DeliveryLeakDetected`, `DeliveryAuthFailed`,
  `DeliveryTimedOut` or `DeliveryFailed`; a success without a matching
  result parks `DeliveryUnverified`. Each parked Job is kept as the outcome;
  the operator fixes the cause and deletes it to retry. Missing repository,
  run branch, base, commit or image parks `DeliveryUnavailable`.

Alternatives considered and rejected:

- **Reuse `--mode=push`.** It commits named artifact paths through the run
  worktree with a W11 commit message. Under Stages that worktree is stale
  (Task acceptance moves the bare repository's branch only), so a push-mode
  commit could revert integrated work.
- **Push the integration tip.** The tip can move past what the root outcomes
  verified; delivering it would publish unverified work under an accepted
  Project.
- **Force push.** It would overwrite operator or reviewer commits on the
  remote branch; a lease rejection is the safe outcome and names the cause.
- **Have the controller push or read the remote.** The manager never holds
  Project credentials; the in-namespace Job is the only reader of the Secret,
  as for clone and proposal fetch.
- **Re-push on every reconcile and rely on idempotence.** Each push spends a
  pod and a remote round-trip, and a lease mismatch would recur forever; the
  recorded delivery and deterministic Job name make it once per commit.

### Provider billing halt (2026-12-23)

Provider credit or quota exhaustion sets `BillingHalt=True` (reason
`CreditBalanceTooLow`) on the Project, holding every new Stage dispatch while
running work settles. The signal crosses three boundaries, each reading only
the one before it:

1. credproxy's route classifier (`IsBillingExhaustion` in
   `internal/credproxy/providers.go`) is the only reader of provider error
   shapes. It marks the real classified response, and every response its
   per-pod latch short-circuits afterwards, with `X-Tide-Billing-Halt: true`.
2. The worker searches a failed model call's exception cause chain for that
   header on the provider SDK's response and starts `EnvelopeOut.Reason` with
   `billing-halt:`. `pkg/dispatch/testdata/billing_halt_golden.json` pins the
   header and prefix for both languages.
3. Each Stage completion path (planner, Task executor, Task check, Stage
   outcome) passes its authenticated output, after the stopped-execution and
   retained-input checks, to `haltProjectOnBillingExhaustion`. It re-reads the
   Project, requires the UID the owner pins, and patches the condition with an
   optimistic lock. A changed Project fails the completion step, which retries.
   The failed attempt settles its own charge as before; the halt never
   replaces settlement.

Evidence from a dispatch that started before the Project's
`tideproject.k8s/billing-resumed-at` annotation is stale and ignored. A missing
dispatch time or an unparseable annotation stamps the halt. `tide resume
<project> --namespace <namespace> --billing --project-uid <uid>` stamps the
annotation, then sets the condition False (`BillingResumed`). The existing hold
readers treat True or Unknown as held and False as cleared. The annotation uses the operator's clock;
a skew larger than the gap between resume and the next dispatch could hide one
exhaustion, and the following dispatch halts again.

Alternatives considered and rejected:

- **Match provider wording in the reason** (the removed hierarchy's
  `"credit balance"` substring). Provider messages change without notice, the
  OpenAI quota and rate-limit errors share HTTP 429, and the match would put a
  second provider-specific classifier in the controller.
- **Add a `terminalReason` value.** The five-value enum is closed and
  validated by both languages; a billing outcome is still a tool failure, and
  the prefix is additive on a free-text field.
- **Have credproxy write the halt.** credproxy runs inside the dispatch pod
  with no Kubernetes credentials by design; giving it Project write access
  would widen the pod's authority for one condition.
- **Auto-clear by probing the provider balance.** A probe spends or needs
  provider-specific endpoints, and a refilled account is an operator fact.

### A failure holds only its dependents (2026-12-23)

A failed Task never satisfies a prerequisite, so work that depends on it holds
until a rescope replaces the revision. Independent Tasks and independent Stages
continue, and no setting changes that. `Project.spec.failureProfile`,
`policy.failure` and the `FailureHalt` condition were removed: nothing read the
settings and nothing set the condition.

Alternatives considered and rejected:

- **Hold only the failing Stage when `conservative`.** It saves the spend on
  Tasks a rescope supersedes, but hides later failures until after the rescope.
- **Hold the whole Project.** It stops unrelated work.
- **Keep the field with `strict` as its only value.** A setting with one legal
  value says nothing.
