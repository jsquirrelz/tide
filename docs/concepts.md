# TIDE Concepts

**Audience:** Operators learning TIDE's mental model before authoring their first Project.

**Status:** complements [README.md](../README.md) with operator-readable framings of the Stage model, dependency ordering, the distinct facts a run records, and the water metaphor. The specification is [stage-adoption-spec.md](design/tide-reimagined/stage-adoption-spec.md).

**Scope of this doc:**

- Projects, Stages and Tasks: what each *is* in operator terms (not what its CRD field looks like).
- How dependency edges, not depth, decide what runs next.
- Why approval, completion, verification, integration and acceptance are separate facts.
- The water metaphor mapped to operator-visible behaviors.
- Where to go next once the mental model clicks.

## Project, Stage, Task

A TIDE run is `Project → Stage → optional nested Stages → Tasks`. You author the Project; TIDE plans the rest, Stage by Stage.

- **Project.** Your outcome statement: *"Add OpenAI provider support to TIDE."* You apply a `Project` with `topologyMode: stages`, an outcome prompt, a target git remote, credentials and a budget. The Project holds project-wide policies (`stageDefaults`) and limits (`stageLimits`).
- **Stage.** A durable, bounded outcome with context, acceptance criteria, policies and owned work. A Stage plans a revision of its children: more Stages, or executable Tasks. Nesting is optional. A small Project can run with one Stage and a few Tasks; a larger one adds Stages wherever separate planning, ownership, budget, integration or acceptance is useful.
- **Task.** The executable unit of work: small enough to finish in one subagent pass, large enough to be meaningful. Each Task belongs to exactly one Stage and produces a candidate change that is checked independently.

Each Stage has a stable identity, independent of its title, position and plan revision. References carry `{kind, name, uid}`; a same-name object with a different UID is a different scope.

Behavior follows declared policies, never depth. Planning, approval, verification, integration and failure handling are Stage policy members (`planning`, `approval`, `verification`, `integration`, `failure`). A Stage inherits them from its ancestors and `stageDefaults` unless it overrides a member.

## Dependencies decide order

Containment is not a timeline. Siblings run concurrently unless a dependency edge says otherwise.

- **Planning prerequisites** say what must exist before a Stage can plan: an admitted plan or accepted work elsewhere in the Project.
- **Execution dependencies** say what must be *accepted* before a Stage or Task can run. A dependency names a specific revision; work waits until that revision's evidence is accepted.

TIDE rejects self-dependencies, cycles, cross-Project references and dependencies that would make completion impossible. Dependencies do not grant ownership.

## Revisions and distinct facts

A Stage's plan is a versioned artifact committed to Git. The controller seals each revision's full child membership before dispatch. A rescope creates a new revision rather than editing the old one; a cull ends a revision and its descendants.

A run records five separate facts, and none implies another:

| Fact | Meaning |
| --- | --- |
| Approval | An operator reviewed this exact revision (`tide approve`). Required only when `approval.mode: required`. |
| Completion | An executor finished and exited. |
| Verification | An independent check passed against retained evidence. |
| Integration | The result was merged onto the run branch. |
| Acceptance | The controller accepted the work for the revision; dependents may now proceed. |

Fail closed: an unknown role, unparseable verdict, missing envelope or unverifiable evidence resolves to the safe state, never a silent success.

## The water metaphor

The vocabulary shows up in names, log lines and metrics.

| Term | Operator-visible behavior |
|------|---------------------------|
| **tidepool** | A fan-out of sibling Task executions with a reducer, isolated from other work. Bounded by `fanout` rails; a breach is rejected or held, never clamped. |
| **TIDE pod** | The Deployment running the orchestrator: `deploy/tide-controller-manager` in `tide-system`. TIDE is a Kubernetes-native operator, not a separate scheduler. |

## Where to next

- [INSTALL.md](INSTALL.md) — install and first sample.
- [project-authoring.md](project-authoring.md) — write your first Project: the `Project.Spec` field reference and the samples under `examples/projects/`.
- [gates.md](gates.md) — Stage approval and other human holds.
