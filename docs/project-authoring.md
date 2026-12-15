# Authoring a TIDE Project

**Audience:** Operators writing their first `project.yaml`.

**Status:** source release 0.0.11; served API `tideproject.k8s/v1alpha3`.
Historical v1.0.x phase names describe earlier development milestones.

**Scope of this doc:**

- The `Project` CRD's `Project.Spec` field reference (the authoritative shape lives in
  [`api/v1alpha3/project_types.go`](../api/v1alpha3/project_types.go)).
- Guidance for the **small ($0 stub)** and **medium ($5 cap)** samples,
  plus the bounded **large ($25 cap)** coding fixture and its validation status.
- Outcome-prompt authoring guidance: Variant A (over-prescriptive), Variant B
  (recommended), Variant C (under-specified) tradeoffs.
- Provider configuration (LLM credentials, per-level model selection) and how to
  point the controller at the right Secret.
- Forward links to [`docs/cli.md`](cli.md), [`docs/gates.md`](gates.md), and
  [`docs/troubleshooting.md`](troubleshooting.md) for next-step operator work.

## New Stage Projects

Start with the outcome and the checks that demonstrate it. A Project can have
several root Stages. Each Stage can contain more Stages or executable Tasks.
A planning prerequisite can require an admitted Stage plan or accepted work.
Execution dependencies require acceptance of the referenced revision.

For a new Project in a Stage-enabled namespace, add these fields to the
Project spec alongside the target repository, credential references, provider,
model, nonzero budget and outcome prompt.

```yaml
spec:
  schemaRevision: v1alpha3
  topologyMode: stages
  stageDefaults:
    planning:
      enabled: true
      strategy: single
    approval:
      mode: required
```

Omit `stageRootManifest` for a single root derived from `outcomePrompt`. For
explicit roots, pin a version 1 Stage child manifest at the exact Git base
commit using `path`, `commit`, `sha256` and `sourceUID`. Include every root in
the same batch. Use a distinct child key for each and reference sibling keys
in dependencies. The controller seals the full membership before dispatch.
A supplied plan must match the binding in its sealed parent, including
the plan digest and committed children. Review the current revision with
[`tide approve`](cli.md) when approval is required.

The chart defaults to `stageAdmissionEnabled: false` and
`stageDispatchEnabled: false`. Enabling either requires a single namespace in
`controllerManager.manager.env.watchNamespace`. Admission controls new Stage
Projects and revision seals. Dispatch controls new execution. Existing
obligations still require settlement after either switch is disabled.
Full runtime qualification and the rollout decision are pending.

### Existing Projects

