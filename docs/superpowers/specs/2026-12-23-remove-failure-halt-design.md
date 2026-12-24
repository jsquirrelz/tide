# Design: remove `failureProfile` and `FailureHalt`

**Status:** approved 2026-12-23.
**Size:** a small change: one deleted concept across the API, controller, worker model, tests and docs.

## Intent

When work fails, work that does not depend on it continues. That is the rule
for every Project and Stage, with no setting to change it.

TIDE already behaves this way. A failed Task never satisfies a prerequisite, so
its dependents hold and everything else dispatches. `conservative` promises a
second behavior, a halt of all new dispatch, that no code provides:
`Project.spec.failureProfile` has no reader, and a Stage's
`policy.failure.profile` is resolved and recorded but never acted on. Nothing
sets `FailureHalt`, and its documented recovery, `tide resume --retry-failed`,
does not exist.

## Goals

- The API offers no failure setting, and no document promises one.
- `FailureHalt` and its reason, annotation, checks and metric label are gone.
- Dispatch behavior does not change.

## Non-goals

- `BillingHalt`, `VerifyHalt` and `BudgetBlocked` keep their scope and
  clearing rules. A blocked verdict or exhausted credit still holds the whole
  Project.
- Recovery does not change: `tide rescope` replaces the revision that holds a
  failed Task.
- The other findings below are not fixed here.

## Behavior

| A Task in Stage `api` fails | Result |
|---|---|
| Work that depends on it | Holds until a rescope replaces the revision |
| Independent Tasks in `api` | Continue |
| Independent Stages such as `ui` | Continue |
| Acceptance of `api` and the Project | Not possible until `api` is rescoped |

Independent Tasks in `api` can finish and then be superseded by that rescope.
This cost is accepted: they show every failure before the replacement plan is
written, and the budget caps still bound the spend.

## Approaches

1. **Remove the setting and the halt (chosen).** The wanted behavior already
   exists, so there is no trigger to define and nothing to clear.
2. **Make `conservative` hold only the failing Stage.** It saves the spend on
   Tasks that a rescope supersedes. It also adds a hold and a way to clear it,
   and hides later failures in that Stage until after the rescope.
3. **Halt the whole Project, or whichever scope set `conservative`.** Rejected:
   it stops unrelated work.
4. **Keep the field and allow only `strict`.** Saved policy would stay
   compatible, but a setting with one legal value says nothing, and no saved
   Stage work needs the compatibility.

## Compatibility

A Stage's policy digest covers `policy.failure`, and retained inputs are decoded
with unknown fields refused. After this change, Stage work recorded by an
earlier build no longer matches its digest or decodes, and is refused.

No migration is provided, because no such work is known to exist outside
development. Stages are in no release (`v0.0.11` has no Stage type) and not on
`main`, and the qualification cluster holds no Project, Stage or Task. This has
to land before the first release that contains Stages; afterwards the same
removal needs a migration.

`failureProfile` itself shipped in `v0.0.11`. `kubectl apply` reports a manifest
that still sets it as an unknown field; a client that does not request strict
field validation has the value dropped. Projects from that release are already
refused because they use the removed hierarchy.

## Changes

- **API:** delete `ProjectSpec.FailureProfile`, `FailureProfileType`,
  `StagePolicy.Failure`, `StageFailurePolicy`, `ConditionFailureHalt`,
  `ReasonTaskFailedHalt` and `AnnotationFailureResumedAt`. Delete the unused
  `ConditionSuccessionBlocked`, `ReasonChildFailed`,
  `ReasonChildrenProgressing`, `ReasonReporterFailed` and
  `ReasonPlannerFailed`, whose comments send operators to
  `--retry-failed`. Correct the remaining comments that name the halt.
- **Policy:** drop the `failure` default, override and validation in
  `internal/stage/policy.go` and `policy_validation.go`.
- **Holds:** drop `FailureHalt` from `ExecutionHoldConditions` and
  `checkDispatchHolds`; delete `failure_halt.go` and its test. The order and
  intervals of the remaining holds do not change.
- **Metric:** `tide_projects_blocked` loses `reason="failure_halt"`, which could
  only report a condition nothing sets.
- **Generated:** CRDs, DeepCopy code, chart CRDs, the worker's Stage planner
  model and the shared wire goldens, each through its own generator.
  `charts/tide/values.yaml` does not change.
- **Docs and examples:** `project-authoring.md`, `observability.md`,
  `stage-contract.md`, `stage-schema.md` and the dogfood example.
  `stage-schema.md` records this decision in place of the open question.
  Dated history (the adoption record and evidence) stays as written.
- **Qualification kit:** drop the `FailureHalt` and `TaskFailedHalt`
  expectations from `scripts/stage-qualification-failure`, after the
  billing-halt procedure being added to the same files has merged.

## Verification

- Written first and seen failing: a Project that sets `failureProfile` and a
  Stage that sets `policy.failure` are refused under strict field validation,
  and a resolved policy carries no `failure` entry.
- A test pins the rule itself: after a Task fails, its dependent holds while an
  independent sibling and an independent Stage dispatch. An existing test that
  already covers a case is extended, not copied.
- Tests that use `FailureHalt` only as a sample hold move to a hold that
  remains, so each still covers its original path.
- A search for the removed names returns only dated history and this document.
- The full gate runs once, serially. The change alters the manager and worker
  images, so it lands before the pending live sweep. One sweep then qualifies
  both.

## Found beside it, not fixed here

The same defect, a documented setting that no code reads, also affects:

- `maxAttemptsPerTask`: a Stage Task executor runs once per revision.
- `git.leaksConfigRef`: documented as overriding the secret-scan rules, but the
  embedded rules always apply.
- `providers[].tokensPerMinute`: documented as a rate cap.

These came from checking whether non-test Go code names each API field. A field
that shares its name with another type's field can escape that check, so the
list may be incomplete. Each needs its own decision to build or remove it.
