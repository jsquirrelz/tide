# Phase 62 Plan 14 — OVR-05 / OBS-06 Live Proof Evidence

Stub-only (D-14) live proof of the three Oversight verbs (cull, rescope, budget)
and the OBS-06 Phoenix provenance recipes, run on a fresh kind cluster (`tide-test`)
with a self-hosted Phoenix fed by the same cluster (D-62-14b). Full command-by-command
transcript: `run.log`. ci-gate sweep: `ci-gates.log`.

## 0. Environment

- Cluster: kind `tide-test`, deleted + recreated fresh for this proof, torn down at the
  end (`run.log`'s final block confirms `kind get clusters` → no clusters).
- Images (all `:test`, built from this plan's own commit tree, `imagePullPolicy: IfNotPresent`,
  kind-loaded):

  | Image | ID |
  |---|---|
  | `controller:test` | `8f2ee24ae797` |
  | `ghcr.io/jsquirrelz/tide-dashboard:test` | `9451ef5cdf48` |
  | `ghcr.io/jsquirrelz/tide-import:test` | `df98c8b69b66` |
  | `ghcr.io/jsquirrelz/tide-reporter:test` | `7b0418dae3b1` |
  | `ghcr.io/jsquirrelz/tide-stub-subagent:test` | `f28a8497171e` |
  | `ghcr.io/jsquirrelz/tide-credproxy:test` | `ece848b1a717` |
  | `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` | `5c1f8c2b98ef` (repointed to the stub-subagent repository for zero-spend verifier/panel dispatch — see §Phoenix leg setup) |
  | `ghcr.io/jsquirrelz/tide-push:test` | `59b9ed6a92ef` |

- Phoenix: `oci://registry-1.docker.io/arizephoenix/phoenix-helm` version `10.0.1`,
  SQLite-on-PVC (`persistence.enabled=true`, `postgresql.enabled=false`), `auth.enableAuth=false`
  (dev-only, port-forward-only exposure — the documented sanctioned exception for a throwaway
  cluster; T-62-14-02 mitigated the same way the recipe itself specifies: `service.type=ClusterIP`,
  `ingress.enabled=false`, reached only via `kubectl port-forward`).
- TIDE chart: `dashboard.enabled=true`, `otel.exporter.endpoint=tide-phoenix-svc.phoenix.svc.cluster.local:4317`,
  `phoenix.baseURL=http://localhost:6006`.
- Proof tier: stub subagents only throughout (D-14). **Total spend: $0.00** — every dispatch,
  including the SystemExperiment evaluator and the tournament panel seats, resolved to
  `ghcr.io/jsquirrelz/tide-stub-subagent:test`; zero real provider calls were made or possible
  (no real `ANTHROPIC_API_KEY` was ever configured — `tide-secrets` carries the dummy test value
  `dGVzdC1hcGkta2V5LXN0dWItc3ViYWdlbnQtZG9lcy1ub3QtdXNlLWl0`).

### Namespace/fixture setup note (methodology)

The first attempt at this proof mixed a genuine product-defect fix into a contaminated
run — see §1a below — and was discarded and re-run cleanly. Two fixture-setup lessons
came out of that:

1. The chart templates `tide-push`/`tide-reporter` ServiceAccount+RBAC only into
   `.Release.Namespace`; a per-Project namespace needs the manual equivalent
   (mirrors `test/integration/kind/failure_test.go`'s `ensurePushSARBAC`/`ensureReporterSARBAC`),
   which `oversightEnv.createNamespace` (the file this proof's fixture design started from,
   `test/integration/kind/oversight_verbs_test.go`) never needed because its own specs never
   let a level reach a real push/reporter dispatch.
2. Directly `kubectl apply`-ing a full Milestone→Phase→Plan→Task hierarchy in ROOT-TO-LEAF
   order races the reconcilers' own "already materialized, skip dispatch" idempotency guards —
   a parent's first reconcile can fire before `kubectl apply`'s later documents create its
   children, so the parent dispatches a REAL extra planner on top of the fixture's own
   pre-made ones. Applying LEAF-TO-ROOT (Task → Plan → Phase → Milestone → Project) eliminates
   the race: `kubectl apply -f` makes sequential, synchronous API calls, so by the time a later
   document is admitted every earlier one is already durably committed and List-visible.

The evidence below is from the clean, leaf-to-root re-run.

## 1. Leg 1 — Mid-flight cull (OVR-01/OVR-03 refund)

Target: `phase/phase-a1` (Milestone A), own envelope 50000c, ancestor Milestone A envelope 200000c.
Sibling: `phase/phase-a-sib` (no envelope, no dependsOn — genuinely unrelated).
Cross-milestone dependent: `phase/phase-b1` (Milestone B, `dependsOn: [phase-a1]`).

### dry-run preview

```
$ tide cull phase/phase-a1 -n oversight-live-proof --dry-run
tide cull phase/phase-a1 — blast radius preview (conservative)
  Phase (2):
    Phase/phase-a1
    Phase/phase-b1
  Plan (1):
    Plan/plan-a1
  Task (1):
    Task/task-a1-t1
  caveat: this preview follows declared dependsOn + ownership only — the controller's
  cascade also follows Task-level dependsOn and may be wider.
```

### force + post-patch echo (authoritative server-side cascade)

```
$ tide cull phase/phase-a1 -n oversight-live-proof --force --reason "62-14 live proof leg 1"
tide: cull marker set on phase/phase-a1
tide cull — authoritative post-patch cascade (server state):
  Milestone (1):
    Milestone/milestone-b
  Phase (2):
    Phase/phase-a1
    Phase/phase-b1
  Plan (2):
    Plan/plan-a1
    Plan/plan-b1
  Task (2):
    Task/stub-task-1
    Task/task-a1-t1
```

The server-authoritative echo is wider than the CLI's own conservative preview (by design,
D-62-06b) — it additionally catches `plan-b1`/`stub-task-1` (owned descendants of the
dependsOn-reached `phase-b1`) and `milestone-b` itself (rolled up once every Task in its
subtree was culled).

### target pod disappears

```
$ kubectl get pods -n oversight-live-proof -l tideproject.k8s/task-uid=0b21dcf9-418a-409d-94c5-2e746695aee7
No resources found in oversight-live-proof namespace.
```

### sibling pod stays Running

```
$ kubectl get task task-a-sib-t1 -n oversight-live-proof -o jsonpath='{.status.phase}'
Running
```

(the sibling pod, `tide-task-6e00c9cf-...-1-vgc2q`, was quoted `Running` immediately after
the cull too — confirmed in `run.log`)

### cross-milestone dependent reaches Culled

```
$ kubectl get phase phase-b1 -n oversight-live-proof -o jsonpath='{.status.phase}'
Culled
$ kubectl get plan plan-b1 -n oversight-live-proof -o jsonpath='{.status.phase}'
Culled
```

### refund arithmetic

| | Before | After | Expected |
|---|---|---|---|
| Milestone A envelope (ancestor) | `200000` | `249900` | `200000 + refund` |
| Phase A1 own envelope (seed, retired) | `50000` | `100` | `= committed` |

- committed under `phase-a1` at cull time = 100 cents (one wait-for-signal Task reservation
  at the manager's default `--budget-reserve-per-dispatch-cents=100`)
- refund = `allocated - committed` = `50000 - 100` = **49900**
- `200000 + 49900 = 249900` ✓ matches the observed ancestor envelope exactly
- `phase-a1`'s own envelope retired to `100` (= committed) ✓, confirmed idempotency marker:
  `status.cullRefundKey = 3a2e4f62-e593-458d-9459-4c5cf3c461f5-2026-08-07T08:30:44Z`

**SC1/SC2 verdict: PASSED.** Dry-run preview, force cull, real pod killed, sibling unaffected,
cross-milestone dependent culled, refund arithmetic exact.

## 2. Leg 2 — Rescope (OVR-02)

Target: `phase/phase-c1` (gate profile: `auto`, project-wide). Old subtree: `plan-c1-old` /
`task-c1-old-t1`.

### 2a. First attempt — a genuine deadlock found and root-fixed

The first live attempt at this leg **stalled**: `phase-c1` reached `ConditionRescopeHold=True`
and its in-flight pod died correctly, but its `Status.Phase` never advanced past empty/`""` —
no fresh planner Job ever dispatched, and `tide approve` failed with `"no level awaiting
approval"` after minutes of waiting.

Investigation (`kubectl logs`, `kubectl describe`, code read) found the root cause:
`checkOversightHolds` (`internal/controller/oversight_holds.go`) seeds its ancestor-walk
`chain` with the node itself (`chain := []client.Object{node}`). `reconcileRescope`
(`rescope_hold.go`) clears `Status.Phase=""` specifically so the SAME dispatch path can
re-enter and author the rescoped node's own fresh planner Job — but `ConditionRescopeHold`
stays `True` on that same node until operator approval, which itself requires the re-plan
to reach `AwaitingApproval` first. Every one of the four dispatch reconcilers
(milestone/phase/plan/task) checks its own node against `checkOversightHolds`'s rescope-hold
pass before dispatching — so a rescoped Phase could never re-dispatch its own planner: a
genuine, 100%-reproducible deadlock, never previously exercised end-to-end (62-13's own scope
explicitly deferred "the full re-plan/supersede narrative" to this plan).

**Root-fixed live** (Rule 1 — bug fix, not architectural: the fix is a minimal, well-scoped
change to a single shared chokepoint, doesn't touch the shape of any CRD/contract, and the
existing paired regression test for the ancestor-hold case still passes unchanged):

- RED-first regression: `TestOversightHolds_SelfRescopeHold_DoesNotBlockOwnPlannerRedispatch`
  (`internal/controller/oversight_holds_test.go`) — confirmed RED before the fix
  (`--- FAIL: ... expected held=false`), GREEN after.
- Fix: `checkOversightHolds`'s rescope-hold loop walks `chain[1:]` (ancestors only), never
  `chain[0]` (the node itself). Culled and budget-exhausted checks are UNCHANGED (still walk
  the full chain including self) — neither has rescope's circular "my own next step clears my
  own hold" property.
- Verified the existing paired test (`TestOversightHolds_AncestorPhaseRescopeHold_HoldsTask` —
  a descendant Task held by an ANCESTOR Phase's rescope hold) still passes unchanged, and the
  full `internal/controller` package (`go test ./internal/controller/...`) is green.
- Committed (`a6b3e8c5`), controller image rebuilt (`8f2ee24ae797`), kind-loaded, manager
  Deployment rolled out — live re-verification below is against this fixed image.

The first attempt's namespace was also contaminated by the missing-SA/apply-order issues
described in §0 (its rescope artifact-push history became ambiguous mid-investigation), so it
was discarded rather than patched together into an uncertain narrative. Full root-cause writeup:
`run.log`'s `DEVIATION (Rule 3 - blocking issue)` block.

### 2b. Clean re-run (fixed controller image, corrected fixture)

```
$ tide rescope phase/phase-c1 -n oversight-live-proof --goal-file goal-c1-edited.md --note "62-14 live proof leg 2" --pvc tide-projects
creating rescope writer pod oversight-live-proof/tide-rescope-p873qwoe...
waiting for rescope writer pod to complete...
goal artifact landed.
tide: rescoped phase/phase-c1 — 507 bytes landed, revision 1
  next: the re-plan will park for approval; approving supersedes the old subtree
```

ConditionRescopeHold:

```
$ kubectl get phase phase-c1 -n oversight-live-proof -o jsonpath='{.status.conditions}'
...{"lastTransitionTime":"2026-08-07T08:31:31Z","message":"Rescope in progress: dispatch
under this node is held while the goal is re-planned. Once the re-plan parks, approve to
supersede the old subtree, or issue a new rescope to revise again.","reason":"RescopeInProgress",
"status":"True","type":"RescopeHold"}...
```

In-flight pod died:

```
$ kubectl get pods -n oversight-live-proof -l tideproject.k8s/task-uid=c0fcfafc-c905-4037-bf87-31c13824d7dd
No resources found in oversight-live-proof namespace.
```

**Re-planned artifact parks at AwaitingApproval DESPITE the `auto` profile** (project-wide
`gates.phase: auto`):

```
$ kubectl get phase phase-c1 -n oversight-live-proof -o jsonpath='{.status.phase}'
AwaitingApproval
```
```
...{"lastTransitionTime":"2026-08-07T08:31:40Z","message":"Re-plan parked — review the
re-planned artifact above. Approving replaces the old subtree: it will be culled and its
unspent budget refunded.","reason":"AwaitingApproval","status":"True","type":"WaveOrLevelPaused"}...
```

Elapsed from rescope command to `AwaitingApproval`: ~9 seconds (the fixed deadlock no longer
blocks the fresh planner's own dispatch).

`tide approve` — old subtree culled:

```
$ tide approve oversight-project -n oversight-live-proof
$ kubectl get plan plan-c1-old -n oversight-live-proof -o jsonpath='{.status.phase}'
Culled
$ kubectl get task task-c1-old-t1 -n oversight-live-proof -o jsonpath='{.status.phase}'
Culled
```

### 2c. Second finding — the approve-triggered supersede cascade also culled the surviving node

**Not fixed in-session — recorded per D-62-14d.** Immediately after `tide approve`, `phase-c1`
itself — the node whose re-plan was just approved, which should resume dispatch — ALSO reached
`Status.Phase=Culled`:

```
$ kubectl get phase phase-c1 -n oversight-live-proof -o yaml
status:
  phase: Culled
  conditions:
  - type: Culled
    status: "True"
    reason: CulledUpstream
    message: 'culled upstream: transitively dependent on phase/phase-a1, plan/plan-c1-old'
```

Cull is irreversible by design (D-06) — this is a durable, unrecoverable state for this run's
`phase-c1`.

**Root cause (code-read, not test-proven in-session):** `rescopeSupersedeOnApproval` calls
`runCullCascade` with `ExtraSeeds=[plan-c1-old]`. Pass 4 (`applyCullRollUp`,
`internal/controller/cull_cascade.go`) iterates EVERY Phase in the namespace — not scoped to
the current seeds' own subtree — and rolls a Phase up to `Culled` if
`resolver.resolveScope(name)` returns a non-empty member-Task set that is entirely inside
`culledTaskNames`. At the exact moment `tide approve` ran (within ~1s of the fresh planner
reaching `AwaitingApproval`), `phase-c1`'s ONLY visible member was its OLD `task-c1-old-t1`
(now culled) — the reporter Job materializing the NEW re-planned Plan/Task had not completed
yet — so `rollsUp("phase-c1")` saw "100% of my members are culled" and incorrectly culled the
surviving rescoped node along with its superseded subtree.

In production this race window is narrow (a human operator reviewing an artifact before
clicking approve almost always exceeds the reporter Job's completion time), but it is a
genuine correctness gap: the rescope-approve flow must never be able to cull the node it just
approved. **This is left for the operator to route** (the fix shape — scope `applyCullRollUp`'s
pass to the seeds' own transitive subtree only? have `rescopeSupersedeOnApproval` wait for the
reporter to materialize before running the cull cascade? snapshot-protect the rescoped node
from its own supersede cascade? — is an architectural decision, Rule 4, not a same-file patch,
and pursuing it in the same session as the `checkOversightHolds` fix risked rushing a second
change under time pressure).

**SC3 verdict: PARTIAL.** The `AwaitingApproval`-despite-`auto` behavior and the old-subtree-cull
behavior are both proven correct (and the `checkOversightHolds` deadlock that would have made
this leg entirely unreachable is fixed and regression-locked). The "dispatch resuming after
approval" half of the acceptance criterion is **not met** — a second, real defect culled the
surviving node instead. Recorded per D-62-14d, not silently fixed or routed around.

## 3. Leg 3 — Budget breach (OVR-03)

Target: `phase/phase-d1` (envelope set live via CLI). Sibling: `phase/phase-d-sib` (no envelope).
`task-d1-t1`/`task-d-sib-t1` were created upfront (leaf-to-root apply) to avoid the
auto-materialization race described in §0; the operator retroactively caps an
already-spending Phase — an equally legitimate real-world scenario to "cap before first spend".

### breach

```
$ tide budget set phase/phase-d1 -n oversight-live-proof --amount 50
tide: phase/phase-d1 envelope set to $0.50
$ kubectl get phase phase-d1 -n oversight-live-proof -o jsonpath='{.status.conditions}'
...{"lastTransitionTime":"2026-08-07T08:34:06Z","message":"Budget envelope exhausted: 100
cents committed against a 50 cent allocation. Dispatch under this subtree is parked; siblings
elsewhere keep flowing. Run `tide budget set phase/phase-d1 --amount <cents>` to raise the
ceiling, then `tide resume phase/phase-d1` to lift the park.","reason":"SubtreeBudgetExhausted",
"status":"True","type":"BudgetExhausted"}...
```

### scoped — a second Task under the SAME Phase never dispatches; sibling keeps flowing

```
$ kubectl get jobs -n oversight-live-proof -l tideproject.k8s/task-uid=0fa2d94b-b4ff-4ef5-bcb8-28a3e462e970
No resources found in oversight-live-proof namespace.
$ kubectl get task task-d1-t2 -n oversight-live-proof -o jsonpath='{.status.phase}'
(empty)
$ kubectl get task task-d-sib-t1 -n oversight-live-proof -o jsonpath='{.status.phase}'
Succeeded
```

### raising the envelope alone does NOT clear (D-12a stickiness)

```
$ tide budget set phase/phase-d1 -n oversight-live-proof --amount 100000
tide: phase/phase-d1 envelope set to $1000.00
$ kubectl get phase phase-d1 -n oversight-live-proof -o jsonpath='{.status.conditions}'
...same BudgetExhausted=True condition, unchanged...
```

### `tide resume` clears it

```
$ tide resume phase/phase-d1 -n oversight-live-proof
tide: cleared BudgetExhausted on phase/phase-d1; dispatch under this subtree will resume on
the next reconcile
$ kubectl get phase phase-d1 -n oversight-live-proof -o jsonpath='{.status.conditions}'
[{"lastTransitionTime":"2026-08-07T08:28:51Z","message":"parent Milestone \"milestone-a\"
resolved","reason":"ParentResolved","status":"False","type":"ParentUnresolved"}]
```

(the `BudgetExhausted` condition is gone entirely — only the unrelated, pre-existing
`ParentUnresolved=False` condition remains)

**SC2 verdict: PASSED.** Breach scoped to exactly one Phase, sibling unaffected, second Task
never dispatches, raise-alone stays sticky, `tide resume` clears it.

## 4. Provenance shapes (D-15 setup for the Phoenix leg)

Applied AFTER Legs 1–3 completed, so the tournament chart gate never touched those legs'
plain single-Task Plans.

### Tournament round (`tide.tidepool.group`)

`helm upgrade -f tournament-config-declared.yaml` opened the plan-level tournament gate
(`n:3`, `panel.k:2`, stub-only — `images.tideLanggraphVerifier.repository` repointed to
`tide-stub-subagent`). A throwaway Plan (`plan-provenance-tourn`, no `spec.tournament` field)
fired the round from the chart gate alone:

```
$ kubectl get task -n oversight-live-proof -l tideproject.k8s/tidepool-group --show-labels
tide-tournament-plan-f4cec8cb-...      Pending    tidepool-role=reduce, wave-index=1
tide-tournament-plan-f4cec8cb-...-s0   Running    tidepool-role=sibling, tidepool-index=0
tide-tournament-plan-f4cec8cb-...-s1   Running    tidepool-role=sibling, tidepool-index=1
tide-tournament-plan-f4cec8cb-...-s2   Running    tidepool-role=sibling, tidepool-index=2
```

The reduce Task converged `Succeeded` within ~80s.

### SystemExperiment promotion

A `SystemCandidate` (`kind: config`, `target: {level: task, field: model, value:
obs06-promoted-marker}`) + `SystemExperiment` were created against the SAME project, with the
verifier image also repointed to the stub subagent (zero-spend, deterministic `APPROVED`
verdict — `CandidateIdentity.Model="claude-sonnet-5"` carries no magic blocked/repairable
token):

```
$ kubectl get systemexperiment obs06-experiment -n oversight-live-proof -o yaml
status:
  evaluation: {completedAt: "2026-08-07T08:36:05Z", decision: APPROVED}
  phase: AwaitingApproval
  conditions:
  - {type: WaveOrLevelPaused, reason: AwaitingApproval, status: "True",
     message: 'SystemExperiment awaiting operator promotion approval — run: tide approve
     oversight-project --system obs06-experiment ...'}

$ tide approve oversight-project -n oversight-live-proof --system obs06-experiment
tide: approved system experiment "obs06-experiment" on project "oversight-project" —
promotion decision recorded for the controller to apply

$ kubectl get systemexperiment obs06-experiment -n oversight-live-proof -o yaml
status:
  phase: Succeeded
  promotion: {appliedAt: "2026-08-07T08:36:05Z", field: model, level: task,
              mechanism: levelsPatch, value: obs06-promoted-marker}

$ kubectl get project oversight-project -n oversight-live-proof -o jsonpath='{.spec.subagent.levels.task}'
{"model":"obs06-promoted-marker"}
```

## 5. Dashboard check

```
$ curl -s http://localhost:8080/api/v1/config
{"telemetryEnabled":false,"phoenixBaseURL":"http://localhost:6006"}
$ curl -s -o /dev/null -w "HTTP_STATUS=%{http_code}\n" http://localhost:8080/
HTTP_STATUS=200
```

Dashboard reachable, `phoenixBaseURL` wired correctly to the port-forwarded Phoenix instance
(confirms the deep-link config chain works end-to-end). `telemetryEnabled=false` is expected
(`prometheus.enabled` not set for this proof — telemetry is a distinct config axis from the
Oversight/Phoenix wiring this plan proves).

**Honesty note — no visual/rendered confirmation captured.** This session's toolset has no
browser-automation or screenshot capability, so "the culled subtree rendering dimmed" and "the
envelope gauge" could not be visually confirmed as the plan's action text asks — only the
backend API surface (config endpoint, HTTP reachability) was checked. The Oversight copy-button
command SHAPE was independently confirmed correct via `tide budget set --help` (matches the
dashboard's own `ClipboardCopyAction` template `tide budget set <kind>/<name> --amount <cents>`
exactly, read from `dashboard/web/src/components/OversightSection.tsx`), but no command was
literally copied from a rendered page and pasted into a terminal. This is a real gap against
D-62-12a's own "paste one copied command and confirm it runs" instruction — flagged here rather
than silently claimed.

## 6. Phoenix queries (D-15 / OBS-06)

Default Phoenix project ID (from `GET /v1/projects`): `UHJvamVjdDox`.

**Recipe-syntax correction found live (see `docs/observability.md`'s own D-15 note, applied in
this plan's commit):** the documented `attributes["key"] == "value"` filter-expression syntax,
passed as `filter_condition=<expr>` on `GET /v1/projects/{id}/spans`, is **silently ignored**
by this Phoenix chart version — confirmed with a deliberately-nonexistent attribute key, which
still returned the full unfiltered 28-span set rather than zero. The REST endpoint's real,
verified-working filter mechanism is the `attribute=key:value` query parameter. All three
queries below use the corrected form; `docs/observability.md` was updated to match.

### Recipe 1 — `tide.oversight.verb`

```
GET /v1/projects/UHJvamVjdDox/spans?limit=1000&attribute=tide.oversight.verb:cull
```
Returns the Leg 1 cull span:
```json
{"name":"oversight.cull","attributes":{"human_intervention":true,
"tide.oversight.refund_cents":49900,"tide.oversight.node":"phase/phase-a1",
"tide.oversight.verb":"cull","session.id":"a99790eb-beac-40a1-afb3-9862d83cfc2b"}}
```
`refund_cents=49900` matches Leg 1's own computed refund exactly.

```
GET /v1/projects/UHJvamVjdDox/spans?limit=1000&attribute=tide.oversight.verb:rescope
```
Returns the Leg 2 rescope-hold span:
```json
{"name":"oversight.rescope","attributes":{"human_intervention":true,
"tide.oversight.node":"phase/phase-c1","tide.oversight.verb":"rescope",...}}
```

```
GET /v1/projects/UHJvamVjdDox/spans?limit=1000&attribute=tide.oversight.verb:budget
```
Returns the Leg 3 breach span:
```json
{"name":"oversight.budget","attributes":{"human_intervention":true,
"tide.oversight.node":"phase/phase-d1","tide.oversight.verb":"budget",...}}
```

```
GET /v1/projects/UHJvamVjdDox/spans?limit=1000&attribute=tide.oversight.verb:resume
```
Returns `{"data":[],"next_cursor":null}` — **confirmed empty, a real gap** (§2's finding
carries over: `tide resume` never emits an oversight span at all; see the `resume` gap note
added to `docs/observability.md`).

### Recipe 2 — System-loop promotion

```
GET /v1/projects/UHJvamVjdDox/spans?limit=1000&attribute=tide.oversight.verb:promote
```
Returns the SystemExperiment promotion span:
```json
{"name":"system.promote","attributes":{"human_intervention":true,
"tide.oversight.node":"task/model","tide.oversight.verb":"promote",...}}
```

The separate `loop.kind:evaluator` query returned empty for this run — expected per D-14: that
attribute is gated on a non-empty `AttemptID`, which the stub verifier used for this proof-tier
run never populates (documented as a caveat in `docs/observability.md`, not treated as a defect
— a real verifier dispatch would populate it).

### Recipe 3 — `tide.tidepool.group`

```
GET /v1/projects/UHJvamVjdDox/spans?limit=1000&attribute=tide.tidepool.group:tide-tournament-plan-f4cec8cb-c65c-4659-84a0-32a46b5a5fe8
```
Returns 3 real `AGENT`-kind spans, one per tournament sibling:
```json
{"name":"tide.dispatch.task","span_kind":"AGENT",
 "attributes":{"tide.tidepool.role":"sibling","tide.tidepool.index":"0",
 "tide.tidepool.group":"tide-tournament-plan-f4cec8cb-...","tide.role":"executor",...}}
```
(indices 0, 1, 2 all present — matches the live N=3 siblings observed in §4)

## 7. Spend + credential scan

- **Total spend: $0.00.** Every dispatch (Legs 1–3, the tournament round, the SystemExperiment
  evaluator) resolved to the stub subagent image; no real `ANTHROPIC_API_KEY` was ever
  configured in this cluster.
- Credential scan of `run.log` and this directory for `ANTHROPIC`, `Bearer <token>`,
  `signedToken`, `TIDE_SIGNING_KEY=<value>`: **clean** — zero matches (the one dummy
  base64-encoded `ANTHROPIC_API_KEY` test value used by every fixture in this repo never
  appears in `run.log`; the real `tide-signing-key` mirror step piped the value directly
  between two `kubectl` invocations without ever echoing it to the log).
- Cluster torn down: `run.log`'s final block, `kind get clusters` → no clusters found.

## 8. Per-success-criterion verdict

- **SC1** (cull kills in-flight pods + refunds correctly): **PASSED** — Leg 1, exact refund
  arithmetic.
- **SC2** (budget breach parks scoped subtree, sticky, resume clears): **PASSED** — Leg 3, all
  four sub-assertions.
- **SC3** (rescope re-plan parks despite auto profile, approve supersedes): **PARTIAL** — the
  park-despite-auto and old-subtree-cull halves are proven; the "dispatch resumes after
  approval" half surfaced a second real defect (§2c) that culled the surviving node instead.
  One blocking defect on this leg (the `checkOversightHolds` deadlock) was found and root-fixed
  in-session; the second (`applyCullRollUp`'s race) was recorded per D-62-14d, not fixed.
- **SC5** (all three provenance shapes queryable in Phoenix): **PARTIAL** — `tide.oversight.verb`
  works for cull/rescope/budget but not `resume` (a real gap, not a query-recipe defect); the
  promotion span works; the sibling-group span works; the doc's own filter-expression syntax was
  found broken and corrected to the verified-working form.
- **SC6** (every ci.yaml-only gate green inside the phase): **PASSED** — see `ci-gates.log`
  (Task 1), all gates green including a live-discovered-and-fixed CRANK-07 sanctioned-set gap
  and a full `make test-int` clean run (37/37 Ginkgo specs, zero FAIL matches).

## Summary of live-discovered defects (three total)

1. **`checkOversightHolds` self rescope-hold deadlock** — FOUND, ROOT-FIXED, REGRESSION-LOCKED,
   COMMITTED (`a6b3e8c5`). Blocking (100% reproducible); the entire rescope-approve flow was
   unreachable without this fix.
2. **`applyCullRollUp` race culls the rescoped node itself on approve** — FOUND, NOT FIXED.
   Narrow timing window; architectural fix shape needs an operator decision (Rule 4).
3. **`tide resume` never emits an oversight span** (missing D-16 instrumentation) — FOUND, NOT
   FIXED. The CLI has no OTel export infrastructure at all; the right fix shape (give the CLI
   its own exporter vs. have the controller detect the condition-clear) is an architectural
   decision (Rule 4).

All three were caught BECAUSE this proof exercised the real, previously-never-run-end-to-end
rescope-approve-and-resume path and the resume-verb's provenance query — precisely the
"wired but never ran the shipped path" defect class this project's own binding constraints
warn about (STATE.md §Accumulated Context).

## Operator verdict

Gaps to close before Phase 62 closes:
1. Root-fix defect #2 — the applyCullRollUp timing race that culls the just-approved rescoped
   node itself. RED-first regression, then the affected rescope leg re-verified live on a
   fresh kind cluster (cheap stub-tier lap, same D-14 constraint).
2. Root-fix defect #3 — tide resume emitting no oversight span. Recommended shape: emit
   manager-side at the resume-reconcile state-transition edge (matches the D-16
   retroactive-span pattern + the deterministic-TraceID discipline), NOT by adding an OTel
   exporter to the CLI.
3. The skipped dashboard visual checks (dimmed subtree / envelope gauge / paste-a-copied-command)
   are recorded for HUMAN-UAT, not silently dropped.
Findings #1 (checkOversightHolds self-deadlock) already root-fixed + regression-locked in this
run — no further action. Verdict applied by the orchestrator from standing operator decisions;
the operator sees the full evidence at phase verification.
