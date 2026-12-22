# Legacy hierarchy removal

Decision record, 2026-12-18. The Milestone → Phase → Plan → Task → Wave
orchestration is removed. The only execution model is
`Project → Stage → optional nested Stages → Tasks`
([stage-adoption-spec.md](stage-adoption-spec.md)). This record covers what
`topologyMode` now means, how stored legacy objects behave, and the CRD and
storage consequences.

## `spec.topologyMode`

`topologyMode` stays an immutable Project field with the enum `legacy;stages`.

- **Create** requires `stages`. The Project validating webhook rejects any other
  value, absence included:
  `spec.topologyMode must be "stages": the Milestone/Phase/Plan/Wave hierarchy was removed`.
- **Absent or `legacy`** marks a Project of the removed hierarchy.
  `ProjectTopologyMode.Effective()` still maps absence to `legacy`, so a stored
  object is classified the same way it was when it was written.
- `legacy` stays in the enum only so that stored objects keep passing schema
  validation on update and delete. No code path admits it.

Rejected alternatives:

- **Default absent to `stages`.** That would silently reinterpret every stored
  legacy Project as a Stage Project with no root admission record, and the
  Stage reconciler would start bootstrapping workspaces for it. Silent conversion
  is the failure mode this decision exists to prevent.
- **Drop `legacy` from the enum.** An update to a stored legacy Project, such as
  removing a finalizer during deletion, would then fail schema validation, and
  the object could never be cleaned up.
- **Drop the field and infer topology from Stage objects.** Identity would then
  depend on the existence of child objects, not on an immutable declaration on
  the Project.

## Stored legacy objects

Nothing is converted, and nothing is dropped from accounting.

| Object | Admission (create) | Controller | Deletion |
| --- | --- | --- | --- |
| Project without `topologyMode: stages` | rejected | `Ready=False`, reason `LegacyTopologyUnsupported`, never dispatched | finalizer released as before |
| Task without `spec.stageRef` | rejected: `spec.stageRef is required` | `Ready=False`, reason `LegacyTopologyUnsupported`, never dispatched | finalizer released; its reservation is released |
| Milestone, Phase, Plan, Wave, Import | kind not served | no controller | see storage below |

The condition message names the migration path: import the committed artifacts
with `tide stage-import` into a new Stage Project, or recreate the work, then
delete the legacy object.

Accounting:

- Budget settlement for usage whose source kind is Milestone, Phase, Plan or Wave
  fails closed with an error. The usage is never treated as settled or
  refunded.
- A stored Project's `status.budget` and `PendingUsage` are still finished by
  the shared Project path before refusal, so recorded spend stays visible.
- `tide approve`, `reject` and `resume` refuse a legacy Project before writing. `tide watch`
  reports it as unsupported. `rescope` and `cull` address only Stage objects.
  No CLI verb reads or rewrites a legacy tree.
- The dashboard answers a legacy Project read with
  422 `legacy topology is unsupported`, and the workbench picker disables it.

Rejected alternatives:

- **Automatic migration into Stages.** A legacy plan lacks the sealed revision,
  acceptance criteria and UID-checked references a Stage requires. Any
  conversion would invent approvals that never happened. `tide stage-import` is
  the reviewed, explicit path.
- **Delete legacy objects on upgrade.** This would destroy spend history and
  retained refs without a human decision.
- **Keep the legacy reconcilers read-only.** They are most of the controller
  package and would keep the dual-mode branches alive. Refusing at the shared
  Project and Task entry points gives the same safety for far less code.

## CRDs and storage

- The Milestone, Phase, Plan and Wave CRDs are no longer generated, packaged or
  served. Both `config/crd/bases` and `charts/tide-crds` drop them.
- `charts/tide-crds` ships every CRD with `helm.sh/resource-policy: keep`. A
  `helm upgrade` therefore leaves already-installed legacy CRDs, and every stored
  object of those kinds, in the cluster. The manager no longer watches them and
  has no RBAC for them.
- Removing them is an explicit operator step, after any Stage imports are
  reviewed:

  ```sh
  kubectl delete crd milestones.tideproject.k8s phases.tideproject.k8s \
    plans.tideproject.k8s waves.tideproject.k8s
  ```

  The step deletes every stored object of those kinds. It is irreversible.
- Project and Task stay at the single served and stored version `v1alpha3`. No
  conversion webhook exists, and none is needed: stored Projects and Tasks
  still decode.
- Several Project spec fields are removed from the schema: `gates`,
  `verification`, `planAdmission` and `importSource`. So are the
  `milestone`/`phase`/`plan` members of `subagent.levels` and
  `fanout.{project,milestone,phase}`, and `pauseBetweenWaves`. Structural-schema
  pruning drops these fields from a stored legacy Project the next time it is
  read. Only refused objects carry them, so no reconciled behaviour changes.
  `Task.spec.planRef` is kept so that stored Tasks still describe their former
  parent.
- `Rung`, `PromotionTarget.Level` and `ShadowPairRef.Rung` now accept only
  `task`. Planner-rung shadow pairs are removed with the planners they measured.
- Creating a Project now requires Stage admission for its namespace
  (`stageAdmissionEnabled`). Without it, a Stage Project waits at
  `StageReady=False` with reason `StageRuntimeUnavailable`. In a manager where
  admission is off, no new work can start.

## Configuration

Manager config ignores `maxConcurrentReconciles.{milestone,phase,plan,wave}` and
`plannerConcurrency`, because `config.Load` reads YAML non-strictly. The chart
augment script no longer renders the
`--default-file-touch-mode`, `TIDE_IMPORT_IMAGE` and
`TIDE_DEFAULT_{MODEL,VENDOR}_{MILESTONE,PHASE,PLAN}` wiring. `values.yaml` is a
fixed contract and is not edited here, so its keys for these settings remain
until that contract changes.
