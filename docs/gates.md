# TIDE Gates

Operator vocabulary for the human checkpoints in a Stage Project. A Stage has
one gate: approval of its exact plan revision before its children are
admitted. Approval, completion, verification, integration and acceptance stay
distinct facts; approving a revision proves none of the others.

The schema authority is [stage-schema.md](design/tide-reimagined/stage-schema.md).
The fixed Milestone/Phase/Plan gate policy (`spec.gates`) was removed with that
hierarchy; see [legacy-hierarchy-removal.md](design/tide-reimagined/legacy-hierarchy-removal.md).

## Approval policy

Approval is a Stage policy member, set project-wide in `spec.stageDefaults` or
overridden on a Stage:

```yaml
apiVersion: tideproject.k8s/v1alpha3
kind: Project
metadata:
  name: hello-tide
spec:
  schemaRevision: v1alpha3
  topologyMode: stages
  stageDefaults:
    approval:
      mode: required
```

| `approval.mode` | Semantics |
| --------------- | --------- |
| `automatic` (default) | A published plan revision proceeds to child admission without a human record. Historical approval records are ignored. |
| `required` | Child admission waits for an approval record bound to the current revision. The Stage reports `Ready=False` with reason `ApprovalRequired`. |

A required ancestor cannot be waived by a descendant: every containing Stage is
evaluated at its own effective policy, so a nested `automatic` override does not
skip an ancestor's `required`.

## Approving a revision

Approval never discovers its target. List the pending candidates, inspect one,
then approve it by exact identity:

```bash
tide approve my-project --namespace team    # lists unapproved revisions; approves nothing
tide plan show my-project --namespace team  # prints the plan, and what to look at first
tide plan diff my-project --namespace team  # prints what the newest revision changed
tide approve stage/my-stage --namespace team \
  --revision 2 --digest '<plan-digest>' --actor '<operator-label>' \
  --expected-uid '<stage-uid>' --project-uid '<project-uid>' \
  --generation '<observed-metadata-generation>'
```

The command writes `status.approval` on the Stage, binding the Stage and Project
UIDs, revision, plan digest, reviewed artifact hash and effective-policy digest.
It fences the Stage's `metadata.generation`, not its resourceVersion, which a
running Stage's status writes change every few seconds; `--resource-version` is
accepted and ignored with a warning. A rescope creates a new revision, so
an older approval no longer matches it. See
[the `approve` reference](cli.md#36-approve--signal-approval-of-a-human-gated-checkpoint)
for flags, RBAC and listing limits.

The controller rechecks the record against the current revision, content,
policy, admission and holds before it admits children. A stale or mismatched
record is treated as absent.

## Sending a plan back

When the plan needs work, say what has to change instead of approving it:

```bash
tide request-changes stage/my-stage --namespace team \
  --revision 1 --digest '<plan-digest>' --actor '<operator-label>' \
  --expected-uid '<stage-uid>' --project-uid '<project-uid>' \
  --generation '<observed-metadata-generation>' --feedback-file review.md
```

The planner revises that plan and publishes the next revision, which waits for
its own approval. No Task starts meanwhile, and the refused revision can no
longer be approved. The Stage reports `PlanChangesRequested` until the new plan
arrives. See [the reference](cli.md#send-a-plan-back-instead-request-changes) for
what can be sent back.

## Other human holds

These are not approval gates, but each stops work until a human acts:

| Hold | Signal | Release |
| ---- | ------ | ------- |
| Verification blocked | `StageVerificationBlocked` on the Project; `tide watch` prints the recovery command | `tide resume stage/<name>` or `task/<name>` with the exact identity flags ([resume](cli.md#39-resume--release-a-verification-hold)). For a confirmed in-scope dispute, [request Task repair](cli.md#return-a-disputed-task-with-repair-task) separately. |
| Repair exhausted with `verification.onExhaustion: requireApproval` | Stage reason `StageRepairApprovalRequired` | Review the retained findings, then rescope or cull the revision |
| Budget cap reached | `Status.phase=BudgetExceeded` | Raise `spec.budget`, or `kubectl annotate project <name> tideproject.k8s/bypass-budget=true` |
| Push lease rejected | `Status.phase=PushLeaseFailed` | `kubectl annotate project <name> tideproject.k8s/bypass-push-lease=true` |

To replace or end a revision instead of approving it, use
[`tide rescope`](cli.md#310-rescope--replace-a-stage-revision) or
[`tide cull`](cli.md#311-cull--end-a-stage-revision-or-hold-a-stage-task).
`tide cancel <project> --force` deletes the Project and cascades to its Stages
and Tasks.

The dashboard is read-only. It offers these commands as copy-to-clipboard text;
copying submits nothing.
