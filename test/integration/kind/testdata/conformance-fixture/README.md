# conformance-fixture — live provider conformance through the Stage runtime

`make conformance-provider PROVIDER=<vendor> MODEL=<model>` runs
`hack/scripts/conformance_provider.py`, which applies `project.yaml` and
certifies that one named provider and model produce conformant structured output
for every Stage role, through the real manager → Job → credproxy sidecar →
unified `tide-langgraph-verifier` worker path. A passing run with
`RECORD_OUT=test/conformance/records/<vendor>.md` writes the record that
`pkg/dispatch.TestEnabledVendorsHaveConformanceRecord` requires before a vendor
joins `enabledVendors`.

**This is a real-spend fixture.** Every role calls the named provider. The
Project's `budget.absoluteCapCents` bounds the run, and the driver refuses to
start without it.

## What each leg certifies

| Leg | Role | Passes when |
|---|---|---|
| `verifier-golden-verdict` | Task check, Stage outcome | every independent Task check that ran settled `Completed` with a retained output (the manager retains a completed check only with a bounded `APPROVED`, `REPAIRABLE` or `BLOCKED` verdict and checked commit), and the root Stage outcome published one of those verdicts in `status.loopStatus.lastEvaluation.decision` |
| `planner-child-crd-roundtrip` | Stage planner | the root Stage planner settled `Completed` with a retained proposal, the proposal was admitted (a sealed revision), and at least one child Task was materialized at that revision |
| `executor-smoke` | Task executor | the Project's run branch, read from the manager's view of the Projects volume, carries `conform.go` and `salute.go` with the instructed functions, and at least two `tide: task <uid> authored` commits from this Project's Tasks |

The record keeps its earlier schema; it adds a `topology: stages` line. The
legs carry their earlier names so existing records stay readable.

## Files

| File | Purpose |
|---|---|
| `project.yaml` | The Stage Project. `__VENDOR__`, `__MODEL__`, `__SECRET_NAME__` and `__IMAGE__` are substituted per run; no vendor or model is baked in. |

The git remote is `examples/projects/medium`'s in-cluster server in
`tide-sample-medium`; the driver applies it idempotently.

## Prerequisites

A cluster with the chart installed **into the fixture namespace**, so the
manager, the Jobs and the driver share one `tide-projects` volume and the
manager watches that namespace. Images are built at the commit under test,
including the `tide-demo-init` and `tide-git-http-server` fixtures the remote
needs (see `examples/projects/medium/README.md`):

```sh
helm install tide-crds charts/tide-crds -n tide-conformance-fixture --create-namespace
helm install tide charts/tide -n tide-conformance-fixture \
  --set controllerManager.manager.image.repository=controller,controllerManager.manager.image.tag=test \
  --set images.credProxy.tag=test,images.tidePush.tag=test \
  --set images.tideLanggraph.tag=test,images.tideLanggraphVerifier.tag=test \
  --set 'workspaces.pvc.accessModes={ReadWriteOnce}' --set dashboard.enabled=false --wait --timeout 5m
```

The chart's `subagent.verify` vendor and model stay empty, so the Task check
and Stage outcome inherit the Project's `spec.subagent` provider. The provider
key lives at `~/.tide/<vendor>.key`, outside the repository.

## Running

```sh
make conformance-provider PROVIDER=anthropic MODEL=claude-haiku-4-5 \
  RECORD_OUT=test/conformance/records/anthropic.md
```

Optional environment: `NAMESPACE` (default `tide-conformance-fixture`),
`IMAGE` (the worker image pinned on the Project, default the `:test` LangGraph
image) and `TIMEOUT_SECS` (default 1800).

Before its first cluster call the driver refuses a missing provider or model, a
provider without a credproxy route in `internal/credproxy/providers.go` (which
also names the Secret key), an empty key file and an uncapped fixture. Against
the cluster it refuses a manager that does not watch the namespace and an
existing `conformance-fixture-project`, so each record holds only its own run.
The key reaches the cluster only on `kubectl create`'s stdin.

The driver waits until the Project is accepted (`StageReady=True`,
`StageProjectAccepted`), a fail-closed condition appears, the budget is
exhausted or the timeout passes, then evaluates all three legs on what it
observed. It leaves the namespace in place for inspection; delete the Project,
or the cluster, before the next run.

Offline tests: `python3 -B hack/scripts/test_conformance_provider.py` and
`go test ./test/schema/ -run TestConformanceFixture`.