Topology is immutable. A manifest without `topologyMode` keeps its legacy
Milestone, Phase, Plan and Task hierarchy. Existing samples below demonstrate
legacy planning and operator gates. To reuse prior work, review a
[Stage import](cli.md#stage-imports) and create a distinct Project.

## Project.Spec field reference

Field shapes are summarized from [`api/v1alpha3/project_types.go`](../api/v1alpha3/project_types.go).
When a field comment in the type definition disagrees with this table, the type
file wins — file a doc-drift issue.

### Top-level `Project.Spec` fields

| Field                       | Type                  | Required | Default                       | What it controls                                                                                                                                                                                |
| --------------------------- | --------------------- | -------- | ----------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `schemaRevision`            | `string`              | yes      | (none — must be `v1alpha3`)   | Fail-closed schema discriminator (D-04). Any Project without `schemaRevision: v1alpha3` is rejected with a `Ready=False/RequiresReinstall` condition on the next reconcile — see [`docs/migration/v1alpha2-to-v1alpha3.md`](migration/v1alpha2-to-v1alpha3.md). |
| `targetRepo`                | `string` (URL)        | yes      | (none)                        | The URL of the repository TIDE plans + executes against. Must start with `http`, `https`, or `git@` (CEL-validated). Used by the in-cluster clone Job to populate the workspace PVC.            |
| `outcomePrompt` | `string` | optional in schema; set for real planning | empty | Human-authored goal read directly by the project planner. |
| `providers[].secretRef` | `string` (Secret name) | optional | `providerSecretRef` | Same-namespace Secret containing the selected provider's API-key env var. |
| `providerSecretRef`         | `string` (Secret name) | optional | (none)                        | Default same-namespace Secret for the credential proxy. Use provider env-var keys (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY`); `providers[].secretRef` adds provider-specific Secrets.              |
| `subagent.image`            | `string` (image ref)  | optional | Helm chart default            | Default subagent container image for all four levels. Picks the **framework/runtime** (e.g. the LangGraph authoring/executor image vs. the stub) via the bundled `Subagent` impl — NOT the vendor (Phase 54 D-03). Example: `ghcr.io/jsquirrelz/tide-langgraph-verifier:0.0.11`. |
| `subagent.vendor`           | `string` (enum: `anthropic\|openai\|amazon\|google\|xai`) | optional | Helm chart default (`anthropic`) | Default LLM provider **entity** for all four levels (Phase 63 PROV-01, `init_chat_model`). Orthogonal to `subagent.image`: the image selects the framework, `vendor` selects who serves the model. "Recognized" (admits at `kubectl apply`) is distinct from "enabled" (actually dispatches) — `anthropic` and `openai` are enabled as of Phase 63's conformance suite (PROV-03); `amazon`/`google`/`xai` are recognized but not yet enabled and park the dispatching CR with an `UnsupportedVendor` condition. **D-06:** selecting a non-default vendor at any level requires an explicit model ID at that same level — there is no baked cross-vendor model default. |
| `subagent.model`            | `string`              | optional | Helm chart default            | Default model identifier passed to the resolved vendor. Example: `claude-sonnet-4-6` (anthropic) or `gpt-5.4-mini` (openai; recorded conformance model). Vendor and model are orthogonal axes (Phase 3 D-C2); vendor and image are a second, separate orthogonal pair (Phase 54 D-03).                      |
| `subagent.levels.{milestone,phase,plan,task}.model` | `string` | optional | falls back to `subagent.model` | Per-level model override. Each key names the **artifact the dispatch produces** (D-02 artifact-first rename, v1alpha3): `milestone` → the dispatch that authors MILESTONE.md, `phase` → authors phase briefs, `plan` → authors PLAN.md **and** the task DAG (two dispatches share this one slot), `task` → task execution (diffs). Use a cheap model (e.g., `claude-haiku-4-5`) for `milestone`/`phase` and a stronger model (e.g., `claude-sonnet-4-6`) for `plan`/`task`. See [`docs/migration/v1alpha2-to-v1alpha3.md`](migration/v1alpha2-to-v1alpha3.md) for the old-vs-new meaning remap if you're carrying forward a v1alpha2 Project. |
| `subagent.levels.{milestone,phase,plan,task}.vendor` | `string` (same enum as `subagent.vendor`) | optional | falls back to `subagent.vendor` | Per-level vendor override (Phase 63 PROV-01) — same precedence shape as the per-level `model` override above, and the same D-06 explicit-model-on-override rule: overriding `vendor` at a level without also setting `model` at that level is rejected fail-closed. Mixed fleets are deliberately possible (e.g. planners on Anthropic, the task executor on OpenAI). |
| `git.repoURL`               | `string` (URL)        | optional | (none)                        | The per-Project push target. CEL pattern requires `http(s)://`. Required for any Project whose lifecycle reaches push; optional for purely transient/test Projects (Phase 3 D-B6).              |
| `git.credsSecretRef`        | `string` (Secret name) | optional | (none)                        | Same-namespace Secret carrying `GIT_PAT`. Cross-namespace refs are NOT permitted in v1.0. Read only by the push Job (`tide-push` ServiceAccount), never by the controller.                       |
| `git.leaksConfigRef`        | `string` (ConfigMap)   | optional | embedded gitleaks defaults    | ConfigMap with gitleaks rule overrides per-Project. When empty, the push image's embedded ruleset applies.                                                                                       |
| `git.baseRef`               | `string` (ref)         | optional | remote default branch (`HEAD`) | The ref the per-run branch is created from — a branch, tag, full 40-hex SHA, or `refs/`-qualified path. Resolution order is `refs/`-verbatim → branch → tag → full SHA (NOT git revision syntax); `HEAD`, short SHAs, and `~`/`^` suffixes are rejected. Absent = the remote default branch. An unresolvable value halts the clone with `CloneFailed`/`BaseRefUnresolvable`; edit the field to re-attempt. See [Basing a run on a branch, tag, or SHA](#basing-a-run-on-a-branch-tag-or-sha). |
| `git.agentName`             | `string`              | optional | (none → compiled-in `TIDE Agent`) | Commit author/committer **name** stamped at all three TIDE commit sites — harness task commits, integrate merges, boundary pushes. Precedence: this field → chart `agent.name` → compiled-in default. Admission rejects angle brackets and newlines (`^[^<>\r\n]+$`, max 100 chars). |
| `git.agentEmail`            | `string`              | optional | (none → compiled-in `tide-agent@tideproject.k8s`) | Commit author/committer **email**, same three sites and precedence (→ chart `agent.email` → compiled-in default). Must be a bare `local@domain` shape — angle brackets, `@`-in-parts, and whitespace are rejected at admission (max 254 chars). |
| `budget.absoluteCapCents`   | `int64` (USD cents)   | yes (set a real value for production) | `0` = **cap DISABLED / unlimited spend** (NOT a hard stop) | Hard lifetime cap on LLM spend in USD cents. `2500` = $25. **The cap is only enforced when `> 0`** (`internal/budget/cap.go`: "zero cap = unlimited") — `0` means UNLIMITED, so a real Project with a real subagent and `absoluteCapCents: 0` can spend without bound. Always set a real cap in production. When a non-zero cap is exceeded, `Status.phase=BudgetExceeded` fires and dispatch halts (Phase 2 D-D2 + Phase 04.1 P4.1).                              |
| `budget.rollingWindowCapCents` | `int64` (USD cents) | optional | (no rolling window)           | Caps spending over the rolling window defined by `budget.rollingWindowDuration`. Window resets via `ProjectReconciler.handleBudgetGate` when `BudgetStatus.WindowStart + duration` elapses.       |
| `budget.rollingWindowDuration` | `metav1.Duration`  | optional | `24h`                         | Window length over which `rollingWindowCapCents` applies. Must be ≥ 1h (semantic check; controller-gen Pattern markers can't enforce on struct-typed fields). Set explicitly to override default. |
| `gates.milestone`           | `auto \| approve \| pause` | optional | `auto`                       | Per-level gate policy at the milestone boundary. `approve` halts until `tide approve` annotation lands; `pause` halts until `tide resume` (Phase 4 D-G1).                                          |
| `gates.phase`               | `auto \| approve \| pause` | optional | `auto`                       | Per-level gate policy at the phase boundary. Same semantics as `gates.milestone`.                                                                                                                |
| `gates.plan`                | `auto \| approve \| pause` | optional | `auto`                       | Per-level gate policy at the plan boundary. Use for plans that need extra human scrutiny.                                                                                                        |
| `gates.task`                | `auto \| approve \| pause` | optional | `auto`                       | Per-level gate policy at the task boundary. Rare — most operators use `auto` and gate at higher levels.                                                                                          |
| `gates.pauseBetweenWaves`   | `bool`                | optional | `false`                       | When `true`, the plan reconciler halts between consecutive waves until `tide resume` annotates the Project. Useful for human inspection of wave-N artifacts before dispatching wave-N+1.         |
| `providers[].name`          | `string` (enum: `anthropic\|openai`) | yes (within `providers`) | (none)               | Provider identifier for a per-provider credproxy routing/rate-limit/secret entry (Phase 63 PROV-02). Both `anthropic` and `openai` are enabled as of Phase 63's conformance suite (PROV-03); see `subagent.vendor` above for the axis that actually selects which provider a given dispatch uses. |
| `providers[].requestsPerMinute` | `*int32`          | optional | (no cap)                      | Optional per-provider rate limit. Saturating this triggers backoff in the dispatcher; the eventual `Task.Status` reason is `RateLimitHit`.                                                       |
| `providers[].tokensPerMinute` | `*int32`            | optional | (no cap)                      | Optional per-provider TPM cap; same semantics as `requestsPerMinute`.                                                                                                                            |
| `providers[].allowedRoutes` | `[]RouteSpec` (`{method, pathPrefix}`) | optional | hardcoded `POST /v1/messages` + `POST /v1/messages/count_tokens` | Additive (not restrictive) extensions to the credproxy upstream allowlist. Use for newly-released LLM endpoints (Files API, prompt caching) without rebuilding credproxy.                       |
| `planAdmission.fileTouchMode` | `strict \| warn`    | optional | `warn`                        | How file-touch mismatches between a Plan's declared `<files>` and its executed diff are handled. `strict` rejects plans at admission; `warn` admits + annotates `Plan.Status` (Phase 2 D-E1..E4). |
| `maxAttemptsPerTask`        | `int32` (1..10)       | optional | `3` (Helm chart default)      | Number of dispatch attempts per Task before it's marked failed. Bounded by CEL to `[1, 10]` to prevent runaway retries.                                                                          |

> **Credentials:** nonempty legacy `secretRefs` fields are rejected with migration
> guidance. Use `providerSecretRef` or `providers[].secretRef` for LLM credentials
> and `git.credsSecretRef` for Git credentials. Remove obsolete fields from
> existing manifests before applying the updated CRD; no automatic migration
> of stored Projects occurs.

### Status fields (read-only)

`Project.Status` is populated by the reconcilers; you never set these. The
operator-visible columns surfaced by `kubectl get project` are `Phase`,
`Status[Ready]`, and `Age`.

| Status field                        | What it means                                                                                                                  |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `phase`                             | High-level lifecycle label. One of: `Pending`, `Initialized`, `InitFailed`, `BudgetExceeded`, `Running`, `PushLeaseFailed`, `PushLeakBlocked`, `Complete`. |
| `conditions[]`                      | Standard K8s `metav1.Condition` array. Reconcilers set `Ready`, `Reconciling`, `Validated`, `WaveOrLevelPaused`, etc.          |
| `budget.tokensSpent`                | Cumulative tokens spent since `windowStart`. Reset by the rolling-window-reset logic (Phase 04.1 P4.1).                         |
| `budget.costSpentCents`             | Cumulative cost in USD cents since `windowStart`. Compared against `Spec.budget.{absoluteCapCents,rollingWindowCapCents}`.      |
| `budget.windowStart`                | Beginning of the current rolling budget window.                                                                                |
| `git.branchName`                    | Lifetime per-run branch (`tide/run-<project>-<unix-epoch>`). Fixed at Project creation; never changes for the lifetime.        |
| `git.baseSHA`                       | The commit SHA the run branch was created from — stamped on **every** run, including default-`HEAD` runs (no `baseRef` set). Reproducibility provenance: the ref can move after the run starts, so `baseSHA` pins the exact commit. Annotated tags stamp the peeled commit. |
| `git.lastPushedSHA`                 | Head SHA recorded on the last successful push; used as the `--force-with-lease` lease for the next push.                       |
| `git.leaseFailureCount`             | Consecutive push-lease rejections. Resets to 0 on success; trips `PhasePushLeaseFailed` when it exceeds the configured budget. |

---

## 3-sample walkthrough

Use the checked-in manifests rather than copying a second version of them from
this guide. Image tags have no `v` prefix; chart and image version is `0.0.11`.
Sample cost labels are caps, not measured guarantees for a future run.

| Sample | Budget | Current use |
| --- | --- | --- |
| [small](../examples/projects/small/README.md) | $0 stub | Install, dispatch, Job lifecycle, and dashboard smoke test; no provider key. |
| [medium](../examples/projects/medium/README.md) | $5 cap | Real Anthropic run against a disposable in-cluster HTTP git remote. Follow its bootstrap order, including the signing key and workspace resources. |
| [large](../examples/projects/large/README.md) | $25 cap | Standalone Go task-summary command with validation and tests. The revised workload awaits paid end-to-end acceptance. |

For a new real repository, begin with a narrow outcome and review gates:

```yaml
apiVersion: tideproject.k8s/v1alpha3
kind: Project
metadata:
  name: example-project
  namespace: tide-example
spec:
  schemaRevision: v1alpha3
  targetRepo: https://github.com/example-org/example-repo.git
  outcomePrompt: |
    Add RFC3339 formatting to the existing time-display command.
    Preserve existing flags and output when the new option is absent.
    Add deterministic tests and document the option. Keep the change small.
    Pass criterion: go test ./... succeeds.
  providerSecretRef: tide-anthropic-creds
  subagent:
    image: ghcr.io/jsquirrelz/tide-langgraph-verifier:0.0.11
    vendor: anthropic
    model: claude-sonnet-4-6
  budget:
    absoluteCapCents: 500
  git:
    repoURL: https://github.com/example-org/example-repo.git
    credsSecretRef: tide-git-creds
  gates:
    milestone: approve
  planAdmission:
    fileTouchMode: strict
```

Bootstrap the namespace, credentials, signing key, and workspace first using
[the install guide](INSTALL.md#bootstrapping-a-project-namespace). Set the repo
and goal to match your project; the URLs above are placeholders.

## Outcome-prompt authoring guidance

The acceptance test exposed three outcome-prompt shapes. The phrasing matters
because the LLM at every level reads it (the milestone planner expands it into
`MILESTONE.md`; the phase planner ingests `MILESTONE.md` + the prompt; the plan
planner ingests both + the phase brief; etc.). Too vague and TIDE wanders; too
prescriptive and TIDE becomes a typing machine.

The examples below apply those lessons to a bounded command change.

### Variant A — over-prescriptive (avoid)

> Create `format.go`, paste this exact implementation, and add this exact test.

This prewrites the implementation and removes useful planning choices.

### Variant B — recommended

> Add an RFC3339 output option to the existing time-display command. Preserve
> current behavior when absent. Add deterministic tests and user documentation.
> Keep the change in the command package. Pass criterion: `go test ./...` passes.

State the observable behavior, scope, and executable acceptance criterion.
Let the planner choose the implementation and dependency graph.

### Variant C — under-specified (avoid)

> Improve time handling throughout the application.

This lacks a bounded deliverable and an objective completion check.

### Authoring checklist

When writing a new outcome prompt, check:

- [ ] **File list is concrete.** "Author X, Y, Z" beats "Add support for foo."
- [ ] **Scope constraint is explicit.** "DO NOT modify files outside `<dir>/`."
- [ ] **Pass criterion is machine-checkable.** `make test`, `go test ./...`,
      `docker build`, or a `kubectl wait --for=condition=...`.
- [ ] **Task count is bounded.** "Target N tasks, ONE Plan, ONE Phase" gives
      the planner an upper bound. Combined with the budget cap, this prevents
      runaway fan-out.
- [ ] **Constraints reference existing repo conventions.** "Follow the
      conventions in CLAUDE.md" + "Match the shape of `<existing-package>/`"
      anchors the LLM in real precedent.

---

## Provider configuration

### LLM credentials (Anthropic key)

Create a Kubernetes Secret in the same namespace as your Project. The credproxy
sidecar reads the `ANTHROPIC_API_KEY` data key directly; the controller pod
never reads it.

```bash
kubectl create secret generic tide-secrets \
  -n <project-namespace> \
  --from-literal=ANTHROPIC_API_KEY=sk-ant-api03-... \
  --from-literal=GIT_PAT=ghp_...
```

Reference the Secret using `Project.Spec.providerSecretRef` or a
`Project.Spec.providers[]` entry with `name: anthropic` and `secretRef`. For
OpenAI, use the `OPENAI_API_KEY` key, `name: openai`, and select
`subagent.vendor: openai` with an explicit model. Real provider keys are injected
only into the credential-proxy sidecar.

> **Threat model note:** Cross-namespace Secret refs are NOT permitted in v1.0
> per the `T-304` mitigation. Each Project's Secrets live in its own namespace;
> the dedicated `tide-push` ServiceAccount has `secrets get` only on the
> push-Job namespace's Secrets. See [`docs/rbac.md`](rbac.md) for the per-Kind
> RBAC matrix.

### Per-level model selection

`Project.Spec.subagent.model` sets the default model for all four levels.
Override per-level via `Project.Spec.subagent.levels.{milestone,phase,plan,task}.model`.
Each key names the artifact its dispatch produces (D-02, v1alpha3) — see the
[Project.Spec field reference](#projectspec-field-reference) above for the
per-key breakdown, or [`docs/migration/v1alpha2-to-v1alpha3.md`](migration/v1alpha2-to-v1alpha3.md)
if you're carrying forward overrides from a prior schema revision. Resolution
chain at dispatch time:

```
Spec.Subagent.Levels.<level>.model  →  Spec.Subagent.Model  →  Helm-chart default
```

Common patterns:

| Goal                                  | Configuration                                                                                                  |
| ------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| Cheap end-to-end smoke                | `subagent.model: claude-haiku-4-5` (all levels use haiku via fallback)                                          |
| Cheap planners, strong executors      | `subagent.model: claude-haiku-4-5`; `subagent.levels.task.model: claude-sonnet-4-6`                              |
| Strong planners, cheap executors      | `subagent.model: claude-haiku-4-5`; `subagent.levels.{milestone,phase,plan}.model: claude-sonnet-4-6`            |
| Maximum quality (expensive)           | `subagent.model: claude-opus-4-1` (set per-level if you want haiku for milestone to save cost on level fan-out) |

Vendor, image, and model are three **orthogonal axes** (Phase 54 D-03, Phase
63 PROV-01): `subagent.image` picks the framework/runtime (the LangGraph
authoring/executor image vs. the stub); `subagent.vendor` picks the LLM
provider entity (`anthropic`, `openai`, ...) via that image's `init_chat_model`
integration; `subagent.model` picks the model identifier passed to the
resolved vendor. The chart's default vendor is `anthropic`; selecting a
non-default vendor at any level requires an explicit model at that level
(D-06) — see the `subagent.vendor` field-table row above.

### Git host configuration

`Project.Spec.git.repoURL` is the per-Project push target. v1.0 ships HTTPS+PAT
authentication; SSH is deferred to v1.x per `ART-05` host-key caveats.

See [`docs/git-hosts.md`](git-hosts.md) for per-host PAT creation recipes
(GitHub, GitLab, Gitea, generic HTTPS). The flow is:

1. Generate a minimally-scoped PAT on the host.
2. Wire it into a same-namespace Secret as data key `GIT_PAT`.
3. Reference that Secret name from `Project.Spec.git.credsSecretRef`.

### Basing a run on a branch, tag, or SHA

By default TIDE bases the per-run branch on the remote's default branch — its
`HEAD`. Set `Project.Spec.git.baseRef` to base the run on a specific branch, tag,
or commit instead. This is the lever for driving a run off an **unmerged** hotfix
branch, a release tag, or a pinned commit without first merging it to the default
branch.

**Accepted forms** — resolution walks these in order, first match wins:

| Form | Example | Notes |
| ---- | ------- | ----- |
| Branch name | `release/1.2` | Resolved against `refs/heads/*`, then the fetched `refs/remotes/origin/*` — an unmerged branch that lives only on the remote resolves here. |
| Tag name | `v1.2.0` | Annotated tags are peeled to the commit they point at; the peeled commit SHA is what lands in `status.git.baseSHA`. |
| Full 40-hex commit SHA | `9f8e7d6c5b4a39281706f5e4d3c2b1a09f8e7d6c` | Must be **reachable from a branch or tag** — the bare clone fetches all heads + tags, and a SHA outside that set is unresolvable (no targeted-SHA fetch; see the limit below). |
| Fully qualified `refs/...` path | `refs/heads/release/1.2`, `refs/tags/v1.2.0` | Resolved **verbatim, before the chain above** — the explicit disambiguation escape hatch when a branch and a tag share a name. |

**Rejected forms** — `HEAD`, short (abbreviated) SHAs, and `~`/`^` suffix
expressions (e.g. `main~2`, `v1.2.0^`) are **not** accepted. Resolution is an
explicit ref chain, not git revision syntax — there are exactly the three short
forms above plus the `refs/`-qualified escape hatch. To say "use the default
branch," leave `baseRef` **absent** — that is the only encoding of `HEAD`; there
is no `baseRef: HEAD` sentinel.

**The reachable-SHA limit.** A commit SHA that no fetched branch or tag reaches
(a bare PR-head SHA, say) resolves to the same `BaseRefUnresolvable` halt, with a
message noting SHAs must be reachable from a branch or tag. Targeted-SHA fetch is
a documented non-goal for now — pin the branch or tag that carries the commit.

**When the ref is unresolvable.** An unresolvable `baseRef` halts the clone
before any subagent spend, surfacing a `CloneFailed` condition with reason
`BaseRefUnresolvable` and a message naming the ref:

```
unable to resolve '<ref>' to a commit SHA; fix spec.git.baseRef to re-attempt the clone
```

The halt is deliberate — the same bad ref is **never** hot-looped. Recovery is a
single edit: correct `spec.git.baseRef` (a typo costs one `kubectl edit`, not a
Project recreate). The corrected spec is a new generation, which clears the halt
and re-runs the clone automatically. There is no ls-remote preflight — the check
fires in the clone Job only, so failure always surfaces the same way.

**Edits after a successful clone are inert.** `baseRef` is read **once**, when the
lifetime run branch is created. Editing it after the clone has succeeded changes
nothing — the run branch already exists and is never re-based. The same is true
for **adopted or imported Projects**, whose run branch already exists on the
remote: `baseRef` has no effect there. If you need a different base, start a new
Project. (This is documented behavior, not an enforced immutability rule — there
is deliberately no CEL rule pinning the field, so the recovery edit above stays
possible.)

**Provenance on every run.** `status.git.baseSHA` records the resolved 40-hex
commit the run branch was created from — stamped on every run, **including**
default-`HEAD` runs with no `baseRef` set. Because a branch or tag can move after
a run starts, `baseSHA` is the durable record of exactly which commit this run
built on.

Example — base a run on an unmerged hotfix branch:

```yaml
spec:
  targetRepo: "https://github.com/acme/widgets.git"
  git:
    repoURL: "https://github.com/acme/widgets.git"
    credsSecretRef: tide-secrets
    baseRef: "hotfix/urgent-cve"   # unmerged branch — no merge-to-main first
```
### Commit author identity

Every TIDE commit — harness task commits, integrate merges, and boundary
pushes — is authored under a configurable agent identity. Set it per-Project via
`git.agentName` / `git.agentEmail`, or install-wide via the chart values
`agent.name` / `agent.email` (`--set agent.name=... --set agent.email=...`) so a
cluster runs one identity without per-Project config. Precedence is Project spec
→ chart value → compiled-in default `TIDE Agent <tide-agent@tideproject.k8s>`;
leaving all tiers empty uses the compiled default.

Choose a **real, routable email**. It costs nothing today, but when commit
signing lands (deferred out of v1.0.7) the committer email must match a verified
email on the machine account that holds the signing public key — so picking a
throwaway address now forces an identity change across existing history later.
Pointing `git.agentEmail` at a dedicated machine-account address from the start
avoids that churn.

### Budget bypass (emergency lever — `tide approve --bypass-budget`)

When a Project halts on `Status.phase=BudgetExceeded` and the maintainer needs
to unstick it (e.g., the budget was set too low for the realized work), the
**bypass annotation** clears the gate without rewriting `Spec.budget`:

```bash
tide approve <project> --bypass-budget
# Or equivalently:
kubectl annotate project <project> tideproject.k8s/bypass-budget=true
```

**Do not use bypass in the acceptance test.** The acceptance contract (Phase 5
D-A2) treats the cap halt as a signal — if cost climbs past $25, the test
fails by design.

---

## Next steps

Once your Project is authored and applied:

- **Drive your project:** [`docs/cli.md`](cli.md) — operator-facing CLI verbs
  (`tide apply`, `tide watch`, `tide approve`, `tide reject`, `tide resume`,
  `tide cancel`). Install from the GitHub Release tarball or
  `go install github.com/jsquirrelz/tide/cmd/tide@latest` (krew-index
  submission pending — see docs/cli.md §1).
- **Configure gates:** [`docs/gates.md`](gates.md) — per-level gate policy
  (auto / approve / pause), annotation handshake, `tide approve` mechanics.
- **Inspect via dashboard:** [`docs/dashboard.md`](dashboard.md) — port-forward
  setup, ingress reference, read-only dashboard surface (DASH-05).
- **Wire metrics + traces:** [`docs/observability.md`](observability.md) —
  Prometheus `ServiceMonitor` gating, OTel exporter config, OpenInference
  attribute conventions.
- **Pick a storage driver:** [`docs/rwx-drivers.md`](rwx-drivers.md) — RWX PVC
  driver matrix for multi-pod fan-out (clone Job + planner Job + executor
  Job share the same workspace PVC).
- **Troubleshoot:** [`docs/troubleshooting.md`](troubleshooting.md) — common
  failure modes (finalizer stuck, 401 invalid key, push lease conflict,
  gitleaks blocked, RWX missing, etc.) with copy-paste recipes.
- **RBAC reference:** [`docs/rbac.md`](rbac.md) — per-Kind verbs, per-namespace
  RoleBinding template (AUTH-02 catch-up).

For the load-bearing five-level paradigm + two-DAG framing + water/tide
vocabulary, see [`README.md`](../README.md). The spec is the source of truth
for what TIDE is; this doc is the operator on-ramp for how to drive it.
