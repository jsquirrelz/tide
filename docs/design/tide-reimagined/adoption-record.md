# Adoption implementation record

Authority: [adoption goal](adoption-goal.md). Started 2026-09-14.
Status: full goal active; Stage execution has qualified development slices, while
production Stage creation/admission/dispatch remain gated.

## Latest delivery status — 2026-10-04

This summary distinguishes implemented and observed slices from complete
acceptance. The dated entries below retain their original findings and results.

| Delivery scope | Current evidence | Required work still open |
| --- | --- | --- |
| Step 0: baseline and halt recovery | Legacy baseline and interrupted halt recovery qualified | Historical F-93 disposition; complete current-source test/CI timing qualification |
| Step 1: contract | Concrete schema, bounded fixtures, policies and intended A01–A19 verification recorded | Bounds are not throughput qualification |
| Step 2: workbench | Production read services, six panes, native inspection/artifacts, layouts and real browser slices | Scope-filtered roster, blocker headlines, native attribution, persistent pins, stream races and full accessibility |
| Step 3: runtime | Real executor/check/integration/acceptance, conservative accounting and selected recovery paths qualified | Bounded fresh verifier attempts, broader historical late-work cleanup qualification and complete gate/repair/rescope/fault matrix |
| Step 4: bounded qualification | Direct two-Task A01 and a nested accepted run qualified; actual concurrency attempts retain failed evidence | A02 actual worker overlap and full acceptance; remaining A03–A17 runtime/UI scenarios |
| Step 5: adoption and release | Compatibility boundaries and release guidance exist | Complete legacy coexistence, distinct import lineage, rollback rehearsal, deprecation and final packaging qualification |

The [direct A01 evidence](evidence/stage-a01-direct-two-task.json) records real
CLI/manager/Job execution, six native attempts, six settled cents, 120 tokens,
no Unknown or pending usage, accepted files and matching browser observations.
A02 remains failed/unqualified: the two-worker run's executor intervals do not
overlap, and one original verifier settles Unknown. Its
[activation recovery](evidence/stage-verifier-activation-recovery.json) preserves
the original clock, charge and archive; recovery does not establish workflow
acceptance.

The latest [outcome-read correction](evidence/stage-outcome-read-observation.json)
has passing focused mutation checks, lint and all 2,199 normal unit tests.
Its measured unit wall is 353.260s, exceeding the unchanged CI 300s budget.
The complete outcome group times out after 37/38 top-level tests pass; all
453 controller API specs subsequently pass without skips. The revised routing
unit run passes 2,114 tests with a 138.576s wall, within the unchanged budget;
fresh protocol qualification has also passed native Git, financial, Stage lifecycle,
outcome admission, all sixteen outcome completion/deletion tests, and Task.
Layer A first finishes 61/62 with a legacy milestone approval fixture race.
After fixture synchronization, full Layer A passes 62/62 and unit tests pass
again within budget. All nine local integration groups are qualified for the
recorded checkpoint, with unchanged-subset carry proofs where noted.
The [test-tier record](evidence/stage-test-tier-qualification.json) preserves
earlier complete passes, the outcome watchdog failure and source identities.
Remote CI, production qualification and full A01–A19 completion are not claimed.

## Baseline

Inspected HEAD is `cf773f385afe5e05bf0f27724937d89cfba806bf`, matching the
goal's patched checkpoint. Existing local planning edits, design assets,
`.prompts/`, `.worktrees/` and `minttoken` predate this work and are preserved.
The initial adoption turn had no predecessor. The following turn is classified
as progress: it implemented halt recovery and retained passing checks.

Re-read the actual saved logs, rather than treating the handoff as a test result:

| Check | Observed evidence | Disposition |
| --- | --- | --- |
| `make test` | `/tmp/tide-verifier-cap-unit.log`, `MAKE_EXIT=0`; controller package 153.622s, 78.8% coverage | Baseline PASS; output includes cached packages and does not enumerate individual test counts. [Retained package results](evidence/baseline-unit.txt) |
| `make -o /Users/justinsearles/Projects/tide/bin/golangci-lint lint-fix` | `/tmp/tide-verifier-cap-lint-final.log`, 0 issues | Baseline PASS; installed pinned custom linter reused. [Retained result](evidence/baseline-lint.txt) |
| `make test-int` lap 19 | `/tmp/tide-testint-19.log`, `MAKE_EXIT=0`; envtest 62/62, Kind 37/37, zero skips; heavy controller and plain Go contract packages passed | Baseline PASS. [Retained results](evidence/baseline-integration.txt) |

Recorded lap-18/19 manager image:
`sha256:91199cd6396f4bab6bdebb82e458e185a2e8e686bbdb6aee9905bceebe054f3a`.
The [F-93 record](../../../.planning/debug/chaos-release-writer.md) retains
the live image check and captured successful helper Job/Pod identities.
This is historical image evidence, not a new live deployment inspection.

F-93 remains unresolved: passing lap 19 did not recover lap 18's missing
terminal Job condition. On the next relevant integration run, retain helper
Job/Pod status before namespace deletion and TTL cleanup. Do not rerun solely
for another passing sample. Production deployment, environment qualification
and signing-key lifecycle gates remain separate from this adoption.

## Verification-halt recovery (step 0, A06)

Observed defect: `exhaustVerifyLoop` persists the level's terminal verdict,
then tolerates a failed Project halt write. Phase's existing-child early return
prevents the next reconcile from reaching verification. The Project remains
unheld while the level is terminal.

The initial fault-injection regression rejected exactly that Project write,
reloaded persisted state and ran three Phase planner reconciliations. It failed
with `terminal Phase never repaired interrupted Project hold` (one executed
test, exit 1). [Retained RED evidence](evidence/halt-red.txt).

Implemented shared recovery before terminal/child dispatch
guards for Plan, Phase, Milestone and Project, retaining the evaluation time
for the existing operator resume fence. Expanded regression covers all four
levels, a second write failure, repeated reconciliation, the shared dispatch
hold and stale-verdict resume. Initial write errors now reach the workqueue,
including Project paths whose watch filters status-only events. Project recovery
runs after pending settlement and before graph/budget/PVC gates. This is
initially focused fake-client evidence. The real API regression below now
proves recovery through explicit controller reconciliation and a sibling Job
admission control. Manager-driven scheduling and Kind qualification remain
unverified.

## Delivery and acceptance status — initial 2026-09-14 checkpoint

| Scope | Status | Remaining evidence |
| --- | --- | --- |
| Step 0 | PASS (legacy baseline) | Full baseline qualification recorded below; subsequent accounting changes have a new integration run pending |
| Step 1 | PASS (design) | Concrete schema, 33 bounded fixtures, policy examples and A01–A19 intended-verification review complete; runtime qualification remains separate |
| Step 2 | In progress | Production workbench/read services and real browser evidence implemented in slices; complete accessibility, policy/attribution and remaining handoffs pending |
| Step 3 | In progress | Stage API scaffold and identity/policy schema underway; admission, controllers and runtime qualification still pending |
| Step 4 | NOT RUN | Isolated Stage execution and real-data browser qualification |
| Step 5 | NOT RUN | Coexistence, import, rollback and deprecation report |
| A01–A05 | NOT RUN | Stage runtime and revision/admission scenarios |
| A06 | NOT RUN for full acceptance | Legacy halt recovery qualified; Stage halt/recovery scenarios pending |
| A07–A10 | NOT RUN | Stage failure, rescope, accounting and recovery scenarios |
| A11–A17 | Partial evidence | Multiple production browser and real-endpoint slices qualified below; full matrix remains incomplete |
| A18–A19 | NOT RUN | Legacy compatibility, import and rollback scenarios |

No Stage acceptance row is established by the legacy baseline. This record
must be extended with exact scenario procedures and results as each delivery
step is implemented; the goal remains the full steps 0–5 and A01–A19.

## Current validation

- Go `go1.26.3 darwin/amd64`; installed custom golangci-lint `v2.11.4`,
  envtest Kubernetes `1.36.2-darwin-amd64`.
- `make -o /Users/justinsearles/Projects/tide/bin/golangci-lint lint-fix`:
  PASS, exit 0, zero issues (`/tmp/tide-adoption-lint.log`). Initial sandboxed
  execution could not write Go's caches; rerun with cache access. One actual
  staticcheck finding from changing a fixture helper's return type was fixed
  by preserving that helper's existing interface.
- `make verify-no-aggregates`: PASS, exit 0
  (`/tmp/tide-adoption-no-aggregates.log`). No schema edits in this slice.
- `make test`: PASS, exit 0; generated manifests/DeepCopy and ran fmt/vet as
  prerequisites. [Retained package results](evidence/halt-unit.txt). Passing
  output does not enumerate individual tests; cached packages are labeled.
- Final focused command `go test ./internal/controller -run
  '^TestVerifyHaltInterruptedProjectWrite$' -count=1 -v`: PASS, exit 0;
  one test with four executed subtests (Plan/Phase/Milestone/Project).
  [Retained output](evidence/halt-green.txt).
- [Lint result](evidence/halt-lint.txt), [aggregate check](evidence/halt-no-aggregates.txt)
  and [verified source SHA-256 fingerprints](evidence/halt-source-sha256.txt)
  identify this uncommitted patch against the baseline. No manager image was
  built or deployed for this slice.

Next: exercise interrupted halt recovery through
real API/reconcile and dispatch paths, and run the applicable isolated
integration gate with F-93 status capture. Do not introduce Stage runtime
before that prerequisite clears. Contracts/read UI may proceed independently.

## Real API halt regression (2026-09-14)

Added a real envtest scenario in `verify_halt_test.go` that completes a Phase
verifier with a BLOCKED verdict, rejects the subsequent Project halt write,
then constructs a fresh reconciler over the normal cached client. Recovery
must establish the Project hold. The sibling is explicitly reconciled until
it parks on the hold and its planner Job must remain absent. Clearing the
hold with the existing resume timestamp must survive replay of the halted
Phase and allow the sibling's planner Job to be created (positive control).

The first run reached hold recovery but failed on an ordinary cached-client
conflict while repeatedly initializing the sibling. The fixture now retries
that reconcile as the workqueue does and requires the actual hold cadence;
no production change or deadline increase was made. The revised run exited 0.
The final verbose run passed exactly 1 of 366 specs (365 focus-excluded),
exit 0: [retained API regression](evidence/halt-envtest.txt). Lint passed with
zero issues, exit 0: [retained lint](evidence/halt2-lint.txt). The full unit
tier passed, exit 0 (controller package 150.417s, 78.9% coverage):
[retained package results](evidence/halt2-unit.txt). No new complete integration
result is claimed.

This test uses real Kubernetes persistence and explicit reconciler calls. It
simulates a fresh reconciler, not a killed manager process, and does not claim
informer scheduling or Kind execution qualification by itself.

## Integration run in progress

`make test-int > /tmp/tide-adoption-integration.log 2>&1` started after the
above unit/lint checks passed. Tool process session **8389** owns the runner.
Re-poll this handle before doing anything that might start another suite;
log silence or an observation timeout does not indicate a stopped process.

Read-only F-93 capture runs in tool process session **44853**:
`python3 /tmp/tide-adoption-kind-watch.py`. It reuses the earlier external
recorder with `kubectl --context kind-tide-test --request-timeout=5s get
jobs,pods -n chaos-resume-test` and JSONPath restricted to kind, name, UID,
creation time and status. Output: `/tmp/tide-adoption-kind-status.log`.
Stop only after the integration runner is terminal by creating
`/tmp/tide-adoption-kind-watch.stop`, then observe recorder completion.
Do not reuse the old lap-19 kubeconfig for the newly created cluster.

Environment inspected before launch: Docker client/server 29.5.2, Kind
0.31.0, kubectl 1.34.1; no Kind clusters present. Docker inventory: 189 images
(27.09GB), 11 volumes (15.69GB), build cache 11.64GB; nothing was pruned.
The Makefile rebuilds the manager/test images and creates only `tide-test`.

Next observations: retain rebuilt manager image ID and compare it with the
running manager Pod; read complete suite exit code and plain Go failures;
retain helper Job/Pod terminal capture and actual executed spec counts. Keep
F-93 unresolved regardless of a passing run. Continue contract/read-model work
while this gate runs, but do not start Stage runtime before step 0 qualifies.

## Contract and fixture slice (2026-09-14)

Previous turn: progress (real API regression plus passing required checks and
launch of the still-live integration runner). This turn adds
[Stage contract/1](stage-contract.md), the complete A01–A19
[intended verification map](acceptance-verification.md), and
[20 bounded design fixtures](fixtures/README.md). The checker passed all 20
expected outcomes, exit 0; [results](evidence/stage-fixtures.json) and
[source fingerprints](evidence/stage-fixtures-sha256.txt) are retained.
This is design projection validation, not product admission or execution.

Initial bounds: depth 4, direct fan-out 16, 64 active Stages, 256 active Tasks;
Project settings may lower them. Fixture counts exercise those maximum depth,
fan-out and inventory shapes. These limits remain subject to runtime
qualification, not asserted as measured throughput. Stage stays in the current
API group/version; legacy ownership remains exclusive from Stage Task ownership.

Step 1 is not complete: exact reused policy/status/rescope fields and typed
planning/expanded-edge/concurrent-limit fixtures remain before scaffolding.
The verification map identifies these gaps explicitly. No Stage runtime or
production UI edits were made during the integration image build.

Integration observation: Layer A passed 62/62, zero skipped, package exit 0
(73.235s). Layer A2 is running under the same live session 8389; the entire gate
has no result yet. Rebuilt local manager image is
`sha256:1f707a35f41999bd079f17979252659458bb1799261ba34273a15887df90365d`.
No manager Pod existed yet at image capture time, so live image equivalence
remains unverified. Recorder session 44853 is still live. Retain the pending
process handles above; do not launch a second integration run.

## Contract review completed (2026-09-14)

Previous turn classified as progress: schema draft, 20 fixture projections and
acceptance mapping added while the same integration runner remained live.
This turn completes [schema detail](stage-schema.md), expands to 33 typed
fixtures and records the [design review](acceptance-verification.md).
`python3 docs/design/tide-reimagined/fixtures/check_fixtures.py` passes 33/33,
exit 0. The current fixture report/fingerprints supersede the initial 20-case
report, whose result remains historical above. Two deliberately weakened
checker variants are caught by the negative fixtures:
[mutation evidence](evidence/stage-fixture-mutations.json).

Concrete review corrections: parent UID alone lacked revision membership, so
Stage.parentAdmission now binds the parent's revision/digest/child key; the
initial root manifest is deterministic and requires no Project planner Job;
Plan has inherited envelope coverage, not an own envelope; planning and
accepted-outcome events are distinct, and cross-graph cycles are rejected.
The design includes complete policy/status, revision rescope, reviewed import,
rollback gates and auxiliary planner-round identity. No browser mutation or
new out-of-scope service was added.

Step 1 is design PASS only. All Stage runtime acceptance rows remain NOT RUN;
A03's actual concurrency/API/artifact-byte behavior still requires production
regressions. The pending-batch fixture proves only the required combined
inventory decision. Root proposal and auxiliary strategy implementations do
not exist yet. Begin production workbench adoption next, while retaining the
runtime prerequisite gate.

Integration Layer A2 passed (controller package 73.167s); Kind is running plain
Go integration cases under session 8389. The actual manager Pod
`tide-system/tide-controller-manager-8664d7df-wmjsg`, UID
`8b908407-26c6-4a6d-ab5a-e32093ac4e69`, created `2026-09-14T05:24:56Z`,
reports the rebuilt digest exactly: [image evidence](evidence/halt-manager-image.txt).
The full suite has no exit result yet. F-93 recorder session 44853 remains live.

## Production UI baseline (step 2 started)

Used the redesign-existing-projects skill for inspection, subordinate to the
accepted dense workbench contract. Existing React 18/Vite 6/Tailwind 4 stack
and installed Chrome/Puppeteer were inspected; no dependencies added.
Built the current dashboard server from source (the old bin/tide-dashboard was
from June) and connected it read-only to the isolated Kind cluster.

Live local tools, to re-poll before restarting:
- Dashboard session **52047**: `KUBECONFIG=/tmp/tide-adoption-browser-kubeconfig
  /tmp/tide-adoption-dashboard --api-bind-address=127.0.0.1:8080
  --health-probe-bind-address=127.0.0.1:8081`; log `/tmp/tide-adoption-dashboard.log`.
- Vite session **1310**: `npm run dev -- --host 127.0.0.1 --port 5173 --strictPort`
  from dashboard/web; log `/tmp/tide-adoption-vite.log`.

`node /tmp/tide-adoption-ui-baseline.cjs` exited 0 using the existing local
Puppeteer/Chrome, real application and real API; no network fixtures were
intercepted. First attempt timed out on network-idle readiness; long-lived
streams keep connections open, so the successful check waited for the Project
response and main region instead. The integration suite had deleted its
Project namespace by capture time: this is an **empty-state baseline**, not a
loaded-hierarchy or complete pane audit.

Visually inspected [desktop](evidence/production-before-1440.png) and
[mobile](evidence/production-before-390.png); [DOM/error record](evidence/production-before.json).
Desktop document width is 1440 at 1440×960. Mobile document width is **498 at
390×844**, and the header controls visibly overflow. Zero JavaScript page
exceptions were observed. There is one unnamed main region; the screenshot
shows No projects and a reconnecting indicator. A populated deterministic
read fixture is still required to inspect the operational panes before UI
implementation. No frontend source was edited in this slice.


## Workbench identity foundation and responsive correction

Added native `uid` to Project summaries/details, child references, Plan details
and Task cards; child references also carry the resolved `parentUid`.
Contradictory explicit Project UID labels or parent owner references are
excluded from the legacy tree and active Milestone counts. Name-only historical
records remain readable. TypeScript wire types accept missing UID fields from
older servers; no synthetic UID is created. This is a foundation, not the
completed normalized Stage selection model. Project-name ambiguity, scoped
subscriptions, and all-role dispatch roster remain outstanding.

The focused regression first failed before the lineage guard, then passed one
executed test after it. [Command and result](evidence/workbench-identity.txt).
Required Go lint passed, exit 0, zero issues. Required `make test` is still
running as **session 7634**, log `/tmp/tide-workbench-unit.log`; re-poll this
handle before launching another unit run.

Changed the observed overflowing header to wrap controls, constrained the
Project picker, and used the dynamic viewport height for the shell. Visually
inspected [mobile after](evidence/production-responsive-390.png): document width
390 at 390×844, compared with 498 before. Desktop remains width 1440 at
1440×960. [Browser record](evidence/production-responsive.json) retains two
`fetchProject()` 404 page exceptions, so this is **not** a clean browser
acceptance run. The old PlanningDAGView mounts before initial selection and
calls an unqualified fetch without catching rejection; the integration
namespace was also changing during capture. Both scope identity and query
lifecycle require the shared-selection work. The visible two-pane layout is
not the required six-pane workbench or mobile pane access; A11–A17 remain
unfinished.

Frontend command correction: the repository root resolves Node 22.22.1 but
commands from dashboard/web initially selected Node 26.0.0, despite that
folder's `.nvmrc` specifying 22. The first `npm run test` exited 1 with 37/396
failures caused by unavailable localStorage under that runtime. Repeated with
`PATH=/Users/justinsearles/.asdf/installs/nodejs/22.22.1/bin:$PATH npm run test`
from dashboard/web: **38 files, 396 tests passed**, exit 0. The same explicit
PATH with `npm run build` passed, exit 0. No environment configuration was
changed. Logs: `/tmp/tide-workbench-web-tests-node22.log` and
`/tmp/tide-workbench-web-build-node22.log`.

The original isolated integration session **8389** continues. It has produced
a FAIL in generate-filter-ceiling at the Project seam: `stub-milestone-1` has
Controller=true ownership under `gf-plan-project`, while the assertion expects
`gf-project-project`. [Retained resource and failure extract](evidence/integration-generate-filter-failure.txt).
This is evidence of another fixture Project materializing the shared child
name; whether the fixture or production collision handling is at fault remains
unresolved. Do not classify it as a missing owner reference, a halt-fix
regression, or a passing suite. The complete suite exit/result is still
pending. F-93 remains unresolved, and status recorder **44853** stays live
until the integration process ends. Existing dashboard **52047** and Vite
**1310** remain live; the dashboard binary predates this UID API patch and
needs rebuilding before checking that API change through real endpoints.


## Shared identity, legacy adapter, and snapshot foundation

Previous turn classified as progress: UID API regression and responsive
correction were implemented and verified. This turn adds production-source
modules in dashboard/web/src/workbench: immutable ResourceKey/DispatchKey,
canonical selection URL encoding/decoding, legacy hierarchy normalization,
and a single-scope cancellable Project snapshot hook. Seven focused tests
cover reused names/namespaces, exact dispatch links, missing UID rejection,
native evidence retention, retained subtrees with replaced parents, late
responses despite ignored abort, and replacement-run rejection before costs
are exposed. No native record is rewritten and no UID is synthesized.

These modules are **not yet mounted by App.tsx**. The next vertical slice is
the actual workbench shell consuming this snapshot/selection foundation,
then the six pane adapters and normalized all-role read service. They do not
claim A13/A14 browser acceptance or complete legacy compatibility. The current
hook accepts only legacy Project payloads; native Stage mode will require its
own read service/adapter. Updated the component contract's identity and target
containment language to match the foundation and adopted Stage specification.

Focused verification from dashboard/web, explicit Node 22 PATH:
`npm run test -- src/workbench` — 2 files, 7 tests PASS.
`npm run build` — exit 0. Initial TypeScript check caught an afterEach callback
returning VitestUtils instead of void; fixed and reran tests/build successfully.
[Retained result](evidence/workbench-model-checks.txt).

Required `make test` session 7634 completed **exit 0**: dashboard/api 10.347s,
controller 168.338s, all selected packages passed.
[Unit evidence](evidence/workbench-unit.txt). Integration session 8389 and
F-93 recorder 44853 remain live; the previously recorded generate-filter FAIL
is not resolved by later passing winner-carry or import specs. Do not restart
the suite solely because it is still running.


## Production workbench shell connected

Previous turn classified as progress: shared identity/adapter/snapshot modules
and seven regressions were added and passed. This turn mounts them through
`/workbench` in the production React entry point. The existing root/legacy App
remains available while adoption is incomplete. Project selection is qualified
by namespace and UID; resource selection updates canonical query parameters,
and Back restores selection independently of local dock geometry.

Added six persistent pane slots, Default/Monitor/Debug/Review presets, pane
type selection, movement earlier in the order, hide/show, temporary focus and
Escape restore, local named save/restore/reset, malformed-layout validation,
and column/row separators supporting pointer and keyboard input. Compact mode
shows one selected pane and exposes each pane through the access bar. Pins
retain explicit selection independently from following panes; a pin into a
different Project is labeled and requests selection of that Project instead
of displaying current-Project data under the pinned identity.

Explorer, containment list, basic Project/envelope budget, and native identity
inspection consume the actual snapshot model. Agents, Logs, Activity, richer
Evidence, Deliverables, Settings and Telemetry remain incompletely connected
and have explicit temporary notices. These notices are **unfinished required
work**, not acceptance exceptions. Explorer is still a flat selectable list;
keyboard tree navigation, child Tasks, complete dependencies, exact handoffs,
all-role dispatch inventory and streams remain to implement. The current
inspector is native read projection only, not a finished evidence inspector.
Explicit budget cap zero is labeled Not set; the UI does not infer effective
default limits from that field.

Verification:
- Node 22 `npm run build`: exit 0.
- Node 22 `npm run test`: **41 files, 405 tests PASS**, exit 0; includes malformed
  layout and preset validation. Logs /tmp/tide-workbench-shell-{build,tests}.log.
- `node /tmp/tide-workbench-shell-browser.cjs`: exit 0, zero page errors,
  production route with [deterministic read fixture](../../../../dashboard/web/src/workbench/__fixtures__/legacy.json).
  Six visible pane slots at 1440×960 and 1280×800; one pane at 390×844;
  document widths exactly match each viewport. Keyboard resize, focus/Escape,
  selection URL, Back, and geometry reload passed.
  [Browser results](evidence/workbench-shell-browser.json),
  [desktop](evidence/workbench-shell-1440.png),
  [1280 desktop](evidence/workbench-shell-1280.png),
  [mobile](evidence/workbench-shell-390.png).
  Visually inspected desktop and mobile. Script retained as
  [local procedure](evidence/workbench-shell-browser.cjs).

This is deterministic **shell** evidence, not real-cluster endpoint evidence,
complete layout interaction qualification, or A11–A17 PASS. Pointer resize,
all named-save/failure paths, populated eight-agent accessibility, and full
pane functionality still require browser qualification. A later wording-only
correction names the explicit budget cap and unavailable effective defaults.
The server process 52047 still needs rebuilding for the UID API before real
endpoint verification. Integration 8389 and recorder 44853 remain live, with
the generate-filter failure already retained; no suite terminal result yet.


## Dispatch inventory connected; baseline suite terminal

Previous turn was progress: the production workbench shell was connected and
browser-checked. Added GET `/api/v1/projects/{name}/dispatches`, requiring exact
namespace + projectUid. The endpoint resolves retained native Project,
Milestone, Phase, Plan and Task membership; verifies Job controller ownership;
projects each immutable Job once; preserves role, reducer activity, attempt,
state/times and exact Pod/container identities. It emits no container env,
arguments or credentials. Reporter membership works without Project labels.
Current retained Jobs/Pods coverage excludes TTL-deleted history. Reads have a
10-second deadline and reject more than 4096 namespace Jobs/Pods or combined
legacy members instead of presenting truncated counts as complete.

Agents now polls this read endpoint, aborts on scope changes, verifies response
Project identity and exposes exact Job/Pod selection. Infrastructure attempt
is not labeled verification iteration. Source metadata is connected; **log
streaming is still not connected**. Task-owned dispatch selection still needs
the Task scope adapter to populate every following inspector. Native Stage
membership is not implemented yet. No A15 completion claim.

Verification [summary](evidence/dispatch-checks.txt): focused Go identity/role
regression PASS; required lint PASS after extracting request handling from
projection (initial cyclomatic-complexity failure); `make test` session 78562
exit 0 (dashboard/api 4.459s, controller 115.552s); frontend build exit 0 and
41 files / 405 tests PASS. [Eight-dispatch browser fixture](../../../../dashboard/web/src/workbench/__fixtures__/dispatches.json),
[results](evidence/workbench-roster-browser.json),
[desktop capture](evidence/workbench-roster-1440.png),
[procedure](evidence/workbench-roster-browser.cjs). Visually inspected desktop.
Exact pod UID selection and Back to the prior dispatch passed, with no page
errors. Initial browser assertion wrongly expected Project after inserting a
dispatch-selection step; corrected to assert the actual prior dispatch.

Rebuilt the dashboard as `/tmp/tide-dashboard-dispatch`; gracefully stopped
old session 52047 and started replacement **84728** with the existing isolated
Kind kubeconfig. [Real endpoint response](evidence/dispatch-real-endpoint.json)
returned HTTP 200 with eight Jobs from verifier-concurrency-test: Project
planner/reporter, three Task executors and three Task verifiers, all with Pod
identity. This is real API evidence for those four roles, not reducer runtime
qualification. A subsequent unmocked browser capture overlapped namespace and
cluster teardown and timed out (session 89211 exit 1); it does not count as
real browser PASS. Vite session 1310 remains the existing frontend server.

**Baseline integration is now terminal:** `make test-int` session 8389 exited
**2**. Layer A 62/62 PASS, Layer A2 controller PASS (73.167s), Kind **36/37 PASS,
1 FAIL**, zero skipped. The only test failure is TestIntegrationKind's
previously captured generate-filter Project-seam ownership assertion. Plain Go
checks after Ginkgo passed; the package/suite exit is FAIL.
[Final summary](evidence/integration-final.txt). The suite deleted tide-test;
do not restart just to seek green. Investigate the competing fixture Project
and child-name collision before the next qualification run. Stage runtime's
baseline gate is not cleared.

Stopped F-93 recorder 44853 via its task-owned stop file after suite completion;
recorder exited 0. [Current-run terminal evidence](evidence/f93-current-run-status.json)
contains the release-writer Job Complete=True and Pod Succeeded/exit 0, with
UIDs and timestamps. This does not recover the historical lap-18 missing
terminal condition: **F-93 remains unresolved**. Dashboard 84728 now references
a deleted test cluster, so its cached responses cannot establish fresh runtime
evidence until an isolated cluster is available again.


## Exact dispatch log connection

Previous turn was progress: real dispatch read service, roster and terminal
integration evidence were added. Added GET
`/api/v1/projects/{name}/dispatch-log`, requiring namespace, Project UID,
Job name/UID, Pod name/UID and container. It validates native membership and
controller ownership, opens only that source, and rechecks Pod UID before
releasing bytes to reject a name-replacement race during pods/log opening.
Normal EOF emits `ended`; identity/read failures emit `source-error`; idle
closure remains distinct. The old task-log route is retained unchanged.

The workbench binds exact Pod/container selection from Agents, displays source
identity, supports container rebinding, search, pause-display with continuing
bounded retention, follow and explicit reconnect. Buffers hold at most 1,000
lines and 524,288 characters; individual lines are truncated at 16,384
characters with a marker. The shared SSE hook now supports disabling duplicate
raw event retention for callback consumers, and the console uses that option.
Pinned log container changes update the pin rather than the global selection.

[Checks](evidence/dispatch-logs-checks.txt): focused backend test passes six
subcases (valid/ended, wrong Project/Job/Pod/container, replacement during
opening), required lint exits 0, frontend 42 files / **407 tests PASS**, and
production build exits 0. Required `make test` remains running as **44944**,
log `/tmp/tide-dispatch-logs-unit.log`; re-poll that handle before another run.
Browser fixture check exits 0 with no page errors: exact-source output appears,
switching Pods clears the previous output, EOF shows Ended, and Back returns
to the prior selected dispatch. [Results](evidence/workbench-logs-browser.json),
[bound log capture](evidence/workbench-logs-bound.png),
[procedure](evidence/workbench-logs-browser.cjs). Visually inspected the bound
console. A final source-label wording edit also includes container beside Pod.

This proves fixture interaction, not actual pods/log streaming in Kind. The
cluster was deleted by the completed suite. Server process 84728 predates the
new log endpoint and references that deleted cluster. Actual stream
qualification, paused-stream failure/reconnect cases, event activity, Task
scope inspection and Stage-native ownership remain outstanding. No full
A14/A15 pass claimed.

Additional baseline investigation while checks ran: the generate-filter spec
applies all four root trees in one namespace with the Project planning strategy
enabled; it does not isolate the three hosting Projects from root planning.
The captured competing root therefore has a plausible dispatch path. More
significantly, `internal/reporter/materialize.go` handles AlreadyExists by
checking only superseded state (`rejectSupersededNameCollision`), without
comparing the existing occupant's owner to the intended parent. This can
report successful materialization for a different owner's child. Next action:
reproduce that case in a focused reporter test and fix ownership validation;
then correct fixture isolation as needed before another qualification run.
Do not hide the production collision with a weaker integration assertion.

Final poll: required `make test` session 44944 completed **exit 0**. All selected Go packages passed; this supersedes the pending status above.


## Reporter ownership repair and focused requalification

Previous turn classified as progress: exact log streaming and tests completed.
Reproduced the integration-exposed reporter defect with three failing cases:
another Project, a deleted incarnation of the same Project name, and a
non-controller owner reference all counted as successful materialization.
`rejectChildNameCollision` now requires the intended controller's kind/name/
UID/API version, rejects conflicting Project UID anchors, and preserves the
superseded-child error. The occupant is never reparented or overwritten.
Existing idempotency tests now create realistically owned prior children.

Also repaired AlreadyExists followed by Get NotFound: that is now a retryable
error, not false success. A fault test deletes the occupant between those
operations and proves a subsequent pass creates the intended child.
[Red/green and full-check evidence](evidence/reporter-ownership-regression.txt).
Focused regressions, complete reporter package, required lint, and `make test`
all passed. Full unit session 57214 exited 0 (controller 101.901s, reporter
2.448s). The Kind package compiled; its `-run '^$'` check executed no specs
and is explicitly not runtime evidence.

Fixture cause: Project planner suppression is only durable for imported
projects, not hand-authored descendants. The old four-tree fixture therefore
allowed hosting Projects to bootstrap competing `stub-milestone-1` outputs.
Corrected the bounded fixture using existing configuration rails: lower seams
remain N=2; the Project chart default becomes N=3; hosting Projects retain
maxShape=2 and park their unrelated root round; gf-project-project permits 3
(including its Task expansion rail). The convergence helper now checks all N
candidates and verdicts, and the test additionally proves hosting root seeds
are absent after their lower seams complete. Strict real-target ownership
assertions remain. This is a deliberate fixture change, not a weakened pass
condition or an explanation inferred from a green rerun.

**Active runtime qualification: session 2284**
`make test-int-kind-prep > /tmp/tide-reporter-kind-focused.log 2>&1 &&
go test ./test/integration/kind -run '^TestIntegrationKind$' -count=1
-timeout=30m -ginkgo.focus='Generate-and-filter round' -ginkgo.v
>> /tmp/tide-reporter-kind-focused.log 2>&1`.
Confirmed no Kind clusters existed before starting. This rebuilds the patched
images, creates isolated tide-test, and executes only the previously failing
spec. Re-poll the same handle; do not restart on an observation timeout.
No result or deployed image verification exists yet for this run. A focused
pass will not replace the required complete-suite qualification.

Additional read-model gap found from the real hosting-chain code:
Project-root rounds create auxiliary Plan/Task ownership outside the fixed
Project→Milestone→Phase→Plan→Task sequence. The current dispatch inventory's
fixed membership traversal can omit those auxiliary dispatches. It needs
bounded UID-owner closure plus legacy fallback, with a regression for root
and nested strategy-host chains. This remains required A15 work; the earlier
real eight-dispatch response qualified ordinary roles only. No Stage runtime
or full workbench completion claimed.


## Auxiliary dispatch membership and salvage qualification finding

The UID-owner closure now includes root-owned hosting Plans, seed Tasks and
Task-owned candidates, while retaining fixed legacy fallback and rejecting
foreign Project labels and orphan ownership chains. Real endpoints exposed
12/12/7/14 retained dispatches across the four fixture Projects. Rung-typed
Task dispatches carry native Job role `executor`; the read projection now
reports their logical `planner` role and retains `jobRole` as provenance.
Reduce Tasks similarly project reducer activity. No synthetic reducer Job is
invented for controller-only reduction.

Focused membership/role and exact-source tests passed. Required `make
lint-fix && make test` session 83287 completed exit 0, zero lint issues.
[Detailed evidence](evidence/auxiliary-dispatch-checks.txt). Real reporter
streams reached clean EOF with zero frames; the attempted real browser
planner selection timed out against the pre-normalization server. Those
observations do not qualify nonempty planner logs or A15 in full.

Focused Kind session 2284 completed **exit 1**: 1/37 specs ran, 0 passed,
1 failed, 36 skipped, package 424.964s. Strict winner ownership remains in
place. The next failure was salvage staging: all three attempts of the
plan-seam salvage Job reported `push mode requires --branch`. Hosting
Projects had `GenerateFilterRoundParked=True` and empty Git status.
Inspection found `reconcilePhase3Lifecycle` invokes planning before branch
initialization/clone, so a parked root planner starves Git setup required by
existing descendants. [Retained failure](evidence/reporter-focused-kind-failure.txt).
Cluster cleanup completed. A regression is being added for parked planning
with independent Git setup; runtime requalification remains required.
Stage runtime, complete workbench, and full-suite acceptance remain unfinished.


The parked-Project Git regression reproduced the missing branch (exit 1)
and now passes (exit 0). Planning runs after branch initialization and clone
handling. The regression also proves the Project round remains parked and
creates zero root Tasks. [Regression evidence](evidence/parked-project-git-regression.txt).
Required `make lint-fix && make test` is running with logs
`/tmp/tide-parked-git-{lint,unit}.log`; collect its terminal result before
another source edit. Rebuild images before the next focused Kind run.


## Shared legacy scope inventory, including auxiliary Tasks

Previous turn was progress: lifecycle regression and fix. Its required checks
(session 40360) completed exit 0 with zero lint issues. This turn added
`GET /projects/{name}/scopes`, requiring exact namespace/Project UID and sharing
Agents' bounded membership traversal. It returns native state, conditions,
dependency declarations and actual parent UIDs for legacy scopes, strategy
hosts, seed Tasks and candidates. Incomplete list pagination fails explicitly.
It does not return credential settings or synthesize a dispatch schedule.

The production workbench merges that inventory with retained budget projections;
server membership determines which scopes appear. Scope identity mismatch fails
the snapshot, late responses remain suppressed, and unrooted cycles never join
the Project. Auxiliary Task selection now updates explorer, containment and
budget panes instead of reporting the Task absent. Native kinds remain visible.

Focused API tests passed (1.058s, /tmp/tide-scopes-api.log), including shared
membership and replacement-UID HTTP 409. Eleven workbench tests and production
frontend build passed; the existing chunk-size warning remains. Browser checks
confirmed actual-parent containment and auxiliary Task selection at 1440×960,
1280×800 and 390×844, no overflow or browser errors. Visually inspected desktop
and mobile captures. [Browser results](evidence/workbench-scopes-browser.json),
[desktop](evidence/workbench-scopes-1440.png),
[mobile](evidence/workbench-scopes-390.png). Deterministic intercepted responses
qualify this interaction only; real-endpoint qualification remains pending.

**Active session 35395** runs sequentially:
`make lint-fix > /tmp/tide-scopes-lint.log 2>&1 && make test >
/tmp/tide-scopes-unit.log 2>&1 && make test-int-kind-prep >
/tmp/tide-parked-git-kind.log 2>&1 && go test ./test/integration/kind
-run '^TestIntegrationKind$' -count=1 -timeout=30m
-ginkgo.focus='Generate-and-filter round' -ginkgo.v >>
/tmp/tide-parked-git-kind.log 2>&1`.
Poll this handle; do not restart on quiet buffered output. Inspect the rebuilt
manager identity and full terminal status. No Stage runtime or acceptance-matrix
completion claimed. Next read-model work includes dependency projection,
Activity, complete scope inspection and budgets; real planner-stream browser
qualification can use the next live isolated cluster.


## Workflow dependency declarations

Previous turn was progress: shared scope endpoint and auxiliary selection.
Added a production Workflow pane with separate containment, planning and
execution views. The distinction follows `internal/controller/depgraph.go`:
Milestone dependsOn belongs to planning; Phase/Plan/Task declarations contribute
to execution. Name collisions display all matching native scopes and an
ambiguity notice; missing references remain explicit. Clicking a target uses
its immutable scoped UID. Expanded Task edges, derived waves and graph viewport
behavior remain required unfinished work; the pane does not infer them from
containment or claim declarations are a complete dispatch schedule.

Thirteen workbench tests and frontend build passed. The first interaction test
used an incorrect accessible-name regex; corrected it to match the observed
`shared Task` name, then both new tests executed successfully. Browser checks
at all three required widths passed with no page overflow or browser errors,
including unresolved reference display and exact dependency target selection.
Visually inspected the desktop capture.
[Results](evidence/workbench-workflow-browser.json),
[desktop](evidence/workbench-workflow-1440.png).

Session 35395 remains live. Its scope lint and unit stages passed and Kind prep
is creating/loading isolated `tide-test` before the focused suite (log
`/tmp/tide-parked-git-kind.log`). Continue polling the same handle and inspect
actual image/resource identities before real-endpoint browser qualification.
The full adoption scope and acceptance matrix remain active and incomplete.

Dashboard build session 44721 targets `/tmp/tide-dashboard-scopes` for the next real-endpoint check. Existing local dashboard remains the older auxiliary binary; refresh the test kubeconfig and replace that verified process after the new build succeeds.


## Domain Activity and focused runtime qualification

Previous turn was progress: dependency declaration UI and tests. Added
UID-scoped `GET /projects/{name}/activity`, returning retained Kubernetes
Events for current native scope identities. It rejects replacement Projects,
filters mismatched kind/name/UID references, preserves occurrence counts and
latest Event/series timestamps, bounds reads and returns at most 500 events.
The Activity pane polls every five seconds with pause/follow, scope filter,
search, source/time/count and exact scope selection. Paused data never follows
a replacement Project. Coverage explicitly excludes TTL-expired history;
Job/Pod-only Events and durable audit history are not covered by this endpoint.

Fourteen workbench tests, frontend build, focused API tests, and required
`make lint-fix && make test` (session 78345) passed, zero lint issues.
Dashboard chart grants only Event `list`; the RBAC floor assertion now requires
it, and `make helm-rbac-assert` passed. Browser fixtures passed at all three
widths with no errors/overflow; visually inspected the Activity desktop pane.
[Browser evidence](evidence/workbench-activity-browser.json),
[desktop](evidence/workbench-activity-1440.png).

Focused runtime session 35395 completed **exit 0**, Kind package 238.772s.
Command focused the generate-and-filter spec; successful Go output omits the
Ginkgo count because `go test -v` was absent, so no printed executed-spec count
is claimed. The inspected spec retains four-seam ownership, salvage and prune
assertions. Observed deployed manager digest:
`sha256:789b60430442de77173d35b8ca315998cc1f4265eafd57ed35af368c5cadad23`.
Reporter digest remains `6adc92740c338fc1796b4fa9e393f1dd9a771f712e8110c106b16eb45b03ad70`.
Log: `/tmp/tide-parked-git-kind.log`. Cluster cleanup completed.

Real browser qualification remains NOT PASSED. First local dashboard start
exited because CRDs were not yet installed. Restarted after actual Projects
appeared, but the focused suite removed the cluster before browser readiness.
Do not repeat the same short-window approach: start a current dashboard only
after CRD availability during the longer full suite and verify its HTTP health
before opening the browser. Local session 66640 is the scopes-only binary,
not the latest Activity endpoint.

**Active full integration session 46562:**
`make test-int > /tmp/tide-adoption-full-integration.log 2>&1`.
This runs envtest, heavy controller tests and full Kind with verbose output.
No result yet. A dedicated F-93 recorder `/tmp/tide-f93-followup-watch.py`
captures release-writer Job/Pod status into
`evidence/f93-full-followup-status.json` when observed; stop it using
`/tmp/tide-f93-followup.stop` after this run. Historical F-93 remains unresolved.
Full Stage runtime and remaining workbench/acceptance requirements stay active.


## UID-bound Project settings and Layer A fixture correction

Previous turn was progress: Activity read endpoint, UI and required checks.
Reused ProjectSettingsPanel inside the workbench utility pane. Settings now
accept an exact Project UID with namespace, reject replacement runs (HTTP 409),
and include response identity for client validation. Existing callers without
UID remain compatible. A regression first reproduced HTTP 200 for an old UID,
then passed after the fix. Requests abort on identity change/retry/unmount;
a test proves late transport responses cannot replace current settings.
Secret reference names remain the only Secret fields read by this endpoint.
The pane explicitly names its Project; empty model fields say Not set on Project.

Settings API tests passed. Twenty-six settings/workbench tests and production
build passed before the final text clarification; final verification sessions
95324 and the settings browser rerun are pending. Earlier browser check passed
at all three widths, with no overflow/errors; visually inspected mobile.
[Browser evidence](evidence/workbench-settings-browser.json).
Required settings Go checks session 8570 is pending; logs
`/tmp/tide-settings-{lint,unit}.log` (lint zero issues).

Full integration session 46562 terminated **exit 2** in Layer A: 61/62 passed,
1 failed, zero skipped; package 76.484s. Layer A2/Kind did not execute.
Failure: planner_dispatch_test.go's model-override fixture bypassed initialization
by stamping BranchName but left CloneComplete false while configuring no clone
image. Captured error: clone Job rejected because container image is required.
The lifecycle ordering fix correctly exposed this incomplete fixture setup.
Updated only that bypass to stamp CloneComplete=true, preserving all model and
dispatch identity assertions. Focused real envtest command (explicit installed
1.36.2 assets, -run TestIntegrationEnvtest, -ginkgo.focus='subagent.levels
override-key mapping', -v) passed: 1/62 ran, 1 passed, 61 skipped, 8.434s.
Log `/tmp/tide-model-override-focused.log`. Full suite still requires a new run
after this correction and required checks; don't claim full integration pass.

Stopped the follow-up F-93 recorder via `/tmp/tide-f93-followup.stop` because
this run never reached Kind. The prepared tide-test cluster may remain from
prep; inspect it before the next full integration. Reuse the supported suite
cleanup rather than deleting unrelated clusters. Historical F-93 remains open.


Final settings UI tests/build session 95324 and browser session 77825 passed
exit 0 (26 tests; all three widths, no errors/overflow). Required API settings
checks session 8570 passed exit 0. Fixture correction postdated its lint phase,
so **session 44170** now runs `make lint-fix`, `make test`, then `make test-int`
sequentially with logs `/tmp/tide-settings-final-{lint,unit}.log` and
`/tmp/tide-adoption-full-integration-2.log`. Confirmed only tide-test exists.
F-93 recorder restarted as session 72309 with the same bounded capture script.
Do not restart these on a quiet log; poll their handles. Full adoption remains
incomplete, including Stage runtime and full production read/UI qualification.


## Optional telemetry utility

Previous turn was progress: UID-bound settings and the corrected model fixture.
Connected the telemetry pane to the existing dashboard config and shared
PhoenixTraceLink. It displays explicit enabled/disabled/unknown metrics
configuration, valid HTTP trace destination and the selected scope's recorded
span. A missing/zero/invalid span never creates a link; scope selection removes
an inapplicable link immediately. Exact-Project-UID metric charts remain
explicitly unavailable; optional telemetry is not used as acceptance evidence.

Full frontend verification passed: **412 tests in 44 files**, production build
exit 0 (existing large-chunk warning). Browser checks passed at 1440×960,
1280×800 and 390×844, including trace link appearance/disappearance with scope
selection; no page overflow or browser errors. Visually inspected mobile.
[Browser results](evidence/workbench-telemetry-browser.json),
[mobile](evidence/workbench-telemetry-390.png).

Session 44170 completed its final lint/unit stages successfully and is now
running full integration prep (`/tmp/tide-adoption-full-integration-2.log`).
Do not restart it. F-93 recorder session 72309 remains assigned to this run.
Dashboard build session 52562 creates `/tmp/tide-dashboard-workbench` with
current Activity/settings APIs; start it only after the actual test CRDs exist.
The prior `/tmp/tide-dashboard-scopes` process PID 92226 still targets the old
cluster endpoint and is task-owned; replace it when the new server is ready.
Stage runtime, derived execution edges/waves, full inspection/evidence/budget
workflows and complete acceptance qualification remain unfinished.

Dashboard build 52562 passed. Replaced verified obsolete PID 92226. **Session 54482** waits for all six test CRDs to be Established, refreshes `/tmp/tide-workbench-live-kubeconfig`, then execs `/tmp/tide-dashboard-workbench` on 8080 (log `/tmp/tide-dashboard-workbench.log`). Confirm HTTP readiness and current Project UIDs before the real browser check.


## Keyboard ownership explorer and live qualification setup

Previous turn was progress: telemetry utility and full frontend checks.
Replaced the flat scope buttons with an ownership tree: depth-first native
containment, descendant counts, collapse/expand, selected state, roving focus,
Arrow Up/Down/Left/Right, Home/End and native Enter/Space selection. Search keeps
matching ancestors for context; a flat Active scopes view excludes terminal
containers and Task/Project rows. Strategy hosts/candidates retain their actual
ownership. External selection exposes its ancestor chain. Keyboard selection
and pointer disclosure controls do not rewrite resource identity.

Sixteen workbench tests and production build passed. New tests cover ordering,
counts, collapse, parent focus and flat view. Browser checks confirmed root
collapse/expand, child focus, Enter selection by UID, parent navigation and
no overflow/errors at all three required widths. Visually inspected desktop.
[Browser evidence](evidence/workbench-explorer-browser.json),
[desktop](evidence/workbench-explorer-1440.png). Full accessibility acceptance
is not yet claimed; other panes/interactions still require complete coverage.

Full integration session 44170 remains live. Layer A now passes **62/62**
(65.847s package), Layer A2 passes (67.262s), and Layer B is running. Dashboard
session 54482 started only after CRD establishment; verified HTTP 8080 responds
with the current Project inventory. No frontend request interception is used
by the next check: **session 26712** runs `/tmp/tide-live-workbench-browser.cjs`,
watching for a real completed planner Job/Pod, then opening its exact
Project/owner/Job/Pod/container URL. It will capture EOF and log character
count/hash plus Activity availability and screenshots in `evidence/workbench-live-*`.
No result yet. Do not restart on quiet polling. F-93 recorder 72309 is still
assigned to this full suite. Stage/runtime and the full acceptance goal remain
active and incomplete.


## Scoped artifacts and visible provenance

Previous turn was progress: keyboard explorer and live qualification setup.
Bound workbench artifact requests to Project UID, scope UID, namespace, kind
and name before credentials/Git access. Optional identity parameters preserve
legacy callers; supplied identity must be complete and match current shared
membership. Responses include identity even for no-git/absent states, and the
client validates it. A regression reproduced old-Project HTTP 200, then passed
with HTTP 409. Added current-empty-state and stale-scope coverage.
ArtifactViewer now cancels obsolete/retried requests and rejects late responses.

Evidence and Deliverables reuse the Git artifact viewer. The UI explicitly
identifies these as legacy named-path artifacts; it does not equate presence
with revision approval, acceptance, export, sharing or deployment. These latter
read/handoff requirements remain incomplete. Native scope inspection remains
available separately. Browser verification caught that the existing viewer
received but never displayed branch/commit provenance. Captured the actual
missing display, then added branch, commit and active file path. No fabricated
revision binding is introduced.

Focused artifact API tests passed (1.082s). Twenty-five artifact/workbench tests
and production build passed. Browser checks passed at 1440×960, 1280×800 and
390×844 with no overflow/errors; visually inspected mobile provenance/content.
[Browser evidence](evidence/workbench-artifacts-browser.json),
[before](evidence/workbench-artifacts-before.png),
[after mobile](evidence/workbench-artifacts-390.png).
Required `make lint-fix && make test` is session **77390**, logs
`/tmp/tide-artifacts-{lint,unit}.log`; lint passed, unit terminal result pending.

Full integration session 44170 continues through Kind. Plain Go oversight
checks passed through cull, budget and rescope; Ginkgo BeforeSuite reuses the
same tide-test cluster (not a new endpoint). Live planner browser observer
26712 remains pending, dashboard 54482 is serving the earlier current
workbench binary (before artifact UID additions), F-93 recorder 72309 remains
active. Preserve these processes; collect authoritative terminal results.
The full Stage adoption and A01–A19 acceptance requirements remain unfinished.

### Budget coverage audit and label correction — 2026-09-14

Observed the production Budget pane with deterministic read fixtures before
editing: it called Project CostSpentCents “settled” and subtree reservations
“Executor reserved”. Current authoritative code contradicts these claims:
BudgetStatus.UnknownCostDispatches retains conservative charges in
CostSpentCents; budget.DescendantReservationUIDs and SubtreeSpendIndex include
planner/verifier source reservations at intermediate rungs. Settled subtree
figures are Task LoopStatus.CostCents totals. The older executor-only comment
in controller/budget_envelope.go is therefore stale relative to the reservation
implementation. Enforcement also calls SubtreeCommittedCents. This is an
**open runtime/contract discrepancy**, not resolved by changing labels; the
adoption requirement for executor-only envelopes remains required.

Workbench now labels these as Project recorded charges, Scope allocation,
Task leaf settled and Subtree reserved, with actual coverage explained.
No accounting or controller behavior changed. Do not derive billing ancestors
from auxiliary controller-owner tree edges: existing subtree attribution uses
Task.Spec.PlanRef → Plan.Spec.PhaseRef → Phase.Spec.MilestoneRef. Ancestor
constraints, effective defaults, Project reservations and attribution reads
still need implementation against authoritative semantics.

Verification: `node /tmp/tide-workbench-budget-browser.cjs` exit 0, coverage
label assertions passed, 1440×960 / 1280×800 / 390×844 had no page overflow or
browser errors. Inspected before desktop and after mobile images.
[Browser result](evidence/workbench-budget-browser.json),
[before](evidence/workbench-budget-before.png),
[mobile](evidence/workbench-budget-390.png). Reproduction script retained in
`evidence/workbench-budget-browser.cjs` (deterministic intercepted responses).
Node 22 `npm run build` exit 0; log `/tmp/tide-budget-web-build.log`.

Collected session 77390 terminal exit 0: required artifact changes
`make lint-fix && make test` passed, lint reported 0 issues; logs
`/tmp/tide-artifacts-{lint,unit}.log`. Full integration session 44170 remains
live, progressing through Kind (latest step: sibling Milestone planner Jobs).
Live planner browser observer 26712 remains pending; do not claim real log
qualification. Keep dashboard 54482 and F-93 recorder 72309 running.
Stage runtime and the full A01–A19 acceptance matrix remain unfinished.

### Project reservation read service and real scope-read failure — 2026-09-14

Added UID/namespace-bound `/projects/{name}/budget`. Uses the direct API reader,
4096+1 bounded Project-labelled Job list, and `budget.OutstandingObligations`
(the startup/admission projection) to collapse reservations and respect durable
acknowledgements. Pins Project lookup to the initial snapshot and checks its
resource version again after projection. PendingUsage returns a retryable 503:
it is already charged, so adding its unacknowledged reservation would duplicate
spend. Invalid estimates/source identity, truncated lists and failed reads do
not produce headroom. Returns recorded charges, reservations, unknown-cost
count, tokens, window, explicit cap and clamped headroom against that cap only.
This is not a full effective-admission decision or historical attribution.

BudgetPane polls every five seconds, validates Project identity, cancels stale
reads and removes obsolete amounts on scope changes/errors. Deterministic
browser checks assert $24.00 reserved and $391.38 headroom against the $500 cap;
1440×960 / 1280×800 / 390×844 passed without overflow or browser errors, mobile
visually inspected. Evidence: `evidence/workbench-budget-accounting-*`.
Two frontend race/identity tests and Node 22 production build passed, logs
`/tmp/tide-budget-web-{tests,build}.log`. First test-file write used a duplicate
cwd prefix and failed; corrected before the recorded two-test pass.

Live observer investigation found actual `/dispatches` 503 responses:
“dispatch ownership inventory unavailable”. Installed controller-runtime
v0.24.1 `cache/internal/cache_reader.go` unconditionally sets continuation to
`continue-not-supported` after List, even below the bound. The new scope reader
had treated that marker as truncation. Regression
`TestScopeInventoryUsesDirectReader` failed on the old implementation; scope
inventory now uses JobsReader (direct API reader in production), retaining real
pagination checks. Focused API tests passed (1.052s) including this regression
and reservation cases: running, completed but unacknowledged, acknowledged,
pending cross-object settlement, invalid estimate and replaced Project.
The initial reservation fixture used the wrong estimate label and was corrected
to native `tideproject.k8s/estimated-cost` after observing failures.

Required `make lint-fix && make test` plus build is session 84229; lint passed
0 issues, unit/build terminal results pending. Logs
`/tmp/tide-budget-api-{focused,lint,unit}.log`. Separate live build session60910
creates `/tmp/tide-dashboard-accounting-live` to replace verified dashboard
PID96581. Do not stop the live observer26712; its pending result was caused by
the scope-read failure above. Full Kind44170 and F-93 recorder72309 remain live.
**Follow-up:** ArtifactsHandler constructs DispatchesHandler without JobsReader;
wire the same direct-reader dependency there before claiming real artifact UID
qualification. Executor-only contract discrepancy, effective ancestor/default
limits, role attribution and all Stage runtime requirements remain open.

Collected session84229 terminal exit0: focused tests, lint (0 issues), full
required unit suite and dashboard build all passed. Separate live build60910
also exited0. Replaced old verified dashboard PID96581; live dashboard is now
session64898, `/tmp/tide-dashboard-accounting-live`, log
`/tmp/tide-dashboard-accounting-live.log`. This binary includes Budget and the
scope direct-reader repair, but predates the subsequent artifact reader wiring.

Observer26712 completed exit0 against real reporter-pod-test resources. The
production workbench rendered 3 dispatches, current scope membership, Project
accounting and Activity (0 retained events); the exact succeeded planner Pod
log stream reached Ended. Screenshots passed all three widths and desktop was
visually inspected. **This was an empty stream (0 retained lines)**. Initial
observer measurement incorrectly counted the 18-character “No matching output”
placeholder. Corrected evidence explicitly retains that viewport measurement
separately and records actual log characters/lines as zero; fixed observer
script to read retained-line count before measuring. Do not count this as
nonempty live-log qualification. Evidence `workbench-live-browser.json` and
`workbench-live-{1440,1280,390}.png`.

Wired JobsReader through ArtifactsHandler and router. Artifact test helper now
uses a cache client that refuses scope List plus a functioning direct reader;
`go test ./cmd/dashboard/api -run TestArtifacts -count=1` passed (1.067s).
Required follow-up lint/unit session76472 is running, logs
`/tmp/tide-artifacts-direct-{focused,lint,unit}.log`. Full integration44170
continues (bare Project cascade spec); F-93 capture72309 remains live.

### Effective Project cap sources — 2026-09-14

Budget read now returns absolute and rolling limits using the manager's shared
`budget.EffectiveCaps` resolver. Each field identifies Project versus installation
configuration, returns null for an unknown installation default, and distinguishes
configured zero (unlimited). Headroom is clamped per cap after recorded charges
and current outstanding reservations. It is not admission authorization.

Dashboard accepts paired `--budget-default-absolute-cap-cents` and
`--budget-default-rolling-window-cap-cents`; omitted defaults remain unknown.
Helm passes the same existing budget.defaults values to manager and dashboard.
No chart values changed. Rendered with absolute=12345 and rolling=6789; parsed
both Deployments and asserted identical exact flags, pass. The dashboard reports
supplied installation configuration, not attested runtime manager state; documented
standalone usage and this distinction in the design README.

API precedence tests pass (1.102s): unknown versus unlimited, Project cap above
installation default, rolling default, and exhausted headroom. Initial test
mistakenly reused newProject's 10000-cent explicit cap; observed failure and
explicitly cleared BudgetConfig for the unknown-default scenario. Two frontend
identity/race tests plus production build passed. Browser fixture verified cap
sources, rolling $100.00/$0.00 headroom and independent absolute headroom at
1440×960 / 1280×800 / 390×844, no overflow/errors; visually inspected mobile.
Evidence `evidence/workbench-budget-limits-*`; logs
`/tmp/tide-budget-limits-{focused,web-tests,web-build}.log`.

First required lint run reported four line-length errors. Corrected them; current
lint reports 0 issues. Required unit+build session68176 remains live, logs
`/tmp/tide-budget-limits-{lint,unit}.log`, output binary
`/tmp/tide-dashboard-limits`. Prior artifact direct-reader session76472 completed
exit0 (focused artifact tests, lint and full unit suite). Current serving dashboard
64898 predates defaults and artifact direct-reader wiring; rebuild/restart only
after collecting the new binary's result.

Current full integration44170 remains live, through the sticky verification
posture spec. Chaos-resume passed65.273s. F-93 follow-up capture now proves Job
15e2318f-729a-4042-8815-45889bb69d9e Complete=True, Pod
chaos-resume-release-writer-mfm4j Succeeded, release container exit0. Capture:
`evidence/f93-full-followup-status.json`. This proves this run's terminal result,
not the missing historical lap18; F-93 remains unresolved. Recorder72309 retained.

Next Budget ancestor read should follow verified native spec-reference semantics:
`resolveOversightOwnershipChain` in internal/controller/oversight_holds.go walks
Task.PlanRef → Plan.PhaseRef → Phase.MilestoneRef; missing refs stop intermediate
holds and Project is appended separately. Auxiliary display OwnerReferences are
not interchangeable with this chain. Effective ancestor limits, attribution,
executor-only contract reconciliation and all Stage runtime remain unfinished.

### Native ancestor envelopes in Budget — 2026-09-14

Added optional scopeUid to the Project budget read. It validates current scope
membership, walks native Task.PlanRef → Plan.PhaseRef → Phase.MilestoneRef,
and returns each configured envelope on that chain with immutable scope identity,
Task-leaf settled cost, outstanding source reservations, clamped headroom and
active BudgetExhausted conditions. Source costs/reservations contribute once to
each applicable row; ancestor rows overlap and must not be summed. Auxiliary
controller-owner trees do not replace this accounting chain. Missing refs are
disclosed; a foreign ancestor invalidates the scope accounting response. Uses
already bounded scope inventory and the same projected obligations as Project
accounting. This preserves current mixed reservation coverage; executor-only
contract reconciliation is still open.

BudgetPane binds requests and state to Project+scope UIDs, validates echoed scope
identity, removes obsolete rows on same-Project selection changes, and provides
exact-scope navigation from envelopes. Active budget holds remain visible even
with positive headroom; increasing allocation alone does not clear the hold.

Focused native-chain test passed (0.949s), covering auxiliary owner mismatch,
shared ancestor totals without duplicate source charges, active condition,
foreign ancestry and missing reference disclosure. Three frontend identity/race/
navigation tests and production build passed. Browser checks at 1440×960,
1280×800 and 390×844 passed without overflow or errors; inspected mobile
allocation/headroom/hold rendering. Evidence `workbench-budget-ancestors-*`.
Required lint reports 0 issues; unit session84851 remains live. Logs
`/tmp/tide-budget-ancestors-{lint,unit,web-tests,web-build}.log`.

Collected prior limits pipeline68176 exit0 (lint, full required unit suite and
`/tmp/tide-dashboard-limits` build). Current serving process64898 still uses
`/tmp/tide-dashboard-accounting-live`, before defaults/artifact direct-reader/
ancestor additions. Full integration44170 has now passed the repaired four-seam
generate-filter assertions (FAN-04), including hosting-root parking; terminal
suite result still pending. Preserve F-93 recorder72309/current evidence. Scope
accounting integration, role attribution, native Stage runtime and A01–A19 remain
unfinished; this is not the full adoption completion claim.

### Real scope accounting and nonempty reporter logs — 2026-09-14

Collected ancestor pipeline84851 terminal exit0: required lint (0 issues) and
full unit suite passed. Built `/tmp/tide-dashboard-ancestors` (session57750,
exit0), stopped verified prior PID3613, and started current dashboard session
15624 with isolated Kind kubeconfig. Log `/tmp/tide-dashboard-ancestors.log`.
This build includes defaults, artifact direct-reader wiring and scope envelopes;
standalone defaults deliberately omitted, so unauthored installation limits remain
unknown rather than assumed unlimited.

Real `/budget?scopeUid=...` returned HTTP200 for Task gamma in wave-test-project,
correct Project/Task UIDs, recorded2 cents, reserved100 cents, explicit cap100000,
headroom99898; rolling cap was null/unavailable as expected. Evidence
`evidence/workbench-ancestors-live.json`. This fixture had no configured ancestor
envelopes; it proves real scope binding and Project accounting, not a positive
real ancestor-envelope case.

Added endpoint fault cases validating the namespace/Project label/read bound,
truncated Job inventory422, read failure503, concurrent Project version change409,
stale selected scope409, and successful scope UID echo. Focused tests passed
1.030s; required follow-up lint reports0 issues, full unit session80772 remains
live, logs `/tmp/tide-budget-snapshot-{focused,lint,unit}.log`.

Nonempty real log observer27978 completed exit0. Production workbench bound
reporter Job cde33749-4081-4ac2-9a41-a288af7e704a / Pod
24bb92d2-08cc-4e13-8a79-68cf4363e9cd / container reporter in
verifier-concurrency-test. Stream ended with3 retained lines,543 characters;
viewport placeholder is excluded from measurement. Desktop1440/1280 and mobile390
passed without overflow/errors; visually inspected desktop. Retained JSON includes
immutable identities, content hash and counts, not raw log text. Evidence
`workbench-live-nonempty-browser.json`, script and screenshots. Log reports the
fixture's missing events.json plus idempotent child-materialization skip; Job
condition was Succeeded. This is nonempty REPORTER streaming evidence, not proof
of nonempty planner/executor/verifier output or full workflow success. Activity
read worked with0 retained Events in this fixture.

Full integration44170 remains live; current verifier concurrency spec observed
maximum2 at cap2, drained to0 and passed its no-stranded-Verifying assertion.
F-93 recorder72309 remains live. Stage runtime/A01–A19 remain unfinished.

Workflow follow-up: current execution_dag.go is name-label scoped and exposes
native Task.DependsOn plus Wave.Status.TaskRefs, defaulting missing wave to0;
it does not provide UID-qualified expanded edges or freshly derived waves.
Do not present that fallback as a derived wave. Shared native expansion is
internal/controller/depgraph.go buildScopeResolver/buildGlobalEdges: Task, Plan,
Phase references expand to Task edges with de-duplication; Milestone.DependsOn
is planning-only. Keep pkg/dag Kubernetes-free when reusing this resolver for the
workbench's remaining execution graph surface.

Collected budget snapshot fault pipeline80772 terminal exit0: focused tests,
required lint and full unit suite passed. Re-polled F-93 recorder72309: live.
Full integration44170 continues into push-lease specs; no suite terminal result yet.

### Full repaired baseline integration result — 2026-09-14

Collected full pipeline44170 terminal **exit0**. `make lint-fix`, `make test`,
`make test-int` completed. Full integration log
`/tmp/tide-adoption-full-integration-2.log`: Layer A envtest62/62 passed64.254s
(package65.847s); Layer A2 controller integration passed67.262s; Layer B Kind37/37
passed2251.310s, entire Kind Go package (including plain tests) passed2690.276s.
No terminal Go test failures. Manager image recorded for this run:
sha256:789b60430442de77173d35b8ca315998cc1f4265eafd57ed35af368c5cadad23.
HEAD remains cf773f385afe5e05bf0f27724937d89cfba806bf with authorized uncommitted
halt recovery, reporter ownership and parked-planner lifecycle fixes. The repaired
four-seam generate-filter spec passed all real assertions. This is the baseline
fix qualification, **not integration qualification of the subsequently added
execution graph walker/read projection or Stage runtime**.

F-93's current release-writer Job/Pod terminal result was captured before cleanup
in `evidence/f93-full-followup-status.json`; historical lap18 remains missing.
Requested recorder72309 stop via `/tmp/tide-f93-followup.stop` after full suite
completion. Do not rerun solely for more green samples.

### Expanded workflow read and derived waves — 2026-09-14

Factored native Task/Plan/Phase edge traversal into walkGlobalEdges in the existing
controller/depgraph.go. Existing buildGlobalEdges keeps its original de-duplicating
collector; the new bounded reader uses the same walker. Milestone prerequisites
remain planning-only. ReadExecutionGraph caps4096 members,4096 references/unique
edges and65536 expansion visits, rejecting a partial graph when a bound is hit.
It uses pkg/dag.ComputeWaves, returns cycles without a wave schedule, and discloses
references resolving to no Task members and names matching multiple scope kinds.
No schedule is persisted; pkg/dag remains Kubernetes-free.

New UID-qualified `/projects/{name}/workflow` reads bounded current membership,
projects edge endpoints/waves/cycles onto Task UIDs, and includes current Task
state, attempt, winner and reducer-strategy markers. This projects topology over
UID-verified members; it does not use the old execution-dag endpoint's missing-Wave
fallback0 or imply dispatch permission. The read API currently imports the shared
controller resolver; separating that pure native graph code into an internal
package can be revisited without duplicating dispatch semantics.

Workflow Execution now includes derived layers, selectable exact Task identities,
expanded edge list and cycle/empty-reference/collision diagnostics. It polls5s,
validates Project identity, aborts stale reads and clears prior Project data.
Visual inspection exposed older shared-snapshot state beside fresher graph state;
declaration rows now show scope kind only, with execution state in the graph.
Shared scope snapshots still require automatic freshness work; graph arrival may
precede the Explorer's current inventory. Do not claim full run coordination yet.

API UID edge/wave/replacement test passed1.524s. Shared resolver regressions and
new graph expansion/cycle/dense-fanout tests passed1.273s. Frontend4 tests and
production build passed. Initial frontend accessible-name matcher omitted a space;
corrected after failure. Browser checks passed1440×960 /1280×800 /390×844 with no
overflow/errors, tested wave-derived Task selection; mobile visually inspected.
Evidence `workbench-workflow-expanded-*`.

Initial lint found one redundant int conversion; removed it. Current lint reports
0 issues, required full unit session56686 remains live, logs
`/tmp/tide-workflow-{lint,unit,api-focused,core-focused,web-tests,web-build}.log`.
This change was made after the full baseline Kind manager image was built, so that
37/37 run does not qualify the new walker. Retained baseline summary and log hash
in `evidence/adoption-baseline-integration.json`. F-93 recorder72309 exited0 after
stop request; retain its recorded current terminal evidence and historical gap.
The full workbench and Stage runtime/A01–A19 adoption remain incomplete.

### Shared scope freshness — 2026-09-14

useProjectSnapshot now refreshes the Project/detail plus immutable scope inventory
five seconds after each completed read. Reads never overlap. Ordinary refreshes
retain the current model while fetching instead of publishing a loading model
that unmounts every following pane. Scope switches/manual refresh cancel the prior
request/timer; identity validation and obsolete-response suppression remain.
The shell shows snapshot time/refresh interval and Task counts grouped by native
state, derived from the shared scope inventory rather than dispatch counts.

New regression failed before implementation (no periodic third request) and passed
afterward: a deliberately delayed refresh keeps the current snapshot, does not
start overlapping reads, and publishes a newly materialized Task after completion;
unmount leaves no timer. All3 hook tests and production build passed. Browser
fixture adds a Task on the next scope read: Explorer and Task totals update without
manual refresh, selected UID stays unchanged and the Workflow control DOM node is
preserved (no pane remount). Passed1440×960/1280×800/390×844, no overflow/errors;
visually inspected mobile. Evidence `workbench-refresh-*`, logs
`/tmp/tide-snapshot-refresh-{red,tests,build}.log`.

Collected prior Workflow pipeline56686 terminal exit0: required lint and full unit
suite passed. No new Go changes in this freshness slice. The last full Kind run
still predates the shared graph walker. Current serving dashboard15624 predates
Workflow API; fixtures verify the new frontend, not that old binary's graph route.
Stage runtime, full inspector/handoffs, attribution and the remaining A01–A19
acceptance requirements are unfinished.

### Native scope inspector — 2026-09-14

The production Evidence pane now reads the selected immutable scope through
`GET /projects/{name}/inspector`, requiring namespace, Project UID and scope UID.
The bounded direct-reader inventory rejects replaced or foreign scopes. The
response exposes native state, condition generation freshness, configured boundary
policy and source, the controller-resolved authored verification contract, and
the legacy one-shot approval signal. Arbitrary annotations are excluded. The UI
refreshes every five seconds, cancels obsolete reads, and keeps artifact branch,
commit and path evidence separate from approval and acceptance. The component
contract documents the current implementation and remaining requirements.

Validation at HEAD cf773f385afe5e05bf0f27724937d89cfba806bf plus working edits:
`go test ./cmd/dashboard/api -run TestInspector -count=1` passed (two tests,
including five HTTP identity cases; package 1.494s). `make lint-fix` reports zero
issues. Initial full `make test` session31764 exited0; the added HTTP tests have a
fresh required lint/unit pipeline7190, collected with terminal exit0: both required
checks passed. Logs: `/tmp/tide-inspector-{focused,lint,unit}.log`.

Frontend `npm test -- src/workbench/ScopeInspector.test.tsx` passed 2/2;
`npm run build` exited0 using Node22.22.1 in dashboard/web. Browser fixture
`evidence/workbench-inspector-browser.cjs` exited0 at1440×960,1280×800,390×844,
with no page overflow or JavaScript errors. Inspected desktop and mobile PNGs;
JSON and screenshots are retained as `evidence/workbench-inspector-*`. This
fixture exercises inspection, stale conditions and artifact provenance. Its
unmocked expanded Workflow endpoint returns404 from the older serving binary;
these captures do not qualify the new graph endpoint or real inspector reads.

Legacy `tide approve <project>` discovers an awaiting child; it cannot serve as
an exact selected-scope handoff. No such command was presented as precise approval.
Spec generation is not a plan revision, authored iteration settings are not the
installation-resolved loop policy, and configured gate policy omits additional
runtime holds. Stage revision approval, effective policies and operator handoffs
remain unfinished. Stage runtime and full A01–A19 adoption are not complete.

### Exact legacy approval CLI — 2026-09-14

Added `tide approve <project> --target kind/name --expected-uid <uid>
--project-uid <uid> --resource-version <version>` for an inspected legacy scope.
All four flags are required together and exclude wave/system modes. Supported
kinds are Project, Milestone, Phase, Plan and Task. The path reads the exact
namespace/name, verifies both identities and the observed resource version,
requires child Project name/UID labels, and refuses terminating or non-awaiting
objects. An optimistic-lock merge patch rejects a concurrent target change;
there is no automatic retry or fallback to scope discovery. Successful output
states that the one-shot signal awaits controller consumption and is not
revision-bound acceptance. Default discovery and existing wave/system paths stay
available. CLI/gate documentation now describes this precise behavior and fixes
the obsolete `--level` / numeric-only `--wave` examples.

Focused `go test ./cmd/tide -run TestApproveExact -count=1` passed (package1.597s):
eight snapshot cases include selecting one of two awaiting siblings, stale
version, replaced scope/Project, foreign or absent UID anchor, failed target and
an injected concurrent write. The race attempts one patch, rejects it, and leaves
both targets unapproved. A second test exercises three incomplete/conflicting
flag combinations. Initial required lint found complexity and long lines;
extracted native-state reading and wrapped lines. Revalidation pipeline75048
exited0: `make lint-fix` reports0 issues and `make test` passed. Logs
`/tmp/tide-approve-exact-{focused,lint,unit}.log`. `git diff --check` passed.

This completes the CLI prerequisite, not its workbench integration. The inspector
must expose eligibility and the exact command before the UI can offer it. Stage
revision approval and the other requested operator handoffs remain required work;
this legacy snapshot guard does not satisfy A05 by itself.

### Workbench approval handoff — 2026-09-14

The inspector now returns an exact legacy approval command for an awaiting scope
with immutable Project labels and resource version. It supplies an explanation
for missing identity, failed/non-awaiting work, termination or an already-present
signal. Every argument is POSIX-shell quoted. The Evidence pane exposes the
command as selectable text and a copy button, reports clipboard failure with a
manual-copy fallback, and explicitly reports that copying submits no approval.
Scope/snapshot changes remount the handoff feedback using identity/resource
version/command; observed native state remains owned by reads. Component and gate
documentation reflect this behavior. No browser mutation route was added.

Focused `go test ./cmd/dashboard/api -run TestInspector -count=1` passed
(package1.493s), including six handoff eligibility cases and shell metacharacter
quoting alongside existing scope identity tests. `make lint-fix` passed0 issues;
full unit pipeline89749 exited0 (`make test` passed). Frontend five tests passed across
ApprovalHandoff and ScopeInspector. An initial production build found a test
cleanup callback returning VitestUtils; corrected to return void. Repeated tests
and `npm run build` exited0 under Node22.22.1 in dashboard/web.

Browser script `evidence/workbench-approval-handoff-browser.cjs` uses the real
production UI with deterministic responses and a captured clipboard adapter. It
clicks the visible copy button, verifies selected UID in copied text, and records
the non-submission feedback. Passed1440×960,1280×800,390×844 without overflow or
JavaScript errors; desktop/mobile screenshots inspected. Retained JSON and PNGs
are `evidence/workbench-approval-handoff-*`. The unrelated unmocked Workflow route
still reports404 from the old dashboard binary in this fixture. These are not
real-cluster handoff qualification. A read-only kubectl probe of the previous
isolated cluster failed with connection refused at127.0.0.1:55377; its prior
resources are no longer accessible there. No approval command was executed.

Logs `/tmp/tide-approval-handoff-{focused,lint,unit,web-tests,web-build}.log`.
Stage revision binding, remaining operator commands and real endpoint qualification
remain unfinished; the overall adoption goal remains active.

### Independent pinned Project reads — 2026-09-14

Closed the workbench placeholder that asked operators to switch back to a pinned
Project before loading that pane. `PaneSnapshot` gives each pinned pane its own
bounded Project/scope read lifecycle; following panes retain the single shared
snapshot. A matching shared snapshot seeds the pin during its first pending read,
including when shared selection switches before that read completes. Pin errors
remain visible without borrowing another Project's data. Unpinning aborts the
independent read. Pane rendering now uses its own Project identity for settings,
artifacts, explorer and other child readers. Pin headers include namespace,
Project name and resource; layout changes do not alter the pin selection.

Two new tests cover a delayed independent read across Project switching, DOM
identity retention, cancellation on unpin, and a503 read failure without foreign
snapshot fallback. Together with the three snapshot tests these passed5/5.
All workbench tests passed29/29 across12 files; the production build exited0.
Commands used Node22.22.1 from dashboard/web: `npm test -- src/workbench` and
`npm run build`. Logs `/tmp/tide-pinned-{snapshot-tests,snapshot-build,workbench-tests}.log`.
No Go changes were made in this slice; `git diff --check` passed.

Browser `evidence/workbench-pins-browser.cjs` pins Project A's Task Evidence,
switches the shared selector to Project B, waits beyond the5s refresh interval,
and verifies that A's inspector DOM node and exact UID command persist while B's
shared scope/totals render. Passed1440×960,1280×800,390×844 with no overflow or
JavaScript errors; desktop/mobile captures inspected. The initial fixture omitted
B's dispatch timestamp, yielding Invalid Date; completed that response and reran
successfully. Final JSON/PNGs are `evidence/workbench-pins-*`. These deterministic
browser responses prove the pin behavior, not restored real-cluster availability.
Live role streams and full A13/A14 coverage still need runtime qualification;
Stage runtime and the overall adoption remain incomplete.

### Execution graph navigation — 2026-09-14

Added `ExecutionCanvas` to the production execution view using the existing
React Flow library. Immutable Task UIDs identify nodes and expanded edges;
server-derived waves position parallel Tasks in columns. Nodes expose native
state, attempt, winner and reducer provenance. A locally controlled viewport
survives ordinary graph refreshes; Project identity resets it. Graph clicks select
the exact Task and shared selection highlights that node. Pan, zoom and fit
controls coexist with the retained keyboard-readable wave and dependency lists.
The graph now precedes declarations so it is usable in a dense Workflow pane.
No backend scheduling or permission behavior changed.

All workbench tests passed29/29 across12 files, and the production build exited0
after the final selection changes. Commands: Node22.22.1 `npm test -- src/workbench`
and `npm run build` from dashboard/web. Logs
`/tmp/tide-execution-canvas-{tests,build}.log`; `git diff --check` passed. The test
output includes React act warnings from asynchronous Workflow reads; no test
failed. No Go change required another runtime suite in this slice.

Browser `evidence/workbench-execution-canvas-browser.cjs` changes a Task's state on
the second graph read. It zooms, pans with the pointer, verifies the viewport
transform survives that refresh, clicks a node and checks exact UID selection
and highlighting. It then exercises fit at1440×960,1280×800,390×844. All checks
passed with no page overflow or JavaScript errors. Desktop and final mobile
captures inspected; JSON and screenshots retained as
`evidence/workbench-execution-canvas-*`. The unrelated budget/activity endpoints
in this deterministic graph fixture report unavailable against the old serving
binary/departed cluster; this is not a real-endpoint qualification result.

Planning/containment visualization, full accessibility and large real-runtime
graph qualification remain required; this closes only execution canvas navigation.
Stage runtime and full A01–A19 adoption remain unfinished.

### Current embedded workbench on isolated Kubernetes — 2026-09-14

Restored real read qualification after confirming Docker reported no Kind
clusters. Created `tide-workbench-read` with its own kubeconfig
`/tmp/tide-workbench-read-kubeconfig`; no default kubeconfig change. Kind0.31.0,
Docker29.5.2; node image
`kindest/node:v1.35.0@sha256:452d707d4862f52530247495d180205e029056831160e22870e37e3f6c1ac31f`,
Docker imageID `sha256:17b4349087ddad8a3d8b0353c6ae032ce336cd2161d26a989c8bee9fc43c2139`.
Applied current CRDs, loaded existing busybox1.36, and created the explicit
`workbench-read` fixture: Project/Milestone/Phase/Plan, two dependent Tasks,
five role-labelled Jobs and one retained core Event. Kubernetes initially rejected
empty Task file/output lists; corrected the fixture to satisfy its schema and
continued with existing scope UIDs. All five Jobs and Pods succeeded; their exact
terminal status and container imageIDs are retained.

Built through the repository production embedding workflow:
`PATH=<Node22.22.1>/bin:$PATH make dashboard-frontend` exited0, including all427
frontend tests across50 files. Built current dashboard and CLI; SHA256 respectively
`e8578d029531f898488368d557565ea1df47d3c9c848aff91faf39d1edb7886b` and
`a3fe25ee9d806704aaac8623ec116e3b63f29e8039acafb996ce8ca320b38fe0`.
`diff -rq dashboard/web/dist cmd/dashboard/embed/dist` and `git diff --check`
passed. The dashboard is serving the embedded app on127.0.0.1:8086 (probe8087),
session25030, against only this cluster, with explicit installation caps10000/5000.
Cluster and dashboard are retained for subsequent qualification.

All six current endpoints returned200: scopes, workflow, inspector, dispatches,
activity and budget. Assertions confirm two Task UIDs, one expanded edge, two
waves, five distinct roles and three100-cent reservations. Budget shows300 cents
reserved, Project headroom9700/4700, and overlapping Phase/Milestone headroom
700/1700 on allocations1000/2000. Overlapping rows are not added together. This
also demonstrates the known legacy envelope reservation coverage issue: native
planner/verifier reservations are included; executor-only runtime coverage is
still unresolved. No charges or settlement success are inferred from these reads.

The current embedded browser (no API interception) selected real Pod UID/container
sources for planner/executor/verifier/reducer/reporter. Each stream returned two
fixture lines and Ended. The graph and retained Event rendered;1440×960,
1280×800,390×844 passed without overflow or JavaScript errors. Browser requests
contained no writes. Desktop/mobile screenshots inspected. Copied the real
Milestone inspector's exact approval command, then qualified the CLI separately:
a deliberate metadata change made that command stale; it failed without setting
approval. A freshly inspected command succeeded. The inspector then reported the
signal present, withdrew the command, and retained AwaitingApproval state.

Evidence `evidence/workbench-read-live-*` contains procedures, narrow API captures,
UIDs, browser checks/screenshots, terminal records and approval results. Temporary
logs `/tmp/tide-{read-cluster-frontend,workbench-read-kind,read-cluster-crds,
read-cluster-image,dashboard-read-cluster}.log` supplement those durable records.
This is real API/Pod/log/CLI qualification using explicitly seeded states and
role labels. No controller manager ran these Jobs as an orchestration workflow;
the native Task Running states and unconsumed approval are deliberate fixtures.
It does not qualify Stage runtime, real planner/reporter materialization or
accounting settlement. Full A01–A19 adoption remains incomplete.

### Preserve executor reservation coverage — 2026-09-14

The real read fixture confirmed that native envelope totals include planner and
verifier reservations despite BudgetEnvelope's documented leaf-executor scope.
Tracing the calculation found that the in-memory store also loses the distinction
between a Task executor reservation and a verifier reservation on the same UID.
This turn implements the prerequisite classification, not the completed envelope
correction: OutstandingObligations now records leaf-executor eligibility from its
validated Job role/source, excluding higher-rung planning Tasks and reducer Tasks.
Recovery publishes that classification atomically with costs and Project scopes.
Live Task/Plan/level verifier reservation writes preserve non-executor identity;
executor/repair writes retain normal coverage. Release removes the classification.
Project totals, caps and charges still count all reservations.

Added an executor-only store projection for eligible Task UIDs. Bare unclassified
legacy entries remain conservative; derived verifier keys are outside that view.
Tests cover live executor→verifier→repair transitions, UID deduplication, release,
unchanged Project totals, and recovery for executor/verifier/planning/reducer
sources. Initial recovery fixtures failed because the existing helper silently
creates verifier-seat Jobs; explicitly set canonical role/name and remove the
seat label for the new scenarios. Focused TestExecutorCoverage passed
(package0.871s); required lint reports0 issues and the budget package passed
(11.085s,87.8% coverage). Full unit pipeline91908 exited0: `make test` passed.
`make verify-no-aggregates` and `git diff --check` passed. Logs
`/tmp/tide-executor-coverage-{focused,lint,unit,aggregates}.log`.

The existing envelope consumers deliberately still use the old view at this
checkpoint. Enforcement, CLI movement/refund/display calculations, dashboard
spend index and selected ancestor rows must be moved together and qualified.
Audit generic group re-reservation lane handling before relying on the new view
for enforcement. The serving dashboard25030 and retained Kind read evidence
predate this metadata change. The executor-only discrepancy and A09 remain open;
no claim of corrected envelope totals or Stage runtime is made.

### Executor-only envelope consumers — 2026-09-14

Moved native Milestone/Phase enforcement, cull allocation retirement, CLI budget
movement/display, dashboard spend index and selected ancestor envelopes to one
leaf-executor coverage rule. Higher-rung planning Tasks, reducer Tasks and verifier
obligations remain part of Project accounting but no longer consume executor
allocation. Generic subtree accounting remains available for all-role consumers.
Group re-reservation now preserves known non-executor metadata. Existing unknown
bare reservations remain conservative; recovery classifies validated Job sources.

Regression coverage exercises live lane transitions, group re-reservation,
recovery and agreement among enforcement/index/CLI projections. API fixtures cover
excluded auxiliary planning Tasks. The cull regression still verifies actual
reservation release, sibling isolation and idempotence; its expected transferred
allocation changes from3350 to3500 because150 verifier cents do not consume the
executor allocation. Initial old-expectation failures were corrected to that
explicit coverage contract. A gocyclo31 failure was resolved by extracting the
executor reservation grouping helper.

Focused budget/API/CLI and controller checks passed. Required `make lint-fix`
reported0 issues; full `make test` pipeline29986 exited0. `make verify-no-aggregates`,
`git diff --check` and embedded/source dist comparison passed. Production
`PATH=<Node22.22.1>/bin:$PATH make dashboard-frontend` exited0, including427 tests
across50 files. Temporary logs: `/tmp/tide-envelope-consumers-{focused,controller,
lint,unit,aggregates}.log` and `/tmp/tide-executor-envelope-frontend.log`.

Built dashboard SHA256
`291cde1ed458d1af596f58d4211d44e375101879d14fe7684a7fb3f4ddb369ca`
and CLI SHA256
`38ab7f9feb6836195518b134c8dcb234773e1bbfc6c2985dfdb4d24595386a88`.
The new embedded dashboard serves port8088/probe8089, session8840, against the
retained isolated read cluster. Old dashboard8086 provides a comparison against
the exact same stored objects. Both report Project reserved300 cents across three
obligations; old ancestor rows report300 each, corrected rows100 each, with
Phase/Milestone headroom900/1900. Current CLI agrees on100-cent executor reserve.
Browser checks against actual endpoints (no interception) confirm Project$3 and
ancestor executor$1, selected Task identity, no overflow or JavaScript errors at
1440×960,1280×800,390×844. Screenshots inspected. Evidence and procedures are
`evidence/executor-envelope-live-*`. This seeded read fixture has no controller
manager and does not qualify enforcement or settlement. A separate observed UI
issue remains: focusing Budget leaves the pane navigator marking Explorer active.

Started `KUBECONFIG=/tmp/tide-envelope-integration-kubeconfig make test-int`,
session84065, with log `/tmp/tide-envelope-integration.log`. It builds current
images and runs the existing envtest/heavy/isolated Kind tiers without retries.
F93 terminal observer65414 uses separate temporary kubeconfig/stop paths and
`evidence/f93-envelope-followup-status.json`; historical lap18 remains unresolved.
Integration is RUNNING, not passed, at this checkpoint. Stage runtime and full
A01–A19 adoption remain incomplete.

### Pane focus navigation and integration failure — 2026-09-14

Corrected the observed Focus button mismatch by updating the active pane when
focusing it. The focused and compact views now share selection; Escape retains
the last active pane. Against old binary8088, the browser assertion failed with
pressed Explorer/visible Budget. Against rebuilt embedded binary8090 it passed
at1440×960,1280×800,390×844, including mobile Escape, navigation and focus toggle,
with unchanged selected Task UID and no page errors/overflow. Screenshots visually
inspected; `evidence/workbench-pane-focus-*` retains the check and captures.
Production frontend build/test session63069 exited0 (427 tests,50 files), and
dist comparison/diff checks passed. Dashboard SHA256
`8517352e6abf33c07c600f7873200a847ab5f5fd99ed659718b8760bb447bf0e`
serves8090/probe8091, session92243. CLI docs now describe executor-only envelope
coverage and distinguish the JSON Project summary from human envelope rows.

Integration84065 exited2 at Layer A:61/62 specs passed, one failed,66.207s;
package67.886s. Layers A2/B did not run. Image built/loaded as
`controller:test` SHA256
`35c650fd6406e969718d0d332f10e0c77f55ceaca3c154ec530173e11e8b905e`.
The GATE-04 fixture observed Phase gate12-ph-3 Running while expecting empty
state beneath its artificially parked Milestone. Logs show an initial Milestone
planner dispatch, held first/second children, then third/fourth/fifth dispatch.
Source inspection finds the fixture waits only for Milestone existence before
patching AwaitingApproval, while the in-flight dispatch later patches Running
without a resourceVersion guard. This test-owned status write races that initial
controller transition. Added a fixture barrier for the initial Running status
and actual planner Job before seeding AwaitingApproval. The gate expectations
remain unchanged; focused validation is pending at this checkpoint. This does
not establish a production hold regression or qualify the accounting changes.
The F93 observer was stopped because Kind tests were never reached; no new F93
terminal evidence exists, and historical lap18 remains unresolved.

The focused gate regression61711 exited0:1/62 executed,61 intentionally skipped,
13.816s (package15.167s), using local envtest1.36.0. No gate expectations changed.
Started sequential required lint/full-unit/full-integration pipeline6070; logs
`/tmp/tide-gate04-dispatch-barrier-{lint,unit}.log` and
`/tmp/tide-envelope-integration-2.log`. Pipeline completion remains pending.
The new F93 recorder uses `tide-f93-envelope-2` temporary paths and
`evidence/f93-envelope-2-followup-status.json`, preserving the earlier records.

Continuation handles: sequential verification6070; F93 observer99491. Lint
completed with0 issues. The observer is read-only and must be stopped using
`/tmp/tide-f93-envelope-2.stop` after integration finishes. Retain full Kind
process exit code and actual serving manager image identity before qualification.

### Containment and planning diagrams — 2026-09-14

Previous turn classified as progress: corrected executor envelope consumers,
qualified pane focus, and diagnosed/corrected a gate fixture race. Revalidated
pipeline6070 as live before continuing. Required lint0 issues and full unit checks
passed. The corrected full integration run passed Layer A62/62 in69.179s
(package70.968s), then Layer A2 package70.567s. Layer B is now RUNNING; no full
integration pass is claimed. F93 observer99491 remains live for terminal capture.

Inspected actual embedded workflow8090 before editing: containment had only a
textual relationship list. Added a bounded ScopeGraph for native containment and
uniquely resolved planning declarations. Existing expanded execution graph and
complete accessible dependency lists remain. Diagrams select immutable resource
keys, highlight shared selection, show native state, and preserve controlled
viewport on ordinary refresh. Cycles and unresolved/ambiguous references are
explicit; omitted ambiguous edges do not pretend to resolve a target. Canvas
limits256 nodes/1024 links disclose truncation. No scheduling state is persisted.

Layout regressions cover independent branches/join, duplicate/missing edges,
identical resource names with distinct UIDs, and cycle members plus blocked
descendants. Initial command attempts used incorrect working-directory paths;
corrected them before claiming checks. Production `make dashboard-frontend`
session11316 exited0:429 tests across51 files, including both new graph tests.
Build, `git diff --check` and embedded/source dist comparison passed. New embedded
dashboard SHA256
`0ea964cc690001b74232c804c0cf22552fdab427fdd11705b48aa98c132e7a5b`
serves8092/probe8093, session63143, against the retained isolated read cluster.

Browser95185 exited0. Actual Kubernetes containment rendered6 nodes/5 edges;
clicking Milestone selected its exact existing UID. A clearly separate scopes
response extension supplies two additional Milestones and three planning edges,
then changes one state on refresh. Planning retained zoom/viewport, and1440×960,
1280×800,390×844 passed without page overflow or JavaScript errors. Inspected
real containment desktop and planning mobile screenshots; mobile fit scales nodes
small, with zoom/fit and the complete readable list available. Evidence/procedure:
`evidence/workbench-scope-graphs-browser.{cjs,json}`,
`workbench-containment-real-1440.png`, `workbench-planning-fixture-*.png`.
This is UI/read qualification, not runtime planning evidence. Mode persistence,
full accessibility, large runtime graphs and Stage-specific gate/loop evidence
remain open. Stage runtime and complete A01–A19 adoption remain unfinished.

### Stage API scaffold and identity/policy schema foundation — 2026-09-14

Previous turn classified as progress: production relationship graphs and browser
evidence. Revalidated integration6070 live. Kind passed the oversight cull,
executor envelope and rescope cases and advanced into the Ginkgo runtime suite.
Actual manager Pod UID6c681657-9d04-4a5e-a113-b3240bd40c1e is ready with imageID
`sha256:35c650fd6406e969718d0d332f10e0c77f55ceaca3c154ec530173e11e8b905e`;
`evidence/executor-envelope-manager-identity.json` retains the narrow record.
This binary predates Stage scaffolding; its result cannot qualify Stage runtime.

Began Step3 using the reviewed stage-contract/1 (Step1 design evidence remains
33 bounded fixtures). Kubebuilder4.14.0 matches PROJECT. Required CLI command:
`kubebuilder create api --group tideproject --version v1alpha3 --kind Stage
--resource=true --controller=false --namespaced=true --make=false`.
First invocation failed preflight because this repository uses cmd/manager/main.go
while the CLI requires cmd/main.go. Backed up scaffold inputs under
`/tmp/tide-stage-scaffold-backup`, temporarily copied the existing entrypoint to
that expected path, ran CLI, and removed the copy in a finally block. CLI exited0.
It proposed a duplicate registration/import for the existing v1alpha3 group;
reviewed the retained temporary output and kept the existing manager registration.
The CLI's default-overlay uncomment warning reflects the intentional dedicated
CRD subchart; config/default was preserved. PROJECT, Stage source, CRD/sample and
helper RBAC scaffolding came from the CLI. No manual generated-file edits.

Authored immutable Project/parent ScopeRefs and parent manifest membership;
required outcome title/goal; bounded artifact/prerequisite/concurrency fields;
and optional StagePolicy leaves with explicit false/zero/empty-array semantics.
Status currently exposes only observed generation and bounded conditions. Full
PlanBinding, admission/action/status records, Project/Task topology fields,
webhook validation, effective policy resolution and controllers remain required.
The schema example is excluded from default sample application while runtime
qualification is pending. No Stage-mode creation or dispatch is enabled.

`make generate manifests` succeeded with authorized Go cache access. Initial
sandbox generation failed on cache access; initial envtest then rejected the
CRD's comparison of two distinct CEL object types. Replaced root-reference object
equality with name/UID field equality and regenerated. Focused Stage schema
validation10060 exited0 (package8.790s). Cases retain explicit false/zero/empty
arrays, permit title rename, reject immutable Project/parent/revision/child-key
changes, and reject invalid root/parent identity, repair/duration/command bounds
and plan-only execution prerequisites. These are real CRD CEL/OpenAPI checks;
referential lookup and runtime admission are not implemented or claimed.

Required pipeline42338 runs lint, verbose Stage-schema qualification, full unit
suite and no-aggregate check. Logs `/tmp/tide-stage-{lint,schema-qualified,unit,
aggregates}.log`; generation logs `/tmp/tide-stage-generate-{2,3}.log`.
The initial CEL failure is `/tmp/tide-stage-schema-focused.log`; corrected focused
pass `/tmp/tide-stage-schema-focused-2.log`. Full required pipeline is RUNNING
at this checkpoint. Integration6070/F93 observer99491 also remain live; no restart
or second heavy Kind suite was started. Stage runtime and full adoption remain
incomplete, with the status table updated to reflect actual implementation work.

### Stage policy resolution foundation — 2026-09-14

Previous turn classified as progress: CLI Stage scaffold and real schema tests.
Revalidated42338/6070 live. Stage schema qualification passed14/380 specs with366
intentionally skipped,10.111s (package13.064s); `evidence/stage-schema-foundation.json`
retains scope/count/hash evidence. Stage lint reports0 issues. Full unit pipeline
42338 remains active at this checkpoint. Kind6070 is exercising the pre-Stage
manager's runtime scenarios, with no failure/restart asserted from quiet output.

Added `internal/stage.ResolvePolicy`: compiled fallbacks followed by explicitly
ordered installation/Project/outer-to-inner/local authored layers. Every effective
leaf records its source. False, zero and empty replacement arrays remain explicit;
arrays replace rather than concatenate. Returned values are deep copies, so reads
or later proposals cannot mutate another scope's authored policy through aliases.
Missing optional gates/caps/candidate counts remain absent with no invented source.
VerificationAttempts converts additional repairs into one initial evaluation plus
that bound, independent of legacy counters. No depth or legacy kind discriminator.

Three focused tests79548 passed (package2.400s): multi-level precedence with
installation fallback provenance, disabled/zero/empty behavior, array replacement
and input isolation, default absence, local re-enable and0/5→1/6 attempt conversion.
Log `/tmp/tide-stage-policy-focused.log`. Policy sources/ancestry are supplied by
future authoritative callers; this helper does not validate references, authorize
planning capabilities, waive acceptance, or replace ancestor budget/concurrency
constraints. Runtime callers and these admission checks remain required.

Continuation: policy files were added after the first Stage lint invocation began.
After full-unit pipeline42338 terminates, inspect its actual internal/stage package
result and run the required lint again for the new policy source; do not launch a
second formatter against files being compiled. Preserve live Kind6070 and observer
99491. No aggregate fields or additional API schema were introduced by this policy
helper. Source inheritance and immutable reference validation must be connected to
real Stage admission before treating this slice as runtime qualification.

### Stage plan, seal and approval record foundation — 2026-09-14

Previous turn classified as progress: policy resolution and focused regressions.
Collected full Stage foundation pipeline42338 exit0, including no-aggregate check.
Its internal/stage row had0% coverage because that run discovered the package
before its new tests were present; the separate focused tests executed and passed.
A fresh required pipeline below includes all finalized policy/binding sources.

Added StageRevisionKey, acceptance/no-work proposals, StagePlanBinding,
StageAdmissionRecord and StageApprovalRecord to the CLI-scaffolded API source.
Stage spec/status now carry current plan, pending/admitted revision and approval.
Schema requires seal+admittedAt together, forbids a sealed pending record, and
requires a complete seal for the admitted slot. No-work evidence arrays use a
finite32-reference ceiling, consistent with the contract's other evidence lists.
No child inventory, authored schedule or competing accounting tally was added.

Initial expanded-schema envtest rejected nested artifact path CEL validation at
1.9× its estimated budget through acceptance/checkRefs. Replaced the split/loop
rule with equivalent bounded schema pattern validation; kept the accepted list
bounds. Tests cover traversal/absolute/empty segments while accepting ordinary
paths, dotfiles and legitimate dot-prefixed names. Regenerated through
`make generate manifests`. Focused schema52399 exited0:34/400 executed,366
intentionally skipped,7.769s (package9.263s), envtest1.36.2.

Added side-effect-free ApprovalMatches/AdmissionMatches checks against current
revision, resolved policy digest, resource identity and artifact/seal bindings.
They preserve stale records for inspection and do not authorize a Job on their
own. Tests invalidate Project/Stage UID, revision/digest/artifact, policy, timestamp,
manifest provenance, seal and child mode; display-only rename preserves review.
Focused internal/stage76230 exited0:5 top-level tests and15 binding subtests,
package0.515s, including the three policy tests. Durable scope/count/hash evidence:
`evidence/stage-revision-foundation.json`. Raw logs
`/tmp/tide-stage-{revisions-schema-2,bindings-focused}.log`.

Required full lint/unit/no-aggregate pipeline74126 is RUNNING, logs
`/tmp/tide-stage-revisions-{lint,unit,aggregates}.log`. Canonical manifest/digest
validation, authoritative ancestry, actual child-seal verification, full status
and rescope records, Project/Task topology fields, webhooks, controllers and CLI
integration remain required. These checks are schema/helper qualification only.

Kind6070 remains live on the pre-Stage manager. F93 observer99491 captured
chaos-resume-release-writer Job UID57709f64-b117-4f50-a45f-228efe864df4 Complete,
Pod UIDa5eba516-a791-41c2-8a2b-de7a99165047 release container exit0 at09:47:53Z;
`evidence/f93-envelope-2-followup-status.json` retains it. This successful current
follow-up does not explain historical lap18's missing terminal evidence. Keep
that finding unresolved; collect full Kind process exit before qualification.

### Stage content-digest foundation — 2026-09-14

Previous turn classified as progress: revision records and real schema checks.
Collected prior pipeline74126 exit0: required lint0 issues, full unit and
no-aggregate checks passed. Controller package119.960s/78.9%; internal/stage
13.052s/96.9%, including the policy and binding tests this time. Kind6070 remains
live on its previously captured pre-Stage image; no terminal result yet.

Added PlanContent/ChildContent as internal material-digest inputs, not a planner
wire format or admitted child. PlanDigest sorts child keys and parent dependency
sets, preserves ordered content, normalizes absent/empty context refs, rejects
duplicate keys/dependencies and applies the16-child/32-dependency/256KiB child-content
ceilings. Typed child specs must already be normalized by the future proposal
decoder, excluding runtime/server identity/display-only title and normalizing their
own dependency sets. This helper does not replace that decoder or admission.
PolicyDigest hashes effective values, excluding provenance labels.

Canonical serialization reuses dispatch.RejectDuplicateJSONKeys, including its
nesting limit, then recursively sorts object keys using map encoding. UseNumber
preserves int64 values through the sorting round-trip; ordered arrays and UTF-8
content remain intact. No new external dependency. Focused tests first exposed
nil-versus-empty context-list digest differences and UTF-8 child keys incorrectly
bounded by bytes. Corrected both; character bounds now match the API contract.

All Stage helper tests5415 passed, package0.459s:10 top-level tests and20 subtests.
New cases prove nested key ordering/exact9007199254740993, set-order invariance,
ordered command sensitivity, caller-order preservation, material goal/policy/
prerequisite/acceptance/child changes, duplicate/size rejection,64-character UTF-8
keys and provenance-independent effective policy digests. Logs
`/tmp/tide-stage-digest-{focused,qualified}.log` retain failure and corrected result.
Required lint/full-unit/no-aggregate pipeline50640 is RUNNING, with logs
`/tmp/tide-stage-digest-{lint,unit,aggregates}.log`.

Next runtime work still includes the strict complete manifest decoder, authoritative
identity/topology validation, source/child normalization, actual seal verification,
Project/Task topology fields, webhook/controller/CLI integration and qualification.
These digest helpers do not authorize dispatch or establish Stage acceptance.
Full adoption remains active and incomplete.

### Project topology and closed Stage boundary — 2026-09-14

Previous turn classified as progress: canonical digest helpers and regressions.
Collected digest pipeline50640 exit0: lint0 issues, full unit and no-aggregate
checks passed. Controller116.915s/78.9%; Stage helper package1.152s/89.0%.
Revalidated Kind6070 live; its image still predates all Stage implementation.

Inspected existing Task ownership: planRef already has required MinLength1, so
Stage ownership can be introduced as an explicit alternative later without
weakening valid legacy records. No Task reference fields changed in this slice.
Prepared the Project boundary while prior checks ran, then applied it after50640
terminated to avoid editing API sources under the compiler/formatter.

Project now has immutable effective topologyMode (absent means legacy), Stage
policy defaults, tighter finite limits, optional root manifest and pending/sealed
root-admission records. Stage inputs require Stage mode. Root sets and their
admission evidence remain immutable once admitted; a later root set needs a new
Project. Regenerated CRDs/DeepCopy with `make generate manifests` (36323 exit0).

Project webhook defaults to rejecting new Stage-mode Projects. Its internal
StageAdmissionEnabled field is tested but manager wiring remains false; no public
creation capability is advertised. Update validation preserves effective mode and
allows existing Stage-mode status writes while new admission is disabled. The
current Project reconciler handles deletion/pending usage recovery, then reports
StageRuntimeUnavailable for Stage-mode objects before legacy initialization or
planner/ownership logic. This is the closed development boundary; Stage root
bootstrap/admission/runtime and independent dispatch configuration still must be
implemented before qualification and enablement.

Focused61474 exited0: webhook boundary test0.977s and repeated-reconcile controller
boundary test1.483s; all36 Stage/schema cases passed against envtest1.36.2
(36/402 executed,366 skipped,5.898s; package7.286s). Tests cover default creation
rejection, explicit test-only admission enablement, allowed existing-work status
updates, immutable legacy→Stage mode, explicit legacy spelling and no entry into
the legacy initialization/Job path. `evidence/project-stage-topology-foundation.json`
retains command/count/hash scope. Logs `/tmp/tide-project-topology-{focused,schema}.log`.

Required lint/full-unit/no-aggregate pipeline13386 is RUNNING, logs
`/tmp/tide-project-topology-{lint,unit,aggregates}.log`. Task/Stage authoritative
references, strict complete proposal decoding, canonical child normalization,
materialization/seal recovery, Stage controllers, operator CLI and enabled runtime
qualification remain required. Full adoption is active and incomplete.


### Completed executor-envelope integration and Stage ancestry foundation

Pipeline6070 exited0. Corrected gate-fixture barrier retained all assertions.
Layer A passed62/62 (69.179s; package70.968s), controller tier passed70.567s,
Kind passed37/37 (2357.535s), and its complete Go package including plain tests
passed2800.162s. See `evidence/executor-envelope-integration-final.json` for
command, manager identity and qualification boundary. The manager predates Stage
foundations. F93 current followup captured Complete Job57709f64-b117-4f50-a45f-228efe864df4
and exit0 Pod; historical lap18 remains unresolved. Stopped the observer after
terminal integration completion.

Project topology pipeline13386 exited2 at lint before unit checks: two new error
strings violated staticcheck casing. Corrected errors and matching assertions;
existing load-bearing controller log messages were not changed.

Added `internal/stage/ancestry.go`: authoritative reader validation of Project and
parent UIDs, same-namespace/Project containment, active Stage topology, immutable
local membership, stale local resourceVersion, deletion, cycles and configured
depth bounded by four. Supports proposed creates without server UID and returns
Project/outer-to-local policy sources. Current deletion is read authoritatively
even when the proposal omits it. Returned snapshots are not an atomic transaction;
callers still must fence versions, validate manifests/seals/dependencies and
authorize dispatch. This helper is not yet wired to admission or runtime.

Focused Stage package passed0.975s, including three ancestry tests and16 ancestry
subtests. `evidence/stage-ancestry-foundation.json` records scope and source hashes.
Replacement required lint/full-unit/no-aggregate checks are running in
`/tmp/tide-stage-ancestry-{lint,unit,aggregates}.log`. Adoption remains incomplete.


### Stage-owned Task schema and legacy dispatch boundary

Previous turn classification: progress (ancestry helper/tests and terminal
integration evidence). Pipeline88940 exited2 at lint: two preallocation findings
and capitalized ancestry errors. Corrected all ancestry error prefixes and the
two allocations; focused Stage package passed13 tests,1.032s. Full checks pending.

TaskSpec now admits exactly one immutable ownership mode: legacy planRef or
StageRef(name,UID,revision,digest,childKey). Stage-owned Tasks require an immutable
Project ScopeRef, reject legacy name dependencies, and support at most32 typed
accepted-evidence dependencies. Legacy Tasks retain required nonempty planRef
and cannot acquire Stage fields. These are schema constraints; authoritative
Project topology/reference checks, complete immutable material proposal checks
and Task execution integration remain unimplemented.

The Task controller now reports StageRuntimeUnavailable before legacy ownership,
finalizer initialization or dispatch for Stage-owned Tasks. Deletion remains
ahead of this development boundary. This guard must be replaced with actual
Stage execution/settlement, not treated as runtime completion or rollback proof.

Initial generated-schema envtest failed before executing cases: inserting the
new reference type separated TaskSpec from its existing cull marker, causing CEL
to reference nonexistent culled on TaskStageRef. Restored the marker to TaskSpec
and regenerated through make generate manifests. No generated YAML was edited
manually. Focused schema/boundary rerun30619 is pending; logs
`/tmp/tide-task-stage-{generate-2,schema-2}.log`.

Rerun30619 installed the CRD but failed two positive fixtures because existing
Task file/output arrays require at least one item. Corrected fixture declarations
without changing those requirements. Rerun37013 exited0: all45/411 schema cases
passed (nine new Task cases;366 skipped;7.890s), plus the repeated-reconcile
Stage Task boundary regression; full package9.420s. See
`evidence/task-stage-ownership-foundation.json`. Required lint/full-unit/aggregate
checks now run with `/tmp/tide-task-stage-{lint,unit,aggregates}.log`.


### Authoritative Task ancestry and revision validation

Previous turn made progress: Task ownership schema and controller guard plus
45/45 focused schema cases. Pipeline19061 exited2 at lint before unit checks,
with one remaining preallocation finding in the ancestry fixture. Corrected it.

ReadTaskAncestry validates exclusive Stage ownership, immutable Project identity,
complete parent revision reference, current Task UID/version/membership/deletion,
parent UID/Project and proposal revision/digest/tasks child mode. It reuses
ReadAncestry to validate the full bounded Project/Stage chain. Pending unsealed
proposals are allowed for reporter materialization; identity validation cannot
substitute for manifest membership, serialization/fencing, seals or dispatch
authorization. This helper is not yet wired to the Task admission/runtime path.

Four Task ancestry tests cover pending/existing/create paths, invalid references,
changed revisions/child mode/foreign ancestors, and preserved read errors with
no partial ancestry. Initial fixture incorrectly supplied resourceVersion to
fake-client Create; corrected the fixture. Focused package passed17 top-level
tests (14 Task ancestry subtests),0.883s, exit0. Evidence:
`evidence/task-ancestry-foundation.json`. Replacement required lint/full-unit/
no-aggregate pipeline91849 is running; logs `/tmp/tide-task-ancestry-*.log`.
Full Stage admission, materialization and runtime remain required.


### Stage webhook wiring and pre-webhook full checks

Pipeline91849 exited0: lint0 issues, full unit tests PASS (controller113.295s,
78.9%; Stage5.856s,90.4%), no aggregate schedule fields. This verifies Task
ownership/ancestry before the webhook changes below.

Used Kubebuilder v4.14.0 to scaffold Stage defaulting, validation and conversion
hub together. CLI required temporary copies at its expected cmd/main.go and
test/e2e/e2e_test.go; originals remain at the repo's established locations and
temporary copies were removed. First CLI stopped on missing split e2e entry.
Second wrote the scaffold and PROJECT but its post-step could not access the
sandboxed Go cache. Explicit escalated go mod tidy and make generate manifests
completed; go.mod/go.sum unchanged. CLI backup/output: /tmp/tide-stage-webhook-backup.

Manager registers Stage webhook with GetAPIReader. Default construction rejects
new Stages and newly published admission seals while allowing unchanged-spec
recovery/status/metadata and display-title updates. Identity and parent membership
are immutable. Test-only enabled validators use ReadAncestry; full manifest,
serialization and dispatch admission remain required before production enablement.
No-op defaulting preserves absent policy leaves and explicit values. Single
v1alpha3 Stage is its conversion hub; no alternate version is claimed.

Generated webhook/RBAC manifests and patched Helm webhook registration plus
Stage get/list/watch manager permission. Filled CLI's commented Stage conversion
CA injection blocks in Kustomize. Helm initially caught a missing appended-entry
newline; corrected. Helm template and Kustomize render succeeded; no deployment.

Scaffolded webhook envtest now runs four meaningful cases, including actual API
creation rejection. All4 passed6.060s, package7.155s including existing plain
webhook tests. Shared controller envtest registers Stage handlers but excludes
explicitly labeled schema-only Stage fixtures from Stage validation in that test
API server only. Production manifests have no exclusion. All45 CRD schema cases
passed7.385s, package8.671s. Evidence: stage-webhook-foundation.json.

New required generation/lint/unit/no-aggregate pipeline40839 is running, logs
/tmp/tide-stage-webhook-*.log. Task webhook, complete Stage proposal/materialization,
execution and acceptance qualification remain outstanding.


### Task admission wiring and legacy compatibility

Previous turn made progress: Stage webhook wiring and installed API evidence.
Revalidated40839 live, then observed terminal exit0: lint0 issues, full units PASS
(controller103.950s; Stage9.673s; webhook18.833s), no aggregate fields.

After compilation ended, Kubebuilder scaffolded Task defaulting/validation/hub
with exit0. Preserved manager and split e2e sources through temporary CLI entry
copies; removed both temporary copies. go.mod/go.sum unchanged. Manager, shared
controller tests, webhook tests and integration envtest now register Task handlers.
Helm and Kustomize include Task validation/defaulting and conversion CA wiring.
Both rendered successfully without deployment.

Legacy Task admission keeps existing schema rules and allows material updates.
New Stage-owned Task creation remains disabled in the production manager. Enabled
validator tests call ReadTaskAncestry; parent identity/revision/mode are checked,
and material changes to a matching admitted revision are rejected. Metadata,
status and cull writes remain available for recovery; immutable ownership checks
and CRD cull rules still apply. Full manifest membership, serialized whole-Project
limits and Stage execution remain required before enablement.

Initial focused build failed because a test referenced nonexistent Task status
ObservedGeneration. Corrected recovery fixture to use a condition. Rerun69442
exited0: webhook9/9 (five new Task cases),5.999s/package7.093s; schema45/411
passed,366 skipped,5.589s/package6.871s. Real API tests exercise legacy create/
material update and default Stage-owned create denial. Admitted-material and
ancestry positive paths remain direct-validator tests, not enabled runtime proof.
Schema-only labeled fixture exclusion is test-server-only; production webhook
configuration has no bypass. Evidence: task-webhook-foundation.json.

Required pipeline32009 now runs lint/unit/no-aggregate plus both envtest integration
tiers via make test-int-fast. Logs /tmp/tide-task-webhook-*.log. Full adoption
remains active and incomplete.


### Bounded typed manifest transport

Previous turn made progress through Task admission wiring and focused API checks.
Pipeline32009 now exited0: lint0 issues; full units PASS (controller114.168s,
Stage10.712s, webhook19.404s); no-aggregate PASS; integration LayerA62/62
passed64.283s/package65.786s and heavy controller tier passed63.867s. This covers
admission compatibility, not Stage runtime execution. task-webhook-foundation.json
now records the terminal result.

Recorded the version1 child manifest transport in stage-schema.md before
implementation. Added generic typed DecodeChildManifest: exact262144-byte bound
before parsing, valid UTF8, duplicate/trailing JSON rejection, known fields,
expected child mode/version, explicit children array,16-child ceiling, unique
64-character child keys and nonnull typed specs. A mandatory read-only child
validator checks every proposal before returning a batch. No partial batch is
returned if the last child fails. Empty transport is allowed but requires separate
parent no-work acceptance evidence; it is never success by itself.

A targeted negative test demonstrated that Go's decoder accepts goal/Goal as two
spellings overwriting one field. Added exact typed struct-field validation; map
keys remain case-sensitive and custom JSON scalars retain their decoder behavior.
The failing alias case passes after the correction. Full focused Stage package
passed21 top-level tests0.844s, including four manifest tests and boundary/fault
subtests. Evidence: manifest-transport-foundation.json.

The generic transport is not reporter wiring or a complete Stage/Task proposal
validator. Concrete authored child schemas, references/capabilities, canonical
normalization, serialized whole-Project admission and sealed materialization remain
required. Pipeline4705 runs required lint/unit/no-aggregate checks with
/tmp/tide-manifest-*.log. Full adoption remains active.


### Concrete authored child proposals

Previous turn made progress: bounded manifest decoding, reproduced alias fix and
terminal Task admission integration evidence. Pipeline4705 exited0: lint0 issues,
full units PASS (controller106.534s; Stage3.596s; webhook12.699s), no-aggregate PASS.

Recorded concrete transport fields in stage-schema.md, then added StageProposal
and TaskProposal. They contain authored inputs only, excluding Kubernetes
metadata/status, immutable server membership, cull state and legacy depth
selectors. Stage inputs retain policy, context, supplied plan, budget/concurrency
and separate prerequisites. Task inputs retain prompt/file declarations, task
gate, caps, verification, dev fixture controls, shared context, tidepool and
dispatch override. Task gate maps to native Gates.Task at future materialization.

ProposalPrerequisite separates symbolic sibling childKey from pinned existing
ScopeRef/revision. Shape checks reject combined/missing selectors, invalid UID/
name/revision/evidence, duplicate or excessive dependencies and legacy planner
rungs on Task proposals. Names remain symbolic until admission resolves actual
UIDs; these types do not claim completed graph validation. Typed decode wrappers
require a semantic callback so shape validation cannot silently replace full API
constraints, policy/capability and graph validation. Empty manifests still need
separate evidence-backed no-work admission.

Focused package passed25 top-level tests1.015s, including four proposal tests and
22 proposal subtests. Tests reject server/legacy fields even when supplied empty,
cover dependency selectors and path traversal, and prove a later semantic failure
returns no batch. Lowercased new error prefixes after focused run for staticcheck.
Evidence: child-proposal-foundation.json. Pipeline76613 now runs required lint/
full-unit/no-aggregate checks with /tmp/tide-proposals-*.log. Reporter consumption,
UID resolution, serialized admission, seals and Stage execution remain required.


### Symbolic child references and local dependency graph validation

Previous turn made progress: concrete proposal transport and focused tests.
Pipeline76613 exited2 at lint before units: repeated kind/mode literals and an
always-one minimum argument. Added shared package constants and simplified the
text bound helper; did not change serialized values or weaken validation.

Corrected an earlier transport note before implementing resolution: symbolic
Stage targets pin that Stage's own plan revision, while Task targets pin their
owning Stage plan revision. The previous blanket parent-revision wording was
wrong for Stage targets. The existing Stage contract already distinguishes
these revision meanings; no runtime behavior had implemented the wrong rule.

ChildBinding supplies childKey, immutable ScopeRef and target-specific revision.
ResolvePrerequisites validates bindings and selectors, replaces childKey with
UID/revision, detects unresolved/self/alias/conflicting references and returns
a sorted result without modifying the authored input. It returns no partial
result on failure. External references are preserved as pins but still require
authoritative cross-object checks. ValidateChildGraph reuses pkg/dag to reject
cycles in a bounded direct-child graph and catches stale local refs/unknown
owners. It is not whole-Project expanded/barrier graph validation. No schedule
or child inventory is persisted.

Focused package passed28 top-level tests1.079s after lint corrections, including
three resolution tests and10 subtests. Stage revision3 versus Task owner-plan
revision7 is explicit in the test. Evidence: child-reference-resolution.json.
Required pipeline52604 is running (lint/full units/no-aggregate), logs
/tmp/tide-resolution-*.log. Materialization, binding provenance, whole-Project
serialization/graphs, seals and Stage dispatch remain required.


### Pending child API object construction

Previous turn made progress: symbolic dependency resolution and local cycle
validation. Pipeline52604 exited0: lint0 issues; full unit checks passed
(controller118.222s, Stage3.541s, webhook12.633s); no-aggregate PASS.

Added BuildPendingStage and BuildPendingTask for previously validated proposal
inputs and authoritative parent snapshots. Builders require a matching unsealed
pending record and reject a revision already recorded as admitted. Project
parents can construct root Stages only; Stage parents must match Project identity,
current plan revision/digest and child mode. Foreign/deleting/legacy/stale parents
are rejected. Names derive from canonical projectUID,parentUID,revision,childKey
JSON: lowercase kind plus52 hex SHA256 digits, fitting a DNS label. A fixed-vector
test protects this format. Material changes under the same revision preserve
the name so the future materializer can reject collisions instead of adding work.

Builders deep-copy authored values, derive immutable membership, and use
SetControllerReference for garbage collection. Dependency fields stay empty
until every child UID exists; there is no seal/status success or API write.
They are pending-object construction, not complete admission/materialization.

Focused package passed32 top-level tests0.991s, including four new object tests
and13 subtests. Root/nested ownership, Task gate mapping, alias isolation, revision
fences and invalid parent cases are covered. Two new error prefixes were then
lowercased while the lint tool was still building. Required pipeline4958 now
runs lint/full-unit/no-aggregate checks; logs /tmp/tide-pending-objects-*.log.
Evidence: pending-child-objects.json. API writes, collision recovery, dependency
finalization, full admission/sealing and Stage runtime remain required.


### Pending child writes and create-response recovery

Previous turn made progress through pending object builders and focused tests.
Pipeline4958 exited2 at lint because pendingParent complexity35 exceeded30.
Split parent-record selection into a separate helper without changing checks.

Added PendingChildStore.Ensure, which performs only the child-create phase.
It requires a writer, authoritative reader and pending-admission guard; checks
the guard before reads and immediately before Create; and only handles Stage
or Stage-owned Task objects. Existing children must match owner references and
authored material. It never overwrites an existing object. Lost create responses
return an error; a fresh store instance recovers the exact committed UID by name.
AlreadyExists races are checked through the same ownership/content path. Read
errors never imply absence. Stage display title and dependencies written by a
later phase are preserved; dependency correctness still must be established by
the complete batch resolver before sealing. No seal or dispatch occurs here.

Focused package passed39 top-level tests1.407s, including seven store tests and
five collision subtests. Fault cases cover lost response, AlreadyExists, changed
owner/Project/revision/prompt/deletion, admission changes before create, missing
guard, authoritative read failure and preservation of later-phase progress.

Real envtest API storage case passed1/412 (411 skipped),7.977s/package9.302s.
The API committed a Task before the writer injected a response error; retry
recovered the same server UID with one Create call, then rejected a changed
prompt without writing. This test deliberately uses the shared schema-only label
and a stub pending guard: it verifies storage/defaulting and collision behavior,
not complete parent admission or Stage execution. Evidence: pending-child-store.json.

Required pipeline90214 now runs lint/full-unit/no-aggregate checks with
/tmp/tide-pending-store-*.log. Production reporter/controller consumption, Project
serialization, full manifest validation, dependency finalization/seals and Stage
execution remain required.


### Pending dependency finalization with UID/resourceVersion checks

Previous turn made progress: pending-child create recovery and API storage
evidence. Pipeline90214 exited0: lint0 issues, full units PASS (controller130.028s,
Stage5.309s, webhook15.816s), no aggregate fields.

Added FinalizeDependencies to PendingChildStore. It validates and normalizes
resolved references before mutation, rejects Task planning declarations, requires
the previously observed child UID, refetches current authored content/ownership
and rechecks pending admission immediately before Update. The update body keeps
the observed UID and current resourceVersion. Conflicts return to the caller
without retrying stale intent. The subsequent read verifies identity/content and
references. Already-correct references are a no-op, including recovery after a
committed update whose response was lost. Planning and execution lists remain
separate for Stages. No seal or dispatch is published.

Focused package passed46 top-level tests1.106s, including seven finalization tests
and five invalid-reference subtests. Fault tests prove conflict propagation,
concurrent metadata preservation on explicit retry, replacement UID refusal,
pending guard changes and lost-response recovery. The existing isolated API
storage case now also commits a dependency update before injecting a response
error; retry reads the committed references without another update. It passed
1/412 (411 skipped),7.461s/package8.792s. Its schema-only label and stub guard
remain explicit: this is storage/defaulting evidence, not full parent admission.

Evidence: pending-dependency-finalization.json. Required pipeline88672 runs
lint/full-unit/no-aggregate checks with /tmp/tide-finalize-*.log. Entire-manifest
and whole-Project graph validation, admission serialization, production materializer
consumption, seal publication and Stage execution remain required.


### Pending child batch verification — 2026-09-14

Dependency finalization's required pipeline (88672) exited 0: lint had 0 issues,
unit tests passed (controller 133.219s, Stage 6.497s, webhook 18.928s), and the
no-aggregate check passed. Evidence: `evidence/pending-dependency-finalization.json`.

Added `PendingChildStore.VerifyPendingBatch`: preflight one parent revision and
child kind, validate both local graphs, read exact child incarnations, compare
material/ownership/final dependencies, and return sorted UID/resourceVersion
snapshots. Reject incomplete finalization, replacement, inconsistent batch
identity, cycles, and a pending guard change after reads. Verification performs
no writes and returns no partial result. A Stage's first unsupplied proposal is
revision 1; supplied plans target their own revision, while Tasks target the
owning Stage revision. Recorded this distinction in the contract.

Focused tests: 51 top-level tests passed in 1.852s, including five new batch tests.
The real API storage regression now checks the returned UID and resourceVersion
following lost-update recovery. It retains the explicit schema-only referential
admission bypass and stub guard, so it cannot establish production admission.
API test 25941 and required lint/unit/no-aggregate pipeline 99927 are running.
Evidence: `evidence/pending-batch-verification.json`.

The caller must supply all immutable manifest members; this helper cannot detect
an omitted intent. Cross-object snapshots do not replace Project serialization,
whole-Project expanded graph validation or a final seal publication fence. Empty
outcomes need separate no-work acceptance. Production materializer/sealing,
Stage execution, read adapters and full A01–A19 qualification remain unfinished.

Batch API storage check 25941 exited 0: 1/412 specs passed, 411 skipped,
9.946s spec / 12.852s package. The returned UID/resourceVersion matched
the persisted finalized Task. Required pipeline 99927 remains running.


### Connected pending child materialization — 2026-09-14

The previous turn made concrete progress through batch verification and focused
API evidence. Its required pipeline 99927 exited 2 at lint: a test slice needed
capacity preallocation. Corrected it; no unit/no-aggregate success is attributed
to that aborted pipeline. Replacement required pipeline 20166 is running.

Added `PendingBatchMaterializer.Materialize`, composing the existing guarded
store into a recoverable complete-child workflow. It preflights membership,
keys and symbolic local graphs; requires complete proposal validation before
writes; creates/recovers all children; resolves all actual UID references;
validates the complete resolved batch before finalization; finalizes dependencies;
and verifies the whole read set. Errors leave recoverable pending objects and
return no partial result, with no seal or dispatch side effects.

Focused Stage package passed 55 top-level tests in 1.396s. Four new materializer
tests cover two successive lost-create responses, a lost dependency update,
unchanged repeat results, pre-create rejection, and resolved validation ordering.
Evidence: `evidence/pending-batch-materialization.json`.

This connects previously separate storage operations but is not production
admission. Required callbacks still need whole-Project capability/limit/expanded
graph validation and serialization implementations. The production reporter or
controller consumer, final seal publication, no-work acceptance and Stage runtime
remain required. The full adoption goal remains active.


### Project dependency and completion barriers — 2026-09-14

The preceding turn made progress by connecting recoverable materialization.
Its required pipeline 20166 is confirmed live; lint passed with 0 issues and
unit tests are running. It is not restarted or treated as terminal from delay.

Added `ValidateProjectDependencies` over a bounded supplied current topology.
Plan, execution-start and accepted events represent containment and child
completion barriers. This detects cycles through nested branches and cycles
spanning planning and execution declarations, while allowing ancestor plan
prerequisites that do not await completion. Exact scope/parent/target identity
and revision checks reject missing/replaced targets and foreign parents. Stage
depth four permits leaf Tasks, but Stage depth five is rejected. A Project UID
collision is rejected before traversal. Unique expanded dependency edges are
bounded separately per graph; structural barrier edges do not consume that cap.

Focused Stage package passed 62 top-level tests in 2.524s, including seven new
Project-graph tests. Boundary fixtures accept 64×64 = 4096 execution edges and
reject 65×65 = 4225. Evidence: `evidence/project-dependency-graph.json`.

This is graph validation, not authoritative inventory construction: callers
must supply complete current containment and referenced targets after verifying
namespace/Project membership under admission serialization. Snapshot reads are
bounded to 4096 scopes; active Stage/Task limits remain separate. The production
snapshot reader, materializer callbacks, seal publication, runtime and adoption
acceptance matrix remain unfinished.

Required final Project-graph pipeline 88983 is running with logs at
`/tmp/tide-project-graph-{lint,unit,aggregates}.log`. Earlier pipeline 20166
is still confirmed live in unit tests; neither is claimed passed yet.


### Bounded authoritative Project inventory — 2026-09-14

The previous turn progressed Project graph validation. Materialization pipeline
20166 completed with exit 0: lint 0 issues, unit PASS (controller 151.462s,
Stage 6.818s, webhook 19.438s), no-aggregate PASS. This closes required checks for
batch verification and connected materialization. Project-graph pipeline 88983
exited 2 at lint for test preallocation and uppercase-initial error strings;
corrected these, without attributing unrun unit checks to that pipeline.

Added `ReadProjectInventory`: direct-reader Project fetch, bounded paginated
Stage/Task namespace lists, exact Project membership filtering, and a final
Project UID/resourceVersion check. Both kinds retain old revisions. Failed,
repeated-token, changing-snapshot, oversized or inconsistent reads return no
partial inventory. Duplicate UIDs across Stage/Task kinds are rejected. The
namespace scan limit includes unrelated records because a complete server-side
Project label index does not yet exist; exceeding it fails closed, never truncates.

Focused Stage package passed 65 top-level tests in 1.217s, including three new
inventory tests and twelve inconsistent-read subcases. Empty-page pagination is
also bounded. Evidence: `evidence/project-inventory-reader.json`. Required
replacement pipeline 46681 is running at `/tmp/tide-inventory-{lint,unit,aggregates}.log`.

The inventory is not an atomic cross-kind read or an active-work count. Current
immutable manifest membership must be projected from retained records before
calling Project graph validation. That projection, production consumer,
admission serialization/sealing and Stage runtime remain unfinished. The full
adoption goal remains active.


### Current-revision graph projection — 2026-09-14

The preceding turn progressed bounded inventory reads. Its pipeline 46681
exited 2 at lint: the accepted-evidence literal needed a shared constant after
Project graph validation added more uses. Consolidated it as `evidenceAccepted`;
no unrun unit checks are attributed to that aborted pipeline.

Added `ProjectInventory.CurrentGraph`, connecting retained authoritative
inventory to Project dependency validation. It walks current root and Stage
revision bindings, preserves child resourceVersion fences, copies dependency
slices in returned scopes, excludes older branches without deleting them, and
rejects current parent/digest/owner/key/kind conflicts. The projection then
validates Project-wide dependency and completion barriers. References to
excluded revisions fail explicit validation. Unplanned Stages target their
own initial proposal revision 1, independently of the containing revision.

Focused Stage package passed 69 top-level tests in 1.025s, including four new
projection tests. Evidence: `evidence/current-project-graph.json`. Required
replacement pipeline 22280 is running at `/tmp/tide-current-graph-{lint,unit,aggregates}.log`.

Observed membership is not manifest intent: this projection cannot prove that
all authored children survived. Complete manifest materialization comparison,
Project serialization, final read fences and seal publication remain mandatory.
The production consumer, tighter Project limits/active inventory counting,
no-work acceptance and Stage execution remain unfinished. The full adoption
goal remains active.


### Enforce Project-tightened graph limits — 2026-09-14

The previous turn made progress through current-revision projection. Pipeline
22280 is confirmed live in unit tests after lint passed with 0 issues. A new
focused regression first failed (exit 1): `CurrentGraph` accepted two Tasks when
the Project configured `maxChildren: 1`. This was an actual enforcement gap.

Added strict effective-limit resolution for all seven configured Stage limits,
retaining defaults only for absent leaves and rejecting invalid overrides.
`CurrentGraph` now passes Project limits into Project dependency validation.
The graph enforces configured depth, children, declaration and expanded-edge
limits in addition to the qualified ceilings. Active counts and manifest byte
consumption remain separate runtime/transport obligations; resolving those
values does not claim those checks are implemented.

Focused Stage package passed 73 top-level tests in 1.803s, including the repaired
fanout regression and three additional limit tests. Four expanded edges fail
at configured cap 3 and pass at cap 4. Evidence: `evidence/project-stage-limits.json`.
A required final lint/unit/no-aggregate pipeline has been started with logs at
`/tmp/tide-limits-{lint,unit,aggregates}.log`; terminal results remain pending.

The full adoption goal remains active. Production admission serialization,
manifest/active-limit enforcement, seal publication, Stage execution and complete
A01–A19 evidence remain unfinished.


### Project-aware manifest transport limits — 2026-09-14

The preceding turn progressed Project graph limits. Pipeline 22280 exited 2:
lint passed, but unit compilation captured the new fanout regression before its
fix. The focused before/after proof is retained in `project-stage-limits.json`.
Replacement pipeline 72699 is confirmed live; no full pass is assumed.

Added `DecodeChildManifestWithLimits`, `DecodeStageProposalsWithLimits` and
`DecodeTaskProposalsWithLimits`. Existing entry points delegate to default
qualified ceilings. Configured raw byte limits apply before JSON parsing;
configured child limits apply before all semantic callbacks; typed declaration
limits apply before each semantic callback. Validators remain mandatory and
invalid overrides fail instead of clamping. Empty transport is not no-work
acceptance.

Focused Stage package passed 77 top-level tests in 3.647s, including four new
transport-limit tests covering exact UTF-8/whitespace byte boundaries, child and
dependency limits and invalid overrides. Evidence: `evidence/project-manifest-limits.json`.
Required full checks started with logs `/tmp/tide-manifest-limits-{lint,unit,aggregates}.log`.

Production callers must use the Project-aware entry points with authoritative
limits. Active inventory accounting, admission serialization/sealing and the
Stage runtime remain unfinished; the full adoption goal stays active.


### Canonical materialization seal — 2026-09-14

The previous turn progressed configured manifest limits. Project-limit pipeline
72699 exited 0: lint 0 issues, unit PASS (controller 175.879s, Stage 4.450s,
webhook 14.651s), no-aggregate PASS. This also closes required checks for the
current graph, authoritative inventory and Project graph foundation. Manifest
limit pipeline 77023 is still confirmed live after lint passed.

Added canonical version-1 `MaterializationSeal`: Project/parent identity,
revision key, complete canonical manifest and exact sorted child-key/name/UID
bindings. Missing/extra/duplicate/wrong-kind bindings and parent UID collisions
are rejected. ResourceVersions remain read fences, and a nested Stage's own
plan revision is separate from its containing UID membership. Initial authored
plans and pinned dependencies remain part of the manifest. The schema document
now records this encoding distinction.

Focused Stage package passed 82 top-level tests in 1.380s, including five seal
tests and an independently generated sorted-key JSON/SHA256 vector. Afterwards,
parent-binding validation was extracted without behavior changes; final full
checks are running at `/tmp/tide-seal-{lint,unit,aggregates}.log`.
Evidence: `evidence/materialization-seal.json`.

Hash computation does not publish admission or prove fresh reads, approval,
semantic validity or no-work acceptance. Final fenced seal publication,
Project admission serialization and the production runtime consumer remain
required. The full adoption goal remains active.


### Guarded parent admission publication — 2026-09-14

The preceding turn progressed materialization seal computation. Manifest-limit
pipeline 77023 exited 0: lint 0 issues, unit PASS (controller 109.956s, Stage
4.108s, webhook 13.178s), no-aggregate PASS. Seal pipeline 89744 remains live
in unit tests after lint passed; its terminal result is not assumed.

Added `AdmissionPublisher.Publish`, requiring a direct reader, status writer
and full admission/serialization validator. It checks parent pending identity
and version, invokes validation before and after child UID/resourceVersion
fences, publishes the seal and timestamp together through one status Update,
and reads back the committed record. Pending intent and unrelated status are
preserved. Conflicts/lost responses return errors; explicit retry recognizes an
identical committed seal before rejecting the old resourceVersion, preserving
the first timestamp without another write. Same/older revision replacement and
all admitted Project-root replacement are rejected.

Focused Stage package passed 88 top-level tests in 1.192s, including six new
publication tests. Evidence: `evidence/admission-publication.json`. Required
pipeline 79183 is running at `/tmp/tide-publish-{lint,unit,aggregates}.log`.

This is tested status-write behavior with fake Kubernetes storage and a stub
validator. Production full-manifest/approval/limit/graph validation and exclusive
Project admission ownership are still required. Per-object resourceVersion
checks do not provide an atomic cross-object transaction; serialization must
cover material child mutations, and dispatch must independently verify sealed
content. Production consumer, active-work accounting and Stage runtime remain
unfinished. The full adoption goal remains active.


### Admission publication against real API storage — 2026-09-14

The preceding turn progressed guarded status publication. Seal pipeline 89744
exited 0: lint 0 issues, unit PASS (controller 104.956s, Stage 4.025s, webhook
12.621s), no-aggregate PASS. Publication pipeline 79183 is confirmed live after
lint passed; its terminal result remains pending.

Added two envtest API regressions exercising the connected storage protocol:
decode two Task proposals, build/create children with real assigned UIDs, resolve
and finalize their dependency, verify versions, compute the canonical seal, and
publish parent admission through the real status subresource. Lost-response
injection after API commit recovered the same seal/timestamp with one write.
A concurrent parent metadata mutation produced an API resourceVersion conflict,
with no admitted seal and the concurrent metadata preserved.

Focused command `KUBEBUILDER_ASSETS=$PWD/bin/k8s/1.36.2-darwin-amd64 go test
./internal/controller -run '^TestControllers$' -v
-ginkgo.label-filter=stage-admission-storage -timeout=5m` exited 0: 2/414 specs
passed, 412 skipped, 8.370s spec / 11.463s package. Evidence:
`evidence/admission-api-storage.json`. Required full checks started at
`/tmp/tide-admission-api-{lint,unit,aggregates}.log`.

These fixtures explicitly use schema-only labels to bypass referential
admission. Project identity is synthetic and whole-Project semantic/serialization
callbacks are stubbed. This proves CRD storage and status recovery behavior,
not complete admission or Stage dispatch qualification. No Jobs were started.
Production validation/serialization, active-work accounting, runtime wiring
and the complete adoption matrix remain unfinished; the goal stays active.


### Close production legacy-reporter Stage topology bypass — 2026-09-14

The preceding turn progressed real API admission recovery evidence. Publication
pipeline 79183 exited 0: lint 0 issues, unit PASS (controller 119.192s, Stage
3.797s, webhook 12.333s), no-aggregate PASS. API regression pipeline 69792 is
still pending; its result is not assumed.

Inspecting the production reporter found an actual topology bypass. A focused
regression failed because legacy `MaterializeChildCRDs` created a Milestone
under a Stage-mode Project. Added a shared parent guard, applied at the create
boundary and Project resolution in the reporter executable. It rejects Stage
parents/Stage-mode Projects, including empty legacy batches. A second focused
regression then failed because planning artifacts were written before parent
resolution. Moved identity/topology resolution ahead of legacy artifact writes.
The reporter still validates its entire child envelope before creation and
preserves existing legacy reporting behavior.

Both complete reporter package suites passed after the fixes (internal/reporter
1.076s; cmd/tide-reporter 1.396s), including four new regressions. Exact test
counts and before/after commands are in
`evidence/reporter-stage-topology-boundary.json`. Required pipeline 7774 is
running at `/tmp/tide-reporter-stage-{lint,unit,aggregates}.log`.

This closes an unauthorized route into the legacy hierarchy, not the missing
Stage runtime consumer. Stage-mode reporting still must be connected to the
revision-sealed protocol with production validation/serialization and active
accounting. The full adoption goal remains active.


### Authoritative pending-parent guard — 2026-09-14

The previous turn progressed production legacy/Stage reporter isolation.
API storage pipeline 69792 exited 0 (lint 0 issues, unit PASS with cached
controller/Stage packages and webhook 10.738s, no-aggregate PASS). Reporter
pipeline 7774 also exited 0: lint 0 issues, unit PASS (reporter 5.121s, reporter
command 9.565s, controller 113.683s, cached Stage, webhook 14.584s), no-aggregate PASS.

Added `PendingAdmissionGuard.Check` for the child store and `.Read` for fresh
Project/parent snapshots. The guard pins namespace, Project/parent UID, revision
and child mode, rejects foreign child intent before API reads, checks bounded
ancestry and matching unsealed pending records, and checks exclusive admission
ownership before and after reads. This replaces duplicated test-specific parent
checks with a concrete authoritative implementation, but does not acquire the
caller-held serializer or perform full semantic admission.

Focused Stage package passed 93 top-level tests in 1.200s, including five new
guard tests. The real API fixture now creates its Project and uses this guard;
2/414 API specs passed, 412 skipped, 7.664s spec / 9.017s package. To keep the
fixture explicitly storage-only, the existing schema-only object selector in
the test server now also covers the Project validating webhook. Production
webhook configuration is unchanged. Full policy/graph/serialization callbacks
remain stubbed. Evidence: `evidence/pending-admission-guard.json`.

Required pipeline 12469 is running at `/tmp/tide-pending-guard-{lint,unit,aggregates}.log`.
Exclusive Project admission coordination, production consumers, active-work
accounting and full Stage execution remain unfinished. The goal stays active.


### Project-scoped admission Lease coordination — 2026-09-14

The preceding turn progressed the authoritative pending guard. Pipeline 12469
exited 2 at lint for one uppercase-initial error string; corrected it. No unrun
unit checks are credited to that pipeline.

Added `AdmissionLeaseStore` with a stable Project-UID-scoped Kubernetes Lease,
exact Project owner reference, conditional create/expiry takeover, explicit
renewal and release, and a handle bound to Lease UID plus acquisition generation.
A distinct worker is rejected while the lease is held. A stale handle cannot
renew or release a later acquisition even when a holder name is reused. Lost
create/takeover responses recover by the same holder nonce; conflicts return
without automatic retry. Cancellation and zero-value handles fail closed.

Focused Stage package passed 103 top-level tests in 1.113s, including ten Lease
tests. Real API storage fixture now acquires a Lease, verifies a second worker
is rejected, and routes child and publication guards through Lease ownership
checks. Both API cases passed: 2/414 specs, 412 skipped, 7.589s spec / 9.056s
package. Evidence: `evidence/project-admission-lease.json`. Required pipeline
94107 is running at `/tmp/tide-admission-lease-{lint,unit,aggregates}.log`.

A cooperative Lease is not an atomic cross-object transaction and cannot alone
prove that an old in-flight request cannot complete after ownership loss.
Pending-intent/capacity accounting, final version fences and independent dispatch
seal checks remain required. The production coordinator must schedule renewal,
stop work on ownership loss, have Project-namespace Lease RBAC and pass bounded
clock-skew/concurrent/restart qualification. Those integrations are not enabled.
The storage fixture still explicitly bypasses referential webhooks and stubs
full semantic admission. The full adoption goal stays active.


### Renewable admission session lifecycle — 2026-09-14

The preceding turn progressed Project Lease coordination. Pipeline 94107 exited
0: lint 0 issues, unit PASS (controller 104.332s, Stage 2.834s, webhook 11.075s),
no-aggregate PASS. This closes required checks for Lease and pending-guard code.

Added `AdmissionLease.Run`: refresh before work, renew every third of the
observed lease duration with bounded requests, cancel work on renewal failure,
wait for work/renewal to stop, and release with an independent bounded cleanup
context. Cancellation causes survive; callback panics still propagate after
cleanup; stale cleanup cannot release a successor. Work must use the supplied
context and cooperate with cancellation. Initial read/refresh failure starts
no work and leaves the claim to caller cleanup or expiry.

An observed API fixture cleanup failure was fixed by using an outer independent
cleanup context. A separate focused regression showed that recovered claims
needed refresh before work; bounded initial renewal fixed it. Final focused
Stage package passed 111 tests in 1.317s; all eight session tests passed under
`-race` in 2.936s. The real API fixture now runs materialization and publication
inside `Run`, then verifies acquisition/release by the next worker. Final API
results: 2/414 specs passed, 412 skipped, 7.904s spec / 9.228s package. Evidence:
`evidence/admission-session.json`. Full checks are running at
`/tmp/tide-admission-session-{lint,unit,aggregates}.log`.

This lifecycle cannot revoke requests already accepted by Kubernetes. Persisted
pending/capacity state, final fences and dispatch seal checks remain necessary.
Production coordinator/RBAC, active accounting and Stage runtime qualification
are unfinished; full semantic admission remains stubbed in the storage fixture.
The full adoption goal stays active.


### Admission session full validation result — 2026-09-14

Observed terminal exit 0 from the existing pipeline 54185. `make lint-fix`
reported 0 issues, `make test` passed (controller 111.573s, Stage 2.832s,
webhook 11.022s), and `make verify-no-aggregates` passed. Updated
`evidence/admission-session.json` with the completed result; the preceding
focused, race and real API storage evidence remains unchanged. No additional
Go or generated-code edits were made for this validation checkpoint.

Inspection confirmed that no Stage reconciler is scaffolded or registered,
production Stage admission remains disabled, and full semantic admission is
still stubbed in the API storage fixture. Passing session lifecycle checks do
not qualify Stage dispatch or satisfy A01–A10. The next runtime integration
must connect pinned proposal validation, Project limits and graph checks to
materialization/publication before any dispatch can be enabled. The full
adoption goal remains active.


### Complete proposed Project graph admission — 2026-09-14

Added `ProjectInventory.ValidateProposedGraph` to project an entire proposed
batch into a private inventory before child creation. Observed children retain
their UIDs for interrupted-batch recovery; missing children receive hypothetical
identities that are never returned or persisted. Full Project dependency and
completion barriers, containment, revisions and structural limits are checked
after symbolic resolution. Existing material/name collisions, invented external
UIDs and proposals outside current reachable revisions are rejected. Source
inventory and authored proposals remain unchanged.

The real API storage fixture now has actual Project-root membership and owner
references. Its materializer checks the complete proposed graph before creates
and again after UID assignment; publication checks the finalized current graph.
Both API cases first submit an impossible ancestor-accepted dependency and
assert both intended Tasks are NotFound, then run the valid batch through lost
publication response recovery or a real resourceVersion conflict. Final result:
2/414 specs PASS, 412 skipped, 5.785s spec / 7.066s package. All 115 top-level
Stage tests passed in 1.254s, including four new tests with nine negative cases,
partial recovery, pinned-target revision validation and a combined
planning/execution deadlock that passes each local graph check separately.

Evidence: `evidence/proposed-project-graph.json`. Required lint/unit/no-aggregate
pipeline 65239 is running with `/tmp/tide-proposed-graph-` logs. Production
coordinator/runtime wiring, active capacity, capabilities, pinned artifact hash
verification and approval admission remain unfinished. API tests still bypass
referential webhooks explicitly; these checks do not qualify Stage dispatch.
The complete adoption goal remains active.


### Pinned Git manifest content verification — 2026-09-14

Prior graph pipeline 65239 completed with exit 0: lint 0 issues, full unit PASS
(controller 99.109s, Stage 1.590s, webhook 9.085s), no-aggregate PASS. Updated
`evidence/proposed-project-graph.json` with the observed terminal result.

Added `ReadGitManifest` to read the exact committed regular-file blob, validate
artifact shape and full commit identifier, enforce the Project's raw byte limit,
and verify SHA-256 before returning content. It does not read a worktree, resolve
branches, fetch, or follow symlinks. Both advertised blob size and actual read
length are checked. The installed go-git object format is enforced before hash
conversion can truncate identifiers. SHA-256-format repositories remain
unqualified with this SHA-1 reader; incompatible identifiers fail closed.

Real temporary Git repositories prove pinned reads survive a later commit and
uncommitted changes. Negative cases cover mismatched content hashes, traversal,
malformed/abbreviated/incompatible commit identifiers, missing files/source,
byte limits, symlinks and cancellation. All 118 top-level Stage tests passed in
1.122s. The API fixture now commits its child manifest, records the real commit
and raw SHA-256, and reads through the new boundary before decoding and
materialization. Both API cases passed: 2/414 specs, 412 skipped, 8.016s spec /
9.370s package, including pre-create ancestor rejection and publication faults.

Evidence: `evidence/pinned-git-manifest.json`. Required pipeline 20679 is running
at `/tmp/tide-git-manifest-{lint,unit,aggregates}.log`. Correct Project repository
selection and source/execution provenance remain caller obligations. Behavioral
plan digest and plan artifact bytes are not yet verified; capabilities, approval,
active capacity and production runtime wiring remain unfinished. Referential
webhooks are still explicitly bypassed in the API fixture. This is not Stage
runtime qualification, and the complete adoption goal remains active.


### Typed manifest behavioral plan binding — 2026-09-14

Prior pipeline 20679 ended at lint with exit 2: the Git `object` import shadowed
an existing status-writer parameter. Aliased the import to `gitobject`; required
checks for that fix and this change are running in pipeline 10425. The prior
unit/no-aggregate stages did not execute, and no full-suite success is claimed.

Added `ManifestPlanDigest` for typed Stage/Task manifests. It constructs the
existing canonical behavioral digest from parent goal/context/dependencies,
acceptance/no-work, complete child specs and resolved policy. It excludes display
titles and sorts child dependency sets on copied JSON representations without
mutating caller data. It rejects incomplete/mismatched transports and bounds
child count before processing. This function still requires validated proposals
and policy; it does not replace complete semantic admission.

API storage now computes actual Stage plan/effective-policy digests rather than
placeholder hashes, re-reads committed manifest bytes, resolves authoritative
ancestry policy and compares both digests before materialization and publication.
Each API case changes the goal while retaining its old digest, observes rejection
with both intended Tasks still NotFound, restores valid behavior, and completes
the prior ancestor-dependency rejection plus publication lost-response/conflict
cases. Both passed: 2/414 specs, 412 skipped, 8.069s spec / 9.410s package. All 121
top-level Stage tests passed in 1.196s, including three new digest tests for
behavior changes, display/set stability and malformed inputs.

Evidence: `evidence/typed-manifest-plan-digest.json`. Pipeline 10425 logs use
`/tmp/tide-manifest-digest-`. Plan artifact content and producer authorization,
full root admission, capabilities, active capacity, approval and production
runtime wiring remain unfinished. Referential webhook bypass in the fixture
remains explicit. This does not qualify Stage execution; the full goal is active.


### Production CLI Stage revision approval — 2026-09-14

Prior pipeline 10425 exited 0: lint 0 issues, full unit PASS (controller 116.391s,
Stage 3.352s, webhook 12.785s), no-aggregate PASS. This completes the typed
manifest digest checks and the preceding Git reader import-shadowing fix.

Implemented `tide approve stage/NAME` in the production Cobra command. It requires
`--revision`, `--digest`, `--expected-uid`, `--project-uid`, `--resource-version`
and `--actor`. It verifies the Stage snapshot and authoritative ancestry, requires
a matching pending revision/artifact/policy binding, and writes `status.approval`
with one optimistic status patch. Repeated matching approval preserves its
record/timestamp; conflicts are returned without retry. Actor is explicitly
operator-supplied provenance and does not replace RBAC authorization.

A regression first failed because a Stage Project entered legacy approval
discovery. Added the topology boundary, then all 27 approval tests passed in
1.765s, including three new Stage tests and stale revision/UID/Project/version,
pending artifact, missing pending state, legacy Project and concurrent-write
cases. CLI help and operator guidance now document the supported syntax and
its limits. Binding validation was factored into a separate read-only helper
before the full required checks.

Evidence: `evidence/stage-cli-approval.json`. Pipeline 96513 is running under
`/tmp/tide-stage-approval-` logs. These new CLI tests use the fake client status
subresource with injected conflicts; actual CLI/API qualification and candidate
listing on ambiguous Project approval remain unfinished. Controllers must still
revalidate content, current policy, holds and dispatch eligibility. No Stage
runtime qualification, acceptance or dispatch authorization is implied, and the
complete adoption goal remains active.


### Bounded Stage approval candidate discovery — 2026-09-14

Prior CLI pipeline 96513 exited 2 at lint with ten line-length findings; unit and
no-aggregate stages did not execute. Wrapped the affected code/messages without
changing their meaning. Required validation is running in pipeline 5438.

A regression first showed that Project approval refusal omitted the concrete
Stage revision candidate. Added read-only candidate discovery for Stage Projects:
matching pending revisions list name, revision, digest, UID and resourceVersion,
while the command still returns an error and never selects or approves a Stage.
Foreign, stale and already-approved snapshots are excluded. Output is capped at
16 with explicit truncation; namespace scanning is capped at 32 pages of 128
records, repeated continuation tokens fail, and Project identity/version is
rechecked after listing. These are inspection hints rather than eligibility
claims; exact approval revalidates its snapshot.

All 29 approval/candidate top-level tests passed in 2.259s. New cases exercise
filtering, output truncation, repeated/empty-page scan bounds and the original
missing-candidate regression. Updated CLI documentation with these bounds.
Evidence: `evidence/stage-approval-candidates.json`; pipeline logs use
`/tmp/tide-stage-candidates-`. Live CLI/API qualification and production Stage
runtime remain unfinished. The full adoption goal remains active.


### Compiled CLI qualification against isolated Kubernetes API — 2026-09-14

Pipeline 5438 completed with exit 0: lint 0 issues, full unit PASS (CLI 5.423s,
controller 146.264s, Stage cached, webhook 12.574s), no-aggregate PASS. This closes
required checks for Stage approval, candidate discovery and their formatting fixes.

Built the production CLI at `/tmp/tide-stage-approval-cli`; SHA-256
`d565d7e49a09cbc08255b2d26d6132e3cfb050a3dd3c34abf42a16fdd519b19a`.
Verified context `kind-tide-workbench-read`, node identity and absence of TIDE
controllers/webhooks before any mutation. Installed current generated Stage and
Project CRDs. The Project update encountered prior client-side-apply ownership
of spec.versions; retained `/tmp/tide-stage-cli-project-crd-before.json` and resolved
that schema conflict only in this verified isolated cluster. These schemas remain
available there for subsequent Stage read/runtime work; no manager was deployed.

The compiled command passed 12 real-API checks in fresh namespace
`stage-cli-approval-hrjrs`: ambiguous Project approval lists both revisions and
writes neither; five mismatched revision/digest/UID/ProjectUID/version cases
refuse without approval; exact approval binds all fields and leaves a sibling
untouched; stale-version replay refuses; fresh matching replay preserves both
record and resourceVersion; a material revision retains previous evidence until
its exact new approval; a recreated same-name Project cannot inherit authority;
and no Jobs are created. Confirmed the temporary namespace was deleted while
`workbench-read` remained. Compiled command help exposes all new flags.

Evidence: `evidence/stage-cli-live-api.json` and the exact executed procedure
`evidence/stage-cli-live-api.py`. Replaying that procedure requires the same
isolated-cluster preflight and compiled binary. The fixture has schema-valid
placeholder artifact/digest inputs and no admission webhooks or controllers;
it qualifies CLI/API review binding, not semantic admission or execution.
In-flight patch-conflict injection remains covered by the focused fake-client
test. Production Stage runtime and the complete adoption goal remain unfinished.


### Publisher-enforced current Stage approval — 2026-09-14

Reproduced an unapproved required-policy revision being sealed: the focused
regression failed with one status write. `AdmissionPublisher` now requires an
authoritative policy resolver for Stage parents, compares the fresh effective
policy digest with pending admission, and enforces matching current approval
when mode is required. Missing/incomplete/failed resolution and unknown policy
modes fail closed. Automatic mode does not require review. Policy and approval
checks repeat immediately before the status write; same-seal committed recovery
retains its existing idempotent behavior.

Both real API storage cases now use required approval policy in their computed
plan. They materialize pending children, reject missing review and a stale review
with no publisher writes, then record the matching review and execute the prior
lost-response recovery or real resourceVersion conflict case. Both passed:
2/414 specs, 412 skipped, 15.345s package. All 123 top-level Stage tests passed
in 8.072s, including the missing-approval regression and missing/incomplete/read
failure/final-policy-change checks.

Evidence: `evidence/admission-approval-enforcement.json`. Required pipeline 59626
is running under `/tmp/tide-admission-approval-` logs. API referential webhook
bypass remains explicit; plan artifact content, root admission, capabilities,
active capacity, production coordinator/dispatch and independent dispatch checks
are still incomplete. The full adoption goal remains active.


### Stage workspace integration inspection — 2026-09-14

Validation pipeline 59626 remains live at this checkpoint; its lint process has
not reported a terminal result. No success is inferred from elapsed time.

Current production code shows a prerequisite for coordinator wiring: the Stage
Project guard in `ProjectReconciler.Reconcile` returns before finalizer/init,
repository branch initialization and clone handling. Simply moving that guard
later would be incorrect. `reconcileProjectPhase2` enters
`reconcilePhase3Lifecycle`, whose verification/completion and boundary-push
branches run before workspace initialization and whose final branch dispatches
the legacy Project planner. Stage bootstrap therefore needs the shared workspace
portion separated from legacy completion/planner behavior, with explicit tests
that only init/clone Jobs can run during bootstrap and that existing durable
workspace state prevents recreation after TTL cleanup. The current closed Stage
Project/Task behavior remains intact while these integrations are unfinished.


### Stage workspace bootstrap implementation — 2026-09-14

Stage Projects with a configured dispatcher now initialize their shared workspace
through Project-owned init and clone Jobs. The Stage route handles init status
directly and shares only branch initialization and clone observation with the
legacy lifecycle. It never invokes legacy graph, planner or completion paths.
Existing durable branch/clone provenance survives bootstrap Job TTL cleanup.
WorkspaceReady is a bootstrap receipt, independent of StageReady and acceptance.
Production Stage creation remains gated, and root admission and execution remain
unavailable.

The first regression observed no init Job (89925, exit 1). Extraction exposed an
unused logger (45162, exit 1), then a meaningful hidden legacy callback: calling
handleInitJobCompletion queried Milestones (58882, exit 1). Direct Stage init
status handling removed that callback. Expanded focused checks (69918, exit 0)
ran 15 top-level tests in 2.581s, including holds, exact Job ownership, no legacy
hierarchy reads and no bootstrap recreation after Job deletion. These are fake
client tests, not container/Git/PVC execution qualification.

Publisher pipeline 59626 ended with lint failures for a repeated approval-mode
literal and Publish complexity. Extracting configuration validation and using a
shared mode constant addressed them. Follow-up required pipeline 82316 passed
lint with zero issues and is running the full unit suite and no-aggregate check.
Evidence: evidence/stage-workspace-bootstrap.json and
 evidence/admission-approval-enforcement.json. Runtime admission, planner/reporter,
Task execution, Stage read integration and Kind qualification remain unfinished.

Required pipeline 82316 completed with exit 0: lint zero issues, full unit suite
PASS (controller 138.851s, Stage 6.085s, webhook 16.891s), and no-aggregate
check PASS. This supersedes the running checkpoint above and verifies the
publisher lint corrections as well as the shared workspace refactor.

API admission follow-up 39194 also completed with exit 0: 2/414 specs ran,
412 skipped, 8.830s spec time / 10.855s package. Required-approval rejection,
publication recovery and conflict checks retain their prior explicit fixture
limitations. No manager image or Stage Kind runtime was qualified by this run.


### Deterministic root proposal — 2026-09-14

DefaultRootManifest now produces one stable root proposal from the verbatim
Project outcome, without inventing a plan or copying inherited policy into a
local override. Explicit root manifests must be read through their own artifact
path and cannot be silently replaced by this default. RootManifestDigest binds
normalized root behavior and effective policy while excluding display titles.
Empty root sets are rejected; no-work remains a Stage acceptance decision.

Focused testing first observed that a generated proposal ignored a tightened
manifest byte limit (3414, exit 1). Exact serialized-byte validation fixed that
boundary. Three focused top-level tests passed (7770, exit 0, 0.798s), covering
outcome fidelity, deterministic retry, inheritance, invalid bootstrap inputs,
byte limits and behavioral digest changes. Required pipeline 97508 is running.
Evidence: evidence/root-manifest-proposal.json. These helpers still need root
artifact persistence and coordinator wiring; no root Stage is created by them.

Required pipeline 97508 stopped at lint with ST1005 (capitalized error string),
exit 2. The error now starts lowercase; follow-up pipeline 25798 is running.

Follow-up 25798 completed with exit 0: lint zero issues, full unit suite PASS
(controller 157.739s, Stage 6.718s, webhook 19.097s) and no-aggregate check PASS.
Root artifact persistence, coordinator wiring and runtime qualification remain
unfinished; this result verifies proposal construction and digest support only.


### Root proposal artifact storage decision — 2026-09-14

Generated root proposals will be stored as a dedicated Git commit containing
root-manifest.json, parented to the Project's recorded base commit. A local
refs/tide/root-proposals/<Project-UID-hash>/<commit> reference retains the object.
This artifact commit does not move the run branch or touch an index/worktree.
Author identity is supplied by the coordinator; the base commit's timestamp
makes identical input retries deterministic. Project identity is embedded in
the commit message. The returned ArtifactRef uses Project UID as producer and
has no inferred execution ID. This is a generated proposal, not planner output
or accepted work. Publication still requires Project admission serialization,
content/policy validation and the complete root materialization protocol.
Retention is local to the Project repository; export is a separate operation.


Root artifact persistence is implemented in internal/stage/root_artifact.go.
Four focused tests passed (86784, exit 0, 1.048s), using real temporary Git
repositories and a bare repository. They verify stable reopen/retry, exact
artifact reads, preserved HEAD/index/dirty worktree, base lineage and retention.
Injected failures before retention and after the write both recover by explicit
retry; a conflicting retained reference is rejected. Recreated Project identity
and changed outcome produce distinct bindings. Required pipeline 89242 is
running. Evidence: evidence/root-artifact-persistence.json. Coordinator wiring,
full semantic/capacity admission and Stage runtime qualification remain open.

Required pipeline 89242 completed with exit 0: lint zero issues, full unit suite
PASS (controller 140.513s, Stage 6.108s, webhook 16.902s), no-aggregate PASS.
This verifies artifact storage and retained compatibility checks, not Stage
execution or Kind runtime qualification. The full adoption goal remains active.


### Project root pending intent wiring — 2026-09-14

The manager's Project reconciler now uses its existing /workspaces mount after
Stage workspace bootstrap to persist default root intent. It acquires the
Project admission Lease, keeps it renewed across Git/status work, derives author
identity from the fresh Project, and records the generated artifact, manifest
hash, behavioral digest and resolved builtins/Project policy. Direct API reads,
resourceVersion and repeated policy/hold checks fence publication. Pending intent
is immutable on retry; changed outcome/policy/base requires explicit recovery.
Stage child creation, sealing and execution are still separate unfinished steps.

Three focused tests passed (24621, exit 0, 1.149s). Two real API cases passed
through Project Reconcile (55214, exit 0, 2/416 specs, 414 skipped, 8.676s spec /
10.177s package): lost pending-status response and real resourceVersion conflict,
then recovery through a fresh reconciler. Concurrent metadata survived; another
retry preserved Project resourceVersion and pending content. No Stage children,
seals or bootstrap Jobs were created. The fixture seeds clone provenance/PVC
status and uses real bare Git and API Leases; it does not run containers.

Required pipeline 2590 is running. The new Lease marker must also be reflected
in Helm manager RBAC, since leader-election Role permissions are namespace-local.
Evidence: evidence/root-pending-intent.json. Explicit root manifests/imports,
installation Stage policy configuration, child admission and Stage runtime
qualification remain incomplete; production Stage creation remains disabled.


Pipeline 2590 stopped at lint (exit 2) on two capitalized error strings. Both
were corrected; follow-up 38140 is running. make manifests generate passed.
The manager Helm RBAC was regenerated in an isolated temporary chart from
config/default; only manager-rbac.yaml was copied after its diff showed the new
Lease rule and reordered existing Stage read rule. Existing chart configuration
was preserved. Helm lint/template and dashboard read-only RBAC checks passed;
an additional rendered-resource assertion verified manager ClusterRole Lease
get/create/update permissions and its ClusterRoleBinding. No deployment occurred.


Follow-up 38140 completed with exit 0: lint zero issues, full unit suite PASS
(controller 157.230s, Stage 12.256s, webhook 25.840s), no-aggregate PASS. Helm
checks remain as recorded above.

Deployment inspection identified the next runtime qualification question: the
clone/push Job uses UID 65532 and primary GID 1000, while the manager image uses
UID/GID 65532 and the Helm manager has no group override. The clone's existing
makeWorkspaceGroupShared establishes group-writable/setgid directories, but
new directories written by the manager's Go Git storage have not been checked
for cross-user executor access. API/temp-repository tests do not establish that
property. Reproduce it with a discriminating filesystem/container check before
qualifying manager root writes; preserve existing shared-repository semantics.
No permissions failure or success is claimed from code inspection alone.


### Shared root artifact Git permissions — 2026-09-14

The prior filesystem concern was reproduced: TestRootArtifactPreservesSharedObjectDirectories
failed with mode 0755 on a new root artifact object bucket (6813, exit 1).
Root persistence now preserves group rwX and setgid on its bounded object bucket
and retention directories and verifies the resulting modes. It does not change
immutable Git object file permissions or walk the whole repository. Dockerfile
now uses manager UID 65532/GID 1000, matching the clone/push/executor workspace
group; Helm configuration was not changed.

Eight focused artifact/intent tests passed (72247, exit 0, 2.578s). A compiled
Linux probe using the actual Stage artifact implementation ran in an isolated
BusyBox container, network disabled and all capabilities dropped. The old
65532:65532 identity failed the setgid postcondition (73374, exit 1). With
65532:1000 the artifact persisted; a second container as executor 1000:1000
successfully wrote each of the three object buckets, observed as 65532:1000 mode
2775. A final manager retry returned the identical artifact commit and SHA256
(26567, exit 0). The disposable volume was removed after verification.

Required pipeline 72522 is running. Evidence: evidence/root-shared-permissions.json
and retained probe source evidence/root-permission-probe.go.txt. This qualifies
the cross-user filesystem behavior, not a full manager image or Stage Kind run.
Root child admission and Stage execution remain unfinished.

Required pipeline 72522 completed with exit 0: lint zero issues, full unit suite
PASS (controller 140.407s, Stage 5.376s, webhook 14.358s), no-aggregate PASS.
Cross-user root Git permissions are qualified by the focused Linux probe above.
The next runtime step remains root child materialization and sealing; full Stage
execution, UI integration and Kind acceptance remain unfinished.


### Default root materialization and seal — 2026-09-14

The Project root path now composes pending intent, complete generated manifest
validation, bounded authoritative inventory/proposed graph validation, recoverable
Stage creation and one fenced Project admission seal under the same renewing
Lease. Default root admission requires exactly the generated unplanned Stage,
with no Tasks, unrelated Stages, authored dependency changes or early child
admission/approval records. Its proposed active inventory is exactly one Stage.
This does not implement general nested active-capacity admission.

Five real API cases passed through Project Reconcile (82575, exit 0, 5/421 specs,
416 skipped, 9.272s spec / 10.808s package): lost child response, lost seal response,
unexpected work, changed child content and changed Project policy. Lost responses
recovered with one child creation and one seal write; the admission timestamp
survived another reconcile. Unexpected work was rejected before child creation;
material changes prevented sealing. A subsequent explicit seal recomputation
assertion from the live child UID is included in required pipeline 68326, running.

The production root-creation switch remains false pending Stage runtime work.
Isolated fixtures enable that controller field and explicitly bypass referential
webhooks; all coordinator checks, API identities, conflicts and Leases are real.
No Stage planner, Task execution or acceptance is implied by a root seal.

Generated RBAC now includes manager Stage create permission. An isolated Helm
regeneration changed only that verb in manager-rbac.yaml; Helm lint/template,
dashboard read-only RBAC and rendered manager Stage verb assertions passed.
Evidence: evidence/default-root-admission.json. Explicit root sets/imports,
Stage planning/execution and complete Kind/UI qualification remain unfinished.

Required pipeline 68326 completed with exit 0: lint zero issues, full unit suite
PASS (controller 113.771s, Stage 4.272s, webhook 12.418s), no-aggregate PASS.
The full unit run includes the additional seal recomputation from the live child
UID. Default root admission is implemented behind its disabled production switch;
Stage planning/execution and general admission/runtime qualification remain open.

### Stage containing-admission controller (2026-09-14)

Kubebuilder 4.14.0 scaffolded the Stage controller, its test, and controller registration in PROJECT. Registration was transferred to the existing `cmd/manager/main.go` entry point. The CLI post-scaffold dependency step needed Go-cache escalation; its completed tidy only promoted the existing go-billy dependency to direct use. Original e2e setup and chart values were preserved.

The controller reports `ContainingAdmissionReady` independently of `Ready`, which remains false with `StageRuntimeUnavailable`. It checks authoritative ancestry, the generated default-root artifact and base lineage, current policy and plan digests, the complete child UID seal at each containing level, the current Project graph, and final read fences. It watches Project and parent Stage changes and periodically retries unavailable Git observations. It does not dispatch Jobs or assert acceptance.

The scaffold baseline failed the explicit unsealed-parent hold test; the implemented controller passes it. A real-Git nested fixture passes its valid case and rejects nine seal, membership, policy, ownership and read-fence faults. The five real API root-admission cases pass, including Stage status observation and no resource-version churn after both successful lost-response recovery cases. Generated Helm RBAC adds only Stage status access; Helm lint/render and dashboard read-only checks pass. Full lint/unit/no-aggregate pipeline is still running at this entry; completion is recorded below.

[Retained evidence](evidence/stage-containing-admission.json) records exact commands, fixture limits and results. This is partial A03/A04 observation evidence, not dispatch qualification. Explicit roots, semantic execution validation, general capacity, planners/reporters/Task execution, acceptance/rescope, Stage read adapter, and full runtime/coexistence acceptance remain open.

Stage observer pipeline completion: initial lint identified complexity and fixture allocation issues, which were corrected by extracting default-root verification and preallocating test slices. The focused seal test still passed after refactoring (1.224s). Required pipeline session 12349 exited 0: lint zero issues, full unit suite passed (controller 111.238s, Stage 5.032s, webhook 15.088s), and no-aggregate verification passed. `git diff --check` passed; retained evidence includes final file hashes. The overall adoption goal remains active; this observer is not a planner, executor or acceptance engine.

### Explicit Stage provider configuration and CRD chart synchronization (2026-09-14)

Tracing planner dispatch exposed a missing Stage configuration slot: a JSON-authored `subagent.levels.stage` was discarded by the Go schema, and provider resolution returned the global model/vendor. The failing regression reproduced that behavior. Added optional `LevelOverrides.Stage` using the existing LevelConfig schema, and centralized dispatch-level configuration lookup for provider, image, endpoint and explicit vendor/model validation. Stage resolves directly to its own slot at every depth; legacy artifact mappings are preserved. The contract now names the exact configuration path.

Two focused tests pass for Stage overrides, endpoint profile selection, fallback behavior and legacy isolation. One real API case verifies field persistence, vendor/endpoint schema rejection and preservation after rejected updates (1 of 422 specs; 421 skipped, 7.016s spec time). The fixture explicitly uses the schema-only webhook bypass and does not qualify dispatch.

The installed CRD chart sources were stale relative to earlier Stage work: Stage was missing and the Project/Task schemas lacked Stage fields. Regenerated through `make helm-crds` after backing up the chart. Only project-crd.yaml, task-crd.yaml and the new stage-crd.yaml changed; Chart.yaml and values.yaml remain byte-identical. All ten rendered CRD version schemas match generated config/crd/bases sources, and all retain the keep annotation. CRD/controller Helm lint/render and dashboard read-only RBAC checks pass. No deployment was performed.

[Retained evidence](evidence/stage-provider-configuration.json) contains commands and scope limits. Pipeline session 21716 has passed lint with zero issues and is running the full unit suite; its final result is recorded below. Stage planner dispatch/recovery, Stage-specific runtime capability enablement, Task execution, acceptance and the Stage read adapter remain unfinished.

Stage provider pipeline completion: session 21716 exited 0. Lint reported zero issues; full unit suite passed (controller 117.991s, Stage 14.749s, webhook 23.520s), and no-aggregate verification passed. Final file hashes and the passing diff check are retained in the evidence record. The adoption goal remains active; no Stage planning or execution qualification is claimed.

### Stage planner authoring transport (2026-09-14)

The LangGraph planner previously treated level=stage as the legacy Plan fallback. A failing prompt regression proved the mismatch. Implemented a dedicated StagePlannerEmission version-1 structured response, generated from authored projections of the Stage/Task CRD schemas. It carries the planning document, typed child manifest, acceptance/no-work proposal and exact Task prompt mapping, with product byte/fanout limits. Stage authoring selects read tools, rejects legacy rung dispatch before model/worktree work, and uses a separate terminal-output path that preserves usage receipts without emitting legacy ChildCRDs or children files.

EnvelopeOut.stageProposal carries the JSON transport to Go. A shared Python-written fixture passes the existing typed Task manifest decoder in Go and survives normalized envelope re-encoding. The Go check is transport evidence, not a complete proposal-admission validator. During verification, optional-null serialization and a whitespace-sensitive test assertion were corrected. Additional review reproduced two Python/Go dependency mismatches (Project targets and revisions on symbolic references); the schema/validator now rejects both and also rejects duplicate dependencies and plan evidence targeting Tasks.

Final focused Stage tests: 19 passed (3.43s). Final Python pipeline session 20644 passed schema reproducibility and all 584 tests (50.32s). Go pipeline session 47424 exited 0: lint zero issues, full unit suite passed (controller 127.121s, Stage 7.519s, webhook 17.203s), and no-aggregate verification passed. Diff check passed. [Retained evidence](evidence/stage-planner-emission.json) records exact commands, failures, final hashes and limitations.

No provider, image or Kind Stage planner Job was qualified; model execution is mocked in the offline entrypoint tests. Controller-side full proposal validation, artifact persistence/execution provenance, pending admission, planner dispatch/recovery, budget/concurrency admission, Task execution and acceptance remain required. The adoption goal stays active. Before planner dispatch is implemented, its initial execution identity must bind immutable authoring inputs: the final material plan digest does not exist until the planner returns, so it must not be fabricated as a pre-dispatch digest. Resolve that schema/detail when implementing the durable authoring attempt.

### Stage planner proposal decoding and Git artifacts (2026-09-14)

Added complete Go decoding for the dedicated successful Stage envelope: exact fields, duplicate-key and UTF-8/byte limits, typed manifest shape, acceptance/no-work references, and exact Task prompt coverage are checked before a mandatory whole-batch semantic callback. No partial proposal is returned on rejection. This separates complete transport validation from the authoritative graph, capability, policy and evidence checks still required during controller admission.

Added PlannerArtifactWriter using the existing pure-Go Git object, retention and shared-directory helpers. It commits plan.md, manifest.json and exact Task prompts without moving HEAD or touching the worktree. Persisted Task prompt filenames hash both child key and content so prompt-only changes invalidate the material plan digest. Artifacts bind Stage UID, execution ID, full commit and content hashes. One fixed retention reference per Stage/execution rejects changed output and makes retry after a lost response deterministic. Current Stage/Project/input/Lease fencing and complete semantic validation are mandatory callbacks; neither child creation nor revision publication occurs here.

Focused session 52731 exited 0: seven top-level tests and sixteen subtests passed (0.952s). Real-Git checks cover content/provenance readback, unchanged source Stage and HEAD, explicit base lineage, reopening/retry, changed-output collision, before-write/lost-response recovery and current-input rejection before retention. Callback fixtures do not qualify authoritative API/Lease semantics or concurrent writers. Full lint/unit/no-aggregate session 11544 is running; its final outcome is recorded below. [Retained evidence](evidence/stage-planner-artifacts.json) records the scope and limitations. The adoption goal remains active; planner dispatch/recovery, complete semantic/capacity admission, Task execution, acceptance/rescope, Stage read integration and Kind/coexistence qualification remain unfinished.

Stage planner artifact pipeline completion: session 11544 exited 0. Lint reported zero issues; the full unit suite passed (controller 107.117s, Stage 4.160s, webhook 11.854s), and no-aggregate verification passed. Final file hashes are retained with the focused evidence. No runtime enablement or full adoption completion is claimed.

### Durable Stage authoring attempt contract (2026-09-14; implementation in progress)

Contract clarification before implementation: the initial planner attempt cannot use ExecutionRef.revision.planDigest because no material plan exists yet. StageStatus.plannerExecution will instead use a PlannerExecution record with targetRevision and an immutable input ArtifactRef. The input artifact must contain the exact authoring envelope and its effective inputs; input SHA/commit are the pre-dispatch binding. The final plan digest remains an output, never a placeholder. Other execution roles continue to bind a material RevisionKey.

The bounded current-attempt record carries ID, owner UID, attempt, deterministic Job name, immutable requested time, optional observed Job UID, Requested/Running/Completed/Failed/Unknown state, terminal time and optional terminal output artifact. Unknown preserves uncertainty rather than authorizing a replacement Job. A terminal output is mandatory for Completed; success is authoring completion only. A settled acknowledgement is required before replacing a terminal attempt, and the attempt counter must increment. The record survives Job TTL cleanup and must never be erased to imply that planning has not run. The controller store will use authoritative reads, optimistic updates, identity/transition validation and a required caller fence. Dispatch, input artifact production and settlement integration remain separate required work.

Durable authoring implementation evidence: the pre-change real API test failed because status.plannerExecution was unknown and discarded. Added StagePlannerExecution, generated CRD/DeepCopy code and PlannerExecutionStore. The store publishes only bounded status, requires a caller transition fence, preserves unrelated fields with optimistic updates, returns conflicts/lost responses without retry, and recognizes an identical committed record on explicit retry. IDs derive from Project/Stage UIDs, immutable input artifact, target revision and attempt. API transition rules prevent erasing the record (including the entire status), changing inputs or an observed Job UID, rewinding state/settlement, rewriting terminal evidence, or replacing an unsettled attempt.

Focused lifecycle checks initially caught API timestamp representation changing reflect.DeepEqual results. Kubernetes semantic equality and second-precision normalization corrected readback/retry without weakening artifact or identity comparison. Four focused tests with thirteen subtests passed (session 85235, 0.893s), including lost-response recovery, ten unsafe transitions, lease rejection, stale callers, optimistic conflicts and input-bound identity. Two real API tests passed (session 4474, 9.232s; two of 424 specs), covering retention, retry without resource-version churn and structural transition rejection. API fixtures deliberately bypass referential webhooks and use a no-op transition callback; they do not qualify dispatch, provenance or accounting.

After backing up the CRD chart, make helm-crds changed only templates/stage-crd.yaml. All ten rendered version schemas match generated sources, retention annotations remain, and chart metadata/values are unchanged. Helm lint and LangGraph schema reproducibility passed. Full lint/unit/no-aggregate session 84657 is running; completion is recorded below. [Retained evidence](evidence/stage-planner-execution.json) separates schema/storage results from unfinished input production, authoritative dispatch/admission/settlement checks and runtime qualification. The adoption goal remains active.

Dispatch-input follow-up from current code inspection: the existing EnvelopeIn contains signedToken and runtime AttemptID. The persistent planner input must therefore be a credential-free authoring snapshot, not a byte-for-byte copy of the authenticated runtime envelope. The dispatcher derives its envelope from that immutable snapshot plus the durable attempt identity and ephemeral authentication. This avoids retaining credentials in Git and avoids a circular attempt-ID/input-hash dependency. Input production is the next integration step; no authenticated envelope has been persisted by the new store.

Durable authoring pipeline completion: initial session 84657 stopped on two goconst style issues; planner state constants resolved them. Final session 83991 exited 0: lint zero issues, full unit suite passed (controller 105.481s, Stage 11.905s, webhook 19.664s), and no-aggregate verification passed. Final source/generated hashes are retained. Stage input production, planner dispatch/accounting and runtime qualification remain open; the full adoption goal stays active.

### Immutable planner input and intent composition (2026-09-14)

Implemented version-1 PlannerInput, bounded strict decoding, a typed projection excluding runtime credentials/attempt identity and display title, and Stage envelope derivation from the resulting durable execution. It binds scope membership/behavior, target revision, base commit, resolved policy/provider, Project limits, digest-pinned image and positive caps. Nested values are owned copies. PlannerIntentWriter persists and retains the input in Git before publishing Requested intent through PlannerExecutionStore; an identical retry recovers an already Running attempt without rewriting its requested time or creating a Job.

The first five focused tests passed, then an adversarial identity test failed: a forged execution ID was accepted when the input hash matched. Added deterministic ID/Job-name recomputation to envelope construction and intent recovery, actual input commit parent validation, and a final direct Stage resource-version fence. The final seven focused tests and twelve subtests passed in session 81303 (1.310s), including status lost-response recovery after reopening Git, unchanged HEAD, input-before-status ordering, title-only stability, six behavioral/configuration changes, strict unknown/duplicate fields, immutable image requirement, wrong owner, lost retention response, fence loss, forged identity, wrong Git parent and concurrent recovery mutation.

The tests use real Git with fake API status storage and no-op external authority callbacks. They do not qualify actual provider inference, Jobs, input context reads, MCP authority, holds/budget/capacity checks, settlement or production dispatch. Full lint/unit/no-aggregate session 64893 is running; completion is recorded below. [Retained evidence](evidence/stage-planner-input.json) records implementation scope and limitations. The adoption goal remains active and Stage runtime enablement remains held.

Planner input pipeline completion: initial session 64893 stopped on one goconst issue; reusing the existing kindStage constant resolved it. Final session 74162 exited 0: lint zero issues, full unit suite passed (controller 251.233s, Stage 21.096s, webhook 37.129s), and no-aggregate verification passed. The slow controller process was confirmed live and awaited without restart. Final source hashes are retained. The goal remains active; production dispatch and authoritative admission/accounting integration are still required.

### Stage controller planning preparation (2026-09-14; implementation in progress)

Next production connection: a Stage whose containing revision is verified will prepare its first durable planning intent under the Project admission Lease. This records immutable inputs only; it creates no Job, reserves no charge and never sets Ready. The planner input uses the existing planner wall-clock floor and 20-iteration default, with finite Stage authoring ceilings of 1,000,000 input and 131,072 output tokens pending runtime qualification. The controller will resolve the explicit Stage provider slot and digest-pinned image, current inherited policy, Project/ancestor holds, budget headroom, context/plan prerequisites and bounded current planner occupancy before intent publication. Job admission must repeat dynamic constraints and perform actual reservation/settlement; preparation is not a reserved dispatch slot. Supplied plans bypass authoring preparation; retries/rescope and unsupported acceptance prerequisites remain separate required runtime work.

Controller preparation implementation: the failing real API baseline (session 45976) ran five root-admission specs, with the two successful root-recovery cases failing because no planner intent existed. The Stage reconciler now prepares intent after containing admission, carries the updated resource version across status writes, and reports PlannerIntentReady separately from Ready. Production registration receives the shared PlannerReconcilerDeps. Preparation resolves Stage provider/image and inherited policy; checks Project and ancestor holds, budget recovery/headroom, current-subtree planner occupancy and input evidence; fences Project/Stage ancestry; and runs the existing input/intent writer under a renewable Project Lease. It records no charge and creates no Job.

The connected five-spec run passed (session 46460, 26.833s). Added real API Project-billing and Stage-verification holds, occupied-Lease exclusion, committed Stage-intent lost-response recovery, exact input/envelope readback and no-owned-Job assertions. Final filtered run session 39455 passed six of 425 specs (22.010s), including one real-Git context fixture rejecting bad hash/base/source and unavailable prerequisites. Three plain Go tests with nine subtests passed in session 42528 (5.055s): ancestor holds/headroom, current-subtree durable planner occupancy, and explicit MCP/memory capability holds.

Supplied plans bypass preparation. Accepted prerequisites, multi-candidate Stage planning, planner MCP/memory bindings, full source child-seal/semantic qualification, positive nested prerequisite progression, global Job slots and monetary reservation/settlement remain unqualified. Ready stays false and no dispatch was enabled. Full pipeline session 11014 is running; completion is recorded below. [Retained evidence](evidence/stage-planning-controller.json) records exact scope and limitations. The full adoption goal remains active.

Stage controller preparation pipeline completion: session 11014 exited 0. Lint reported zero issues; the full unit suite passed (controller 215.015s, Stage cached PASS, webhook 28.363s), and no-aggregate verification passed. Final file hashes are retained. This connects real controller reconciliation to durable intent; Stage Job dispatch, reservation/settlement, complete semantic admission, acceptance and full adoption qualification remain unfinished. The goal stays active.


### Stage planning budget bypass correction (2026-09-14)

Reservation recovery review found that Stage preparation honored the Project budget bypass in one predicate but rejected it through PhaseBudgetExceeded and HasHeadroom. Root preparation also rejected the budget phase unconditionally. The new regression failed in session 56794 (four of six subtests failed). Preparation now applies an active Project bypass consistently to these Project budget checks, while planner preparation independently requires reservation recovery readiness. Billing and Stage-local holds remain authoritative; preparation never consumes the one-shot annotation because it dispatches no Job. Root artifact preparation has no financial reservation and retains its existing recovery-independent behavior.

Focused session 92495 passed all four tests and fifteen subtests (3.423s), including active one-shot/timed bypasses, expiration, incomplete recovery, billing and Stage holds, plus existing ancestor/capacity/capability cases. Full lint/unit/no-aggregate session 77923 exited 0: lint zero issues, all unit packages passed (controller 176.751s, webhook 20.194s), and no-aggregate verification passed. This correction qualifies preparation predicates only; Stage Job reservation, bypass consumption at actual dispatch, settlement after Job cleanup and end-to-end resume remain unfinished. The adoption goal remains active.


### Stage reservation persistence and startup recovery (2026-09-14)

The API baseline (40332, exit 1) demonstrated that Kubernetes pruned the new reservation field. Added a positive immutable amount/time receipt and sticky dispatch-start timestamp to the durable planner execution. Schema and store transitions require reservation before dispatch, reject rewriting or erasing either receipt, and preserve terminal obligations until existing settlement/replacement conditions are met. Initial/replacement attempts cannot arrive with dispatch already started. Existing unreserved records remain readable; production Stage dispatch stays disabled.

Store verification 34242 passed five tests/eighteen subtests (1.356s), including a lost reservation-write response and Unknown completion with no Job. Real API verification 75193 passed the two stage-execution specs (9.635s), including retention and invalid receipt updates. Startup baseline 80405 failed five of seven cases: Job-only reconstruction dropped 250-cent obligations and accepted ambiguous source state. Recovery now additionally scans bounded authoritative Stage receipts and requires original Project identity plus accounting deletion protection. It keeps reservations on deleting/terminal work, excludes prepared/settled records, preserves Project-total versus executor-only attribution, and atomically rejects duplicate keys or scan failures. All budget tests passed in 44596 (5.341s); expanded ten-case recovery regression 26344 passed (1.215s).

Generated DeepCopy/CRDs through make, backed up the CRD chart to `tide-reservation-crds-yz003h29`, regenerated with `make helm-crds`; only stage-crd.yaml changed. Helm lint passed; all ten rendered CRD version schemas match source and retain keep annotations. Initial full pipeline 61722 stopped at lint (reader complexity plus three error-string casing findings). Split receipt validation from pagination and corrected error casing. Final pipeline 64584 exited 0: lint zero issues, full unit suite passed (controller 150.616s, budget 20.291s, Stage 19.434s, webhook 31.134s), no-aggregate check passed and Python schema generation was reproducible. Extended real API lifecycle 29301 passed (17.851s), including reservation attachment after intent, dispatch-start publication and settled replacement. No Stage Job dispatch, receipt admission/finalizer lifecycle, retained Job/source deduplication or charge/ack transaction is qualified by this slice. Those are required next; the full adoption goal remains active.


### Stage planner charge and acknowledgement (2026-09-14)

Baseline 81934 failed all twelve write-boundary cases because settlement rejected Stage sources before writing. Added Stage to the existing Project pending-usage transaction and source decoder, with a terminal protected execution acknowledgement backed by PlannerExecution.Settled. Project identity and execution identity are checked before charge/ack; Stage spec and execution receipt are fenced against the caller snapshot. Unknown execution or unknown usage debits at least the immutable reservation. Negative usage and overflowing monetary/token/unknown counters are rejected before committing the Project charge. A replaced current execution cannot acknowledge a pending predecessor. Deleting/recreated source recovery retains the already committed charge under the existing authoritative Project recovery rules.

Focused interruption session 67708 passed all twelve before/after-commit write-boundary cases (3.426s). Full budget package 23039 passed (12.986s), including eight invalid input cases and existing legacy settlement regressions. Real API session 58427 passed three Stage execution specs (14.590s), including persisted SourceKind=Stage pending recovery and a subsequent idempotent roll-up. These fixtures have no Stage Jobs and use a schema-only webhook bypass; they do not qualify dispatch or output provenance.

Regenerated through make manifests/generate/helm-crds after backing up the CRD chart to tide-stage-settlement-crds-lmy3bl3z. Only project-crd.yaml changed; Helm lint passed and all ten rendered schemas match source with keep annotations preserved. Pipeline 43040 stopped on complexity/constant lint findings; 12757 then exposed an unused returned marker. Extracted source validation, reused the Unknown-state constant and made validation return only an error. Final pipeline 73456 exited 0: lint zero issues, all unit packages passed (controller 161.809s, budget 18.405s, webhook 30.811s), no-aggregate check passed and Python schema generation was reproducible. Retained Stage Job acknowledgement/deduplication, actual dispatch, accounting-finalizer admission/removal, runtime qualification and the rest of adoption remain required. The goal stays active.


### Retained Stage planner Job accounting (2026-09-14)

Baseline 45891 failed because Job obligation classification rejected Stage ownership. Added the Stage planner hashed-name identity contract, exact source/Project/attempt/Job-UID/reservation checks and dispatch-start requirement. Startup merges a Job with its durable receipt only when the complete accounting obligation agrees. Stage planners remain outside executor-only envelopes. Settlement copies the existing UID-bound acknowledgement to terminal Stage Jobs before clearing the Project transaction; a paid retained Job stays paid after source deletion.

Focused end-to-end accounting 50900 passed (1.131s): Job plus receipt reserved 250 cents once, settled once, retained acknowledgement, then recovered with zero reservations after Stage deletion. Expanded full budget package 91287 passed (5.077s), including seven ambiguous identity/receipt cases that keep recovery closed and two Job-acknowledgement failures before/after commit that recover without duplicate charging. These use fake API storage; no provider or Stage Job dispatch is qualified. Initial pipeline 28685 stopped on two error-string casing findings. Corrected them; final pipeline 20521 exited 0 with lint zero issues, all unit packages passing (controller 191.367s, budget 28.859s, webhook 27.815s), and no-aggregate verification passed. Accounting finalizer admission/removal, actual Stage dispatch, runtime qualification and the rest of adoption remain required. The goal remains active.


### Stage accounting deletion lifecycle (2026-09-14)

Baseline 24377 failed both cases: deleting prepared and reserved Stages stranded their accounting finalizers. Stage reconciliation now installs accounting protection before preparation and routes deletion through cancellation/settlement. Stage-mode Project reconciliation installs its cleanup finalizer and, on deletion, explicitly requests Stage deletion and waits for all matching Stage references plus pending usage recovery. Stage cleanup validates owned Job obligations, binds an observed Job UID before cancellation, deletes active Jobs with UID/resource-version preconditions, waits for active Pods, preserves terminal receipts, and settles before releasing the in-memory reservation and finalizer. An unstarted reservation settles at zero; uncertain dispatched work retains its conservative debit. Cleanup errors retain protection without a deadline waiver.

Initial compile 21694 exposed a missing controller kind constant, corrected before the focused run. Session 81858 passed two tests/three subtests (7.047s): prepared, unknown and unstarted deletion, plus Project waiting through Job cancellation and surviving active Pods before a single 250-cent charge. Real API session 97998 passed the Stage execution and root-admission labels (27.642s), including Project retention until its deleting Stage settles and disappears. Existing root preparation still progresses with automatically installed finalizers.

Regenerated manifests/DeepCopy through make; updated the Helm manager Stage permissions to match generated RBAC. Helm lint passed and rendered Stage verbs match generated permissions. Lint attempts 73482 and 87202 identified repeated state literals; consolidated all deletion-path states into constants. Pipeline 35113 passed lint and all 379 executed Ginkgo specs (48 short-tier skips) but failed the older TestStageProjectStaysOutsideLegacyLifecycle assertion that required no finalizer. Revised it to require accounting protection while still forbidding legacy phase/Jobs. Focused 91866 passed three tests/three subtests (6.212s). Final pipeline 57838 exited 0: lint zero issues, all unit packages passed (controller 191.294s, webhook 17.698s), no-aggregate validation passed and generated/source RBAC wildcard checks passed. New cancellation/Pod-draining cases use fake storage; real API deletion/settlement uses the schema-only webhook bypass and no running Pods. Job, Pod and Stage cleanup scans fail closed beyond 4096 namespace records. Stage Task execution/deletion accounting, actual planner dispatch, Kind qualification and the rest of adoption remain required. The goal stays active.


### Stage planner reservation admission (2026-09-14)

Added a monetary admission helper that persists the Stage receipt before publishing its in-memory reservation. It requires active Project/Stage accounting protection, completed startup recovery, a prepared current execution and fresh caller authority checks. Project headroom merges bounded durable Job/Stage obligations with in-memory entries, preserving conservative protection after a lost receipt-write response. Existing receipts recover their original amount and time without authorizing Job creation. The controller composition holds the renewable Project admission Lease and verifies current admission, policy, holds, planner occupancy and the retained Git input. Normal reconciliation does not call this helper yet.

Focused budget session 47254 passed two tests/eleven subtests (4.416s), including failures before and after commit, durable sibling headroom, process-local loss, missing finalizers, recovery closure, holds and bypass. Real API session 63525 failed the stale retry expectation: ancestry correctly required a fresh resourceVersion. Preserved that fence and changed the test to assert rejection, re-read, then recover. Session 27201 passed all five root-admission specs (46.130s), including Lease contention, billing hold, one 250-cent receipt, stable retry and no Job creation.

Pipeline 62154 stopped at two lint findings: repeated Requested state and an unused retry return value. Consolidated the state constant and fixed the assertion assignment. Rerun 28180 cleared those findings but reported an existing repeated optional memory-policy literal; consolidated it without changing behavior. Final pipeline 78649 exited 0: lint zero issues, all unit packages passed (controller 201.286s, budget 41.564s, podjob 50.082s, webhook 39.609s), and no-aggregate validation passed. Whitespace validation also passed. Ancestor monetary envelopes, general worker capacity, deletion-versus-dispatch fencing, actual Jobs and Kind runtime qualification remain required before dispatch can be enabled. The full adoption goal remains active.


### Stage planner Job transport and immutable checkout (2026-09-14)

Rechecked the adoption specification: Stage envelopes preserve executor-only coverage and must not charge planner spend. Continued the planner dispatch path by composing a Job from the durable reservation and immutable input. Baseline 4381 exited 1 because the shared Job builder omitted a Stage snapshot checkout. Added a read-only Stage planner checkout at the exact BaseCommit, with worktree and writable envelope paths isolated by execution ID. Focused podjob session 49214 passed (2.120s).

The controller builder binds the deterministic Job identity, owner, amount, provider envelope, token, image and caps. It rejects missing reservation/protection, changed execution identity, already-bound Job identity and an endpoint reserve exceeding the durable receipt. Real API/Git root-admission session 59853 passed all five specs (23.322s), including the composed Job and negative contract checks; no Job was created. Extended the fixture to materialize the detached worktree through the actual Git helper and assert HEAD equals BaseCommit. Session 63104 passed all five API specs including the actual detached Git checkout (23.238s), then stopped at two lint findings: shared-builder complexity and a redundant cap conversion. Extracted the Stage environment helper and removed the conversion. Final pipeline 23054 exited 0: lint zero issues, all unit packages passed (controller 240.223s, podjob 60.596s, webhook 54.259s), and no-aggregate validation passed. Production dispatch, fresh Secret verification at admission, worker capacity, deletion/create fencing and output/Kind qualification remain unfinished.


### Reserved Stage cleanup shares admission exclusion (2026-09-14)

Baseline 24564 exited 1: deleting a reserved Stage proceeded despite another worker holding the Project admission Lease. Added AcquireForCleanup on the same Project UID Lease, retaining normal Acquire's active-Project restriction. Reserved Stage deletion now holds a renewable cleanup acquisition, re-reads the Stage and then uses existing cancellation, Pod draining, settlement and finalizer fences. No reservation remains a separate optimistic cleanup path that cannot authorize a Job.

Focused session 49554 exited 0: cleanup Lease test passed (6.657s), and both controller deletion tests/three subcases passed (5.343s). The Lease test covers active admission contention, normal admission refusal during Project deletion, successful cleanup after release and wrong-Project UID rejection. Added real API assertions that a deleting Project retains its Stage and zero spend while admission holds the Lease, then settles 250 cents after release. Combined verification 20879 exited 0: all four Stage execution API specs passed (16.833s), lint reported zero issues, all unit packages passed (controller 199.886s, Stage 12.899s, webhook 25.421s), and no-aggregate validation passed. Cooperative Lease checks cannot revoke accepted API writes; Job creation/start fencing, missing-Job recovery and full runtime qualification remain required. The adoption goal remains active.

Dispatch follow-up: use an initially suspended deterministic Job, bind its observed UID through the protected Stage execution before unsuspending, and use Job UID/resource-version checks for start/cancel. This is an implementation direction, not verified behavior. It must cover lost create/bind/start responses, absent or replaced Jobs, Lease expiry, and deletion interleavings; a cooperative Lease alone cannot prove those cases safe.


### Suspended Stage Job construction and one-time activation (2026-09-14)

Baseline API session 66751 exited 1: the constructed Stage Job had no suspension flag and could execute before its UID was recorded. The constructor now sets suspend=true. Added an activation helper that only patches an existing UID-bound Job after fresh accounting/identity checks and a mandatory caller authority check. The JSON Patch tests UID, resourceVersion and suspension; it cannot recreate a missing Job or touch a replacement. Initial compile 1674 exposed a Job-condition type mismatch, corrected. Focused 14481 passed the initial two tests/twelve subtests (6.046s), including lost responses before/after commit and deletion/replacement immediately before patch.

Additional baseline 40584 exited 1 because a started Job could be activated again after later suspension. Added a Job-UID-bound activation annotation in the same atomic patch. Recovery requires the marker and an unsuspended matching Job; re-suspended or unmarked active Jobs are refused. Extended the real API execution fixture to create a suspended Job, reject start before UID binding, persist the bound execution, activate under the Lease, recover without mutation, and delete the fixture Job before existing deletion settlement checks. No Pods or inference run in envtest. Focused 61490 passed three activation tests/thirteen subtests (9.899s). Its real API activation succeeded, but subsequent cleanup failed while changing a Job already pending orphan deletion to background deletion. Diagnostic 78981 confirmed the listed Job had a nonempty resourceVersion; local apiserver deletion code is consistent with the reported empty precondition when that finalizer-changing path immediately deletes. Cleanup now waits for an already-deleting Job, preserving UID/version guards, and the fixture requests background deletion initially. Added a regression asserting no repeated Delete and no settlement while Job finalizers retain it. Combined 10306 passed four focused tests/thirteen subtests (9.648s), all nine API specs (42.532s) and lint with zero issues. The full unit run failed in the existing rate-limit storm case at task_controller_test.go:516 when Reconcile returned etcdserver: request timed out; 378 of 379 executed Ginkgo specs passed, with 48 short-tier skips. Controller total was 352.586s; all other packages passed. The process was confirmed active before it exited and its test control plane subsequently stopped. A separate no-aggregate check passed. Isolated failed-case check 23630 passed (30.113s), which does not explain the earlier timeout. With no source or assertion changes, full rerun 49113 used GOFLAGS=-p=1 to serialize package execution and reduce test-environment contention. It exited 0: all unit packages passed (controller 267.043s, systemloop 33.176s, webhook 20.773s) and no-aggregate validation passed. The default-parallel etcd timeout remains recorded and is not claimed fixed. Production suspended creation/recovery, binding/authority composition, token expiry handling, completion and full adoption remain required.


### Suspended Stage Job creation and UID binding (2026-09-14)

Added the binding helper between reservation and activation. It validates the canonical current attempt and original protected Project, persists dispatch-start before creation, and binds only a directly observed suspended Job UID. Mandatory callbacks retain caller responsibility for actual input/Job/credential validation, renewable Lease, holds/capacity/bypass and endpoint creation admission. An existing Job is read before building or creating; a lost committed create response recovers without issuing another Job or rebuilding credentials. Missing bound Jobs, changed UIDs and replacements during validation fail closed. A late create racing Stage deletion stays suspended and cannot finish binding. Activation recovery is observational and does not acquire new admission authority.

Initial focused session 6118 passed (1.632s). Expanded session 15545 passed eight focused tests/twenty-six subtests (1.561s), including failures before/after dispatch receipt, create and binding writes; held/invalid creation; late deletion; missing/replaced bound Jobs; a replacement during validation; and already activated recovery. Real API session 2783 passed the root/execution label selection (14.203s), including an intentionally lost successful create response followed by original-UID binding and one-time activation under the Project Lease. The completion fixture now follows the actual dispatch timestamp. Envtest has no Job controller or running Pods. Pipeline 15545 exited 0: lint passed with zero issues, GOFLAGS=-p=1 make test passed all unit packages (controller 110.758s, systemloop 11.158s, webhook 7.931s), and no-aggregate validation passed. Package serialization preserves the test scope and timeout; the earlier default-parallel etcd timeout remains unresolved. See evidence/stage-job-binding.json for commands, results and file hashes. Production orchestration, actual credential/endpoint/capacity composition, completion/output recovery and full adoption remain unfinished.


### Existing Stage reservation headroom during dispatch checks (2026-09-14)

While tracing production dispatch composition, baseline 60976 reproduced a financial admission defect: stagePlanningHolds added another 250-cent estimate to the current attempt's already reserved 250 cents, incorrectly holding it under a 400-cent cap. The planning path now distinguishes prospective preparation from an admitted attempt. Existing reservations use bounded authoritative Job/Stage obligations, merged conservatively with in-memory reservations, and recheck headroom with no additional estimate. The read-only check retains original identity/protection, pending-usage/recovery gates and final Stage/Project version fences; bypass never waives invalid or saturated totals.

Focused controller session 84841 passed (1.613s). Initial twelve-case budget session 50037 passed (1.001s). Real API session 18371 passed the root/execution label selection (14.084s), exercising planner-input admission under the Lease with the existing 250-cent receipt under a 400-cent cap, then rejecting an additional 150-cent obligation. Pipeline 37240 exited 0: expanded sixteen-case budget checks passed (1.023s), lint reported zero issues, all serialized unit packages passed (budget 5.662s, controller 115.967s, podjob 19.975s, systemloop 11.326s, webhook 8.191s), and no-aggregate validation passed. The earlier default-parallel etcd timeout remains unresolved; serialization changes no assertions or timeout. Commands, results and file hashes are retained in evidence/stage-reserved-headroom.json. This closes the double-count defect needed by dispatch composition; production credentials, endpoint/capacity/bypass consumption, completion and full adoption remain unfinished.


### Retained Stage planner token validation (2026-09-15)

Baseline API session 1522 exited 1 (four of five root-admission specs passed): the constructed Stage token expired at the full Job deadline measured from construction, leaving no suspension/recovery allowance. Stage construction now adds a fixed five-minute activation window. Added credproxy.VerifyFor to authenticate existing tokens for a required remaining interval without renewal; ordinary Verify keeps its existing current-time semantics. Stage transport validation reconstructs the expected envelope from immutable input, verifies the retained token owner and validity through the full Job deadline, and requires matching literal subagent credentials. The decoder is bounded and rejects unknown/trailing data and ambiguous transport. Job construction calls this validator; production binding/activation callbacks must compose it with their remaining authority checks.

Session 64048 exited 0: cryptographic token tests passed (0.537s), and root/execution API specs passed (12.786s), including eleven transport mutations and repeated read-only validation. The validity cases include a token valid now but too short for execution, wrong-owner authentication, negative requested validity, expired and malformed tokens. The API mutations cover short validity, wrong owner, changed prompt/deadline, divergent/duplicate fallback values, indirect envelope, duplicate writer, unknown/trailing data and oversized transport. New validation errors and mutation assertions do not print token contents. Pipeline 17484 exited 0: lint reported zero issues, all serialized unit packages passed (controller 145.331s, credproxy 1.222s, systemloop 14.069s, webhook 11.350s), and no-aggregate validation passed. The earlier default-parallel etcd timeout remains unresolved. Commands, results and file hashes are retained in evidence/stage-job-token-validity.json. Production Secret/Pod/endpoint/capacity/bypass composition, expired suspended-attempt settlement, completion and runtime qualification remain unfinished. The adoption goal remains active.


### Stage planner credential Secret identity (2026-09-15)

Inspection found that the Job's legacy provider UID label represented one Secret while the proxy could load a signing Secret and multiple provider Secrets. Added a credential-aware factory and read-only validator that record the exact deduplicated Secret names, UIDs and resourceVersions without values. Fresh signing material must match manager authority; provider Secrets cannot override the signing key. Recovery verifies the snapshot and exact required proxy sources, then repeats Secret identity/version reads. It does not rewrite a retained Job or issue a new token on rotation.

Session 26962 exited 0: ten focused credential cases passed (2.663s), followed by root/execution API checks (15.418s). Cases cover unchanged identity, rotation, replacement, disappearance, signing mismatch, provider signing override, missing receipt, altered/optional sources and a change during validation. The real API/Git construction fixture now creates actual Secrets, calls the credential-aware factory and rejects the retained Job after a provider Secret update. No Job controller or Pods run. Pipeline 82804 exited 0: lint reported zero issues, all serialized unit packages passed (controller 147.329s, systemloop 16.446s, webhook 11.200s), and no-aggregate validation passed. The earlier default-parallel etcd timeout remains unresolved. Commands, results and file hashes are retained in evidence/stage-job-credential-refs.json. envFrom still resolves names at container startup, so later rotation/scheduling races require runtime binding or immutable credential materialization before production enablement. Full input/Pod/endpoint/capacity/bypass composition, completion and full adoption remain unfinished.


### Stage credential authority at proxy startup (2026-09-15)

Connected credential-content binding to both the Stage Job factory and the actual proxy entry point. The factory HMACs the effective route-key map, endpoint configuration, Stage UID and attempt ID using a distinct domain. It resolves ordered envFrom values and explicit credential fields, including named endpoint Secret-key references whose identities are added to the Job receipt. The proxy recomputes the binding from its loaded environment before certificate/server startup. Stage Jobs require a startup flag; missing markers cannot fall back to legacy startup. The admission validator also checks that flag and retained binding. No raw credentials are emitted in receipts or errors.

Initial session 26722 passed cryptographic binding cases (0.748s), actual startup subprocess cases (1.479s), and credential identity recovery (2.280s). Endpoint configuration was then included explicitly to bind the destination as well as key authority. Session 99784 exited 0: eleven binding cases (1.811s), five actual startup subprocess cases (1.171s), and root/execution API checks (21.068s). Matching and legacy startup pass the credential gate and intentionally stop at the next invalid-upstream configuration boundary; rotated keys, wrong attempt and missing required markers stop at the credential gate. Tests assert no credential material appears in output and never listen or call providers. Expanded controller session 92055 passed two tests/thirteen subtests (2.729s), including required-marker mutations and a named endpoint Secret whose changed content fails authority binding. Initial pipeline 66861 stopped at three startup line-length lint violations. Reformatted that wiring without behavior changes. Final pipeline 11528 exited 0: lint reported zero issues, all serialized unit packages passed (controller 162.374s, credproxy 1.193s, proxy startup 1.673s, systemloop 13.185s, webhook 9.101s), and no-aggregate validation passed. The earlier default-parallel etcd timeout remains unresolved. Commands, results and file hashes are retained in evidence/stage-runtime-credential-binding.json. Identical credential content from a later Secret incarnation is equivalent authority; no runtime UID proof is claimed. Deployed image/Kind qualification, full input/Pod/endpoint/capacity/bypass composition, completion and full adoption remain unfinished.


### Exact retained Stage Job specification (2026-09-15)

Baseline API session 1689 exited 1 (four of five root specs passed), reporting only field paths for 31 API-added fields. Made Stage execution defaults explicit and added exact spec reconstruction using the retained token. Generated selectors/Pod labels are normalized only after verifying their actual Job UID/name values; complete remaining typed spec, Pod metadata, Job labels/annotations and owner references are compared. Current credential authority and retained input/token checks run before comparison. There are no writes or token renewal. API session 64165 passed (18.609s).

Mutation session 88108 exposed a test fixture mistake: clearing an already-empty Resources field was a no-op. Replaced it with an added CPU limit. Session 45233 then passed the root/execution API selection (17.199s), including fifteen meaningful mutations and an assertion that validation does not modify the original Job. Mutations cover images, commands, raw Secret exposure, privilege, workspace writes, extra volumes, service accounts/token mounts, host networking, resources, startup args, Pod metadata, selectors, Job labels and ownership. No Pods or inference run. Pipeline 45233 exited 0: lint reported zero issues, all serialized unit packages passed (controller 159.401s, systemloop 17.316s, webhook 11.588s), and no-aggregate validation passed. The earlier default-parallel etcd timeout remains unresolved. Commands, results and file hashes are retained in evidence/stage-job-spec-validation.json. Comparison covers the typed Job template on the qualified API version, not later Pod admission or unknown future fields. Production dispatch composition, deployed image/Kind qualification, completion and full adoption remain unfinished.


### Durable one-shot Stage bypass claim (2026-09-15)

Baseline 99827 reproduced loss of one-shot budget authority on attempted recovery after consumption. Added an atomic Project annotation transition that consumes the one-shot marker and binds the grant to exact Project/Stage/execution identities. Stage planning and reserved-headroom checks recognize only the matching active unsettled reserved attempt. Claim creation requires protected current state, recovered accounting, no pending usage and mandatory caller admission checks under the Lease. Lost write responses escape; explicit retries recognize the committed claim without consuming a new operator grant. A different existing claim is never overwritten. Automatic claim-slot release/turnover with settlement remains required before full production dispatch composition.

Focused controller session 80845 passed (2.428s). Budget session 9059 passed the two claim interruption subtests plus the sixteen reserved-headroom cases (1.765s), including identity isolation and preservation of a newly issued grant. Added a further assertion that a sibling claim cannot replace the prior claim or consume the new annotation; full-suite validation includes it. Real API session 71498 passed root/execution checks (16.284s), including claim consumption under the Project Lease, subsequent planner-input admission over the cap using the retained claim, and mutation-free recovery. Pipeline 71498 exited 0: lint reported zero issues, all serialized unit packages passed (budget 5.333s, controller 109.276s, podjob 18.800s, systemloop 10.748s, webhook 7.882s), and no-aggregate validation passed. The earlier default-parallel etcd timeout remains unresolved. Commands, results and file hashes are retained in evidence/stage-budget-bypass-claim.json. Claiming is not Job creation/activation, and it does not waive recovery, protection or nonfinancial holds. Production integration, release/turnover, completion, runtime qualification and full adoption remain unfinished.


### Settled Stage bypass release and turnover (2026-09-15)

Baseline 91210 failed both reserved deletion cases: settlement removed the Stage while its bypass claim remained on the Project. Added exact-identity release after settlement and before accounting-finalizer removal. It requires terminal Settled state, positive reservation, original protected Project/Stage and no pending usage, then fences Stage version and patches Project annotations optimistically. It preserves another claim and new operator grants. Claim admission can use a bounded owner scan to retire a prior settled claim before taking a new grant, but does not infer settlement from missing/replaced owners or overwrite active claims. It rechecks that the new one-shot annotation still exists after release.

Session 48456 passed focused deletion (1.547s) and existing claim tests (0.876s). Session 84446 passed claim/release tests (1.124s), including lost release responses, incomplete settlement/protection, pending usage and concurrent Stage/Project changes. Added a turnover race asserting that operator revocation does not fabricate a new grant; the full suite includes it. Real API session 38358 passed root/execution checks (13.944s), verifying claim removal after deletion settlement while a newly issued one-shot annotation survives. Initial pipeline 38358 stopped on release complexity (32) and a repeated terminal-state string. Extracted settlement validation and reused terminal-state constants without behavior changes. Final pipeline 36431 exited 0: lint reported zero issues, all serialized unit packages passed (budget 6.345s, controller 131.580s, podjob 19.728s, systemloop 11.734s, webhook 8.607s), and no-aggregate validation passed. The earlier default-parallel etcd timeout remains unresolved. Commands, results and file hashes are retained in evidence/stage-budget-bypass-release.json. Sequential turnover is supported; concurrent claimed attempts, nondeletion completion integration, full dispatch composition and runtime qualification remain unfinished. The adoption goal remains active.


### Retained endpoint slot validation (2026-09-15)

Inspection found that endpoint admission only supported new-slot creation. Extracted shared named-endpoint checks and added read-only retained-Job validation for the upcoming Stage dispatcher. An existing suspended Job already occupies its slot, so recovery accepts active count equal to maximum while creation still requires free capacity. Validation fences UID/resourceVersion and nonterminal/nondeleting state before and after current credential, capacity and financial checks. It never prepares scoped grants or writes Jobs. Shared admission now rejects label/profile mismatch, incomplete or oversized Job scans (4,096 maximum), and overflowing obligation accumulation.

Focused session 86789 exited 0 (1.291s): capacity/restart, readiness and ten retained-Job cases passed. Added truncated/oversized scan cases before full validation. Pipeline 60621 exited 0: lint reported zero issues, all serialized unit packages passed (controller 114.247s, podjob 18.951s, systemloop 12.452s, webhook 8.746s), and no-aggregate validation passed. Tests include retained/full/overfull slots, stale version, replacement, terminal state, missing credential, mismatched profile, recovery gating and mutation during validation; the supplied Job remains unchanged. The earlier default-parallel etcd timeout remains unresolved. Evidence and hashes are in evidence/stage-endpoint-recovery.json. This completes one dispatch-composition dependency; Stage consumed-bypass integration at the endpoint boundary, workspace identity, composed dispatch, completion and runtime qualification remain unfinished. Normal Stage dispatch stays gated and the adoption goal remains active.


### Composed Stage planner dispatch (2026-09-15)

Connected the existing admission and Job helpers under one renewable Project Lease. The entry point reads current attempt identity, recovers/adopts reservation, claims a new one-shot grant only before dispatch starts, reads an existing Job before building credentials, creates through endpoint admission, binds the observed UID and activates once. Extracted retained-input verification from reservation admission for shared use; it still verifies actual Git input and fresh ancestry/policy/evidence/holds/capacity/headroom. Added current PVC readiness before new reservation/bypass admission and a PVC UID annotation validated by exact Job reconstruction. Activated recovery remains observational and does not rebuild credentials.

Real API/Git session 81854 passed root/execution checks (16.558s), including a lost successful composed Job-create response, same-UID recovery and observation with signing material unavailable. Expanded session 26946 passed those API checks (15.441s), now consuming the one-shot grant inside composition and proving an unavailable PVC holds activation while preserving the single suspended Job. The final PVC-readiness check before reservation/bypass admission was added before lint/full-suite compilation and is covered by that full suite. Pipeline 26946 exited 0: lint reported zero issues, all serialized unit packages passed (controller 110.772s, systemloop 12.497s, webhook 8.913s; podjob cached), and no-aggregate validation passed. The earlier default-parallel etcd timeout remains unresolved. Evidence and file hashes are in evidence/stage-dispatch-composition.json. This is API-level dispatch composition, with no Job controller, Pods or inference. Workspace mount races, named-endpoint consumed-bypass/full-provider qualification, completion/output recovery and runtime qualification remain unfinished. Normal Stage reconciliation stays preparation-only and the full adoption goal remains active.


### Missing unbound Job cannot recreate an attempt (2026-09-15)

Completion inspection found a contradiction with the existing API/schema contract: the binder recreated a missing deterministic Job after `dispatchStartedAt` if no UID had been acknowledged. Baseline 94579 exited 1, reproducing three unsafe paths: lost intent response after commit, failed create before commit with retained intent, and a created Job removed before UID binding. The binder now rejects missing Jobs whenever either dispatch-start evidence or a bound UID exists, before construction or credential generation. Explicit retries preserve the receipt. Existing suspended Jobs still recover from lost successful create responses.

Session 74786 passed all focused binder tests (1.691s), then exited 0 for `make lint-fix && GOFLAGS=-p=1 make test && make verify-no-aggregates`: zero lint issues, all unit packages passed (controller 114.579s, systemloop 11.714s, webhook 8.884s; podjob cached), and no-aggregate validation passed. The full controller suite includes composed API recovery of the original retained Job. Evidence and hashes are in evidence/stage-missing-job-no-recreate.json. This restores the specified conservative recovery boundary; missing-attempt terminal settlement, successful output recovery, normal dispatch enablement and runtime qualification remain unfinished. The earlier default-parallel etcd timeout remains unresolved and full adoption remains active.


### Missing Stage planner Job recovery and settlement (2026-09-15)

Added normal reconciliation recovery before current containing-plan/dispatch holds. A reserved started attempt without an output whose deterministic Job is absent is checked under the Project cleanup Lease. Recovery repeats direct absence and bounded Pod scans, rejects live or ambiguous matching Pods, fences protected Stage identity/version, persists Unknown, finishes pending accounting, conservatively rolls up usage, releases the exact bypass claim, then releases the in-memory reservation. The Stage and terminal attempt remain inspectable. Existing Jobs are left to their separate completion path.

Real API/Git session 30579 passed root/execution tests (17.225s): after composed dispatch and original Job deletion, repeated recovery retained Unknown/Settled, charged 250 cents exactly once, cleared the claim and released the reservation. Focused session 42061 passed seven scenarios (1.509s). Added lost terminal-response recovery, then session 75053 passed eight scenarios (2.145s). The final full suite also exercises the bound missing-Job case through normal Reconcile without a Git workspace. Live Pods, mismatched owner UIDs, existing Jobs and unstarted attempts do not release obligations.

Initial pipeline 6545 stopped at cyclomatic complexity 31. Extracted terminal timestamp construction; lint in 75053 reported zero issues. That pipeline then exited 2 because the controller test linker ran out of disk space; other packages passed. Inspection found a 51 GB Go build cache and 255 MB available. Cleared only the reproducible build cache with `go clean -cache`, restoring about 52 GB free. Final pipeline 42482 exited 0 after a cold rebuild: all serialized unit packages passed (budget 5.610s, controller 123.756s, podjob 18.569s, systemloop 10.411s, webhook 7.666s), and no-aggregate validation passed. Source/local configuration were preserved. The earlier default-parallel etcd timeout remains unresolved. Evidence and hashes are in evidence/stage-missing-job-recovery.json. Successful output capture, existing terminal Job recovery, explicit retry progression and runtime qualification remain unfinished. Normal new dispatch stays gated; Unknown is not Stage success. The adoption goal remains active.


### Durable Stage terminal output artifacts (2026-09-15)

Added a terminal-envelope Git writer and verified reader/recovery APIs. Canonical output bytes are retained under one direct Stage/attempt reference in a detached commit parented to the immutable input commit. Checks bind owner/attempt/completion time, bounded size and nonnegative/nonoverflowing usage. Required caller authority checks surround persistence. Changed same-attempt output or usage cannot replace the original; recovery discovers retained output after a lost status write without Pod/Job data. This records evidence, not plan admission. Extracted a private bounded blob reader while preserving the existing public manifest limits.

Initial session 74705 failed a direct in-memory equality assertion after reopening JSON. Diagnostic session 60288 identified only StageProposal raw-JSON formatting; assertions now compare canonical bytes, preserving content and usage checks. Focused session 92263 passed receipt retention/recovery and ten invalid-input cases (0.920s), including identity/time/usage/size/lineage/digest/authority changes. The same pipeline exited 0: lint reported zero issues, all serialized unit packages passed (controller 116.942s, stage 2.141s, systemloop 10.589s, webhook 7.212s), and no-aggregate validation passed. Evidence and hashes are in evidence/stage-planner-output-artifacts.json. Terminal Job observation, status publication, settlement from retained output, semantic proposal validation and runtime qualification remain unfinished. The earlier default-parallel etcd timeout remains unresolved and full adoption remains active.


### Retained Stage output publication and settlement (2026-09-15)

Connected saved-output recovery before missing-Job fallback in normal Stage reconciliation. A bound attempt now requires its repository to establish receipt absence; unavailable/corrupt storage cannot imply Unknown usage. Added an explicit initial-reference-absence sentinel so errors after finding a receipt cannot be mistaken for no saved result. Under the cleanup Lease, recovery validates original terminal/absent Job and stopped matching Pods, fences protected Stage identity/version, publishes output and terminal execution state, completes pending usage and settles saved usage before releasing bypass and reservation. Completed execution does not publish a plan or imply Stage correctness.

Session 49479 passed root/execution API checks (16.414s) and missing-Job unit cases (1.456s). Expanded API session 45643 passed (16.211s): a synthetic saved receipt cannot settle an active Job; after the original Job is marked terminal, a lost successful Stage status response leaves output published/unsettled; deleting the Job and repeating normal reconciliation settles exactly 37 cents, with zero Unknown charges, no pending usage, no bypass claim, no reservation and no accepted plan. The fixture supplies output directly rather than running inference. Updated the prior no-workspace normal-recovery test: an unavailable repository now correctly holds a bound attempt before unknown fallback; the direct missing-Job unit cases remain covered.

Pipeline 45643 exited 0: lint reported zero issues, all serialized unit packages passed (controller 118.351s, stage 2.245s, systemloop 10.301s, webhook 7.286s), and no-aggregate validation passed. Evidence and file hashes are in evidence/stage-output-recovery.json. Actual runtime transport capture, full proposal validation/materialization and isolated runtime qualification remain unfinished. New Stage dispatch stays gated, the earlier default-parallel etcd timeout remains unresolved, and full adoption remains active.


### Python Stage terminal output identity (2026-09-15)

Runtime inspection found that the Stage result handler omitted taskUID, attemptID and completedAt, so its actual full output could not satisfy the retained receipt contract. Baseline 76779 reproduced missing taskUID for successful and invalid-proposal results (two failures, 2.46s). Added optional full-envelope writer fields and a Stage-specific identity mapping using the parsed owner, raw attemptID and UTC completion time. Passed parsed input context through success, emission failures and main's post-parse generic failure paths. Stage generic failures now default to explicit tool_failure; non-Stage mappings remain empty, and pre-model absent usage remains absent.

Initial focused run 9426 exposed incorrect access to a nonexistent EnvelopeIn.attempt_id attribute; corrected it to the existing raw input field. Full sandbox run 64880 passed 582 tests; two deterministic SDK tests failed only because localhost socket binding was prohibited. Added explicit exhausted-emission and tool-failure identity tests. Final full Python session 43362, with localhost access, exited 0: 586 tests passed in 45.62s. Tests cover actual entrypoint success/rejection/exceptions, timestamp and identity binding, preserved usage and existing legacy/golden contracts without inference or Pods. No Go files changed in this step. Evidence and hashes are in evidence/stage-runtime-output-identity.json. Bounded runtime output capture, missing/invalid-output fallback, proposal materialization and isolated runtime qualification remain unfinished. Full adoption remains active.


### Bounded runtime output capture (2026-09-15)

Connected attempt-specific full-file capture before saved-output settlement. A rooted filesystem reader validates identity path components, rejects symlink directories/files and nonregular/oversized files, bounds the read, checks inode/size/time stability and requires explicit transport/usage fields. Capture holds the Project cleanup Lease, fences Stage state, verifies the original Job/Pods stopped, checks named-endpoint usage against retained input, commits the output to Git and uses the shared publication/settlement path. Missing runtime paths can reach missing-Job fallback; invalid or unavailable reads hold. Added owned Job watches.

Focused session 87706 passed nine reader cases (1.041s): valid output, wrong attempt, missing usage, null cost, oversize, file/directory symlinks, traversal and cancellation. API session 16001 passed root/execution tests (16.424s). The fixture now writes a synthetic actual-path out.json instead of directly invoking the Git writer, refuses capture while active, marks the Job terminal, loses the status response, removes both file and Job and recovers captured usage once. Initial pipeline 29439 stopped on two unchecked Close calls and complexity 31. Preserved Close errors and extracted path validation. Final pipeline 34672 exited 0: lint reported zero issues, all serialized unit packages passed (controller 109.538s, stage 2.239s, systemloop 10.064s, webhook 7.590s), and no-aggregate validation passed. Evidence and hashes are in evidence/stage-runtime-output-capture.json. Retained terminal Jobs with absent/malformed output still need conservative fallback, proposal materialization and isolated container/runtime qualification remain unfinished. Full adoption remains active; the earlier default-parallel etcd timeout remains unresolved.


### Conservative terminal-output fallback (2026-09-15)

Distinguished readable invalid runtime data from filesystem access/identity failures. Missing or invalid full output now produces a conservative failure receipt after revalidating the original terminal Job and stopped Pods. Usage comes from the original Job reservation/profile with CostUnknown true; invalid terminal reasons and mismatched endpoint usage also use fallback. Unsafe paths, changed files and unavailable API/filesystem reads remain holds. A missing Job still takes its separate Unknown execution path. Fallback uses the same immutable Git receipt, publication and settlement protocol as valid output.

Session 81498 exited 0: expanded root/execution API cases passed (24.160s) and reader classification tests passed (0.901s). Three composed cases now cover valid output (37 cents), missing output (250 cents/unknown cost) and invalid output (250 cents/unknown cost), each with lost terminal-status response, later file/Job removal and repeated normal reconciliation. No plan is accepted. Pipeline 88645 exited 0: lint reported zero issues, all serialized unit packages passed (controller 119.386s, stage 2.289s, systemloop 10.336s, webhook 7.851s), and no-aggregate validation passed. Evidence and hashes are in evidence/stage-terminal-output-fallback.json. These are deterministic file/API fixtures with no running Pods. Proposal materialization, isolated runtime qualification and a separate audit of a Job appearing after an interrupted Unknown terminal write remain required. The earlier default-parallel etcd timeout remains unresolved and full adoption remains active.


### Late Job after interrupted Unknown publication (2026-09-15)

Observed that an unsettled Unknown receipt re-entered output capture, while missing-Job recovery skipped any newly visible Job. Preserved immutable Unknown receipts by skipping capture regardless of settlement and allowing recovery to validate an original terminal Job under the cleanup Lease. Active or replacement Jobs hold. Newly uncertain running attempts still require absence before Unknown publication; unbound attempts cannot infer a later UID.

Focused session 91867 exited 1 with all three added late-Job cases reproducing the output-capture error. After the fix, session 38118 exited 0 (1.572s), covering eleven missing-Job scenarios. The added cases interrupt terminal status after commit, introduce terminal/active/replacement Jobs, invoke normal reconciliation, preserve Unknown/output absence/finish time, and verify conservative once-only settlement or retained obligations. These are fake-client tests. Pipeline 6675 exited 0: lint zero issues, serialized unit suite passed (controller 117.639s, systemloop 10.328s, webhook 8.066s), and no-aggregate validation passed. Evidence: evidence/stage-late-job-unknown-recovery.json. Deployed runtime qualification, proposal materialization and full adoption remain unfinished. The earlier default-parallel etcd timeout remains unresolved.


### Recoverable planner plan publication (2026-09-15)

Added PlannerPlanStore to publish a validated artifact binding onto Stage spec.plan for a completed, settled producer and exact target revision. Fixed artifact paths, shared commit and producer identities are checked. The mandatory validator retains responsibility for actual output/input/artifact provenance, complete semantic validation, policy/ancestry and Project Lease ownership. Direct reads and an optimistic patch reject stale/concurrent changes; lost-response retries recognize identical bindings without another patch. Existing revisions cannot be rewritten or rewound. Approval, pending/admitted revision and other status fields are preserved.

Focused session 31435 exited 0 (1.213s), with ten scenarios: publish, lost response, unsettled, failed, wrong producer, wrong revision, stale, changed during validation, validation rejected and revision rewrite. These are storage tests with real Git plan/manifest artifacts and a fake Kubernetes client; the synthetic output reference does not prove full output provenance. Pipeline 75629 exited 0: lint zero issues, full serialized unit suite passed (controller 120.678s, stage 2.508s, systemloop 10.713s, webhook 6.978s), no-aggregate validation passed. Evidence: evidence/stage-planner-plan-publication.json.

Next required composition is retained successful output through the complete proposal validator, artifact writer and this publication transition, followed by pending revision and child materialization. Normal controller output recovery currently returns after accounting, so it must explicitly advance that path. This transition alone does not enable Stage runtime or complete adoption. Earlier default-parallel etcd timeout remains unresolved.


### Retained execution to plan composition (2026-09-15)

Added PlannerPlanPublication to compose real retained planner input/output with deterministic artifact persistence and PlannerPlanStore. It checks canonical execution identity, retained input path/owner/revision, authored scope consistency, Stage/Project versions and limits. Artifacts use retained base commit and policy. Explicit lost-response retries recompute and recognize the same binding without another patch. Current authorization and complete semantic/graph validation remain mandatory caller responsibilities; the coordinator is not yet wired into normal reconciliation.

Initial focused session 39217 failed because the fake client's status update replaced the fixture execution pointer; correcting that pointer made session 22112 pass (1.027s). Six cases cover successful publication, lost response, changed goal, invalid output hash (case named missing output), rejected proposal and lost authority. All use actual Git input/output/plan/manifest objects and a fake Kubernetes client. Pipeline 60413 stopped at lint on one capitalized error string. Corrected it; final pipeline 89279 exited 0: lint zero issues, full serialized unit suite passed (controller 117.357s, stage 2.766s, systemloop 11.106s, webhook 7.297s), no-aggregate validation passed. Evidence: evidence/stage-planner-publication-composition.json.

Next work remains complete whole-batch validation against current policy, capabilities and Project graph, then controller composition and child materialization. The new coordinator's callbacks in these tests are fixtures, not that production validator. Stage runtime and full adoption remain unfinished. Earlier default-parallel etcd timeout remains unresolved.


### Pre-publication planner graph preview (2026-09-15)

Added ValidatePlannerProposalGraph to validate a complete decoded proposal against an authoritative Project inventory before parent plan publication. It overlays the prospective parent revision only in a private copy, builds normalized pending child shapes, rejects unexpected current-revision children, and applies the existing Project-wide graph/barrier and structural-limit checks. Parent currentness/version/spec are verified and revision rewrites rejected. Shared plannerArtifactPlan keeps preview and persisted normalized manifest digests identical. Neither hypothetical pending state nor child UIDs are persisted or returned.

The first artifact regression build exposed a missing local error declaration after extraction; corrected it. Focused session 56674 passed initial cases plus artifact regression (0.986s). Expanded session 79076 passed nine graph cases plus artifact regression (0.993s): Tasks, nested Stages, self dependency, ancestor acceptance, missing target, stale parent, fanout, depth and unexpected child. Tests assert inventory and parent remain unchanged. Pipeline 59712 exited 0: lint zero issues, full serialized unit suite passed (controller 128.220s, stage 2.552s, systemloop 10.684s, webhook 7.555s), no-aggregate validation passed. Evidence: evidence/stage-planner-graph-preview.json.

Policy/capability validity, actual evidence, approval, active capacity and rescope authorization remain caller responsibilities. Production validator/controller composition and child materialization are still required. This is a read-only graph validator, not admission or runtime enablement. Full adoption remains active; earlier default-parallel etcd timeout remains unresolved.


### Proposal evidence source/content verification (2026-09-15)

Added controller validation of references from parent acceptance/no-work, child Stage context, and supplied child-plan artifact/manifest/acceptance/no-work fields. References are deduplicated and verified with the existing planner-context source and Git-content rules, extracted into a shared helper. Project sources must match the initialized base without an execution ID. Stage sources must match a current published binding and pass existing admitted-plan verification. This establishes bound source and bytes, not acceptance/no-work truth or supplied-plan semantics.

Focused session 71044 exited 0 (6.548s): one Ginkgo case executes all 35 combinations of seven reference locations and valid/hash/commit/source/execution mutations against a real Git fixture. Positive Project-base sources and rejection paths are covered; positive published-Stage source composition is not newly qualified by this case. Pipeline 11682 exited 0: lint zero issues, full serialized unit suite passed (controller 120.610s, systemloop 10.246s, webhook 7.890s), no-aggregate validation passed. Evidence: evidence/stage-proposal-evidence.json. Capability/semantic checks and normal controller publication composition remain required, as do child materialization and runtime qualification. Full adoption remains active; earlier default-parallel etcd timeout remains unresolved.


### Embedded Stage proposal policy constraints (2026-09-15)

Added ValidatePolicy and proposal concurrency validation to Stage proposal decoding, before semantic callbacks. Embedded specs now receive the API-declared enum, numeric/duration, text and collection checks before artifact persistence. Validation does not default or mutate leaves; explicit false, zero budgets/repairs, empty arrays and an empty planning prompt remain meaningful overrides. Unicode lengths follow code-point constraints. This is legal-value validation; installed capabilities and candidate rails remain separate runtime requirements.

Focused session 85370 exited 0 (0.962s), covering 22 policy/concurrency scenarios including valid inheritance and explicit disables. Invalid values return no batch and never reach the semantic callback; valid values round-trip unchanged. Pipeline 24585 exited 0: lint zero issues, full serialized unit suite passed (controller 121.861s, stage 2.713s, systemloop 10.253s, webhook 7.106s), no-aggregate validation passed. Evidence: evidence/stage-proposal-policy-validation.json. Complete runtime capability validation, controller publication composition, materialization and deployed-runtime qualification remain unfinished. Full adoption stays active; earlier default-parallel etcd timeout remains unresolved.


### Embedded Task proposal settings (2026-09-15)

Task proposal decoding now validates nonnegative caps/counters, dev and verification enums, direct/per-sibling provider enums, tidepool minimum width, override count, reduce strategy and thresholds before semantic callbacks. Optional scalar zero values retain the existing Task API omission/default behavior; maxIterations zero remains explicit. No configured shape ceiling or runtime support is invented. The existing Stage restriction to task-rung tidepools remains.

Initial compilation exposed incorrect pointer assumptions for existing value-typed Dev/Verification fields; corrected them. Focused session 9075 exited 0 (0.861s), covering 18 scenarios; invalid values cannot reach semantic admission and valid defaults/group settings round-trip unchanged. Pipeline 1101 exited 0: lint zero issues, full serialized unit suite passed (controller 116.755s, stage 2.691s, systemloop 10.117s, webhook 7.185s), no-aggregate validation passed. Evidence: evidence/stage-task-proposal-validation.json. Configured capability/shape rails, production controller composition, Task/group materialization and runtime qualification remain required. Full adoption remains active; earlier default-parallel etcd timeout remains unresolved.


### Task proposal provider and shape configuration (2026-09-15)

Added controller checks using the existing Task provider resolver and tidepool rail resolver for proposed Tasks and sibling overrides. Provider identity/model/endpoint consistency now shares ValidateProvider with planner-input validation. Explicit-model checks and configured Project/task-level width precedence are retained; over-limit shapes are rejected without mutation or clamping. These checks do not reserve endpoint slots, verify credentials, enforce aggregate capacity, expand groups or prove Stage Task runtime support.

Focused session 41466 exited 0 (1.504s), with nine configuration scenarios covering inheritance, explicit overrides, missing model, invalid direct/sibling vendors, default width rejection, raised Project width and task-level precedence. Pipeline 17535 exited 0: lint zero issues, full serialized unit suite passed (controller 117.094s, stage 2.537s, systemloop 10.919s, webhook 7.260s), no-aggregate validation passed. Evidence: evidence/stage-proposal-configuration.json. Normal controller publication composition, complete runtime checks, materialization and deployed qualification remain unfinished. Full adoption remains active; earlier default-parallel etcd timeout remains unresolved.


### Controller publication after output recovery (verified 2026-09-22)

Normal Stage reconciliation now follows successful retained-output recovery and settlement with proposed-plan publication under a fresh Project admission Lease. Publication rechecks containing admission, ancestry/holds, resolved policy and immutable inputs, Project graph, evidence sources and Task configuration. Proposal checks repeat before retention and the plan patch. Failed or Unknown execution does not publish a plan. Publication creates neither children nor an admission seal, approval or accepted outcome.

Focused API/Git session 91241 passed initial composition (23.062s). Session 6735 passed lost plan-response recovery (25.571s). Expanded session 55182 passed (25.610s): invalid current Task configuration holds plan publication while usage settles, repair allows publication, a lost committed patch response is exposed, and repeated reconciliation preserves the plan with one patch and one usage charge. Missing/invalid-output fallback remains Failed and planless. Fixtures now carry a real Stage proposal and a Task provider configuration. Production Stage admission remains disabled; these fixtures do not prove deployed-webhook/runtime readiness.

Resumed and observed the existing full-validation session 24260 through its terminal exit 0; did not restart it. Lint zero issues, full serialized unit suite passed (controller 122.883s, systemloop 10.604s, webhook 7.666s; Stage package cached), no-aggregate check passed. Inspected the current reconciliation hook and publisher and ran git diff --check successfully. Evidence: evidence/stage-controller-plan-publication.json.

Next runtime work is pending revision and child materialization with exact manifest/UID sealing, including supplied child-plan semantics, group expansion and configured aggregate capacity, credentials and qualified execution capabilities. Acceptance and production enablement remain separate required work. Full adoption remains active; the earlier default-parallel etcd timeout remains unresolved.


### Pending Stage revision intent (2026-09-22)

Added RevisionIntentStore and connected it immediately after proposed-plan publication under the same Project admission Lease. The record pins plan revision/digest, artifact, manifest/hash, child mode and effective policy digest. It requires current validation and direct read/version fences, writes status and verifies read-back. Identical lost-response retries avoid another status write. A different pending/admitted record is not silently replaced; explicit recovery/rescope remains required. No seal or admission timestamp is minted and no children are created.

Focused session 10284 exited 0: six storage scenarios passed (1.391s), including lost response, concurrent update, rejection, unfinished intent and stale input; the expanded root/execution API/Git suite passed (32.793s), asserting normal reconciliation records the exact pending manifest while admission remains absent. Pipeline 31147 exited 0: lint zero issues, full serialized unit suite passed (controller 143.771s, podjob 20.236s, stage 3.006s, systemloop 11.240s, webhook 7.722s), no-aggregate validation passed. Evidence: evidence/stage-revision-intent.json.

Next work is recoverable child materialization and exact UID sealing from this intent, including supplied-plan semantics, group expansion, capacity and qualified runtime behavior. Approval/acceptance and production enablement remain separate required work. Full adoption remains active; earlier default-parallel etcd timeout remains unresolved.


### Reading pinned pending child batches (2026-09-22)

Added ReadPendingPlanChildren to reconstruct a complete dependency-free child batch from the exact unsealed pending record and Git plan/manifest. It verifies policy and content digests, required approval, matching artifact commits and explicit empty/no-work consistency. Task prompts are read from that commit with regular-file, size, UTF-8 and cancellation checks. No child writes or partial batches are returned, and the parent is unchanged. The reader remains separate from materialization authority and is not yet called by normal reconciliation.

Initial focused session 88134 failed on a synthetic prompt artifact reference missing source identity. Removed that unnecessary reference and directly validated bounded committed prompt blobs. Session 18423 exited 0 (1.076s), with seven cases: valid reconstruction, policy change, manifest hash, plan digest, required approval, sealed-binding mismatch and cancellation. Pipeline 92488 exited 0: lint zero issues, full serialized unit suite passed (controller 142.241s, stage 3.464s, systemloop 11.095s, webhook 8.133s), no-aggregate validation passed. Evidence: evidence/stage-pending-plan-reader.json. Additional prompt corruption/mode boundary cases and complete Stage/no-work materialization qualification remain required. Full child-write/seal composition, capability/capacity checks and production qualification remain unfinished. Full adoption stays active; earlier default-parallel etcd timeout remains unresolved.


### Recoverable pending child creation (2026-09-22)

Connected ReadPendingPlanChildren to PendingBatchMaterializer after pending-intent recording under the same Project admission Lease. Current parent identity/version, approval, containing admission, inputs, policy, proposal graph/evidence and Task configuration are rechecked during creation and finalization. Exact committed children are recovered after lost responses. The parent stays unsealed and no child execution is authorized. Supplied child plans and tidepool groups hold before creation pending their required admission implementations. Added Task cleanup to the root fixture and child-create fault injection to its real API/Git reconciliation path.

The prior session 28646 was no longer available and its truncated result could not be recovered. Session 95762 reproduced a failure: the production Task webhook correctly rejected Stage Task creation while disabled. The fixture now applies the suite's existing schema-only label to generated Tasks; no production gate was changed. Focused session 4397 passed (35.440s), including lost committed child-create response, recovery without another create, unsealed parent and unchanged once-only accounting. This controller composition covers one Task; multi-child dependency interruption and nested Stage qualification remain required.

Pipeline 89835 exited 0: lint zero issues, generated manifests/DeepCopy, formatting and vet passed; the full serialized unit suite passed (controller 139.246s, Stage cached, systemloop 11.690s, webhook 7.897s), and no-aggregate validation passed. git diff --check passed. Evidence: evidence/stage-child-materialization.json. Admission sealing, supplied-plan semantics, group expansion, aggregate capacity, runtime capability/credentials, acceptance and production qualification remain unfinished. Full adoption remains active; the earlier default-parallel etcd timeout remains unresolved.


### Multi-Task dependency recovery (2026-09-22)

Expanded the controller API/Git fixture to two Tasks with a sibling execution dependency. It retains lost committed plan and child-create responses, adds a lost committed dependency-update response, and resumes normal reconciliation twice. Assertions verify both original child UIDs, the sibling dependency target UID/kind and parent plan revision, exactly two creates, one dependency update, once-only usage settlement and an unsealed parent. Added Task update to the Stage controller RBAC marker because finalization uses Update.

Focused session 44091 failed because the added fixture Task omitted required file declarations; corrected the fixture without weakening validation. Session 19536 passed (33.910s). Pipeline 21988 exited 0: lint zero issues, generation/formatting/vet passed, full serialized unit suite passed (controller 140.599s, Stage cached, systemloop 12.034s, webhook 8.369s), no-aggregate validation passed. git diff --check passed. Evidence: evidence/stage-dependency-recovery.json.

This qualifies dependency storage recovery using the existing schema-only fixture bypass, not deployed admission or execution ordering. Nested Stage composition, further fault cases, supplied plans, group expansion, capacity/capability checks, sealing, acceptance and production runtime remain unfinished. Full adoption stays active; earlier default-parallel etcd timeout remains unresolved.


### Project current-revision capacity enforcement (2026-09-22)

Inspection before seal integration found maxActiveStages/maxActiveTasks were resolved but not enforced. Added capacity validation to the complete proposed graph overlay and empty/no-work planner preview. Current members and missing proposed children count once; partial/recovered batches do not consume duplicate slots, containing Stages count, and superseded historical membership is excluded. Existing publication/materialization validators repeat this check under the Project Lease. Current membership retains capacity until a verified terminal disposition protocol exists; planner completion, failure conditions and deletion requests are not capacity release.

Focused session 11373 passed (1.341s): at-limit, over-limit, historical membership, recovered-batch and lowered-limit cases, plus nested Stage parent counting at limits one and two; existing graph cases also passed. The controller fixture now sets exact limits of one Stage and two Tasks. API/Git session 79542 passed (38.608s), preserving lost-response recovery at full configured capacity. Pipeline 78850 exited 0: lint zero issues, generation/formatting/vet passed, full serialized unit suite passed (controller 135.777s, Stage 3.438s, systemloop 10.984s, webhook 8.285s), no-aggregate validation passed. git diff --check passed. Evidence: evidence/stage-capacity.json.

This closes current-revision admission counting, not the complete lifecycle. Terminal slot reclamation, expanded group/auxiliary accounting, runtime capabilities, supplied plans, sealing, acceptance and production qualification remain unfinished. Production admission stays disabled; API tests use the explicit schema-only bypass. Full adoption remains active; earlier default-parallel etcd timeout remains unresolved.


### Nested Stage recovery and planning hold (2026-09-22)

Expanded normal reconciliation API/Git coverage to a parent manifest with two unplanned child Stages. Their planning and execution dependencies resolve to the original sibling UID, first plan revision, and distinct plan/accepted evidence requirements. Generalized the fixture's child-create and dependency-update response loss injection to Stage children. At the exact three-Stage capacity limit, retries retain both UIDs, perform one dependency update and preserve once-only accounting. Reconciling the pending children leaves containing admission false, no planner execution, and no additional Job before parent sealing.

Focused session 44562 passed (45.578s). Pipeline 56624 exited 0: lint zero issues, generated files/formatting/vet passed, full serialized unit suite passed (controller 140.618s, Stage cached, systemloop 11.985s, webhook 12.520s), no-aggregate validation passed. git diff --check passed. Evidence: evidence/stage-nested-materialization.json.

This proves unplanned nested-child composition and pre-admission planning holds with the existing schema-only webhook bypass. It does not prove dependency execution, supplied child plans, accepted outcomes or production admission. Runtime integration, final sealing, group expansion and lifecycle qualification remain unfinished. Full adoption stays active; earlier default-parallel etcd timeout remains unresolved.


### Planner dispatch routed through reconciliation (2026-09-22)

Connected requested/live attempts in normal Stage reconciliation to the existing guarded dispatch coordinator behind PlannerDispatchEnabled. The production manager leaves this runtime gate false and now supplies its configured shared PVC name. Captured and terminal attempts bypass dispatch; absent, terminal or deleting Jobs for started attempts fall through to accounting recovery. Job read uncertainty errors instead of authorizing new work. Planner-intent and runtime messages reflect whether the internal dispatch gate is enabled.

The API/Git fixture now drives dispatch through Reconcile rather than calling dispatchStagePlanner directly. Session 12681 passed (35.113s), including readiness hold, lost Job-create response, workspace hold, activation, active-Job recovery without rebuilding signing credentials, completion settlement and child materialization. Routing session 26607 passed (1.573s), with nine cases for disabled, missing, terminal, captured and live attempts.

Pipeline 92834 exited 0: lint zero issues, generation/formatting/vet passed, full serialized unit suite passed (controller 142.189s, Stage cached, systemloop 11.000s, webhook 6.933s), no-aggregate validation passed. git diff --check passed. Evidence: evidence/stage-dispatch-reconcile.json. Production admission and dispatch remain disabled pending qualification; these fixtures use schema-only admission and no actual provider Pods. Child sealing, Stage Task execution, acceptance, group/auxiliary behavior and isolated deployed qualification remain unfinished. Full adoption stays active; earlier default-parallel etcd timeout remains unresolved.


### Explicit planning capability holds (2026-09-22)

Inspection confirmed unsupported planning strategies already held, but their condition was generic. Extracted resolved-policy capability validation and added a typed capability-unavailable error that preserves planning-hold behavior. Unsupported generate/filter and tournament strategies now persist PlannerIntentReady=False with reason CapabilityUnavailable; explicit planning disablement remains a supplied-plan requirement. Policy syntax is validated before runtime support. No unsupported strategy silently becomes single planning.

Session 70852 passed: inheritance tests (1.423s) cover builtin single, inherited generate/filter and tournament, explicit disablement and local single override; API/Git tests (34.938s) verify a sealed root inheriting unsupported Project planning policy creates no intent or Job and records CapabilityUnavailable without a reconciliation error. Pipeline 57002 exited 0: lint zero issues, generation/formatting/vet passed, full serialized unit suite passed (controller 124.683s, Stage cached, systemloop 10.792s, webhook 7.266s), no-aggregate validation passed. git diff --check passed. Evidence: evidence/stage-planning-capability.json.

This exposes an existing limitation, not auxiliary strategy support. Verification/integration capability validation, supplied plans, groups, child sealing, Task execution and production runtime qualification remain unfinished. Full adoption remains active; earlier default-parallel etcd timeout remains unresolved.


### Committed binding and activation response recovery (2026-09-22)

Inspection confirmed activation requires a durable Job UID binding. Extended the normal-reconciliation API/Git fixture with response loss after that status binding commits, asserting the original Job remains suspended. Added loss after the activation patch commits, asserting the original UID annotation and unsuspended state. A subsequent reconcile leaves the activated Job resource version unchanged. Existing assertions retain one Job create, stable attempt identity, active recovery without signing-key reconstruction and once-only accounting. No production algorithm change was needed for these cases.

Focused session 38015 passed (35.415s). Pipeline 94291 exited 0: lint zero issues, generation/formatting/vet passed, full serialized unit suite passed (controller 130.606s, Stage cached, systemloop 11.052s, webhook 7.430s), no-aggregate validation passed. git diff --check passed. Evidence: evidence/stage-binding-activation-recovery.json. This remains schema-only envtest/API/Git qualification without actual provider Pods. Production admission/dispatch remain disabled; full adoption, sealing, Task execution and deployed qualification remain unfinished. Earlier default-parallel etcd timeout remains unresolved.


### Sealed Task containing-admission verifier (2026-09-22)

Added VerifyTaskContainingAdmission as a read-only prerequisite for Stage Task runtime integration. It verifies Task ancestry, containing Stage seals, immediate parent admission/policy binding, Git plan/manifest/prompt content, manifest digest, complete sibling UID seal, each sibling's authored material and resolved dependencies, and final object identity/version fences. Authored content reconstruction uses a private unsealed parent copy and never changes the admitted object.

Initial focused failures identified fixture prompt cardinality (94132), API empty-slice normalization (27460), pending-builder use against an admitted parent (10294), and canonical empty dependency representation (74184). Corrected the fixture and reconstruction/comparison mechanics; session 32487 passed (1.162s). Lint session 11187 then failed on function complexity and one test allocation. Split member verification and read fencing into helpers, preallocated the fixture object list, and session 56391 passed (1.385s). Ten scenarios cover valid nested membership, missing/replaced/changed sibling, dependency drift, absent/bad seal, stale Task, changed in-memory observation and ancestor read race.

Pipeline 3700 exited 0: lint zero issues, generation/formatting/vet passed, full serialized unit suite passed (controller 123.708s, Stage 3.092s, systemloop 9.827s, webhook 6.937s), no-aggregate validation passed. git diff --check passed. Evidence: evidence/stage-task-containing-admission.json.

The helper is not yet wired into Task reconciliation and grants no dispatch authority. Current approval, prerequisite evidence, holds, capabilities, reservations, Task execution, child sealing and production qualification remain unfinished. Full adoption stays active; earlier default-parallel etcd timeout remains unresolved.


### Task controller containing-admission observation (2026-09-22)

Connected Stage-owned Task reconciliation to the sealed Task verifier. ContainingAdmissionReady now reflects current authoritative identity, content and complete UID-seal checks. Missing configuration or invalid evidence remains unverified; StageReady still reports StageRuntimeUnavailable, and no legacy initialization or Task dispatch follows. Status patches use optimistic resource versions and unchanged observations remain read-only. Shared repository opening preserves the existing workspace-path validation; the manager supplies StageWorkspaceRoot and its existing authoritative CompletionReader. Added the Task controller's Stage-read RBAC marker and regenerated manifests.

API/Git session 66241 passed (37.214s), including the legacy-lifecycle isolation test. After normal child materialization, the fixture first observes the unsealed batch, explicitly seeds a complete admission seal for observer qualification, observes both Tasks as verified, repeats without a status rewrite, changes a sibling, and observes invalidation. It asserts no Task execution phase or owned Job. The seeded seal is a fixture action, not a production admission writer.

Pipeline 92257 exited 0: lint zero issues, generation/formatting/vet passed, full serialized unit suite passed (controller 124.752s, Stage cached, systemloop 9.783s, webhook 7.461s), no-aggregate validation passed. git diff --check passed. Evidence: evidence/stage-task-admission-observation.json. Task authorization, execution, production sealing and runtime qualification remain unfinished. Full adoption stays active; earlier default-parallel etcd timeout remains unresolved.

### Current ancestor approval for planners (2026-09-22)

Added read-only CheckRequiredApprovals and connected it to Stage planning holds, including the existing reservation/dispatch input rechecks. Each containing Stage uses its own resolved policy prefix; descendant automatic overrides do not waive required ancestor approval. Revision, digest, artifact, identity and policy bindings must remain current. Existing authoritative ancestry fences remain in force. Local approval does not block creation of its own proposal.

Focused sessions 95475 (Stage, 0.971s) and 98582 (controller, 1.560s) passed. Cases cover valid/missing/stale approval, policy drift, automatic policy, child required policy, no evidence mutation, ancestor holds and local planning before approval. Pipeline 76006 failed on ST1005 error capitalization; corrected the message. Pipeline 63062 then exited 0: lint zero issues, generation/formatting/vet, full serialized unit suite (controller 130.589s, Stage 2.998s, systemloop 10.305s, webhook 7.108s), and no-aggregate check passed. Evidence: evidence/stage-ancestor-approval.json.

Task approval observation, publication-time ancestor approval checks, approval CLI and production qualification remain unfinished. Production gates stay disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Task approval observations and publication ancestor checks (2026-09-22)

Task reconciliation now reports ContainingApprovalReady separately from containing admission. The verifier requires observed Task identity/version and an authoritative reader, validates each containing Stage approval at its own policy prefix, and fences Task, Project and Stage reads. Publication now rechecks required ancestor approvals through its existing Lease-bound callbacks and version fences; local proposal approval remains the subsequent child-materialization gate. No Task execution authority was added.

Focused session 49783 passed (0.993s): automatic/missing/current approval and Task/parent/Project version races. API/Git session 45228 passed (36.980s), with required missing/current/stale approval, restored automatic policy, approval independent of stale admission, unchanged observation without rewrite, and no Task execution phase or owned Job. The admission seal remains fixture-seeded. Pipeline 94364 exited 0: lint zero issues, generation/formatting/vet, full serialized unit suite (controller 131.806s, Stage 2.861s, systemloop 9.829s, webhook 6.748s), and no-aggregate check passed. git diff --check passed. Evidence: evidence/stage-task-approval.json.

Production sealing needs a read-only recovery path for an already-admitted batch: ReadPendingPlanChildren and PendingAdmissionGuard deliberately reject admitted parents, so retrying ordinary materialization after a committed seal would fail. Publication-specific nested approval fault qualification, Task execution and runtime enablement remain unfinished. Full adoption stays active; earlier default-parallel etcd timeout remains unresolved.

### Materialized batch verification and admitted recovery (2026-09-22)

Added VerifyStageMaterialization for complete nonempty pending/admitted Task or Stage batches. It reconstructs pinned content on a private parent copy, verifies current approvals/containing admission, exact observed authored child material, resolved dependencies and complete UID seal, and fences the read set. Parent spec and admission records must match canonical current API values. Admitted unsupplied child Stages may acquire their own plans; pending children cannot. Normal completed-planner reconciliation now takes this read-only path for already-admitted parents under the Project Lease. Normal seal publication is still not connected.

Focused session 46288 passed (1.682s). Expanded session 49575 exposed raw timestamp comparison differences in fake API round trips; canonical API comparison fixed the issue, and session 88653 passed (1.710s). An earlier test compile failure used Scope instead of Target for StagePrerequisite and was corrected. API/Git session 96637 passed (38.938s), including parent resource-version preservation after a fixture-seeded seal and rejection of changed sibling content. Full pipeline 22482 exited 0: lint zero issues, generation/formatting/vet passed, serialized unit suite passed (controller 125.453s, Stage 3.331s, systemloop 10.767s, webhook 7.317s), no-aggregate check passed. git diff --check passed. Evidence: evidence/stage-materialized-recovery.json.

No-work acceptance, supplied-plan evolution, final controller sealing, capability/capacity admission and execution qualification remain unfinished. Production gates remain disabled and full adoption stays active; the earlier default-parallel etcd timeout remains unresolved.

### Normal child admission seal publication (2026-09-22)

Connected complete child materialization to AdmissionPublisher under the existing Project Lease. The controller independently recomputes the pinned batch seal, compares the exact verified child read set, repeats publication/approval/graph/capacity/configuration/evidence/hold checks, and resolves policy from authoritative fenced ancestry before recording admission. Already-admitted retries use the prior read-only recovery path.

Task and nested Stage API/Git fixtures now use controller-published seals instead of manually seeded admission. The status wrapper commits the seal then returns a lost-response error; retries preserve the exact record and timestamp and perform only one admission write. Existing plan/child/dependency lost-response assertions remain. Pending child observations stay unverified, sealed Task observations become verified, and nested containing admission verifies before cleanup. Task execution remains held.

Focused session 3431 passed (35.406s). Additional pre-seal Task assertions were added afterward and passed in full pipeline 29198, which exited 0: lint zero issues, generation/formatting/vet, serialized unit suite (controller 130.071s, Stage cached, systemloop 10.753s, webhook 7.721s), and no-aggregate validation. git diff --check passed. Evidence: evidence/stage-controller-sealing.json.

This supports nonempty basic Task and unsupplied Stage batches. No-work acceptance, supplied child plans, group/auxiliary expansion, Task execution and deployed runtime qualification remain incomplete. Production admission/dispatch gates remain disabled; full adoption stays active and the earlier default-parallel etcd timeout remains unresolved.

### Explicit no-work admission without acceptance (2026-09-22)

Normal materialization now seals an explicitly empty pinned proposal through the existing admission publisher without attempting child writes. The materialization verifier supports empty batches after ReadPendingPlanChildren verifies the noWork declaration, evidence shape, acceptance criteria, approval and content digest. Publication callbacks continue to verify evidence sources and Git bytes and enforce graph/capacity/hold checks. No acceptance success is inferred from the seal.

Added API/Git scenarios for valid Project-base evidence and a missing evidence file. Valid no-work survives committed plan and seal response loss, retains the original admission record/resource version on repeated recovery, creates no children, and settles one planner charge. Missing evidence prevents proposal/pending/admitted publication while accounting settles. Ready and AcceptanceReady remain non-true. Initial session 27274 failed compilation because the test referenced design-only status fields; corrected assertions use implemented conditions. Focused session 77443 passed (47.294s). Full pipeline 76703 exited 0: lint zero issues, generation/formatting/vet, serialized unit suite (controller 144.872s, Stage 3.628s, systemloop 10.262s, webhook 7.462s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-no-work-admission.json.

Acceptance verification remains unimplemented, so this does not complete accepted no-work behavior. Supplied plans, group expansion, Task execution and deployed qualification remain unfinished. Production gates remain disabled; full adoption stays active and the earlier default-parallel etcd timeout remains unresolved.

### Immutable Task input construction (2026-09-23)

Added NewTaskInput and strict DecodeTaskInput. Construction verifies complete Task containing admission and current approvals, reads prompt bytes from the admitted manifest commit through the shared bounded Git prompt reader, and fences Task/Project/Stage snapshots. The credential-free input owns its data and binds authored spec, parent revision/admission, prompt provenance/hash, observed Project base/branch, policy, provider, pinned image and finite caps. This avoids making the legacy mutable PVC prompt path the Stage execution authority. The builder remains unconnected to durable attempt storage and dispatch.

Focused sessions 4398 (1.480s) and 31744 (1.383s) passed, including sibling drift, stale identity, ancestry races, detached provider data, prompt/revision/admission/policy tampering, image/cap validation, multibyte prompt size bounds and credential/duplicate/trailing JSON rejection. Pipeline 20656 exited 0: lint zero issues, generation/formatting/vet, serialized unit suite (controller 137.103s, Stage 3.417s, systemloop 10.440s, webhook 7.145s), and no-aggregate check passed. git diff --check passed. Evidence: evidence/stage-task-input.json.

Durable Task attempts, accepted prerequisites, integration base selection, holds/capabilities, financial admission and actual execution remain incomplete. Snapshot validity grants no dispatch authority. Production gates remain disabled; full adoption stays active and the earlier default-parallel etcd timeout remains unresolved.

### Durable Task input artifact storage (2026-09-23)

Added TaskInputWriter and ReadTaskInputArtifact. The writer publishes a deterministic, content-addressed Git snapshot and Task-specific retention ref before any attempt status or Job. It checks authoritative Task identity/version/spec and mandatory caller validation before storage, before retention and after read-back; callbacks receive detached data. The reader verifies digest, owner/path and base lineage without claiming current execution authority.

Focused session 88381 passed (1.457s): interruption after retention returns no result, repository reopening and repeated retries recover the same commit, work HEAD remains unchanged, callback mutation cannot alter saved bytes, and corrupted artifact bindings, stale Task versions and cancellation are rejected. Pipeline 82535 exited 0: lint zero issues, generation/formatting/vet, serialized unit suite (controller 137.467s, Stage 3.344s, systemloop 10.466s, webhook 7.710s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-input-artifact.json.

Task attempt status, controller integration and dispatch remain unfinished. A retained input grants no execution authority; caller checks still own current prerequisites, integration base, policy/capabilities, holds, budgets and Project serialization. Production gates remain disabled; full adoption stays active and the earlier default-parallel etcd timeout remains unresolved.

### Durable Task executor identity and intent composition (2026-09-23)

Added StageTaskExecution on Task status, NewTaskExecution, TaskExecutionStore and TaskIntentWriter. The current record binds deterministic Task/Job identity, immutable Stage membership and retained input, with reservation/dispatch/Job/terminal/settlement receipts. Task-specific checks enforce owner/input identity and running receipts while sharing monotonic receipt rules with planners. The intent writer retains input before Requested status and recovers the existing record after response loss, preserving request time. Generated CRD/deepcopy artifacts were regenerated using make.

Unit session 97554 passed (0.994s): lost-status recovery, immutable identities, ordered receipts and settlement-before-retry. API session 35537 found CEL could not compare different nested object types; replacing whole-object membership comparison with explicit identity-field comparisons fixed schema installation. API/Git session 56074 passed (48.129s), driving the composed writer under a Project Lease for a normally materialized Task. It verifies retained input/read-back, one status write after response loss, and direct API rejection of erasure, parent/input changes, receipt-less running and unsettled retry. This fixture does not enable normal Task dispatch.

Pipeline 4609 exited 0: lint zero issues, generation/formatting/vet, serialized unit suite (controller 138.131s, Stage 3.285s, systemloop 10.094s, webhook 7.903s), and no-aggregate validation passed. git diff --check passed. Evidence: evidence/stage-task-execution.json. Normal-controller intent preparation, executor Jobs, current execution gates and accounting integration remain unfinished. Production gates remain disabled; full adoption stays active and the earlier default-parallel etcd timeout remains unresolved.

### Stage-owned Task reservation recovery (2026-09-23)

Startup recovery and live Stage planner headroom now scan durable Task execution receipts. Unsettled, unknown and deleting Tasks retain their obligations without Jobs or current parent membership. The scan validates original Project identity, exclusive Stage membership, accounting protection and receipt fields; bounded pagination failures leave startup recovery closed and the previous snapshot intact. Leaf-executor lane classification uses the existing eligibility rule. No Task reservation writer or dispatch was enabled.

Regression session 77126 exited 1 before the fix: reserved and unknown Tasks recovered zero cents, and invalid receipts did not keep admission closed. An intermediate generated-edit identifier typo was corrected; a live-headroom fixture was corrected to write the status subresource. Focused session 10976 passed (0.794s); expanded session 46349 passed (0.877s), covering three tests with 18 table subtests, including pagination faults and planner admission held by a Task receipt absent from local memory.

Pipeline 87310 exited 0: lint zero issues, generation/formatting/vet, serialized unit suite (budget 4.672s, controller 143.910s, systemloop 9.960s, webhook 7.365s), and no-aggregate check passed. Evidence: evidence/stage-task-reservation-recovery.json. This advances A09/A10 accounting foundations; it does not qualify end-to-end execution or settlement.

Task reservation admission, Job provenance/deduplication, Stage subtree envelope enforcement, settlement and deletion coordination remain unfinished. Inspection confirmed Project deletion currently enumerates Stages only: it must also wait for Task accounting before Task reservations are enabled. Production gates remain disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Project deletion waits for Stage-owned Tasks (2026-09-23)

Closed the discovered Project cleanup inventory gap. Cleanup now reads and validates bounded Stage and Task inventories before any child deletion, follows original Project UID independently of current Stage membership, and requires protection for unsettled Task reservations. UID/resourceVersion preconditions guard deletes; already-deleting children are observed without repeated deletion. Any owned child retains the Project tally for subsequent cleanup.

Focused session 81642 reproduced premature Project completion and seven ignored Task inventory/ownership/protection faults (exit 1, 1.514s). Session 96271 passed after the fix (1.425s). Expanded session 73109 passed four tests and seven table subtests (1.507s), including another Project UID, lost delete response and the existing planner/Pod cleanup regression. Its subsequent lint failed on a repeated Stage literal; the new test now uses the existing constant.

Required pipeline 25827 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 142.743s, systemloop 10.660s, webhook 7.044s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-project-task-deletion.json. Tests use fake-client controller reconciliation; Task cleanup completion is explicitly emulated, not an implemented settlement claim.

Task settlement/finalizer release, reservation admission, Job provenance and dispatch remain unfinished. Production gates remain disabled and full adoption stays active. This strengthens A09/A10/A19 cleanup foundations without completing those acceptance scenarios; the earlier default-parallel etcd timeout remains unresolved.

### Stage Task Job accounting provenance (2026-09-23)

Accounting now recognizes Stage Task executor Job identities and validates them against protected durable Task receipts and original Project membership. Startup reconstruction counts Job and receipt once, including the window before Job UID binding; Job cleanup retains unsettled obligations. Terminal settled receipts and retained Job acknowledgements recover without reopening reservations. These reads do not authorize execution.

Session 72235 reproduced rejection of the new Job name as a legacy attempt mismatch (exit 1, 0.829s). Session 58149 passed after classification support (0.960s). Session 25729 passed expanded focused coverage (0.866s): three tests and 13 fault subtests, including wrong estimate, attempt, owner/Project/parent/Job UID, missing protection/reservation/dispatch start, invalid role and acknowledgement, active settlement, lost binding and source removal. The subsequent lint found complexity 31 in obligationIdentity; source-specific naming was extracted without changing canonical attempt validation.

Pipeline 98277 exited 0: lint zero issues, generation/formatting/vet, serialized suite (budget 4.761s, controller 142.922s, systemloop 9.827s, webhook 7.613s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-job-accounting.json.

A09/A10 accounting foundations advance, but full Job provenance, normal Task settlement/acknowledgement writes, finalizer release, reservation admission and dispatch remain unfinished. Fixtures explicitly supply settled receipts and acknowledgement annotations. Production gates remain disabled; adoption remains active and the earlier default-parallel etcd timeout is unresolved.

### Recoverable Stage Task settlement storage (2026-09-23)

Stage-owned Task executor usage now uses the existing Project pending-usage transaction with durable StageExecution identity and boolean acknowledgement. It binds original Project/membership and terminal protected receipt, fences the execution snapshot, forces conservative unknown cost, checks tally/Task-cost overflow, and atomically acknowledges Task cost with the receipt. Job acknowledgements validate the Task receipt before retention. Legacy Task markers remain untouched for Stage attempts.

Session 85336 reproduced durable dispatch rejection before any writes (exit 1, 1.127s). Session 42343 passed initial transaction tests (1.276s). Expanded session 3920 passed three tests with 24 table subtests (1.196s): six status boundaries with before/after persistence faults, invalid ownership/receipt/usage/overflow, and Job acknowledgement loss before/after persistence. Recovery and repeated rollup preserve one Project charge, one Task cost and retained Job proof after Task removal. Its subsequent lint stopped on acknowledgement complexity 33; receipt validation was extracted into a helper.

Pipeline 86606 exited 0: lint zero issues, generation/formatting/vet, serialized suite (budget 5.037s, controller 141.488s, systemloop 9.966s, webhook 7.750s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-settlement.json. Tests qualify fake-client transaction storage, not normal Task runtime completion.

Output/usage provenance, Job/Pod termination, Project Lease coordination, reservation release, finalizer removal and normal Task dispatch/completion integration remain unfinished. Production gates remain disabled; A09/A10 and the full adoption goal remain incomplete. The earlier default-parallel etcd timeout is unresolved.

### Normal Stage Task deletion and settlement (2026-09-23)

Deleting Stage Tasks now use their own accounting cleanup through normal Task reconciliation. Protected attempts acquire the Project cleanup Lease, validate bounded Job obligations, recover the original Job UID if needed, cancel active Jobs with preconditions and wait for original nonterminal Pods. Cleanup settles unknown work conservatively or unstarted work at zero known cost, releases the reservation after acknowledgement, and removes accounting protection with a fresh UID/version check. Project cleanup can then finish after Tasks disappear.

Session 81585 reproduced the legacy-path failure to cancel a Stage Task Job (exit 1, 1.486s). Session 18246 passed after integration (1.414s). Session 2525 passed two tests and three table subtests (1.414s), covering normal Project/Task cleanup with an active Pod, receipt-only unknown settlement, prepared/unstarted cancellation and Lease contention. Unlike the earlier Project inventory test, this workflow drives real controller settlement and protection release rather than manually removing the finalizer. It remains fake-client qualification.

Pipeline 65429 stopped at goconst; new repeated literals were replaced with shared constants. Pipeline 65326 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 141.775s, systemloop 10.119s, webhook 7.641s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-deletion.json.

Real API/Kind deletion qualification, normal Task reservation admission, Job construction, output capture and completion remain unfinished. Production gates remain disabled; A09/A10/A19 and full adoption remain incomplete. The earlier default-parallel etcd timeout remains unresolved.

### Stage Task cleanup API qualification (2026-09-23)

Added envtest qualification through normal Project and Task deletion reconciliation for unstarted attempts, started attempts without Jobs, and attempts with an original nonterminal Pod. Each case injects a lost response after committing the Project charge, proves the transaction and reservation remain recoverable, then retries cleanup and observes exactly one charge transaction before Task and Project removal. Zero-cost unstarted cleanup and conservative 250-cent unknown cleanup pass real CRD/status/Lease behavior.

Focused session 21796 exited 0 (9.347s), selecting the three stage-task-cleanup table entries. Pipeline 14096 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 150.212s, systemloop 10.838s, webhook 6.958s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-cleanup-api.json; supplemental log /tmp/tide-task-cleanup-api.log.

The fixture uses schema-only admission labels and authored intents/reservations; the Pod is an API object and is explicitly removed by the fixture. No image executes. This strengthens A09/A10/A19 cleanup evidence but does not qualify normal Task dispatch, real Pod shutdown or isolated Kind runtime behavior. Those capabilities and the complete adoption goal remain unfinished; production gates remain disabled. The earlier default-parallel etcd timeout remains unresolved.

### Stage Task financial admission writer (2026-09-23)

Added StageTaskReservationAdmission for durable positive estimates before Job creation. It validates current owner/spec/attempt, Task and Project protection, recovered accounting and pending-usage state; checks Project headroom against authoritative obligations plus local reservations; fences the Project and writes/readbacks the receipt. Retry recovers the original amount/time and executor lane after response loss. The mandatory detached-snapshot callback owns Lease and all non-Project-headroom gates. Planner and Task admission now share one Project reservation projection.

Unit session 34881 passed (1.013s): two tests and 11 table subtests covering admission, durable/local/unscoped reservations, holds, protection, recovery, Project bypass and failures before/after receipt commit. API session 51102 passed (10.107s): the three cleanup cases now reserve through the writer under a Project Lease instead of fixture-inserting receipts/local reservations, then exercise interrupted settlement and cleanup.

Pipeline 8987 exited 0: lint zero issues, generation/formatting/vet, serialized suite (budget 5.156s, controller 139.753s, systemloop 10.016s, webhook 7.802s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-reservation-admission.json.

Normal Task reconciliation still does not invoke this writer. Its future caller must enforce current input, approvals, accepted prerequisites, capability/hold/concurrency gates and every ancestor executor envelope under the Project Lease. The API callback checks Lease only for storage qualification. Production gates remain disabled; A09/A10 and full adoption remain incomplete. The earlier default-parallel etcd timeout remains unresolved.

### Ancestor Task executor capacity (2026-09-23)

Added VerifyTaskExecutorCapacity and normal Task ExecutorCapacityReady observation. The checker validates current candidate membership, counts prepared/running/unsettled Task attempts through original retained containment (including historical work), enforces every ancestor Stage executor ceiling, and fences all inventory versions. It adds the prospective candidate once and does not double count its existing attempt. Settlement releases occupancy; missing/cyclic/excessive historical ancestry fails closed. The observation grants no dispatch authority and must be repeated under Project Lease for admission.

Unit session 6568 passed ten cases (0.911s). API session 62888 ran 16 specs with one failure: the fixture incorrectly requested ceiling zero, which the CRD correctly rejects. Corrected the fixture to a one-slot ceiling and changed the pure local-ceiling case to valid limits. API session 96264 passed (49.974s), checking the existing attempt fits once, the sibling is held and a changed sibling read invalidates the capacity observation.

Pipeline 1166 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 137.560s, Stage 3.481s, systemloop 10.747s, webhook 7.967s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-capacity.json.

This advances ancestor concurrency foundations in A02/A09. Global worker limits, full financial/prerequisite gates and normal Task intent/dispatch integration remain unfinished. StageReady remains false and production gates remain disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Inherited Task execution holds (2026-09-23)

Added authoritative Task execution hold checks and normal ExecutionHoldsClear observation. Billing, failure, verification, rescope and cull holds apply across the Project, every containing Stage and the Task. True and Unknown block even with an old observed generation; explicit False or absence clears that condition. Project/Task verification-halted phase also blocks. The checker reads stored Task status and fences the complete ancestry, so caller-supplied status cannot suppress a durable hold.

Focused session 62675 passed unit checks (1.058s) and the normal controller API fixture (48.292s). Unit cases cover five hold types at six containment levels with True/Unknown/False states, forged caller status and verification phase. The API fixture checks Project billing, parent verification and Task cull observations and restoration. StageReady stays false throughout.

Pipeline 98651 stopped at ST1005 for three uppercase error-message initials. After correcting them, pipeline 63148 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 144.842s, Stage 3.503s, systemloop 10.788s, webhook 7.791s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-holds.json.

This establishes hold observation, not dispatch authority or operator resume. Normal Task preparation/dispatch, accepted prerequisites, capability/import checks, global worker and complete ancestor budget enforcement remain unfinished. Production gates remain disabled and the adoption goal remains active. The earlier default-parallel etcd timeout remains unresolved.

### Reserved Task Project headroom recheck (2026-09-23)

Added StageTaskReservationAdmission.CheckReservedHeadroom for existing active reservations. It checks authoritative protected Task/Project identity, exact observed versions, recovered accounting, pending usage and current Project headroom using the shared bounded durable/local projection. Matching receipt/Job/memory evidence is not charged twice; larger local obligations remain conservative. Successful observations fence Task and Project again. Project bypass cannot waive structural/accounting failures or overflow and is not consumed by this read-only check.

The first regression failed to compile because the method was absent. Session 53921 passed the initial 16 scenarios (1.099s). Expanded session 45174 passed 20 unit scenarios (1.016s) and three real API cleanup cases (11.041s). Under the Project Lease, each API case reserves, checks headroom, lowers the cap to force denial, restores it and checks again before exercising interrupted cleanup. These tests qualify financial rechecks, not normal executor dispatch.

Pipeline 41471 exited 0: lint zero issues, generation/formatting/vet, serialized suite (budget 5.240s, controller 144.848s, systemloop 10.059s, webhook 7.893s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-headroom.json.

Normal Task dispatch still needs integration, all ancestor executor envelopes, accepted prerequisites, capability/import/global worker checks and remaining runtime qualification. Production gates remain disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Preserve Project reservation executor coverage (2026-09-23)

Tracing ancestor-budget accounting exposed a classification bug in the shared Project projection: merging memory entries used ReserveForProject and erased the non-executor lane already established by a durable planner or auxiliary Task receipt. Local-only planner entries lost their lane too. The merge now uses validated durable coverage when available, otherwise the stored local classification, while retaining the conservative maximum amount. Project total reservations remain unchanged.

Session 35358 reproduced five failing cases out of six (exit 1, 0.876s). Session 16416 passed the initial cases (0.833s). Pipeline 49763 added a seventh case proving stale auxiliary memory cannot hide a durable executor reservation; focused checks passed (0.848s), followed by lint zero issues, generation/formatting/vet, serialized suite (budget 5.331s, controller 147.234s, systemloop 9.979s, webhook 7.666s), and no-aggregate check, exit 0. git diff --check passed. Evidence: evidence/project-reservation-coverage.json.

This corrects a prerequisite projection, not complete ancestor budget enforcement. Existing subtree settled spend depends on retained Tasks; durable historical attribution after removal, attempt-key mapping and full Stage containment accounting remain unfinished. Normal Task dispatch and the complete adoption goal remain active work, with production gates disabled. The earlier default-parallel etcd timeout remains unresolved.

### Immutable Task execution envelope (2026-09-23)

Added TaskInput.Envelope to derive owned, credential-free executor transport from the retained snapshot and its exact deterministic execution receipt. It binds the content hash, original owner/membership, attempt and Job identity; carries the pinned prompt inline without a mutable PVC prompt path; and preserves provider, caps, branch, declared paths, dependencies, context and fixture behavior. Unsupported auxiliary rung/Tidepool/override shapes are explicitly rejected.

The initial regression failed to compile because conversion was absent. Session 33204 passed valid transport and six identity mutations (1.133s). Session 96627 passed complete Task admission tests (1.358s) and the real API storage fixture (46.465s), deriving the envelope after recovering the original lost-response intent. Pipeline 68981 added three unsupported-shape cases and passed focused checks (1.517s), lint zero issues, generation/formatting/vet, serialized suite (controller 142.936s, Stage 3.353s, systemloop 10.068s, webhook 7.631s), and no-aggregate check, exit 0. git diff --check passed. Evidence: evidence/stage-task-envelope.json.

The Job builder still needs checkout bound to input.BaseCommit and attempt-specific paths; existing executor transport does not yet supply that behavior. Credential/workspace provenance, Task Job construction/binding/activation, accepted prerequisite integration-base selection, full financial gates and normal completion remain unfinished. No Pod executes in this fixture. Production gates stay disabled and the full adoption goal remains active. The earlier default-parallel etcd timeout remains unresolved.

### Writable pinned Task attempt checkout (2026-09-23)

Added AddTaskAttemptWorktree and tide-push task-attempt-checkout mode. The helper requires a Stage Task execution identity, an exact available commit and a bare repository. It creates an isolated writable attempt branch/worktree and accepts retries only when repository, branch, initial HEAD and clean contents still match. It never resets or cleans authored work. The existing read-only checkout mode retains its behavior.

The initial regression failed to compile because the helper was absent. Session 91825 passed the first real Git checks (0.983s). Session 42056 passed Git (0.937s) and command-entry tests (0.715s). Expanded session 93692 passed Git (1.101s) and command checks (1.052s), including dirty/committed work preservation, detached checkout rejection, exact base/branch identity, clean retry, distinct attempts and invalid inputs. Its lint step failed on three long lines; 70683 found one remaining 121-character line. Both were corrected without changing semantics.

Pipeline 46030 exited 0: lint zero issues, generation/formatting/vet, serialized suite (tide-push 23.362s, Git 7.194s, controller 143.687s, systemloop 10.283s, webhook 7.499s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-checkout.json.

This qualifies a local checkout command, not a running Task Pod. The Task Job builder still must bind the saved base commit, execution ID and envelope/runtime paths, then qualify image behavior and credential/workspace provenance before activation. Normal Task dispatch, prerequisites, complete ancestor budgets and the full adoption goal remain unfinished. Production gates remain disabled; the earlier default-parallel etcd timeout remains unresolved.

### Suspended Stage Task Job transport (2026-09-23)

The checked Pod Job builder now constructs Stage Task executor transport using the durable execution ID for Job name, envelope directory and worktree. It retains controlling Task UID labels/environment for credentials and accounting, invokes pinned writable task-attempt-checkout, and supplies explicit runtime paths. It rejects inconsistent receipt/parent/owner/attempt/envelope identity, mutable checkout refs, missing checkout image, read-only mode and conflicting seat suffixes. Checked Stage Task Jobs start suspended.

Session 57342 reproduced the legacy Job-name mismatch (exit 1, 1.080s). Session 8404 passed Task transport and existing Stage planner checkout (0.981s). Session 43963 passed expanded checks with 14 invalid transport cases (1.088s). Pipeline 14724 passed focused checks including suspension (1.005s), then stopped at lint for shared-builder complexity 31 and repeated literals. Extracted the path selector and constants.

Pipeline 59380 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 144.464s, Pod Job 18.900s, systemloop 10.141s, webhook 6.838s), and no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-job-transport.json.

This is low-level transport qualification. Normal Task reconciliation still must construct options from saved input, bind caps/configuration, verify credentials/PVC/full Job contents, persist dispatch-start and observed Job identity, and activate/recover completion under current admission authority. No real image or Pod executes here. Prerequisites and complete ancestor budgets remain unfinished; production gates stay disabled and full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Controller construction of reserved Task Jobs (2026-09-23)

Added Task controller Job construction from retained input and a protected positive reservation. It requires exact Task spec/identity, original active Stage-mode Project, accounting protection, unbound Requested state and supported runtime configuration. The constructor uses the input's resolved caps on an owned transport copy, pinned image/base, durable estimate and execution paths, preserves the authored Task, and applies owner references/defaults. The Job remains suspended. Token checks bind exact envelope, Task UID, deadline, authenticated remaining validity and subagent credential environment.

Session 72235 reproduced the absent constructor at compile time (exit 1). Session 67581 passed the real API/Git fixture (46.928s), which derives saved input/receipt then supplies construction-only copies with accounting protection and reservation. It checks successful construction and nine invalid input/protection/receipt/runtime cases. Four deadline/environment/key/owner token mutations were added for the full suite. No Job is submitted or activated by this fixture.

Pipeline 4125 stopped at goconst for the shared memory-disabled literal. Extracted stageMemoryDisabled without changing behavior. Pipeline 21254 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 144.606s, systemloop 10.127s, webhook 7.661s), and no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-job-builder.json.

Normal Task reconciliation still needs financial admission integration, Secret/PVC provenance, full retained Job-spec verification, dispatch-start/Job-UID persistence, activation and completion recovery. Prerequisite base selection and complete ancestor budgets remain unfinished. Production gates remain disabled and the full adoption goal stays active. The earlier default-parallel etcd timeout remains unresolved.

### Task credential and workspace binding (2026-09-23)

Extracted shared jobExecutionAuthority for Stage/Task credential and workspace reads. Stage wire receipts and startup checks are unchanged. Task construction now records bounded Secret UID/version identities, validates manager signing authority, signs exact owner/execution/provider-value binding, requires credential verification at proxy startup and records a bound active PVC UID. Retained Task checks reject changed credential sources/binding and replacement PVC identity without renewing or rebinding the Job.

Session 87004 reproduced absent Task credential methods at compile time. Session 83462 caught an incorrectly renamed reader identifier during extraction; corrected it. Session 55088 passed existing credential regressions (1.501s) and the construction API/Git fixture (46.922s). Task credentials/PVCs use fake-client reads in that fixture; real retained Task input is used, but no Job or Pod is submitted. Additional owner-label and PVC-replacement fault checks ran in the full suite alongside provider rotation.

Pipeline 2741 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 150.192s, systemloop 10.041s, webhook 7.594s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-credentials.json.

Complete retained Job-spec comparison, normal financial/current-input admission, Job binding/activation and runtime qualification remain required. Prerequisite integration bases and complete ancestor budgets remain unfinished. Production gates stay disabled and full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Retained Task Job specification verification (2026-09-23)

Added full suspended Task Job comparison against transport reconstructed from retained input, the original token and verified current Secret/PVC identities. Checks include exact Job metadata, owner references, normalized API-defaulted Job/Pod specification and any already-bound Job UID. Verification neither mutates the observed Job nor renews its credentials. Current admission and object-version fences remain caller obligations.

Session 40556 reproduced the absent comparison at compile time. Session 30023 passed the comparison cases but failed the existing no-Task-Job invariant: default fixture deletion left the Job awaiting garbage collection in envtest. Changed fixture cleanup to explicit background propagation without weakening the invariant. Session 92139 passed the focused real API/Git fixture (46.877s), including a stored suspended Job, 14 spec/metadata mutations, observed-object immutability and bound Job UID mismatch.

Pipeline 4524 exited 0: lint zero issues, generation/formatting/vet, serialized test suite and no-aggregate check. Evidence: evidence/stage-task-job-spec.json. Credential/PVC reads remain fake-client in this fixture; the Job is stored in the actual test API, but no Pod executes. The protected reservation used for construction remains a fixture copy.

Normal Task financial/current-input admission, dispatch-start/Job-UID persistence, activation and completion remain unfinished. Prerequisite integration bases, complete ancestor budgets and runtime qualification also remain required. Production gates stay disabled and the full adoption goal remains active. The earlier default-parallel etcd timeout remains unresolved.

### Honor declared Task cull before status propagation (2026-09-23)

Found that Stage Task hold observation checked Culled conditions but ignored authoritative spec.culled. Added the immediate declared-cull check after current Task identity/version validation. It cannot be bypassed by an absent or False condition or by a caller copy that omits the marker.

Session 7510 reproduced absent/False-condition failures (exit 1, 1.001s). Session 95745 passed all Task execution hold regressions (0.896s), including three declared-cull condition states and forged caller spec/status, then stopped at a sandbox-denied linter download. Approved pipeline 94013 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 144.298s, Stage 3.469s, systemloop 10.366s, webhook 7.555s), no-aggregate check. Evidence: evidence/stage-task-declared-cull.json.

This qualifies authoritative hold observation with fake-client regressions and the existing full suite. It does not implement cull cancellation/settlement, normal Task dispatch or acceptance. Production gates remain disabled; the full adoption goal remains active. The earlier default-parallel etcd timeout remains unresolved.

### Verify retained Task input against current admission (2026-09-23)

Added read-only VerifyCurrentTaskInput. It checks authoritative Task UID/version and the exact execution receipt, validates deterministic attempt identity, reads the retained Git artifact and compares it canonically with a fresh snapshot from containing admission, approvals, prompt, policy, Project Git base and supplied current runtime settings. It writes neither status nor Git refs. Runtime settings must be independently resolved by the caller.

Session 74253 reproduced the absent verifier at compile time. Session 3051 passed the real API/Git fixture (50.044s), including provider/image/cap drift and forged receipt/version. The full pipeline additionally changes the Project Git base through the test API, proves rejection, restores it and proves valid input recovery. Pipeline 73087 exited 0: lint zero issues, generation/formatting/vet, serialized tests (controller 144.052s, Stage 3.382s, systemloop 10.348s, webhook 7.253s), and no-aggregate check. Evidence: evidence/stage-task-current-input.json.

This supplies current-input verification for future admission composition. Holds, capacity, financial authority, accepted prerequisite integration bases and the Project Lease remain separate obligations. Normal Task dispatch, Job binding/activation and completion remain unfinished. No Pod executes. Production gates remain disabled, full adoption remains active, and the earlier default-parallel etcd timeout remains unresolved.

### Resolve Task runtime and compose current admission checks (2026-09-23)

Added current Project/chart provider and digest-pinned image resolution for Stage Tasks. Missing cap dimensions resolve to finite defaults (executor wall clock 1200s, 20 iterations, 1,000,000 input and 131,072 output tokens); explicit positive values survive unchanged and authored specs are not mutated. Negative caps, unsupported auxiliary shapes, overrides, mutable images and incoherent vendor/model configuration fail closed.

The controller now composes resolved runtime, retained-input verification, holds and ancestor executor capacity under the caller's renewable Project Lease, with original Project UID/version and final Task/ancestry fences. The API fixture derives its saved input from these settings and feeds the returned verified input into the existing suspended Task Job construction checks.

Session 32311 reproduced the missing resolver at compile time. Session 13259 passed runtime unit checks (1.451s). Session 50560 passed the API/Git fixture (49.721s), including missing Lease, stale Project, billing hold and recovery. Pipeline 36306 stopped at unparam because the fixture discarded verified input; connected that input to Job construction. Pipeline 15083 exited 0: lint zero issues, generation/formatting/vet, serialized tests (controller 143.229s, systemloop 10.265s, webhook 6.926s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-runtime.json.

Financial admission, accepted prerequisite integration and global worker limits remain separate required gates. Normal Task Job binding/activation/completion and runtime qualification remain unfinished. No real Pod executes. Production gates remain disabled and full adoption stays active; the earlier default-parallel etcd timeout remains unresolved.

### Bind admission Lease checks to the original Project (2026-09-23)

Observed that Task admission composition accepted any live AdmissionLease, even one acquired for a different Project. Added CheckProject to validate namespace/name/immutable UID before existing incarnation/holder/generation/expiry checks. Task and Stage planner input/reservation boundaries now use it, including final checks and planner revalidation callbacks. Project resourceVersion advancement remains compatible with a held acquisition; action-specific version/deletion fences remain required.

Session 38092 stopped at setup because the second Project lacked the existing schema-only fixture label and production admission was disabled (47.270s). Corrected setup without changing production gates. Session 73135 then reproduced wrong-Project Lease acceptance (16 specs, 15 passed/1 failed, 47.673s). Session 36465 passed Lease unit checks (1.002s) and the API regression (47.519s). Unit checks include exact identity, version independence, nil and expired acquisitions.

Pipeline 55587 exited 0: lint zero issues, generation/formatting/vet, serialized tests (controller 142.874s, Stage 3.585s, systemloop 9.848s, webhook 7.367s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-lease-project-binding.json.

Normal Task financial/prerequisite/worker admission, Job binding/activation/completion and real runtime qualification remain unfinished. Production gates stay disabled and the full adoption goal remains active. The earlier default-parallel etcd timeout remains unresolved.

### Bind suspended Task Jobs with durable creation intent (2026-09-23)

Added stageTaskJobBinder for canonical reserved Task attempts. It records dispatch-start intent before creation, validates exact owner/accounting identity and a matching financial obligation, and binds the observed suspended Job UID through TaskExecutionStore. It fences Project/Job versions and preserves Task storage checks. Existing Jobs are read before any build/create; missing or replaced Jobs after durable intent never authorize recreation. Mandatory caller callbacks retain full admission, Job specification/credential/PVC and endpoint authority. Active Jobs are rejected pending separate activation/recovery support.

Session 2094 reproduced the absent binder at compile time. Session 38468 caught an incorrect adapted callback type; corrected it. Session 28351 passed binding fault tests (1.527s): failures before/after intent/create/binding writes, unsafe creation, deletion/replacement races and idempotent recovery. Session 82004 passed the actual API fixture (9.151s), which loses committed Job-create and Task UID-binding responses then recovers one suspended Job, with one build/create and unchanged receipt on another retry. The fixture uses a schema-only Task, synthetic artifact ref and simplified admission/transport callbacks; no Pod executes and full runtime authority is not claimed.

Pipeline 34364 passed expanded faults including parent receipt mismatch and missing accounting protection (1.441s), lint zero issues, generation/formatting/vet, serialized suite (controller 148.552s, systemloop 10.834s, webhook 7.675s), and no-aggregate check, exit 0. git diff --check passed. Evidence: evidence/stage-task-job-binding.json.

Normal Task financial/prerequisite/global worker admission, activation, active recovery, completion and real image qualification remain unfinished. Production gates stay disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Activate bound Task Jobs and recover lost responses (2026-09-23)

Added stageTaskJobStarter with canonical protected attempt/Job UID validation, financial provenance, current admission callback and Task/Project/Job version fences. Activation reuses the existing atomic conditional UID/version/suspend patch and records the original activated Job UID. Missing/replaced, unbound/stale, terminal, unmarked active and previously consumed/re-suspended Jobs fail closed. Starter and binder can observe the original committed activation without issuing another patch, rebuilding transport or requesting new dispatch authority.

Session 62438 reproduced the absent starter at compile time. Session 62615 passed initial activation faults (1.447s). Session 23668 passed combined Task binding/activation tests (1.599s) and the API fixture (7.232s). The fixture now loses committed creation, UID binding and activation responses, then recovers the same Task/Job versions with one build/create/activation patch. It uses simplified fixture transport/admission and synthetic artifact provenance; no scheduler or executor Pod runs.

Pipeline 18767 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 143.152s, systemloop 11.212s, webhook 7.964s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-job-activation.json.

Normal Task financial/prerequisite/global worker admission, dispatcher composition, completion and real image qualification remain unfinished. Production gates stay disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Retain and recover Task completion output (2026-09-23)

Extracted shared bounded immutable Git output storage behind planner/Task wrappers. Planner wire references and commit content remain compatible. TaskOutputWriter/ReadTaskOutput/RecoverTaskOutput use a separate Task output reference namespace, canonical Task execution identity, exact output owner/attempt/time/hash/source bindings, input lineage and coherent terminal reason. Conflicting retries cannot replace a retained receipt. Repository failures are not classified as missing output except at the initial direct-reference lookup.

The initial Task output regression failed to compile (chunk 269d37). Session 55590 passed planner and Task output tests (1.262s). Session 15010 passed expanded real Git tests plus existing planner runtime-output tests (1.462s), including eleven malformed Task receipt cases, reopen/exact retry, collision preservation, post-retention response loss and corrupt retained-object rejection. These are storage tests with synthetic Task input lineage and fixture authority callbacks, not stopped-executor or accepted-work qualification.

Pipeline 7596 exited 0: lint zero issues, generation/formatting/vet, serialized suite (controller 151.781s, Stage 3.594s, systemloop 10.384s, webhook 7.556s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-output.json.

Task stopped Job/Pod checks, runtime capture, normal completion/settlement composition and acceptance/integration remain unfinished, as do remaining dispatch financial/prerequisite/global worker gates. Production gates stay disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Prove the original Task execution stopped (2026-09-23)

Added read-only stopped-execution observation for protected canonical bound Task attempts. Existing Job identity/ownership, terminal state and financial provenance must match. A bounded authoritative Pod scan rejects live, ambiguous and controller-UID-labeled orphan Pods. Missing Job storage does not hide remaining Pods. Task and Job versions (or repeated Job absence) are fenced after observation. Project serialization and output/settlement authority remain caller obligations.

Session 81593 reproduced the absent checker at compile time. Sessions 78916 and 14065 exposed fixture issues: fake metadata updates cleared status, and the Pod fault also intercepted financial Project lists. Separated status setup and restricted the fault to PodList. Session 99355 passed thirteen cases (1.474s). Session 80632 passed the real API fixture (9.380s): terminal Job acceptance, remaining Pod rejection before/after Job deletion, then success after Pod removal. API objects run without a scheduler or executor process.

Pipeline 66284 passed expanded cases including succeeded/failed Pods (1.444s), then lint rejected complexity 32. Extracted Task identity validation. Pipeline 91648 exited 0: lint zero issues, generation/formatting/vet, serialized tests (controller 146.494s, systemloop 10.635s, webhook 7.556s), no-aggregate check. git diff --check passed. Evidence: evidence/stage-task-output-stopped.json.

Unbound uncertain creation recovery, runtime capture, normal Task completion/settlement and remaining dispatch gates remain unfinished. Production gates stay disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Read Task runtime output conservatively (2026-09-23)

Added an attempt-bound Task runtime output reader using the shared bounded filesystem reader extracted from planner output handling. Identity, required fields, regular-file/path safety and read consistency are checked. Completion observation requires the original execution to be stopped before reading and again before returning valid output. Only missing or readable invalid output permits conservative failure usage from the original terminal Job, at least the reservation; unsafe access and uncertain missing-Job fallback remain errors.

Chunk 43ea2c and session 12819 reproduced absent APIs at compile time. Reader cases passed in session 80418 (1.161s); completion/fallback cases passed in 13144 (1.447s). Session 50128 passed the real API fixture (8.743s), using synthesized output with an actual terminal Job and no executor process. Pipeline 50262 rejected reader complexity 32; extracted path validation. Pipeline 63758 exited 0 (final chunk b4e34b): lint zero issues, generation/formatting/vet, serialized tests (controller 148.821s, Stage 3.730s, systemloop 10.422s, webhook 6.907s), and no-aggregate verification. Evidence: evidence/stage-task-runtime-output.json.

Retained Git publication, endpoint/input binding, normal terminal status/settlement composition and uncertain missing-Job recovery remain unfinished. Remaining dispatch gates and real image qualification also remain unfinished. Production gates stay disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Publish retained Task output into execution status (2026-09-23)

Added `TaskOutputPublisher` to recover immutable output and publish its reference, Completed/Failed execution state and normalized completion timestamp through the existing Task execution store. Every store check rereads output against the current owner. Lost committed status responses and post-storage authority loss recover without another write. Task phase, acceptance/accounting fields and unsettled state remain unchanged; caller checks own stopped execution, input/endpoint provenance, accounting protection and Project Lease.

Chunk 5d7f11 reproduced absent publication APIs and a fixture cost-field typo. Session 8341 hit sandbox shared-directory permission restrictions in existing Git fixture setup; approved escalation allowed those fixtures. Session 90933 exposed a test comparison of pre-serialization Go values with decoded JSON; reused canonical transport equality. Session 96803 passed the initial eight cases (0.953s). Session 17780 passed nine cases (1.002s), including post-storage authority loss, then exited 0 through required lint (zero issues), generation/formatting/vet, serialized tests (controller 146.902s, Stage 4.066s, systemloop 10.744s, webhook 7.354s), and no-aggregate verification. Evidence: evidence/stage-task-output-publication.json.

These new publication cases use real Git with fake API status storage. Actual API publication qualification, normal controller capture/publication/settlement composition, endpoint/input binding and remaining dispatch gates are unfinished. Production gates stay disabled; the full adoption goal remains active. The earlier default-parallel etcd timeout remains unresolved.

### Qualify Task terminal publication and known-usage recovery through the API (2026-09-23)

Extended the existing original-Job binding/activation/stopped-execution fixture with real Git output storage and API terminal publication. Its input commit now exists in Git, with explicitly synthetic input bytes. After original Job and Pods are removed, a synthesized known-usage output is retained. A lost committed terminal status response recovers without another write and preserves non-execution Task outcome/accounting fields. The API rejects mutations to the published output digest, finished timestamp and terminal state. A subsequent lost Project charge response retains PendingUsage and exactly 37 cents; recovery acknowledges Task settlement, and repeated rollup does not charge again.

Session 50285 passed initial API qualification (7.288s). Expanded session 65701 passed one selected spec out of 438 (9.223s package time), including all three API immutability rejections. Pipeline 9809 exited 0 (final chunk 117418): lint zero issues, generation/formatting/vet, serialized unit/envtest tests (controller 141.924s, systemloop 10.837s, webhook 7.683s), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-output-publication-api.json.

The fixture wires checks directly and runs no executor process. Normal controller capture/publication/settlement composition, retained input/endpoint authority and remaining dispatch gates remain unfinished. Unknown-usage API publication is not independently qualified here. Production gates remain disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Bind Task completion usage to retained dispatch input (2026-09-23)

Added retained execution-input reading and output attribution validation. The immutable artifact/envelope must bind the observed Task namespace, owner, Project, Stage and attempt; legacy Plan ownership is rejected. Custom endpoint name/digest and nonempty cost source must match the retained provider. Native provider output cannot introduce endpoint attribution. Only attribution mismatch has a conservative fallback sentinel; corrupt input or changed membership remains an error. The controller bound reader composes input reading, runtime completion, original-terminal-Job fallback when needed, fallback attribution validation and final stopped-execution observation.

Session 82027 exposed missing fixed-usage prices in the new custom endpoint fixture; explicit input/output rates fixed the setup. Session 29073 passed initial binding cases (1.148s). Session 58025 passed all 11 selected API specs (46.978s package time); the new controller scenarios use actual admitted input/Git with fake completion Task/Job storage and synthesized runtime output. Valid usage stays exact, unexpected endpoint attribution becomes unknown failure usage at least the reservation, and corrupt input is rejected. Pipeline 73939 passed the expanded legacy-owner case (1.163s) and exited 0 (final chunk f66f51): lint zero issues, generation/formatting/vet, serialized tests (controller 147.484s, Stage 3.918s, systemloop 10.229s, webhook 7.603s), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-output-input.json.

The helper still requires caller Project serialization and publication/settlement authority. Normal controller completion and remaining dispatch composition are unfinished. Custom endpoint binding has unit coverage; controller fallback using a custom-endpoint Job remains unqualified. Production gates remain disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Compose normal Stage Task completion and interrupted accounting recovery (2026-09-23)

Normal Stage Task reconciliation now completes bound reserved executions before evaluating current admission. Under the original Project cleanup Lease it finishes pending usage, rereads execution identity, recovers retained Git output before mutable runtime fallback, checks retained input/endpoint and stopped execution, publishes terminal execution status, settles usage and releases the reservation. Original active Jobs/Pods produce a bounded wait. It creates no Jobs and does not mark Task acceptance or integration complete.

Session 17767 exposed insufficient headroom in the reused fixture (49.259s); increased that isolated fixture's cap by 1000 cents before its additional 250-cent reservation. Session 92332 reproduced an implementation gap (19.591s): Task acknowledgement followed by failed pending-record clear left 250 cents reserved because settled executions skipped cleanup. Completion now bypasses recovery only after the Project pending record is absent. Session 60511 passed the focused real API test (one of 438 specs, 20.193s): active wait without writes, committed terminal response loss, removal of runtime file and original Job, committed charge response loss, acknowledgement-before-clear failure, then exactly one 37-cent charge, cleared pending record and released reservation. Changed sibling admission content did not prevent settling the original execution; Task phase remained unaccepted.

Pipeline 70847 exited 0 (final chunk 583519): lint zero issues, generation/formatting/vet, serialized tests (controller 144.397s, systemloop 10.612s, webhook 7.746s), no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-completion.json.

The test uses real admitted input/Git and API storage, fixture reservation/Job activation callbacks and synthesized runtime output; no executor Pod runs. Normal dispatch preparation/gates, uncertain missing-Job/unbound creation recovery, acceptance/integration, historical ancestor attribution and real image qualification remain unfinished. Production dispatch gates stay disabled; the full adoption goal remains active. The earlier default-parallel etcd timeout remains unresolved.

### Recover bound Task attempts with missing Job and output (2026-09-23)

Normal completion now persists an immutable Unknown outcome when the original bound Job and usable output are absent. It does not fabricate an output artifact. Before the initial Unknown write, authority checks reverify retained-output absence, retained input, original Project Lease, Task identity, original Pod termination and Job absence. Once Unknown is durable, retries preserve its timestamp and decision, wait for any original Job to stop and reject replacement Jobs. Usage retains the reservation floor and retained custom endpoint identity/floor when configured. Normal interrupted accounting recovery releases coverage only after settlement.

Session 50789 reproduced the missing recovery path: completion returned task output fallback Job absent before terminal publication (20.021s). Session 34603 passed the initial fix (20.639s). Expanded session 97139 passed two selected API specs out of 439 (31.634s): known output remains exactly 37 cents; missing evidence records Unknown with nil output, charges 250 cents once and increments unknown-cost count once; original active Pods delay recovery and replacement Jobs are rejected. Both paths exercise lost terminal response, committed charge response and pending-record cleanup. Pipeline 74337 exited 0 (final chunk 6a9efe): lint zero issues, generation/formatting/vet, serialized tests (controller 164.005s, systemloop 10.290s, webhook 7.841s), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-missing-output.json.

Uncertain creation without an observed Job UID remains unfinished. Custom endpoint attribution/floor is implemented but not qualified by this API fixture. Normal dispatch gates, acceptance/integration, historical ancestor attribution and real executor/image qualification remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Recover disappeared Jobs after unbound creation responses (2026-09-23)

Normal Task completion now considers reserved attempts with a dispatch timestamp but no recorded Job UID. A bounded authoritative absence proof shares protected canonical execution identity checks with bound completion, requires Job absence twice, fences Task version and refuses any candidate Pod by owner/name or current/missing-attempt Task label. Candidate terminal Pods also require identification or cleanup. Surviving unbound Jobs produce an explicit identification error; they are never adopted, activated or recreated by this recovery path. Once absent, the existing immutable Unknown and interrupted-accounting path settles without fabricating Job UID or output.

Session 76565 reproduced reconciliation skipping the unbound terminal transition (19.891s). Session 56995 passed the real API fixture (one of 440 specs, 20.175s): lost committed suspended Job creation response, surviving Job rejection, candidate Pod delay after disappearance, immutable Unknown with empty Job UID, replacement Job rejection, terminal/charge/pending-clear faults, exactly one 250-cent charge and unknown-cost increment, then reservation release. Unit session 86072 passed ten absence cases (1.442s); session 9753 passed the expanded eleven cases plus bound stopped-execution regressions (1.978s), then lint rejected duplicated Job-kind literals. Reused the existing constant in the new test. Pipeline 5597 exited 0 (final chunk 4f27cc): lint zero issues, generation/formatting/vet, serialized tests (controller 180.698s, systemloop 10.375s, webhook 8.189s), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-unbound-output.json.

Existing unbound Job identification/recovery remains unfinished; candidate Pods retain coverage pending identification or cleanup. Normal dispatch gates, acceptance/integration, historical ancestor attribution and real executor/image qualification remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Recover surviving suspended Task Job accounting identity (2026-09-23)

Normal completion now identifies a surviving unstarted suspended Job after a lost create response. It checks protected canonical Task identity, exact Job owner/name/namespace, original accounting obligation, retained input and Project Lease, then records the observed Job UID and Running receipt through the execution store while fencing Job version. It never creates or activates a Job. Full Job-spec, credential and current admission checks remain independent requirements before activation.

Session 71884 reproduced the prior explicit identification error (19.029s). Session 58255 passed two selected API specs out of 441 (31.731s): a lost committed identity response recovers into the bound path with the Job still suspended and no activation annotation; fixture-authorized activation and normal interrupted completion then succeed; disappeared unbound attempts still settle Unknown. Unit session 39464 exposed overly broad rejection of Kubernetes Suspended=True (1.489s). Allowed that condition while rejecting other true execution conditions; the API fixture now includes it. Pipeline 55754 passed all twelve identity cases (1.560s), then exited 0 (final chunk 18945a): lint zero issues, generation/formatting/vet, serialized tests (controller 187.908s, systemloop 10.357s, webhook 7.794s), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-job-identity-recovery.json.

This is accounting identity recovery, not execution authorization. Started/deleting unbound Jobs and Jobs appearing after durable Unknown remain held for separate recovery. Normal dispatch composition, acceptance/integration, historical attribution and real executor/image qualification remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Retain immutable Task ancestry in execution inputs (2026-09-23)

New Task snapshots use version 2 and retain the authoritative Project-to-containing-Stage ownership chain in the immutable Git input. Strict decoding rejects missing/excessive depth, broken parent continuity, cyclic/reused identity and the wrong containing Stage. Existing version 1 inputs remain readable without ancestry proof; canonical bytes and execution-envelope reconstruction remain compatible. Current dispatch comparison requires a fresh version 2 snapshot.

Session 52856 reproduced missing versioned ancestry (exit 1, 0.934s). Session 20120 passed the focused nested fixture and legacy compatibility checks (1.179s). Expanded session 99263 passed Git reopen/callback mutation retention checks (1.010s), then lint rejected one capitalized error string. Corrected that string. Pipeline 66998 exited 0 (final chunk 92b648): lint zero issues, generation/formatting/vet, serialized unit/envtest suite (controller 188.550s, Stage 4.174s, systemloop 10.333s, webhook 7.299s) and no-aggregate verification. Evidence: evidence/stage-task-input-ancestry.json.

This provides retained ownership evidence, not historical usage indexing or ancestor budget enforcement. Those, normal dispatch composition, acceptance/integration and real executor/image qualification remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Retain exact charged cost on the Task attempt receipt (2026-09-23)

Stage Task settlement now copies the exact per-attempt charge from Project pending usage into optional `StageTaskExecution.settledCostCents`, atomically with the Task acknowledgement and cumulative Task cost update. The field is nonnegative, requires acknowledgement and is immutable for the same execution. Recovery rejects a conflicting pending amount without clearing the transaction or modifying the Project tally. Missing historical attribution stays missing; an explicit zero remains distinguishable. This is evidence of the existing charge, not another tally.

Session 7273 reproduced missing attribution at twelve interrupted-write cases (exit 1, 1.281s). Session 97761 regenerated manifests/deepcopy and passed settlement tests (1.310s), including 250 cents on the attempt versus 350 cents cumulative. Session 43295 passed zero-charge, historical absence and conflicting-pending cases (2.437s). Pipeline 64667 passed execution-store tests (1.553s) and the selected real API Job-binding/publication fixture (9.798s), including lost charge-response recovery and API rejection of altered/removed/unacknowledged cost. It then exited 0 (final chunk 40b73a): lint zero issues, generation/formatting/vet, serialized unit/envtest (budget 5.688s, controller 186.371s, Stage 4.132s, systemloop 10.300s, webhook 7.142s), and no-aggregate verification. Full completion fixtures assert retained known and Unknown charged amounts. Evidence: evidence/stage-task-settled-cost.json.

Receipt archival before deletion/replacement, historical enumeration and ancestor budget enforcement remain unfinished. Current API receipt retention alone does not preserve costs after Task deletion. Normal dispatch composition, acceptance/integration and real executor/image qualification remain unfinished; production dispatch stays disabled and full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Archive acknowledged Task settlements during normal completion (2026-09-23)

Normal completion now retains a bounded strict settlement artifact containing original ownership, input-bound ancestry and the acknowledged execution/charged amount. Its immutable per-attempt Git reference has the retained input commit as sole parent and never moves the work branch. The writer fences Task identity/version/receipt and requires Project Lease, accounting protection and cleared pending transaction checks. Settled retries recover missing archival before releasing local coverage. The reader requires no live Task or Stage and distinguishes absent references from corrupt retained objects. Historical receipts without a charged amount remain unattributed.

Session 63006 reproduced missing archival in normal missing-output completion (one of 441 API specs, exit 1, 21.108s). Session 78371 passed selected known/missing-output completion fixtures after integration (32.782s). Unit session 40202 passed recovery/deletion/reopen cases (1.231s). Expanded session 75219 passed eight archive scenarios including retained-object corruption (1.277s), then lint required handling reader Close and splitting writer complexity. Corrected both. Pipeline 51095 exited 0 (final chunk 3b63b3): lint zero issues, generation/formatting/vet, serialized unit/envtest (controller 183.752s, Stage 4.024s, systemloop 10.507s, webhook 7.743s) and no-aggregate verification. Full completion fixtures now read the archive and assert exact execution/ancestry. git diff --check passed. Evidence: evidence/stage-task-settlement-archive.json.

Deletion and attempt replacement still need to require archival before discarding current receipts. Historical enumeration, ancestor budget enforcement, normal dispatch composition, acceptance/integration and real executor/image qualification remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Require retained settlement before Task attempt replacement (2026-09-23)

The Task execution store now requires the exact predecessor settlement archive before replacing an existing execution ID. It verifies the entire retained execution against current status before and after the caller's final authority check, immediately before the status write. The intent writer supplies its repository. Missing or changed evidence cannot discard the predecessor; first publication and updates within an attempt retain their existing requirements. Historical missing charged-cost attribution is not invented to permit replacement.

Session 72631 reproduced unarchived replacement (exit 1, 1.016s). Session 12215 passed explicit execution/admission suites (1.666s), including ten real-Git replacement scenarios: direct store/intent success, committed response loss, missing repository/archive, changed charge, archive removal during the final check, stale owner and historical missing amount. Pipeline 65501 passed the selected real API fixture (20.129s): missing repository causes no write; archived replacement survives a lost committed response with one write, leaves the new intent unreserved/unsettled and preserves the old charge without changing Project spend. It then exited 0 (final chunk 63e25c): lint zero issues, generation/formatting/vet, serialized unit/envtest (controller 182.152s, Stage 4.435s, systemloop 10.002s, webhook 7.189s) and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-replacement-archive.json.

Fixture authorization covers receipt replacement only; current dispatch gates remain mandatory and normal dispatch composition remains unfinished. Deletion still needs archival before finalizer removal. Historical enumeration, ancestor budget enforcement, acceptance/integration and real executor/image qualification remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Require Task archive before accounting-finalizer removal (2026-09-23)

Reserved Task deletion now carries its Project cleanup Lease through settlement, archival and finalizer removal. It archives the exact acknowledged charge before releasing local coverage, then rechecks the current deleting Task/version, matching archive, protected original Project, cleared pending transaction and Lease before removing protection. Unavailable evidence holds Task and Project cleanup. Matching archives are reused after author configuration changes; conflicting or corrupt receipts remain errors. Unreserved prepared work keeps its existing cleanup path.

Cleanup fixtures now retain internally valid input in real Git, modeling cleanup after parent removal rather than live admission. Session 8609 reproduced absent archives in all three API scenarios (exit 1, 11.473s). Initial API session 27209 passed after integration (12.106s). Session 50421 exposed fixture root-wiring compile errors, corrected before rerun. Session 71877 reproduced matching-archive failure after author change (exit 1, 1.245s); fixed archive reuse. Pipeline 44522 passed archive tests (1.313s), deletion unit fixtures (1.442s) and expanded API cleanup (11.882s): lost committed charge, unavailable archive storage after acknowledgement, retained finalizers/local coverage and waiting Project, then storage restoration, one charge and readable zero/250-cent archive after Task deletion. It exited 0 (final chunk 6cbeb2): lint zero issues, generation/formatting/vet, serialized unit/envtest (controller 184.288s, Stage 4.504s, systemloop 10.137s, webhook 7.274s) and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-deletion-archive.json.

Unreconstructible historical attribution now holds cleanup rather than silently erasing evidence. Historical enumeration, ancestor budget enforcement, normal dispatch composition, acceptance/integration and real executor/image qualification remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Enumerate retained Task charges and derive ancestor views (2026-09-23)

Added read-only settlement inventory with explicit accepted-receipt and reference-processing bounds, strict canonical reference/owner/input validation, stable detached results and before/after reference-map comparison. Its freshness check detects later additions, removals or changes. Ancestor cost views count each archived attempt once by original ownership and return no partial total for overflow or missing historical ancestry. These overlapping views are not additional Project charges.

Session 13978 passed inventory/projection regressions (2.076s): two removed attempts produce 287 cents per original ancestor and zero for an unrelated Stage; mutation of returned data does not alter inventory; wrong scope, aliases, symbolic/corrupt refs, limit excess, cancellation and mid-read changes fail closed. Pipeline 75649 passed API cleanup inventory after Task/Project deletion (9.700s), then lint requested fixture slice preallocation. Corrected it. Pipeline 73381 exited 0 (final chunk faacc4): lint zero issues, generation/formatting/vet, serialized unit/envtest (controller 182.245s, Stage 4.322s, systemloop 10.065s, webhook 7.666s), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-settlement-inventory.json.

Inspection of go-git v5.19.0 filesystem ReferenceStorage.IterReferences showed that it preloads the full reference slice. Processing/result bounds therefore do not establish an end-to-end allocation bound. This remains explicit unfinished work before dispatch integration. Admission must also reconcile live/pending/unarchived charges and outstanding reservations under the Project Lease; ancestor budget enforcement is not complete. Normal dispatch composition, acceptance/integration and real executor/image qualification remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Bound native settlement reference scans without preloading (2026-09-23)

Replaced the preloading Git reference iterator with native-root scans of fixed-depth settlement directories and streamed packed references. Native filesystem identity is verified; common-directory, reftable and non-native layouts fail explicitly. Loose references override packed records. Byte, line, directory-entry, depth and receipt limits apply before unbounded reference-list allocation; regular-file identity/size/time and directory identity/time checks reject changed reads. Existing full-reference snapshot comparisons remain. This bounds the native reference enumeration path, not every Git object/pack decoding operation.

Session 6754 reproduced use of the forbidden preloading iterator (exit 1, 0.814s). Session 92885 passed focused inventory/native-scan checks (8.952s), including 16385 actual directories and malformed/symbolic/symlink/oversized/unsupported layouts. API pipeline 16296 passed cleanup after actual Git reference packing with identical historical receipts (11.153s). A compatibility check in session 19671 exposed rejection of blank packed-ref lines accepted by Git (exit 1, 2.664s); fixed and passed session 34012 (2.560s), with blank lines still counted toward bounds. Pipeline 16296 then exited 0 (final chunk 377ec9): lint zero issues, generation/formatting/vet, serialized unit/envtest (controller 182.045s, Stage 11.713s, systemloop 10.568s, webhook 7.303s) and no-aggregate verification. Final focused lint 71681 passed with zero issues after the compatibility edit. git diff --check passed. Evidence: evidence/stage-task-settlement-reference-scan.json.

The previously recorded native reference-preloading gap is closed for the supported standalone filesystem layout. Inventory admission integration, live/pending/unarchived charge reconciliation and ancestor budget enforcement remain unfinished, as do normal dispatch composition, acceptance/integration and real executor/image qualification. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Combine live and archived acknowledged Task costs (2026-09-23)

Added a bounded read-only union of retained settlement receipts and current settled Task receipts. Matching copies count once; exact-charge or execution conflicts, archived attempts claiming to be unsettled, missing acknowledged costs and pending Project usage fail closed. Deleting owners remain included and archived charges survive removed Tasks. Final checks reread complete Project membership and compare identities/resourceVersions plus the effective archive reference map, including additions/deletions that do not change Project status.

The initial regression failed compilation before the new reader existed (chunk 598827); this was a missing feature, not a reproduced runtime defect. Focused session 43080 passed (1.809s). Expanded session 26659 passed 14 new cases within TestTaskContainingAdmission (2.139s), using real Git and a fake API reader with explicit list versions. The same pipeline exited 0 (final chunk ba1a54): lint zero issues, generation/formatting/vet, serialized unit/envtest (controller 186.980s, Stage 12.318s, systemloop 10.203s, webhook 7.626s), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-acknowledged-costs.json.

This does not establish completeness of unavailable historical charges, reconcile outstanding reservations or authorize admission. Those checks, ancestor envelope enforcement, normal dispatch composition, acceptance/integration and real executor/image qualification remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Attribute outstanding executor reservations to original ancestors (2026-09-23)

Added a read-only reservation view using existing Project reconciliation for durable Task receipts, Jobs and local amounts. It attributes leaf reservations through exact retained inputs, including old, deleting and terminal-unsettled Tasks, without requiring current parent objects. Duplicate amounts use max and durable role classification wins. Known non-executor amounts remain outside Stage executor views. Exactly acknowledged current attempts suppress stale local reservation copies; acknowledged charges must still be supplied separately. Missing attribution or evidence, pending transactions and incomplete recovery fail closed. Rechecks compare source versions, reconciled amounts, lanes and original ancestor totals without mutating accounting.

Session 62703 failed compilation before the new reader existed (missing feature, not a runtime defect). Session 14511 passed initial focused tests (1.799s). Expanded session 83494 passed 19 cases (1.919s), including real Git input variants for nested and missing legacy ancestry, actual Task/Job obligation deduplication, conservative local duplicates, coverage classification and changed-source invalidation. Focused API reads are fake with explicit list versions; these fixtures do not prove current admission authority. Pipeline 25364 exited 0 (final chunk fd12a6): lint zero issues, generation/formatting/vet, serialized unit/envtest (budget 5.550s, controller 190.381s, podjob 18.425s, systemloop 10.381s, webhook 7.058s; Stage cached pass), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-executor-reservations.json.

The next required composition combines acknowledged charges, these reservations and candidate estimates against every current ancestor envelope, with historical completeness checks and final authority fences. Normal dispatch composition, acceptance/integration and real executor/image qualification remain unfinished. Existing process-local map/Git object decoding allocation bounds are not newly qualified. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Compose current ancestor executor envelope enforcement (2026-09-23)

Added executor headroom checks that combine acknowledged charges, conservatively reconciled reservations and exactly one candidate estimate against every current ancestor ceiling. The controller input-validation path now calls this gate under its renewable Project Lease alongside current input, holds and capacity. Reserved candidates must already have coverage and supply zero estimate; prepared candidates supply a positive estimate. Exact ceiling equality is permitted. Candidate retained ancestry must match current ancestry, and final source/version checks repeat before return.

Added historical coverage verification: acknowledged attempts must form a unique contiguous sequence from one, agree with current attempt state, and sum exactly to every retained Task's cumulative executor tally. Missing evidence cannot silently imply zero cost. Deleted owners still rely on protected archival; missing entire histories or trailing receipts cannot be inferred without surviving final-attempt evidence.

Coverage session 84563 passed ten cases (0.828s). Expanded composition fixtures passed in session 65022 (2.050s), including one-level/nested ceilings, estimate boundaries, archived predecessor cost and missing historical receipts. API checks passed in 65022 (22.165s); explicit count capture 60486 executed 1/441 specs successfully (40.777s). The composed API gate rejected a 250-cent candidate at a 249-cent ceiling and accepted it at 250. Corrected an initial dependency-field compile error and refreshed a persisted fake Task before strict archival comparison. Lint then requested candidate-validation extraction, fixture preallocation and varied estimate calls; added API assertions for 251 and zero. Final pipeline 80902 exited 0 (chunk 80d89a): lint zero issues, generation/formatting/vet, serialized unit/envtest (budget 5.368s, controller 192.129s, Stage 11.997s, podjob 18.278s, systemloop 10.081s, webhook 7.470s), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-executor-headroom.json.

The executor-envelope gate is now composed into input validation, but normal reservation/Job dispatch still requires Project total headroom, accepted prerequisite integration and global worker limits. Acceptance/integration, real executor/image qualification and the full workbench adoption remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Compose all-role Project headroom with ancestor envelopes (2026-09-23)

The shared `CheckProjectHeadroom` now validates prepared estimates and existing reservations, and is used by both reservation publication and controller input validation. It retains Project accounting protection, current identity/version, pending/recovery guards, all-role reservations, effective caps and strict Project headroom semantics. Conservative reservation snapshots are compared twice; Task/Project versions are fenced. Checks neither publish money nor consume bypass. Project bypass does not waive Stage executor ceilings.

API session 66205 reproduced acceptance of a 250-cent Task under a one-cent Project cap (exit 1, 20.695s, 1/441 specs). Focused budget session 13243 passed three test groups with 42 subcases, including 13 new prepared-candidate cases (1.264s). Fixed fake metadata/status update setup. The new gate then correctly rejected the existing 200-cent planner-only fixture budget; retained that negative assertion, explicitly funded Task checks and restored the original cap afterward. API session 86693 passed 1/441 specs (21.633s), including non-executor reservations, Project cap rejection, read-only bypass and independent ancestor ceilings. Lint requested extracting the freshness helper for complexity 31. Final pipeline 71426 exited 0 (chunk 7d1f37): lint zero issues, generation/formatting/vet, serialized unit/envtest (budget 5.857s, controller 199.898s, systemloop 11.208s, webhook 7.003s; Stage cached pass), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-task-project-headroom.json.

Source inspection identified the next recovery regression: the existing-reservation branch writes its durable amount directly to local storage, potentially replacing a larger conservative local amount. Verify and address that before declaring the full reservation/dispatch path qualified. Normal publication, bypass claim/consumption, prerequisite integration, global workers, real executor/image qualification and the full workbench adoption remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Preserve conservative local coverage during receipt recovery (2026-09-23)

Closed the preceding recovery follow-up for Task and Stage-planner reservations. Existing receipt recovery and successful publication/readback now use an atomic maximum merge under the reservation-store write lock. The validated receipt determines Project identity and role, while a larger local amount survives. Known Project conflicts and negative local accounting return errors without mutation; unscoped coverage may be attributed. General reservation replacement semantics are unchanged. Durable amounts and settled charges are not increased by this local merge.

Session 13810 reproduced both roles lowering 900-cent local coverage to a 600-cent receipt (exit 1, 1.085s). Session 71351 passed the corrected recovery cases (1.225s). Race-enabled session 23604 passed eight role/amount cases, seven invalid/unscoped cases and 128 concurrent maximum merges (2.997s), including the resulting Project-headroom constraint. API session 8866 passed 3/441 cleanup specs (12.997s): recovery retains 500 against a 250-cent receipt without rewriting Task status, restores executor classification, rejects a 400-cent Project cap, retains coverage through interrupted settlement/archive failure, and still charges exactly zero/250 before final release. Pipeline 23604 exited 0 (chunk 820fa5): lint zero issues, generation/formatting/vet, serialized unit/envtest (budget 5.822s, controller 202.954s, podjob 18.767s, systemloop 10.642s, webhook 7.357s; Stage cached pass), and no-aggregate verification. git diff --check passed. Evidence: evidence/stage-reservation-recovery-maximum.json.

The identified maximum-preservation gap is closed. Normal Task reservation/dispatch composition, bypass claim/consumption, accepted prerequisite integration, global workers, real executor/image qualification and full workbench adoption remain unfinished. Production dispatch stays disabled; full adoption remains active. The earlier default-parallel etcd timeout remains unresolved.

### Share planner and Task bypass arbitration and recover Task release (2026-09-30)

Tracing normal reconciliation confirmed Stage Tasks still stop at admission observation and the combined dispatch-input checks have no runtime caller. Closed the shared bypass blocker before composing that path: Task admission can now atomically consume the existing Project one-shot grant into the same bounded annotation used by Stage planners. Exact reserved Task attempts retain the consumed grant during Project headroom rechecks. Both roles use shared bounded owner discovery for turnover; an unsettled, missing or conflicting owner holds turnover without consuming a fresh grant. Project bypass still does not waive ancestor executor envelopes or other admission gates. Read-only checks consume no grant.

Task completion/deletion now release their own grant after settlement archival under the cleanup Lease. A settled live Task with an existing archive still enters recovery when its claim remains. Release failure retains local coverage and accounting protection; retries preserve a different grant and never refund a consumed one-shot. Task release requires an acknowledged nonnegative exact charge, terminal state, cleared Project transaction and accounting protection.

Session 32848 reproduced the existing headroom rejection after an exact Task grant was consumed (exit 1, 1.269s). Final race session 8894 passed 10 top-level tests and 30 subcases (exit 0, 5.093s), including both role orders, lost claim/release responses, exact-attempt isolation, settlement turnover and changed/missing accounting authority. Final API session 91570 passed 4/442 specs (exit 0, 12.679s): three cleanup fixtures retained claims through interrupted settlement/archive failure and recovered committed release response loss, charging exactly zero/250 cents; a fourth manually prepared live archived attempt recovered pre-commit release failure without another charge despite its missing parent. Corrected fixture client typing, required monotonic status transitions and API-replaced receipt pointers. Source edits during an earlier lint run caused an analyzer line-number panic; kept sources fixed for the final checks.

Final lint session 62223 exited 0 with zero issues using `make -o "$PWD/bin/golangci-lint" lint-fix` and the verified installed repository custom linter. Full session 73591 exited 0 (final chunk 48e4fb): `GOFLAGS=-p=1 make test && make verify-no-aggregates`, including generation, formatting, vet and serialized unit/envtest; controller completed in 210.180s. Evidence and source hashes: [stage-task-bypass-arbitration.json](evidence/stage-task-bypass-arbitration.json). `git diff --check` passed.

This is component and cleanup evidence, not delivery of the recommended real Stage-to-Task milestone. Normal dispatch does not yet invoke Task claim admission. Accepted prerequisite integration/base selection, preparation/reservation/worker/Job composition, acceptance semantics, Kind execution and runtime-backed production browser verification remain unfinished. Production dispatch stays disabled and the full adoption goal remains open. F-93, the default-parallel etcd timeout, late/unbound Job recovery and Helm/release qualification remain unresolved.


### Compose normal Stage Task preparation and dispatch (2026-09-30)

The preserved prerequisite regression failed first: session 50865, exit 1, `go test ./internal/stage -run '^TestTaskContainingAdmission$/valid' -count=1 -v` prepared a dependent Task without accepted evidence. `NewTaskInput` now holds Task and containing-Stage execution prerequisites before intent or reservation. The positive accepted-receipt/integration-base path is still required; this is not a substitute for implementing it.

Normal Task reconciliation now composes independent-Task preparation, exact existing Git base, accounting finalizer, immutable input intent, current admission/approval/hold/capacity checks, ancestor executor envelopes and all-role Project headroom, reservation, shared planner/Task bypass, credential/PVC provenance, suspended Job creation, durable UID binding and activation under the original renewable Project Lease. The endpoint estimate can increase the reservation. A composed bypass recheck exposed an actual double-counting error after reservation; rechecks now add zero to the retained amount. The manager keeps Task dispatch disabled pending qualification. Execution observations and acceptance remain distinct conditions.

The manager's shared endpoint admission now serializes executor Job inventory and creation across Stage and legacy Projects, using the configured global executor ceiling. Suspended/deleting Jobs and terminal Jobs with active Pods retain occupancy; existing-slot equality is allowed. Final race session 47275 exited 0: `go test -race ./internal/stage ./internal/dispatch/podjob -run '^(TestTaskContainingAdmission|TestExecutorCapacity.*)$' -count=1 -json`, three top-level tests and 114 subtests. The worker-limit mutation (session 61500, exit 1) removed the overflow rejection through a Go overlay and failed both top-level worker tests plus four subtests, including simultaneous different-Project admission.

Final API session 68016 exited 0: `TIDE_STAGE_TASK_DISPATCH_EVIDENCE=/tmp/tide-stage-task-dispatch-run.json KUBEBUILDER_ASSETS=$PWD/bin/k8s/1.36.2-darwin-amd64 go test ./internal/controller -run '^TestControllers$' -ginkgo.focus='handles Task dispatch through Project reconciliation' -ginkgo.no-color -ginkgo.succinct -count=1 -v`, one of 443 specs, 20.919s. It starts from a normally materialized Task, retains an unrelated suspended executor, uses one available worker slot, and injects committed-response loss at intent, reservation, creation, binding and activation. Restart with an empty local reservation store restores durable coverage. Only one Task Job is created. Disabling new dispatch/recovery readiness and holding billing still allows stopped-output settlement and archive: exactly 41 Task cents beside the original 37 planner cents, no pending usage, no outstanding reservation, and unchanged 78 Project cents after Job deletion. The dependent Task has no intent or reservation. Retained identity/revision/attempt/Job/accounting snapshots: [stage-task-dispatch-api-run.json](evidence/stage-task-dispatch-api-run.json).

Fixture corrections were evidence-driven: initialized annotations, matched the fixture signing Secret, supplied the API's required terminal Job fields and used the Task attempt-ID output directory. The first full pipeline (session 38463, exit 2) ran 395 controller specs: 394 passed, one failed, 48 skipped. Earlier fixtures' retained Jobs correctly saturated this fixture's original one-worker cap. The test now observes the existing fleet and grants exactly one additional slot, while the absolute one-worker race tests and production ceiling remain unchanged.

Final lint session 94172 exited 0 with zero issues: `make -o "$PWD/bin/golangci-lint" lint-fix`. Final full session 12972 exited 0: `GOFLAGS=-p=1 make test && make verify-no-aggregates`, including generation, formatting, vet and the standard short unit/envtest tier. Controller time was 235.782s; 47 successful Go test packages (5 uncached, 42 cached). Passing Makefile output suppresses per-spec counts, so those package totals are not described as executed spec totals. `git diff --check` passed. Commands, results, source hashes and limitations: [stage-task-normal-dispatch.json](evidence/stage-task-normal-dispatch.json).

This advances delivery step 3 and supplies component evidence relevant to A09/A10. It does not pass runtime A01 or finish any broader acceptance row. Envtest has no Job controller or executor Pod; terminal status/output are fixtures, and root/child fixtures use the explicit schema-only webhook label. No real CLI/manager image/inference execution or production browser qualification ran. Accepted outcomes, integration/dependency base assembly, verification/approval/artifact acceptance, meaningful pre-commit interruption qualification, started/deleting unbound and late-Unknown Job recovery, full workbench qualification, import/coexistence/rollback and release readiness remain within the original goal. F-93 and the default-parallel etcd timeout remain unresolved. Production Stage creation/dispatch remain gated; steps 0–5 and A01–A19 remain open.


### Hold unaccepted prerequisites and scope worker inventory (2026-09-30)

The dependent-input regression in session 49418 failed before correction (exit 1). Input construction now checks Task and containing-Stage execution prerequisites before intent/reservation, and checks the independent Task's initialized Git base actually exists. Executor completion, artifact production and a Ready condition do not release this hold. This conservative guard still requires the positive revision-bound acceptance/integration implementation; it does not complete dependency execution. Final targeted session 38947 passed two top-level tests and 119 cases including parents (exit 0).

Full testing exposed storage/completion fixtures selecting a dependent Task by hash-name order. They now explicitly select the independent member. Shared worker testing also reproduced a namespaced installation querying the cluster-wide inventory (session 76616, exit 1). Endpoint admission now receives the manager's watch namespace, lists that namespace, rejects foreign candidates and retains cluster-wide behavior when unset. Race session 6778 passed three top-level capacity tests and seven occupancy subcases (exit 0).

The first full workflow ran 395 controller specs with three failures (session 33885, exit 2); after the reserved-bypass and fixture-selection corrections, session 43420 ran the same count with one capacity failure. Reassessment showed live Jobs retained by earlier shared envtest fixtures; the dispatch fixture now records initial occupancy and grants one additional slot without changing production ceilings. The identity-capture rerun (session 80462, exit 0) executed one of 443 registered specs and retained exactly one Job across intent, reservation, create, binding and activation interruptions. It settled 41 Task cents and 78 Project cents and left the dependent Task without an attempt. [Identity evidence](evidence/stage-task-dispatch-prerequisite-api.json) contains object UIDs, revisions, attempt, Job, worker baseline and accounting. These are API fixtures with synthetic terminal output, not real Pod execution or acceptance.

Final session 53374 exited 0: `make -o "$PWD/bin/golangci-lint" lint-fix && GOFLAGS=-p=1 make test`, zero lint issues, supported generation/formatting/vet and full serialized short unit/envtest workflow. Controller time was 225.361s; successful output does not emit executed spec counts. `make verify-no-aggregates` session 91897 passed. [Commands, results, source hashes and retained logs](evidence/stage-prerequisite-readiness-guard.json) record the failures as well as passing checks. Concurrent implementation edits were preserved.

This is partial delivery-step-3 evidence relevant to A09/A10; no complete acceptance row changes to PASS. Accepted prerequisite integration, independent verification, Stage acceptance, started/deleting unbound and late-Unknown Job recovery, actual CLI/manager/Kind/browser execution, import/coexistence/rollback and release remain unfinished. Stage creation/production dispatch stay gated. F-93 and the default-parallel etcd timeout remain unresolved. The full adoption objective remains active.


### Recover unbound Job identity and stop late Unknown work (2026-10-01)

Session 30417 reproduced rejection of started, activated, terminal and deleting original Jobs after their create response was lost (exit 1). Cleanup now binds accounting identity independently of activation. It verifies the exact protected attempt, original Job owner/UID/name, financial labels and immutable input under the original Project cleanup Lease. Stable UID/resource-version fences permit an observed deleting Job; activation still rejects deletion and retains its separate current-input/spec/credential/admission checks. Identity recovery creates or activates no work.

Expanded API fixtures interrupt identity binding before commit and after committed response loss, preserve the observed suspension state and then recover exact settlement. Session 68828 ran four specs with two failures, exposing the activation fence being used for cleanup and the fixture attempting completion before publishing terminal output. After those corrections, session 95493 ran four with one failure because the terminal fixture rewrote immutable Job completion time; preserved that original receipt. Session 83130 passed all four recovery variants (exit 0, 70.233s). The earlier fixture compilation error is recorded separately, not as runtime evidence.

Session 37096 reproduced a late active Job surviving an archived Unknown settlement (one API spec, exit 1), after correcting a nil-map fixture setup panic. Unknown recovery now authenticates and stops matching late Jobs and remaining original Pods, with bounded discovery, original Lease authority and per-write UID/resource-version preconditions. Ambiguous ownership, conflicting receipts and replaced bound UIDs hold instead of deleting unrelated work. Terminal evidence remains inspectable; neither the immutable terminal Task receipt nor its settlement archive changes. Unbound Unknown recovery before acknowledgement also stops late work without inventing a terminal Job UID. Missing exact acknowledged charges now hold coverage; restoring the previous silent-release behavior through a Go overlay failed session 98639 (exit 1).

Focused session 18587 passed seven top-level tests and 67 cases including parents (exit 0), including Job and Pod deletion interruptions before/after commit, lost/missing cleanup authority, ambiguous/orphaned candidates, changed scans and missing charges. Identity-capture session 83205 passed five of 446 registered API specs (exit 0, 122.538s). Six [API snapshots](evidence/task-recovery-api/) retain original Project/Stage/Task/revision/attempt and Job/Pod UIDs, resource versions, observed statuses, budget and archive references. Four recovered executor attempts each charged 37 cents and 74 Project cents including planning. The unbound Unknown attempt retained its 250-cent charge and 287 Project cents after late Job/Pod cleanup, with identical settlement archive commit. The fixture billing halt and disabled new dispatch did not strand cleanup.

Final lint session 85989 passed with zero issues. The first broad workflow, session 92036, failed (exit 2): a fixture expected the older replaced-UID error wording and the controller package reached its six-minute timeout without completing or emitting an executed-spec summary. Corrected the assertion after inspecting the actual error; session 97500 passed that exact missing-output API case (one of 446 specs, exit 0, 26.373s). Stopped only that timed-out run's orphaned envtest server PIDs 69484/69492; preserved older servers and another active test run. Repeated the full workflow after lint had finished. Session 22335 exited 0: `GOFLAGS=-p=1 make test && make verify-no-aggregates`, including supported generation, formatting and vet; controller 266.718s. Successful standard output suppresses per-spec counts, so package totals are not described as executed-spec totals. `git diff --check` passed. [Commands, source hashes, retained passing/failing logs and limitations](evidence/stage-task-unbound-unknown-recovery.json) retain both broad outcomes; a later pass does not erase the timeout. Private acceptance/input helper edits addressed observed lint findings while preserving concurrent implementation work.

This closes the demonstrated live-Task unbound-Job and late-Unknown gaps at component/API level. Deleting Task owners and orphan-worker capacity still require separate qualification. These are real API/Git checks with synthetic terminal Job output and a Pod API object, not real executor/inference execution, independent acceptance, a manager image or production browser evidence. No complete A01–A19 row becomes PASS. Task/Stage integration, independent verification and accepted outcomes, real CLI/manager/Kind/browser qualification, import/coexistence/rollback and release remain unfinished. F-93 and the prior default-parallel etcd timeout remain unresolved; the new broad package timeout is also retained. Production Stage creation/dispatch remain gated and the full adoption objective remains active.


### Stop late Unknown work while the Task owner is deleting (2026-10-01)

Session 70851 reproduced a deleting Task owner blocked by a nonterminal late Job after its original Unknown attempt had already settled (one API spec, exit 1). Split accounting identity from live activation identity: cleanup can authenticate the deleting original Task and exact retained input under its original Project cleanup Lease; activation still rejects deletion. Deletion now discovers and stops matching late Jobs/Pods before accounting-obligation checks. Unknown receipts never acquire a late Job UID or alter their exact charges/settlement archives. The finalizer remains until workload cleanup and accounting recovery finish. Session 45109 exercised that recovery successfully but failed when parent fixture cleanup deleted the already-removed Task; corrected the fixture to ignore NotFound.

Focused session 46317 passed eight top-level tests and 58 cases including parents (exit 0), covering deletion authority and existing activation/stopped-execution safeguards. Lint initially found one complexity issue; extracted the cleanup step, and session 4282 passed with zero issues. Session 91486 passed five of 446 registered API specs (exit 0, 79.049s), retaining seven [immutable current snapshots](evidence/task-recovery-current-20261001/) for unbound, started, terminal and deleting Job identity recovery, original Unknown settlement, live-owner late cleanup and deleting-owner late cleanup. This includes actual API/Git operations and injected write failures, with synthetic workload completion rather than executor execution.

Broad session 12910 exposed a real recovery regression: 399 of 447 specs executed, 397 passed and two failed (48 skipped; exit 2, controller 293.677s). The new original-Git-input preflight prevented acknowledgement of already committed Project pending usage while archive storage was unavailable. Corrected the sequence to discover late workload first and require original Git evidence before actual destructive writes. With no late workload, pending-usage acknowledgement can recover before archive access. Session 14279 passed all five selected cleanup/unbound API specs (exit 0, 27.227s), including both outage cases and late cleanup with a deleting owner.

Evidence finding E-01: session 36801 reused the previous capture directory, replacing two earlier raw snapshot files. Those original bytes are not recoverable; their raw-file references are explicitly invalidated in [the earlier recovery evidence](evidence/stage-task-unbound-unknown-recovery.json), retaining original fingerprints and recorded identity scalars without reconstructing raw evidence. Task-UID-specific filenames and exclusive creation now reject collisions. Session 91486's seven fresh, complete captures supersede the lost raw identity evidence; the loss remains disclosed.

Final session 81525 passed lint with zero issues but the required full unit workflow exited 2 after another six-minute controller package timeout. It registered 447 specs without completing a Ginkgo result/count; 46 other Go packages passed. The timeout stack was in a legacy tidepool AfterEach's cleanupTask Update, using an unbounded background request. Another full workflow overlapped; this is observed context, not an established cause or finding closure. All seven target source hashes were unchanged across this run. Stopped only its orphaned envtest server PIDs 81605/81619 after confirming their original parent and PPID 1; preserved older and external test processes. Independent `make verify-no-aggregates` and `git diff --check` passed (exit 0). [Exact commands, outcomes, source hashes and integrity correction](evidence/stage-task-deleted-owner-unknown-recovery.json) retain the full history and logs.

Deleting-owner late Unknown recovery is verified at focused component/API level; broad unit qualification remains failing on timeout. No complete acceptance row becomes PASS. The full delivery steps 0–5 and A01–A19 objective remains active. Production Stage creation and dispatch remain gated. Real accepted Task/Stage execution, CLI/manager/image/Job-controller/inference/browser qualification, orphan-worker capacity, import/coexistence/rollback, packaging, F-93 and the default-parallel etcd timeout remain outstanding.


### Retain Task acceptance and prepare from accepted prerequisites (2026-10-01)

The accepted-input reproducer (session 81166, exit 1) still rejected a dependent Task after complete retained acceptance evidence existed. New acceptance receipts now bind the exact executor input/output, immutable acknowledged settlement, candidate/base/integrated Git ancestry, independent verification identity, every authored command exit and required artifact bytes. Retention requires current sealed containment, revision approvals, policy, integration branch and a mandatory callback authenticating the original Project Lease and independent stopped check/integration Jobs. A nil callback fails closed. Retry after committed retention response loss preserves the exact receipt; executor termination, output and settlement remain separate facts. The callback is still synthetic in these fixtures; no production controller supplies the independent Job path yet.

Version-3 Task inputs now pin accepted Task prerequisites from the Task and all containing Stages, with declaring scope, exact target UID/revision, receipt and integrated commit. Preparation chooses a qualified accepted checkpoint containing every prerequisite before intent or reservation. Missing/conflicting/currently invalid evidence holds work; incomparable checkpoints require separately qualified combined integration. Stage-targeted accepted dependencies remain held. Historical version-1/2 snapshots retain their original bytes and remain readable for accounting/recovery.

Session 3863 reproduced preparation without usable checks (exit 1). Session 17894 reproduced four Task-level acceptance invalidations being ignored (exit 1): verification True/Unknown, rescope hold and verification-halted phase. Current acceptance now observes these holds while historical receipts remain readable. Session 28448 reproduced the controller publishing a batch despite its second Task lacking checks (one of 447 API specs, exit 1). The controller now validates every Task's complete acceptance contract before plan publication and again before materialization/sealing. Session 20274 passed that exact API case (exit 0, 13.197s): no plan, pending/admitted revision or Tasks, while original planner accounting settled exactly 37 cents. Identity-capture session 19467 passed one of 447 specs (exit 0, 25.483s); [its API snapshot](evidence/stage-task-contract-publication-fixture.json) retains Project/Stage/parent revision/planner attempt/Job UID, zero batch writes, settled usage and cleared reservation.

Final race session 80641 passed three top-level tests and 175 subtests (exit 0, 13.763s). It exercises exact receipt/provenance rejection, lost retention responses, current revision/policy/branch invalidation, Task holds and strict prerequisite snapshot bindings. The failed-command mutation (session 86265, exit 1) removes exit-code rejection through a native Go overlay and demonstrates invalid acceptance being retained; production source was unchanged. Capture session 97018 passed one top-level test and 40 subtests (exit 0, 4.268s), retaining the [receipt/dependent input snapshot](evidence/stage-task-acceptance-fixture.json) and actual [fixture Git repository](evidence/stage-task-acceptance-retained-repository.tar.gz). Native `git show` confirmed the archived acceptance blob's SHA256 and parsed record match the snapshot. These are fake API/authority/check outcomes with real immutable Git objects, not real executor/check Jobs or command execution. Earlier capture bytes remain in a separate initial snapshot.

Three shared-working-tree broad runs failed and remain retained. Session 84872 ran 398/446 controller specs (397 passed, one failed, 48 skipped) against an older recovery-error assertion. Session 11483 ran the same counts and failed the newly added deleting-owner late-Unknown recovery case. Session 95383 ran 399/447 (397 passed, two failed, 48 skipped); existing started/deleting cleanup fixtures failed settlement acknowledgment while repository storage was unavailable. Concurrent deletion code changed after that run; focused session 76117 then passed both cases (exit 0, 10.838s). Preserved those independent corrections; this acceptance work did not implement or claim them. Corrected the initial interpretation of the third failure after inspecting its exact assertion. No-aggregate commands chained to those failed unit runs did not execute.

After the third broad failure, reassessed the changing-tree approach and copied a fixed source snapshot rather than repeating the same workflow against evolving files. Session 32165 exited 0 in `/tmp/tide-task-acceptance-check-ot79e90k`: `make -o "$PWD/bin/golangci-lint" lint-fix && GOFLAGS=-p=1 make test && make verify-no-aggregates`, including supported generation, formatting, vet, zero lint issues and the complete serialized short unit/envtest tier. All 47 successful Go packages were uncached; controller completed in 269.431s. Passing standard Make output suppresses executed Ginkgo spec counts; package totals are not spec totals. None of the snapshot's 4,229 recorded files changed during checks, and all 17 acceptance source files still match the workspace. Relative tool aliases caused the snapshot's Make helper to reinstall controller-gen and setup-envtest; actual tool modules are recorded, and API binaries remained 1.36.2. This is a passing fixed-source workflow, not a claim that the earlier mutable-working-tree runs passed. `git diff --check` passed. [Commands, exits, counts, source hashes, retained logs, source archive and limitations](evidence/stage-task-acceptance-prerequisites.json) preserve the complete evidence chain.

This supplies partial delivery-step-3 component evidence relevant to A07/A09/A10; no complete A01–A19 row becomes PASS. The native verifier already emits `gate-output.json`, but authenticating its independent Job/input/checked commit, integrating acceptance, verifier accounting, Stage criterion/child/no-work acceptance and repair/rescope remain required. Real CLI/manager/image/Job-controller/inference/Kind/browser qualification, orphan-worker capacity, import/coexistence/rollback, deprecation and release remain unfinished. Production Stage creation and dispatch stay gated. F-93, the default-parallel etcd timeout and separately recorded broad package timeouts remain unresolved. The full delivery steps 0–5 and A01–A19 objective remains active.


### Retain shared worker occupancy after executor Job deletion (2026-10-01)

Session 73501 reproduced admission exceeding the shared worker ceiling while original executor Pods survived Job deletion or a terminal Job still had a running Pod (two test groups, 17 cases including parents, exit 1). The same run proved unavailable, continued and oversized Pod inventories were ignored. Shared manager admission now scans namespace-scoped executor Pods alongside Jobs, bounded at 4096. Each original namespace/name/Job UID owns one slot across its Job and surviving nonterminal Pods; multiple Pods do not duplicate that slot, while a replacement Job UID owns a separate slot. Missing or conflicting owner identity holds admission. Suspension/deletion occupancy, exact existing-Job recovery fences and the manager list/create mutex remain in place.

Race session 72945 passed five top-level worker tests and 27 cases (exit 0). Expanded the meaningful conflicting-identity cases; session 31427 passed five groups and 30 cases (exit 0, 8.806s), including concurrent Project admission, retained occupancy, namespace isolation, active/deleting/unknown orphans, stopped Pods, replacement UIDs and failed/bounded inventory reads. These are fake-client/race checks, not executed Kind workloads.

Lint sessions 41308 and 46433 exited 2 before analysis with the package-loader error “no go files to analyze”; `go list` still resolved the packages, and a separate linter cache did not cure it. With approved normal Go-cache access, diagnostic session 73181 loaded/analyzed the packages and reported one repeated Job-kind literal (exit 1). Consolidated that private constant. Final sequenced session 97198 exited 0: `GOLANGCI_LINT_CACHE=/tmp/tide-executor-orphan-lint-cache make -o "$PWD/bin/golangci-lint" lint-fix && GOFLAGS=-p=1 make test && make verify-no-aggregates`. Lint reported zero issues; supported generation/format/vet, all Go packages and no-aggregate validation passed, with controller 269.022s. Successful standard output gives no completed per-spec count. No competing controller run was observed at this run's start. Target worker and deleting-owner source hashes remained unchanged. [Commands, executed focused counts, source hashes and raw logs](evidence/stage-executor-orphan-capacity.json) retain the red/green history. This later pass also broadens verification of the preceding deleting-owner correction; it does not close earlier timeout findings.

The next real-data inspection verified that the dedicated `tide-workbench-read` Kind cluster survives, but the historical local kubeconfig context, temporary browser script and dashboard on port 8086 do not. Used a private temporary kubeconfig without modifying local configuration. Read-only API inspection observed only legacy `workbench-read/read-project` UID `9c35fb1c-bb99-404f-9708-83ac9db063db`, and Stage CRD UID `601ad497-e25d-4bd3-b829-3b5a6d79f7e8` with zero Stage resources. Source inspection found production scope membership/workflow/inspector still walk legacy containers; native Stage workbench adapters remain unfinished. No new browser observation or Stage execution acceptance is claimed.

Shared orphan executor occupancy is fixed at component level. Named-endpoint orphan concurrency has a separate inventory and still needs qualification. Task/Stage integration, independent verification and accepted completion, real CLI/manager/image/Job-controller/inference/browser execution, native Stage read services, import/coexistence/rollback and release requirements remain open. F-93, default-parallel etcd timeout and prior broad package timeouts remain unresolved. No complete A01–A19 row becomes PASS; production Stage creation/dispatch stay gated and the full adoption goal remains active.


### Re-establish actual workbench browser observations (2026-10-01)

Applied the existing redesign-existing-projects audit skill to the current interface, subordinate to the accepted dense workbench contract. No UI source or design changes in this check. Built the current dashboard into `/tmp/tide-workbench-adoption-current-dashboard` (session 32025, exit 0; SHA256 `7e95438d0d0aaf482092d20a8c8a85be1cfb08e0ec0ac026fe549e7ef76d85b8`). Started it with explicit 10000/5000-cent dashboard installation defaults and only the private temporary kubeconfig for dedicated `tide-workbench-read`; no local configuration or Kubernetes objects changed. Historical localhost port 8086 first refused connection (curl exit 7); the newly built server then served real endpoints.

Used installed Chrome with an isolated temporary profile and its local debugging protocol; no dependencies added, API interception or Kubernetes mutations. Browser session 18130 exited 0, loaded the retained legacy Project at 1440×960, 1280×800 and 390×844, and captured [DOM, source hashes and screenshots](evidence/production-read-current-observations.json). Visually inspected all three images. Desktop shows the default six panes with five retained role-labelled dispatches; fit-zoom graph labels are small. Mobile provides one pane and access controls. Document widths equal viewport widths in all three observations. This is a two-Task/five-agent retained legacy read fixture, not the required eight-agent or native Stage runtime acceptance fixture.

Session 40194 exited 0 after clicking the visible executor row's exact Pod source. Unpinned panes selected Task UID `1d41c471-1a41-4ad7-aa31-ab6f45c9b1f2`, Job UID `06a30584-1ad9-4370-8499-272876ae2b92` and Pod UID `531aaf3e-5454-416e-a8d6-dce275c95b3d`. [Observed browser identity, dispatch inventory, accessible tree and screenshot](evidence/production-read-current-executor-selection.json) show Logs bound to container `executor`, two actual fixture log lines and `Ended` state. Visually inspected the selected screen. Chrome's accessibility tree exposes the named main, Pane access navigation and all six named pane regions; the earlier narrow DOM selector omitted implicit section landmarks and must not be interpreted as a missing-region finding. A separate reload with Runtime console-call, exception and browser Log capture enabled ran ten seconds (session 64181, exit 0); [console record](evidence/production-read-current-console.json) retains the observed events.

These observations restore current real-endpoint legacy browser evidence and an exact supported log selection, with retained executable/source/screenshot hashes and procedures. They do not qualify native Stage read services, accepted executor/Stage outcomes, all utility/layout/accessibility/error interactions or any complete A01–A19 row. Native Stage membership/workflow/inspection/accounting services and the real accepted Stage-owned Task milestone remain unfinished. Production Stage gates remain closed; the full adoption objective remains active.


### Publish verified Task integration checkpoints with recoverable acceptance (2026-10-01)

Session 59494 reproduced the missing publication step (exit 1): the existing receipt writer rejected a fully checked checkpoint because the Project branch still pointed at its base. Its initial permission-limited attempt executed no tests. Added `TaskAcceptancePublisher` to validate the original settled executor input/output/charge, current sealed containment, approvals, policies, holds and mandatory independent authority before moving a direct Project branch with compare-and-set. An unrelated or raced head and a conflicting retained receipt hold publication. An already containing descendant stays in place. Configuration is validated before branch mutation, callback inputs are isolated, and Task/Project/Stage resource versions are fenced after authority checks. Receipt retention now also fences that original ancestry after its callback. This library neither executes checks nor marks Task or Stage success; no production controller invokes it yet.

Session 74203 passed the original publication case (one top-level test and three subtests including parents, exit 0). Expanded fixtures cover failed commands, missing artifacts/settlement, reused executor Job identity, missing/rejected authority, invalid author, changed Task/Project, cancelled contexts, symbolic branches, raced heads, retained conflicts and descendant preservation. Session 49456 removed the post-authority ancestry fence through a test-only Go overlay and failed the Project-change regression (exit 1), demonstrating that check can detect the defect. The overlay did not modify production source. Corrected one fixture compile error that referred to a nonexistent TaskInput field; its failed build and passing correction remain retained.

A lost response after branch advancement leaves acceptance absent and does not supply accepted prerequisite work; retry retains the exact receipt. A lost receipt response preserves its immutable identity on retry. Capture session 69472 passed (one top-level test and three subtests, exit 0), retaining [promoted but unaccepted state](evidence/stage-task-publication-promoted-unaccepted.json), [accepted state after retry](evidence/stage-task-publication-accepted-after-retry.json) and the [actual fixture Git repository](evidence/stage-task-publication-retained-repository.tar.gz). Both snapshots retain head `a75c826b24dc7fdd31513949755fa879ac34cdfc` and synthetic 37-cent executor settlement. Native `git show` verified acceptance commit `f5dec5160de6c1afccc39da0aa696d6e2c88ede6` and blob SHA256 `61cdeb832a956b8a5bcdac0d7a8b0e53a1df206afc1ded7d78258f8ca5901317`. API/authority and check outcomes are synthetic; these are real immutable Git operations, not manager/check-worker execution or Project-cost qualification.

Race session 9250 passed the whole Stage library: 190 top-level tests and 742 subtests including parents (exit 0, 35.593s). The later native-check evidence component was preserved and its observed complexity finding resolved by extracting terminal validation; wrapped six observed long fixture lines without changing their behavior. Session 57218 passed the current focused acceptance/contract/native-check cases (two top-level tests, 199 subtests, exit 0, 16.752s). No additional tests were fabricated for those formatting edits.

Full lint attempts retained four distinct failures: session 7660 captured temporarily undefined fixture helpers during concurrent work; session 5995's copied snapshot lacked the ignored embedded demo fixture; session 80835 reported eight actual lint issues; session 72210 captured a temporarily duplicated helper during interleaved edits. After the third unsuccessful attempt, inspected and corrected the concrete findings rather than repeating unchanged commands. Materialized the snapshot's existing demo fixture through `make demo-fixture`. Following the helper collision, added a compile/race preflight before full lint; session 98101 passed two top-level tests and 199 subtests (exit 0, 16.004s). Preserved the concurrent implementation and qualified a fixed source copy. The initial [source archive](evidence/stage-task-publication-qualified-source.tar.gz), [five-file correction archive](evidence/stage-task-publication-qualified-corrections.tar.gz) and [final source manifest](evidence/stage-task-publication-final-source-manifest.json.gz) retain exact bytes; all 3,840 regular archived source/fixture files matched the final manifest.

Final sequenced session 67444 ran `GOLANGCI_LINT_CACHE=/tmp/tide-task-publication-snapshot-lint-cache make -o "$PWD/bin/golangci-lint" lint-fix && GOFLAGS=-p=1 make test && make verify-no-aggregates` in the fixed copy. Lint passed with zero issues. Supported generation, formatting and vet ran with envtest Kubernetes 1.36.2; Make refreshed the same setup-envtest release module through the tool alias. The full unit workflow exited 2: 46 other Go packages passed uncached, including Stage at 17.882s, while controller timed out at six minutes (361.816s). It registered 447 specs without a completed executed-spec summary. The stack was in the Stage root lost-seal-response reservation/bypass fixture: `StageReservationAdmission.readOwner` Get, called by ClaimBypass at `stage_root_intent_test.go:493`, under a renewed original Project Lease, with an HTTP/2 request stack. This is a new observed wait site, distinct from the prior legacy AfterEach cleanup stacks; no root cause or timeout closure is claimed. Another independent full workflow was observed, but its controller began after this run's controller had stopped. The chained no-aggregate command did not execute; independent `make verify-no-aggregates` passed. All 4,278 snapshot file hashes were unchanged, and all eight touched source files still matched the workspace. `git diff --check` passed. Stopped only orphaned envtest PIDs 7695/7697, whose executable paths uniquely identified this failed snapshot; confirmed both gone and preserved older/external servers.

[Commands, exits, executed focused counts, all passing/failing logs, source hashes, capture procedures and limitations](evidence/stage-task-integration-publication.json) retain the complete record. This is partial component evidence relevant to A07/A09/A10; no complete A01–A19 row becomes PASS. The required full unit workflow remains failing on timeout. Native independent check transport/output conversion is present, but durable check dispatch identity, reservations, verifier Project settlement/archive, authenticated acceptance publication and accepted Stage outcomes still need integration. Linked mutable-worktree handling must be qualified with the actual integration path. The real accepted Stage-owned Task/CLI/manager/Job/inference/Kind/browser milestone, native Stage workbench services, remaining runtime/repair/rescope fixtures and adoption/import/coexistence/rollback/release requirements remain unfinished. F-93, default-parallel etcd timeout and all recorded broad timeouts stay open. Production Stage creation/dispatch stay gated; the complete delivery steps 0–5 and A01–A19 goal remains active.

### Produce independent native Task checks (2026-10-01)

Session 29056 reproduced the missing `task-check-checkout` CLI mode (exit 1). Native checkout now integrates the exact retained base and executor candidate into a deterministic private checkpoint, preserving the Project branch. Detached check worktrees reject conflicting refs, parents, attached/foreign/dirty/ignored contents and unsafe paths; retries preserve the original checkpoint. Session 89732 passed the CLI case. The initial Git fixture failed because its bare repository lacked `info/`; corrected the fixture and retained both outcomes rather than treating that failure as product behavior.

Session 5412 reproduced the native verifier omitting `stageTaskCheck` output (exit 1). The worker now checks the exact detached checkpoint before and after inference, runs the authored integration gate separately from verification commands, records every exit and hashes required regular Git artifacts. A failed command prevents model approval from establishing a passing verdict. Its independent check ID and observed Job UID remain separate from the settled executor subject. Checked Job construction validates the subject and envelope, requires a positive estimate and suspended creation, and mounts the integrated workspace read-only. `TaskCheckEvidence` converts complete native output into provisional integration/verification evidence while validating the original immutable input/output/settlement and Git ancestry; it cannot grant acceptance or authenticate accounting authority by itself.

Docker's native import guard exposed a missing module COPY (session 47157, exit 1); copied the native check and existing Stage emission modules and rebuilt successfully (session 25392). Created only the dedicated Kind cluster `tide-stage-check-20261001`, using a private kubeconfig, pinned Kind node, the native tide-push/LangGraph images and the existing credential-proxy image. The probe fixture uses synthetic executor parents, subject and 37-cent builder settlement, deterministic TLS inference and fixture-only manual activation guarded by the exact Job UID/resource version and `suspend=true`. No manager, Task CR, Project Lease or checker settlement is implied by this fixture.

The initial positive `a` check (Job UID `804c2272-51fd-4e1d-9ea8-45d741d4be06`) completed APPROVED; the initial negative `d` check (`5846f16c-7ad3-4004-b886-9b5b5cace272`) completed REPAIRABLE after integration `exit 7`, despite deterministic model approval. Exporting their actual Git objects exposed another defect: merge commits used the compiled-default agent identity instead of the configured Fixture identity. The retained native Git assertion failed (exit 1). Passed configured name/email into the checkout init container and added changed-author retry rejection. Preserved both initial outputs and repository bytes; they do not qualify configured identity.

Fresh `e` and `f` checks completed with Job UIDs `b7cccc9b-6277-4db6-9742-e81b9c88475d` and `0627a22c-a8f8-4ee0-9647-8bb99fb09b2d`; their actual Pod UIDs are `63799949-0f1d-4db2-ab09-b4e8ae1e806b` and `e3e717e6-3a05-474b-b90b-755368dcb528`. Separate read-only collector Jobs passed. The positive checkpoint `9a9e791f14233cc3333a53c904ebcc4aff5c6ac5` is APPROVED; negative `d5d8cc835d49867d0e65b928c73f1486ac98a0da` is REPAIRABLE with gate exit 7 and verification exit 0. Both retain base `63867d6afc82ffb732bf089f1db892a83e394bcd` and candidate `3a3e24ef57ba5fe3f5c4db5594d9545f1b75a931` as their exact ordered parents, configured author/committer `Fixture <fixture@example.invalid>`, unchanged Project branch and artifact SHA256 `d8ab8103dd762aa9e53c3e1943756c1a787ef3c740af3a7dab81e46b30a50016`. Exported repository assertions passed. Each native output reports 16 input/4 output tokens and estimated cost one cent, matching its termination stub; these are not observed Project charges. Four real check Jobs produced eight deterministic inference requests. Captures retain actual image IDs, statuses and guarded activation patches; tokens, Secrets and raw templates remain private.

Session 20411 passed the whole Python suite (611 tests, 77.83s). After adding shared historical native-wire coverage, session 75766 passed all 26 native check cases (9.76s); Go session 63195 passed the two corresponding wire cases. Fixture ancestry and import failures are retained. The first three live-tree lint attempts failed on observed complexity/line lengths and concurrent publication work. Reassessed the changing source after the third attempt, extracted focused helpers and qualified a fixed source copy. Interleaved helper extraction briefly produced a duplicate definition; retained its failed compile and successful correction without removing concurrent implementation.

Fixed-source session 37475 passed `make -o "$PWD/bin/golangci-lint" lint-fix && GOFLAGS=-p=1 make test && make verify-no-aggregates`, including supported generation, formatting and vet (controller 286.111s). Repeated that workflow after the configured-identity correction in session 11760: exit 0, lint zero issues, 47 Go packages passed (eight uncached), controller 274.870s. All 4,315 captured sources and six embedded fixture files remained unchanged; all 26 archived native-check source files still matched the workspace. Standard successful Go output suppresses Ginkgo executed-spec totals; package totals are not spec counts. Final uncached race session 21488 passed seven top-level tests and 217 subtests including parents, with zero failures. `git diff --check` and artifact/source archive fingerprint checks passed. The full workflow uses the serial package short unit tier and does not close the default-parallel timeout or erase previously recorded broad timeouts.

[35 checks and 51 fingerprinted artifacts](evidence/stage-task-native-checks.json) retain passing/failing logs, fixed-source manifests/archive, initial/final sanitized native outputs, Job/Pod/image identities, inference summaries, collector statuses, guarded activation patches and both actual Git repositories. This is partial native worker evidence relevant to A07/A09/A10. No complete A01–A19 row becomes PASS. Controller-owned independent check intent/binding/activation, protected verifier reservations and exact Project settlement/archive, authenticated acceptance publication and accepted Stage outcomes remain unfinished. The first real accepted Stage-owned Task through CLI/manager/Job/inference/Kind/browser, remaining workbench/runtime fixtures, adoption/import/coexistence/rollback/release, F-93 and timeout findings remain open. Production Stage creation/dispatch remain gated; delivery steps 0–5 and the full A01–A19 goal remain active.

### Retain independent check input and recover its exact intent (2026-10-01)

The initial fixture compiled unsuccessfully because no durable check input/intent interfaces existed (exit 1, no runtime cases executed). Added bounded credential-free `TaskCheckInput` version 1, pinning the complete version-3 executor input, exact acknowledged executor receipt, immutable output/settlement, selected integration base/candidate and independent provider, pinned image and finite caps. Construction verifies original Git evidence and candidate/base ancestry; the caller still owns current configuration, admission gates and authorized base selection. Strict decoding rejects changed/incomplete subject evidence, credentials, unknown/duplicate fields, invalid UTF-8 and oversized/trailing data.

The input writer retains `task-check-input.json` on a private owner/input-digest reference parented to the original executor input commit. Interrupted post-retention return preserves the first commit across repository reopen and changed author configuration. Input publication creates no Task status, reservation or Job. The intent writer then publishes only an unreserved Requested `StageCheckExecution` tied to that artifact and original executor. Retry after committed status response loss preserves the exact ID and request time. Its native envelope carries every retained command/artifact and the independent subject; transport/callback mutation cannot change saved bytes. Check execution storage requires mandatory authority callbacks, observes monotonic states and immutable executor/charged-cost bindings, and leaves the executor receipt/ledger intact. Replacement holds until independent settlement archive recovery exists.

Initial session 89347 passed lost intent-response recovery (one top-level test/four parent subtests, exit 0). Expanded race session 95739 passed 35 subtests including parents; lifecycle session 51270 passed 46 (6.822s). Final race session 55225 passed one top-level test and 46 subtests including parents (30.290s), covering exact private input recovery, decoding/artifact mutations, lost reservation response, changed authority/input/subject, stopped-state and charged-cost immutability, replacement hold and historical input reads while new admission content changed. The independent 13-cent acknowledgement in this status fixture is synthetic; no Project debit is performed or claimed.

Observation-only overlay session 8274 passed the same 47 cases including parents (5.961s), retaining [the exact fake-API receipt/input/envelope](evidence/stage-task-check-intent-fixture.json) and [actual fixture Git objects](evidence/stage-task-check-intent-retained-repository.tar.gz). Native Git verified input commit `6bc27a8aae8589f0e8b4abd84ed6a6b20d507518`, input SHA256 `78315b2b4fcb25ecbadec01c896309e415d7fe58872d2994944025d04a4bbc12`, exact executor-input parent/private reference and independent ID `tide-stage-check-59e49f8068020c0b1f6258557bb3005598666787`. The captured check is Requested with no reservation, dispatch start or Job UID. Original executor output and 37-cent settlement remain synthetic; these are real immutable Git operations, not controller/check-worker/Project-cost acceptance evidence.

Focused lint session 8819 found complexity 35 and import shadowing; extracted executor binding validation and renamed the local, then session 8205 passed with zero issues. The first full fixed-copy workflow (67132) stopped at lint on three concurrent accounting findings; unit/no-aggregate commands did not run. Removed the unused reservation wrapper and preallocated the existing API capture. Workflow 5107 still stopped at reservation complexity 31. A focused patch encountered already-changed source; no conflicting edit was applied. Preserved the current independently extracted reservation identity validator and verified it with focused budget lint 81446 (zero issues) before repeating the full workflow.

Final sequenced session 38876 passed `make -o "$PWD/bin/golangci-lint" lint-fix && GOFLAGS=-p=1 make test && make verify-no-aggregates` (exit 0). Lint had zero issues; supported generation, formatting, vet and envtest Kubernetes 1.36.2 ran. All 47 tested Go packages passed uncached; controller 312.394s and Stage library 18.121s. Successful standard output suppresses Ginkgo executed-spec totals, so those are not inferred from package counts. All 4,376 captured sources and six embedded fixture files remained unchanged during the final workflow; all ten archived component/dependency/correction files still matched the workspace. `git diff --check`, native Git and artifact/source archive fingerprint checks passed. Serial package short-unit success does not close default-parallel etcd or earlier broad timeout findings.

[14 checks and 23 fingerprinted artifacts](evidence/stage-task-check-intent.json) retain the complete passing/failing history, immutable source manifests/archive, synthetic receipt and actual Git proof. Existing independent check API/accounting work is preserved as a dependency; its implementation is not claimed by this input/intent change. No complete A01–A19 row becomes PASS. Controller-owned preparation, protected check reservation/binding/activation, stopped output capture, exact verifier settlement/archive and authenticated Task acceptance still need composition, followed by the real CLI/manager/Job/inference/Kind/browser accepted-Task milestone. Remaining workbench, nested/concurrent/gate/failure/repair/rescope/recovery and adoption/import/coexistence/rollback/release requirements, F-93 and timeout findings remain unfinished. Production Stage creation/dispatch remain gated; delivery steps 0–5 and A01–A19 remain active.


### Protect independent Task check accounting and Project financial admission (2026-10-01)

The executed initial reproducer rejected settlement of a Stage-owned Task verifier lane after its original executor had been charged 37 cents (session 15246, exit 1). Added bounded independent `StageCheckExecution` status, preserving the executor receipt and exact charge. Its schema pins admitted Task membership, original successful/settled executor identity/input, independent Job identity, first Requested attempt, monotonic reservation/dispatch/terminal states and immutable exact settlement cost. Receipt erasure and unsafe replacement are rejected. Generated CRDs/DeepCopy through `make manifests generate`; after backing up the CRD chart, regenerated through `make helm-crds`. Only task-crd.yaml changed, chart metadata/values remain unchanged, Helm lint passed and all ten rendered CRD version schemas match generated sources with retention annotations preserved.

Stage Task settlement, pending-usage recovery, retained Job acknowledgements and bounded reservation inventory now select executor/check receipts independently. Check reservations count toward Project commitments and remain outside executor envelopes. Known check charges retain exact usage; Unknown check outcomes retain at least the original conservative reservation. Executor settlement bytes are not rewritten. The shared reservation/headroom/bypass machinery now admits check work through its own receipt, enforces strict Project cap boundaries, requires authoritative admission callbacks and coordinates the same one-shot Project slot used by planner/executor work. Recovery preserves committed reservation timestamps and grant identities; a settled check releases only its consumed grant, preserving newly issued grants. Callers must hold the original renewable Project Lease and independently authenticate inputs, all gates and stopped Job/result evidence.

Actual regressions observed executor replacement discarding unsettled/unarchived checks (91735, exit 1), Task deletion erasing independent receipts and Project deletion accepting unprotected check work (9449, exit 1), and the real API accepting attempt two as a first check (35980, exit 1). Focused corrections preserve these obligations. Task deletion and executor replacement currently hold whenever an independent check receipt exists, until its own immutable settlement/archive and stopped-work cleanup path is qualified. These are conservative preservation guards, not completed deletion/retry support. New check schema installation initially failed on cross-schema object-equality CEL overloads (66999, exit 1, no Ginkgo cases executed); expanded bounded field comparisons fixed that observed error. Schema/cleanup session 86171 passed three top-level Go tests/two subtests, including one actual API lifecycle case (15.253s).

Write-boundary tests cover all six settlement status writes, interruption before/after persistence, known/unknown charge recovery, repeated acknowledgement, original executor preservation, reservation restart/Job deduplication, retained Job acknowledgement response loss/source TTL and conflicting pending evidence. The expanded pending fixtures initially attempted stale Task updates; fetching the current version corrected the fixture without bypassing concurrency checks. Financial tests cover strict cap equality, one-cent headroom, missing/rejected authority, missing protection, pending/recovering accounting, stale identities, wrong executor evidence, unscoped reservations, lost reservation responses and shared grant turnover. A test-only Go overlay selecting the executor lane failed the executed check-admission regression (40343, exit 1); production source was unchanged. Initial expanded lost-reservation recovery correctly rejected a fixture client returning nil without persisting; restoring the real client after the outage fixed the fixture. Two earlier Stage helper selections executed zero tests; both logs remain retained and do not count as acceptance.

API session 68434 passed two of 449 registered Ginkgo specs (exit 0, 8.952s). It exercises check financial reservation and a lost committed Project charge under the real original Project Lease and Kubernetes API, then recovers pending usage and retries three times. The [exclusive actual object captures](evidence/stage-task-check-accounting-api-capture.json) retain Project/Task UIDs and versions: known check charge 13 plus executor 37 gives matching 50-cent Project/Task totals; Unknown charge 100 plus executor 37 gives matching 137-cent totals. Tokens are five, Unknown count is one only in the Unknown case, pending usage clears, executor receipt remains unchanged and Task phase remains unset. Executor charge, Git refs, parent membership and Job identities in this API fixture are synthetic. No real worker Job, manager acceptance, Stage success or browser/runtime acceptance is claimed.

Initial full lint found reservation-reader complexity; the next fixed-source attempt stopped on three concrete findings before unit tests ran. Preserved concurrent unused-wrapper/preallocation corrections and extracted bounded reservation identity validation. An attempted patch encountered already-changed source and applied no conflicting edit. The first copied compile preflight captured partially written concurrent independent check helpers; refreshed only after current compilation succeeded. The final fixed-source preflight passed 11 top-level tests and 300 subtests including parents. A first overly broad temporary source copy was removed completely; the qualified copy uses Git's source inventory and required existing embed assets. Original configuration and unrelated working-tree edits remain preserved.

Final sequenced session 50727 passed `make -o "$PWD/bin/golangci-lint" lint-fix && GOFLAGS='-p=1 -v' make test && make verify-no-aggregates` (exit 0). Lint had zero issues; supported generation, formatting and vet ran. All 47 tested Go packages passed uncached; verbose output records 2,382 top-level Go runs and 3,188 subtest runs including parents. Separately, Ginkgo executed 401/449 controller specs (48 skipped), 42/42 Systemloop specs and 9/9 webhook specs. Controller package completed in 314.666s; Stage library in 18.460s. Final budget race session 99724 passed 155 top-level tests and 505 subtests including parents (exit 0, 91.859s). No-aggregate and `git diff --check` passed. All 3,854 archived regular source/fixture files match the qualified manifest; all 26 component/dependency source hashes match the workspace. Full-workflow logs, initial/final manifests and the complete fixed-source archive are retained. The independent check input/intent implementation was preserved as a concurrently implemented dependency and has its [separate evidence record](evidence/stage-task-check-intent.json).

[40 checks and 45 fingerprinted artifacts](evidence/stage-task-check-accounting.json) retain commands, exits, executed counts, failures, source hashes, actual API captures and limitations. This is partial evidence relevant to A07/A09/A10; no complete A01–A19 row becomes PASS. Required next work includes immutable check output/settlement archives, late/unbound/deleting check Job cleanup and original ancestry coverage. Executor coverage currently compares all-role Task cost with executor archive totals; independent check charge history must be retained and reconciled before subsequent executor admission, without treating missing archives as zero. Normal controller preparation/reservation/binding/activation/stopped-output/settlement/acceptance composition remains unfinished, followed by the first real accepted Stage-owned Task through CLI/manager/Job/inference/Kind/browser. Native Stage workbench services, nested/concurrent/gate/failure/repair/rescope/recovery, adoption/import/coexistence/rollback/release and delivery steps 0–5 remain open. F-93, default-parallel etcd timeout and all historical broad timeouts remain unresolved; this serial short-unit pass does not invalidate them. Production Stage creation/dispatch stay gated and the full adoption goal remains active.


### Compose independent Task checks through controller dispatch and settlement (2026-10-01)

The original executor binder rejected an independent check receipt (session 71400, exit 1). Added check-owned preparation, independently resolved verifier caps/provider/image, original membership/current-input/credential fences, bounded ancestor and Project verifier capacity, strict financial admission, suspended Job creation, actual UID binding and guarded activation under the renewable original Project Lease. The Task reconciler now connects completed, acknowledged executor work to this separate lane behind the existing development dispatch gate. An activated retry remains observational. Five committed-response-loss boundaries recover the same intent, reservation, Job, binding and activation; an uncertain started attempt does not recreate a missing Job. Project cap equality at 328 cents holds, while one additional cent permits the independent 250-cent reservation without inheriting the consumed executor bypass.

The first API execution exposed canonical envelope serialization of empty optional slices (93234, exit 1); serialized JSON comparison fixed the mismatch while retained Job-spec validation remains exact (35781, exit 0). A terminal Job with Active=1 was incorrectly admitted by stopped-output validation (77445, exit 1); it now holds. Focused race session 93423 passed 15 top-level tests and 69 subtest runs including parents, covering independent binder/activation failures, current runtime/capacity and stopped-output fences. Completion now authenticates the original check Job/Pods, retains full output, publishes the terminal receipt, acknowledges verifier usage and archives the exact check charge separately from executor coverage. Recovery runs despite new dispatch being disabled, billing holds and admission readiness being false. Missing/unbound/Unknown/late-work cleanup paths are implemented conservatively but still need their own complete API/Kind qualification.

Current capture session 41637 passed one of 449 registered controller specs (448 skipped, Kubernetes 1.36.2, 35.364s). Actual Task reconciliation and the original Project Lease recover five dispatch and four settlement interruptions. One independent Job UID `dab3dfd9-147c-4285-a990-dfea23e54159` owns check `tide-stage-check-3ce03c4704aef9959c1ddd436fb6c2a9a0928644`. Repeated reconciliation charges 13 cents once, preserving the original executor receipt/41-cent charge; Task cost is 54 cents and Project cost is 91 cents including the earlier synthetic 37-cent planner charge. Pending usage clears and the local reservation releases. This fixture synthesizes executor/check output, terminal Job status and usage; no check Pod, command execution or inference runs. Its REPAIRABLE output remains unaccepted, StageReady remains false and the Project branch stays at the original base.

An observation-only test overlay retained sanitized actual API captures and the credential-free fixture Git repository. Native Git verified six immutable input/output/settlement artifacts, exact commit parents and original executor identity, the 13-cent check archive and an unchanged Project branch; `git fsck --full` exited 0. Raw Job specifications, signed tokens and kubeconfig are excluded. The source archive retains 64 component/dependency files, all matching the current workspace; all 4,483 qualified source/fixture fingerprints stayed unchanged during final checks. Independently implemented check API/accounting/output/archive prerequisites were preserved as dependencies.

Initial full lint found two repeated literals (7221, exit 2). A concurrent shared-constant collision produced a duplicate/self-referencing declaration (53454, exit 2); preserved one correct shared definition. Lint then passed, but the first full unit workflow (9647, exit 2) exposed a newer Kubernetes terminal-Job requirement: the fixture supplied JobComplete without SuccessCriteriaMet. It executed 401 controller specs, with 400 passing and one failing; older default focused assets had accepted the fixture. Preserved the corrected two-condition fixture and reran the capture explicitly against Kubernetes 1.36.2. Final lint 64360 reported zero issues. Full serial short-unit session 49047 exited 0: all 47 tested Go packages passed, three uncached, controller 312.972s. Successful standard output suppresses executed Ginkgo totals, so no full-pass spec count is inferred. Supported generation, formatting and vet ran; no-aggregate validation passed.

[22 checks and 31 fingerprinted artifacts](evidence/stage-task-check-controller.json) retain failures, corrections, source manifests, logs, exact API identities, actual fixture Git objects and limitations. Authenticated integration/Task acceptance still requires a controller caller. The first real accepted Stage-owned Task through CLI/manager/native Job/deterministic inference/Kind/browser remains open, followed by the two-Task, nested/concurrent/gate/failure/repair/rescope/recovery fixtures and the complete workbench/adoption/import/coexistence/rollback/release requirements. Settled Unknown work/orphan verifier capacity and single-seat verifier-panel semantics remain unqualified. No complete A01–A19 row becomes PASS; delivery steps 0–5 and the adoption objective remain active. F-93, default-parallel etcd timeout and historical broad timeout findings remain unresolved. Production Stage creation/dispatch stay gated.


### Retain independent check output, settlement and original cost coverage (2026-10-01)

The executed coverage regression showed a settled independent check disappearing from historical attribution (`coverage-red.log`, exit 1). Added private immutable check output and settlement receipts, bounded detached Git inventories and separately contiguous executor/check attempt coverage. All-role Task tally must match both retained histories; executor envelopes count only executor charges. Missing/conflicting archives, gaps, duplicates, unknown attribution, changed inventories and receipt-limit overflow hold admission. Historical archives survive deletion and preserve original ancestry without substituting current ownership. Check and executor replacements require the prior independent archive; this enables the storage transition but does not complete normal controller repair. The independent check controller composition is preserved as a concurrently implemented dependency, with its own runtime qualification still required.

Output retention validates the exact original input, executor settlement, independent check Job, native result and provider usage. It establishes no acceptance. Terminal publication recovers lost committed status responses without changing the executor receipt or charge. Real Python wire evidence contains fractional completion timestamps while Kubernetes stores seconds; the observed publication failure led to second-normalized comparison while preserving exact output bytes. The runtime decoder also accepted an ambiguous `taskUid` alias alongside `taskUID`; the executed alias regression failed, then strict canonical-field decoding corrected it. Fake-client status restoration and UTC-location mismatches exposed fixture errors, which were corrected separately. Component cases cover approved/repairable/tool failure, Unknown, zero-cost unstarted failure, lost output/archive/publication responses, changed or missing authority/evidence, deletion, inventory changes and archive-protected replacement. Eleven exclusive captures per run retain their synthetic 37-cent executor and 13-cent check acknowledgements: all-role 50 cents, executor envelope 37 cents; Unknown retains 100 check cents and all-role 137. No Project debit or worker execution is claimed by these component fixtures.

The first complete fixed-source workflow failed only on Kubernetes 1.36.2 rejecting a synthetic completed check Job without `SuccessCriteriaMet`: 46 Go packages passed, controller failed, and Ginkgo executed 400 passing/one failing spec with 48 skipped. Added the required terminal prerequisite to that fixture. The first focused rerun used a relative envtest asset directory and failed BeforeSuite (zero specs executed); the corrected absolute path passed one of 449 registered specs in 25.223s. The final full-workflow [actual API capture](evidence/stage-task-check-retention-check-completion-api-final-pass.json) retains Project UID `48337042-cd89-47f1-a3c6-5cc9b5747185`, Task UID `3aa6ec01-70fe-41ad-b06d-c9c1e159df07` and independent Job UID `0285be44-4120-4081-8a5c-d89e28ccfdb7`. Four lost committed responses interrupted check output, Project pending usage, check settlement and Project clearing. Repeated normal reconciliation under the original Project Lease, with new dispatch disabled and billing halted, recovered the exact 13-cent debit, cleared pending usage and reservations, and retained the immutable check archive. Project cost changed 78→91 cents; Task cost changed 41→54 cents with the original 41-cent executor receipt unchanged. The native REPAIRABLE output and terminal Job are fixtures: no Pod, inference, accepted Task or Stage success is claimed.

Concurrent source edits first caused a lint analyzer inconsistency, then a partially copied helper caused typecheck failure. After three failed attempts, reassessed and refreshed the complete Git source inventory into a fixed copy. Extracted output validation complexity and made focused preallocation/constant corrections. Final session 28796 passed `make -o "$PWD/bin/golangci-lint" lint-fix && TIDE_STAGE_CHECK_RETENTION_EVIDENCE_DIR=/tmp/tide-check-retention-evidence/captures-final-pass TIDE_STAGE_TASK_CHECK_COMPLETION_EVIDENCE=/tmp/tide-check-retention-evidence/check-completion-api-final-pass.json GOFLAGS='-p=1 -v -count=1' make test && make verify-no-aggregates` (exit 0). Lint had zero issues; supported manifests/generate/fmt/vet and envtest ran. All 47 tested Go packages passed uncached: 2,398 top-level Go runs and 3,337 subtest runs including parents. Separately, Ginkgo executed 401/449 controller specs (48 skipped), 42/42 Systemloop and 9/9 webhook specs. Controller completed in 299.014s; Stage library in 34.734s. All 3,891 regular captured source/fixture files remained unchanged and all source archive entries were hash-verified.

Preserved three subsequent cosmetic concurrent edits: reuse the output-path constant, constant spacing/order and verifier-specific stopped-Pod wording. Retained their exact source delta. Final Stage race session 51988 passed `go test -race -count=1 -short -timeout=240s -v ./internal/stage`: 194 top-level tests and 907 subtests including parents, 110.772s, exit 0. Final lint 40797 passed with zero issues; stopped-check observation 97741 passed one root/16 cases in 4.596s; `git diff --check` passed. All 61 captured component/dependency/correction hashes match the workspace. [Six final checks and 50 fingerprinted artifacts](evidence/stage-task-check-retention.json) retain source manifests/archive/delta, all intermediate passing/failing logs with executed counts, exclusive component captures and actual API identities. The record does not invent missing original flags for intermediate diagnostic commands; exact final executed commands are retained. Serial short-unit and race success do not close F-93, the default-parallel etcd timeout or historical broad timeouts.

This is partial evidence for A07/A09/A10; no complete acceptance row or delivery step becomes PASS. Task deletion still conservatively holds any independent check receipt; stopped-work cleanup and archive authority need composition. Controller-owned accepted Task publication, normal repair/rescope and accepted Stage outcomes remain unfinished. The first real accepted Stage-owned Task through CLI/manager/Job/inference/dedicated Kind/browser remains the next runtime milestone. Native Stage workbench services/adapters, full two-Task/nested/concurrent/gate/failure/repair/rescope/write-boundary fixtures, adoption/import/coexistence/rollback/deprecation/Helm/release requirements remain open. Production Stage creation/dispatch remain gated; delivery steps 0–5 and the full A01–A19 goal remain active.

Post-checkpoint observation: concurrent acceptance-test edits appeared after all 61 source hashes matched at evidence capture. [The subsequent source comparison](evidence/stage-task-check-retention-post-checkpoint.json) retains the observed differences. Prior passing results remain bound to the archived source and delta; later acceptance changes are preserved and require their own verification. All 50 evidence artifacts and all 3,891 original source archive entries were reverified without mismatch. The goal remains active.


### Publish authenticated Task acceptance through reconciliation (2026-10-01)

The real API regression ran one of 450 controller specs and failed because complete independent verification still produced no acceptance receipt (26497, exit 1). Connected Task reconciliation to the existing acceptance publisher after exact independent output, debit and immutable settlement recovery. New publication remains behind the development dispatch gate and the original renewable Project Lease. Its mandatory authority callback authenticates current sealed membership, approvals/policy/holds, current executor and independently resolved checker inputs, stopped original Job/Pods, exact independent output and charge. A present Job must be the original successfully completed activated checker with the retained envelope and pinned image. Failed and REPAIRABLE output never supplies acceptance.

Current acceptance capture 68964 passed one of 450 registered specs (449 skipped, Kubernetes 1.36.2, 29.061s). Project billing halt, Task verification halt, changed verifier runtime and suspension hold new publication. Three meaningful committed-effect interruptions recover integration promotion, immutable acceptance retention and accepted status. Promotion alone leaves the acceptance reference absent. Retry preserves the checkpoint and exact immutable receipt. Original executor status/41-cent charge and check status/13-cent charge stay unchanged; Task cost is 54 and Project cost is 91 cents including the earlier synthetic 37-cent planner charge. This API fixture synthesizes worker results, command exits, artifact hashes and terminal Job status; no actual inference, worker or Kind/browser acceptance runs.

An additional negative case reproduced already accepted work being rejected by a later billing hold (75183, exit 1). Existing acceptance now follows an observation path that verifies current membership/policy/approval and matches the original independent evidence/charge, without reapplying future runtime admission. Accepted StageReady survives the later Project billing hold, changed future verifier model, source Job deletion and disabled new dispatch. The accepted condition does not rewrite executor/check receipts or charge again.

The observation-only overlay retains exact Task/Project objects, all three interruptions and the credential-free fixture Git repository. Native Git verified seven input/output/settlement/acceptance artifacts, the produced artifact hash and the acceptance commit parents. Acceptance `05f583a8ae7a3487894a17de28d74ce0d4afdc38` has SHA256 `d7497803793e91b4b270f2c956f868d8bdcb5c3bcc2f4250e0257f80b6690cbd`, parented to the original executor input and checked checkpoint `82cd310fb29bcf8a495a6cf9e13128627799ec37`. Independent Job UID is `565f0dcd-c583-4ecf-a3f1-916566bd9c1e`; `git fsck --full` exited 0. Raw Job specs, signed tokens, kubeconfig and secret values are excluded.

Preserved fixture build failures for a wrong artifact type and reader interface, plus an intermediate concurrent cleanup helper absence. Qualified a fixed source copy. Initial lint stopped on its omitted generated embed fixture (77268, exit 2); `make demo-fixture` materialized the existing six files. The next lint found a historical capture saved as a compilable Go package (56042, exit 2). Retained its exact bytes as gzip and updated its fingerprint in the original retention evidence record; the uncompressed SHA256 remains `69be627fc9404bde61fb65b703daa2054e09041f10283f3c8c5ecbc46bafecb4`. Full analysis then reported one test preallocation finding (31471, exit 2). Corrected that concrete finding and checked focused lint (75113, exit 0, zero issues) before another full workflow.

The first complete unit workflow (63270, exit 2) passed 402/450 Ginkgo specs with 48 skipped, but failed the separate plain Go check-deletion fixture because its fake Lease had no UID. All 46 other tested Go packages passed uncached. Restoring the required Lease interceptor exposed the old deletion preservation guard (40946, exit 1). Current independently authored cleanup dependencies then exposed two deleting-runtime-output fixture failures (35758, exit 1); their updated implementation passed the focused cleanup preflight (59599, exit 0). Preserved that external work and refreshed seven dependency files into the fixed source rather than overwriting it. Focused dependency lint passed (23891, zero issues).

Final required lint again passed with zero issues (1174). The same full serial `GOFLAGS=-p=1 make test` then exceeded the hard 360-second controller package timeout (exit 2, controller 365.367s); all 46 other tested Go packages passed, five uncached. No completed Ginkgo total was emitted, so none is inferred. The stack was in the existing failed winner-carrier tidepool case. A diagnostic initially failed BeforeSuite because the command selected a nonexistent arm64 asset path (12352, exit 1; zero Ginkgo specs). The corrected Kubernetes 1.36.2 diagnostic passed that one legacy spec (67240, exit 0, 9.048s).

Replayed the complete unchanged controller package with the failed run's seed `1790848825`, `-count=1`, coverage and a temporary 600-second diagnostic timeout (45623, exit 0). It passed 797 top-level Go tests and 976 subtests including parents; separately Ginkgo passed 402/450 specs with 48 skipped in 318.788s. Package time was 334.583s and coverage 77.7%. The acceptance scenario took 23.405s, and the existing dispatch fixture 22.416s. The retained report counts suite hooks separately. This supports a tight cumulative budget and does not prove the timing variance resolved. The repository timeout is unchanged; the failed required workflow and broader F-93/default-parallel timing remain open. No-aggregate validation and workspace `git diff --check` passed independently. All 4,580 fixed-copy fingerprints were unchanged or present through the final lint, full unit run and diagnostic replay.

[27 checks and 37 fingerprinted artifacts](evidence/stage-task-controller-acceptance.json) retain every described failure/correction, exact current API/Git acceptance, immutable archives, source manifests, credential-free repository, observation overlay, workflow logs and diagnostic timing report. The 80 archived component/dependency source files all match the workspace. Historical focused commands whose complete flags were not retained are labelled descriptive; final diagnostic commands are exact. The evidence explicitly distinguishes the passing component/diagnostic runs from the failed required full unit workflow.

This closes a controller composition gap, not the first real accepted Stage-owned Task milestone. Current dedicated native-check Kind inspection still finds no Stage/Task/Project CRDs installed. CLI/manager/native Job/deterministic inference/Kind/browser qualification remains next, followed by Stage aggregate accepted outcomes, nested/concurrent/gate/failure/repair/rescope/recovery fixtures, complete workbench services and adoption/import/coexistence/rollback/release. No complete A01–A19 row becomes PASS; delivery steps 0–5 and the full adoption goal remain active. F-93, default-parallel etcd timeout and historical broad timeout findings remain unresolved. Production Stage creation/dispatch remain gated.


### Start the real CLI/manager Stage path and scope startup recovery (2026-10-01)

Continued toward the first real accepted Stage-owned Task using the existing dedicated `tide-stage-check-20261001` Kind cluster (Kubernetes 1.33.7) and a new `stage-first` namespace. Built a development-only manager from the fixed qualified source, using a four-file compiler overlay to enable the existing six Stage creation/dispatch gates; production wiring remains false. Private signing values, certificates, kubeconfig and full Job templates remain outside repository evidence. Loaded initial manager image `sha256:c3d75ffa2ecfe93a6450364d2433c19a83f8601944a2ca6152136f82d2d8c5a9` and installed the generated CRDs through server-side apply. Existing synthetic-check resources and their historical evidence remain preserved.

Actual manager startup failed because authoritative reservation recovery scanned Jobs in `test` despite `--watch-namespace=stage-first`, then rejected their unavailable original synthetic Project. Scoped only the startup recovery reader to the installation namespace, preserving list options/pagination and rejecting explicitly foreign reads. Cluster installations retain the complete authoritative inventory and still hold on ambiguous obligations. The focused regression (31229, exit 0; one top-level test, 1.414s) restores the local 250-cent reservation, preserves foreign Job TTL/evidence, excludes invalid foreign detached Stage/Task receipts and rejects foreign Get/List. Its cluster variant still rejects the unattributed foreign obligations.

Required lint found one long function signature (34999, exit 2), corrected that concrete formatting issue, then passed with zero issues (86813, exit 0). Full serial `GOFLAGS=-p=1 make test` passed (93951, exit 0): all 47 tested Go packages, four uncached; controller 355.344s, coverage 77.7%; manager 1.284s. Standard successful output suppresses Ginkgo totals, so no full-workflow spec count is inferred. Supported manifests/generation/formatting/vet and envtest ran. All 4,582 source fingerprints remained unchanged or present throughout qualification. No-aggregate and whitespace checks passed. This passing workflow also covers the unchanged acceptance component source after its previously retained full-workflow failures. The hard 360-second limit is unchanged and the small remaining margin does not resolve timing variance, F-93 or default-parallel etcd findings.

The corrected development image was built under a separate tag and reached Ready in actual Kind; startup reported exactly zero reservations while the existing synthetic Jobs remained available. Retained both image IDs and whitelisted Deployment/foreign-Job UID/resourceVersion/status/spec hashes. Built the real CLI and successfully ran `tide --kubeconfig <private isolated kubeconfig> --context kind-tide-stage-check-20261001 --namespace stage-first --cache-dir <private cache> --request-timeout=20s apply -f <project.json>` (exit 0). Project `stage-runtime-first`, UID `b302b2a6-7b5d-48f7-9e30-55c186061edf`, passed the installed development Project webhook and completed the real init Job. The initial simple file-server fixture made clone return `unexpected EOF`; retained three terminal Pod results and their logs, temporarily stopped repeated manager retries, and replaced only the fixture transport with smart Git HTTP while retaining the original fixture Pod. Normal reconciliation then completed clone and WorkspaceReady with base `1169014db8361d188083bbaa9bd5e256f756a1a2`; no repository or runtime status was manually seeded.

The real root Stage creation webhook now fails before any planner or Task dispatch: it attempts to fetch the not-yet-stored child and returns Stage not found. `ReadAncestry` treats a nonempty proposed UID as an existing object; Kubernetes assigns the CREATE UID before admission. Creation must validate proposed containment and authoritative parent identities without the existing-child incarnation lookup, while updates retain their current fences. Task creation has the same lookup pattern and requires qualification. Earlier component fixtures excluded referential admission with schema-only labels, so they do not qualify this boundary. This is the next observed runtime failure, not an accepted Task or a blocked goal disposition.

[12 checks and 46 fingerprinted artifacts](evidence/stage-runtime-manager-bootstrap.json) retain the source manifests, exact current recovery source, development overlays/provenance, passing/failing lint/test/build logs, image identity, real CLI Project, startup correction, clone fixture failure/correction and root-webhook failure. No complete A01–A19 row or delivery step becomes PASS. The goal remains active: fix real Stage/Task CREATE admission, extend deterministic Stage planner inference, reach accepted Task state with exact costs/logs/Git evidence and workbench observations, then finish aggregate outcomes, broader runtime/UI/adoption/import/coexistence/rollback/release qualification. Production Stage creation/dispatch remain gated.


### 2026-10-01 — Compose independent check deletion and recover original charges

Observed the original independent-check guard stranding a deleting Task after its executor archive was retained. The first component fixture lacked an identified Lease; correcting that fixture exposed the actual guard. Cleanup now composes both execution lanes under the original Project Lease. It validates retained input/ancestry, authenticates and stops late Unknown work before ordinary obligation scanning, recovers started unbound check Job identity only for cleanup, captures bounded native output, acknowledges exact or conservative cost, verifies the immutable check archive, releases the original reservation/claim and removes protection only after stopped work and both settlements are verified. Conflicting ownership, attempts, estimates or unstarted work hold deletion; unrelated Pods remain untouched. No Job is created or activated by cleanup.

Executed regressions also exposed a terminal receipt write after Lease loss and the shared output writer rejecting the protected deleting owner. Added a mandatory pre/post authority fence and a check-only deleting-owner output exception with required authority. Normal output writers still hold deletion. Missing output settles Unknown conservatively; valid retained/runtime output preserves its exact usage. The late-Job fixture initially used the wrong 250-cent estimate; correcting it then exposed the ordinary obligation hold, which required changing cleanup ordering. A pending-recovery probe passed without a production correction. The final component run passed 16 top-level Go tests and 51 subtests including parents (57363); the same selected composition passed under race (60194, exit 0, 49.577s).

The real API fixture enforces ordered durable writes and uses server-assigned Task, Job and original Project Lease UIDs. Initial fixture failures identified a required declared output and finished-Job timing. A `/var` overlay failed to replace Go's `/private/var` source, producing an uninformative pass; the corrected canonical overlay failed the original guard (31780, one of 450 specs, exit 1). The corrected API initially passed three accounting cases (38627). A subsequent broader run failed only a new test assumption that Unknown pending usage would finish while Git storage was unavailable: the authenticated late-work check correctly held recovery before changing the Task's 37-cent ledger. Replaced that assumption with an interruption before accounting finalizer removal, after settlement/archive verification. Production behavior was unchanged by this correction.

Final API session 51507 passed one of 450 registered specs (449 skipped; three exercised cases; exit 0, 15.989s). Lost committed Project debits, unavailable archive storage and interrupted finalizer removal preserve protection; retries debit once, clear pending usage, release reservations and finally remove the Task. Bound and unbound terminal check Jobs each retain 13 check cents plus the original synthetic 37 executor cents: actual Project and protected Task ledgers both show 50 cents. A started check with missing output retains 100 check cents and matching 137-cent totals. Before storage recovery that Unknown Task remains at 37 cents with its Project pending debit retained. [Exact API identities and Git verification](evidence/stage-task-check-deletion-api-final-git-verification.json) retain three Project/Task/Lease identities, two Job UIDs, input/output/settlement references and original attempt IDs. All three actual fixture repositories pass native `git fsck --full`; settlement bytes match their SHA256. Executor charges, checker output/commands/artifact assertions and terminal Job status are synthetic fixtures. No Pods, inference, accepted Task or Stage success is claimed.

Final required lint 61538 passed `make -o "$PWD/bin/golangci-lint" lint-fix` with zero issues. Final full workflow 51267 passed `GOFLAGS='-p=1 -v -count=1' make test` (exit 0), including supported manifests/generate/fmt/vet and envtest Kubernetes 1.36.2. All 47 tested Go packages passed uncached: 2,404 top-level Go runs and 3,360 subtest runs including parents. Separately, Ginkgo executed 402/450 controller specs (48 skipped), 42/42 Systemloop and 9/9 webhook specs. Controller package completed in 303.116s; Stage library in 26.816s. No-aggregate validation passed. All 3,894 qualified regular source/fixture files remain unchanged and the complete source archive is hash-verified. The failed intermediate full workflow (15422, exit 2) retains 46 passing packages, 401 passing/one failing controller spec and the exact reconstructable source delta.

[28 checks and 53 fingerprinted artifacts](evidence/stage-task-check-deletion.json) retain successful/failing logs, exact final commands and counts, source manifests/archive/deltas, native repositories, API write-boundary captures and limitations. Intermediate diagnostic flags that were not preserved are explicitly labelled; they do not substitute for exact final qualification commands. All nine changed component/test files match the workspace. Concurrent acceptance implementation and decoder/test edits are preserved outside this qualified snapshot and have their own evidence; full-workflow results do not claim to qualify those later changes. The first real accepted Stage-owned Task through CLI/manager/Job/deterministic inference/dedicated Kind/browser remains the next runtime milestone. Stage aggregate outcomes, repair/rescope, full runtime/UI fixtures, adoption/import/coexistence/rollback/deprecation/Helm/release remain open. No complete A01–A19 row or delivery step becomes PASS. F-93, default-parallel etcd and earlier broad timeout findings remain unresolved; production Stage creation/dispatch remain gated and the full objective remains active.


### 2026-10-01 — Admit real root Stage and qualify CREATE pre-storage identity

The actual root Stage CREATE failed because Kubernetes assigned its UID before admission, while the shared ancestry reader interpreted that UID as an already stored child. Executed the two targeted webhook regressions before correction: session 10271 failed both of nine registered specs (seven skipped), each on current-child NotFound. Enabled Stage and Stage Task CREATE now validate a deep copy with the prospective child's UID cleared; authoritative Project/Stage identities, containment and revisions still apply. Admission objects remain unchanged; existing-object and material-update fences remain enforced. Session 63180 passed both regressions (seven skipped). Production gates remain false.

The deterministic inference fixture advertised `git_read` and `StagePlannerEmission` but returned unsupported `write_file` before correction. Extended its existing handler to read repository context and emit a one-Task native Stage manifest, prompt and acceptance criterion. Six handler sequences passed for Stage planning, independent checking and execution. The exact already-built native image's Pydantic parser validated the emitted one-Task proposal (13573, exit 0, network disabled). These are handler/parser checks, not actual inference usage or runtime acceptance.

Required fixed-source workflow 73036 passed `make -o "$PWD/bin/golangci-lint" lint-fix && GOFLAGS='-p=1 -v -count=1' make test` (exit 0). Final lint had zero issues; supported manifests/generate/fmt/vet and envtest Kubernetes 1.36.2 ran. All 47 tested Go packages passed uncached: 2,405 top-level Go passes and 3,361 subtest passes including parents. Separately, controller Ginkgo executed 403/451 specs (48 skipped), Systemloop 42/42 and webhooks 9/9. Controller Ginkgo completed in 318.881s and package in 340.356s. No-aggregate validation and workspace diff check passed. All 4,722 fingerprinted files remained unchanged during final qualification. The fixture Python update preceded the final workflow and is explicitly recorded. All eleven changed/context sources match the current workspace; unrelated concurrent changes were preserved.

Built the development manager from the fixed copy with four explicit overlays (70337, exit 0), built its image (63139, exit 0), loaded it into the existing isolated Kind (37123, exit 0) and verified rollout. Manager image ID is `sha256:9fe82bfa2333be26f9bb7b9658cfbd417a41f7d1e042cd3bed73ec4a1ab7c46d`. The real CLI-created Project `stage-runtime-first` retains UID `b302b2a6-7b5d-48f7-9e30-55c186061edf`. Through the actual enabled development webhook and normal manager path, its root Stage was admitted with UID `92043c25-6310-4fbe-a88e-117f1bc94dc8`, revision 1 and the retained Project root seal. No workspace or completion status was manually seeded.

Planning initially correctly held the default 100-cent reservation estimate at the strict 100-cent Project cap. Configured this development manager to use the deterministic endpoint's fixed 10-cent charge; the cap remained unchanged. A tag-only planner image then correctly held preparation. Read the actual Kind manifest digest `sha256:50396b594f989941adec17d03681489bb95cf9b190de2c6ecdc0c492514c54fb`, gave the loaded native image its digest reference and pinned Project/executor/verifier configuration. The native image ID remains `sha256:d720a5b596493f5f12b2c9b60b063d6c9c8058cbd891400c3fe0ac9ea2246e6c`. An assumed worker-node lookup failed with no such container; actual inventory verified this dedicated cluster has only its control-plane node. No cluster was deleted or recreated.

Normal manager reconciliation recorded planning attempt `tide-stage-plan-885e6fbb448d9b850e8eb66bc7bdc9748abdfb7e`, immutable input commit `039b4682d33f54620e3d21db554b261c7bc20a91` and a durable 10-cent reservation. Project cost remains zero. Job creation first held because endpoint-only Project configuration did not satisfy the Stage provider-Secret guard. Referencing the existing fixture inference Secret advanced to the next real failure: `stage Job credential sources changed`. The checked named-endpoint builder intentionally removes credproxy `envFrom`, selecting explicit endpoint/signing Secret references, while Stage credential validation requires legacy `envFrom` count/order. No Job was created. Endpoint credential composition is the next focused correction; no accounting bypass or fabricated runtime result was introduced.

[12 checks and 44 fingerprinted artifacts](evidence/stage-create-admission.json) retain red/green regression logs, uncached required workflow, captured source hashes and selected source/overlay archive, native emission validation, manager image/build identity, actual Project/Stage state and allowlisted Deployment/Job/Pod observations. Raw signed transports, private keys, certificates and kubeconfig remain outside the repository. The earlier startup/root failure evidence remains immutable. This packet qualifies the CREATE boundary and actual root preparation only; no accepted Task, runtime inference, browser milestone, complete A01–A19 row or delivery step becomes PASS. Stage aggregate outcomes, normal repair/rescope, full runtime/workbench fixtures and adoption/import/coexistence/rollback/deprecation/Helm/release remain open. F-93, default-parallel etcd and timing variance remain unresolved. Production Stage creation/dispatch stay gated; the full objective remains active.


### 2026-10-01 — Connect native Stage scopes and correct the production mobile viewport

Observed the actual CLI-created Stage-mode Project in the production browser before editing: it was labelled “Legacy project” and “0 legacy scopes.” At this initial capture the root Stage had not yet been created. The focused native ancestry regression (97976, exit 1) independently supplied a Stage, nested Stage and Task and observed only Project membership. The snapshot regression (54443, exit 1) observed native Project mode incorrectly adapted as legacy. Preserved these failures and the actual baseline screen; no fixture screenshot establishes runtime acceptance.

Added bounded Stage/Task read membership for native Projects. Authored same-Project references and immutable parent UID/kind/name must match actual controller references and current rooted ancestry. Conflicting labels, replaced parents/Projects, missing owners and cycles stay outside the tree. Legacy Projects retain their existing adapter and auxiliary owner-chain behavior. Project summary/detail now expose effective topology mode; native scope titles and observed current-generation conditions feed the shared snapshot, containment diagram and exact UID selection. Planner completion and executor success remain distinct from current accepted conditions. Native planning/execution declarations retain target UID, required revision and evidence kind; they do not resolve a replaced object by name. Stage reads were added to the chart's existing read-only dashboard role and its completeness assertion.

The complete API package passed before final style qualification (68077, exit 0). First broad frontend run selected an incompatible directory-specific Node runtime and failed 37/431 tests on unavailable localStorage; the installed explicit Node 22.22.1 command then passed **51 files and 431 tests** (26370, exit 0). TypeScript lint passed (5267). Production build passed (44689); JS gzip size is 338.17 kB and the existing bundle test passes, although Vite still reports its raw-chunk advisory. Offline locked dependency installation passed (14477). Initial snapshot lint lacked the ignored embedded demo fixture; `make demo-fixture` generated it through the established repository target. Lint then identified one constant and two preallocation findings, which were corrected. The initial Helm check selected Python without PyYAML; explicit existing Python 3.13/PyYAML 6.0.3 passed `make helm-rbac-assert`, preserving read-only verbs.

Final lint 1034 passed `make -o "$PWD/bin/golangci-lint" lint-fix` with zero issues. Fixed-source full workflow 21402 passed `GOFLAGS='-p=1 -v -count=1' make test` (exit 0), including supported manifests/generate/fmt/vet and envtest Kubernetes 1.36.2. All **47 tested Go packages** passed uncached: **2,407 top-level Go runs and 3,370 subtest runs including parents**. Separately, Ginkgo executed **403/451 controller specs** (48 skipped), **42/42 Systemloop**, and **9/9 webhooks**. Controller Ginkgo completed in 314.610s and package in 329.342s. Final no-aggregate and workspace diff checks passed. These results bind to the retained fixed source; concurrent runtime and acceptance edits were preserved.

Built the production dashboard (88511, exit 0) and ran separate read-only local instances against the existing dedicated Stage and legacy workbench Kind clusters. The actual newly created root Stage `92043c25-6310-4fbe-a88e-117f1bc94dc8` appears under Project `b302b2a6-7b5d-48f7-9e30-55c186061edf`, with its authored “Project outcome” title and observed conditions. Selecting it changes the URL and all following pane headers to that exact Stage identity. Desktop 1440×1000 captures have no observed browser exceptions or failed HTTP responses. The same bundle/read services preserve the actual retained legacy six-scope hierarchy, five role-specific Jobs/Pods and original Project UID. This is retained legacy read-fixture evidence, not a new legacy workflow or coexistence/rollback qualification.

The actual mobile check revealed a separate defect: HTML forced a 1280px viewport, so a 390px device rendered a miniature desktop layout. Retained the failing screen and observed 1280px viewport/document width. Changed the authored viewport to `width=device-width, initial-scale=1.0` and rebuilt (20172, exit 0). This changes only HTML; JS/CSS remain byte-identical. The full workflow source stayed immutable. A recorded canonical Go embed overlay built the final production HTML (91368, exit 0), and all dashboard package tests passed with that overlay (2542, exit 0). Actual 390×844 browser verification then observed **390px viewport and document width**, a usable Explorer, exact Stage selection, and successful navigation to all six default panes while retaining that Stage UID. No exceptions or failed HTTP responses were observed. The later viewport delta is qualified separately from the archived full workflow and frontend tests; no full-workflow result is attributed to an untested changed snapshot.

[21 checks, 47 fingerprinted artifacts, and 19 current source/bundle hashes](evidence/stage-workbench-native-scopes.json) retain commands, exit codes, executed counts, initial/final manifests, all 3,902 regular files in the verified source archive, the viewport overlay/delta, actual browser DOM/network/screens, and safe runtime/image identities. Development manager image ID is `sha256:9fe82bfa2333be26f9bb7b9658cfbd417a41f7d1e042cd3bed73ec4a1ab7c46d`; the initial native dashboard binary SHA256 is `f16b76d7be0e9e038a62a2c5d46059f579d5face9cc4f5de37fb6ecdbdb8c0c4`. Private configuration and credential material remain outside the packet.

The real run still has **no Task or native worker/check Pod**. Retained planning attempt `tide-stage-plan-885e6fbb448d9b850e8eb66bc7bdc9748abdfb7e` has a 10-cent pre-Job reservation and zero Project charges. The Budget pane incorrectly reports zero reservations because native durable receipt obligations are not yet connected; the actual runtime receipt and browser mismatch are retained as a required read-service correction. Native Stage inspector/artifact/revision services, expanded execution workflow and original-ancestry envelope accounting also remain unfinished. Root CREATE and planner preparation advanced through separate runtime work, whose next recorded failure is endpoint credential composition; this read/UI checkpoint does not resolve that admission failure. No accepted Task, Stage success, native live log, A01 runtime fixture, complete A01–A19 row or delivery step becomes PASS. Full runtime/workbench/adoption/import/coexistence/rollback/deprecation/release qualification remains open. F-93, default-parallel etcd and timing findings remain unresolved; production Stage creation/dispatch remain gated and the full objective remains active.


### 2026-10-01 — Read native durable reservations before Jobs and deduplicate retained work

The real native Budget observation above showed zero reservations despite the original root Stage's protected 10-cent planning receipt. The new endpoint regression initially failed all five cases (58095); the established Project helper had also seeded an unrelated 100-cent charge. Correcting only that fixture isolated the actual failures (9616, exit 1): Requested and Unknown receipts disappeared from reserved totals, and missing accounting protection incorrectly returned a successful snapshot. Settled and foreign-Project cases correctly remained excluded. Both diagnostic logs are retained.

Extracted the existing native admission obligation composition into shared `budget.ReadProjectObligations`. The dashboard now uses that projection for Stage-mode Projects and retains the legacy projection for legacy Projects. All native planner, executor and independent check receipts count before Job creation, including terminal/deleting financial sources outside current graph membership. Matching Jobs and receipts count once; conflicting identities, missing protection, incomplete scans and overflowing totals invalidate the whole read. Original Project ownership and existing exact settlement acknowledgement remain authoritative. Admission still preserves conservative unpublished/local coverage and executor-only lane classification. No caps, bypass constraints, prerequisite readiness, worker limits or other dispatch gates were waived; load-bearing log strings were unchanged.

Component qualification 95548 passed both complete API/budget packages (275 top-level runs, 573 subtest runs including parents; exit 0). Added pre-Job executor/check and retained-parent cases, verified reservation counts/headroom, and extended the existing native Job/receipt accounting test to exercise the shared read before settlement and after paid-source deletion. Two capitalized newly introduced error strings failed initial lint (41671); the focused lowercase correction passed final `make -o "$PWD/bin/golangci-lint" lint-fix` with zero issues (57973). Final selected race checks passed (17513, exit 0; five roots and 22 subtests). The earlier race source's exact error-string delta and manifest are retained separately.

Fixed-source full workflow 11283 passed `GOFLAGS='-p=1 -v -count=1' make test` (exit 0), including supported manifests/generate/fmt/vet and envtest Kubernetes 1.36.2. All **47 tested Go packages** passed uncached: **2,408 top-level Go runs and 3,377 subtest runs including parents**. Ginkgo separately executed **403/451 controller specs** (48 skipped), **42/42 Systemloop** and **9/9 webhooks**. Controller Ginkgo completed in 329.965s and package in 346.564s. Final no-aggregate and workspace diff checks passed. This complete archived source also includes the previously qualified native scope adapter and corrected device viewport. Concurrent runtime/acceptance changes outside the fixed copy remain preserved and need their own qualification.

Production dashboard build 23825 passed. Actual read-only browser/API observations of Project `b302b2a6-7b5d-48f7-9e30-55c186061edf` and root Stage `92043c25-6310-4fbe-a88e-117f1bc94dc8` now agree on **zero recorded cents, 10 reserved cents, one outstanding reservation, 100-cent cap and 90-cent headroom**. The original planning attempt `tide-stage-plan-885e6fbb448d9b850e8eb66bc7bdc9748abdfb7e` also has an actual suspended Job `830c16a3-8feb-48da-8011-51e92081a0e2`. Its matching receipt and Job remain one reservation, and Agents shows that actual Stage-owned planner without inventing a Pod/log source. Exact Stage selection, API totals, DOM/network and desktop screen are retained; no exceptions or failed HTTP responses were observed.

The safe namespace capture also retains concurrently progressed Projects: `stage-runtime-qualified` has Project UID `3740e3b5-c07a-4aab-aa4a-b2f3e9832e8f`, a completed actual executor Job `40b915d6-18ec-4179-b905-576a87f3d694`, and Task `d056b57b-1d0f-476b-91eb-ceb8deaaf3dd`. Its receipt is **Failed**, exactly settled at ten cents, with StageReady false/TaskAcceptancePending; Project recorded cost is eleven cents at inspection. Job completion did not establish acceptance. This read checkpoint does not qualify that workflow or resolve its failure, and does not claim the first real accepted Task milestone.

[12 checks and 23 fingerprinted artifacts](evidence/stage-workbench-native-reservations.json) retain exact commands, exits, counts, failed/green logs, all 3,902 verified regular source files, initial/final manifests, reconstruction delta, 23 matching source/bundle hashes and actual browser/API/Job/receipt/Pod identities. Native Stage executor envelope attribution through retained original ancestry and Git archives, inspector/artifact/revision services, expanded execution workflow and supported native streaming remain unfinished. Full runtime/UI/adoption/import/coexistence/rollback/deprecation/release qualification remains open. No complete A01–A19 row or delivery step becomes PASS; F-93, default-parallel etcd and timing findings remain unresolved. Production Stage creation/dispatch remain gated; the full objective remains active.


### 2026-10-01 — Compose named-endpoint credentials and run real planner/Task Jobs

Revalidated the actual `stage Job credential sources changed` failure. The checked endpoint builder deliberately selects explicit signing/API-key Secret references and clears legacy `envFrom`; the Stage credential boundary still required legacy Project provider sources. A regression using the real checked Job builder failed for planner, executor and verifier roles (69545, one top-level/three role failures). Credential selection now follows the resolved immutable provider profile for construction, reconstruction, preparation and retained Job validation. Named endpoints require only their selected signing/provider/CA Secret identities; unrelated missing legacy Project provider Secrets neither reach transport nor block it. Explicit credential references reject optional, duplicate, literal, changed-key or changed-signing forms and mixed legacy sources. Secret UID/version checks and the mandatory startup credential binding remain enforced; CA rotation invalidates provenance. Legacy source ordering and recovery remain unchanged. Focused sessions 74225 and 85645 passed three top-level tests, respectively 16 and 40 subtests including parents.

The corrected development manager created a real suspended planner Job, but activation exposed another transport mismatch: API storage defaults the endpoint CA Secret volume to `0644` (420 decimal), while the builder left its mode unset. The initial actual-API regression failed only because its fixture omitted a workspace claim (17011, one of 452 specs); correcting the fixture exposed the intended exact-spec mismatch (59814, one failed/451 skipped). Stage transport now sets that existing API default explicitly, preserving complete specification comparison and authored nondefault modes. Corrected actual-API session 90494 passed one of 452 specs in 5.584s. No comparison fields were dropped. A development overlay preparation script also rejected an ambiguous substring before writing; anchoring full lines corrected it.

Initial lint 88289 passed with zero issues. Final workflow 38309 stopped on one unnecessary conversion before launching tests; removed that conversion. Workflow 52999 then passed lint but failed the controller package's hard six-minute timeout: 46 other Go packages passed, 2,127 top-level/3,161 subtest passes were observed, Systemloop ran 42/42 and webhooks 9/9. Controller Ginkgo did not finish, so no completed-spec count is inferred. Its stack was in actual Task dispatch ancestry reads through the composed root fixture. Stopped only its two orphaned envtest processes whose executables matched this exact snapshot; unrelated older processes were preserved. An initial diagnostic selected the separate root-intent cases (99492, two of 452 passed, 9.393s); the exact active Task dispatch case then passed (20564, one of 452, 28.731s).

Required uncached retry 66597 passed `GOFLAGS='-p=1 -v -count=1' make test` (exit 0) without source changes after the passing lint. All 47 tested Go packages passed: 2,408 top-level Go passes and 3,398 subtest passes including parents. Separately, controller Ginkgo executed 404/452 specs (48 skipped) in 332.093s, Systemloop 42/42 and webhooks 9/9. Controller package completed in 351.262s. Supported manifests/generate/fmt/vet and envtest Kubernetes 1.36.2 ran; no-aggregate validation and workspace diff check passed. All 4,770 fingerprinted files remained unchanged across final qualification; all eleven changed and nine captured context sources match the workspace. Concurrent unrelated work was preserved. One passing retry does not establish the timeout's cause or close F-93/default-parallel etcd/timing variance.

The first actual suspended Job's token lost full-runtime headroom during debugging. It remains held with its original attempt and 10-cent reservation; no token was renewed. A second real CLI fixture admitted, bound and activated its planner Job, and checkout succeeded, but the loaded older proxy image exited on unsupported `-require-stage-credentials`. Preserved both attempts. Rebuilt the current credential proxy from the qualified source, verified the actual image supports the required flag, and published a separate pinned manifest `sha256:5287ddff582c3476ce5d2feeb79177789adcf34c4116c3fab274baf9f7189454` (config ID `sha256:10c0383e0ce8dac335f4c4f236c8ba441182d9917d6fc4a06864afafd19f557d`). The existing native image's 32 shipped Python sources exactly match the fixed snapshot; all ten retained native/push context sources from the earlier image qualification also match. Older transport holds and expired unbound-attempt recovery remain open qualification cases; failed Jobs were not mutated or replaced.

Created `stage-runtime-qualified` through the real CLI with the pinned native image and endpoint-only configuration. Project UID is `3740e3b5-c07a-4aab-aa4a-b2f3e9832e8f`; its normal clone recorded base `1169014db8361d188083bbaa9bd5e256f756a1a2`. Root Stage UID `574e9ce3-cb09-488c-83a4-818206f3cf2f` was admitted normally. Planner attempt `tide-stage-plan-6f78b7ab37135f768cf34ba5e5e15bedd68d8edc` bound Job UID `02a29994-ea74-4e1b-b2d8-80c809895882`, activated and completed in the actual native Pod. Two real deterministic requests performed `git_read` and `StagePlannerEmission`; normal manager processing retained output, settled usage and admitted revision 1 with one Task. The native profile's fixed *rates* priced that output at 1 cent for 20 tokens; 10 cents was the reservation estimate, not a fixed attempt charge. Project cap stayed 100 cents throughout.

Normal materialization created Task UID `d056b57b-1d0f-476b-91eb-ceb8deaaf3dd`. Executor attempt `tide-stage-task-7aa73fd697dac4f117c6d3517cd2b93a12ac5fba` bound Job UID `40b915d6-18ec-4179-b905-576a87f3d694`; its actual native Pod performed two further requests (`write_file`, then final), committed one output and exited zero. Read-only PVC inspection verifies commit `23d65ef252299c3fc0898bc0804cee83732bd2bc`, parent equal to the original base, and `result.txt` containing exactly the 14 bytes `fixture result` (SHA256 `bc4e5d54eb57cccf71e6b1e926ea7fe979ee04cdc883ba550ac827f576e89787`). Native repository `git fsck --full` passes. Project integration branch remains at the original base; no promotion or accepted work is claimed.

The actual native executor output reports completed/exit zero and known 1-cent usage but omits `taskUID`, `attemptID` and `completedAt`. The strict Stage runtime reader therefore correctly rejects it. Native `_stage_output_identity` currently covers Stage planners/checks, and the executor success writer passes no identity. The controller retained an immutable `invalid_output` failure with conservative 10-cent Unknown usage. Its output bytes exactly match status SHA256 `889f1ca8404071e99a7b06bf341c3a248222f171761f79008ee582703d0de692`; original native bytes are retained separately. Project ledger is exactly 11 cents/20 known tokens/one Unknown dispatch; Task ledger is 10 cents. No old charge or settlement archive was rewritten. Extending native Stage-owned executor identity emission, including terminal failures, is the next runtime correction. A guessed Pod name and repository path failed inspection; actual inventory/hierarchy then identified the correct Pod and bare repository. No workspace or completion state was seeded.

[24 checks and 84 fingerprinted artifacts](evidence/stage-endpoint-credential-runtime.json) retain red/green credential/defaulting regressions, all required workflow outcomes and diagnostics, source manifests/archive/overlays, current proxy image/build identity, actual Project/Stage/Task/Job/Pod states and costs, four inference request observations, native/fallback output bytes, Git references/integrity and read-only collector configuration. Raw signed transports, credential bindings, private signing/TLS values and kubeconfig stay outside the repository. Production gates remain false. This is actual planner/Task execution evidence, not accepted Task or Stage evidence, and no browser milestone, complete A01–A19 row or delivery step becomes PASS. Aggregate outcomes, normal repair/rescope, complete runtime/workbench fixtures, adoption/import/coexistence/rollback/deprecation/Helm/release and outstanding timing findings remain open. The full objective remains active.

### 2026-10-01 — First native Stage Task accepted through real runtime and browser

Observed the previous native executor's missing owner/attempt/completion identity before changing source. Added an offline full-entrypoint regression: all five Stage terminal cases failed on absent `taskUID`, while five legacy-shape cases passed (41253, exit 1). Extended the existing identity helper using the exact published `tide-stage-task-[a-f0-9]{40}` transport format, executor role, Task level and original Task/loop UID binding. Executor success, empty diff, scope rejection and commit failures now carry identity; shared pre-model and inference failures carry it too. Existing usage remains intact, and pre-model failures do not fabricate zero usage. Legacy envelopes retain their previous output shape. The ten regressions then passed (80428, exit 0).

The required locked Python workflow initially stopped at sandboxed uv cache access before tests (80906, exit 2). Approved `make test-langgraph-verifier` passed **622 tests in 94.67 seconds** (95901, exit 0). This change edits two Python files only; no Go or API/marker edits were made. The earlier required Go lint/test qualification remains in `stage-endpoint-credential-runtime.json`; it is not attributed to later independent dashboard changes. The copied source inventory has 4,771 fingerprints and no changes throughout this qualification. All 72 native Python/test/lock/config files match the current workspace. Thirty-two actual shipped Python files match the fixed snapshot. The first image build selected the snapshot before copying had completed and failed without producing an image (86429, exit 1); the completed snapshot build passed (60440, exit 0). Kind load passed (83909). An early image lookup similarly ran before load completion and made no mutation; after terminal load success the actual manifest was pinned. These are orchestration errors, not runtime passes.

Built worker config `sha256:ef62d315f9013e717d9d778bab4697fc029388447ecb4e8b10cbdbd02647a45d`, manifest `sha256:24b59f30d7bf6c6d54da8a55602b8643441f53a7e333d64bafa61775566f5513`. Updated only worker/verifier image settings on the existing dedicated development manager, preserving its qualified manager/proxy images, endpoint profile and development overlays. Rollout passed (30764). Production source and its four gate-bearing files remain unchanged; development enablement provenance is retained from the previous packet. Created `stage-runtime-identity` through the real CLI (exit 0), Project UID `65921267-6696-49b1-b479-36a89700f0f7`, cap 100 cents. Normal init/clone established original base `1169014db8361d188083bbaa9bd5e256f756a1a2`; no CR status, runtime envelope, reservation, output or workspace was manually seeded.

Root Stage UID `edf41558-dacc-4e7b-b4fe-e07aff0b198b` ran planner attempt `tide-stage-plan-9fb08146747b69dce5c64ae1cd1206e841d51a43`, Job UID `ca2bb683-d65d-4529-b15b-94beb0efc9d0`. Two real fixture calls (`git_read`, `StagePlannerEmission`) produced and normally admitted revision 1. Materialization created Task UID `b970591a-81d3-42ca-bd3d-834a59fd4e86`. Executor attempt `tide-stage-task-24ec4985f9df1101a4e020a6124ca78825cc8d22`, Job UID `63613859-f172-44fe-ba6c-e26a513a9b3b`, performed `write_file` and final inference, committed candidate `90ae605b4e1a42b28e7be4cf9216b350a2c3f75c` and exited zero. Its native identity was accepted by the strict reader; retained output bytes match status SHA256 `53d199ff6098d504b0db367b8dec5e16733545071bccf6032b37edb5e77f4334`. Executor completion established no independent acceptance.

Normal reconciliation built integrated checkpoint `73168ae283c66eebbaca30a9f8806ab664a51c8d` and independent check attempt `tide-stage-check-e0f728f5ca57d060a2653458e92fed3296e12695`, Job UID `99107812-932a-48b5-b10d-cf70504c6407`. Its actual native Pod ran integration `test -f README.md` and verification `test "$(cat result.txt)" = "fixture result"`, both exit 0; two further fixture calls (`git_read`, `GateDecision`) produced APPROVED. The check authenticated `result.txt` at the integrated commit: exactly 14 bytes `fixture result`, SHA256 `bc4e5d54eb57cccf71e6b1e926ea7fe979ee04cdc883ba550ac827f576e89787`. Checker retained bytes match status SHA256 `2f064eef52d63f9fc172db618fb7d689a22f91a975314e532f9b8681e2eae8e0`. Immutable acceptance commit `d48c5c4a4bff52b000e0a1300ed335897f799303` binds original ancestry, execution, settlement, integrated/checkpoint commit, successful commands, exact artifact and approved verdict. Normal publication advanced the Project integration branch and recorded current-generation `StageReady=True`, reason `TaskAccepted`, at `2026-10-01T13:06:15Z`. This proves one normal native Stage-owned Task accepted completion; Stage and Project aggregate acceptance still remain explicitly unavailable.

All three attempts settled at **1 cent / 20 known tokens each**. Project ledger is exactly **3 cents / 60 tokens / zero Unknown dispatches**, with zero pending usage and zero outstanding reservations in the actual dashboard. Task all-role ledger is 2 cents; its executor receipt is 1 cent and independent checker is 1 cent. Both immutable charge archives agree with exact outputs. Native and Go-retained JSON have different serialization; the first audit incorrectly compared an explicit native `costUnknown:false` with Go omission and failed. Corrected semantic normalization verifies every other usage value and all identity/timestamp fields exactly, while retained raw bytes match their recorded hashes. Earlier `stage-runtime-qualified` remains at 11 cents / 20 known tokens / one Unknown; its failed attempt and conservative charge were not reclassified. Native Git `fsck --full` passes. A collector first selected the executor archive filename for the checker and failed (90500); actual `ls-tree` and source identify `check-settlement.json`, and corrected collection passed (48014).

Actual Chrome 154 in a fresh isolated browser context, without API interception, observed the same Project/Task UID and Accepted state across Explorer and containment Workflow, with all six default panes present. Agents lists the actual successful planner/executor/verifier Jobs and Pods. Budget matches 3 cents, 60 tokens, zero Unknowns and zero reserved cents. Native inspection shows current TaskAccepted, containing revision/seal, policies, required commands/artifact paths and original executor/check receipt identities. Bound Logs to exact executor Pod UID `1fec0542-5ea6-4af0-a964-18ca570712f7`; successful native subagent stdout is empty and honestly ended at zero lines. Selecting its actual `worktree-checkout` container streamed the retained checkout line naming the exact attempt and original base. Current captures have no runtime exceptions or HTTP failures. Earlier budget-dashboard capture used a persisted Evidence layout and older inspector; it is retained separately. A CDP reattachment reset viewport metrics; separately retained desktop captures restore 1600×1100 explicitly. Screenshots and actual DOM/hierarchy were inspected. Current native-inspector binary/source context is independently archived and is not claimed as covered by this Python-only workflow. An unused older-snapshot dashboard built here was stopped; existing servers and unrelated work remain preserved.

Artifact HTTP returns 200 with `state:error`: the host-run dashboard cannot resolve `repo.stage-first.svc`. Artifact content was independently authenticated in native immutable Git evidence, but browser artifact viewing remains **unqualified**. Next observe the same service from inside Kind before attributing its remaining behavior to a source defect; remote-branch publication and revision-bound local artifact reads may still need composition. Browser Budget also retains its existing role-attribution limitation. The first accepted Task milestone does not complete the two-Task A01 fixture or any full A01–A19 row. Nested/concurrent/gates, meaningful write-boundary interruptions and recovery, repair/rescope, aggregate outcomes, full workbench/artifact qualification, import/legacy coexistence/rollback/deprecation/Helm/release and outstanding timing findings remain open.

[26 checks and 93 fingerprinted artifacts](evidence/stage-executor-native-acceptance.json) retain red/green regressions, required workflow and build outcomes, 4,771-file manifest/audit, 83 selected source fingerprints/archive, 85 browser source-context fingerprints/archive, actual CLI/Project/Stage/Task/Job/Pod observations, six deterministic requests, native/retained outputs, immutable charges and acceptance, exact artifact bytes, Git integrity, browser DOM/screenshots and known limitations. Private raw transports, signing/TLS values and kubeconfig are excluded; an independent audit privately decoded the three original native Job tokens and verified no token value appears in any retained artifact or decompressed source archive. A nonexistent aggregate-check target failed before the inspected real `make verify-no-aggregates` passed; `git diff --check` passes. No production gate was enabled and no complete delivery step was marked PASS. The full objective remains active.


### 2026-10-01 — Connect native Stage inspection and fence exact approval handoffs

Delivery steps 2/4 and A11/A13–A16 progress only; no complete acceptance row or delivery step becomes PASS. The full adoption objective remains active. Observed the actual `stage-runtime-qualified` Stage/Task in the production embedded dashboard before editing. The Stage inspector returned empty state/conditions, built-in legacy `auto` gating and a legacy one-shot approval description despite a real completed planner and revision 1. The Task inspector omitted its failed executor attempt and exact settlement. API reproducer 77284 failed both native identity cases. The first frontend red attempt used the wrong working-directory prefix and ran only two existing legacy tests; a corrected initial fixture still selected Project. Retained these harness limitations and then proved the final identity-matched Task fixture fails the pre-change component (16913, exit 1, two legacy passes/one native failure).

Added native inspection through the existing authoritative Stage/Task ancestry and policy resolvers. The read response retains actual conditions and their observed generations, current plan/manifest references and acceptance criteria, pending/admitted revision and policy bindings, stale/matching approval, explicit no-work proposals, leaf policy inheritance sources and independent planner/executor/check receipts. Task acceptance checks use the existing contract resolver. A final read of every relevant Project/Stage/Task UID/resourceVersion refuses mixed snapshots; two injected version-change cases pass. These are observed contracts and bindings, not Git content authentication or accepted outcome evidence. Existing legacy inspection and exact annotation handoffs remain intact.

Native approval handoffs use the supported `tide approve stage/name --namespace … --revision … --digest … --expected-uid … --project-uid … --resource-version … --actor …` target. The browser requires operator-supplied provenance, quotes it as shell data and only copies the command. Component checks prove copying submits no HTTP mutation. Actual browser recheck found an unsealed pending record retained alongside the same admitted revision; regression 43869 failed the added case, then the focused correction suppresses that already admitted target. Stale content/policy, sealed pending records, missing identity and terminating scopes also refuse a command. No approval was executed from these observations.

Used the production embedded bundle and real dedicated Kind data at 1440×960, 1280×800 and 390×844. The final Stage view shows Project `3740e3b5-c07a-4aab-aa4a-b2f3e9832e8f`, Stage `574e9ce3-cb09-488c-83a4-818206f3cf2f`, revision 1, plan digest `3ea6fdb0f4e3cdcf0201469c9ac331e0f9fb97629ba3b50e96d22ba89bd03a84`, policy digest `2829d72ba430e2046a947dd5492551eb089673b9918750d09960729769a78d4c` and current admission seal. Expanded actual policy sources agree with the API. Task `d056b57b-1d0f-476b-91eb-ceb8deaaf3dd` shows executor Job `40b915d6-18ec-4179-b905-576a87f3d694`, Failed receipt, exact conservative 10-cent charge and no independent check, while the retained actual Pod exited zero. Project accounting remains 11 cents, zero reservations. This agrees with the strict invalid-output runtime evidence in the preceding endpoint/credential record; no charge or archive was changed. Planner receipt has no exact per-attempt cost field, so its inspector charge is explicitly unavailable rather than substituting the 10-cent reservation estimate.

The long actual Task heading clipped horizontally inside the mobile Evidence pane (372px client width/393px scroll width). A focused heading-wrap correction gives 372px/372px with a 390px viewport/document width; actual screenshot inspected. The initial focus-capture expression had a harness quoting defect, corrected by explicit browser evaluation/focused-pane assertions. Final browser application exceptions are zero. Stage artifact fetching still returns HTTP 400; the legacy Task artifact prefix/response does not establish native accepted evidence. Native pinned Git artifact/check/acceptance, retained original-ancestry envelopes, scope-summary current-attempt acceptance verification, full native workflow expansion and Stage stream/event qualification remain required work. Required read services are not replaced by the new metadata inspection.

Required final lint 30645 passes with zero issues. Full React suite 90751 passes 51 files/433 tests; the sole later CSS change is checked by a fresh production build, the bundle/component gate (97204: 3 files/8 tests) and real mobile observation. Fixed the existing TypeScript-target `replaceAll` incompatibility and a fixture ResourceKind annotation before qualification; retained failed lint/build results. Final embedded JS is 339.82KB gzip and passes the existing 500KB compressed gate; Vite's larger raw-chunk advisory remains. Dashboard build 68805 passes. Final uncached `GOFLAGS='-p=1 -v -count=1' make test` 47625 exits 0: all 47 Go packages, 2,411 top-level runs and 3,391 subtest runs including parents. Controller Ginkgo executes 403/451 specs (48 skipped) in 315.715s; Systemloop 42/42 and webhooks 9/9. Controller package takes 330.124s. Supported manifests/generate/fmt/vet and envtest Kubernetes 1.36.2 execute. Earlier pre-guard full workflow 41164 also exits 0 and is retained separately. No-aggregate and workspace diff checks pass. F-93/default-parallel etcd remain unresolved; these package-serial unit passes do not disposition them.

[28 checks and 67 fingerprinted artifacts](evidence/stage-workbench-native-inspector.json) retain red/green and all failed harness/type outcomes, full source archive/manifests and verification, before-admission source/bundle overlays, production browser DOM/network/screenshots, current Job/Pod status/exit codes/image identities, accounting, collector/observer code and tool versions. All 3,907 final input files remain unchanged across final qualification; generated `cover.out` changes as expected and is retained in the 3,908-file archive. All 32 captured changed/prior-workbench source and bundle hashes match the workspace; twelve unrelated concurrent source differences are reported and preserved, not implicitly qualified. No production defaults were enabled, deployment performed, legacy execution rewritten or historical identity replaced. First real accepted Task, full two-Task/nested/concurrent/gate/failure/repair/rescope/recovery fixtures and adoption/import/coexistence/rollback/deprecation/Helm/release remain open.

### 2026-10-01 — Authenticate and display retained native Stage artifacts

Delivery steps 2/4 and A11/A13/A16/A17 progress only. The full adoption objective remains unfinished; no complete acceptance row or delivery step becomes PASS. First moved the unchanged dashboard into the existing dedicated `tide-stage-check-20261001` cluster and observed the actual failing artifact endpoint. In-cluster DNS worked, but the Project run branch did not exist on the remote Git fixture. The original accepted evidence was retained in the Project UID's shared bare workspace. This distinguishes the earlier host DNS failure from the missing required native read service.

Native artifact requests now require namespace, Project UID and scope UID, resolve authoritative rooted membership, and read exact status/spec-pinned Git references from the original UID workspace. Each request uses descriptor-rooted read-only Git storage; directory substitution, escaping symlinks/alternates and write operations cannot redirect or mutate the store. Commit/path/hash/source identity, regular committed file type and existing two-megabyte per-file bounds are checked, with bounded artifact inventory/batch size. Final Project/member UID/resourceVersion reads refuse mixed snapshots and conflicting evidence returns no partial file batch. Native reads use neither remote Git nor Secret reads; the legacy remote adapter remains covered by the existing unit workflow.

The accepted Task reader shares the existing immutable acceptance and current membership, approval, effective policy and integration-branch checks. A separate observation entry fences Task identity/version without acquiring a Lease or granting admission/dispatch authority. Planner completion and executor/check outputs retain distinct labels. The workbench displays each file's commit, SHA-256, scope UID and attempt, so duplicate `out.json` paths switch to the correct evidence. Binary bytes are encoded losslessly and offered as a download. The Helm dashboard mounts the established workspace PVC read-only at both volume and container boundaries.

Initial native API tests exposed a fake-client list snapshot omission and namespace defaulting before complete identity validation. Corrected the fixture and the real validation order. Focused API qualification passes five top-level tests/nineteen results including subtests, covering actual accepted bytes, unavailable acceptance, policy/plan/branch/output changes, missing acceptance, replaced/incomplete identity and filesystem escape/write attempts. The frontend workflow passes 51 files/435 tests, including duplicate-path keyboard selection and exact binary downloads. Helm lint/render, read-only RBAC, telemetry permutations and explicit workspace mount assertions pass. Linter bootstrap removed the installed custom binary before a sandbox-blocked download; restored its surviving pinned base binary and rebuilt the required logcheck plugin. Retained plugin/cache/bootstrap and code-style failures. Final required custom lint passes with zero issues.

The first serialized Go workflow timed out in the controller package's hard six-minute limit while lint and Linux compilation also ran; 46 other tested packages passed, nineteen from cache. No completed controller count is inferred. Stopped only that run's two positively identified orphan envtest processes. Required uncached retry `GOFLAGS='-p=1 -v -count=1' make test` (82163) ran without competing builds/lint and exits zero: all 47 tested packages, 2,417 top-level passes and 3,433 subtest passes including parents. Controller Ginkgo executes 404/452 specs, 48 skips, in 320.387s; its package completes in 335.853s. Systemloop passes 42/42 and webhooks 9/9. The original timeout, F-93 and default-parallel etcd timing findings remain retained and open.

Built the fixed-source dashboard `tide-stage-dashboard:20261002-artifacts`, actual image configuration/running identity `sha256:c629580cb12cdffd1c26a48748f72e603bc6cf72e2528f1d0ad61b81092fcf03`. Ready Pod UID is `86d06253-1cb8-4e57-98f5-f433f8c18395`; only this development dashboard Deployment changed. Its PVC mount is read-only without a filesystem-group ownership change or scratch volume. Existing manager/worker images and production creation/dispatch gates remain unchanged. The fixed snapshot and workspace match all 1,193 captured files after lint, complete tests and browser verification.

Actual Chrome 154.0.8037.93, with no API interception, observes the original accepted Task `b970591a-81d3-42ca-bd3d-834a59fd4e86`. Native Project/Stage/Task artifact endpoints return HTTP 200 `available`, respectively one/three/four files. All eight exact file bodies match their recorded lengths, commits, hashes and scope identities. The Task's accepted `result.txt` is exactly 14 bytes, `fixture result`, at integrated commit `73168ae283c66eebbaca30a9f8806ab664a51c8d`, SHA-256 `bc4e5d54eb57cccf71e6b1e926ea7fe979ee04cdc883ba550ac827f576e89787`. The acceptance record and distinct executor/checker outputs match their original attempts. Accounting remains 3 cents/60 tokens/zero Unknown dispatches/zero reservations; all sixteen Git references are unchanged and `git fsck --full` passes.

Visually inspected the accepted file, Stage plan and Project root proposal in the production workbench. Real keyboard ArrowLeft switches to the executor commit/attempt and moves focus correctly. A follow-up initially asserted a 390-pixel viewport after attaching a new CDP session, which had reverted to the 756-pixel default. Actual hierarchy inspection showed no element overflow; corrected the observer, with no product change. The explicit 390×844 check passes: document width 390 and artifact client/scroll widths both 352, with the accepted bytes and all four tabs accessible. Browser captures include all six initial default panes, exact Job/Pod source selection, native inspection and scope deep links; no runtime exception or failed API response was observed. Successful native subagent stdout remains empty; this packet does not claim new checkout-log content qualification.

[35 checks and 80 fingerprinted artifacts](evidence/stage-workbench-native-artifacts.json) retain failing/passing workflows, 352 selected source hashes/archive, the 1,193-file manifest/audits, original runtime fixture provenance, image/Pod identity, exact API evidence/accounting, actual browser DOM/network/screenshots, keyboard/mobile observations and observer scripts. Seven captured signed transports were privately checked and excluded from published files and uncompressed archive members; raw Job environments remain private. Native artifact viewing for this first accepted Task is qualified. Stage/Project aggregate acceptance, the complete two-Task A01 fixture, nested/concurrent/gate/failure/repair/rescope/interruption qualification, import/coexistence/rollback/release and the remaining workbench acceptance scenarios remain outstanding.

### 2026-10-01 — Accept two dependent native Tasks and retain disk-pressure recovery

Delivery steps 3/4 and A01/A09/A10/A11/A15/A16 progress only. Both real Stage Tasks now reach accepted completion, but **A01 remains incomplete** because parent Stage and Project acceptance are not implemented. Added deterministic `/api/two/v1` inference responses with two native children, an accepted prerequisite, independent file-content checks, and a second check of the first Task's file. Ten response checks pass, including six byte-identical original `/api/v1` cases; the production native emission schema and endpoint registry parser pass. The existing inference response path remains compatible. Only the fixture and its README changed; manager, worker and dashboard binaries retain their previous fixed-source qualification. All 352 source hashes from the native artifact packet still match. No new Go, worker or frontend test-suite result is inferred.

Preserved setup failures before starting the recovered workflow: the first additional server Pod mounted a ConfigMap without its required `server.py`; the replacement became ready. An `/api/v2` endpoint then failed the existing production registry requirement that OpenAI bases end in `/v1`. Corrected the fixture prefix to `/api/two/v1`, verified it with `ParseInferenceEndpoints`, and completed the development manager rollout. Original inference Pods and profiles were retained; only the Service selector and the additional development profile changed. Production creation/dispatch defaults remain disabled.

The first CLI-created Project, UID `5f546b83-7f7e-49ef-9d8c-6ef09ced0a29`, reached its real planner Job, UID `1c315888-535e-4509-816b-8a7293bc0355`. Its envelope-writer failed with **No space left on device**, before checkout or inference. Docker's VM had zero usable space and adequate inodes. Two filtered cache-only cleanup commands reclaimed zero bytes; direct cache-only cleanup then reclaimed **5.555 GB**, leaving 5.3 GB usable. No images, containers, volumes or runtime evidence were removed. After a UID/resourceVersion-fenced observation annotation triggered ordinary reconciliation, the existing cleanup path retained original attempt `tide-stage-plan-95857401faf2149685183641fb18d0ed1bf0cd34`, recorded an immutable failed output, and settled ten cents/one Unknown dispatch. No attempt, token, charge or acceptance was rewritten. The Git archive excludes only unreadable, uncommitted `objects/pack/tmp_obj_*` cache files left by ENOSPC; those files remain on the volume. Both retained repository archives pass `git fsck --full`.

Created `stage-two-task-recovered-1790911896` through the real CLI, exit zero; Project UID `697b80f6-a63c-4a28-989b-5484e5e78144`, root Stage UID `5a105604-2dd7-4a9a-82a5-96c3e0cf6980`. Normal init/clone/root admission/planning materialized Tasks `3f6a98fb-d588-4bfc-be66-353d8bd33028` and `6455c386-9cae-483d-a65c-2835792b51d7`. Captured 311 chronological observations, including **62 before prerequisite acceptance** with no dependent execution intent or reservation, and **30 after executor completion while acceptance remained false**. The initial 300-poll bound expired during a contention delay; continuation completed successfully. Raw capture indices briefly overlapped; filtered chronological observations are retained and raw signed transports are excluded.

First acceptance integrated commit `f497e1efc5dd8e73ffb28ed3e475ef5d7312d80b`. The second immutable input pins exactly that commit, first Task UID/revision and acceptance artifact hash. Its checker passed the integration gate, its own `second.txt` command and the accepted prerequisite's `result.txt` command. Final integrated commit is `5b97f00bf8a2ba0dd71131fd3360ef8a2f6a885c`; Git ancestry confirms it descends from accepted first work. Exact files are `fixture result` and `fixture second`, with hashes `bc4e5d54eb57cccf71e6b1e926ea7fe979ee04cdc883ba550ac827f576e89787` and `658ee6303498f2f234c4eaf68691d6a1fadf5360def0e6fade283fd51ab267bc`. All five native Jobs/Pods completed: one planner, two executors and two independent checkers. Including init/clone, seven historical Job/Pod identities are retained. Namespace inventory contains zero Milestone/Phase/Plan containers. Exact Project accounting is **5 cents/100 tokens/zero Unknown dispatches/zero pending usage/zero reservations**; each executor/checker charge is one cent with its immutable original ancestry archive.

Actual Chrome 154.0.8037.93 observes both accepted Tasks through production endpoints at 1440×960, 1280×800 and 390×844. Visually inspected six default panes, five dispatches, both accepted files with commit/hash/UID/attempt provenance, and narrow artifact access without page overflow. Both native artifact endpoints return `available` with four files. Browser and Kubernetes accounting agree. The second executor's exact Pod UID `a3cc5778-ad33-41d5-858a-1b7d77f14f42` streams 257 characters from `worktree-checkout`, including its accepted base; empty successful subagent stdout remains honestly ended. Main browser verification has zero exceptions and failed API responses. A follow-up harness quotation error and archive permission failures were corrected and retained without changing product code.

[33 checks and 95 fingerprinted artifacts](evidence/stage-two-task-native-acceptance.json) retain exact acceptance/check/settlement/input/output bytes, full rooted repositories, transitions and Job/Pod status, source/image identity, original failures and recovery, commands/observers and actual browser DOM/network/screenshots. Privacy checks exclude thirteen observed signed tokens and their transports from published bytes, expanded archive members and decoded Git objects. The second intent followed first acceptance by **165.247 seconds**, with repeated Project Lease contention and error backoff; native prerequisite watches and hold scheduling need correction and qualification. Stage/Project acceptance, complete A01, remaining bounded runtime/UI scenarios, budget role/model attribution, import/coexistence/rollback/release, F-93 and default-parallel etcd timing remain open.


### 2026-10-02 — Wake native accepted prerequisites and bound ordinary Lease contention

Delivery steps 3/4 and A01/A09/A10/A15/A16 progress only. The previous two-Task run observed 165.247 seconds between accepted first work and the dependent intent. Reproduced the missing native notification in focused tests: the existing global Task watch compared legacy phase/dependency fields and mapped legacy names, while native Tasks carry UID-bound execution prerequisites and accepted evidence. Added a separate bounded authoritative Project inventory mapper for direct native Task prerequisites and Task declarations inherited through containing Stages. It excludes self, deleting, foreign namespace/Project and wrong-UID targets, and handles ancestor cycles defensively. Native membership, dependency, executor/checker receipt and accepted-condition changes now trigger the existing watch; resourceVersion-only and unrelated-condition updates remain excluded. Notifications carry no admission authority. Original current-input, membership, approval, capacity, accounting and accepted-prerequisite checks still execute under the original Project Lease.

Reproduced ordinary contention returning an error alongside its one-second retry, which invokes exponential workqueue backoff. The admission observer now records a bare Lease-busy result as an explicit held condition and retains bounded polling. Status-write failures still propagate. A further regression exposed that using `errors.Is` here could also hide a joined cleanup failure; corrected the comparison to the exact sentinel and retained the red case. The final regression fixture initially used an outdated resourceVersion after recording that joined error; re-fetching before its deliberate condition mutation corrected the fixture. No runtime status or reservation was seeded or patched for qualification.

Final focused tests execute four top-level cases and fourteen subtests, exit zero. Required custom lint `make -o /Users/justinsearles/Projects/tide/bin/golangci-lint lint-fix` reports zero issues. Final uncached `GOFLAGS='-p=1 -v -count=1' make test` (99472) exits zero: all 47 tested packages, 2,420 top-level passes and 3,439 subtest passes including nested parents. Controller Ginkgo executes 404/452 specs, 48 skips, in 311.339s; systemloop passes 42/42 in 8.826s and webhooks 9/9 in 6.789s. All 1,195 captured workspace/source snapshot fingerprints remain identical after the workflow. The earlier green run preceded the joined-error correction and is retained separately. Serial qualification does not close default-parallel etcd timing or F-93.

The initial Linux build exposed that the prior dashboard source snapshot omitted the manager entrypoint. Retained the build failure, added twelve unchanged manager source/test files with hashes, and canonicalized the four previously qualified development overlay paths to macOS `/private/tmp`. Compiler invocation evidence confirms the exact three webhook overlays and manager overlay were compiled. The complete retained build snapshot has 1,207 files. New manager binary SHA-256 is `a0b6fc991eb067ec48f05b8f62254a6263eeec16f9358f394c186c4ed074df3a`; image `tide-stage-manager:20261002-prerequisite-watch` has actual running identity `sha256:58740a5b4e68df019039ee6cfe8261fa09a8664063fa80115707e2ad0dd00b47`. UID/resourceVersion-fenced patch changed only the isolated development manager image. Ready Pod UID is `e3404ab9-9c2d-4195-be94-ca9e8f417b67`. Worker, dashboard, endpoint profiles and configuration remain their prior qualified values; production gates remain disabled.

Real CLI apply created Project `stage-prerequisite-watch-1790914016`, UID `7f2a5a70-546f-4a81-b0dc-f7645bb384e9`, root Stage UID `f41e1efc-80b2-492a-9e0f-b2d453102719`. Captured 175 chronological Project observations. In 66 observations before first acceptance, including 32 after executor completion, the dependent had neither an execution intent/reservation receipt nor a Job. First acceptance was observed at `2026-10-02T04:42:17.919807Z`; dependent intent at `04:42:20.930261Z`, **3.010454 seconds later**. Both real Tasks, UIDs `e9dc23a5-0673-4b40-9b82-c3636a0d688d` and `a928444b-9c46-4ff4-a316-474713c4e100`, reached accepted completion. Second immutable input pins accepted first commit `adc96d7c540c29258b01cd6df8b03512894d772a`, exact prerequisite UID/revision and acceptance hash. Final integration `6e21677fb6988efc55cec62f1a77b57ba21b5a8c` descends from it. Independent integration/file checks pass, exact file bytes match, and both live and archived Git integrity checks pass. All five native Jobs/Pods succeeded; seven historical Job/Pod identities and fifteen native container logs are retained. Namespace contains zero Milestone/Phase/Plan objects. Exact Project charge is five cents/100 tokens, zero Unknown/pending usage/reservations. Previous accepted Projects retain their three/five-cent charges, and the disk-failed Project retains ten cents/one Unknown dispatch.

Actual Chrome 154.0.8037.93, without API interception, observes five dispatches and both accepted Task artifacts through the production read APIs. Visually verified all six default panes at 1440×960, both accepted files and provenance at 1280×800, and 390×844 artifact access without page overflow. Browser accounting agrees exactly; each Task artifact endpoint returns four available files. The second executor's exact Pod UID `0711976e-b2f9-4440-8fd3-ecdb3ff68fb2` streams 257 characters of real `worktree-checkout` output including its accepted base. Browser verification reports zero exceptions and failed responses.

[33 checks and 92 fingerprinted artifacts](evidence/stage-native-prerequisite-watch.json) retain regressions, original failures, final workflow/build commands, source/archive and compiled-overlay identity, immutable receipts and rooted Git, chronological transitions, accounting preservation and actual browser observations. Eighteen observed signed tokens and their transports were privately checked and excluded from published bytes, expanded archive members and decoded Git objects. The observed prerequisite/contention delay is corrected for this real two-Task repeat; no general latency guarantee is inferred. **A01 remains incomplete:** Stage/Project acceptance is still explicitly unavailable. Native Stage acceptance prerequisites and other gates, nested/concurrent/failure/repair/rescope/interruption fixtures, remaining workbench attribution, import/coexistence/rollback/release and outstanding historical findings remain open.

## 2026-10-02 — Retain independent Stage outcome subjects and durable verifier intents

The native two-Task runtime still supplies accepted Task receipts without parent
Stage or Project acceptance. Added the read-only Stage outcome subject, strict
independent input, retained input artifact and separate verifier receipt needed
for that next boundary. This checkpoint qualifies components and the real API
schema; it does not dispatch an outcome worker, charge one, or accept a Stage.

`ReadOutcomeSubject` verifies the complete current sealed batch, exact immutable
Task acceptance and integration ancestry before selecting the Project branch
tip. It retains original Project/Stage ancestry, behavior-bearing authored
scope, admitted revision/policy, every child UID/acceptance/integrated commit,
and authored context/check/no-work evidence bytes. Final API UID/version and Git
tip fences reject changed observations. Completed executors, forged Ready
conditions, missing/replaced children, changed plans, billing/rescope holds and
rolled-back or indirect branches cannot provide the subject. Explicit no-work
requires its authored reason and readable pinned evidence and still awaits an
independent check. Nested Stage children remain fail-closed.

`OutcomeCheckInput` binds that subject to an independent provider, pinned image
and finite caps. Its strict bounded decoder rejects unknown/duplicate fields,
trailing JSON, invalid encoding, unsealed input, changed policies, incomplete or
cyclic ancestry, wrong child revision/acceptance, implicit empty work and
credential injection. Input publication repeats current child acceptance, Git
tip, configuration and mandatory Lease checks before and after private reference
retention. Historical reads authenticate exact bytes, commit lineage, behavioral
manifest digest, complete UID seal, each retained Task acceptance and authored
evidence. They preserve original completion/accounting input after rescope and
owner deletion; stale input cannot authorize new publication.

`Stage.status.verificationExecution` is a separate `StageOutcomeExecution`,
preserving planner status. Its immutable revision, deterministic
`tide-stage-outcome-<40 hex>` identity and exact settled cost bind independent
input and attempt. New intents are unreserved Requested attempts for a current
sealed revision; running requires prior reservation and dispatch receipts.
The store fences authoritative reads, exposes a lost committed status response,
recognizes exact retries without rewriting, prevents rewind/changed charges, and
requires an explicit immutable predecessor archive check before replacement.
Same-attempt terminal and cost acknowledgement writes can proceed during rescope
and deletion. Mandatory authority callbacks must still prove actual stopped
Jobs, original Project Lease and charges. Tests using explicit storage callbacks
do not qualify real dispatch or accounting.

The first API run failed during CRD installation: CEL compared differently typed
schema objects across paths. Replaced that comparison with scalar revision and
digest comparisons and regenerated through `make manifests generate`. A second
run executed one spec but correctly rejected dispatch without a reservation:
the test had mutated a stale receipt pointer after status readback. Refreshed the
pointer before the reservation write. The final real envtest spec (88646, exit
0) exercises ordered writes and rejects erased history, planner identity,
premature reservation/charge, changed revision/charge, missing completion output
and unsealed/reserved replacement. It also proves old-attempt completion and
settlement after a material plan change: **1/453 specs, 452 skipped**. This is
schema-only evidence, with no live Git admission or verifier Job.

Retained other failures: filesystem sandbox prevented shared Git permissions in
no-work tests and blocked generator Go cache access; authorized local retries
passed. One incorrect `TaskStageRef` field caused a compile failure with no tests
executed, corrected to its actual name/UID fields. Initial lint reported two
complex validators; split identity/ancestry/plan/child checks. The second pass
found the observer at complexity 31; separated its final API/Git fences. Final
custom `make -o /Users/justinsearles/Projects/tide/bin/golangci-lint lint-fix`
(55516) passes with **zero issues**. The focused storage run (30774) executes ten
top-level tests and tests lost responses, provenance changes, lost authority,
original input during rescope and deleting-owner cleanup. The full workflow
qualifies the subsequent observer refactor.

Final uncached `GOFLAGS='-p=1 -v -count=1' make test` (97386, exit 0) passes all
**47 tested packages, zero cached, 2,430 top-level Go passes and 3,497 indented
subtest passes including parents**. Controller Ginkgo executes **405/453 specs,
48 skips, in 323.355s**; Systemloop **42/42 in 9.640s**, webhooks **9/9 in 6.124s**.
Supported generation, formatting, vet and Kubernetes 1.36.2 envtest run. All
**1,220** captured source inputs match before and after verification. Workspace
diff validation passes. Serial qualification does not close F-93 or the
previous default-parallel etcd timing finding.

Regenerated only the Stage CRD Helm template through installed Kustomize/Helmify,
preserving its existing header and conversion settings. Real `helm template`
rendering confirms every version/schema exactly matches generated CRD source
and retains the preservation annotation. It also confirms an **existing release
finding**: the conversion service namespace expands to
`stage-firstsstage-firstystage-firstsstage-firsttstage-firstestage-firstmstage-first`
for release namespace `stage-first`, from the pre-existing repeated-placeholder
template. Schema parity is not working webhook or release qualification; this
namespace defect remains open. Fixed chart values and production gates remain
unchanged.

[The component packet](evidence/stage-outcome-input-storage.json) retains **32
fingerprinted artifacts**, the full source archive/manifest, wire golden and
privacy-checked copies of prior real accepted-Task evidence, all described
failed/green commands, required workflow counts and Helm parity finding. Privacy
checks exclude eighteen observed signed tokens and transports from published
bytes, expanded nested archive members and decoded retained Git objects. This
source is not deployed and adds no runtime or browser milestone. Outcome worker,
Lease/admission/capacity/bypass composition, all-role Project accounting and
immutable outcome settlement, accepted Stage/Project publication, nested and
remaining runtime/UI/adoption/coexistence/rollback/release qualification remain
open. No complete A01–A19 row or delivery step becomes PASS; the full objective
remains unfinished.

### 2026-10-02 — Independently judge every Stage outcome criterion

Added the native Stage outcome worker using the single Go-emitted input golden
and the privacy-checked copied repository with two previously accepted Tasks.
The worker verifies a clean detached integration checkout and direct private
checkpoint reference, exact retained authored evidence, every child acceptance
hash and original executor input, membership and integration ancestry before
inference. It rejects reuse of either child's executor or verifier Job identity.
The prompt includes the original child inputs and accepted receipts alongside
the authored Stage goal and exact criteria. The backend's retained-input reader
remains responsible for complete sealed-manifest and acceptance provenance.

The Stage verifier has a distinct bounded response schema and read-only tools.
Every exact criterion ID must appear once with a bounded nonblank reason; an
explicit no-work plan also requires a separate judgment of its pinned rationale.
A blocked obligation dominates the overall verdict, and failed process checks
or repairable obligations prevent approval. Output preserves original Stage,
attempt, independent Job, input digest, subject, integration checkpoint,
command exits and committed artifact hashes. Invalid decisions retain consumed
usage and terminal identity. Legacy nil fields remain omitted. No Stage or
Project accepted publication is introduced.

The first actual worker test exposed the generic verifier path omitting the
Stage level. The adversarial run then exposed malformed `checkRefs` escaping the
structured failure path. Child-provenance tests first showed inference occurring
before receipt validation; the first correction assumed lowercase ChildBinding
keys, whereas the frozen Go wire uses `ChildKey`, `Scope` and `Revision`.
Corrected the reader to the actual wire without changing the shared binding.
Focused runs progressed from 32 to 34 passing cases; the final full Python run
(62320, exit 0) executes **657 tests in 177.34s**, including **35 native outcome
cases**. Wrong-directory commands executed no tests and remain in the packet.

A standalone probe without pytest's existing sandbox seam failed closed because
macOS lacks Bubblewrap and Linux user/PID namespaces. The corrected probe uses
the explicit unit seam and injected deterministic model. Its retained output is
component evidence only. Neither these tests nor the synthetic worker-shape
no-work case qualify a Linux image, actual inference or an independent live Job.

Custom `make -o /Users/justinsearles/Projects/tide/bin/golangci-lint lint-fix`
(35353, exit 0) reports **zero issues**. Uncached
`GOFLAGS='-p=1 -v -count=1' make test` (20741, exit 0) passes **47 tested packages,
zero cached, 2,430 top-level Go passes and 3,497 indented subtest passes including
parents**. Controller Ginkgo executes **405/453 in 315.583s**, with 48 skips;
Systemloop **42/42 in 9.196s**, webhooks **9/9 in 6.201s**. All **1,222** captured
source inputs remain unchanged across qualification. Workspace diff validation
passes. Serial tests do not close the default-parallel etcd timing finding.

[The component packet](evidence/stage-outcome-worker.json) retains **21
fingerprinted artifacts**, full source hashes/archive, failed and passing logs,
commands, workflow counts and the explicitly synthetic worker output. Privacy
checks exclude eighteen observed signed tokens and transports, including
expanded nested archive members and decoded retained Git objects. The live
manager and worker images remain unchanged. Durable outcome output retention,
original-Lease admission, all-role accounting, immutable settlement, accepted
Stage/Project publication, nested workflows and remaining runtime/UI/adoption/
coexistence/rollback/release qualification remain open. No A01–A19 row or delivery
step becomes complete; the full objective remains unfinished.

### 2026-10-02 — Retain independent outcome output before terminal publication

Added bounded native outcome output readers, immutable private Git retention and
terminal publication into `Stage.status.verificationExecution`. They authenticate
the original retained input and complete child acceptance history, independent
Job incarnation, exact subject/revision/checkpoint, endpoint attribution,
command coverage and committed artifact hashes. Every authored criterion must
appear once with a valid verdict and nonblank reason. Explicit no-work requires
its own judgment; failed process checks or repairable obligations prevent
approval, and blocked obligations cannot be weakened. Missing/null command exit
codes or usage fields cannot manufacture zero values. Changed wire casing,
unknown/duplicate fields, invalid UTF-8 and symlink transports fail closed.

Private output retention changes neither the Project integration branch nor
Stage acceptance. It preserves negative verdicts and consumed failure usage,
rejects conflicting retries and reused child Jobs, and can recover a committed
receipt after a lost response. Protected deleting-owner retention requires an
explicit cleanup flag plus mandatory original-Job/Lease authority. Historical
reads remain valid after rescope. The separate publisher recognizes a committed
status update whose response was lost, preserves planner state and leaves
settlement untouched. Rescope and deleting-owner terminal publication remain
possible. Existing terminal Unknown receipts remain immutable; late transport
cannot rewrite them into completion or erase conservative accounting.

Observed missing capabilities with compilation failures before implementing the
reader/writer and publisher; those commands executed zero tests. The first
retention run exposed acceptance of a whitespace-only criterion reason, fixed
with an explicit nonblank check. Initial lint reported two repeated literals,
resolved with constants. Additional whitespace-wrapped null controls passed
without a parser change. All failed and passing logs remain in the packet.
Focused qualification executes eight top-level tests and 62 subtest passes.
The no-work judgment test is explicitly synthetic shape evidence and never
passes sealed admission, retention, accounting or acceptance.

The actual wire round trip exports a Go-produced retained input, runs the Python
worker against the copied repository, then authenticates and retains that exact
Python output in Go. It passes in both the focused run (45563) and the final
full workflow. This uses an injected deterministic model and the existing
explicit unit sandbox seam; it does not qualify a Linux image or a live Job.
Worker sources are unchanged from the 657-test checkpoint.

Final custom lint (31010, exit 0) reports **zero issues**. Uncached
`TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json
GOFLAGS='-p=1 -v -count=1' make test` (77352, exit 0) passes **47 tested packages,
zero cached, 2,438 top-level Go passes and 3,559 indented subtest passes including
parents**. Controller Ginkgo executes **405/453 in 311.679s**, with 48 skips;
Systemloop **42/42 in 9.340s**, webhooks **9/9 in 6.892s**. All **1,226** captured
source inputs remain unchanged across qualification. Workspace diff validation
passes. Required generation, formatting, vet and envtest execute. Serial
qualification does not close F-93 or default-parallel etcd timing.

[The component packet](evidence/stage-outcome-output.json) retains **20
fingerprinted artifacts**, source archive/hashes, all described commands and
logs, the exact Go input/Python output, workflow counts and limitations. Privacy
checks exclude eighteen observed signed tokens and transports from published
bytes, expanded nested archives and decoded retained Git objects. Live manager
and worker images remain unchanged. Checkout/Job transport, original-Lease
admission, all-role accounting, immutable outcome settlement, accepted Stage/
Project publication and remaining nested/runtime/UI/adoption/coexistence/
rollback/release qualification remain unfinished. No complete A01–A19 row or
delivery step becomes PASS; the full objective remains open.

### 2026-10-02 — Give outcome verification a separate checkout and Job transport

Added `AddStageOutcomeWorktree` and the `tide-push` `stage-outcome-checkout`
mode. They retain the exact already-integrated commit under a direct private
checkpoint reference, create a clean detached checkout, and recover the same
checkpoint across init retries without moving the Project branch. Dirty,
ignored, attached, repointed, foreign and symlink checkouts, changed or indirect
references, foreign attempt identities and moving commit names fail closed.
Rejected dirty content is preserved. Two initial test setup errors assumed an
`info` directory and an empty worktree parent; corrected the private fixtures
and preserved their existing worktrees.

The checked Job builder now uses the original Stage object with no placeholder
Task, verifier role at Stage level, separate deterministic attempt/name and
transport directories, a suspended Job, digest-pinned worker, exact reservation,
retained input/revision identity and finite matching caps. The subagent receives
the actual Job UID through the downward API, a read-only Project checkout and a
separate writable attempt output mount. Native envelopes require explicit
native transport options. Focused tests exposed acceptance of a moving retained
input commit, mismatched target revision and absent native options, then verified
the fixes alongside existing Task executor/check transport and checkout paths.
These builders grant no original-Lease, current-child or financial authority.
The new push source mode has not been built into a qualified push image or used
by a live Stage outcome Job.

Packaging review found the worker Dockerfile omitted `stage_outcome_check.py`
from its explicit runtime copies. The first offline build could not install
uncached Debian packages. A normal build reached the existing import guard and
failed with `ImportError` for the absent module. Added the copy and explicit
import guard entry; the canonical Dockerfile now builds (84453, exit 0). The
new local image is `tide-stage-outcome-worker:20261002-native`, **amd64**, user
**1000**, image ID
`sha256:3f900a2ac99b8eb0abca92b68396672ed6a8d3bb2b9fa5eb84a15f564c5eed83`.
It is not loaded or deployed in the live qualification cluster.

An actual Linux image capability probe (97671, exit 0) runs the native worker
against a copied accepted-Task repository with the production Bubblewrap
functions unchanged, networking disabled, read-only root and workspace, a
separate writable output mount, all capabilities dropped and no-new-privileges.
It completes with native criteria and the exact checkpoint. The probe explicitly
uses unconfined Docker seccomp, a fixture Job UID and an injected model; it does
not qualify actual inference, a Kubernetes Job/Pod security context, dispatch,
accounting or accepted Stage/Project publication. Its output and exact image
identity are retained as component evidence.

Initial lint reported an existing Task transport validator reaching complexity
31 after the new branch, a shared Stage-level constant, and CLI help line length.
Separated executor-only validation, reused the existing constant and wrapped the
help string. Final custom lint (93211, exit 0) reports **zero issues**. Uncached
`TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json
GOFLAGS='-p=1 -v -count=1' make test` (96593, exit 0) passes **47 tested packages,
zero cached, 2,444 top-level Go passes and 3,591 indented subtest passes including
parents**, including the actual Python output retention round trip. Controller
Ginkgo executes **405/453 in 320.914s**, with 48 skips; Systemloop **42/42 in
8.799s**, webhooks **9/9 in 6.438s**. All **1,301** captured source inputs remain
unchanged across qualification; this snapshot now includes complete Python
sources/tests and worker packaging inputs. Workspace diff validation passes.

[The component packet](evidence/stage-outcome-transport.json) retains **25
fingerprinted artifacts**, all described failures and passing logs, commands,
complete captured source hashes/archive, Docker identity, Linux probe script,
output and limitations. Privacy checks exclude eighteen observed signed tokens
and transports from published bytes, expanded nested archives and decoded
retained Git objects. Existing live manager, worker and dashboard images remain
unchanged; no browser milestone is added. Original-Lease admission, all-role
accounting, immutable outcome settlement, accepted Stage/Project publication,
nested and remaining runtime/UI/adoption/coexistence/rollback/release work remain
unfinished. F-93, default-parallel etcd timing and the existing Helm conversion
namespace finding remain open. No complete A01–A19 row or delivery step becomes
PASS; the full objective stays active.


### 2026-10-02 — Recover and settle independent Stage outcome costs

Continued the A09/A10 accounting prerequisites for Stage outcome verification.
The first focused run (16944, exit 1) observes the missing behavior: startup
recovery omits outcome receipts without Jobs, native outcome verifier Jobs fail
identity classification, and Stage verifier settlement cannot select its own
receipt. This is component evidence, not an accepted Stage or A01 qualification.

Project obligation reads and startup recovery now scan both the planner and
independent verification slots. They retain original protected receipts while
terminal, deleting or superseded; do not require current plan admission; and
collapse a Job and its receipt under the same exact attempt. Structural outcome
validation reuses the original deterministic constructor's receipt checks.
Invalid identity, revision, receipt chronology, charge acknowledgement or Project
ownership holds the whole financial snapshot. Project reads additionally reject
duplicate protected source-role identities instead of treating them as Job/receipt
duplicates. Process-local projection preserves a larger conservative reservation.
Both Stage roles remain outside executor-envelope spend and inside Project caps.
With a 100-cent outcome reservation and a 1,000-cent Project cap, a planner
estimate of 899 cents is admitted and 900 is held, with and without a retained Job.

`RollUpVerifierUsage` now selects Stage `verificationExecution` through the shared
Project pending transaction. The transaction retains the exact outcome charge,
acknowledges that same slot with immutable nonnegative `settledCostCents`, and
preserves planner status. Pending recovery refuses missing or changed input,
wrong lane, negative or conflicting cost. Original terminal Jobs retain their
independent usage acknowledgement; a lost acknowledgement response recovers
before or after persistence without charging again. Simulated separately
authorized source TTL leaves paid Jobs recoverable. Rescope and deleting-owner
settlement remain possible. Unknown settlement retains the larger conservative
charge; a late active Job holds recovery and still requires real stop/cleanup
composition before runtime qualification.

Expanded controls exposed duplicate-role acceptance in Project reads; corrected
that read. Corrected private fixture metadata/resourceVersion updates and the
expectation that a recreated Project has its own empty inventory. The complete
budget regression run (71092, exit 0) passes 162 top-level tests and 580 indented
subtests before final cap cases. Final focused tests (96279, exit 0) pass **8
top-level tests and 79 subtests**, including **24 interrupted settlement cases**
(six write boundaries, before/after persistence, known/Unknown usage), two lost
Job acknowledgement cases, strict cap boundaries and negative provenance controls.

Initial custom lint (19382, exit 2) reports one complexity violation in the shared
pending recovery function. Extracted native pending-charge validation without
changing the transaction sequence. Corrected custom lint (60054, exit 0) reports
**zero issues**. Uncached `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test` (1001, exit 0) passes **47
tested packages, zero cached, 2,452 top-level Go passes and
3,670 indented subtest passes including
parents**. The retained actual Python-output round trip passes. Ginkgo summaries:

- Ran 405 of 453 Specs in 327.512 seconds; SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped
- Ran 42 of 42 Specs in 9.732 seconds; SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped
- Ran 9 of 9 Specs in 6.450 seconds; SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped

All **1,303** captured source inputs remain unchanged across the
complete workflow; workspace diff validation passes. Fixed chart values retain
SHA-256 `0af3a73fbca64ac22a44a988556fc0ddee68770fd6671e5d244f3f45b98d102f`.
No live CRD, manager, worker, push image or dashboard is changed, and no browser
milestone is added.

[The accounting component packet](evidence/stage-outcome-accounting.json) retains
**19 fingerprinted artifacts**, observed failures and passing
logs, commands, source hashes/archive and explicit limitations. Privacy checks
exclude eighteen observed signed tokens and transports from published bytes,
expanded nested archives and decoded retained Git objects. Accounting fixtures
use synthetic Git references, the actual receipt constructor and fake API writes;
they grant no retained-input, Job, Pod, model, Lease or accepted-outcome authority.

Original-Lease outcome reservation/admission, shared bypass arbitration, capacity,
Job activation, stopped-work recovery, immutable original-ancestry settlement
archives and replacement/cleanup authorization remain unfinished. Accepted
Stage/Project publication, nested and remaining runtime/UI/adoption/coexistence/
rollback/release work remain unfinished. F-93, default-parallel etcd timing and
the Helm conversion namespace finding remain open. No complete A01–A19 row or
delivery step becomes PASS; the full objective stays active. Next implement the
immutable outcome charge archive before wiring live outcome admission and Jobs.


### 2026-10-02 — Archive original Stage outcome charges before replacement

Continued the A09/A10 prerequisites for independent Stage outcome verification.
Added an immutable native charge archive, bounded original-ancestry inventory and
an authenticated exact-receipt reader for replacement and cleanup callers. This
qualifies components; it does not establish live Stage or Project acceptance.

The archive freezes the original input, Project, Stage and complete ancestry with
its exact nonnegative settled charge. Known retained output must match the priced
usage exactly. Unknown charges cover both retained usage and the reservation,
including a larger conservative charge. A zero unstarted acknowledgement requires
no reservation, Job, dispatch or output and the caller's positive absence proof.
Mandatory writer checks own original-Lease, protected charge acknowledgement,
cleared pending transaction and stopped Jobs/Pods. The writer rechecks direct API
UID/resourceVersion, membership and both execution slots around publication.
Historical reads remain possible after rescope or source deletion and do not grant
new admission or cleanup authority.

Initial missing-capability and unused-import runs (75909 and 71546, exit 1) execute
zero tests. The first executable run (99779, exit 1) reveals that the reused scope
validator accepts only Stage/Task references. Reassessed after those three failures
and added explicit Project validation; corrected run 32836 exits 0. Expanded controls
qualify charge, receipt, protection, callback, lost response, malformed wire and
original-ancestry inventory behavior. Inventory never returns a partial financial
view after invalid references, mismatched ownership, a changed snapshot or overflow.
It counts each attempt once within an ancestor view, excludes executor-envelope
spend and must not be added to Project spend or overlapping ancestor totals.

An actual publication guard (55588, exit 1) shows the inherited artifact helper
performs an unconditional Storer reference write after reading. The new archive
uses native Git `update-ref` with the absent-reference old-value condition instead.
Two tests run eight concurrent publishers each, preserve a single retained winner
and permit only that winner's exact retry. Private namespace symlinks, symbolic
references, lock conflicts, wrong object identity, cancellation, ambient Git config
and an actual failing reference-transaction hook are covered. Exact retry preserves
the original commit even when author configuration changes. This correction applies
to the new outcome settlement producer; older artifact producers are unchanged.

Archive-backed `OutcomeExecutionStore` replacement holds without the original
archive and on a changed acknowledgement. After authenticating the exact settled
predecessor, it writes the new own-slot request while preserving planner status and
the old archive. Original-Lease and other authority checks in these tests are fixture
callbacks, not live runtime proof. Final focused run 7639 exits 0 with **13 top-level
tests and 55 indented subtest passes**, including protected deleting-owner retention.
Initial lint (66749, exit 2) reports one complexity and two line-length issues.
Extracted the unchanged source-fence check and wrapped native Git calls. Corrected
custom lint (69457, exit 0) reports **zero issues**.

Uncached `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test` (94993, exit 0) passes **47 tested packages,
zero cached, 2,465 top-level Go passes and
3,725 indented subtest passes including
parents**. The retained actual Python-output round trip passes. Ginkgo summaries:

- Ran 405 of 453 Specs in 330.574 seconds; SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped
- Ran 42 of 42 Specs in 9.953 seconds; SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped
- Ran 9 of 9 Specs in 7.021 seconds; SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped

All **1,308** captured source inputs remain unchanged across the full
workflow; workspace diff validation passes. Fixed chart values retain SHA-256
`0af3a73fbca64ac22a44a988556fc0ddee68770fd6671e5d244f3f45b98d102f`.
[The settlement component packet](evidence/stage-outcome-settlement.json) retains
**21 fingerprinted artifacts**, observed failures, passing
logs, commands, source hashes/archive and limitations. Privacy checks exclude
18 observed signed tokens and
18 transports from published
bytes, expanded nested archives and decoded retained Git objects. Fixtures copy
already accepted Task/input Git evidence with synthetic outcome output and fake
API charge acknowledgements. No live CRD, image, manager, Job, Pod, Lease, Project
charge or dashboard changes, and no browser milestone is claimed.

Original-Lease controller archive use, outcome reservation/admission, shared bypass
arbitration, capacity, Job activation and stop/cleanup composition remain unfinished.
Accepted Stage/Project publication, nested workflows and the remaining runtime/UI,
adoption, coexistence, rollback and release work remain unfinished. F-93,
default-parallel etcd timing and the Helm conversion namespace finding stay open.
No complete A01–A19 row or delivery step becomes PASS; the full objective remains
active. Next compose independent outcome admission without assigning it a planner
slot or executor envelope.


### 2026-10-02 — Admit independent Stage outcome reservations and arbitrate bypass

Continued A09/A10 financial admission prerequisites after immutable outcome
settlement archival. `StageOutcomeReservationAdmission` uses the existing Stage
admission path with the actual embedded verification receipt; planner status is
never replaced or copied into another role. Both Stage roles remain outside
executor envelopes and inside strict Project total-spend headroom. New reservation
requires recovered accounting, active Project/Stage protection, cleared pending
usage and a mandatory original-Lease/current-input/gates/capacity callback.
A bound or started attempt cannot obtain a new estimate. Existing receipt recovery
retains its original amount/time and a larger process-local conservative maximum.

Initial regression (11632, exit 1) fails compilation because outcome admission
and role-specific bypass access do not exist; zero tests execute. The first
implementation run (67690, exit 0) passes its own-slot reservation/retry/claim case.
Expanded run (53572, exit 1) exposes synthetic planner/Task identity collisions
and a Task-check fixture mutating a detached projection instead of its real slot.
Isolated gates (33482, exit 1) remove the strict cap that masked authority checks
and reveal unchecked caller outcome input identity. Reassessed those observations:
validate both caller and actual native receipt, use distinct synthetic role IDs,
settle the actual check slot and test unscoped reservations as conservative cap
coverage. Corrected run 65922 exits 0.

Planner and outcome callbacks receive detached objects. After the final callback,
both Stage and Project identities/resourceVersions are re-read before monetary
publication. A targeted mutation removes that final fence and the second-callback
Project-change case fails (nested Go exit 1; script 56295 exits 0 after asserting
the failure and restoring the exact source). The restored fence rejects those
changes at both callback boundaries. Project caps reject equality; one cent below
passes. Negative/overflowing money, wrong input/revision/ID, missing authority,
protection, recovery, pending usage and stale versions hold admission. A matching
retained verifier Job and its source receipt count once. Read-only headroom checks
retain the exact role's consumed grant and do not consume or release bypass.

All four roles share the existing one-shot Project bypass slot: Stage planner,
Stage outcome verifier, Task executor and Task check. Six bidirectional outcome
turnover cases hold an unsettled prior owner, preserve the original and fresh
operator grants, then permit the other role after independent settlement. Outcome
release validates its terminal protected receipt and exact charged cost, including
Unknown. Interrupted reservation, claim and release before/after persistence
recover without duplicated money, replacement estimates, repeated committed writes
or refunded consumed grants. Release preserves a newly issued operator grant.
Mandatory retained archive, stopped-work and original cleanup-Lease authority
remain controller duties; these fixtures do not qualify them.

Complete budget regression (21413, exit 0) passes **170 top-level tests and 626
indented subtest passes**. The admission addition contributes seven top-level
tests and 42 indented subtests. Initial custom lint (4013, exit 2) reports the obsolete planner-only reservation
wrapper as unused after role selection moved to the shared reader. Removed that
unused wrapper; corrected custom lint (90272, exit 0) reports **zero issues**.
Uncached `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test` (11292, exit 0) passes **47 tested
packages, zero cached, 2,472 top-level Go passes and
3,767 indented subtest passes including
parents**. The retained actual Python-output round trip passes. Ginkgo summaries:

- Ran 405 of 453 Specs in 313.397 seconds; SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped
- Ran 42 of 42 Specs in 9.703 seconds; SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped
- Ran 9 of 9 Specs in 6.341 seconds; SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped

All **1,310** captured source inputs remain unchanged across the full
workflow; workspace diff validation passes. Fixed chart values retain SHA-256
`0af3a73fbca64ac22a44a988556fc0ddee68770fd6671e5d244f3f45b98d102f`.
[The admission component packet](evidence/stage-outcome-admission.json) retains
**20 fingerprinted artifacts**, observed failures and passing
logs, commands and source hashes/archive. Privacy checks exclude
18 observed signed tokens and
18 transports from published
bytes, expanded nested archives and decoded retained Git objects. Financial
fixtures use the actual native constructor with synthetic Git references and fake
API writes. No live CRD, image, manager, Job, Pod, Lease, Project charge or dashboard
is changed, and no browser milestone is claimed.

Financial admission helpers are component-qualified. Actual outcome preparation,
original-Lease/current child-seal/gates/capacity composition, suspended Job creation,
activation, completion and stop/cleanup remain unfinished. Controller archive use,
accepted Stage/Project publication, nested workflows and remaining runtime/UI,
adoption, coexistence, rollback and release requirements remain unfinished. F-93,
default-parallel etcd timing and the Helm conversion namespace finding remain open.
No complete A01–A19 row or delivery step becomes PASS; the full objective stays
active. Next compose original-Lease outcome preparation and fresh non-financial
authority using the current accepted child seal and integrated Project checkpoint.


### 2026-10-02 — Prepare independent Stage outcomes under original Project authority

Continued outcome preparation prerequisites for A01/A09/A10 after financial
admission and immutable charge archives. `OutcomeIntentWriter` retains the exact
native accepted-child input before its own Requested status. It preserves planner
status, reuses the exact attempt/input/timestamp after lost responses, and creates
no reservation, Job, charge or Stage acceptance. Component replacement requires
the exact immutable prior settlement and a mandatory stopped-work/Lease callback;
that producer does not grant controller repair or loop-budget authority.

Task checks and Stage outcomes now share receipt occupancy at the Project and
all original ancestor Stage verifier ceilings. Unreserved Requested, running,
terminal unsettled, superseded and deleting receipts count; exact settlement
releases the receipt slot. An existing candidate counts once. Missing or cyclic
ancestry, actual over-depth chains, foreign Project ownership, duplicate UIDs and
conflicting settlement hold. Inventory reads fence every Stage/Task and the
Project UID/resourceVersion. This is no active/late-Job stop proof.

The actual old Task-check selector regression (36996, exit 1) admits a Task check
while a sibling Stage outcome already exhausts the shared ancestor ceiling.
A wider filter initially omits the API-read fence test; that omission is retained
explicitly. Running every named test (29812, exit 1) exposes a cancelled context
ignored by the fake reader. Added explicit cancellation checks; corrected 10149
exits 0 with **four top-level tests and 45 indented subtest passes**, including
all ten authoritative-read fence scenarios. Intent cuts/current evidence/archive
qualification (73779, exit 0) passes **four top-level tests and nine subtests**.
Incorrect interface/fixture guesses and their compile failures are retained,
with zero executed tests identified separately from actual regression failures.

`StageReconciler` now composes current sealed accepted children, integration tip,
required approvals, Project/ancestor holds, protection/recovered accounting,
cleared pending usage, shared capacity, the independently configured Stage
verifier, credential identities and a bound workspace under the original renewable
Project admission Lease. Those checks repeat before Git/status writes. Effective
verification duration constrains independent worker caps. The initial positive
estimate fits the verification budget at equality; explicit zero and excess hold.
Only attempt one is recorded/recovered: replacement, repair and an immutable
verification/repair loop ledger remain unfinished. Descendant spend and an
outcome-only tally do not substitute for that ledger.

A main reconcile regression (90653, exit 1) proves historical planner output
recovery returns before observing outcome preparation. Recovery now finishes
settlement/plan publication first, re-reads the current owner, and proceeds to
separate outcome preparation. Task notifications wake the original containing
Stage by exact immutable Stage/Project references. Legacy, foreign and replaced
parent identities do not route to an unrelated Stage. Preparation readiness is
observed separately; Stage Ready remains false. `OutcomeDispatchEnabled` defaults
false in production; the manager construction is unchanged.

The corrected controller run (75871, exit 0) and lint-driven refactor verification
(24514, exit 0) each pass **seven top-level tests and 22 indented subtests**. Cases
include original Lease loss, recovery/pending usage, protection, billing and
verification holds, unsettled planning, changed accepted Task Job identity,
zero/exceeded loop budget, unbound workspace, signing mismatch and unsupported
memory. The first fixture's missing Job scheme and ignored PVC status update are
recorded and corrected through the actual status writer. Initial lint (42671,
exit 2) flags two complex functions and two duplicates of existing constants.
Split gate/runtime/recovery helpers and reused existing constants. Corrected lint
(43671, exit 0) reports **zero issues**.

First full workflow (55716, exit 2) passes 46 packages, but real controller
envtest reports **394 passed, 11 failed and 48 skipped**. The fault counter
counted every status write carrying an admitted record as a new seal publication;
new outcome conditions expose that inaccurate measurement. Compare the actual
previous/new admitted record before counting its publication. No-work recovery
now establishes the initial outcome observation before verifying subsequent
resourceVersion stability; exact seal and original timestamp remain asserted
through every observation. The first focused attempt (29705, exit 1) uses an
uninstalled envtest asset path and executes zero specs. Verified the installed
Makefile assets (1.36.2) before the corrected focused run (60757, exit 0):
**three actual API specs pass in 39.242 seconds; 450 skipped**. These are
existing publication/Task acceptance API scenarios, not positive live outcome
worker qualification. The failed full log,
original source manifest and original instrumentation source are retained. Final lint after the API
instrumentation correction (28297, exit 0) reports zero issues.

Uncached `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test` (99287, exit 0) passes **47
tested packages, zero cached, 2,485 top-level Go passes and
3,830 indented subtest passes including
parents**. The retained actual Python-output round trip passes. Ginkgo summaries:

- Ran 405 of 453 Specs in 307.773 seconds; SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped
- Ran 42 of 42 Specs in 9.203 seconds; SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped
- Ran 9 of 9 Specs in 6.106 seconds; SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped

All **1,319** captured source inputs remain unchanged across the full
workflow; final diff validation passes. Fixed chart values retain SHA-256
`0af3a73fbca64ac22a44a988556fc0ddee68770fd6671e5d244f3f45b98d102f`.
[The preparation component packet](evidence/stage-outcome-preparation.json)
retains **41 fingerprinted artifacts**, commands, failures,
passing logs and the qualified source archive. Privacy checks exclude
18 observed signed tokens and
18 transports from published
bytes, expanded nested archives and decoded retained Git objects.

Positive controller composition uses isolated copies of retained accepted-child
Git receipts and API objects, with explicit synthetic fake list versions and
Lease UIDs. It proves no live API acquisition, verifier Job, worker Pod, inference,
Stage/Project acceptance or browser milestone. No live CRD, image, manager,
dashboard or production dispatch setting changes. Native financial admission,
Job binding/activation, completion, original stop/cleanup/archive composition,
accepted Stage/Project publication, nested execution and remaining UI/runtime,
adoption, coexistence, rollback and release requirements remain unfinished.
F-93, default-parallel etcd timing and the Helm conversion namespace finding
remain open. No full A01–A19 row or delivery step becomes PASS; the full objective
stays active. Next compose actual suspended outcome Job creation, binding and
activation using this original-Lease input and independent financial admission.


## 2026-10-03 — Compose native Stage outcome reservation and Job activation

**PROGRESS — component qualification; A01 and the full adoption objective remain
open.** Independent Stage outcomes now compose retained accepted-child input,
reservation, exact consumed Project bypass, suspended read-only Job creation,
observed UID binding and activation under the original renewable Project Lease.
The Job uses its own `StageOutcomeCheck`, explicit independent verifier caps,
pinned integrated checkout and actual Stage owner. It creates no Task surrogate
and preserves the planner receipt. Shared binding/start mechanics select the
actual native receipt slot; outcome writes use `OutcomeExecutionStore`.

The initial regression (76674, exit 1) observes missing native Job construction
and validation, plus an invalid provider comparison in the new test. The first
sandbox run (27702, exit 1) cannot retain required temporary Git setgid permissions;
the outside-sandbox run (72594, exit 1) reveals a missing synthetic endpoint key.
The fixture now configures that key through the actual Secret update. An initial
binding probe also lacks sandbox Go-cache access; the actual outside-sandbox
regression (96800, exit 1) confirms missing typed outcome binding/start components.
Corrected Job composition (50252, exit 0) passes native transport and selected
existing planner recovery tests. Complete envelope, token validity, normalized
suspended specification, credential identities and bound workspace provenance
are rechecked. Retained transport reconstruction preserves its original token.

Actual late-worker regression (60944, exit 1) fails all four original scenarios:
settled child late Job, orphan Pod, terminal Job with active Pod and deleting late
Job. Receipt capacity now composes with observed protected worker inventory.
Three expanded regressions (60836, exit 1) show missing Project/role labels or Pod
labels can hide work. Bounded namespace scans now derive membership from original
Project member UIDs and retained native Job names as well as labels. Current
protected workers occupy their receipt once; settled/orphaned/ambiguous live work
holds new admission. Terminal inactive history alone is clear. An observation
regression (22543, exit 1) exposes a caller alias that changes the expected Project
version during inventory. Keep the actual owned Project observation; all eight
fence/history cases pass (84805, exit 0), including Job/Project mutation,
cancellation, incomplete list authority, conflicting Pod UID and missing Job.
These observations prove no future absence or stopped predecessor authority.

The initial dispatcher regression (33892, exit 1) confirms no composed dispatcher.
Original-Lease dispatch and exact started retry pass (47844, exit 0). Twelve
before/after write interruptions pass in 66193, but the same run exits 1 because
normal reconciliation stops at preparation. It now continues into configured
outcome dispatch and separately observes `OutcomeDispatchReady`. Stage Ready
stays false. Final coverage adds before/after Project bypass claim: **14 actual
write-boundary cases**, spanning Requested, reservation, creation intent, create,
binding, activation and claim. Lost committed responses recover exact retained
identity, timestamps, reservation, Job and token. Durable creation intent with
no observed Job holds for original recovery and never recreates the Job.

Financial/worker composition (88328, exit 1) exposes rejection of the already
consumed native Project bypass at the named endpoint and reservation before a
full endpoint hold. Corrected run (49962, exit 0) proves strict Project equality,
one-cent-below admission, exact own consumed grant, non-waivable Stage halt and
endpoint capacity before money or Job. Read-only endpoint preflight preserves
suspended/deleting Jobs, terminal active Jobs, live/orphan Pods and the exact
existing Job slot, with cancellation and version fences. Two further actual
regressions (76390, exit 1) expose ignored pinned profiles when endpoint labels
disappear. Profiles now retain occupancy. Corrected endpoint run (70407, exit 0)
passes 14 occupancy scenarios and 12 grant isolation scenarios. Another role's
claim, raw unclaimed flag, replaced/foreign owner, missing protection, pending
usage, absent reservation, settled work and wrong attempt cannot waive caps.
Qualification here covers the consumed one-shot outcome grant; other bypass
modes and roles retain their separate qualification requirements.

Initial lint (37258, exit 2) reports a complex bypass helper, redundant assignment
and unused wrapper. Split the helper and remove the latter two. Final required
lint (51833, exit 0) reports **zero issues**. Final focused verification (87359,
exit 0) passes **27 top-level Go tests and
129 indented subtest passes including
parents**, across two packages. The fourteen interruption cases are all executed.

First full workflow (12774, exit 2) passes 46 packages with zero assertion
failures, but exhausts the controller package's six-minute aggregate deadline
while `TestControllers` has run 4m55s. The initial fourteen-cut matrix takes
35.46 seconds. A measured attempt to share only immutable Git (7562, exit 0)
still takes 33.71 seconds; it does not resolve the aggregate budget. Restore the
original independent fixtures and retain both diagnostic sources. Make now
exposes `UNIT_GO_TEST_TIMEOUT`, defaulting to the original 360s. Qualification
uses 480s while the default deadline and CI wall-time gate remain unchanged.
The first failed source archive and timeout report are retained. Stop only the
two exact envtest servers orphaned by this run, guarded by installed binary,
argument hash, parent and matching start time; older servers and Kind remain
untouched.

Uncached `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test UNIT_GO_TEST_TIMEOUT=480s` (55501, exit 0) passes
**47 tested packages, zero cached,
2,496 top-level Go passes and
3,898 indented subtest passes including
parents**. Retained actual Python-output round trip passes. Ginkgo summaries:

- Ran 405 of 453 Specs in 318.991 seconds; SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped
- Ran 42 of 42 Specs in 9.469 seconds; SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped
- Ran 9 of 9 Specs in 6.211 seconds; SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped

All **1,333** source inputs retain their hashes across the
full workflow; final diff validation passes. Chart values remain SHA-256
`0af3a73fbca64ac22a44a988556fc0ddee68770fd6671e5d244f3f45b98d102f`.
[The native outcome dispatch packet](evidence/stage-outcome-dispatch.json)
retains **41 fingerprinted artifacts**, observed commands,
failed and passing logs, and the qualified source archive. Privacy checks exclude
18 observed signed tokens and
18 transports, including
expanded nested archives and decoded retained Git objects.

Positive dispatch composition uses isolated copies of original accepted-child
Git receipts and a fake API, with explicit synthetic Lease/Job UIDs and API Job
defaults. Other worker/endpoint cases also use synthetic protected native receipts.
This proves no live API Lease acquisition, worker Pod, inference, actual monetary
completion, Stage/Project acceptance or browser milestone. No live CRD, image,
manager, dashboard or production gate changes. `OutcomeDispatchEnabled` remains
false in the production manager. Only the initial outcome attempt is composed;
completion, original stop/cleanup/archive composition, replacement/repair and an
immutable verification/repair loop ledger remain unfinished. Accepted Stage and
Project publication, nested accepted Stage evidence and the remaining runtime,
UI, adoption, coexistence, rollback and release matrix stay open. F-93,
default/aggregate timing, default-parallel etcd timing and the Helm conversion
namespace finding remain
open. No full A01–A19 row or delivery step becomes PASS. Next compose original
outcome completion and immutable settlement, preserving recovery while new
admission is held.


## 2026-10-03 — Compose original Stage outcome completion and charge archives

**PROGRESS — component qualification; A01 and the full adoption objective remain
open.** Normal Stage reconciliation now handles an already dispatched independent
outcome before new admission and owner deletion. It authenticates its own receipt,
original protected Project, retained input/child evidence and renewable cleanup
Lease. It preserves planner status and does not independently accept a Stage.
Completion remains available with outcome dispatch disabled, endpoint readiness
held and new Project billing halted.

The first test build (61183, exit 1) used a nonexistent terminal-reason constant;
corrected actual regression (74079, exit 1) shows terminal outcome accounting is
never completed. First composed recovery (9458, exit 0) retains failure output,
charges exactly 13 synthetic cents, clears pending usage and produces the exact
own archive. The recovery test initially has an unused import (64080, exit 1).
Actual expanded regression (67852, exit 1) fails all five missing/malformed output,
missing Job and lost-binding cases, while all five active/ambiguous worker holds
pass. Corrected run (8150, exit 0) preserves conservative 10-cent coverage without
fabricating a successful output or an unobserved Job UID. Terminal malformed or
absent transport uses pinned Job/endpoint usage; absent Job plus absent evidence
retains Unknown and original ancestry.

Pending activation regression (49311, exit 1) shows completion can strand a
suspended original Job. Corrected boundary (34357) passes both enabled and
disabled activation cases: current dispatch must supply activation authority;
completion never renews transport or activates held work. That run exits 1 on
bound/unbound late Unknown work and deleting started work. Original cleanup now
authenticates protected accounting identity, original owner/attempt/labels, bounded
Pods and target UID/resourceVersion. Each deletion rechecks original retained
input and the Project Lease; a subsequent observation must prove stopping. The
Unknown receipt and acknowledged charge remain immutable. An unused import after
refactoring is recorded in 66566 (exit 1); corrected run 11528 (exit 0) passes all
then-present completion cases, including ten before/after write interruptions.

Native approved evidence already passes in 74172, but that run exits 1 because a
Pod appearing after inventory does not invalidate any of three authority proofs.
Stopped work, cleanup inventory and unbound absence now re-list namespace Pod
membership in addition to fencing observed object UID/version. Corrected run
87353 (exit 0) passes all three races and retains exact native criteria, command
and artifact evidence without Stage acceptance. A separate actual regression
(40900, exit 1) shows pending usage advances after retained original input becomes
unreadable. Recovery now reads original input and any published output before
pending acknowledgement; 31822 (exit 0) proves the transaction remains held.

Final coverage exercises output publication, Project pending debit, own outcome
acknowledgement, pending clearance and consumed bypass release **before and after
each write: 10 cuts**. Reconciliation recovers one exact debit,
retained output/archive and original planner receipt. Newer bypass grants survive
consumed-claim release. Original Job UID and accounting provenance, true terminal
conditions with zero active count, terminal original Pods, bounded inventory,
object version fences, membership fences and cancellation guard every output,
publication and archive boundary. Retained Git output has priority over runtime
transport; storage errors do not imply absence. Outcome liability prevents
accounting finalizer removal until settlement and immutable archive proof.

Initial required lint (62218, exit 2) reports two repeated strings with existing
Stage/Job constants. Final lint-fix (47820, exit 0) reports **zero issues**. Full
uncached workflow (65790, exit 0), `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test UNIT_GO_TEST_TIMEOUT=600s`, passes **47
packages, 2506 top-level Go tests and
3925 indented subtest entries**. All
10 outcome completion tests and
27 subtests run in that full workflow. The actual
Python outcome output wire round-trip also passes. Ginkgo summaries:

```text
Ran 405 of 453 Specs in 315.759 seconds
SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped
Ran 42 of 42 Specs in 9.652 seconds
SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped
Ran 9 of 9 Specs in 6.174 seconds
SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped
```

The serial qualification override is 600 seconds. The default package deadline
remains 360 seconds, and the CI wall-time gate remains unchanged. This run does
not close aggregate/default timing or default-parallel etcd qualification.

Published packet:
[stage-outcome-completion.json](evidence/stage-outcome-completion.json).
It fingerprints **29 retained artifacts and 1350
source files**, all unchanged across the final workflow. Sources, logs, executed
counts, command/exit records, original decoded Git fixture objects and nested
archives are retained and scanned against 18
observed signed tokens and 18
transports. The earlier evidence packets remain immutable.

Read-only dedicated Kind observation (tool chunk c9e908, batch exit 0) confirms
original manager UID e32d8c92-31f0-4a68-b98c-e04cccff5c4c still runs
`tide-stage-manager:20261002-prerequisite-watch`, and the original dashboard image
and UID remain. The same two original prerequisite Task UIDs still show
TaskAccepted. Original Stage f41e1efc-80b2-492a-9e0f-b2d453102719 and Project
7f2a5a70-546f-4a81-b0dc-f7645bb384e9 remain runtime-held without an outcome attempt.
No live object, image, worker, manager, dashboard or production gate changes.

This new controller qualification uses fake API copies of original retained
accepted-child Git evidence, explicit synthetic Lease/Job identity, synthetic
transport and terminal status. It proves no live API outcome Lease, worker Pod,
inference, actual provider billing, Stage/Project acceptance or browser milestone.
Reserved **unstarted** outcome deletion remains protected and fail-closed;
positive absence and zero-charge settlement/archive composition is unfinished.
Outcome repair/replacement, an immutable verification/repair loop ledger,
accepted Stage/Project publication, nested execution and the remaining runtime,
UI, import, legacy coexistence, rollback and release matrix remain open. Endpoint
bypass modes/other roles and cross-Project double-missing endpoint metadata retain
qualification requirements. F-93, default-parallel etcd timing and the Helm
conversion namespace finding remain open. No A01–A19 row or delivery step becomes
PASS; the full objective stays active. Continue with reserved-unstarted outcome
cleanup and immutable verification/repair-loop authority, then compose accepted
Stage publication and actual API/Kind outcome qualification.


## 2026-10-03 — Recover unstarted outcome deletion and retain exact planner charges

This advances delivery steps 1–3 and recovery evidence for A09/A10. It does not
establish a passing Stage or Project outcome, A01, a loop ledger or a live worker
milestone. The packet is
[evidence/stage-outcome-unstarted-and-planner-charge.json](evidence/stage-outcome-unstarted-and-planner-charge.json).

The prior completed outcome checkpoint left reserved unstarted owner deletion
protected and unsettled. Its new regression failed with “stage outcome reservation
remains unsettled” (session 74542, exit 1), then passed (60062, exit 0). Cleanup
now authenticates the original retained input and Project cleanup Lease, proves
repeated bounded Job/Pod absence, retains an exact zero-charge terminal receipt,
settles and archives it, then releases coverage. The expanded fake API tests
(43941, exit 0) cover five uncertainty holds and eight before/after write cuts.
A suspended or terminal Job, live or terminal candidate Pod, or appearing Pod
holds zero-charge cleanup. No dispatch flag or current endpoint readiness is
required to recover an original obligation.

Planner acknowledgement lacked an exact original charge: all twelve accounting
write cuts and both priced/zero cases failed that check in session 64630. The
shared embedded execution receipt now retains the amount written by the original
Project pending transaction, with a nonnegative immutable value. The outcome
receipt's JSON shape remains unchanged. After the initially incomplete pending
amount write was observed (10754), the corrected transaction and ancestry checks
passed (13353, exit 0). New version 2 planner input snapshots retain original
containment ancestry; version 1 inputs remain readable without asserted ancestry.

Native planner charge archives now bind the exact input, output, original owner,
ancestry and acknowledged charge through a single regular receipt file and
create-only native Git reference. The initial archive fixture used a working
repository; session 80498 exposed the bare-repository requirement, and corrected
session 5642 passed. Archive tests also reject missing/conflicting authority,
malformed encodings, indirect or executable files, missing objects and changed
lineage. Native reference tests include eight concurrent publishers in each of
two winner scenarios and reject ambient Git state, hooks, namespace symlinks and
pending locks. Original branch tips remain unchanged.

Actual API composition exposed a missing archive before normal recovered plan
publication (11206, exit 1). The controller now retains it after source charge
acknowledgement and pending clear, under the original cleanup Lease, before
releasing the consumed planner claim or reservation. Five API scenarios passed
(59992) including conservative missing/invalid output, Task acceptance
prerequisites and nested planning. These are envtest controller scenarios with
synthetic worker output; they do not qualify actual inference or Kind workloads.

A terminal condition plus positive active count initially published output before
archive rejection (synthetic contradictory reader fault, 81687, exit 1).
Stopped-work validation now rejects that observation before output or money
advances; all five API scenarios passed again (80235, exit 0). Kubernetes 1.36
rejects persisting Complete+Active status itself: attempts 45605 and 26453 were
invalid test setups, retained as such, and are not claimed as controller defects.

Historical planner pending transactions omitted their source amount. Session
61071 demonstrated that recovery could acknowledge the absent amount as zero.
New Stage transactions retain sourceCostRecorded=true with their exact charge,
including zero. Missing historical planner charge information holds the original
pending transaction; recovery does not infer an amount from total Project spend.
The final focused workflow (64542, exit 0) passed 21 top-level tests and 87
indented subtest records across budget, Stage storage and native Git packages.
The existing API recovery fixture now explicitly records its known original
250-cent charge rather than simulating an unrecorded historical amount.

The first full workflow (21867, make exit 2) passed all 405 controller API
specs but exposed seven historical admitted-planner recovery failures: the new
archive requirement rejected receipts whose original exact charge was absent.
Recovery now preserves that historical gap only for the exact already settled
producer of the currently admitted revision and digest. It neither invents a
charge nor supplies a new plan, archive or repair-loop authority. New producers
and changed admission identities still require the archive. The focused completion
and recovery check passed 12 top-level tests and 27 subtest records (89368).
Five negative cases passed in 37480 and all five failed under an intentionally
overbroad exemption (3601, exit 1); the exact-producer correction was restored
before final lint and source capture.

Required qualification:

- make manifests generate passed in 28684 and 30476; generated files were
  produced through controller-gen.
- make lint-fix initially reported line length and an unused archive namespace
  (34373, exit 2), then passed with zero issues in 40068. Final lint after the
  historical transaction guard passed with zero issues in 30827. The final
  historical-recovery correction also passed with zero issues in 70340.
- TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test UNIT_GO_TEST_TIMEOUT=600s passed in 19663, exit 0: 47 uncached packages,
  2520 top-level Go passes and
  3992 indented subtest pass records.
- Ginkgo summaries: Ran 405 of 453 Specs in 317.973 seconds / SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped; Ran 42 of 42 Specs in 9.286 seconds / SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped; Ran 9 of 9 Specs in 6.713 seconds / SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped.
- All 1358 captured source hashes remained unchanged across the
  final workflow. The actual prior Python outcome output roundtrip passed.
  git diff --check passed.

Production creation/dispatch gates and deployed cluster state remain unchanged.
Read-only observations of the dedicated development Kind cluster confirmed the
same manager/dashboard UIDs and images, all 18 retained Job names/UIDs, and the
original two-Task Stage still reporting StageRuntimeUnavailable without an
outcome execution. No new Kind manager/CRD/image, live worker, browser or accepted Stage/Project is
claimed. Unreserved outcome cleanup; planner Unknown-without-output, deletion and
replacement archive composition; historical charge gaps; immutable loop
membership and repair association; loop-wide live coverage and limits; outcome
replacement/repair/rescope; nested Stage acceptance and independent Project
final-goal checking remain unfinished. Outcome-only or descendant cost totals
cannot replace the required verification/repair loop ledger. The full serial
workflow still uses a 600-second package deadline; the default 360-second deadline,
CI wall-time gate and default-parallel etcd finding remain open, along with F-93,
release/Helm, coexistence/import/rollback and remaining runtime/UI requirements.


## 2026-10-03 — Retain initial verification-loop membership before financial admission

This advances immutable verification-loop storage and initial admission in delivery
steps 1–3. It does not complete A01, qualify an all-role repair cohort, or establish
Stage/Project acceptance. The packet is
[evidence/stage-verification-loop-initial-membership.json](evidence/stage-verification-loop-initial-membership.json).

The first storage regression failed against missing retention (33537, exit 1).
Initial controller preparation and the reservation observation then exposed absent
membership (19845, exit 1). Preparation now records the independent first outcome
intent in native Git before reserving money, claiming bypass or creating a Job.
Every subsequent financial/Job mutation boundary authenticates that exact member
under the original Project admission Lease. The first composition attempt exposed
API/Git timestamp location inequality (16814); semantic timestamp equality fixed
that defect and both original boundary checks passed (67247, exit 0).

Canonical version 1 events have create-only sequence references, exact native
input identity, original ownership and ancestry, and explicit predecessor/input
parents. Readers bound references, event and aggregate bytes and require a gap-free
sequence. Detached member views preserve history across mutable rescope; no
membership or financial tally is inferred from descendant status. The cost
projection requires exact acknowledged role archives and sums only explicit
members once. Missing original charges are errors. The native first-member test
retained a separate paid nonmember evaluation and confirmed that it did not enter
the original loop cost.

Malformed-record qualification reproduced acceptance of explicit null predecessor
and repair associations (89432, exit 1). Canonical encoding enforcement corrected
both; all 20 malformed-record scenarios passed. Isolated native repair-plan
qualification then exposed nine accepted provenance faults (73706, exit 1), while
the valid plan passed. Repair plan validation now authenticates the original
planner charge, input, successful terminal output, direct proposal retention,
behavioral digest, complete document/manifest/prompt tree and original base
lineage. All ten provenance scenarios passed. This isolates plan association and
does not qualify successful repair dispatch, Task membership or an all-role cohort.

The initial dispatch interruption test (49756, exit 0) loses an authoritative API
observation after native membership publication. At that boundary the original
intent exists, money is unreserved and no Job exists. Retry preserves the same
native event, execution ID, retained input and RequestedAt, then reserves once and
creates one synthetic Job. Native reference tests also exercise eight concurrent
publishers in each of two winner scenarios, immutable collisions, namespace
symlinks/locks and ambient Git/hooks. The expanded existing outcome controller
checks passed in 22546. All these new dispatch observations use fake API objects
and explicit synthetic Lease/Job identities; the full workflow also runs the
existing envtest controller suite.

Compile failures (35115, 72555, 86942) and invalid fixture setups (4755 missing
accounting protection; 53572 non-bare repository) are retained and labeled as such.
They are not counted as behavioral regressions. The first lint run (10172, exit 2)
reported eight style findings. Validation helpers were split and formatting and
constants corrected, followed by passing focused checks in 80783. Final required
lint passed with zero issues; its session and exact output are in the packet.

Required qualification:

- TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test UNIT_GO_TEST_TIMEOUT=600s passed in 5816, exit 0: 47 uncached packages,
  2531 top-level Go passes and
  4055 indented subtest pass records.
- The full workflow executed 6 ledger storage tests with
  47 subtest records, 4
  native reference tests with 16 subtest records,
  and all three initial preparation/admission/recovery checks.
- Ginkgo summaries: Ran 405 of 453 Specs in 326.275 seconds / SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped; Ran 42 of 42 Specs in 9.941 seconds / SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped; Ran 9 of 9 Specs in 6.713 seconds / SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped.
- All 1365 captured source hashes remained unchanged across the final
  workflow. Generated files were produced through the make test prerequisites.
  The prior actual Python outcome output roundtrip passed; git diff --check passed.
  Published archives and decoded retained Git objects exclude all observed signed
  transports and tokens; the packet retains artifact hashes and privacy counts.

Read-only Kind observations confirmed the same manager/dashboard images and UIDs,
all 18 retained Job names/UIDs, and the original Stage still reporting
StageRuntimeUnavailable without an independent outcome execution. A guessed
Stage display-name probe failed with NotFound; the verified native name succeeded.
No live cluster objects, manager/worker/push/dashboard images, browser state or
production gates were changed. No live accepted Stage/Project milestone or A01–A19
PASS is claimed. Initial outcome dispatch remains limited to attempt one. A
successful all-role repair cohort, exact native Task proposal association,
loop-wide live reservations and pending-usage coverage, original loop budget and
duration enforcement, replacement/rescope, accepted Stage publication, nested
acceptance and independent Project final-goal checking remain unfinished. Retained
membership and its settled cost projection grant none of those authorities.
Historical planner cost gaps, Unknown-without-output/deleting/replacement archive
composition and unreserved outcome cleanup also remain open. The serial workflow
still uses a 600-second package deadline; default 360-second/CI wall-time and
default-parallel etcd findings are unchanged. F-93 and the remaining real-runtime,
workbench, coexistence/import/rollback, Helm and release requirements remain open.
Continue with a native successful repair cohort and exact Task proposal association,
then compose live financial coverage and loop limits before repair dispatch and
accepted Stage publication. The full adoption objective stays active.


## 2026-10-03 — Qualify native all-role repair membership and exact Task proposal association

This advances the native verification/repair storage component in delivery steps
1–3. The packet is
[evidence/stage-verification-loop-repair-cohort.json](evidence/stage-verification-loop-repair-cohort.json).
A01 and the full adoption objective remain open. No accepted Stage/Project or live
repair dispatch is claimed.

Both executor and Task-check loop membership previously accepted a readable
executor input after its native retention reference was removed or made indirect.
The regression in 36024 failed four fault cases while both valid role cases passed.
A loop-specific reader now requires the exact direct native executor input,
sole regular snapshot, actual pinned proposal prompt bytes and bounded inventory
fences. The historical Task input reader retains its compatibility behavior.
The six role cases passed in 74915. Native Task input reference scans preserve
40-digit commit slots while other scanned namespaces retain 64-digit digest slots.
All 19 native scan scenarios cover loose/packed semantics, overrides, bounds,
malformed references, symlinks, unsupported storage and cancellation.

A fresh native repair cohort exposed a no-work input decoder bug in 25363:
exact field validation treated pinned evidence byte slices as JSON arrays,
although encoding/json emits base64 strings. Typed decoding already validates
that representation; field validation now treats byte slices as scalar data.
The dedicated no-work regression fails against the previous decoder (50962),
then passes with the correction and verifies retained evidence bytes and hashes.
Unknown fields, duplicate fields, casing and other existing input validation
remain enforced by their existing checks and the full workflow.

Fixture failures were reassessed through the actual output and API status
boundaries. A compile-only verdict type error (66047), returned old status after a
Spec update (64019), and a detached execution pointer after status publication
(23605) were corrected in the new fixture. These are not production regressions.
Sandbox restrictions then rejected setgid Git permissions (81135) and Go-cache
access (an immediately completed retry); the same corrected tests passed with
environment escalation in 79251. Required native storage protections were kept.

The native cohort retains five explicit members before each synthetic reservation:
first independent REPAIRABLE outcome, repair planner, Task executor, Task check and
second APPROVED outcome. It creates the native repair proposal, materializes and
seals the Task batch, retains executor/check output and Task acceptance, and retains
all exact original charge archives. The projection is 53 cents, exactly
5 + 7 + 11 + 13 + 17. Native Git evidence is real; API charge acknowledgements,
Job identities, branch integration and authority callbacks are explicitly
synthetic. This does not qualify worker inference, Lease ownership, Project debit,
repair controller dispatch, a live accepted Stage or the full two-Task A01 fixture.

Task proposal association reproduced four accepted corruptions in 84791:
authored file scope, output paths, shared context and child key. The valid Task
passed, and changed prompt bytes were already rejected by the native input reader.
Loop validation now reconstructs authored Task material and its derived name from
the exact charged planner's retained proposal. Dependency identities are resolved
separately using exact native accepted prerequisites; acceptance references,
original revision and integrated commits must match and be contained in the
execution base. All six Task proposal scenarios passed in 21821, alongside the
full cohort. Four dependency scenarios verify the retained real two-Task accepted
prerequisite, missing acceptance, changed integration and changed revision.

The expanded ledger checks passed in 2554, exit 0: 14 top-level tests and 87 subtest
records. Removing each of the five role archives holds the cost projection and
returns no usable total. Raising current desired repair policy cannot bypass the
original input's zero additional-repair limit; held membership remains at one
and the synthetic planner intent stays unreserved with no Job.

Required qualification:

- Installed custom linter: make -o /Users/justinsearles/Projects/tide/bin/golangci-lint lint-fix,
  session 34565, exit 0, zero issues.
- TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test UNIT_GO_TEST_TIMEOUT=600s, session 79483, exit 0:
  47 uncached packages, 2539 top-level Go pass
  records and 4095 indented subtest records.
- Full workflow ledger counts: 14 top-level tests and
  87 subtest records, including 6 Task proposal cases,
  4 accepted dependency cases, 5 missing-role-archive cases and 19 native Task
  input scan cases. Existing first-admission/recovery checks and native reference
  storage checks also pass.
- Ginkgo summaries: Ran 405 of 453 Specs in 320.678 seconds / SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped; Ran 42 of 42 Specs in 9.163 seconds / SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped; Ran 9 of 9 Specs in 7.022 seconds / SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped.
- All 1367 captured source hashes remain unchanged across the full
  workflow. Make prerequisites generate manifests/DeepCopy files through their
  tools. The retained actual Python outcome output roundtrip and git diff --check
  pass. The packet hashes artifacts, scans expanded archives and every decoded
  retained native Git object, including unreachable objects, and excludes observed
  signed tokens and transports. No raw live Job transport is published.

Read-only Kind inventory confirms the same ready manager/dashboard images and
UIDs, all 18 retained Job names/UIDs in stage-first, and the original Stage still
reporting StageRuntimeUnavailable without an independent outcome execution.
An initial comparison used an older 20-Job capture containing two subsequently
removed init/clone Jobs; the final comparison uses the previous checkpoint's exact
18-Job inventory. An all-namespace read also includes other qualification Jobs;
no unchanged assertion is made for those namespaces. This checkpoint changed no
live cluster objects, images, browser behavior or production gates.

Live loop reservation and pending-usage coverage, original budget/duration limits,
complete batch membership, planner retry disposition/findings transport, actual
repair dispatch, replacement/rescope and accepted Stage publication remain
unfinished. Initial outcome controller admission stays limited to attempt one.
Nested acceptance, independent Project final-goal checking, historical planner
charge gaps and Unknown/deleting/replacement archive composition remain open.
The 600-second serial package deadline is qualification-only; the default
360-second and CI wall-time gates, default-parallel etcd finding, F-93 and remaining
runtime/UI/coexistence/import/rollback/Helm/release obligations are unchanged.
Next compose live original-loop financial coverage and limits before repair
replacement and dispatch; retained membership and cost projection grant none of
those authorities. The full delivery 0–5 / A01–A19 objective stays active.


## 2026-10-03 — Qualify original verification-loop financial coverage and pre-work membership fences

This advances the verification/repair component in delivery steps 1–3. The packet
is [evidence/stage-verification-loop-financial-admission.json](evidence/stage-verification-loop-financial-admission.json).
The full delivery 0–5 / A01–A19 objective remains active. Financial component
qualification does not establish controller composition, actual Project debit,
original Lease ownership, live repair or Stage/Project acceptance.

All four repair-role membership cases accepted late native output/archive evidence
in 72765, exit 1. New members now require absence of their exact native output and
charge references before authority callbacks and again after them. Eight cases
pass in 72957, exit 0. A mutation removing the post-callback fence admitted late
planner evidence at the final callback in 70828, exit 1; the restored fence and
charged-member retry cases pass in 42557, exit 0. Existing paid members preserve
their retained event rather than retroactively publishing new membership. These
cases reconstruct synthetic publication cuts; they do not assert that Kubernetes
permits rewinding started or settled execution receipts.

A fresh native fixture now carries the original 53-cent verification budget and
one-hour duration before any initial input or repair proposal. Its five charge
archives retain exactly 5 + 7 + 11 + 13 + 17 = 53 cents. Explicit export passes in
17552, exit 0. API acknowledgement, aggregate Project tally, Job identities and
authority callbacks remain synthetic. The third native fixture is included in
source hashes and decoded privacy scans, including unreachable Git objects.

StageVerificationLoopAccounting derives a transient view from exact native
members, original inputs, immutable archives, protected current acknowledgements,
existing Project obligations and local conservative reservation evidence. It
requires recovered accounting and cleared Project pending usage; it introduces
no financial tally or write protocol. Project strict caps, executor envelopes,
current gates and original Lease ownership remain independent caller obligations.
Missing member archives can indicate live work only with exact protected original
receipts and conservative coverage; missing settled evidence never becomes zero.
Nonmembers do not consume this loop's budget, and consumed stale local reservations
do not double count paid native archives.

Two acknowledgement conflicts were initially accepted in 25035, exit 1. Matching
current receipts must now acknowledge the exact archive and amount; replacement
or deleted sources preserve historical native charges. Conflicts hold and stale
consumed local coverage is excluded in 54421, exit 0. Native known terminal usage
was also understated by a smaller one-cent reservation in both status-published
and native-before-status cases (85563, exit 1). Authenticated retained usage now
contributes to the maximum conservative coverage before status publication or
Project debit; both cases pass in 2134, exit 0.

Component admission enforces the first input's budget and original deadline,
permits loop-envelope equality, preserves durable retry coverage and requires
the original worker duration plus explicitly supplied Job grace to fit remaining
time. Mutable desired policy cannot raise the retained limits. Cases cover
original budget exhaustion, pending usage, missing charge/coverage, wrong owner,
Project tally gaps, expiry, worker/grace overflow of remaining time, backwards
clock, missing original authority and unrecovered accounting. All four live role
projections and six authority-change cases pass in 74255, exit 0. A compile-only
named receipt/field error in 2207 was corrected before those behavioral checks.

A final Task inventory change still escaped the projection in 16929, exit 1.
The reader now refetches original Project, Stage and Task UIDs/resourceVersions
after native projection and measures remaining time after those reads. All seven
financial reader tests and 33 subtest records pass in 65305, exit 0. Callback
arguments are detached; changing financial sources or losing authority returns no
usable projection or admission. The per-member calculation was extracted after
lint reported cyclomatic complexity; shared literals and preallocation findings
were corrected without changing retained transport values. Initial lint 79708
exits 2 with seven issues; final lint 18905 exits 0 with zero issues.

Unfixed controller finding: a temporary OutcomeNow seam and focused regression
observe admission despite injected expiry before
reservation, after reservation and after binding (34396, exit 1, three failed
cases). That clock was an unconnected test scaffold; it demonstrates missing
composition coverage, not an actual elapsed-time runtime failure. The seam and
failing test were removed from final source, and the exact
reproducer is retained in the packet. The original controller fixture gives its
worker the entire two-minute loop duration and adds 60 seconds of Job grace. The
new financial component correctly refuses that duration shape; connecting it now
would hold every dispatch in that fixture. A qualified original-input/worker/Job
duration composition is required next. No grace waiver or shorter immutable
worker contract is introduced, and no controller deadline fix is claimed.

Required qualification:

- make -o /Users/justinsearles/Projects/tide/bin/golangci-lint lint-fix,
  session 18905, exit 0, zero issues.
- TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test UNIT_GO_TEST_TIMEOUT=600s, session 54230, exit 0:
  47 uncached packages, 2549 top-level Go
  pass records and 4142 indented subtest records.
- Full workflow: 17 native ledger tests and
  101 ledger subtest records; 7
  financial reader tests and 33 subtest records.
  New membership includes eight retained-work cases, two callback publication
  cuts and four paid-member retries. Four native reference tests and existing
  initial outcome controller composition/recovery cases pass.
- Ginkgo summaries: Ran 405 of 453 Specs in 321.528 seconds / SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped; Ran 42 of 42 Specs in 9.378 seconds / SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped; Ran 9 of 9 Specs in 6.721 seconds / SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped.
- All 1375 captured input hashes remain unchanged across the full
  workflow. Required generation runs through repository tools. The retained
  actual Python output roundtrip and git diff --check pass. Public artifact
  hashes, expanded archives and every decoded native Git object are verified.
  Raw live Job transports and observed signed values remain private.

Read-only Kind inventory retains the same 18 Job names/UIDs in stage-first and
the same ready manager/dashboard images and UIDs. The original Stage still has
StageRuntimeUnavailable without independent outcome execution. This checkpoint
changes no deployed image, cluster object, browser behavior or production gate.

Controller financial composition, actual all-role write-boundary runtime proof,
complete batch membership, retry disposition, repair findings transport,
replacement/rescope and accepted Stage publication remain unfinished. Initial
controller outcome dispatch stays limited to attempt one. Nested acceptance and
Project final-goal verification, historical planner accounting gaps, unknown and
deleting recovery, F-93, default-parallel etcd timing, the default 360-second/CI
wall-time qualification and remaining UI/import/coexistence/rollback/Helm/release
requirements remain open. The serial 600-second package timeout is qualification
only; production and default timing gates are unchanged. Next resolve the
original worker/Job duration contract and compose these financial gates before
actual repair dispatch. The complete objective remains active.


## 2026-10-03 — Compose original loop financial admission into initial outcome dispatch

This advances initial outcome dispatch in delivery steps 1–3. The packet is
[evidence/stage-verification-loop-dispatch-finance.json](evidence/stage-verification-loop-dispatch-finance.json).
The full delivery 0–5 / A01–A19 objective remains active. Qualification uses native
Git inputs and explicit synthetic API/Lease/Job identities; no live financial
write, repair, provider billing or accepted Stage/Project is claimed.

The previous packet retained an unconnected test-clock scaffold. This checkpoint
connects OutcomeNow to original intent creation as well as financial admission,
with time.Now as the production default. A native input regression and three
expiry boundary cases fail in 21524, exit 1: the two-minute original input retained
a 120-second worker plus 60 seconds of Job grace, and injected expiry did not hold
reservation or Job mutation. This replaces the earlier scaffold's weaker coverage.

New initial inputs now pin the worker cap after reserving Job grace and bounded
activation time. Activation allowance is min(existing five-minute activation
window, one quarter of whole-second loop duration). Job grace stays 60 seconds;
worker cap is min(existing verifier cap, remaining duration after both allowances).
The two-minute fixture retains a 30-second worker and a 90-second Job deadline;
the default one-hour loop retains the existing 900-second verifier cap. Eight
runtime allocation cases cover insufficient duration, the positive one-second
worker boundary, short loops, transition to the existing default and the 24-hour
policy limit. These are new inputs; existing retained inputs and Job contracts
remain immutable. Completion uses its original evidence independently.

Initial outcome mutation checks now compose StageVerificationLoopAccounting with
current original input, the original Project Lease, existing Project cap and
reserved headroom, endpoint capacity and Job provenance. The original loop gate
runs at reservation/bypass and Job construction, creation-intent publication,
creation, binding and activation checks. Deadline holds preserve already retained
coverage and conservative creation intent; created Jobs stay suspended. Four
expiry cuts pass in 10184, exit 0. An initial assertion in 8362 incorrectly
expected no creation receipt after UID binding; the established binder records
that receipt before Job creation. The test was corrected to preserve that
conservative receipt rather than changing production recovery semantics.

Coverage checks permit equality with the original 20-cent loop budget and exclude
nonmember reservations from that envelope. Larger conservative live coverage and
insufficient remaining worker/grace time hold admission. An original Project
bypass cannot waive the retained loop budget. All five coverage cases pass in
15875, exit 0. A meaningful mutation removing the financial gate fails all four
expiry cuts, over-budget coverage and insufficient remaining time in 3933, exit 1;
the equality and nonmember cases still pass. Restoring the gate passes the same
eight cases in 31572, exit 0. Project strict-cap and existing bypass/gate tests
remain in the full required workflow.

Terminal completion remains independent from new admission: expiry can still
settle exact 13-cent original usage once and clear pending Project usage on
repeated reconciliation. That completion case and runtime allocation/coverage
checks pass in 3161, exit 0. Actual elapsed-time Kind execution remains unqualified;
these connected-clock cases prove the controller's financial composition.

Accounting recovery starting during the mandatory authority callback also
returned a usable view in 32067, exit 1. Each financial read now checks readiness
at entry and after native/source/clock projection. The same case passes in 11099,
exit 0, and the final full workflow. Lint found cyclomatic complexity 31 versus
maximum 30 (28186, exit 2); extracting the final clock/readiness calculation keeps
the same hold semantics. Final lint 18062 exits 0 with zero issues.

The first required full workflow (51098, exit 2) hit the 600-second controller
package deadline at 601.521 seconds while TestControllers had run 4m7s. All 46
other packages passed, with no assertion failure preceding the timeout. After the
handle terminated, the same source was rerun with a 900-second qualification
override to collect the complete suite. This is additional timing debt, not a
passing default-timeout or CI timing qualification. The final controller package
measures 689.304 seconds versus the prior 542.991 seconds.
Default 360-second and CI
wall-time gates are unchanged.

Required qualification:

- make -o /Users/justinsearles/Projects/tide/bin/golangci-lint lint-fix,
  session 18062, exit 0, zero issues.
- TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -v -count=1' make test UNIT_GO_TEST_TIMEOUT=900s, session 31909, exit 0:
  47 uncached packages, 2555 top-level Go
  pass records and 4159 indented subtest records.
- 8 financial reader tests / 33
  subtest records, 17 native ledger tests /
  101 subtest records, four connected-clock expiry cuts,
  five controller loop coverage cases, eight runtime allocation cases, expired
  completion and recovery-during-authority checks pass in the full workflow.
- Ginkgo summaries: Ran 405 of 453 Specs in 329.488 seconds / SUCCESS! -- 405 Passed | 0 Failed | 0 Pending | 48 Skipped; Ran 42 of 42 Specs in 9.328 seconds / SUCCESS! -- 42 Passed | 0 Failed | 0 Pending | 0 Skipped; Ran 9 of 9 Specs in 6.953 seconds / SUCCESS! -- 9 Passed | 0 Failed | 0 Pending | 0 Skipped.
- All 1375 input hashes remain unchanged across the workflow.
  Required generation runs through repository tools. Retained actual Python
  output roundtrip and git diff --check pass. Artifact hashes, expanded archives
  and every decoded Git object across all three native fixtures, including
  unreachable objects, are checked against observed signed transports. No raw
  live Job transport is published.

Read-only dedicated Kind observation retains the same 18 Job names/UIDs and the
same ready manager/dashboard images and UIDs. The original Stage still has
StageRuntimeUnavailable and no independent outcome receipt. No live cluster
objects, images, browser behavior or production gates change in this checkpoint.

Initial financial composition does not qualify repair dispatch, complete batch
membership, retry disposition/findings transport, replacement/rescope or accepted
Stage publication. Nested acceptance and Project final-goal verification remain
unfinished. Historical planner accounting gaps, F-93, default-parallel etcd timing,
default 360-second/CI wall-time qualification and remaining runtime/UI/import/
coexistence/rollback/Helm/release requirements stay open. The 900-second serial
package timeout is qualification only. Next qualify the real dedicated-Kind
independent outcome path and connect accepted Stage publication while preserving
these original-loop constraints; the complete adoption objective remains active.


## 2026-10-03 — Qualify the real initial Stage outcome on dedicated Kind

Classification: PROGRESS. Delivery steps 0–5 and A01–A19 remain open. The real
independent outcome is APPROVED and charged once after two accepted Tasks; no
accepted Stage or Project, complete A01 row, repair workflow or production
admission qualification is claimed. Sanitized metadata is recorded in
[evidence/stage-outcome-kind-first.json](evidence/stage-outcome-kind-first.json).
Bulk artifacts remain local at `/tmp/tide-stage-outcome-kind-20261003/review-payload`;
the exact artifact index, hashes and sizes are in
`/tmp/tide-stage-outcome-kind-20261003/private-evidence-audit.json`.

The first read-only collector verified the original two Tasks' native pinned
inputs, outputs, acceptance refs and executor/check charge archives. Updating the
dedicated development manager exposed an old Stage CRD without the outcome
status field: Kubernetes discarded the intent, readback held, and no outcome
reservation or Job was created. Applying the current generated Stage CRD retained
the original intent. Native loop retention then failed because the manager's
old distroless image lacked Git. The actual image command failed with exit 127.

The canonical manager Dockerfile now uses the same digest-pinned Alpine runtime
as push, installs Git and CA certificates, and retains UID 65532/GID 1000. Native
settlement/loop refs require Git's atomic update-ref CAS. The canonical image
build passes in 26826. Its nonroot create-only ref probe passes in 85964; the
second creation with a zero old hash correctly fails. Production main.go Stage
admission and planner/Task/outcome dispatch defaults remain disabled. Dedicated
Kind manager qualification uses five explicit private Go overlay files, with
outcome preparation scoped to the original UID, the held two-minute fixture UID,
and the exact six-minute Project UID. These development overlays are not
canonical production wiring.

The deterministic inference fixture also lacked StageOutcomeDecision. Two
regression tests first failed: a verifier requested a write tool and then omitted
its structured result. The fixture now starts with read-only evidence and emits
the exact supported criterion. Two final tests pass; running the final tests
against the original fixture fails both expected cases (88596, exit 1). Worker
Python source matches the previously qualified outcome-capable image; no worker
source change or external model call is made in this checkpoint.

The real CLI initially refused a fresh Project because dedicated test certificates
had expired. Both webhook and inference certificates were renewed with private
backups; validating/mutating webhook CA bundles and the fixture Pod were updated.
After renewal the CLI created the first fresh Project. Its planner charged one
cent, but the required pending charge marker was absent from API readback and
recovery held. Current generated Project/Task CRDs were applied before new work.
Schema pruning is inferred from unchanged charging code, the missing marker and
successful acknowledgement in the clean fixture after schema update; the old
Project CRD preimage was not captured successfully. The original one-cent pending
transaction remains held. No accounting marker, tally or original timestamp was
manually changed to escape that hold.

A clean two-minute fixture reached two accepted Tasks and five cents of Project
charges. Its own outcome reserved ten cents and created a suspended Job, but the
original loop's remaining duration could not contain the pinned 30-second worker
and 60-second Job grace at binding/activation. The Job stayed suspended with
conservative original coverage and creation intent. Neither its input nor its
birth/deadline was changed. The original prerequisite-watch Project separately
remains at five cents with an expired Requested outcome and no outcome charge.
These are held cases, not positive qualification. Each bounded 480-iteration
observer exits 1 when no own settlement appears.

A new six-minute policy fixture was created through the current tide CLI in
`kind-tide-stage-check-20261001`, namespace `stage-first`. Project UID
`3671e7ea-d44b-49c0-bf37-98ce8c3e1efd`, Stage UID
`12223864-8b18-45b8-a0e3-302c20e72fec`. Both Task executor and independent check
receipts settle and native acceptance artifacts exist. The original loop pins a
210-second worker, a 270-second Job deadline, and a 360-second total deadline.
Outcome `tide-stage-outcome-0be21a795afc4dea573a7ebf4e426b11b126cebc` binds Job UID
`e47e33df-3fd9-4d62-9ba2-a7fe8350961d` and Pod UID
`de738e91-9046-4e13-9445-233007c04db7`. Live observations include suspended
creation, binding, activation, successful Pod/Job completion and exact settlement.
Observer 30855 exits 0 after 337 successful observations.

The native collector verifies exact input/output SHA-256, the original loop member,
the immutable settlement receipt, criterion `both`, both command exits zero,
committed `result.txt`/`second.txt` hashes and the independent integration gate.
The own outcome is APPROVED and settles at one cent; the Project records six
cents and 120 tokens, with pending usage cleared. Collector 53313 exits 0.
An initial collector run used attemptId instead of the actual attemptID wire key
(98843, exit 1); it was corrected before qualification. Retained ancestry and all
six role charges are represented by original native receipts and Project tally.
The independent output still does not publish accepted Stage or Project state.

Actual Chrome observations initially showed the successful Stage verifier but
accounting HTTP 503. The old dashboard binary could not acknowledge the new
outcome receipt. Rebuilding the current backend with the existing embedded SPA
and rolling only that dedicated deployment fixes the same retained Job case:
accounting HTTP 200, recorded six cents, reserved zero, cap 100 and headroom 94.
Browser 98969 exits 0 with six panes, zero failed responses and zero exceptions;
before/after screenshots were inspected. Exact Job/Pod UID-bound checkout logs
show the pinned integration commit and worker path. The subagent has zero stdout
bytes and the browser correctly displays an ended empty stream. Log capture
74381 exits 0. Initial automation incorrectly required nonempty stdout and reused
viewport assumptions across debugger sessions; explicit metrics and a visible
Logs pane corrected the observation without changing UI code.

The actual Stage artifact reader still exposes only plan, manifest and planner
output. The inspector lacks the own outcome receipt, and later admission may
publish OutcomeIntentHeld/OutcomeDispatchDisabled despite completed, settled
verificationExecution. Native terminal evidence is retained, but terminal
condition handling, outcome read services and accepted Stage publication remain
unfinished. These gaps are observed directly and are not substituted with a
passing component screenshot or an A01 PASS claim.

Current checks: `make lint-fix` (69870) exits 0, zero issues. The embedded fixture
probe compiles; `go test -count=1 ./hack/probe-inference ./cmd/tide-push` (23318)
passes the one tested Go package in 26.715 seconds. Final Python tests execute two
cases, both pass. Canonical production image build, native Git CAS and real native
runtime/browser checks pass. No canonical Go source changed in this checkpoint;
the prior full 47-package, 900-second qualification remains referenced rather than
rerun solely to accumulate green results. All 1375 prior qualified input hashes
remain unchanged. Current private source evidence records 1437 inputs, including
new packaging/fixture and compiled dashboard/CLI inputs. Default 360-second/CI
and default-parallel etcd/F-93 qualification remain open.

Automatic approval review rejected copying the bulk native repository and
runtime/source archives into public repository evidence because their exact
payload and destination were not explicitly authorized. The safer alternative
writes only this bounded qualification metadata and chronological record. The
96 bulk artifacts (12,117,348 bytes) are prepared privately and reviewable by
exact hashes. Scans exclude 31 observed signed tokens and transports and private
keys; all 277 decoded Git objects across four native repositories are checked.
No raw Job transport, Secret, private key or bulk source/repository archive is
published in this checkpoint. Bulk publication remains subject to approval.

Repair membership/dispatch, unknown or deleting unbound Job recovery, replacement,
rescope, nested and Project final-goal acceptance, outcome workbench read services,
full A01–A19 matrices, import/legacy coexistence/rollback, Helm/release packaging,
F-93 and default timing findings remain open. Continue from the actual own outcome
receipt to terminal disposition/read services and native accepted Stage publication.
The complete adoption objective stays active.

## 2026-10-03 — Observe settled Stage outcomes and expose independent evidence

Classification: PROGRESS. Stage acceptance, A01 and delivery steps 0–5/A01–A19
remain open. The dedicated initial outcome now has truthful terminal observations
and real workbench evidence. Sanitized qualification metadata is recorded in
[evidence/stage-outcome-terminal-and-read-services.json](evidence/stage-outcome-terminal-and-read-services.json).
Raw logs, browser observations/screenshots, source snapshot and build evidence stay
local in `/tmp/tide-stage-outcome-terminal-20261003`; the 33-artifact hash/size index
is `private-evidence-index.json` there. No bulk source or Git archive is published.

Live observation before editing found the same Completed, settled own outcome
re-entering endpoint admission. Conditions regressed to OutcomeIntentHeld and
OutcomeDispatchDisabled with “endpoint Job changed or is no longer active”. The
new approved/failed/unknown regressions first fail in 41309, exit 1: retries call
endpoint admission instead of preserving a terminal observation.

Completion now consumes a settled original attempt only after verifying its exact
native charge archive, cleared Project transaction and stopped original work.
An optimistic status patch fences the Stage and Project observations. It records
Completed, Failed or Unknown truthfully and keeps Ready false; it does not create
a new attempt, grant acceptance or bypass cleanup. Deleting owners still reach
protected finalizer cleanup; watched and polled retries still check late work.
Before/after lost status-response tests preserve the receipt and charge.

The retained browser view also omitted the Stage's own outcome receipt and exposed
only three planner artifact tabs. Stage artifacts now authenticate the own input,
output and exact charge archive with their native readers, then release a fenced
complete batch. A corrupt outcome suppresses the whole batch. The Stage inspector
exposes its independent outcome alongside the planner, including Job UID, settled
charge and input/output provenance. Tests reuse the prior retained accepted Task
fixture and construct a clearly synthetic outcome; no new repository archive is
copied into public test data. The first fixture lacked its accounting finalizer;
a later corruption test initially mutated a pre-readback pointer. The finalizer
was corrected before the intended missing-read-service RED; the pointer correction
precedes final GREEN. Corrected read tests pass in 46518, exit 0, package 2.550s.

The first broad completion check, 53871, times out at 180s during another fixture
construction. It is not green. First lint, 66077, exits 2 on artifact-reader
complexity and test import shadowing. Extracting the own outcome reference reader
and renaming that variable yields 56989, exit 0, zero issues. Frontend workflow
`make dashboard-frontend`, 73160, exits 0: 51 files/436 tests pass, the bundle is
rebuilt and embedded. The focused inspector check separately passes all four tests.

Both full unit workflows remain RED on timing, with no reported assertion failure.
`GOFLAGS='-count=1 -v' make test UNIT_GO_TEST_TIMEOUT=900s`, 44076, exits 2:
46 other packages pass, 2276 top-level/3926 subtest pass records are retained,
and controller times out at 912.634s while TestControllers has run 5m19s.
The previously qualified serial setting is then tried with the real prior Python
worker output fixture (SHA-256
`96cb6722c1918360039e56ecc39b0aa27de6c32e943a7a195b5b617d4426d5a5`):
`TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-p=1 -count=1 -v' make test UNIT_GO_TEST_TIMEOUT=900s`,
32479, exits 2. Again 46 other packages pass; 2277 top-level/3926 subtest pass
records precede controller's 901.797s timeout in TestControllers (6m56s).
All new regressions pass before both timeouts. Neither run clears the repository
unit workflow, the unchanged default 360s budget or default-parallel qualification.
A package timeout alone does not establish an etcd or product root cause; F-93's
missing historical terminal reason remains unresolved.

After the repeated timing failures, verification changes scope rather than raising
the combined package budget again. The complete affected outcome group is run with
`go test -p=1 -short -count=1 -v ./internal/controller -run 'TestStageOutcome(SettledAttemptDoesNotReadmit|TerminalObservationLostResponse|Completion|Unstarted)' -timeout 600s`.
72693 exits 0 in 304.404s: 16 tests/44 subtests pass, including activation,
completion under admission holds and expiry, write cuts, missing/invalid transport,
late Unknown work, stopped-work fences, deletion and lost terminal observations.
This is scoped regression evidence; the failed full workflows remain recorded.

The manager and dashboard are built from a private immutable snapshot with 1439
input hashes. All remain unchanged through qualification. The manager keeps the
same five development overlays and exact Project UID scope; canonical production
admission/dispatch gates are unchanged. Dedicated Kind images are
`tide-stage-manager:20261003-outcome-terminal` (image ID
`sha256:3228f724529beb826ce8147881268db233050af9d4e11686efe8de025a0782e1`)
and `tide-stage-dashboard:20261003-outcome-evidence` (image ID
`sha256:ad3a6b74a78d9ba5ea8b91b66f97027d77292c17049252baa9db6cd5a550b94f`).
Builds and dedicated rollouts complete successfully. Actual manager Pod UID
`4e661363-b5bd-452d-91f8-34edfd84a601` and dashboard Pod UID
`301f9fcf-dc59-4162-a18a-1f9044c05a6e` report those image IDs and Ready true.

The original Project UID `3671e7ea-d44b-49c0-bf37-98ce8c3e1efd`, Stage UID
`12223864-8b18-45b8-a0e3-302c20e72fec`, outcome Job UID
`e47e33df-3fd9-4d62-9ba2-a7fe8350961d` and successful worker Pod UID
`de738e91-9046-4e13-9445-233007c04db7` are retained. The complete own receipt is
unchanged. Project spend stays six cents, pending usage is absent, and all 31
original native Git refs match the audited original repository. Later retries
keep OutcomeIntentRecorded, OutcomeAttemptCompleted and OutcomeChargeArchived
at current generation 2, with Ready false/StageAcceptancePending.

Actual Chrome/154 observations use the current backend and embedded frontend at
local port 8104, without API interception. All six default panes render; Stage
inspection returns the exact own attempt and one-cent charge, and six artifact
tabs include the own input, output and charge archive. The real Focus evidence
control exposes output JSON whose attempt ID, Job UID, APPROVED verdict,
`both` criterion and checked commit `aafb8adfcf760188d52f693d020323502dd0d926`
match the retained own outcome. Budget stays recorded 6/reserved 0/headroom 94
cents. No failed API responses or browser exceptions appear. Screenshots were
visually inspected. Initial sandbox-localhost EPERM is resolved by approved
localhost access; it is not a dashboard failure.

The original held planner pending charge and suspended two-minute outcome remain
protected without manual tally/marker/deadline edits. Native Stage acceptance
writer/reader/publisher, loop/repair inspection, repair/nested/concurrent/rescope
and Project goal acceptance, import/legacy/rollback, F-93, default timing and
Helm/release qualification remain unfinished. The prior audited 96-artifact
12,117,348-byte bulk packet remains private: automatic approval review rejected
publication because its exact public payload and destination were not explicitly
authorized. Only bounded sanitized metadata and this requested record are saved.

## 2026-10-03 — Native initial Stage acceptance with retained-runtime recovery

Observed the original two-Task Stage still `Ready=False / StageAcceptancePending` with an approved independent result, exact native one-cent archive, stopped original work and six-cent Project charge. Added a separate immutable Stage acceptance writer/reader and native Git create-only CAS. Publication validates current sealed membership, approvals, policy, accepted children and branch containment; the original input/output, settlement and initial loop must agree. Completed work must finish inside its original finite loop and budget. Exact equality is allowed. Full output timestamp precision prevents truncation admitting a late result. Unknown cost, unsuccessful verdicts and additional repair-loop members fail closed.

Reconciliation runs acceptance after accounting recovery under the original Project Lease. New publication uses the existing development outcome gate and authenticates the original successful stopped Job and runtime. It does not reacquire endpoint capacity, renew expired credentials, reserve work or restart the deadline. Rollback can observe an existing native record. Accepted-condition writes use optimistic locking. Artifact services now require native acceptance before exposing a Stage's accepted artifacts; a forged condition previously returned planner files marked Accepted (observed regression RED), and now suppresses the whole batch.

The private qualified snapshot contains 1,448 source inputs and 14 changes from the previous qualification. The same five development overlays enable isolated admission/dispatch and retain the qualified-Project preparation guard; canonical production gates remain disabled. Manager and dashboard builds, local image load and dedicated Kind rollouts exited zero. Manager image ID is `sha256:9be8db241abb812f1107f4c4a8415a22afa0d0a9d2a228baf607c2de064fc84d`; dashboard image ID is `sha256:309fb582c09fde51f1104a52e1df50efa5c9c64aadbcc889086084a7b7b67538`. These are observed image identities, not asserted registry manifest digests.

The retained Project UID `3671e7ea-d44b-49c0-bf37-98ce8c3e1efd`, Stage UID `12223864-8b18-45b8-a0e3-302c20e72fec` and original outcome Job UID `e47e33df-3fd9-4d62-9ba2-a7fe8350961d` are unchanged. Stage generation 2 became `Ready=True / StageAccepted` at `2026-10-03T16:06:39Z`. All 31 original native references remain exact; the sole addition is acceptance commit `4aec7c632e0cb4bdffa0cc460ffe95ced76a36a7`, blob SHA-256 `c312004413b470f183645a9d3f19ee1be47e881dde4896e74e8c47253ceceedc`, checked commit `aafb8adfcf760188d52f693d020323502dd0d926`. Outcome execution `tide-stage-outcome-0be21a795afc4dea573a7ebf4e426b11b126cebc`, its receipt and its one-cent charge are exact. Project spend remains six cents / 120 tokens with no pending usage or reservation. No Task, verifier attempt, branch promotion or manual usage adjustment was introduced.

Actual Chrome 154 observations show all six default panes, six original dispatches, accepted Stage/Task state, and nine artifact entries including the native acceptance and both checked files. The displayed JSON has the exact Stage, attempt, Job, commit and hash. A 390-pixel viewport has no global horizontal overflow and retains six panes. Original outcome Pod `de738e91-9046-4e13-9445-233007c04db7` binds its exact log source and ends with zero lines; independent `kubectl logs` confirms zero bytes. An initial browser assertion incorrectly required nonempty logs; it was corrected to preserve the truthful empty-source observation. No browser/API interception or backend write was used. Screenshots were inspected.

Verification: the initial four-package focused invocation passed 24 top-level tests and 74 subtests. After the timestamp refinement and lint extraction, the affected Stage/read-service recheck passed 15 top-level tests and 47 subtests. Native CAS contention and ambiguous-reference tests, original-loop boundaries, stale membership, changed runtime, stopped-Job checks, lost native publication responses and before/after accepted-condition response loss are covered. First controller/read-service harnesses had compile corrections; the controller harness also needed a changed pinned image instead of an ignored model override and a fresh Job version before failure injection. The artifact behavior RED failed as intended. First lint found complexity 31 and one long line; final `make lint-fix` passed with zero issues. The bounded [qualification summary](evidence/stage-native-initial-acceptance.json) records source hashes, identities and command/count results. Command/exit/count details and all raw snapshots, browser data, image contexts, native record and source hashes remain in `/tmp/tide-stage-acceptance-20261003`.

Full required workflow: `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-count=1 -v' make test UNIT_GO_TEST_TIMEOUT=1200s` exited zero. Default package parallelism was preserved; the only timing override was the recorded 1,200-second diagnostic timeout. All 47 packages passed, with 2,571 top-level pass records and 4,201 subtest pass records, no assertion failures. Controller package time was 1084.596s; its Ginkgo suite ran 405/453 specs (405 passed, 48 intentional short-mode skips) in 427.702 seconds. The prior real worker-output wire test also executed. The normal 360-second workflow is not qualified: even this Ginkgo suite alone exceeded it. No timeout setting was changed in the repository, and the original timing/etcd finding remains open. All 1,448 source hashes remained exact after generation/formatting, qualification and the full run. The current full-test controller and two proven owned envtest child processes exited normally; none remain and no unrelated process was killed.

This qualifies initial native acceptance recovery of retained original runtime work, not a fresh complete current-source A01 or overall delivery acceptance. Project `StageReady` still reports `StageRuntimeUnavailable`. Nested Stage acceptance, repair/succession loops, explicit no-work runtime evidence, fresh end-to-end fixtures, remaining A02–A19, coexistence/adoption/rollback/release qualification and F-93 remain open. Production creation/dispatch are gated. The earlier bulk-publication approval remains unanswered; raw artifacts stay private and no blocked packet is copied into canonical evidence or fixtures.

## 2026-10-03 — Authenticate nested Stage outcomes and retract stale acceptance

Classification: component progress. The parent outcome path previously accepted only Task children, even when nested Stages had independent native acceptances. The corrected synthetic regression failed before the implementation. Nested children now require their exact native Stage acceptance, original outcome input, passing output, charge archive and initial verification-loop member. The reader verifies the authored parent proposal, original ancestry, revision and complete sealed membership. The parent still requires its own independent check; accepted descendants alone cannot imply success.

A shared synchronous observation tracks bounded Stage/Task receipts and current object versions. Current and historical recursion have independent cycle/depth guards. Historical receipts are authenticated afresh at every boundary. A final authoritative read fences all observed descendants, including grandchildren. Reusing any accepted descendant's executor/check/outcome Job for the parent outcome fails. Bounds remain four Stage depths, 64 Stage receipts and 256 Task receipts; the worker keeps its existing 131,072-byte aggregate child-evidence ceiling. Large bounded topology performance and Kind behavior remain unqualified.

A second observed defect left Ready=True / StageAccepted after a child changed and acceptance verification failed. The regression first fails with that stale condition. Reconciliation now retracts that claim through an optimistic status-only patch to StageAcceptanceUnverified. It preserves the original native receipt, attempt and settled charge. Restoring the exact child binding restores acceptance without another attempt, charge or artifact. This is a component recovery test, not a new runtime incident.

The worker consumes a canonical Go-emitted three-level nested input and independently loads the native child proofs before model evaluation. Its negative cases reject changed identity/revision/membership/checkpoint, hash mismatch, indirect/missing references, missing original evidence, descendant Job reuse and recursion/scope/aggregate bounds before inference. Empty leaf Stages have explicit authored no-work evidence and independent synthetic outcomes.

The new archive is wholly synthetic canonical test data, created from a fresh bare Git fixture, Fake Kubernetes API and synthetic trusted authority callbacks. It contains 66 Git objects / 23 blobs and 20 native references. UTC fixture authors make the wire independent of process timezone; TestNestedOutcomeWireFixture passes in Asia/Tokyo. No real Jobs, Pods, endpoint, Project Lease or Project cost ledger are represented. Provenance and exact archive/wire hashes are in internal/stage/testdata/nested-outcome/provenance.json. Nothing from the earlier blocked private runtime/source packet was copied into this fixture.

Focused checks pass: five Go tests / 33 subtests for nested membership, current descendant fencing, independent Job identity and recursion bounds (110.625s); the stale-condition regression (20.763s); and the Tokyo wire check (11.066s). The focused worker group passes 55 tests, and make test-langgraph-verifier passes all 677 tests in 113.42s after final UTC fixture generation. Initial fixture setup needed authority, synthetic runtime, bare repository and Fake status-pointer corrections before the intended nested-evidence RED. Initial fixture extraction needed parent-directory creation. First lint reported one preallocation issue; final make lint-fix exits zero with zero issues.

Full required workflow: `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-count=1 -v' make test UNIT_GO_TEST_TIMEOUT=1200s` exits 2 (session 27219). The first sandbox invocation exits 2 before tests because controller-gen cannot read the existing Go cache; approved access resolves that environment restriction. The actual full run passes 46 other packages, including Stage in 538.951s, and records 2,297 top-level / 3,997 subtest passes before the controller timeout. Its new stale-acceptance regression passes in 33.30s. Controller times out at 1,216.811s with TestControllers running 7m27s; no assertion failure is reported. The timeout leaves two proven owned envtest children orphaned. Their identity/state is captured before SIGTERM; unrelated processes are untouched.

Reassessment isolates the incomplete checks rather than raising the combined timeout. `KUBEBUILDER_ASSETS=/Users/justinsearles/Projects/tide/bin/k8s/1.36.2-darwin-amd64 go test -short -count=1 -v ./internal/controller -run '^TestControllers$' -timeout 600s` exits zero (67504): 405/453 specs pass, zero failures, 48 intentional short-mode skips, suite 468.252s / package 470.657s. A read-only test inventory identifies the exact 280 ordinary tests following the interrupted suite. The same Go command with `-run "$(cat /tmp/tide-nested-stage-20261003/controller-unrun-regex.txt)"` executes that remainder and exits zero (11248), 280 tests / 237 subtests in 4.657s. Its pass-name set equals the unexecuted inventory. Across the failed full run and these scoped completions, 2,578 top-level / 4,234 subtest pass records are retained. This closes the missing test coverage, not the combined workflow timing failure. The repository's unchanged normal 360s timeout and the 1,200s diagnostic combined run remain unqualified.

The source baseline is HEAD `cf773f385afe5e05bf0f27724937d89cfba806bf` plus the preserved working tree. The private snapshot contains 1,455 source inputs, with 20 changes (seven new files) from the prior qualification. Manifest SHA-256 is `87a606a941b60a18be6ea69b45930bedf0c6c601a9a322495eae0e0c617cbfde`. All inputs remain exact through generation, formatting, full/split tests and canonical manager/dashboard builds. Both direct `go build` commands exit zero without development overlays. No frontend source changed or frontend bundle was regenerated for this slice. Final process checks find no remaining owned test or envtest process.

The bounded [component evidence summary](evidence/stage-nested-outcome-components.json) records source deltas, fixture provenance, command/exit/counts, the full failure and scoped completions, and canonical binary hashes. Raw logs, source/Git snapshots and binaries remain local in `/tmp/tide-nested-stage-20261003`. The earlier private bulk-publication packet remains unpublished.

No manager, dashboard or worker image was deployed for this slice. The retained initial Stage acceptance was reobserved without changing its identity, receipt or accounting; that prior runtime does not contain the new nested worker implementation. Production creation/dispatch gates remain disabled. Accepted Stage prerequisites for Task execution and Stage planning, dependent notifications, real nested/no-work Kind execution and browser qualification, repair/succession, rescope, remaining A01–A19, import/coexistence/rollback and F-93 remain open. The complete adoption goal stays active.

## 2026-10-03 — Use native Stage prerequisites for Task preparation and watches

Classification: component progress toward normal dependency-driven Stage execution. The corrected regression first fails because Task preparation rejects an independently accepted Stage before reading its receipt. Preparation now accepts native Task or Stage evidence, requiring the exact namespace, Project, UID and declared revision. It pins the native acceptance and integrated/checked checkpoint in the existing version-3 Task snapshot. Base selection still requires qualified containment; it never manufactures a merge. The controller validates preparation before input retention and reservation, under the original Project Lease. No production gate or financial admission rule changed.

An observed race also returned a Task input after its prerequisite changed following base selection. That regression fails with the injected change confirmed. A shared synchronous observation now survives through the final Task input fence, including the prerequisite's descendants and both declaring/producer ancestry. The corrected race fails closed. Historical verification-loop reads authenticate the original Stage acceptance, revision and checkpoint after current rescope. Original evidence is preserved; it does not release new preparation against the stale revision. Snapshot negatives reject wrong kind/path, mismatched source, malformed digest, missing binding and impossible self/ancestor dependencies; changed historical revision/hash/checkpoint cannot substitute for the original proof.

The Stage-update mapper initially returns no dependent Tasks. The corrected mapper uses the bounded authoritative Project inventory and exact scope identity to enqueue direct dependencies, declarations inherited from ancestors and contained Tasks. A real Stage watch is wired into Task controller setup. Its predicate includes spec, native evidence, accounting protection, holds and deletion/replacement changes while filtering resource-version-only updates. Notifications grant no authority; reconciliation repeats admission checks. Legacy Task mapping retains its existing path. Wrong Project and UID references are excluded in the component fixture.

The fixtures extend the wholly synthetic native nested fixture with a sealed, authored dependent Task. They use Fake API and synthetic trusted authority callbacks, without real Jobs, Pods, endpoint admission, Project Lease or cost ledger. The first fixture needed the actual task-prompts/ artifact path before the intended prerequisite RED. A broader invocation passes all nine Stage tests / 46 subtests in 171.585s but the new controller test fails to compile because its embedded receipt literal was incorrect. After correction, four watch tests / 16 subtests pass in 2.929s. The additional snapshot test passes all 12 cases in 3.419s. Lint requests a constant for the existing StageAccepted reason; extraction preserves its exact emitted string. Final make lint-fix exits zero with zero issues.

The first full invocation uses `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-count=1 -v' make test UNIT_GO_TEST_TIMEOUT=1200s`. It encounters 26 no-space diagnostics while linking other packages; 12 packages pass before the run is stopped. Process ownership is captured and only its four-process group (70922) is interrupted; session 27861 exits 130. This is an aborted environment failure, not a source or timing pass. Inspection finds a 42 GB regenerable Go build cache. `go clean -cache` exits zero (50225), recovering 47 GiB free space. Source snapshots, logs, native evidence, runtime data, module downloads and configuration are preserved. All proven owned processes exit; unrelated processes are untouched. This diagnoses the observed linker failure, not the earlier timeout or F-93.

The unchanged source is then tested with the same full command and default package parallelism. Session 42629 exits zero: all 47 packages pass, with 2,584 top-level / 4,268 subtest pass records and no failures. Controller takes 1110.277s; Stage takes 518.131s. Controller Ginkgo runs 405/453 specs in 406.496s: 405 pass, zero fail, 48 intentional short-mode skips. Other suites pass 42/42 and 9/9. The original real worker-output wire fixture executes. The recorded 1,200s diagnostic timeout remains the only timing override. Normal 360s qualification remains open: both affected packages exceed it, and the Ginkgo suite alone exceeds it. No repository timeout is changed. The complete new full-run controller and its two proven owned API/etcd children exit normally.

Source is HEAD `cf773f385afe5e05bf0f27724937d89cfba806bf` plus the preserved worktree. The private snapshot includes 1,457 source inputs and 12 changes (two new files) from the prior nested component qualification. Manifest SHA-256 is `5e0ba0baa7cdaef4360eef3cc6f1c0883253465f9426b9c9230f69b25aef57ca`. All hashes remain exact through generation, lint, interruption, cache recovery, full tests and canonical manager/dashboard builds. Both direct `go build` commands exit zero without development overlays. No frontend source or embedded bundle changes.

The bounded [accepted execution prerequisite summary](evidence/stage-accepted-execution-prerequisites.json) records source hashes, commands, failures, actual counts and canonical binary identities. Raw logs, source snapshot, process captures and binaries remain local in `/tmp/tide-stage-prerequisites-20261003`. The metadata and wholly synthetic component evidence do not contain the earlier blocked private runtime/source packet.

No new manager, worker or dashboard image is deployed for this slice. Accepted planning prerequisites and their retained inputs/notifications, real nested/concurrent Kind execution and workbench checks, repair/succession, rescope, remaining acceptance rows, coexistence/import/rollback/release qualification and F-93 remain open. This does not claim A02 or overall adoption completion. The full goal stays active; the earlier private bulk-publication packet remains unpublished.


## 2026-10-03 — Observe real nested acceptance and retain original deadline holds

Classification: partial real development runtime progress. The deterministic HTTPS fixture now supports `/api/nested/v1` with four Stages and two Tasks. The root authors sibling `first` and `second` Stages; first contains a grandchild and first Task, while second contains the second Task and requires first's native Stage acceptance. The dependency is inherited by second's Task. Each Stage pins its own exact authored criterion. Independent worker commands, required artifacts and native child proofs still control acceptance. Two-second inference delays expose role transitions; all traffic stays in the private fixture with explicit fake model/key values.

The final original-source response regression exits 1: five tests run in 4.131s with four failures, including both nested executor subcases. An earlier RED shell invocation ended with a successful trailing `tail`, so its shell exit is not used as the authoritative result. Final current tests exit zero: five tests, including two executor subcases, in 18.179s. All four planner emissions parse through the current worker model. Canonical changes are confined to the two Python fixture files; Go, schemas, worker implementation and frontend remain unchanged from the preceding qualification. The README describes the new route and its limits. The previous full 47-package diagnostic `make test`, lint and 677 worker tests are recorded separately and are not claimed rerun here.

Current worker, dashboard and CLI builds succeed. The worker image uses the exact canonical Dockerfile; manager builds use six private development overlays. They enable development Stage creation/roles, permit selected retained development Project UIDs and scope the new verifier digest to nested Projects while preserving the older fixtures' images. No canonical production flag changes. Final manager image is `sha256:7e90da32b91d4cc61c7181bff642138afecd2145c04c47f63638d0efdf5ed29c`; dashboard image is `sha256:ef55dcb0f30f3421af5aa9c2eda5f8366533bc17d9760562cf2db47bc8b45544`. The worker OCI manifest is `sha256:e196dc9e0c4962f478e172562e220e34663e9d6c7f56572876d206dde9da2cb9` and its Docker image configuration is `sha256:2f554232ffc010f5964a9a2236c8c73fe683d55534043143e2fea5bd9d01dff8`. Real Pod image identities and binary hashes are retained in the bounded summary.

Three real CLI-created Projects run in dedicated context `kind-tide-stage-check-20261001`, namespace `stage-first`. None completes the whole nested fixture. Original attempts, input artifacts, deadline caps, charges, reservations, Jobs and native references are preserved. All three Projects are subsequently held through the supported CLI `reject` command; no original receipt or branch is manually rewritten to turn a failure into a pass.

The first Project, `stage-nested-1791059438` (UID `14b5eed2-b40e-4839-9051-2c98ddc981d0`), initially has no scopes or charge because three initializer Pods fail `ENOSPC`. Kind's overlay is 100% full despite approximately 43 GiB host free space; inode usage is healthy. The retained workspace is only 8.5 MiB. Pruning unused Docker build cache older than 24 hours recovers only 363.3 KiB; pruning unused build cache recovers 2.187 GB. No images, containers, volumes, workspace evidence, source, module downloads or configuration are deleted. The original initializer later recovers automatically after its TTL and storage recovery, so the final state is not zero-cost: it has 23 cents recorded, 60 tokens and two unknown-cost dispatches. That unobserved recovery is retained but not fully qualified. The first new inference Pod also fails exit 2 because its inherited server filename differs from the ConfigMap key. Its original Pod remains; a correctly keyed replacement serves the fixture. These observed environment failures do not establish the cause of F-93 or the earlier etcd timeout.

The second Project, `stage-nested-1791059881` (UID `e315bc89-5c06-473a-bfe7-9bf0cd42feed`), uses six-minute verification loops. Its original root planner initially reaches `ImagePullBackOff`: Kind loaded the worker tag but lacked the exact digest alias. Registering that already-loaded OCI digest in containerd lets the same unmodified Job/Pod recover through kubelet retry and settle its original one-cent charge. Four planners complete; sibling planners overlap. First Task executor/check and the grandchild Stage's independent outcome accept. First Stage's own outcome remains Requested, reserved at 10 cents, with a suspended, unbound Job and no Pods. Its original 210-second worker cap plus 60-second Job grace no longer fits the six-minute loop. The Project remains at 7 cents / 140 tokens, with the second Task unadmitted. Original Job UID `8c15f967-8785-49ca-a1b6-08550c9c216f` and the reservation are retained. This demonstrates startup recovery and a deadline hold, not a deliberate write-boundary fault qualification.

The third Project, `stage-nested-twelve-minute-1791060815` (UID `031b91db-3053-40b0-98d5-dcd630f4bc88`), uses twelve-minute loops. Both Tasks independently integrate, check and accept. Grandchild, first and second Stages each complete their own independent outcomes and native acceptance. Eleven original role attempts complete and settle exactly one cent each: 11 cents / 220 tokens, zero outstanding reservations and no pending usage. Native Git verification checks every input/output digest, exact original settlement against the API receipt, all eleven successful original Job/Pod identities, and 53 retained native references. The canonical outcome reader independently authenticates the accepted nested children. The final Task checked commit `405a0d29d65de9c78784825a0ca253c39e5534b2` contains both exact fixture files.

The second Task's version-3 original input pins first Stage UID `bb26a3e9-53f6-48d9-b860-b7f712ac2db4`, revision 1, native acceptance commit `69c924b607f0ad1a04dbf3a2652cacd61d711730` and SHA-256 `00488c5f9c345e4a23e330c5dfe5178dc3aa6517c0f0df9eef49d2a51f7df37e`. Its integrated prerequisite checkpoint and base commit are both `2488f5d94c76691e3d3b89100f65cbe10b0e4f23`; actual Git ancestry is verified. Across 108 retained observations before first Stage acceptance, the second Task has no original executor intent or reservation. Real sibling planner containers overlap from 20:57:15Z through 20:57:25Z; this does not qualify independent executor concurrency.

The third root's own outcome remains Requested. Its original request is 21:14:12Z, Stage UID `6dd3812b-7da0-4e11-8aca-60791f0665b1`, and attempt `tide-stage-outcome-da180636df95fb7f8ae72106daa135881a5bc7df`. No reservation, bound Job UID, output or root charge is present. It reaches the same original deadline-fit hold. The retained inputs show a 480-second worker cap plus 60-second Job grace. The longer loop increased the derived worker cap from the previous 210 seconds; an earlier commentary statement that worker limits stayed unchanged was incorrect and explicitly corrected. No original cap or clock is edited. Root and Project acceptance remain unqualified, and Project `StageReady` still reports `StageRuntimeUnavailable`. Read-only reobservation finds no owned legacy Milestone/Phase/Plan placeholders for these Projects.

Actual Chrome 154 observations use the real dashboard without API interception. The third run shows six default panes, six Stage/Task scopes, two accepted Tasks, eleven retained dispatches, $0.11 recorded/$0.00 reserved, 220 tokens and exact root artifacts. HTTP error responses and browser exceptions are zero in the observed capture. Desktop hierarchy, evidence and exact terminal log views are visually inspected. At 390 pixels, Explorer and Budget render without horizontal overflow. The first bottom screenshot was blank because the harness scrolled instead of selecting the mobile pane tab; the recheck uses the actual lowercase DOM tab label and visually verifies Budget. That initial screenshot is not qualified. Exact successful second-Stage outcome Job UID `10897ddf-3379-47f3-bf01-f974bbc7e43d` and Pod UID `d8fb9d1e-5683-4cc7-9e36-8b136ab0fce1` bind terminal logs: subagent has zero retained lines, checkout has one real line. No stdout is synthesized. These are partial workbench observations, not root acceptance or a completed responsive/accessibility matrix. Earlier pending and in-progress browser observations remain private.

After three attempts, the approach changes to profiling retained native validation instead of extending deadlines again. An initial Fake API harness lacks List resource versions and fails before behavior; a diagnostic immutable snapshot RV resolves it. One root-subject read against the local Git copy takes 4.630677905s with the snapshot, or 6.641295022s against the live API (201 Gets / 24 Lists). Diagnostic loop accounting takes 12.488178736s (26 Gets / 12 Lists). Repeated retained outcome/child/acceptance validation dominates CPU; approximately 53% is syscall time and 38% is go-billy path following/Lstat. Manager has no CPU limit, and its API reader's default QPS is disabled, so neither a default 5-QPS limit nor CPU-limit throttling is established as the cause.

A separate non-root diagnostic Pod mounts the actual workspace read-only, uses no service-account token and writes temporary profiles only to emptyDir. The existing observer's read-only root filesystem correctly rejects temporary mkdir and is preserved. Its observed architecture is x86_64; an earlier unused arm64 diagnostic binary is rebuilt for amd64 before execution. With the immutable API snapshot and actual Kind repository, root-subject validation takes 5.085821273s. Filesystem placement alone does not explain the runtime delay. The accounting diagnostic uses an empty private reservation store, fixed diagnostic time at requestedAt+1s and no-op authority callback; it performs no Lease/financial mutation and does not qualify live admission. Original runtime clocks remain unchanged. CPU profiles and diagnostic source stay private. No canonical performance correction or conclusive whole-runtime latency cause is claimed. A focused correction must preserve fresh provenance, object/branch fences, original deadlines and financial authority before another complete run.

Source remains HEAD `cf773f385afe5e05bf0f27724937d89cfba806bf` plus the preserved worktree. The 1,457 runtime inputs differ from the prior manifest only in the two fixture Python files. Manifest SHA-256 is `6eb08feb4d00f3937757f464494b93359271f70dd74cc753b6a424a3fbd82df8`; every source hash remains exact through builds, runtime observations and collection. Later README/record/summary documentation is outside that runtime manifest. Original observers are stopped only after failure/hold capture; their intentional exit 130 is not an acceptance pass. The dashboard forward remains available for continued development qualification.

The bounded [partial nested runtime summary](evidence/stage-nested-runtime-partial.json) contains whitelisted identities, digests, statuses, timing, accounting, checks and limitations. Raw source snapshots, native Git, Pod arguments, termination envelopes, logs, screenshots and CPU profiles remain local in `/tmp/tide-nested-runtime-20261003`; nothing from the earlier blocked publication packet is copied. The earlier bulk-publication approval remains unanswered.

This advances real accepted Stage prerequisites and nested descendant acceptance. Root/Project readiness, a fresh complete A01, A02 independent executor concurrency, accepted planning prerequisites and Stage dependent notifications, explicit no-work, repair/succession, rescope, meaningful fault-boundary recovery, remaining A03–A19, import/lineage/coexistence/rollback/release and F-93 remain open. Production gates remain disabled. The complete adoption goal stays active.

## 2026-10-03 — Reduce duplicate native reads within outcome validation boundaries

Classification: component qualification. The retained nested runtime remains partial. A private count diagnostic first needed its filesystem capability forwarded before observing behavior. With that harness corrected, the existing synthetic three-level fixture reads the two child input blobs 14 times each and the grandchild input 158 times per root observation. The canonical bounded regression then fails on that grandchild count (session 3843, exit 1, 13.009s).

Outcome settlement and Stage acceptance already authenticate the original native input, its direct reference/hash, authored manifest/evidence and every child proof. They now validate the execution binding against that freshly authenticated input instead of immediately reading the entire tree again. The public execution-input reader preserves its fresh read and original pre-read receipt validation. There is no native cache or cross-observation proof reuse. Original ancestry, runtime binding, charge archives, independent outcome checks, descendant fences and deadlines remain required.

The final regression passes (18021, exit 0, 11.060s): each observation reads the child inputs 10 times each and the grandchild 94 times. Two observations sharing one context have identical counts. Removing the exact retained grandchild input reference is rejected on the next observation; restoring that reference succeeds with fresh equal read counts. The 100-read budget describes this small synthetic fixture, not maximum-depth/fan-out performance or real financial admission. Related outcome/acceptance checks pass 32 top-level tests and 163 subtests in 248.057s. The real worker-output wire check is skipped only in that focused invocation and passes in the full run. `make lint-fix` passes with zero issues; its sole additional source correction modernizes the new test loop.

Required full workflow: `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-count=1 -v' make test UNIT_GO_TEST_TIMEOUT=1200s` exits 2 (56893). It passes 46 packages, 2,304 top-level tests and 4,030 subtests; Stage takes 520.451s and the new regression passes. Controller times out at 1,210.823s with TestControllers running 7m14s. No assertion failure is observed. The current inventory has exactly 279 ordinary tests after that suite; their scoped completion passes 279 tests / 233 subtests in 4.558s (69093). The isolated suite passes 405/453 specs, zero failures and 48 short-mode skips in 471.397s / package 474.109s (86122). Retained full-plus-scoped pass records total 2,584 top-level / 4,263 subtests. Missing coverage is complete; the combined timing failure and normal 360-second workflow remain unqualified. Repository timeouts are unchanged and no aggregate suite speed improvement is claimed.

The timed-out full run leaves a uniquely matched envtest pair: exact repository binaries, suite start time and paired loopback etcd port establish ownership, although the original parent was not captured. Its etcd exits after SIGTERM; the apiserver needs SIGKILL after a prolonged wait. Older/unmatched processes and data directories are untouched. The isolated suite's parent and both envtest children are captured while alive and exit normally.

Read-only retained-root profiles succeed with current readers: immutable API/local Git 2.944134148s; live API/local Git 4.628530861s; diagnostic accounting 9.76315337s. Root-subject API counts remain 201 Gets and 24 Lists. Accounting uses an empty private store, fixed diagnostic clock and no-op authority callback, so it does not establish financial authority or live admission. These are individual observations, not a runtime latency guarantee or conclusive whole-runtime cause.

HEAD remains `cf773f385afe5e05bf0f27724937d89cfba806bf` plus the preserved worktree. Four Go inputs change; all 1,458 input hashes remain exact through generation, formatting, tests and builds. Manifest SHA-256 is `8f42851073918eb11c9bee498a44c309715418080fe29bcf52133440e3e12ea7`. The [bounded component evidence](evidence/stage-native-read-boundaries.json) contains hashes, counts and limitations. Raw source, Git, Pods, logs and profiles stay private in `/tmp/tide-native-validation-20261003`; the earlier bulk-publication approval remains unanswered. Fresh root/Project runtime qualification, remaining A01–A19, adoption/release and F-93 remain open. Production gates remain disabled and the complete goal stays active.

## 2026-10-03 — Reobserve nested runtime after the native-read correction

Classification: fresh current-reader descendant qualification and retained original root admission failure. The same twelve-minute per-Stage verification policy and derived 480-second worker cap are retained. This is not a twelve-minute deadline for the entire fixture, a complete A01, or root/Project acceptance.

Current canonical manager, dashboard, CLI and private profiler builds pass against the same 1,458-input snapshot. Before rollout, identical canonical/development manager hashes expose a private build-harness defect: `/tmp` Go overlay paths do not match macOS's physical `/private/tmp` source paths. Correcting all six physical overlay paths produces a distinct development binary. The initial unapplied-overlay image is never deployed. Corrected manager binary SHA-256 is `8ac3b82842ce2ffb5d3abf6f9f4c4d7eb0afef3ef99c808bc373f5537adb781f`; actual manager image ID is `sha256:4d423f09df608d2c79fe076627f133a07581df06d4ca89334bf329ecd5ee6914`. Dashboard image ID is `sha256:6d5e3ad9c6fe8f7bd9f0faeb73ba9a399f8b6d64ac5ee95caec4119d5d4973e0`. These are observed image IDs, not asserted registry manifest digests. Images load and dedicated Kind rollouts pass. The private verifier-image override preserves both retained nested Project UIDs. All 66 worker Python/Docker runtime inputs are unchanged; the original qualified nested worker digest is reused. Canonical production gates remain disabled.

The current CLI creates Project `stage-nested-native-read-1791069350`, UID `d0907e12-93cd-42a7-ad51-7103116684ba`, at `2026-10-03T23:21:52Z`. Root Stage UID is `6ac6526c-fec1-4c5e-b70b-d5492bc94c68`; first/second Stage UIDs are `25406120-e357-42eb-9ce4-a396acf6b7fd` and `96e95f91-eae6-43bb-98b9-48a9c3c514f7`, with grandchild `d26d284f-b654-4a30-b3d7-d18290db74ec`. Both Tasks and all three descendant Stages reach native accepted completion through real Jobs. Eleven original executions settle exactly eleven cents / 220 tokens with zero unknown costs or pending usage. The collector authenticates 53 native references, all original settlements, descendant acceptance/loop proofs, exact Job/Pod success and both final checked files. Final Task checked commit is `89f6992f71614eef985212d4d92f6755f3b20296`.

First Stage acceptance transitions at `23:32:22Z`; the dependent second Task requests execution at `23:32:26Z`. Across 110 retained captures containing that dependent before prerequisite acceptance, it has no execution intent or reservation. Its version-3 native input pins first Stage acceptance commit `97a0deac62f8e640a0506508a4d74876aeb1f43a`, SHA-256 `7150bad58ffdde870a01357c35a68bdf651ed307425695792891bbec4dc7959f`, and checked/base commit `00e712fe303f7b8da7e41957c6fd18a732f62001`. This proves the accepted Stage prerequisite in this run; overlapping sibling planners do not qualify independent executor concurrency or planning prerequisites.

The root's independent outcome `tide-stage-outcome-4837dc965b0820c4c3f50afbd38e57a627594bdb` retains original request time `23:39:22Z`. Its input is first observed 52.523786 seconds later and its exact blob hash/caps are independently read through the read-only observer. Root reservation occurs at `23:41:40Z` (+138s). At `23:42:27Z` (+185s), dispatch reports `verification loop remaining duration cannot contain original worker and Job grace`. A 720-second original loop containing a 480-second worker plus 60-second grace leaves an admission cutoff at +180s. No root Job, creation intent, binding UID, output or charge exists. Its ten-cent reservation remains conservative. The current CLI rejects the Project after capturing the hold, preserving its clocks, input and settled receipts. The measured native-read correction does not suffice to qualify complete root admission; preparation/admission/binding remain the next bounded critical-path investigation. No deadline or worker cap is extended and no new root attempt is substituted.

Actual Chrome 154 uses the current Kind dashboard without interception. All six default panes show eleven dispatches, the accepted descendants and the unaccepted root. Budget reports $0.11 settled, $0.10 reserved, $2.00 explicit cap and $1.79 headroom. Root artifacts expose its planner proposal/manifest/output and outcome input without a native root acceptance. A 390-pixel viewport has no horizontal overflow; the Budget tab is visually inspected. The reused mobile harness initially references the prior case's UID and fails before observation; correcting that identifier passes. Exact second-Stage outcome Job `68ce4df6-2fda-4932-8304-f0bd9bb16b02` / Pod `2bcf44ec-ffe1-4cc7-8aaa-03f8e6ffeedd` binds its ended zero-line agent stream and one-line checkout stream. Direct logs independently confirm those counts. No HTTP failure or browser exception is observed; screenshots are inspected. These observations qualify truthful presentation of this partial runtime, not the complete workbench matrix.

The partial native collector exits zero (26402); browser, exact log binding and mobile recheck exit zero (89996, 24013, 52166). The captured observer is stopped only after hold/reject capture, with exact script/PGID verification; its interruption is not an acceptance pass. All 13 retained Projects keep their original accounting fields. The prior nested case's exact 58 total references (53 native) match its retained baseline. All 1,458 source hashes remain unchanged after qualification; manifest SHA-256 remains `8f42851073918eb11c9bee498a44c309715418080fe29bcf52133440e3e12ea7`. Component checks, completed scoped coverage and unchanged combined/default timing failures are recorded in the preceding entry.

The [bounded fresh-runtime summary](evidence/stage-native-read-runtime-partial.json) contains whitelisted identities, hashes, transitions, caps, costs and limitations. Raw source, native Git, arguments, termination envelopes, logs, browser data and profiles stay private in `/tmp/tide-native-validation-20261003`. The earlier bulk-publication approval remains unanswered. Root/Project readiness, complete current-source A01, independent A02 execution concurrency, remaining A03–A19, repair/rescope/fault recovery, adoption/coexistence/rollback/release and F-93 remain open. Production gates remain disabled and the complete adoption goal stays active.

Follow-up diagnostic: a separate private source copy measures already-prepared outcome dispatch using the existing component fixture, Fake API and synthetic Job transport. Baseline passes (42816, test 7.94s / package 10.218s), reading 13,622 encoded Git objects and the own outcome input 115 times before one synthetic Job starts. A private-only prototype skips repeat preparation after the diagnostic has already fully prepared the input and retained loop; it passes (45244, 6.89s / 9.642s), reading 12,248 objects and that input 113 times. The modest reduction does not demonstrate a sufficient root fix. The prototype intentionally does not handle unprepared/missing-loop recovery and is not applied to canonical dispatch. Fresh admission checks remain in the diagnostic. Its source baseline is restored; count test, both source variants and results remain private in `/tmp/tide-outcome-admission-boundaries-20261003`. Reassessment turns to repeated loop/accounting input authentication while preserving original authority and fresh provenance at each boundary. No root attempt or timeout is restarted from this observation.


## 2026-10-03 — Fence native proof reuse inside independent observations

Classification: component protocol correction; final full-workflow and real runtime qualification remain open. The preceding real nested root still held its original twelve-minute deadline after three descendants and two Tasks accepted. A new private diagnostic follows complete preparation through dispatch and observes 13,622 original storer calls, including 115 reads of the Stage's own input. Skipping repeat preparation reduces those counts only to 12,248/113, so that incomplete recovery shortcut is discarded. Stack grouping identifies repeated historical proof traversals in subject, verification-loop and financial reads.

One synchronous read-only native observation now shares bounded object bytes, reference metadata and validated historical inputs. Reuse requires the exact owner/artifact, receipt-observation identity and both recursion paths. Returned inputs decode into detached values. Cancellation is checked before a memo hit. Independent financial reads start their own observations on each side of the authority callback, including when handed an existing buffered view. Successful observations reread every buffered object's bytes through an uncached filesystem storer, then compare both the original and filesystem reference catalogs. Buffers are discarded at the boundary; oversized inventories/objects use the original unbuffered path. Current API observations, policy gates, clocks, reservations and authority callbacks retain their own checks.

Behavioral negatives distinguish five defects before their corrections. The tightened canonical traversal regression fails at 10/10/94 original input-storer calls in both same-context observations. The first private memo prototype bypasses cyclic/deep paths and a separate conflicting receipt inventory. A nested financial read initially grants coverage after its native archive is deleted during the authority callback. A cancelled nested memo hit initially returns an input. Finally, an instrumentation wrapper initially conceals a deleted reference from an independent read. Every intended RED exits 1. The final focused canonical run exits zero: 13 top-level tests and 15 subtests in Stage/budget packages (94.264s/10.637s). Deletion, moved/added references, same-hash object tampering, escaped views, cancellation, detached values, bounds and authority-source changes are covered. The traversal counter measures calls through the original storer; it excludes the separate uncached final authentication pass and is not a total-I/O claim.

A controlled private diagnostic uses the retained third nested Git tree with the same scope-only fixture API reader in both variants. Root-subject time changes from 2.718361183s to 1.01254729s; accounting changes from 7.44922529s to 2.725218551s. Root API calls remain 201 Gets/24 Lists; accounting remains 26 Gets/10 Lists. The accounting clock is fixed at original request plus one second, its reservation store is empty and its authority callback is synthetic. These are single diagnostics, preceding the final extra filesystem reference fence; they establish neither financial authority nor a runtime deadline guarantee. Earlier commentary compared live accounting against a fixture reader; this controlled pair supersedes that comparison.

The first source-frozen repository workflow uses `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-count=1 -v' make test`, with the unchanged default 360s timeout. It exits 2 after 460.849893s: 45 packages pass, with 2,049 top-level/2,702 subtest pass records and no assertion failure. Controller times out in `TestStageOutcomeCompletionWriteCuts`; Stage times out in `TestReadOutcomeSubjectHoldsMissingOrConflictingEvidence`. All new native guards, the financial-boundary regression and the traversal regression execute and pass before those aggregate timeouts. All 1,460 manifest inputs remain exact. The manifest SHA-256 is `a369627e42621b95369488d9c2e062ba44b0a00476e05635c5c7405e40ca8bf3`.

That revision's inventory identifies 389 uncompleted ordinary controller tests and 153 Stage tests. An exact-name diagnostic with `-short -count=1 -v -timeout 1200s` exits zero: all 542 selected tests and 1,575 subtests pass, with controller/Stage durations 704.500s/358.918s. Together with the failed normal run, that source revision covers 843 ordinary controller tests and 271 Stage tests. The separate `TestControllers` Ginkgo suite remains pending. These broad results predate the final extra filesystem reference fence; final lint/full-workflow checks are still being completed. No repository timeout is raised and no aggregate timing pass is claimed.

The full workflow's four API/etcd children are captured with direct ancestry while alive (41970, 42004, 42083, 42127); all exit normally. No manual server cleanup or unowned process termination is needed. Kind remains on the preceding image. Its node has 1.1 GB free; read-only Docker inspection reports 163.1 MB reclaimable build cache. Images, containers, volumes, old attempts and native evidence remain intact. Six private development overlays are prepared against physical snapshot paths, preserving the preceding worker Project UID; no new binary/image is built or deployed yet.

The bounded [native observation summary](evidence/stage-native-observation-boundaries.json) records hashes, commands, executed counts, controlled diagnostic limits and pending checks. Raw logs, source snapshots, native repositories and runtime data remain private under `/tmp/tide-outcome-admission-boundaries-20261003`. The earlier bulk-publication packet remains unpublished. Fresh root/Project acceptance, executor concurrency, remaining delivery steps/A01–A19, default aggregate timing and F-93 remain open. The full adoption goal stays active.

The final reference-fence revision passes `make lint-fix` with zero issues. Its 1,460-input manifest is `4bd2b100f4a27eab89a84318a7da97695f43ec1cee211d0206f390873bc0556d`; only the native helper and its test differ from the first frozen revision. The required normal-timeout `make test` is rerun and exits 2 after 460.647760s: 45 packages pass, with 2,041 top-level/2,681 subtest pass records and no assertion failure. Controller times out in completion settlement write cuts; Stage times out in replacement-versus-exact-archive settlement fencing. The new wrapped-reference regression executes and passes. Every manifest input remains unchanged through the workflow. Its four captured API/etcd children (55684, 55737, 55765, 55774) all exit normally.

The final-source isolated controller Ginkgo command uses the repository's 1.36.2 assets and a 1,200s diagnostic timeout. It exits zero: 405/453 specs pass, zero fail and 48 short-mode skips; suite/package/wrapper times are 461.559s/463.876s/479.763300s. The parent, test child and API/etcd processes (61621, 61659, 61662, 61670) have captured ancestry and all exit normally. Exact uncompleted ordinary-test selection on this final source is 389 controller and 162 Stage tests; that diagnostic is now running. The default combined workflow remains unqualified. No development image has been built or deployed and no old runtime clock, cap, reservation, charge or native reference is changed.

The final-source remainder diagnostic exits zero: all 551 selected tests and 1,596 subtests pass (389 controller/162 Stage; 762.923s/425.166s). Across the normal run, exact-name remainder and separate Ginkgo command, all 844 controller and 272 Stage top-level tests are covered; 2,593 top-level and 4,277 subtest pass records are recorded. This scoped completion does not qualify the unchanged normal combined timeout. All owned test processes exit normally and all 1,460 frozen inputs remain exact. The real worker wire round-trip test passes with the retained Python output fixture.

Seven serial final build/profile commands exit zero. Canonical Linux manager SHA-256 is `294835f503ebe07cd8260b1c6398b5ab6cbb9667248cd67edc681e12e1a5cdd4`; the six-overlay development manager differs at `1235dbeb44390fe7ec54016cadeca6b8cbfc627c87d48508e2d868d73394a270`; dashboard is `50dfc9d039ae420f8dfe2e2cd93e9d0e2b4e42ce4ec3e9a550adb20a6cd72699`. Final retained-tree diagnostic times are 1.011325963s for root subject and 2.422708146s for accounting, with unchanged API counts and the same synthetic-authority limitations. Only unused Docker build cache is pruned (163.1 MB); the isolated node reports 1.2 GB available. New runtime images and a fresh original-policy case are next; production gates and the full goal remain open.

The two development images build and load into the dedicated Kind cluster with exit zero. Manager image is `sha256:e7523d6f27deaf715d1096051274a28e1b25a37e6968c0c4d56d77c694a2b413`; dashboard is `sha256:a3ef16a7b0f41ea4c039851bd8f85a93b61c17b558b01015eb86913f993aa2b2`. Both rollout commands and the new UID scope rollout exit zero. All fourteen retained Project snapshots and native-reference hashes are captured privately before rollout. The fresh CLI-created Project is `stage-nested-fenced-read-1791083287`, UID `fa78a686-ee1a-4ecf-b522-089b246fac81`, created `2026-10-04T03:09:38Z`. Its original twelve-minute loop, 480-second worker plus 60-second grace, 20-cent verification budget and 200-cent Project cap are unchanged. All seventy worker-directory inputs match the retained image source; the worker digest is reused. Owned observer PID/PGID 67976 starts before scoped rollout completes.

Initial Chrome 154 inspection reaches all six live default panes, matching the new root identity, with one planner dispatch and no browser exceptions or HTTP failures. The 390×844 viewport has no document overflow. Initial root artifacts are correctly absent; these startup observations establish neither acceptance nor final budget/log qualification. The new workflow remains in progress.

Both Tasks complete their separate executor/check paths; spend reaches ten cents. The dependent input is version 3 and authenticates its exact prerequisite Stage acceptance SHA-256, accepted integrated commit and Git base containing `first.txt`. Four completed qualification browser contexts are still polling port 8106; their exact target/context identities are matched to saved private records and only those contexts are disposed. The current context and unrelated tabs remain. This environment cleanup occurs before root admission and prevents attributing the whole fresh run solely to the Go correction. No runtime attempts, clocks, accounting, native references or policy caps change.

The fresh run does not reach root acceptance. Its root request is `2026-10-04T03:31:09Z`, attempt `tide-stage-outcome-85937946f73d9a8004e159b3f76fc004419b3599`. Original reservation is recorded after 75s; the suspended Job (`6701a00c-554b-498b-bbe4-5b4027ddf384`) is created after 122s. Binding returns `endpoint Job changed or is no longer active`; its actual status contains the Job controller's suspension condition. The next admission observation is held because the remaining original duration cannot contain the original 480-second worker and 60-second grace. No root Job UID is bound, no Pod starts, and no output, root charge or acceptance exists. Original clocks, caps and evidence are retained. A supported CLI reject exits zero after capture, and only the proven-owned observer is interrupted and confirmed absent.

The partial native collector exits zero: eleven exact completed receipts/charges, two accepted Tasks and three accepted child Stages, matching Job/Pod terminal evidence and fifty-three native references. Captured dependent readiness has no pre-acceptance admission violations. Actual Chrome shows twelve retained dispatch Jobs, all six panes, eleven cents settled, ten cents reserved, 179-cent explicit cap headroom, 220 tokens and zero unknown-cost dispatches. Four root artifact tabs expose its pinned input without claiming acceptance. Desktop/mobile and exact ended second-Stage outcome logs are inspected; actual Pod logs confirm zero agent lines and one checkout line. All fourteen retained Projects preserve the checked original accounting and native-reference hashes.

The [bounded runtime evidence](evidence/stage-native-observation-runtime-partial.json) records scalar identities, checks, timing and limitations. The suspended-Job version race is reproduced in a private binder test and through complete original-Lease outcome dispatch; both positives fail with the observed endpoint error against the unchanged binder. Mutation, current hold and deadline negatives remain closed. A bounded status-only reobservation candidate is under validation; no further canonical Go change or new image is deployed yet. Raw runtime/source/Git/browser artifacts remain private, production gates remain disabled, and the complete adoption goal remains active.

### 2026-10-04 — Recheck a suspended Job after its controller status write

The root's observed endpoint fence failure is reproduced against the unchanged binder through both generic binding and complete original-Lease outcome dispatch. The fixture explicitly publishes and reads back the Job status subresource; ordinary updates discard Job status. The canonical binder now permits one fresh observation after a failed initial check when only resourceVersion, managedFields and status differ. It compares every other object field, rejects terminal/deleting Jobs, and repeats the complete original authority callback. Endpoint fences, subsequent Job/Project version fences, activation preconditions, original credentials, worker caps and loop deadline remain enforced. Lost write responses still escape and this recheck neither creates nor activates a Job by itself.

`make lint-fix` exits zero with zero issues. The canonical focused command exits zero: twenty top-level tests/seventy-four subtests, package 253.594s. Coverage includes lost responses, missing/replaced Jobs, unsafe creation, activation/deletion fences, exact transport, worker/financial gates and original loop exhaustion. The new full-dispatch positive binds and activates the same Job/token; current hold and late-clock negatives remain suspended and unbound. The source is frozen at 1,461 inputs, manifest `2f2ca41642c50e5cc6ce17740253a8afebbf9558117043870616825a2d998c8d`, with exactly three changed Go files. The [bounded correction evidence](evidence/stage-job-status-recheck.json) records checks and hashes. Required normal full tests are next; no corrected runtime image is built or deployed yet. The held case remains unqualified, production gates remain disabled, and the complete adoption goal stays active.

The required unchanged-timeout full workflow exits 2 after 459.656651s: 45 packages pass, 2,049 top-level/2,711 subtest pass records and zero assertion failures. Controller and Stage exceed the default 360s timeout in completion write cuts and rescope/deletion recovery. All 1,461 frozen inputs remain exact and all four captured API/etcd children exit normally. Exact inventory identifies 391 uncompleted controller tests, including `TestControllers`; that scoped diagnostic is running with a 1,500s limit. The 343 Stage/budget/dispatch/API manifest inputs are unchanged from their preceding completed scoped coverage. These observations do not qualify the normal aggregate timeout or the corrected real runtime.

The exact-name controller remainder exits zero: all 391 selected top-level tests and 603 subtests pass, package 1133.138s. Ginkgo passes 405/453 specs with zero failures and 48 short-mode skips (442.288s). Together with the normal run, all 846 controller tests are covered. All captured descendants exit normally and all 1,461 source inputs remain exact. This diagnostic does not qualify the normal aggregate timeout. Fifteen retained Projects have private pre-rollout accounting and native-reference captures. Seventy worker inputs are unchanged; the original worker image will be reused. Corrected manager/dashboard/CLI builds and fresh original-policy runtime qualification are next.

Four serial binary builds and both image build/load/rollouts exit zero. Canonical/development manager hashes are `a1577727c82b3399dd38e9cff01d7d870891ae1de746d743f2dbfbf866904cb8`/`ebd8510ea6854881bdc0138d97053c8efc259999b0d1cc9b9ab0a5413555fe94`. Only unused Docker build cache is pruned (163.8 MB). New manager/dashboard image digests are `sha256:ce0571426a570572622f74f1bc183703e66f45b09c5b732a832adede14af6b78`/`sha256:f3cf1bc2a7c6f606b68db4b9cdd87b1d9324c05290be8052abf21ce22a7feefd`; actual Pod image IDs match. The deterministic inference Pod/source and retained worker digest are unchanged. Fresh CLI apply and UID scope rollout exit zero for `stage-nested-status-recheck-1791088968`, UID `303c5471-3dec-4326-91e4-8404d1faf9e8`, created `2026-10-04T04:43:11Z`. Its complete Project spec equals the preceding case. Owned observer PID/PGID 85102 starts before scoped rollout completes. Two retained suspended nested Jobs preserve their endpoint slots; this case can use the remaining slot and does not qualify sibling concurrency. Real root acceptance is pending; production gates and the complete adoption goal remain open.

The fresh corrected-image case fails before root outcome admission. The retained nested endpoint has two suspended old Jobs in its three slots. The second child planner records creation intent at `2026-10-04T04:45:18Z`; manager Create returns `inference endpoint capacity exhausted; dispatch held` at 04:45:21Z. Recovery settles its original ten-cent reservation as Unknown at 04:45:34Z, with no Job UID or observed Job. Three other planners and the first Task's executor/check settle one cent each; post-hold Project totals are fifteen cents/100 tokens and one unknown-cost dispatch. The expected native Unknown planner archive is absent; its attempted collector exits 1 and does not establish archive authentication. The API charge remains preserved. Initial actual Chrome shows all six panes, exact current root and 390-pixel document/viewport without exceptions or HTTP failures; desktop/mobile images are inspected. Supported CLI reject exits zero and only owned observer 85102 is interrupted and confirmed absent. No original cap, clock, charge, Job or native reference is removed. The [bounded capacity failure](evidence/stage-job-status-recheck-capacity-runtime.json) records this separate admission/recovery finding. Fresh isolated-endpoint root qualification is next; this case does not qualify root acceptance, capacity recovery or the full goal.

A separate immutable `fixture-nested-status` endpoint is appended with the same three-slot capacity, ten-cent reservation, destination, model, credentials and pricing; only name/revision change. Every existing registry profile is verified unchanged. The development-only manager overlay additionally retains the failed Project's verifier image identity; the 1,461-input canonical source and its test qualification remain unchanged. Manager image `sha256:d03ac83fa404283e762cd616e73c61495a02c835938be92252630b24adf2fc75` builds/loads/rolls out with exit zero. Before another Project is created, disk inspection reports zero available space. Broader unused build-cache cleanup frees only 21.54 MB. After reassessing storage, exact inactive manager/dashboard copies are evicted only from the dedicated Kind cache: all 27 Docker host artifacts are verified before and after, all namespace Pods and all running/exited CRI containers are excluded, and no container, volume, Job or native evidence is removed. All 27 operations exit zero; actual free space recovers to 3.0 GB. Rollback images can be reloaded by retained host tag. The second fresh Project has not yet been created; sixteen original accounting/native-reference captures will be verified before startup.

After cache recovery, all sixteen protected Project accounting fields and native-reference hashes are verified unchanged. Fresh isolated-endpoint CLI apply and scope rollout exit zero for `stage-nested-isolated-status-1791090250`, UID `994db631-d8a4-4fa3-ae6e-904021f0701a`, created `2026-10-04T05:04:13Z`. Its only Project spec difference from the held case is the distinct endpoint/verifier endpoint name. The original 720-second loop, 480-second worker, 60-second grace, 20-cent verification and 200-cent Project cap remain exact. Owned observer PID/PGID 86889 starts before scope rollout completes. Actual manager Pod UID `3a061a5f-a08d-4980-ac6f-8a1494e78b0b` runs the new isolated development image; dashboard and inference identities remain unchanged. Runtime/native/financial qualification is in progress; previous failures, missing Unknown planner archive, aggregate timeout, production gates and the full adoption goal remain open.

The isolated-endpoint run completes all four planners, the first Task's executor/check and independent grandchild/first Stage outcomes. First Stage acceptance is recorded at `2026-10-04T05:15:25Z`; dependent Task request is `05:15:29Z`. There are 106 observed pre-acceptance captures with that dependent present and no premature execution receipt or reservation. The dependent-input authenticator exits zero: input version 3, SHA-256 `bd1d0c255b868a03f23ff33d4046cdc1f3cb7db1a122ff015fbfd4bfbd44f1bc`, exact prerequisite acceptance SHA-256 `cc927b2aece79c4c0d468e206f92ea7db7b4c3a1e247dc487a5b5e02b66b7b2b`, and integrated/base commit `ca40090cf5a58d3cc05b7cacdf45551a48261a50` containing the accepted first file. Its executor completes; independent check, second Stage and root acceptance are still pending. Initial actual Chrome inspection uses the same proven-owned context, all six panes, 390-pixel document/viewport, zero failed HTTP responses/exceptions and correctly absent startup artifacts. Desktop/mobile images are visually inspected and initial captures retained before later inspections.


### 2026-10-04 — nested root acceptance and accepted-artifact read failure

The isolated-profile real Project `stage-nested-isolated-status-1791090250` (UID `994db631-d8a4-4fa3-ae6e-904021f0701a`) now has four accepted Stages and two accepted Tasks. The native collector exits zero: twelve completed executions, twelve matching original one-cent receipts and immutable settlement records, 240 tokens, no outstanding reservation, unknown charge or pending usage, and 57 retained native references. Required `first.txt` and `second.txt` bytes and authenticated accepted Stage prerequisite ancestry match. The root was requested at 05:24:09Z; its actual Job startTime is 05:27:05Z, four seconds before the unchanged original admission cutoff. Root acceptance transitions at 05:30:32Z before the original 05:36:09Z loop deadline. No attempt or deadline was reset. This run also used endpoint-profile isolation and reversible Kind image-cache recovery; it does not instrument the status-recheck branch or attribute the entire improvement to that correction.

The final workbench roster and budget endpoints return 200 with twelve dispatches and 12 cents / zero reserved / zero unknown / 240 tokens. The accepted root artifact endpoint returns 409 after 10.041089s, reporting “Project changed during Stage artifact read.” Authoritative Project resourceVersion remains `667859` before and after and status is identical. The owned browser reproduces the failed artifact response with six panes and no JavaScript exception. Its Evidence pane shows the accepted native condition while the deep artifact request fails; final workbench acceptance is therefore open. The endpoint reuses a ten-second context for deep native verification and its final Project fence, where any read error is classified as a version change. A private diagnostic will distinguish timeout from mutation before correction. Project `StageReady` also remains False / `StageRuntimeUnavailable` despite authenticated root acceptance; native completion projection remains open.

After root acceptance, all sixteen earlier retained Projects have identical accounting fields and native-reference hashes. All 1,461 qualification source inputs still match manifest SHA-256 `2f2ca41642c50e5cc6ce17740253a8afebbf9558117043870616825a2d998c8d`. Private raw records and browser packets remain private. Production gates remain disabled, the normal aggregate test timeout remains unresolved, and the complete adoption objective stays active.


### 2026-10-04 — distinguish artifact read failures and profile repeated receipt validation

The accepted-root artifact endpoint is reproduced in the owned browser and timed against unchanged authoritative Project resourceVersion `667859`: HTTP 409 after 10.041089s, with “Couldn’t fetch artifacts” beneath the accepted native conditions. Two RED regressions discriminate the correction: four final API read failures are classified as changes, and one artifact batch repeatedly reads original native objects up to sixteen times. Final read failures now return 503 while actual Project/member version changes retain 409. One independent bounded native observation spans acceptance verification and displayed artifact reads. Current API/UID/version fences, uncached final Git-object authentication, original/fresh reference checks, ten-second request deadline and all-or-nothing batches remain intact. Nine focused tests / twenty subtests pass in 5.376s. Lint exits zero with no issues. Source freeze: 1,461 inputs, SHA-256 `a0d49201ca637c7f4db8c943ff0b0da790f108218576eb75b77aa9b470375528`.

The required normal `TIDE_IMPORT_OUTCOME_OUTPUT=/tmp/tide-stage-outcome-output-20261002/worker-out.json GOFLAGS='-count=1 -v' make test` exits 2 after 439.511726s. Forty-five packages pass, with 2,050 top-level / 2,705 subtest pass records and no assertion failure. Dashboard API passes in 17.181s. Controller and Stage exceed the unchanged default 360s deadline in completion write cuts and changed-receipt/authority validation. All frozen inputs remain exact, and the four captured API/etcd processes exit normally. This remains an aggregate timing failure.

The dashboard binary builds with SHA-256 `e943b6ebb7a31375f805eaa9317080d4bde403b7a0a03124500d5ee8bd74a6be`; image `sha256:372094160dcd75173c247f3684e946270874252c0c5ba6fb795fdb550b25c32d` rotates to ready Pod UID `64c6c779-3862-452a-9f75-28a3955c213a`. The real browser roster and budget still pass, but the root artifact endpoint now returns the correctly classified 503. Availability remains unqualified; native byte buffering alone is insufficient. The manager and accepted attempts are unchanged.

Private dashboard overlays then record only read timings and CPU stacks. The owned browser target is blanked to isolate one request. The final diagnostic image is `sha256:b7579e609f20623d9f95f4227056d6d86318b595c2535769bb975ab41f509c32`, Pod UID `4c5e51a5-23c7-47bf-bd69-1a06575f65ac`. The isolated request returns 503 after 10.050325s: 205 Gets / 26 Lists take 0.976362s / 0.726166s. A 45,435-byte private CPU profile samples 4.82 seconds over ten seconds under the existing 500m CPU limit; `outcomeChildReusesJob` accounts for 2.44 cumulative CPU seconds through repeatedly authenticated descendant receipts. This is a bounded stack profile, with no Git payload. No end-of-request cgroup delta was captured. Automatic approval review rejected copying the full retained Git repository because history may contain sensitive data; no such copy occurred. The sanitized established fixtures suffice for component regression.

The focused shared correction reuses successful historical receipt validation only inside one synchronous independent native observation, keyed by namespace, Project/owner/attempt identity, receipt-inventory identity and both recursion paths. Every memo hit decodes detached data and replays the observed Stage/Task receipt inventory obligations. Combined input/receipt memos retain finite count and byte limits; exhausted capacity falls back to original validation. Current API, approval, policy, branch, clock and mutation checks retain their own authority boundaries. Exported independent native observations authenticate raw objects and both reference catalogs afresh and discard all memo state at completion.

The Stage/Task receipt traversal RED exits 1: repeated reads traverse 60 / 33 buffered objects. After correction, fresh observations still traverse 81 / 33 objects and repeated reads traverse zero. These counters include buffered hits and exclude the separate uncached boundary proof; they establish neither total I/O nor live timing. Fourteen native/nested tests / thirty-four subtests pass in 163.483s before adding the additional context/capacity tests. The added context/capacity and artifact checks pass: eleven tests / twenty-seven subtests, Stage 19.637s and API 5.979s. That selector matches no budget tests; its zero-match budget result provides no evidence. A subsequent explicit financial/acceptance run passes ten tests / fifty-five subtests, Stage 64.020s and budget 4.961s, including the independent financial-observation regression. A private mutation that removes recursion-path keys and receipt replay exits 1 with the intended cyclic-descendant, depth and changed-descendant receipt failures; cancellation and independent conflicting inventories still reject.

Final lint/full-workflow and corrected live endpoint/browser checks are pending for the shared receipt change. Project completion projection, the remaining runtime/CLI/browser matrix, adoption/coexistence/rollback/release, F-93 and aggregate timing disposition remain open. Production gates remain disabled and the full objective stays active. Bounded evidence is in `evidence/stage-artifact-native-observation.json`; raw profile, source overlays, browser and runtime packets stay private.

The shared receipt correction initially fails lint because the expanded Task reader exceeds the existing gocyclo threshold (32 > 30). Extracting the original full reader preserves its validated raw receipt bytes rather than reconstructing the archive. The final Task-contract/traversal checks pass in 12.238s; final `make lint-fix` exits 0 with zero issues. All 1,461 canonical and frozen source inputs match manifest `7304108150eaf034dbb96732dd9b8d759be4fcdf697b35a86b89006f262836cb` after lint. The unchanged-default normal test workflow has started; its result and the live endpoint remain pending.

The receipt-reuse normal `GOFLAGS="-count=1 -v" make test` exits 2 after 457.314s with its original 360s package deadline: 45 packages, 2,125 top-level tests and 2,967 subtests pass, with no reported assertion failures. Controller times out during `TestStageOutcomeCompletionWriteCuts/release_after=true`; Stage times out during `TestRootArtifactSurvivesReopenWithoutChangingWorkspace`. Dashboard API passes in 12.354s. All four captured API/etcd processes are naturally absent after exit, and all 1,461 canonical/frozen source inputs remain exact. Default-workflow timing remains unqualified; this result does not substitute for missing remainder or runtime checks. Private log SHA256: `c0f3faedc3fb2b7fba5b5309a39eced186b95a0352529b2134319ffecc06dd3f`.

The canonical receipt-reuse dashboard binary is `5190cec53cf710bc26807e7351a9071e11ffa5c2325f6e50ca266aecb17e4bb1`, image `sha256:7bae8cbe3441e8f363d44b2a3cf236bd57f01c412869ceb7ae183cb4a42d121a`, ready Pod UID `9ffc51aa-80dd-4b47-aa16-5262c98c4952`. Build/load/rollout exit 0; the manager remains unchanged. One isolated original-root request returns HTTP 200 with nine available Accepted artifacts in 9.355589s, within the unchanged ten-second deadline, and Project RV remains 667859 with identical status. The actual six-pane browser subsequently receives 503 on the rendered Evidence request. Although its script exits 0 and direct roster/budget/artifact requests return 200, it did not require rendered availability; no browser artifact qualification is claimed. A strict replacement now rejects missing rendered artifacts or any failed HTTP response. Twelve dispatches, 12 cents, zero reservations/unknown costs and 240 tokens remain visible; Chrome reports no exceptions and mobile width stays 390.

The observed residual amplification is reproduced by `TestNativeObservationOutcomeReadsShareReceiptInventory`: one historical output read allocates seven inventories and traverses 446 buffered objects; one settlement read allocates nine and traverses 866. Both independent observations repeat the counts. The valid regression exits 1 (one test, two subtests, 47.293s package); an earlier sandbox run failed only during shared Git permission setup and supplies no regression evidence. Keeping the derived receipt context throughout each complete output/settlement validator is under verification. No timeout, resource limit, API authority or financial boundary is relaxed.

A separate actual browser log check exits 0 against the canonical receipt-reuse dashboard: second-Stage outcome Job UID `0fde9d7b-7827-4b2e-854a-d69a9306b052`, Succeeded Pod UID `599f5537-cdc1-4350-8130-9f42f9e763ec`. Both rendered bindings match the original Pod and its owner Job. The subagent container actually emits zero bytes; the browser truthfully shows Ended / zero retained lines / No matching output. The worktree-checkout container emits one 234-byte line; its original line matches the timestamped rendered line exactly (original SHA256 `3d35385edd56db14540f300f385a154553d727c1b8d454983afacc8029dce8d1`). Both focused 1440px log screenshots were visually inspected. This verifies these two retained-container sources, not every supported role, live transitions, or the outstanding artifact pane.

The historical inventory correction passes the broader native/output/settlement/acceptance/financial-boundary/artifact selector: 63 top-level tests and 272 subtests, no assertion failures, Stage 394.448s / budget 4.831s / dashboard API 5.522s, diagnostic package deadline 600s. One output now uses one receipt inventory and 212 buffered-object traversals; one settlement uses one inventory and 216 traversals. Two independent observations repeat the exact corrected counts, with fresh boundary proof retained. Log SHA256 `84cf55f7fb3d430a63af45a7fede6590bb023352b2d9d9d246f17ea5a3250daa`. This larger diagnostic run does not qualify the original 360s normal workflow or the browser Evidence pane. Required final lint/normal-workflow and canonical isolated live checks remain pending.

Final `make lint-fix` for the historical context correction exits 0 with zero issues. All 1,461 canonical/frozen inputs match manifest `82e3b93b537e7eabfe622108ec275c3f482c12aa9b07a824fcd3beb5878d7090`. The normal unchanged-default test workflow is running against that source; its result and the strict actual browser Evidence check remain pending.

The context-corrected normal `GOFLAGS="-count=1 -v" make test` exits 2 after 456.961s with its unchanged 360s package deadline: 45 packages, 2,041 top-level tests and 2,666 subtests pass with no reported assertion failures. Controller times out in `TestStageOutcomeCompletionWriteCuts/clear_after=true`; Stage times out in `TestNestedOutcomeLimitsRepeatedNativeInputReads`. Dashboard API passes in 15.279s. All four captured API/etcd processes are naturally absent, and all 1,461 canonical/frozen source inputs remain exact. The diagnostic selector has already completed all 63 selected acceptance/accounting/artifact tests, but remaining complete-package coverage and default timing disposition are still required. Private normal log SHA256 `cfd11454bbef91120fbebdae223214eb1891d1552c52efd90b53f3e5628f2ee5`.

### 2026-10-04 — Authenticate original accepted nested artifacts in the actual browser

The canonical context-corrected dashboard builds/loads/rolls out with exit 0: binary `d9e6a4c0ed66686a06bd7bc2b50998670b44b4a2bc58cd9fc7015f9647088d3e`, image `sha256:43ce49d84b4caeeb01c834b5bf1c4479c651393b8eebf48b27759024e8f7a0f4`, ready Pod UID `79316cb3-2c1e-4d42-9394-60576facd897`. It has no diagnostic overlay; the manager remains `sha256:d03ac83fa404283e762cd616e73c61495a02c835938be92252630b24adf2fc75`. The original accepted root artifact request returns 200 / available / Accepted with nine files in 6.857745s under the unchanged ten-second deadline. Project RV 667859 and status are identical before/after.

The strict Chrome 154 check exits 0: roster/budget/artifact endpoints all return 200, twelve original dispatches and six default panes render, all nine artifact tabs become available, and the browser observes zero failed HTTP responses and zero exceptions. The 390×844 Budget tab renders 12 cents recorded / zero reserved / zero unknown dispatches / 240 tokens with no page overflow; the page width equals 390. Browser file selection verifies exact accepted bytes (`first.txt` 13 bytes, `second.txt` 14 bytes), original root source UID, attempt, SHA256 and checked commit `f8542b4c3c52feb6109507e6a55ba05150db3dd3`. Desktop panes, mobile Explorer/Budget, and both focused artifact-content screenshots were visually inspected. No API interception is used. Raw browser packets and images remain private.

All sixteen earlier Projects preserve their original accounting and native-reference hashes. The accepted nested run also preserves exact accounting and all 62 retained refs (57 are native TIDE refs), hash `ef7d6eea5fa093145caa7b8cda0f667212376b943302fe16049eeac37d8b93c8`. The artifact defect is qualified in this scoped runtime/browser case. Project `StageReady` still reports False / StageRuntimeUnavailable, despite authentic root acceptance. Complete package remainder coverage, aggregate timing disposition, Project projection and the remaining adoption/runtime/browser/rollback/release matrix remain open. Production gates remain disabled; the full goal remains active.

Exact-source Stage remainder qualification exits 0: 146 selected top-level tests and 917 subtests, Stage 259.085s / wrapper 273.164s, explicit diagnostic deadline 1500s. Together with the earlier normal and diagnostic runs on the identical source, all 276 discovered Stage top-level tests pass, with no top-level skips. All 1,461 source inputs still match. This package uses no captured API/etcd servers. Remainder log SHA256 `583fdcbe9983ffd6abd23ed83388250cdaa985093303d57eec54df92d67324ec`. Controller remainder qualification is now running; the default aggregate deadline remains unqualified.

### 2026-10-04 — Verify real-data workbench layout interactions

The owned Chrome 154 target uses the canonical context-corrected dashboard and the original accepted nested run, with twelve real dispatch rows. After inspecting the actual screen/hierarchy and layout controls, the browser check exits 0 for Default/Monitor/Debug/Review presets, keyboard column and row resize, actual pointer column drag, pane movement, hide/restore, focus/Escape, named save/restore/reload persistence, reset and corrupt-layout recovery. All three viewport screenshots are visually inspected: six visible default panes at 1440×960 and 1280×800, one selected pane at 390×844, page width equal to viewport throughout. No backend mutation or response interception occurs. The original local layout is restored and the exact temporary saved key is removed. This verifies layout behavior against real Stage data; delayed-response/reconnect, every accessibility behavior and the full acceptance matrix remain separate. Bounded evidence is in `evidence/stage-runtime-layout-browser.json`; screenshots and control packets remain private.

### 2026-10-04 — Verify real-data scope selection and keyboard navigation

The owned Chrome 154 check exits 0 after correcting two private browser-driver defects: incomplete CDP Enter input omitted the keypress/native button click, and a quoted selector produced a JavaScript syntax error. The event trace proves complete trusted Enter input activates the exact second Task UID; no product source was changed for those failures. The full check verifies one-click Task selection across unpinned panes, visible root Budget pinning, Back restoration of original root identity, tree ArrowRight/End/Enter and Home/parent navigation with a visible focus outline, keyboard selection of the exact prerequisite Stage, unpinning, original executor Job/Pod selection, reload preservation of its exact deep link, and all six named accessibility regions. The resulting screenshot is visually inspected. Source/image match the context-corrected dashboard, and backend data is neither mutated nor intercepted. Original layout and URL are restored. Bounded evidence is in `evidence/stage-runtime-selection-browser.json`; private packets and screenshots remain private.

A separate observed projection defect remains open: Execution waves display both accepted native Stage Tasks as Unknown / attempt 0, although the Explorer shows authentic Accepted states. This check does not establish execution-projection correctness, delayed-response/reconnect races, every accessibility behavior, or complete A13/A17 acceptance.

### 2026-10-04 — Complete exact-source controller remainder coverage

Controller remainder exits 0: 391 remaining top-level tests, 603 subtests, package 1178.717s / wrapper 1202.819s under the explicit diagnostic 1500s deadline. Ginkgo executes 405 of 453 specs in 468.577s, with 405 passed, 0 failed and 48 skipped. Together with 455 earlier passes on the identical `82e3b93b537e7eabfe622108ec275c3f482c12aa9b07a824fcd3beb5878d7090` source, all 846 discovered controller top-level tests pass, with no top-level skips. All 1,461 canonical/frozen source inputs still match. Both captured owned API/etcd servers exit naturally. Log SHA256 `55849a3027d731a02499fa877543dde997a0157d8a90200f1b555b583a1a4f84`. This completes package coverage for the artifact correction, not qualification of the normal default aggregate timeout or the remaining adoption requirements.

### 2026-10-04 — Correct Project observation of accepted native roots

The actual accepted nested run still reports Project False / StageRuntimeUnavailable. A component regression reproduces that condition with original retained accepted children, synthetic root outcome, dispatch disabled and original Job deleted: exit 1, one assertion failure, controller 19.745s. The focused correction adds an independent native Project observer: authoritative bounded inventory, original authored default-root manifest and complete UID seal, current graph/containing admission, every root’s authenticated independent outcome and original settlement/loop, final API versions and uncached Git proof. Ready conditions and empty or surviving child inventories cannot substitute for that evidence. No new Project receipt, admission, Job, reservation or charge is written. Project condition publication uses its original Lease plus optimistic Project version fencing, after existing pending-usage recovery; observation continues when dispatch is disabled. Nested Stage and native Task watches map to the exact Project incarnation. Dashboard Project state recognizes only current explicit acceptance; artifact reads authenticate it before publishing any accepted state. Root proposal files retain their original owner/provenance.

The original positive regression now exits 0 (controller 19.061s). Native observer checks exit 0: two top-level tests and seven subtests, Stage 141.578s, covering forged Ready, repeated fresh reads, missing/restored original acceptance, missing root, changed UID/key/policy/child, pending accounting and missing charge. Controller/API regression selection exits 0: 23 top-level tests and 34 subtests, controller 75.700s / API 8.506s; both Project condition write interruptions recover unchanged accounting and admission, changed child evidence clears stale Project success while retaining historical acceptance, exact Project incarnation mapping rejects replacements, and forged Project acceptance yields no artifact bytes. This is component evidence; lint/normal workflow, rebuilt manager/dashboard and actual Project/browser observation are still pending. Bounded evidence is in `evidence/stage-project-native-acceptance.json`. Production gates remain disabled and the full adoption goal remains open.

The required first Project-correction `make lint-fix` exits 2 with two diagnostics: duplicate StageRuntimeUnavailable literal (`goconst`) and artifact-batch cyclomatic complexity 31 above the configured 30 ceiling (`gocyclo`). A named reason constant preserves the exact condition string; a focused Project artifact-state helper retains the same native proof/error path while keeping the batch within its complexity limit. Lint is rerunning. Before any new rollout, all seventeen retained Projects are captured with complete budget state, Project-spec hashes and original reference hashes. The six existing private development overlay base files are byte-identical to canonical source; no new override or qualification bypass is introduced.

Project correction final `make lint-fix` exits 0 with zero issues; the normal `make test` workflow is running without a deadline override. Meanwhile, a separate owned-browser check on the already qualified `82e3...` / `43ce...` dashboard exits 0: original exact second-Stage outcome checkout Job/Pod UID, identical retained one-line output at Ended, explicit pause, search, reconnect resetting pause and reloading the same ended source, reduced-motion media/rules, and no assertive unbounded line announcements. An actual unsupported-container request produces Source error for its exact identity with prior lines cleared; switching to another retained Project removes the old Pod binding and error. The resulting switched-Project screenshot is visually inspected. No backend writes or response interception occur; layout, URL and motion emulation are restored. This qualifies the stated ended-source case, not an advancing stream, delayed-response races or all A14/A17 behavior. Bounded evidence is in `evidence/stage-runtime-ended-stream-browser.json`.

Final Project-correction snapshot contains 1,465 source inputs, manifest SHA256 `06818d96dd59f3ca5d41a93a8f3557a6d21a7414f2592431d554e68fc28d5737`. Normal `make test` exits 2 after 460.114s: 45 packages, 2,046 top-level tests and 2,673 subtests pass, with zero assertion failures. Both 360s package watchdogs fire inside native Git-fixture protocol cases: controller `TestStageOutcomeCompletionWriteCuts/output_after=true` and Stage `TestNestedOutcomeLimitsRepeatedNativeInputReads`. All three new Project controller regressions pass in this normal run (21.00s positive rollback/TTL observation, 42.81s condition-write cuts, 22.20s changed-child invalidation). All source and frozen-snapshot hashes remain exact; all four captured owned API/etcd servers exit naturally. Log SHA256 `3cc5d60a1d70a6f246038d4ca7b97839ebca75015a2cef00c257256c6b494840`. This confirms neither a green normal workflow nor the 300s CI gate. The recurring aggregate timeout requires separate unit/heavy tier disposition; no deadline or CI relaxation has been made. Final focused native/controller/API checks are running with an explicit diagnostic 600s deadline before the scoped development build.

Final-source focused native/controller/API run exits 0: 46 top-level tests and 95 subtests, no skips or assertion failures. Stage 339.163s, controller 250.703s, API 10.257s, explicit diagnostic deadline 600s. All 1,465 canonical/frozen inputs still match. Final focused log SHA256 `0ad582fabe75f20486edbb5b1e6b01a194f541293ac13aabf8726f84fb4c0d7b`. Canonical manager/dashboard/CLI plus the existing six-overlay development manager are now building from that snapshot. No normal deadline or production gate is changed. Live Project acceptance and actual workbench projection remain pending.


### 2026-10-04 — Qualify native Project acceptance on the original live run

All four canonical/development builds and both image builds/Kind loads exit 0 from the exact 1,465-input `06818d96dd59f3ca5d41a93a8f3557a6d21a7414f2592431d554e68fc28d5737` snapshot. The development manager retains exactly the six existing private overlays; the dashboard is canonical. Manager image `sha256:7464bf7223d731713876423f306a249ed8bf9956999e1977ca610c71fe3962c7`, ready Pod UID `c5d02e5b-20df-487c-b0b8-61c3281729ab`; dashboard image `sha256:937cc8946f6ba100ef78757a6e60503e341c52168bc127000c7a74c801235063`, ready Pod UID `6a243722-aa2c-4672-a5c9-6cdafe256122`. Both isolated rollouts exit 0. After 21.171s the original Project UID `994db631-d8a4-4fa3-ae6e-904021f0701a` publishes current-generation StageReady=True / StageProjectAccepted at 08:50:50Z. Its legacy phase remains empty. This observes the original accepted root, not a new attempt or renewed deadline.

The exact before/after comparison passes for all seventeen Projects: whole budget state, specification hashes, reference counts and reference hashes are identical. Total retained recorded cost remains 148 cents; the accepted Project keeps 12 cents / 240 tokens / zero reserved / zero unknown, twelve original dispatches and all 62 references (SHA256 `ef7d6eea5fa093145caa7b8cda0f667212376b943302fe16049eeac37d8b93c8`). No additional charge or accepted effect is generated by Project observation.

Actual Chrome 154 qualification exits 0: scopes, budgets, dispatches, Project inspector and authenticated Project artifacts return HTTP 200; Project artifact read takes 4.683484s under the unchanged ten-second bound. Explorer shows Project Accepted and six useful default panes. Project Evidence shows Native Accepted, current StageReady=True and one original root proposal; the original Stage retains nine authenticated tabs. The 390px viewport has no page overflow. All three screenshots are visually inspected; zero failed HTTP responses and zero exceptions are observed, with no response interception or backend writes. An earlier private driver asserted the wrong artifact DTO field (state rather than scopeState); its correction requires no product change. Original layout and URL are restored.

This qualifies the native Project projection for the original four-Stage/two-Task nested run. It does not establish direct two-Task A01, concurrent sibling execution, every fault/recovery case or a passing normal timing gate. Production gates remain disabled and the full adoption goal remains active. Durable bounded evidence is in `evidence/stage-project-native-acceptance.json`; original source overlays, runtime packets, logs and browser captures remain private.


### 2026-10-04 — Start direct two-Task A01 runtime qualification

Current canonical CLI creates `stage-a01-direct-two-1791104839`, Project UID `5f39d98a-d218-44f2-9423-0403b70d7931`, at 09:07:22Z with exit 0. The tested 1,465-input `06818d96...` source is unchanged. The six existing private development overlays are retained; exactly two append the previous accepted Project UID to their development scope so switching the environment UID cannot change its runtime identity. New development manager binary SHA256 `b6b9d2925b2be83dfea276e80fdc4a08bd88cbadf437b7cb8984d1d7be794fa3`, image `sha256:bdc8c5dfac708777b3454e1e03f21f49d7fa4d2365ff1fccf075e00477fa4c0b`; build/load and both isolated rollouts exit 0. Canonical dashboard stays unchanged.

The new `fixture-two-project-accepted` endpoint is an exact policy copy of fixture-two, except name/revision and recomputed digest: three slots and ten-cent reserve estimate remain. All four older profiles are byte-preserved. The actual served two-Task emission AST matches repository fixture code; retained server-file SHA256 is `ae17930d10857a1b8a009f71cfb1b8e674a1097863a4c5aa3d79722ac1fb58a0`. Root approval, integration, 12-minute verification, 20-cent verification budget, zero repairs and 200-cent Project cap remain unchanged. The original seventeen Project accounting/spec/ref snapshots are captured before rollout.

An owned two-second observer captures original Jobs/Pods and terminal logs before TTL. Init and clone complete; one root Stage is admitted and its planner settles one cent, creating exactly two direct Tasks. First execution is requested while the dependent Task has no intent. No final runtime/browser acceptance is claimed yet. Preparation evidence is in `evidence/stage-a01-direct-two-task.json`; raw records and configuration remain private.


### 2026-10-04 — Qualify A01 direct two-Task acceptance and original accounting

The fresh one-Stage run completes both direct Tasks, independent Task checks, integration and the Stage's own independent outcome under its original Project/attempt identities. First Task accepts at 09:11:36Z; second requests execution at 09:11:38Z, a two-second delay. Across 260 observations, 62 before first acceptance contain no dependent intent/receipt/Job (and therefore no durable execution reservation); 30 occur after first executor completion while its acceptance is still pending. Native input binds the original Task acceptance SHA256 and integrated prerequisite commit, which is an ancestor of the second base. Both committed files pass exact content checks. Root Stage accepts at 09:16:07Z, Project at 09:16:08Z; legacy phase remains unused. Namespace inventory contains zero Milestone/Phase/Plan containers.

Native collector exits 0: three scopes, six original completed/settled executions and six matching original charge archives, six captured Job Complete/Succeeded outcomes and six Succeeded Pods, 27 native refs. Project total is exactly six cents and 120 tokens, no pending usage; actual browser budget is zero reserved / zero unknown. Final checked commit is `093630e0b929e3e98b7dd04b2694909628517aaa`. All seventeen earlier Projects preserve whole accounting, specification hashes and Git reference hashes; no historical attempt is reopened or refunded. Earlier collector assumptions used a Stage receipt field on a Task record and assumed empty child objects carried status; these private schema corrections change no product or original evidence.

Chrome 154 checks exit 0 against the canonical `937cc894...` dashboard: Project scopes/inspection/artifacts, budgets, six dispatches and root artifacts all return HTTP 200. Project artifacts take 1.898s in the first accepted browser check. Accepted Project/Stage/Tasks and six desktop panes are visible; 390px mobile has no overflow. Both focused file-content screenshots are visually inspected, with exact bytes and original root UID, attempt, hash and commit. Actual original outcome Job UID `73eadb26-e0d8-4290-b9a2-61bea20233fd`, Pod UID `4c6a8b14-64be-4d5c-a6f6-661a4bb8ced9`: one original 265-byte checkout init-container line matches rendered Ended output; original subagent stdout is zero bytes and renders Ended / zero retained lines. Its screenshot is visually inspected. Init-container logs were retrieved from the exact retained original Pod because the observer originally captured regular containers only; a private driver now verifies Job UID through the actual immutable deep link, rather than assuming it is printed in the Logs pane. Both source and owner identities are fenced. No response interception or backend mutation occurs.

A01's required direct execution behavior is PASS in this scoped development run. Exact source/image/UID/attempt/charge/artifact/transition/browser metadata is retained in `evidence/stage-a01-direct-two-task.json`; raw logs, configuration and packets stay private. This does not qualify A02 concurrency, every role's advancing stream, remaining recovery/import/rollback/release cases, default timing or production deployment. The native Execution UI defect is separately reproduced in the actual screen and endpoint, and by a failing API regression; its focused correction is under verification. Production gates remain disabled and the full goal remains active.


### 2026-10-04 — Correct native execution-wave observation

Actual original nested-run Workflow endpoint returns HTTP 200 with two blank Task states, attempt zero, both in wave zero and zero edges. The fitted 1440px screenshot is visually inspected: both nodes say Unknown / attempt 0, while the same pane's declared native dependency list correctly says second Stage requires accepted first Stage. API regression reproduces the first accepted Task as blank / zero, exits 1 (one top-level assertion failure, API 2.189s; log SHA256 `87d7099dc821b6c44ac05b028e51194b260158127e227f26b0032e6a876312fe`). The current backend incorrectly uses legacy phase/attempt and legacy name-based graph derivation for Stage Projects.

The focused correction uses bounded authoritative native inventory/current-revision graph, expands accepted Stage execution prerequisites through current Task descendants, and derives deterministic UID waves. Native current conditions/executor receipts supply displayed state/attempt. Retained history remains inspectable but does not become current work; invalid revision/UID membership or final changed API versions fail without publishing partial Tasks. Planning readiness remains separate from executor completion. Legacy graph derivation is preserved; the frontend labels each source accurately.

Focused graph/API qualification exits 0: 12 top-level tests and 16 subtests, Stage 1.295s / API 2.248s. Coverage includes nested accepted dependency expansion, independent parallel branches, plan-only readiness, empty target identity, strict expanded-edge limits, historical revisions, future/replaced targets, stale accepted conditions, empty unadmitted Project and final Task version change. One earlier synthetic fixture put plan evidence in an execution field forbidden by the contract; correcting it to a planning prerequisite preserves the original strict validation. Frontend build/tests, required lint/normal workflow, canonical dashboard rebuild and actual corrected browser checks remain pending. Bounded evidence is in `evidence/stage-native-workflow.json`; no production gate changes are made.


Native Workflow frontend target exits 0: 51 test files and 436 tests, test duration 28.82s; embed is regenerated through the established target. Required `make lint-fix` exits 0 with zero issues. Frozen correction contains 1,468 inputs, manifest SHA256 `3bdc287672f9ad857d4369c83ffd0c4a59add0d4bfa318e47339ebbab49e952e`. Changes comprise the shared native Task graph helper/tests, native workflow API, existing workflow API/tests, source caption and generated JS/index bundles. The normal unchanged-default `make test` is running with owned PID/PGID 51975 and captured descendants. No new manager rollout is required for this read-only correction; canonical dashboard rebuild and actual corrected UI verification follow after the serial Go check. All eighteen Projects are captured before any dashboard rotation.


Native Workflow normal `make test` exits 2 after 461.299s under the unchanged 360s package watchdog: 45 packages, 2,044 top-level tests and 2,659 subtests pass, with no assertion failures. Controller watchdog fires in `TestStageOutcomeCompletionWriteCuts/output_after=false`; Stage watchdog fires in `TestOutcomeOutputAuthorityAndRetainedProvenance/path`. All 1,468 canonical/frozen inputs remain exact. All four captured owned API/etcd servers exit naturally. Log SHA256 `4e424f653c2290e246ccf3ce7664970d2ab16876fa6c55fa2dbc16c1fd99d849`. This required post-change audit retains the recurring aggregate timing failure; it is not a green normal workflow or 300s CI qualification. The original envtest startup failure does not recur in this run. Canonical dashboard build/load now follows serially; live corrected graphs remain pending.


### 2026-10-04 — Qualify corrected native execution waves in the real workbench

Canonical dashboard build/load/rollout exits 0 from exact source `3bdc287672f9ad857d4369c83ffd0c4a59add0d4bfa318e47339ebbab49e952e`, no diagnostic overlays. Binary SHA256 `24ff4c5252688c20f5b2fdade2cd32db9ca09394d013640cd0e895e50119b89c`, image `sha256:46d3480d34b611da0ad9cdbf04e6b5e78261c240cf21f089b3c6184decdcba58`, ready Pod UID `29de22c4-619f-4a3e-84b9-3bee2f57fb34`. Deployment template settings are exact apart from image. Manager remains the A01-qualified scoped build; no manager rollout occurs. Old owned forwarding process exits naturally with the replaced Pod; the new connection targets the verified Pod.

Chrome 154 exits 0 against both original accepted Projects: native workflow/scopes/budget endpoints return 200; both Tasks display Accepted / executor attempt 1; exactly one original UID-qualified dependency expands into two waves. Nested Stage first/second expansion yields the original first-Task → second-Task edge; A01 direct Task dependency yields its original edge. Actual rendered graph/list/caption agree. Zoom/pan transform survives an ordinary six-second refresh; complete trusted Enter on the expanded prerequisite list selects the exact first Task UID. Six panes render at 1440 and 1280; the selected mobile pane stays within 390px. Zero failed HTTP responses and zero exceptions are observed. All six screenshots are visually inspected. There is no response interception or backend write, and original layout/URL are restored.

All eighteen Projects retain complete budget state, specification hashes, reference counts and reference hashes; recorded total remains 154 cents. This qualifies the demonstrated native state/attempt/edge/wave projection defect and the stated keyboard/refresh behavior, not the complete workbench matrix. Preserved zoom can require the available Fit control after explicit focus/viewport resizing. Mobile generated Task names in the wave-list buttons are visibly clipped and need focused responsive inspection; page overflow checks alone do not establish full A11/A17 acceptance. Actual sibling concurrency, remaining gates/faults/repair/rescope, stream races/roles, legacy/import/rollback/release and default timing remain open. Production gates remain disabled and the full goal remains active. Bounded evidence is in `evidence/stage-native-workflow.json`; raw captures remain private.


### 2026-10-04 — Correct mobile generated Task-name clipping

Actual 390px hierarchy inspection confirms a wave-list Task button is 376.1875px wide inside a 334px list row; the pane scroll width is 404 versus client width 372. No word breaking or maximum button width is configured. The screenshot is visually inspected: page overflow remains absent, but the actual Task button is clipped inside its pane. A focused `.tide-workflow-list button` rule caps width at 100% and permits wrapping anywhere, preserving full names and selection targets. No Go source changes. Established frontend build/tests and canonical browser verification are pending. Bounded before/after evidence is in `evidence/stage-wave-mobile-wrap.json`; native Workflow source and original execution evidence are preserved.

Canonical mobile wrapping verification passes on 2026-10-04. `make dashboard-frontend` exits 0 (51 files / 436 tests); `go test -short -count=1 -v ./cmd/dashboard -timeout=120s` exits 0 (13 top-level / 11 subtest passes). All Go source, dependency files and Makefile remain exact to native Workflow qualification. Frozen 1468-file source manifest SHA256 `0b3964baa289dd20502be65d552ff95e35d9ccc8d8e45448c7c2a94361c3b01e` remains exact after verification. Canonical dashboard build, image load and rollout exit 0, with no overlays: binary SHA256 `7e156a24743173d58a2553f2b543f0bed6176b54577a71c53ca891fd5bcab110`, image `sha256:6acbb602f4ac02d8bbd155d01d735228d7928b4ee307763b449f71e07d14a338`, ready Pod UID `87d25956-4311-495b-913c-2471257ee75c`. Manager and original execution state remain unchanged.

Actual Chrome 154 at 390×844 shows both generated Task names on three fully visible text lines. Each button fits its 334px row; pane scroll/client widths both equal 372px. Both after screenshots are visually inspected, including the scrolled wave list and expanded dependency controls. Complete trusted Enter selects exact Task UID `2683015d-c72d-4954-9bf5-7f8c683855bb`, with no page overflow. Original layout and URL are restored. All eighteen Projects retain identical complete budget state, specification hashes and Git reference counts/hashes, totaling 154 cents. This closes the observed mobile list clipping defect; the complete matrix, original default timing failures and production qualification remain open. Evidence: `evidence/stage-wave-mobile-wrap.json`.

### 2026-10-04 — Recover missing immutable Unknown planner settlement archives

Fresh observation of original Project UID `303c5471-3dec-4326-91e4-8404d1faf9e8`, Stage UID `da294e72-2547-4f2f-a959-49abb593b7c2` confirms its original planner execution remains Unknown / settled at 10 cents, with no Job UID, output, Job or Pod. The direct native planner-settlement reference is absent. The original retained input SHA256 `76fbe9c3b07cba5594780a4cb6e846b1a5680c083ef92cc6e83352f6b8bfa93c` is authenticated: version 2, two original ancestry entries. Current Project budget is 17 cents / 140 tokens / one unknown charge; historical earlier observations remain unchanged in the record.

Missing-Job recovery acknowledges the conservative charge and releases its reservation/claim without calling the existing immutable archiver. A focused correction retains the original settlement under the original Project cleanup Lease before releasing either protection. Missing archive storage returns an error and preserves release obligations; ordinary recovery retries do not increment the charge again. The regression against the original implementation fails in both subcases: absent archive and swallowed repository failure. Final fixture publishes original ancestry through the production input writer; the older retained version-one fixture is unsuitable for claiming new archival authority. First focused verification passes all three top-level / twenty-three subtests, covering missing/bound work, terminal/active/replaced late Jobs, unavailable archive/recovery, and before/after cuts at terminal, pending transaction, settlement acknowledgement, transaction clearing and claim release. These are controller composition tests with synthetic API authority and real Git, not live worker interruption evidence.

Initial lint rejects recovery complexity 32 > 30; the archive/Lease/release sequence is extracted into a focused helper without weakening checks. Final lint, frozen-source normal testing and original live manager recovery qualification are in progress. Bounded evidence: `evidence/stage-unknown-planner-archive.json`. Full A09/A10, deletion archives, original timing failures and production qualification remain open.

Final Unknown planner archive lint exits 0 / zero issues. Frozen 1468-file source manifest SHA256 `d2a92cdffd317c832223dbb9735100ae3b18e4635f460d3537233b74d655c993` changes only the missing-Job recovery implementation and two test files. Final focused controller + native planner-settlement checks exit 0: six top-level / fifty-one subtests, controller 10.347s and Stage 5.147s. The required unchanged `make test` exits 2 in 461.189s: 45 packages, 2048 top-level and 2644 subtests pass; zero assertion failures. All three missing-Job recovery tests pass in this normal run. Original 360s watchdogs stop controller at `TestStageOutcomeCompletionStopsDeletingStartedWork` and Stage at `TestOutcomeOutputPublicationSurvivesLostResponseAndRescope/rescope`; no timeout is increased. Four captured owned API-server/etcd processes exit naturally. All canonical and frozen source inputs remain exact. Log SHA256 `e6e1710923c0d1e914a39b3435b67133a141d9c49ad1b1a07125d8f1804434a4`. Normal/default timing and complete package inventory qualification remain open.

Kind storage inspection observes only 301 MiB available. Exactly two inactive diagnostic dashboard cache copies are removed after current Pod identity checks and matching retained host-image verification; both removal commands exit 0 and host artifacts remain. Available Kind storage rises to 626 MiB. Running Pods, active images, worker/inference images, workspace volumes and original evidence are preserved. Canonical and scoped development manager builds proceed serially from the frozen source; all six development overlays remain byte-identical to the A01-qualified manager configuration. Original live archive recovery is still under verification.

### 2026-10-04 — Qualify original Unknown planner archives in the running manager

Canonical manager build exits 0 from exact frozen source `d2a92cdffd317c832223dbb9735100ae3b18e4635f460d3537233b74d655c993`: binary SHA256 `f6a47b27cc95f8776b9ffa1823d0b730f8db7eecbcc88d29df0ce809f2bc98a0`. Development manager build exits 0 with the same six byte-identical A01 overlays: binary SHA256 `7e638f0c07cba3b6da2fe1a1ebfb33f87cd27c5258eafb5606072dd058e81faf`. Image build/load and image-only rollout exit 0: image `sha256:6f5c45a1c8a64825e80d69c863b5414d64aff68fad82b24b013389e41c816fbc`, ready manager Pod UID `3e5dc322-0c07-4dbe-9acc-2288862992b8`. Entire Deployment template specification remains identical apart from image. No caps, worker limits, policies, Lease rules, profile bindings or production gates change. The canonical dashboard remains the mobile-qualified image.

The first private observer exits 1 because its 120-second archive observation window expires after a successful rollout. Read-only continuation leaves runtime deadlines and source unchanged. The original archive is subsequently observed and authenticated, with 295.887 seconds elapsed after rollout including three repeated observations. This observer expiry is not a failed rollout or a changed execution deadline. Original planner receipt and Project budget remain byte-for-byte equivalent through all three observations; the archive commit is stable. Archived execution remains Unknown, settled at its original 10 cents, with no invented Job UID or output. Commit `552eff15ad283201b24684ce1aab2eb12b3c668f` retains original input parent `f2aaa9e9690cba605b6424bebb97b48cf5fcdca0`; archive SHA256 `d156d5647f730a4840810a311ec5e5f23a370cf72186a92287e173c0cedafb87` authenticates the original two-entry ancestry.

All eighteen Projects retain identical complete budgets and specification hashes, with total spend unchanged at 154 cents. Every preexisting Git reference retains its exact commit. Sixteen Projects have no reference changes; two receive precisely one missing original Unknown planner settlement archive each. The second original Project UID `14b5eed2-b40e-4839-9051-2c98ddc981d0`, Stage UID `ccebe2a0-3307-4718-bf2f-7a13240c729a`, archives its original 10-cent receipt at commit `aebdec9e5e33a1263283c7a2627b8cdd3acdf99a`, SHA256 `47b20607f1e7132f95b472732a7bb483547f167c4280c8673c6a3bf6cd8ce6d1`. Both archives exactly match planner receipts captured before rollout. Fresh API observation confirms both original Job and Pod counts remain zero. No source receipt, accepted artifact, charge or old reference is rewritten. All 1468 source inputs remain exact after live recovery.

This qualifies the observed missing-Job planner archive defect for these two retained original attempts. Acknowledgement-less or incompatible historical inputs continue to hold; deletion cleanup and the full fault/concurrency/accounting matrix remain open. Bounded evidence: `evidence/stage-unknown-planner-archive.json`; raw source, overlays, receipts and logs remain private. The next nested concurrency fixture is prepared privately (four Stages, three Tasks, two independent grandchild Tasks plus an accepted-Stage-dependent branch); it is not deployed or counted as acceptance. Original default timing, F-93, remaining A01–A19, import/coexistence/rollback and release qualification remain open. Production gates remain disabled and the full adoption goal stays active.

### 2026-10-04 — Prepare real nested independent Task concurrency qualification

A fresh deterministic `/api/parallel/v1` fixture decomposes four Stages across two nested depths, with three Tasks. The grandchild Stage directly owns independent first/third Tasks; the second root branch waits for the first Stage's accepted evidence and independently checks that both prerequisite files are integrated. Every required child retains native acceptance. Executor inference responses wait 12 seconds per call to make actual overlap observable while retaining the existing 60-second worker cap; planner/verifier responses keep the original two-second delay. This fixture changes no runtime policy, money ledger or accepted-outcome requirements.

Existing and new fixture tests exit 0 (eight tests / 18.263s). A separate Service, ConfigMap and TLS fixture Pod are created without replacing the original inference endpoint or profiles. Fresh Pod UID `85bfa8f4-a626-4024-903e-bfc324056cd3` uses original inference image `docker.io/library/tide-stage-check-langgraph@sha256:50396b594f989941adec17d03681489bb95cf9b190de2c6ecdc0c492514c54fb`; fixture SHA256 `f8714592871e1fa85f5211c613a3ee1e4950a7547001856e2381d0fbeef6fbe4`. In-cluster hostname-verified TLS handshake exits 0 without an inference request. Frozen 1468-file source manifest SHA256 `555c7cfaf907a5c9f476635506924c0a33797a5f45d135e53e99546127c5d4fb` differs only in the inference fixture and its test file; all Go/build inputs remain byte-identical to the preceding recovery qualification. A scoped manager preserves the six development overlays, extending the two existing UID allowlists only to retain the previous A01 Project when the new Project becomes the environment-selected scope. Actual worker overlap, dependency hold, all fourteen original settlements, native Project/Stage acceptance and browser agreement are still pending. A02 is NOT RUN, not PASS. Evidence: `evidence/stage-a02-concurrency.json`; raw fixture TLS keys and runtime packets remain private.

Concurrency manager canonical/development builds, image load and profile rollout exit 0. Image `sha256:352bf798947094c592f53242182548d01eb0d7eab0eb7bd4f8cc94bd7afb4d3f`; canonical binary SHA256 `45a188dd036a766c5f3d139c4b4c8a0fe0b14693e22f32940da79ca7a30c5a17`, development binary SHA256 `121f8fd6a1a25c7a59d7534f150348dc56b7dad38c1db61a3c85f3b65838b090`. All five old inference profiles remain exact; the new profile retains maxConcurrent 3 and reserve 10 cents. Exact-source CLI build exits 0 (binary SHA256 `8725110566ac34e7602038916020827749a5002b3d5fa985bca3808602649c80`). Real CLI apply exits 0, creating `stage-concurrent-nested-1791111919`, Project UID `f33b557f-370e-4598-9a40-fda34b053eed`, at 11:05:22Z. The only subsequent template change selects that development outcome UID; scoped rollout exits 0. The task-owned read-only observer (PID/PGID 75926) is confirmed live and captures init plus regular-container logs before TTL cleanup. Root planner completes and settles at its original one cent, with two root branches materialized; further execution and native/browser acceptance remain under observation. No receipt is patched, no deadline is renewed, and no completed-work identity is reused.


### 2026-10-04 — Original A02 capacity rejection reproduced

The actual nested independent-Task run fails A02. Third Task UID `f99ff747-73bf-4b06-85b7-a0e0f79599e2`, execution `tide-stage-task-c98112dfda99c97f5d2172b8152c483278bcbb37`, records dispatch start at 11:12:09Z, receives `executor worker capacity is full` at 11:12:18Z and becomes Unknown at 11:12:21Z with its original conservative 10-cent charge and no Job UID/output. The first original executor Job succeeds; the dependent second Task stays unrequested behind the first Stage acceptance gate. Actual manager startup reports executor concurrency 1, and the isolated ConfigMap confirms it. The binder writes creation intent before shared executor/endpoint admission rejects creation. No charge is reset, refunded or reopened. A focused regression and correction must keep a known capacity refusal retryable while preserving conservative recovery after uncertain API creation. Original A02 evidence remains FAIL; concurrency qualification additionally needs an explicitly configured multi-worker installation, rather than pretending the existing one-worker setting can produce overlap.


The original first Task verifier also becomes Unknown: execution `tide-stage-check-b29fa49310849c0823b49ad8c757958d126499e0` fails at 11:12:55Z with `task containing admission changed during verification`, settles its original 10 cents at 11:12:58Z, and has no Job UID/output. The Project retains 25 cents / 100 tokens / two Unknowns. Both original Unknown archives are verified against exact API receipts, commits `7d0e45e4e8ccdae7b3c323f9b7695e03eca52ad5` and `cf7d1e68644f95ebe14154859b12f5708c7b226c`; the eighteen earlier Projects retain exact specs, accounting and Git references, totaling 154 cents. This separate post-intent fence failure stays open.

A real API/Git production Task dispatch regression first fails (1 of 453 selected specs, exit 1, 35.398s) because a full worker slot records dispatch intent. The focused correction introduces shared endpoint admission with a synchronous intent callback under the existing list/create lock; production Task executor dispatch writes intent only after worker/endpoint/budget admission passes. Lost status/create/binding responses retain conservative recovery. The unchanged original API spec plus accepted-completion case pass (2 of 453 specs, exit 0, 108.838s). Focused binding/shared-capacity/surviving-Pod/endpoint checks pass: 17 top-level tests and 44 subtests, controller 2.480s / podjob 3.774s. Required lint exits 0 with zero issues. Frozen 1,468 inputs have manifest SHA256 `a3320703bec9dfd0d7fdede636a620d04d79f18fe6ef255514f9e364d58fbc05`; seven Go files change relative to original A02 source. Required normal `make test` is running under unchanged 360s package watchdog with owned PID/PGID 79761. Metadata is in `evidence/stage-task-capacity-intent.json`. This qualifies the focused API correction only; A02 remains FAIL, fresh runtime/browser proof and other role/fence corrections remain pending, and production gates stay disabled.


The frozen capacity correction normal `make test` exits 2 after 478.299s: 45 packages, 2,032 top-level tests and 2,523 subtests pass; no assertion failures occur. Both original 360s package watchdogs fire again, now during controller `TestStageMissingJobRetainsOriginalSettlement/archive_unavailable=false` (only 1s into that test) and Stage `TestNestedOutcomeFencesGrandchildAndIndependentJob` (74s into the test). All 1,468 frozen inputs remain exact and all four owned API/etcd processes are absent after natural termination. Log SHA256 `7d81ae5922c871d540de559e355162258707e0ebd2883838ea0247a44f63a9c6`. This is further evidence of cumulative package timing, not an assertion failure or a current full-suite pass. No deadline is raised or green rerun attempted.

Kind storage is observed at 171,592 KiB available before another image load. Two inactive dashboard cache copies (acceptance-reuse `7bae8cbe…`, artifact-native `37209416…`) are removed only after active Pod/container checks and exact host image verification. Both removal commands exit 0; matching host images are retained and available storage becomes approximately 493 MiB. No volumes, repositories, current worker/dashboard images, or runtime configuration are removed. Corrected canonical/scoped manager artifacts are now building serially for fresh qualification.


### 2026-10-04 — Fresh A02 qualification with explicit two-worker installation

Corrected canonical manager binary SHA256 `cae29ff0571d0a5e04e0080c8b5b307d93a4c21514cff8a5ac2965ccb06a640c` and scoped development binary `b4f23c860f13f3cfad48d03405be349418dd4dc7dadc510221c4191802b120b4` build successfully (20.945s / 11.089s). Image `sha256:e1c1a30c873ca9dbcc99287f86946d25b705058da7addbaeba4cc031dc57b169` builds/loads with exits 0 (8.897s / 91.791s). Canonical CLI builds with exit 0, 26.681s, SHA256 `adf27f4df74d247861c40dc4cee504059337cf33a93720c41b8c4ed8db175de7`. All 1,468 frozen/canonical inputs remain exact. The same six development overlays are retained, with only the original failed A02 UID appended to two existing scope allowlists.

All nineteen retained Projects are captured before rollout. A separate ConfigMap configures executor concurrency 2, preserving the original one-worker ConfigMap verbatim; image/config/ready operations exit 0, and the full Deployment spec differs only in image and ConfigMap name. All six inference profiles, Project/Stage budget caps, worker/loop deadlines, fixture and worker images remain unchanged. Actual manager startup confirms two workers. The new CLI creates Project `stage-concurrent-retry-1791114404`, UID `fe17924f-73a7-4118-b76f-77e16c9925f8`, at 11:46:47Z; its development scope rollout exits 0. Owned observer PID/PGID 87891 captures original transitions/Jobs/Pods/logs. Original failed-run observer 75926 is stopped only after 1,018 observations and all five original Jobs/Pods are terminal; the original run retains 25 cents/two Unknowns and both exact archives. New qualification is IN PROGRESS, recorded separately in `evidence/stage-a02-concurrency-retry.json`; no A02 PASS or production qualification is claimed.


### 2026-10-04 — Prospective named-endpoint admission finding

The fresh two-worker run completes all four original planners for four cents / 80 tokens. First Task UID `d653300c-566c-4a11-a3fc-b31ae55bf0c1` and third Task UID `519c32d0-313d-41c5-ba77-91261123aaf5` retain requested attempts and 10-cent reservations each, without dispatch-start markers, Jobs or Unknown charges. Actual named-endpoint budget checks repeatedly reject the prospective Job with `stage Task Job does not match protected dispatch receipt`: their classifier requires dispatch intent, while capacity-safe creation now validates budget first. The dependent second Task UID `b333aa29-486a-49ce-8602-02aa7114d157` remains unrequested. No attempt is reset or renewed.

A budget regression reproduces the exact classifier rejection (exit 1, one failing top-level test, 2.267s). The focused correction distinguishes only never-created suspended executor candidates in financial projection, backed by the active original protected reservation. Retained Jobs/acknowledgements still require dispatch intent; observed UID/version, activation/status evidence, mismatched cost and forged owner are rejected. It grants no dispatch authority or capacity/budget bypass. Focused qualification exits 0: 27 top-level tests and 101 subtests, budget 3.415s / podjob 3.321s, log SHA256 `a9a333ff8ae83c238a3ae822bbdcfc9ac4c9ae784d6dc0e741705ad1cb56757e`. Required lint is running; normal workflow and scoped recovery of the same original held Task attempts remain pending. Evidence is in `evidence/stage-prospective-task-admission.json`. A02 remains unqualified.


Prospective native admission lint exits 0 with zero issues. Frozen 1,468-input manifest SHA256 `a37d74ace6f9a97b04da95c5302a558895bcf5f1b23ab87b4497eaab03a502d6` differs from the capacity correction only in obligation projection, strict Job acknowledgement call, native Task Job classifier, and its regression tests. Required normal `make test` starts with owned PID/PGID 90609 under the unchanged 360s watchdog; no timing qualification is claimed. Before the next image load, storage is observed at 270,048 KiB; only the inactive outcome-inventory dashboard Kind cache copy `43ce49d8…` is removed after active Pod/container checks and exact host verification, exit 0. Its host image remains retained and storage becomes approximately 426 MiB. All live workspaces and original Task attempts remain intact.


Prospective native admission normal `make test` exits 2 after 482.434s: 45 packages, 2,034 top-level tests and 2,533 subtests pass; no assertion failures occur. Both unchanged 360s watchdogs stop cumulative protocol packages, now during controller `TestStageMissingJobWriteCuts/release_after=true` (0s into that subtest) and Stage `TestNestedOutcomeFencesGrandchildAndIndependentJob` (82s). All 1,468 canonical/frozen inputs remain exact; all four owned API/etcd servers exit naturally. Log SHA256 `0387bfc3ebd7d160e0ffd786a0f8a651b2b5dcb815a6910f1710be84479cfb4f`. Default timing remains failed; no deadline is changed or green rerun attempted. Canonical/scoped manager artifacts are building serially from this frozen four-file correction, keeping all six current development overlays exactly, to resume the same original held Task attempts.


The prospective correction canonical/scoped manager binaries build with exits 0 (23.135s / 11.606s), SHA256 `e00dd4d56f5798833927c0f02ae4196ece464c28056ea3a189591668328f30fe` / `0f4721aae20a22141a381ab3537f8cd11060a43710dba31ff1bfa41ef88ad2a1`. Image `sha256:461e7a8e5cd79aa134ce87453f7a542756c2dc60150216124064cb00774ba342` builds/loads with exits 0 (7.977s / 81.194s). All six previous development overlays are exact, and all 1,468 frozen/canonical inputs remain exact.

Before rollout, both original held executors are re-read as Requested, protected/reserved at ten cents each, with unchanged input/attempt IDs and no dispatch-start marker or Job UID. The scoped rollout changes only the image, exits 0 for patch/ready, and leaves the entire remaining Deployment spec exact. Ready manager Pod UID `da5537be-4b73-4b9e-acbd-65d955e3ce0e` runs the corrected image. Executor concurrency stays 2; all six profiles, current development UID, budget caps and deadlines remain unchanged. Original IDs `tide-stage-task-2d372e0059da51e11cb2d61111bebbec2aeb9028` and `tide-stage-task-f80d9ef388e904c8d395b0a33dd128dcffb60008` are preserved; no Task is reset, refunded, replaced or re-requested. Native recovery/overlap/acceptance observations remain in progress on the original observer.


Both original held executors recover after the prospective correction without new IDs, input replacement, reservation reset or Unknown charges. Third original Job UID `6ab47912-420e-469b-b2ab-4bf175ca16f1`, Pod UID `fe4dc4cc-1019-4a03-9bcd-69fb85139b79`, subagent interval 12:18:01Z–12:18:37Z, exits 0. First original Job UID `2358b5d5-af14-4040-822e-b126a97318db`, Pod UID `4482f965-736b-4d72-864a-e59ec46f4894`, interval 12:18:40Z–12:19:13Z, exits 0. The actual work intervals have a three-second gap and zero overlap; fresh A02 overlap acceptance is therefore FAIL even though the held-attempt recovery succeeds. The current twelve-second-per-call fixture finishes before serialized admission starts the next container. Worker deadlines/caps are unchanged. Independent checks, prerequisite acceptance, native archives and final Project agreement remain under observation; no A02 PASS is claimed.


### 2026-10-04 — Concurrent integration invalidates a pinned verifier base

Actual first verifier execution `tide-stage-check-a8b27c7b527eb2288c4033cf20e4fd739798c185` is bound to original Job UID `22f4c82b-137e-43b1-a3cb-f3ef77bf5010`, remains suspended, has no Pod, and retains its ten-cent reservation. Its dispatch marker is 12:19:52Z. Captured original check input commit `44df3535a35f816e6bb1dceed37d545cc194386d`, SHA256 `48e2e439b5834d5bd6bc1b3561103f7222338a04799d13598be7424d05927f5b`, pins base `1169014db8361d188083bbaa9bd5e256f756a1a2` and executor candidate `0d42814f28de3f0d9843627ebd66b7fc7024dd25`. The original Project integration branch has advanced to `01f3a4b79e37d48dcdea7070c3f2914c31ff7c0a`; `git merge-base --is-ancestor` from retained base to current branch exits 0.

Manager errors include `task check current input or Project differs from retained admission`. The current preparation method always reads the live integration branch when rebuilding check input, so concurrent sibling integration invalidates an otherwise retained base. Job/output inspection confirms the original Job remains suspended rather than executed. The Project currently retains seven cents / 140 tokens and no Unknown charge in this fresh run. This is an observed concurrency-protocol finding, separate from the zero-overlap fixture and already corrected executor capacity/prospective accounting defects. No Job is forcibly activated and no activation/worker clock is renewed. Retained-base revalidation and bounded recovery of expired suspended check work require focused regressions before another happy-path qualification. A02 remains FAIL, current dependent Task stays unrequested, and the complete goal remains active.


### 2026-10-04 — Retained verifier-base regression and original activation expiry

The fresh concurrent observer exhausts its original 1,200-iteration capture at 12:33:25Z without Project acceptance; its owned process exits. The final capture retains seven cents, one accepted independent Task, the other original verifier suspended without a Pod, and the dependent Task unrequested. No attempt or clock is reset. All 19 earlier Projects retain exactly matching complete budget/spec/reference rows, including the failed original A02 run. Private terminal and preservation proofs remain in `/tmp/tide-stage-capacity-intent-20261004/runtime-retry`.

A real API/Git regression advances the integration branch after the independent check intent is committed. The original implementation fails at reservation with the same live `task check current input or Project differs from retained admission` error: exit 1, one of 453 specs executed and failed, 40.998s package duration. A focused correction keeps the saved verification base after proving it remains an ancestor of the current branch, while all current input, ancestry, runtime, accounting and Lease checks still apply. A branch rewrite remains held. The first broader run executes two specs: dispatch passes; acceptance reaches a fixture assertion that assumes an unchanged branch (exit 1, 86.145s). Inspection confirms acceptance must continue to reject promotion of an old checked checkpoint over newly integrated sibling work. The dispatch regression exercises descendant advancement; the existing acceptance fixture retains its original branch, rather than weakening that promotion guard. New independent checks after integration advancement remain an open requirement.

Three original-clock regressions fail before the activation correction: the suspended attempt never settles, the starter admits an expired clock, and the deletion write cut never executes (exit 1, three top-level failures, 3.228s). The correction uses the existing five-minute activation window from the original dispatch marker; it durably records Unknown under the original cleanup Lease, stops only authenticated original work, and retains the original reservation until stopping and exact settlement/archive recovery. Existing activated work keeps ordinary completion. The first focused check exits 0 (21 top-level tests, 69 subtests, 15.602s); original ID/input/Job UID/request/reservation/dispatch time and executor evidence remain exact, the conservative 100-cent check charge is attributed once, the archive matches the native receipt, and a lost committed deletion response recovers. Additional protection/deleting-work cases and final API checks are running. No runtime or production qualification is claimed for this correction yet. Private logs: `/tmp/tide-stage-verifier-recovery-20261004`; the complete adoption goal remains active.


Final retained-base API check exits 0: two of 453 specs pass, 90.296s package duration, log SHA256 `62772b438851dd9634786e2c69a93673d6644c768c3f920b28e5a294971fe6a1`. The expanded expiry suite first catches a UTC/location representation mismatch in a new in-window fixture's pre-round-trip comparison (one top-level/one subtest failure; controller 22.299s / Stage 1.768s). Capturing the authoritative Task snapshot before comparison fixes that fixture; no production expiry rule changes. Final focused checks exit 0: 27 top-level tests / 108 subtests, controller 21.781s / Stage 1.643s, SHA256 `7274299c607b7af3fab26b8cd2d8438ddc9941f414497ab19b8e0ed36dc5f8ab`. Conflicting owners/estimates/UIDs, already activated/resuspended work, retained output and an unexpired window remain protected; deleting work retains its reservation until stopped; a lost committed Unknown status write recovers the same decision and charge. Lint exits 0, zero issues.

Frozen 1,470-input source SHA256 `dfe7d40f37166c68d685ac2b2c10a9b3b7a8030e1b9c98f8c621b088b8733cf2` differs from the prior projection correction only in the six focused existing Go files and two activation-expiry files. Normal `make test` runs under owned PID/PGID 3941 and unchanged watchdogs. Evidence: `evidence/stage-verifier-activation-recovery.json`. Before future image loading, Kind storage is observed at 201,400 KiB. The inactive native-workflow dashboard cache copy `46d3480d…` is removed only after active Pod/container and exact host-image verification (exit 0); its host artifact remains retained. Shared layers mean this removal provides negligible headroom (approximately 197 MiB remains), so further loading must inspect actual storage rather than assume reclaimed image size. Runtime recovery and complete A02 qualification remain pending.


Verifier recovery normal `make test` exits 2 after 468.056s: 45 packages, 2,044 top-level tests and 2,619 subtests pass; zero assertion failures. The existing six-minute watchdogs stop controller `TestStageOutcomeCompletionStopsLateUnknownWork/bound` (17s into that subtest) and Stage `TestOutcomeOutputKeepsNegativeVerdictsAndFailureUsage/lost_response` (1s into that subtest). All 1,470 canonical/frozen inputs remain exact and all four owned API/etcd servers exit naturally. Log SHA256 `be03a2869244fe7cdae5c849824398972ee2b49606539895d9fae3591b10ff1e`. No deadline increase or green rerun is used; explicit UNIT/TEST-02 partition qualification remains open.

The layer audit finds both remaining inactive dashboard images share every layer with other Kind images; deleting further dashboard tags would not provide loading headroom. One inactive status-isolated manager image `d03ac83f…` has an exclusive layer and no active Pod/retained-container use. After exact host-image and repeated live-use verification, only that Kind cache copy is removed, exit 0; the exact host artifact remains retained. Kind free space becomes approximately 347 MiB. The new canonical/scoped manager build and image load are running serially; all previous six development overlays and the original runtime attempts remain unchanged.


Verifier recovery canonical/scoped binaries build with exits 0 (22.221s / 9.732s), SHA256 `637d9c4bce34749837ba35089a36f2896715acfc71931328684bf17f633c91de` / `b6bf765c5a70fbee69158e70a0e0b551d95ca5791aacc861c3b993d0a496f6ec`. Image `sha256:be3f32de85fdf04a628f81121b4b5a211a6691bbd964488fd590a9c1c8a170fe` builds/loads with exits 0 (9.268s / 87.382s). All 1,470 canonical/frozen inputs and all six prior development overlays remain exact. Scoped rollout changes only the manager image; patch/ready exit 0. Ready Pod UID `a8aa7460-e74d-4bbb-89dd-8a334e1e52ed` runs that image. Profiles, current development Project UID, concurrency, caps, deployment resources and original attempts remain unchanged.

The original verifier recovers on the bounded read-only follow-up capture (owned PID/PGID 11951, original observer already terminal; 18 observations). At 13:10:39Z its state is Unknown, settled exactly ten cents, with original Job and Pod counts zero. Original input/ID/Job UID/requested/reserved/dispatch times and executor receipt remain exact throughout; FinishedAt is the new observed terminal decision at 13:10:33Z. Archive commit `6c837b0faf826688ec20c327a1084211de2e07c7`, SHA256 `603b028d187689c895a2362152f3653a9d18b21f1c8aaec078339a09e8dca2c5`, equals the native receipt. Project cost is 17 cents / 140 tokens / one Unknown / no pending usage, and the dependent Task remains unrequested. The owned observer exits naturally. All 19 earlier whole budget/spec/reference rows remain identical, including the original failed A02 Project's 25 cents. This qualifies the original expired-activation accounting/cleanup recovery slice only; A02 overlap and full acceptance remain failed/unqualified.

Real dashboard endpoints for Workflow, scopes, budget and dispatches return 200. Budget reports 17 cents / zero reservations / one Unknown / 140 tokens. Actual Chrome 154.0.8037.93 observation (exit 0) uses the existing owned target and restores its URL/layout and clears device emulation; no backend mutations or API interception. Root and exact first-Task selection show all six desktop panes; 390px mobile has no page overflow. Task desktop and mobile screenshots are visually inspected; no console exception or HTTP error occurs. The affected Task still reads `TaskAcceptancePending` instead of exposing its Unknown verifier in the headline. Agents shows seven current retained Jobs/Pods with explicit TTL-history limits; the Task selection changes its pane header but retains the Project roster. Budget role/model attribution remains explicitly unconnected. These are recorded workbench gaps, not a full browser/A06/A13/A15/A16 qualification. Evidence and findings remain in `evidence/stage-verifier-activation-recovery.json`; raw captures stay private. The full goal remains active.


### 2026-10-04 — Partition default unit and native protocol test tiers without dropping coverage

Repeated unchanged six-minute controller/Stage package watchdog failures are addressed by semantic TEST-01/TEST-02 routing rather than deadline increases or green retries. `make test`/`test-only` retain all ordinary packages and 714 controller helper tests; native Stage Git protocols (282 top-level tests), Stage controller protocols (143), and the complete controller Ginkgo API suite move to explicit TEST-02 targets. Existing Layer A envtest remains a fourth separate group. `test-int-fast` and full `test-int` invoke all four groups serially; CI has one independent matrix runner per group. Unit package 360s, CI unit wall 300s, Layer A 10m, and native protocol/API 20m watchdogs remain unchanged. Heavy/leader-election controller specs are included in the full API target; no flake retries are added. Contributor/release guidance now names the actual targets and budgets. No runtime/image/configuration changes occur.

The read-only inventory audit exits 0 and assigns all 2,626 top-level entries exactly once: 2,199 unit, 282 Stage protocol, 143 Stage controller protocol, one controller API suite entry, and one Layer A suite entry. It reads the actual Makefile selectors and checks both integration entry targets and the CI matrix; missing, duplicate and zero-match groups fail. Three private meaningful mutations (omitted controller Stage tests, duplicate Stage assignments, missing integration invocation) each exit 1 as required. YAML syntax parsing exits 0. Repository lint-fix exits 0 / zero issues. Frozen 1,475-input source SHA256 `cea772723b18388c98055b70041aecb359ba6be844bdd3f0428316c26f27d532` includes the CI workflow and new audit explicitly.

Normal `make test` exits 0 in 229.730s: 46 packages, all 2,199 top-level tests and 2,482 subtests pass, zero skips/assertion failures/timeouts. The actual `test-only` portion is 216.476s, within the unchanged CI 300s wall budget; no parallelism/deadline override is applied. Required preparation is included in the overall duration. Four captured owned API-server/etcd processes exit naturally, and all canonical/frozen source inputs remain exact. Unit log SHA256 `93712ece47356791115bd4084488918f343e57ebda9f293b9e0e2b6920f01447`. All four TEST-02 groups are being executed serially with exact counts/skips/exits retained; complete routing/timing qualification and remote CI are not yet claimed. Private packet `/tmp/tide-stage-test-tiers-20261004`. Original runtime, full A02, F-93 and the complete adoption objective remain open.


TEST-02 Layer A `make test-envtest` exits 0 in 80.849s: all 62/62 Ginkgo specs pass, zero skips/failures, and both owned API/etcd processes exit naturally. Log SHA256 `e7d44663f0e7540a82e135c487b06b2839fee8dae4efaaad89e76461bfd0fd2d`. Full `make test-stage-protocol` exits 0 in 962.083s under the unchanged 20-minute watchdog: all 282 top-level tests and 1,064 subtests pass, zero skips/assertion failures/timeouts. Log SHA256 `681e608fc2b9795e5deb36803845ac65d5e2652257fa56fcc0c5c5b25aba2686`. All 1,475 canonical/frozen inputs remain exact; no API/etcd processes are started by the Stage group. The optional retained-output import diagnostic uses the same explicit private artifact as preceding normal qualification. Controller Stage protocol and complete controller API groups are still pending, and remote CI is not executed. Bounded evidence: `evidence/stage-test-tier-qualification.json`; complete default-parallel/timing disposition is not yet claimed.


The complete controller Stage protocol group exits 0 in 1,191.249s: all 143 top-level tests and 486 subtests pass, zero skips/assertion failures/timeouts, no API/etcd servers started, all 1,475 source inputs exact. Log SHA256 `791d2daa13659a96102fddd94999837ea015eb6a9f3ec5b2e050142cf5f4d84e`. This leaves only nine seconds inside the 20-minute CI job before preparation, so complete CI timing readiness is not claimed. Actual summed top-level durations identify independent families: 58 Stage/Native tests / 248.650s, 36 outcome tests / 892.550s, 49 Task tests / 30.130s. After the current frozen-source full API suite finishes, these three families will be routed separately under the same watchdogs, audited for complete/disjoint assignments and executed in full. This is a demonstrated preparation-headroom concern, not a deadline increase or assertion flake retry. The full controller API invocation selects 453/453 specs without short/label/focus filtering; its exit remains pending.


Full controller API `make test-controller-api` exits 0 in 714.642s (Ginkgo 687.408s / package 690.644s): all 453/453 specs pass, zero pending/skipped/failed specs. Log SHA256 `78f0f5485c738f2d6a5f6a3f33b1af896ded2d84d2e13a102f6c646ba346c997`. Both owned API/etcd processes exit naturally. Every original top-level entry is exercised across the original partition: 2,199 unit + 282 Stage + 143 controller Stage + one Layer A suite + one controller suite = 2,626, with every Ginkgo spec selected in the two integration suites. All 1,475 original source inputs remain exact at completion. This is local Go qualification, not remote CI or full runtime acceptance.

The measured CI preparation-headroom concern is corrected by routing Stage lifecycle/Native (58), outcome (36), and Task (49) controller families to separate targets, each retaining the original 20-minute watchdog. `test-int-fast`, full `test-int`, and the CI matrix include all six integration groups exactly once. Focused heavy and leader-election convenience targets select only `TestControllers`, avoiding unrelated plain native tests. Unit, Layer A, Stage Git and complete controller API recipes remain byte-identical to the completed qualification; all 1,039 Go inputs remain exact. Revised 1,475-input source SHA256 `26df12714c08d0b1ce7825ca41f607c534ebded8e013d61940c5eb71c3b206d9` changes only Makefile, CI workflow, contributor/release guidance and the audit script.

Final fresh `make verify-test-tiers` exits 0: all 2,626 entries are assigned exactly once across 2,199 unit / 282 Stage Git / 58 Stage lifecycle / 36 outcome / 49 Task / one controller API / one Layer A. Six negative route/selector/CI mutations exit 1 as required. A seventh mutation shows an audit defect: replacing the CI matrix invocation with an echo is initially accepted (exit 0); the corrected invocation check then rejects the same mutant (exit 1), while the real workflow passes. Missing tests, duplicate tests, zero-match targets, unsupported flag syntax and incomplete/nonexecuting CI matrices cannot silently qualify. Dry runs and YAML parsing exit 0. The revised three controller groups are executing serially; their final timing remains pending. Evidence retains both source snapshots and carried recipe/Go-input proof in `evidence/stage-test-tier-qualification.json`. Remote branch protection and CI execution remain unmodified/unqualified. All adoption/runtime/F-93 requirements remain open.


Revised `make test-controller-stage-protocol` exits 0 in 422.430s: all 58 top-level Stage lifecycle/Native tests and 152 subtests pass, zero skips/assertion failures/timeouts. Log SHA256 `b7e704a5b0bb26672138883743f657c3330f7c93dbd223eb222d44b03a1df5ae`. No API/etcd servers start. All revised 1,475 canonical/frozen inputs remain exact. Outcome and Task controller groups are still being qualified under unchanged watchdogs; final TEST-02 timing is not yet claimed.


Revised outcome group exits 2 in 1,223.069s: the unchanged 20-minute package watchdog stops `TestStageOutcomeSettledAttemptDoesNotReadmit/unknown`, 16 seconds into that subtest and 37 seconds into the parent. Thirty-two of thirty-six top-level tests and 103 subtests pass, zero assertion failures/skips. Four tail tests do not complete and are not qualified. Log SHA256 `6e82bf53d1b9a9bd42c49efdfee655c7e00a83f5638bf11499845839c3cec89a`. The stack shows active uncached Git object reads through retained Task acceptance/input, outcome input and `verifyStageOutcomeDispatchInput` during original Job activation; it does not show an etcd wait or a test deadlock. All 1,475 source inputs remain exact; no API/etcd servers start. Reassessing the shared read path precedes further grouping or any deadline change. Independent financial observations before/after authority checks remain mandatory; only the preceding read-only input/child/loop validation is a candidate for one bounded observation. No implementation correction or runtime performance qualification is claimed yet.

Revised Task group exits 0 in 55.431s: all 49 top-level tests / 216 subtests pass, zero skips/assertion failures/timeouts. Log SHA256 `7a739f8221a3facc9f08c81e3c3c357813013532625f06a1669c8f7213321ede`. Source remains exact and no API/etcd servers start. Full local/CI timing qualification remains FAIL/open because of the outcome watchdog; existing passing groups do not erase it.

### 2026-10-04 — Bound repeated outcome dispatch input reads

The outcome watchdog stack leads to repeated retained Task acceptance and input traversal inside one synchronous dispatch validation. A focused filesystem-backed regression first exits 1: the original outcome-input commit is traversed four times. The correction shares one bounded native observation across the read-only retained input, current child subject and verification-loop reads. Its final uncached object/reference fence completes before the existing two independent financial observations; reservation, authority, Lease, activation and headroom checks remain unchanged. No observation survives another validation call or a mutation.

The unchanged focused regression then exits 0 with exactly three input-commit reads, preserving the two independent financial reads. Expanded focused controller/native checks exit 0: two controller top-level tests and five native observation top-level tests execute, including mid-read catalog mutation, removal of an integration branch between calls, object/reference tampering, bounded reuse and validation-context cases. Controller package 20.546s / Stage package 155.773s. These reads create no Jobs or reservations. Raw RED/GREEN and focused logs remain in `/tmp/tide-stage-outcome-read-observation-20261004`. Required lint, normal testing, complete outcome timing and affected controller API qualification follow; the focused result does not close the watchdog finding. No manager image, runtime configuration, receipt, charge or production gate changes.

Required `make lint-fix` exits 0 / zero issues. Frozen source has 1,476 inputs, SHA256 `30c56fcc4cf24e1726774a35d246921348c7eb13b6f9410373b0ffac10baac10`; only the outcome dispatch implementation and new regression file differ from the previous snapshot. The fresh routing audit exits 0 and assigns all 2,628 entries exactly once: 2,199 unit / 282 Stage Git / 58 Stage lifecycle / 38 outcome / 49 Task / one controller API / one Layer A. Serial normal-unit, complete outcome and full controller API qualification begins under unchanged watchdogs, with source and owned-process tracking. Expanded focused results comprise seven top-level tests and eighteen subtests. Bounded evidence: `evidence/stage-outcome-read-observation.json`. Complete timing, remote CI and full runtime adoption remain open.

The correction's normal `make test` exits 0 in 378.486s: all 2,199 top-level tests / 2,482 subtests pass across 46 packages, zero skips/assertion failures/watchdogs. Actual `test-only` wall is 353.260s, exceeding the unchanged CI 300s budget; this is a passing unit run with failed CI timing, not a complete timing qualification. Four captured owned API/etcd processes exit naturally. All 1,476 canonical/frozen source inputs remain exact. Unit log SHA256 `ddbfed4178419ea10fb760cf10f74f5ffc98099d34663dc2f511b34c876f2730`. The complete 38-test outcome group starts at 16:02:11Z under the unchanged 20-minute watchdog, followed serially by the full controller API suite. Unit wall and outcome timing findings remain open without deadline changes or green-sample retries.

Read-only duration comparison observes six unchanged packages running 1.335–1.573 times their preceding qualification durations. The largest are `pkg/git` (111.896s → 174.455s) and `internal/budget` (77.626s → 122.116s). This common slowdown does not establish a cause. Source inspection confirms substantial native Git worktree/reference and financial verification-loop protocols still run in TEST-01, a semantic-routing lead to evaluate after the current frozen-source qualification. No further routing change or deadline adjustment is made. Runner tool session 92869 remains active; owned outcome make PID/PGID 44997. Poll that handle before starting any further heavy Go work. Private packet retains phase results, descendants, duration comparison and verified next-action source anchors. Full controller API follows the outcome group automatically; neither pending result is claimed as a pass.

### 2026-10-04 — Prepare complete routing for remaining native financial/Git protocols

While the frozen runtime qualification remains active, a private Makefile/CI/audit candidate routes the 76 `pkg/git` worktree/reference tests and nine `TestVerificationLoopAccounting` native-history tests into explicit TEST-02 groups. The nine financial tests take 67.320s in the observed unit run and exercise retained original archives, live roles, authority changes and independent observations. Ordinary budget tests remain in TEST-01. The candidate preserves the original deadlines, unit coverage merge, complete controller API selection and no-retry behavior.

The audit reuses the fresh 2,628-entry assignment inventory and exits 0: 2,114 unit / 282 Stage Git / 76 native Git / nine financial / 58 Stage lifecycle / 38 outcome / 49 Task / one controller API / one Layer A, every entry assigned once. Its first check correctly rejects a missing full `test-int` invocation, which is then included. Eight additional omission/duplication/unsupported-selector/nonexecuting-CI mutations each exit 1. Candidate YAML parsing, Python compilation and Make dry runs exit 0. Canonical Makefile, CI and audit source remain unchanged; no new group has executed and no improved timing is claimed. Candidate files and mutation results remain private at `/tmp/tide-stage-outcome-read-observation-20261004/routing-candidate`. Apply and freshly qualify only after the current outcome/API runner completes without source changes.

The full correction outcome group exits 2 in 1,216.974s: 37/38 top-level tests and 112 subtests pass, zero assertion failures/skips. The unchanged 20-minute watchdog stops the final `TestStageOutcomeUnstartedDeletionWriteCuts/pending_after=false`, five seconds into that subtest and seventeen seconds into its parent. Stack shows active retained Task acceptance/Git proof reads during unstarted deletion; no API/etcd fixtures start. All 1,476 source inputs remain exact. Log SHA256 `873cdabfa064125818972a3f2c04f659816edc24218d2b400abff70b24e521ca`. Earlier focused read/fence passes do not waive this incomplete tail test. Full controller API starts at 16:22:31Z, owned make PID/PGID 47350 under the same live runner session 92869.

Measured completed outcome families separate admission/activation (22 tests / 487.570s) from completion/settlement/deletion (sixteen required tests / fifteen completed / 695.350s before the final write-cut interruption). A complete, disjoint lifecycle partition under the unchanged watchdog is now justified alongside the pending native Git/financial routing. It must explicitly retain and execute the final unstarted deletion write-cut test; no partial prior result qualifies that test or the full outcome lifecycle. No canonical routing change is made while the controller API source snapshot is active.

### 2026-10-04 — Qualify current API source and apply complete native protocol routing

The full controller API suite exits 0 in 812.944s, package/Ginkgo 787.017s: all 453/453 specs pass, zero skips/pending/failures/watchdogs. Both owned API/etcd processes exit naturally; all 1,476 source inputs remain exact. Log SHA256 `c3784d1731d64aefa162fb1cdaf1ffe8595940473ffac0a800f79d0f89cb662c`. Original runner session 92869 exits 1 because the unit CI wall and complete outcome watchdog failed; the API pass does not erase those results.

After that runner exits, the private candidate is applied with before/candidate hashes verified and reversible backups. Nine TEST-02 groups retain all 2,628 inventory entries exactly once: 2,114 unit / 282 Stage Git / 76 native Git / nine financial / 58 Stage lifecycle / 22 outcome admission/activation / sixteen outcome completion/settlement/deletion / 49 Task / one controller API / one Layer A. All twelve omission/duplication/unsupported-selector/nonexecuting-CI mutations reject, including an explicit attempt to omit the unfinished deletion write-cut test. YAML/Python syntax and Make dry runs pass. Contributor, README and release guidance name the actual groups; deadlines, coverage merging, full API selection and no-retry behavior remain unchanged. Remote CI/branch-protection settings are not modified.

Frozen 1,476-input source SHA256 `d2624adebed0195113380330029bc5f69bea9d47b5b99120510de553fe3e49f7` changes only Makefile, CI, audit and three documentation files. All 1,040 Go inputs remain exact to the passing current API source; its recipe remains byte-identical. Stage Git's 676 Go inputs outside controller, module files and recipe remain exact to the completed 282-test / 1,064-subtest qualification; the Stage package/tests do not import controller. These carried subset proofs are retained. All other groups are being freshly qualified serially in private packet `/tmp/tide-stage-native-test-routing-20261004`, live tool session 60237.

The revised normal `make test` exits 0 in 155.034s: all 2,114 top-level tests / 2,352 subtests pass across 45 packages, zero skips/assertion failures/watchdogs. Timed `test-only` wall is 138.576s, within the unchanged CI 300s budget. Four owned API/etcd processes exit naturally, and all 1,476 canonical/frozen inputs remain exact. Unit log SHA256 `40056517eb28dc329453542483c2a682d3912792167b006b10b513bf0ac0253b`. The 85 reassigned native Git/financial tests are required in their new integration groups, rather than removed. Native Git starts at 16:49:03Z, owned make PID/PGID 51228; poll the existing runner before any further heavy work. All protocol-group exits, complete timing qualification, runtime adoption and production readiness remain pending.

Fresh native Git `make test-native-git-protocol` exits 0 in 133.430s: all 76 top-level tests / 97 subtests pass, zero skips/assertion failures/watchdogs. Log SHA256 `e8c7e9e6a57813aadc200fa0410625725b57364be4cbdaa0b2e6beda303b31e2`. Fresh financial `make test-financial-protocol` exits 0 in 63.052s: all nine top-level tests / 33 subtests pass, zero skips/assertion failures/watchdogs. Log SHA256 `edec170ee5263778cc0b88f343513779d27e5e7439eb915047613aeaa9f0d1e8`. No API/etcd servers start, and source remains exact. The reassigned groups execute exactly 85 top-level / 130 subtests, matching the difference between preceding and current unit results (2,199/2,482 → 2,114/2,352); no test is dropped. Stage lifecycle starts at 16:52:24Z, owned make PID/PGID 55781, followed by both complete outcome groups, Task and Layer A. Live runner session 60237 continues; all remaining qualification and full adoption requirements stay open.

Fresh Stage lifecycle `make test-controller-stage-protocol` exits 0 in 374.835s: all 58 top-level tests / 152 subtests pass, zero skips/assertion failures/watchdogs. No API/etcd servers start, and all 1,476 source inputs remain exact. Log SHA256 `4b047eeb5af431fbe281daf91962225409888259e3681f48659e5ee798238a34`. Outcome admission/activation starts at 16:58:42Z, owned make PID/PGID 56583, followed serially by all sixteen completion/settlement/deletion tests, Task and Layer A. Live runner session 60237 is retained. Complete timing and all runtime/workbench/adoption requirements remain open.

Fresh outcome admission/activation `make test-controller-outcome-protocol` exits 0 in 505.609s: all 22 top-level tests / 76 subtests pass, zero skips/assertion failures/watchdogs. No API/etcd servers start, and all 1,476 source inputs remain exact. Log SHA256 `c1637d8484ff2f3ab131c86bdee77563faf4a278807607adf42509120c6b8aa9`. All sixteen outcome completion/settlement/deletion tests start at 17:07:10Z, owned make PID/PGID 57563 under the original 20-minute watchdog; the interrupted final write-cut remains unqualified until it completes. Live runner session 60237 continues into Task and Layer A afterward. The next historical-check cleanup regression is prepared privately, not applied or executed: an original archived Unknown plus a current second check must retain late original Job cleanup without rewriting either receipt, archive or 137-cent fixture ledger. Canonical Go source stays frozen during qualification.

Fresh complete outcome settlement/deletion `make test-controller-outcome-completion` exits 0 in 710.251s: all sixteen top-level tests / 44 subtests pass, including `TestStageOutcomeUnstartedDeletionWriteCuts/pending_after=false`, zero skips/assertion failures/watchdogs. Log SHA256 `4cf4a9d2abc4a4dcda5b3d72a0434e40d53ac3bad33e900c2efbc20a5a0978c6`. Fresh Task `make test-controller-task-protocol` exits 0 in 63.170s: all 49 top-level tests / 216 subtests pass, zero skips/assertion failures/watchdogs; log SHA256 `c247e83ba776018b434de5655dee6acbea85b36e980ca8acb3271da0b16457df`. No API/etcd servers start for either group and the frozen source remains exact. Layer A starts at 17:20:11Z under runner session 60237. Current complete timing qualification awaits its exit and final source/process verification; remote CI, historical-check cleanup, A02 actual concurrency and all remaining adoption requirements remain open.

Final Layer A `make test-envtest` exits 2 in 96.102s: 62/62 specs execute, 61 pass and one fails, zero skips. `MS03 ... gates.milestone=approve` times out at `spec_conformance_test.go:414`: fixture Milestone B is Running rather than injected AwaitingApproval. Log SHA256 `037cfc0fa82637fed4f1c288288494440632573a73cef9ef22bdf16b1de68e6a`. Both owned API/etcd processes exit naturally and all frozen source inputs remain exact. Runner 60237 exits 1. Prior protocol passes do not waive this failure; investigate the fixture/controller status race before proceeding. Full adoption and remote CI remain open.

### 2026-10-04 — Synchronize the observed legacy approval fixture

Inspection finds MS03 injects AwaitingApproval after object existence while initial dispatch may still write Running. The existing GATE-04 fixture already waits for Running and its planner Job to avoid the same race. MS03 now observes both Running transitions and exact controller-owned Jobs before injecting its post-planner park, retaining its ten-second checks and original approval assertions. No controller, admission or production gate is changed. Focused integration exits 0: one of 62 specs executes and passes (61 focus skips), Ginkgo 9.717s/package 13.077s. Required lint exits 0/zero issues. Complete unit and all 62 Layer A checks run serially under session 39792.

The preceding 1,476-input manifest omitted the entire test tree; its source-exact result covered that implementation subset, not Layer A fixture inputs. The new private snapshot explicitly includes all 143 tracked/readable test inputs (1,619 total), source summary SHA256 `88913f229659d201ddab94375ad45b53432d5f450aeaecbee94b722b4d1fc33e`. All preceding implementation inputs remain exact. Before/after fixture hashes, focused result and bounded metadata are retained in `evidence/stage-ms03-fixture-synchronization.json`; raw logs and snapshots remain private. Full local qualification remains failed until the complete corrected-source checks finish. The original failure is retained.

Corrected-fixture serial qualification exits 0. Normal unit: 2,114 top-level / 2,352 subtests pass, zero skips/failures/watchdogs, overall 160.588s and test wall 144.440s within CI 300s; log SHA256 `70d915e8608e94f62c7fde779bd56b45d2910eb2d939ba3f5ebea893bdeda80c`. Full Layer A: all 62/62 specs pass without skips/failures, Ginkgo 68.496s/package 71.966s. All 1,619 canonical/frozen inputs remain exact and all six owned API/etcd processes exit naturally. Runner 39792 exits 0. All nine local integration groups are now qualified for this checkpoint using the recorded unchanged-subset proofs for unaffected groups; the prior Layer A failure remains retained. This is local testing qualification, not remote CI, runtime concurrency, full A01–A19 adoption or production readiness. Historical replacement cleanup is next.

### 2026-10-04 — Retain archived verifier cleanup after replacement

The prepared native-Git regression exits 1: a late original Unknown Job remains after preparing check attempt two with new admission disabled and the original parent absent. Archive-backed cleanup now precedes new Task admission and coordinated deletion, and rechecks history before accounting finalizer release. It reconstructs a detached original executor/check subject from immutable acknowledged input and archive, fences the current Task UID/resource version/membership/protection, and retains original Project Lease plus Job/Pod UID/version preconditions. It grants cleanup only; current admission/output identity remains strict, and neither charge nor receipt is rewritten. Per-Task loose-reference scans avoid reading every Project owner; packed refs retain byte/line bounds. Missing, duplicate or inconsistent predecessors hold progression.

The first green regression passes; expanded checks pass six top-level tests / 65 subtests, controller 29.319s and Stage 7.217s. They cover late Pods, deleting Jobs/Tasks, wrong owner/attempt/estimate, absent protection/reader/archive, archive/owner/Lease changes before deletion, lost committed deletion responses, changed executor subjects and current verifier work. Inspection replaces the synthetic clear-check executor fixture with the actual execution stores. Its first run correctly rejects an old check still in status after executor replacement; a separate new-fixture stale pointer prevents archiving its new executor. After matching the actual retained-receipt behavior and fixing the fixture pointer, both executor cases pass. The old receipt is treated historically when its executor differs; transport check counters remain sequential across executor replacement.

New real API case passes one of 454 specs (453 focus skips), Ginkgo 12.223s/package 16.642s. Normal reconciliation charges a missing started independent check 100 cents and archives it, then a second unreserved check is prepared. A real late Job deletion commits but its response is lost; replay retains current execution/check, the exact original archive and Project 137 cents with no pending usage. Deleting Task protection subsequently releases only after historical stopping proof. Executor output/37-cent charge are synthetic fixture evidence; no Pods/inference or workflow acceptance are claimed. Extracting the shared API fixture initially leaves a caller error variable undeclared; the build failure is corrected before the passing run. Private capture retains original Task/Project/Job UIDs and native archive. Bounded evidence: `evidence/stage-historical-check-cleanup.json`. Required lint/unit and broader current-source qualification follow; no manager image, runtime configuration or production gate changes. Full adoption remains active.

Required lint first exits 2 with two issues: deletion function complexity 31 (limit 30) and an unused shared-fixture assignment. Extracting the original-Project history step and removing that assignment preserves cleanup ordering; final `make lint-fix` exits 0/zero issues. The fresh actual Go routing audit assigns all 2,631 entries exactly once: 2,114 unit / 283 Stage Git / 76 native Git / nine financial / 58 Stage lifecycle / 22 outcome admission / sixteen outcome completion / 51 Task / one controller API / one Layer A. Frozen source has 1,620 inputs including all 143 test-tree inputs and 1,102 Go files; SHA256 `0bea5b7237fed08b224e73d873c7ae58c05825011c67d228508a882f3d41b365`. Eight prior input files change and one history helper is added; types, markers, Makefile, CI, frontend and development runtime remain unchanged. Serial qualification starts with `make test`, then full Task, financial, Layer A, full 454-spec controller API and all 283 Stage protocols under original watchdogs, with owned-process/source tracking. These pending results do not inherit prior passes for changed inputs or establish complete adoption.


Current historical-cleanup source qualification has now passed normal unit (2,114 top-level / 2,352 subtests across 45 packages; test wall 185.562s within unchanged CI 300s), full Task protocol (51 / 232), financial protocol (9 / 33), and all 62 Layer A specs without skips, failures or watchdogs. Each exits 0, all 1,620 frozen inputs remain exact, and owned API/etcd processes exit naturally. Exact hashes and counts are recorded in `evidence/stage-historical-check-cleanup.json`. Runner session 32205 continues with the complete 454-spec controller API suite, followed by all 283 Stage protocols. The remaining groups are pending, and this source has not been deployed to the development manager.

A fresh read-only observation of the existing workbench browser target renders six panes at 1440×960 and stays within 390 pixels on mobile, with zero runtime exceptions or HTTP failures. Actual Task selection still shows Project-wide roster rows, the headline masks the original Unknown verifier with TaskAcceptancePending, and role attribution remains unavailable. The displayed 17 cents / 140 tokens / one Unknown agree with the retained failed A02 ledger. Screenshots remain private; these observations establish a baseline for focused UI corrections, not acceptance of concurrency or the full workbench. The current progress report preserves the distinction between implemented behavior, local test qualification, deployed runtime evidence and full adoption.


### 2026-10-04 — Observe persistent workbench pin loss

Read-only browser interaction on the existing development target pins Budget to the original failed A02 Task, changes pane order and keyboard height, selects an accepted sibling, saves geometry and reloads. The original pin survives move and selection, but disappears on reload; named restoration recovers geometry without its pin. Component source confirms pins live only in Workbench memory and are absent from saved DockState. The first named-restore driver omitted re-entering its saved name after reload; its capture is retained, and the corrected driver proves geometry restoration. Both observe pin loss, zero runtime exceptions and zero HTTP failures. Original URL and affected local storage are restored; no API interception or backend writes occur. Bounded metadata is in `evidence/workbench-pin-persistence.json`; the actual after-reload screenshot has been visually inspected. The defect remains open; no frontend edit occurs while runner 32205 qualifies frozen implementation source.


Current historical-cleanup full controller API qualification exits 0 in 734.411s overall (Ginkgo 710.369s): all 454/454 specs pass with zero skips, pending specs, failures or watchdogs. All 1,620 frozen inputs remain exact, and both owned API/etcd processes exit naturally. Log SHA256 `18657f7ede0d4dfcf4ab973eecb7edc83a351f4557d6612f2ae89a0f580566a0`. Runner 32205 advances to all 283 Stage protocols at 18:29:24Z, owned make PID/PGID 69822. That final group is pending. A reversible three-file frontend pin-persistence candidate is prepared privately at `/tmp/tide-workbench-pin-persistence-20261004`; it is not applied or tested, and canonical implementation source remains frozen.


### 2026-10-04 — Retain original verifier retry boundary

Automatic approval review rejects a new full verifier Git-blob export because sensitivity/export authorization was not established; that export is left untouched. An already retained original input supplies the needed evidence without another cluster export: its SHA256 `48e2e439b5834d5bd6bc1b3561103f7222338a04799d13598be7424d05927f5b` exactly matches the original API receipt. Native resolved policy retains duration `12m0s`, 20 cents, zero quality repairs and three infrastructure attempts. The original first Task check starts at 12:19:36Z, so its prospective retry window ends 12:31:36Z; current time is well beyond that boundary. A metadata script first asserted API spelling `12m` against native normalized spelling `12m0s`; correcting that assertion leaves the actual duration unchanged. No attempt, clock, receipt or accounting is mutated. The historical A02 remains failed and must not be revived by resetting its window; fresh bounded runtime qualification follows implemented retry enforcement. Evidence: `evidence/stage-original-verifier-retry-window.json`.


The private pin-persistence candidate now carries immutable pin identity in DockState, uses that state in Workbench rendering, retains pins through presets/reset and named local saves, and rejects malformed/reassigned stored sources. The pre-change serialization regression fails as expected (one executed, four focus skips). Thirteen isolated layout/identity/Dock tests subsequently pass across three files in 4.80s. The first isolated copy omitted an existing legacy import; the new Dock fixture also observes Node’s unavailable Web Storage getter, including through window.localStorage. Correcting the copy and supplying the standard string-storage test boundary establishes the passing interactions without a production fallback. Candidate, before hashes and all intermediate logs remain private. Canonical frontend hashes are exact and the candidate remains unapplied; full frontend/typecheck/build and actual browser correction checks remain required.


Historical-cleanup serial runner 32205 is terminal, exit 1. Final Stage protocol exits 2 after 1210.027s overall: 266 top-level / 967 subtests pass before the original 20-minute package watchdog fires during `TestVerificationLoopRepairMemberRetryPreservesChargedHistory`. No assertion failure precedes the watchdog; the group is incomplete. All 1,620 frozen inputs remain exact; no API/etcd servers are owned by this group. Log SHA256 `f5e91683fcf35593c2baef205595bc09d1f8e03256df24c3b3669ac0cd7835e6`. Earlier lint, unit, Task, financial, 62-spec Layer A and 454-spec API passes remain valid within their scopes, but broader cleanup qualification fails. Retain the failure and investigate repeated native verification-loop reads; no watchdog increase or green-sample rerun is authorized by this result.


### 2026-10-04 — Apply pin persistence and retain full frontend qualification failure

After historical-cleanup runner 32205 exits, the five-file pin-persistence candidate is applied with reversible preimage backups. The repository frontend target installs pinned dependencies, then exits 2 because two new Testing Library role queries supply unsupported `exact` options. Removing those options preserves exact string role-name matching. Corrected `npm run build && npm run test` passes TypeScript and the production build, then exits 1: 48/52 files and 404/441 tests pass; 37 tests in existing App, view-switcher, NodeDetailPanel and ResizeHandle cases fail while accessing undefined localStorage in the current test runtime. New layout five and Dock two tests pass. The original failure and corrected full log remain private with hashes in `evidence/workbench-pin-persistence.json`. This does not establish a baseline-only cause or a qualified frontend suite. Embedded assets are not regenerated and no image is rolled out; actual browser pin correction remains pending. Full adoption stays active.


### 2026-10-04 — Qualify persisted pins with real rendered accounting

The existing ResizeHandle suite alone reproduces undefined localStorage (11/11 fail), excluding the new Dock tests as a necessary cause. Actual executable probes show root Node 22.22.1 but frontend-directory Node 26.0.0. Installed Vitest 1 skips window keys already present in Node, and its window alias points to that same global; the real exposed jsdom instance has working browser stores. Test setup now binds its actual local/session storage, and the Dock suite uses that storage instead of a Map boundary. Focused ResizeHandle/Dock passes 13/13. Established `make dashboard-frontend` exits 0: TypeScript/build and all 441 tests across 52 files pass, Vitest 44.64s. Embedded assets match and retain the telemetry marker. No runtime fallback, deadline, dependencies or Go inputs change. Prior typing/full-suite failures remain retained.

Frozen source has 1,621 inputs, SHA256 `72d3ebcd43bc8151fd03ee62a09b09f17ab34173e28bd1bcd1d88081e473a873`. Canonical binary/image build and Kind import exit 0, no overlays. Image `sha256:70a4a2e1ef3346e0e9dc6da41fa2c53efb192694722be7a08477be0bbc46c11c` becomes ready Pod UID `148c5e3b-93cb-4237-a774-e923dde231a3`; Deployment configuration is exact apart from image. Kind initially has about 98 MiB free; only unused Docker build cache older than one hour is removed (412.7 MB), preserving images, containers, volumes and runtime evidence. The manager is not rolled out.

The first Chrome interaction proves pin identity but screenshots reveal some data still loading; its private capture is retained rather than used to qualify rendered accounting. A strengthened check waits for exact native Project values at each capture. It exits 0 for pane movement, scope selection, keyboard geometry/reload, original Task pin reload, named restoration after explicit unpin, and reset. Pinned Budget renders 17 cents, zero reserved, one Unknown and 140 tokens; original pin and selected sibling identities remain distinct. Actual reload/named-restore screenshots are visually inspected. Zero HTTP failures/runtime exceptions; no backend mutation/interception. Original URL/affected storage are restored. All 20 retained Projects preserve complete budgets, spec hashes and native-reference counts/hashes. Scoped pin persistence is PASS in `evidence/workbench-pin-persistence.json`; full workbench, A02, remaining A01–A19/adoption/release and Stage watchdog remain open.


### 2026-10-04 — Measure and bound verification-loop read amplification

After pin runtime qualification, a private native repair-cohort regression reproduces repeated validation in `ReadVerificationLoop`: both independent reads request 669 encoded objects for 74 unique hashes, maximum 36 requests for one hash. The regression exits 1 on the original implementation. ReadVerificationLoop now shares the existing bounded read-only native observation within its synchronous reconstruction. Returned membership remains detached, every independent read starts fresh, and final uncached object/reference proofs plus original writer authority checks remain. Four top-level/nine subtests pass in 22.068s, including original charged repair-member retries and mutation/observation-boundary fences. Both corrected reads request 74 original objects once each; counts exclude the separate uncached boundary proof and do not establish total I/O or runtime timing.

The two-file Go correction is applied with preimage backup. Required lint is running; normal unit, complete Stage and financial protocols are prepared for serial execution under unchanged deadlines. The original 20-minute watchdog failure remains retained. No manager image, caps, charges, clocks or runtime configuration changes. Broader current-source and full adoption qualification remain pending. Evidence: `evidence/stage-verification-loop-read-boundaries.json`.

Required lint exits 0/zero issues. Fresh routing audit accounts for all 2,632 top-level entries exactly once, including all 284 Stage tests. Frozen source has 1,622 inputs, 1,103 Go files and all 143 test-tree inputs, SHA256 `ee2844f329947ab037e61b6bee1790aa5388277dd90c0204a8303789d5d95673`. Only the loop reader and new read-cost regression differ from the pin-qualified source. Serial normal unit, complete Stage and financial qualification starts under original deadlines, with exact source/process evidence. Manager/runtime and previous Stage watchdog evidence remain unchanged; broader qualification is pending.

Normal unit qualification exits 0: 2,114 top-level / 2,352 subtests across 45 packages, zero skips/failures/watchdogs. Test wall 194.527s stays inside CI 300s, overall 216.328s. All 1,622 frozen inputs remain exact and all four captured owned API/etcd processes exit naturally. Log SHA256 `1fb43db00fa41652d6d990c7535188ef68d00f758c6e598065140a2ae471baa0`. Complete 284-test Stage protocol begins 2026-10-04T19:30:23.725780+00:00 under the unchanged 20-minute watchdog, followed by financial; runner tool session 88118 remains live. Broad protocol/runtime and full adoption qualification remain pending.


## 2026-10-04 — checkpoint priority and complete Stage timeout retained

The user requested safe Git checkpoints, one short current acceptance matrix, then concurrent execution through acceptance qualified from a reproducible repository build with development overlays reconciled, followed by a representative coding workflow measuring accepted output, human intervention, elapsed time and complete cost. [Current acceptance](current-acceptance.md) is the concise current view; [checkpoint limits and next deliveries](checkpoint-and-next-deliveries.md) records the bounded exit criteria. The full adoption goal remains open.

The current 1,622-input source remained byte-exact during `make test-stage-protocol`. It exited 2 at the unchanged 20-minute watchdog on 2026-10-04T19:50:36.073561Z: 227 top-level passes, 705 subtest passes, zero skips, no completed package pass; 57 selected top-level tests did not complete. The active case at timeout was `TestTaskContainingAdmission/valid/accepted_prerequisite_selects_integrated_base/check_retention/conflicting_charge`. Overall elapsed 1209.678s; package 1201.891s. Log SHA256 `4f0a5f23ba72b71b39e997f674ab8bd8880ea3d0db7208ced5372fc297aa1e9d`. Financial requalification started afterward in the same serial runner. The repeated-read correction has focused PASS and ordinary lint/unit PASS, but complete Stage qualification is FAIL. No test selection, timeout, production gate, reservation, accounting archive or old verification deadline was weakened.

Before Git mutations, `/tmp/tide-git-checkpoint-20261004` captured base HEAD, full status, binary-capable tracked patch and hash/size inventory of 2,741 changed regular files. Runtime and workbench staging lists contain 626 and 89 paths respectively. Local configuration, raw runtime archives, nested worktrees, caches, binaries, prompts and unrelated planning changes remain in place. The only source pattern-audit hit was an existing credential-scanner test fixture already present in base HEAD; values were not emitted. Documentation pattern scan found no hits. This is a preservation checkpoint, not a secret-free attestation of excluded private archives or broad runtime qualification.

Financial requalification finished at 2026-10-04T19:51:54.206152Z with exit 0: 9 top-level / 33 subtests, one package, zero skips/failures, 74.413s overall, byte-exact source. Log SHA256 `c276ca14755f2b206d1ac35064fb6f2434f16c311ca2cd589006bb49dff10995`. The serial runner exited 1 overall because the complete Stage group timed out.

The initial runtime checkpoint commit failed its actual chart-reproducibility hook (`make verify-chart-reproducible`, exit 2), which regenerated five chart files. Hook-modified bytes were saved under the private preservation packet and original chart/source bytes restored from the pre-checkpoint index/snapshot. All 1,622 qualified inputs matched again. The preservation commit records an explicit one-command `SKIP=chart-reproducibility` exception to capture the original state; the hook configuration remains unchanged, no remote push occurs, and this does not close packaging qualification. Four pre-existing trailing-whitespace lines in the untracked generated Stage chart are retained. This failure must be reconciled before repository-build qualification.

Local preservation branch `checkpoint/tide-stage-adoption-20261004` now contains runtime checkpoint `25fc4b61` (626 paths) and workbench checkpoint `2abc7e88` (89 paths). Base `main` remains `cf773f385afe5e05bf0f27724937d89cfba806bf`; no remote push. The index file sets were checked against the explicit staging lists and all qualified input bytes verified unchanged. Workbench diff-check additionally reports three Markdown hard-break lines in the existing fixture README; their bytes were preserved. Maintained documentation and eight inspected bounded evidence summaries form the next checkpoint; historical raw archives remain local and unchanged.


## 2026-10-04 — replace development source overlays with explicit isolated configuration

The preservation branch remains fixed at `ee6b67a8`; ongoing work moved to `refactor/stage-concurrency-qualification`. Its clean Git archive compiled the host manager with zero overlays. The binary rejected `--development-stage-runtime` with exit 2, establishing the missing configuration. The repository now provides that false-default flag and requires a valid nonempty `--watch-namespace` before manager construction. Project/root admission, Stage planning/outcomes and Task dispatch use the same opt-in; installed Project/Stage/Task webhook validators use the exact namespace. Foreign new/material admission remains held while metadata/status settlement recovery and legacy admission remain available. Native provider/model/pinned image/caps validation is retained; `TIDE_VERIFIER_IMAGE` replaces the fixture image source overlay. Fresh namespace qualification retires the historical UID allowlists without altering retained runs.

Focused checks: 4 top-level / 3 subtests PASS, including empty-scope rejection, namespace boundary, authoritative parent/Project identity, recovery writes and existing namespace-scoped reservation reconstruction. Initial lint failed two line-length checks; wrapping those lines corrected them. Final `make lint-fix` exited 0 with zero issues. `make helm` regenerated five stale chart files and three Stage role templates through supported generators; original chart bytes were backed up and operator values stayed exact. `make helm-lint-validate helm-rbac-assert` exited 0; template rendering and dashboard read-only RBAC floor/ceiling passed.

Frozen source: 1,642 entries / 1,106 Go inputs / 143 test-tree inputs, SHA256 `90f5d477d2b03479180b167c296a81ddf992f9e56159ea04fdb47681abad4b6f`. `make test` exited 0 at 2026-10-04T20:25:15.731554Z: 2,116 top-level / 2,355 subtests in 45 packages, zero skips/failures/timeouts; overall 234.865s, unit wall 209.723s within unchanged CI 300s. Four owned API/etcd processes exited naturally. Source bytes stayed exact. Test log SHA256 `7f99d35f0c117ee112c65f8492fad3f4987aba974a0312708810dfc33a626406`. The exact earlier parallel inference fixture is already committed at `hack/probe-inference/inference_fixture.py` (SHA256 `f8714592871e1fa85f5211c613a3ee1e4950a7547001856e2381d0fbeef6fbe4`); it needs no private source patch.

Full Stage watchdog failure remains open; no repeated broad Stage run without a correction to its observed cost. Repository image build, live scoped opt-in, actual overlap/acceptance, complete accounting and browser checks remain pending. This does not establish full Stage adoption or production readiness.

`014c27b334e326148feb0ab47ff716b39515ba42` commits the development configuration and regenerated charts on the continuation branch. The normal chart-reproducibility commit hook PASSed without a skip. The exact-once tier audit selected 2,634 top-level tests (unit 2,116; all other tier counts unchanged). A clean Git archive of that revision matches 1,639 qualification entries; three ignored frontend output files are absent and match their committed embedded counterparts. `make docker-build IMG=tide-stage-qualified-manager:014c27b3`, with `DOCKER_DEFAULT_PLATFORM=linux/amd64`, is now running from `/tmp/tide-stage-development-config-20261004/clean-source`; it uses the repository Dockerfile and its pinned public build inputs, with zero Go overlays and no earlier development-image base. Manager build result and image identity remain pending.

The repository manager image build exited 2 at 2026-10-04T20:41:26.634759Z after 461.211s. Docker fetched the pinned Go input and public module dependencies, then compilation failed with `no space left on device` while writing Go package archives. No manager image was produced or deployed. Log SHA256 `66c84f23f3086e1fe17a1a2c91276cb1ae21859e82cf38a6ece22e579db7dcec`. This is a failed clean repository-build qualification, retained rather than replaced by a host-built thin image. Docker/host disk and regenerable build-cache inspection follows; containers, volumes, images and prior runtime evidence remain protected. Canonical deterministic inference fixture unit checks passed all eight tests in 18.529s, independently of runtime acceptance.


### 2026-10-04 — bounded Docker cache cleanup preserves runtime, capacity still exhausted

After the clean repository manager build failed, Docker reported a 59 GB filesystem at 100% use with zero available space. The build-cache audit found only three unshared reclaimable records older than one hour, approximately 85.12 MB in total. `docker builder prune --force --filter until=1h` exited 0 and reclaimed 85.12 MB. Pre/post identity sets and hashes prove all 152 unique Docker image IDs, three container IDs and 13 volume names were preserved exactly. The filesystem still reports zero available space. No image, container or volume deletion, Docker restart or blind build retry occurred. Private audit, cleanup log, post-cleanup disk observation and identity comparisons remain in `/tmp/tide-stage-development-config-20261004`; the bounded public summary is added to `evidence/stage-development-configuration.json`.

The next build attempt requires sufficient capacity while preserving the existing runtime and evidence. The first clean-build failure remains binding; host compilation and the passing focused/unit/Helm checks do not replace image or runtime qualification. User priorities 1–2 have local preservation checkpoints and one maintained current matrix. Priority 3 remains the bounded concurrent-execution-through-acceptance milestone; priority 4 has explicit source-overlay reconciliation but failed image qualification. Priority 5 remains a subsequent representative real coding workflow with accepted output, complete human intervention, elapsed time and cost measurement. No adoption or production completion is claimed.


### 2026-10-04 — restore build capacity, retain workbench WAL failure and recover before qualification

The capacity investigation established both dedicated Kind clusters had zero active Jobs; four original Stage Jobs were suspended. Before maintenance, bounded snapshots captured all 100 TIDE object identities/spec hashes/financial state/native-reference hashes, all 127 Job UIDs, 152 Docker image IDs, three containers and 13 volumes. Docker Desktop disk allocation increased by 8,192 MiB (61,035 → 69,227 MiB), changing only DiskSizeMiB with a private settings backup. Controlled stop/start exited 0 (22.144s / 10.448s). The Stage API recovered. The workbench-read cluster failed etcd startup with `walpb: crc mismatch`; this is retained as an observed maintenance recovery failure, not attributed to a proven cause or erased by later success.

Only the failed workbench kubelet was paused. Its complete original etcd directory and unchanged static manifest were copied within the original volume. Original/copied backend SHA256 `b139068a2dc4e345607fc7acfa4b1f70c24ce08a729322d4a16f951146fd2cda`; backend revision 2,156,206, 324 keys. A read-only tool-image mount failed; recovery executables were instead extracted from the existing public etcd 3.6.6 image. An isolated localhost-only candidate restored the backend using revision bump 1,000,000,000 and mark-compacted, consistent with upstream Kubernetes recovery guidance. The candidate exactly matched all three workbench TIDE object UIDs/specs/financial state/native-reference hashes and contained all five original Job UIDs. Its owned process stopped cleanly. A second restore used the original member name/peer addresses; the failed live directory was retained, the new directory activated, and the unchanged manifest/kubelet resumed. Both APIs then passed readiness. Post-maintenance comparisons matched all 100 TIDE records, all 127 Job UIDs, and all original Docker identities. This proves the stated retained TIDE/Job scope; unapplied WAL preservation and equality of every Kubernetes key are not claimed. Neither the original default-parallel etcd finding nor F-93 is closed by this recovery.

The same clean repository manager build then exited 0 in 36.607s, retaining the initial 461.211s disk-full failure separately. Manager configuration image ID `sha256:28e5c12978b08363b11c2e6f5b89721b76fa23ef0d27ae5de3aa55f7b0b20222`; embedded compiler Go 1.26.4, linux/amd64, CGO disabled. Network-isolated image checks pass help/flag presence and missing/invalid namespace rejection (expected exits 0/1/1); runtime UID/GID 65532:1000 and Git 2.47.3. Dashboard repository Dockerfile exits 0 in 117.722s after fresh npm-ci/TypeScript/Vite build; worker/verifier, credential proxy, push, reporter and Git HTTP server builds all exit 0 from the same zero-overlay archive. Worker imports pass with UID 1000, Python 3.13.14, Go 1.26.5, Git 2.39.5 and 79 captured installed packages. Cache reuse does not introduce an older development-image base; byte-identical rebuilt images and snapshot-pinned OS package repositories are not demonstrated.

All seven new images loaded into `tide-stage-check-20261001` (exit 0, 110.718s). Local imports initially had no CRI RepoDigests; actual containerd manifest digests were captured and explicit digest aliases created only for the new qualification references. The first inspecti probe used misplaced CLI output flags and failed; inspecting actual help corrected the syntax. Every digest alias then resolved through CRI to its exact built configuration image ID. Worker manifest equals the prior canonical worker digest `e196dc9e0c4962f478e172562e220e34663e9d6c7f56572876d206dde9da2cb9`. Post-load original image IDs remain a subset of the 157 current IDs; all containers/volumes, retained TIDE state and Job UIDs are exact. Host CLI initial build failed sandbox access to the existing Go cache; the same clean-source build with approved cache access exits 0 in 41.529s using Go 1.26.3, binary SHA256 `da67e4598005cfd4ae8185cb575d76fc18845ff9ae542416aab8174688ddcb2b`. Go environment has no overlay flags or external workspace; a textual /tmp versus /private/tmp path comparison initially failed, then canonical-path comparison established the archive module identity. The owned dashboard forward is restored on 8106; original manager/dashboard deployment UIDs and images remain unchanged.

Bounded evidence: `evidence/stage-repository-build-qualification.json`. Frozen 1,642-entry canonical source remains exact. New namespace installation and concurrent runtime acceptance remain the next bounded work, followed by the representative coding case study. Complete Stage watchdog qualification, A02/A13/A15 failures, remaining A01–A19/adoption/release, F-93 and default-parallel etcd requirements remain open. No production deployment or goal completion is claimed.


### 2026-10-04 — isolated clean-image installation, endpoint configuration correction and retained first-run failure

The seven repository images and clean CLI from `014c27b3` now back a fresh `stage-qualified-014c27b3` namespace in the dedicated Stage Kind cluster. Fresh workspace/Git PVCs, signing material, TLS, deterministic fixture and Git seed preserve the original namespaces. Project/Stage/Task live schemas match repository hashes exactly. Automatic approval review rejected the first proposed installation before execution because its ClusterRoleBinding expanded persistent cluster-wide privilege. The revised installation has zero ClusterRoleBindings, a namespaced RoleBinding to the unchanged existing manager role, and exact new-namespace selectors on webhook registrations; that safer revision was approved and created 22 resources, exit 0 in 1.528s. Manager/inference/Git readiness checks pass. Impersonated manager checks permit new-namespace Project listing and Secret reads, reject the original namespace and reject ClusterRoleBinding creation. Server dry-run reaches the Stage webhook and rejects a missing immutable Project identity; no invalid Stage is persisted.

The clean CLI creates Project `repository-a01-two-1791150954`, UID `5ea7b15d-51ba-46d8-a1ef-4772759171f0`, at 21:55:57Z. Workspace and clone finish, and root Stage `fe3646ee-fcc8-4a5f-848e-7b83c36c912f` receives sealed root membership. Initial planner observations mostly report lease contention. Captured intermediate conditions reveal a configuration mistake: profiles retained the old `stage-first` namespace grant despite new URLs. Revision `repository-014c27b3-r2` restricts all three profiles to the new namespace; only the new manager rolls out, with identical source/image and unchanged Project spec, caps and clocks. Live grant checks pass. No intent, reservation or execution existed before this correction. The private installation preparer is corrected for both namespace grants and namespaced RBAC; original rejected/initial manifests remain retained.

Planner intent is then recorded at 22:05:46Z, reserved at 22:05:47Z and dispatch marked at 22:05:48Z. Endpoint admission fails at 22:05:50Z because an uncached Job list is still cluster-wide; the namespace-only service account correctly denies it. No planner Job or Task is created. Missing original unbound-Job recovery settles the immutable planner attempt `tide-stage-plan-fc6dcacc7f2fb5d1a53e2dd67a24d5e372b58022` Unknown, 10 conservative cents and one unknown dispatch, with no pending usage. The run FAIL is binding. No deadline, cap, attempt or native charge is reset. After capturing the settled failure, only the exact owned observer process is stopped (SIGTERM -15; enclosing capture exit 241); runtime objects remain untouched.

A focused source correction makes endpoint admission use the existing installation-scoped inventory options, rejects named endpoint Jobs/preflight requests outside that scope, and leaves empty-scope cluster installations global. The initial cross-role regression fails for planner/executor/verifier with the same unscoped inventory error. Subsequent regression setup exposed missing controlling identities and then an invalid Task planner owner; role-correct Project/Task identities resolve those fixture failures without weakening production accounting checks. Focused admission, recovery/capacity and unsettled-charge checks now pass. Required lint/unit checks and a new clean-source manager rebuild are pending; existing `014c27b3` images do not contain this correction. Fresh A01 and A02 must follow with new execution identity. Bounded evidence: `evidence/stage-clean-runtime-qualification.json`. Full adoption and production readiness remain open.


Endpoint namespace correction qualification finishes on frozen 1,642-entry source SHA256 `d1bdf770e08ff5f32aee6e00ccba522f413bd1348c9b175bfe00487640496820`: focused 5 top-level / 17 subtests pass with zero skips; `make lint-fix` exits 0 with zero issues (225.205s including custom tool rebuild). `make test` exits 0 at 22:19:08.731673Z, overall 217.840s, unit wall 202.165s within the unchanged 300s CI bound; 2,117 top-level / 2,358 subtests in 45 packages, no skips/failures/watchdogs. Four owned API/etcd processes exit naturally and source bytes remain exact. Unit log SHA256 `28c1153f94b8b74e7411b5771f3fa3890eb88be7a833bd1434a9163763d98d15`. Exact-once tier routing passes 2,635 top-level tests; a nonfatal sandbox cache-write warning is retained in its log. This does not qualify the original failed runtime, a rebuilt manager, fresh concurrent acceptance or the unchanged outstanding complete Stage watchdog finding.


`1b11959f912ae1c99f343dcb72528dca9d82397e` checkpoints exactly eight reviewed paths; the normal commit hook runs with no explicit skip, and its chart checks naturally have no applicable paths. The unchanged charts retain their earlier `014c27b3` reproducibility qualification. Three unrelated planning-file hashes remain exact and the index is empty. Clean Git archive SHA256 `d23fcaef7e6d0d64798700a58a65d0d741c0ed37fc4beb683f646da70195d745` matches 1,639 source entries; three ignored frontend outputs are absent with exact embedded counterparts. All seven repository Dockerfile builds pass on this archive: manager 109.645s, dashboard 28.859s, worker 2.420s, credproxy 2.007s, push 1.464s, reporter 1.980s, Git HTTP 0.997s. The five unchanged companion image configuration IDs exactly match prior builds; manager/dashboard change. CLI clean build passes in 40.310s and retains SHA256 `da67e4598005cfd4ae8185cb575d76fc18845ff9ae542416aab8174688ddcb2b`. Only changed manager/dashboard images need importing (34.029s, exit 0); all seven digest references resolve through CRI to their exact built configuration ID. Cache reuse and identical five image IDs do not establish universal byte-identical reproducibility or pinned OS repository snapshots.

The qualification manager alone rolls out, exit 0 in 2.722s, to `docker.io/library/tide-stage-qualified-manager@sha256:fefd84ceeb76b32ab14d62e11790abc2681589a7a0332c021899b15056f414ac`; Deployment UID remains `06067e0c-8e39-4351-aeff-ac3cdd84fbef`, new Pod UID `a73f93c4-d694-492b-a323-eead30f24ba6`. Original deployments, endpoint policy, caps and failed attempts remain retained. Fresh CLI creates `repository-a01-two-1791152957`, UID `74d04e24-e649-4e0e-b2b2-8994cfd41362`, at 22:30:05Z (exit 0, 3.109s). Its planner Job is created and Running, passing the previous denied inventory boundary. Acceptance, complete accounting and browser correlation remain pending; this is not an A01 or concurrency PASS. The original failed clean run remains immutable.


Fresh corrected A01 now has native `TaskAccepted` for its first Task and a dependent execution intent requested after that acceptance transition. API condition/attempt identity evidence is retained in the runtime summary; first execution/check are Completed with exact charges, and the dependent checker/root outcome remain pending. This partial dependency release does not establish full A01 acceptance or concurrency.


Both fresh A01 Tasks now have current-generation native `TaskAccepted`, two executor and two checker settlements, plus the planner charge: Project total five fixture cents, zero unknown dispatches and no pending usage. The root has no independent outcome intent yet and still displays the earlier child-missing-execution hold. A read-only typed API probe from clean `1b11959f` confirms both Tasks currently have Project references and execution records, so the displayed missing-execution message describes an earlier observation. Repeated Stage lease-contention errors occurred during Task progression; current admission leases are released. Root reconciliation/backoff and current outcome preparation require further observation before attributing the hold to a specific cause. The observer remains running within its original bound; no workload restart, deadline/cap reset, state rewrite or acceptance assertion occurs. A01 stays unqualified for complete clean-runtime acceptance, and A02 remains next.


### 2026-10-04 — Clean A01 native acceptance and parent contention diagnosis

The original corrected zero-overlay A01 observer (tool session 1442) completed
with exit 0, without a runtime restart, UID patch, cap increase or clock reset.
On repository source `1b11959f`, both current-generation Tasks accepted, then
root Stage `29353d62-8ceb-42b0-b49a-a2b2ec60c9ad` accepted at 22:53:51 UTC
and Project `74d04e24-e649-4e0e-b2b2-8994cfd41362` accepted at 22:53:52.
All six original roles are Completed and settled at one fixture cent each;
Project accounting is exactly 6 cents / 120 tokens, zero Unknown executions
and no pending usage. Second Task intent (22:33:17) and reservation (22:33:25)
follow first Task acceptance (22:33:15). The retained summary is
[evidence/stage-clean-a01-direct-two.json](evidence/stage-clean-a01-direct-two.json),
including all six Job/Pod identities, image digests, native input/output refs,
terminal usage, conditions and hashes of 712 private observations.

Elapsed time from Project creation to acceptance is 1,427 seconds. The parent
last returned raw Lease contention at 22:35:29; outcome intent resumed natively
at 22:52:11, 1,002 seconds later. Its prior missing-Task-execution condition was
stale: an authoritative typed read already showed both execution records.
The manager stayed Ready with zero restarts and the exact qualified image.
The configured metrics endpoint is disabled; a read-only API proxy metrics
probe returned connection refused and supplies no reconciliation metric proof.
Source inspection shows planner recovery and publication return plain admission
Lease contention as errors; controller-runtime allows maximum 1,000-second
failure backoff. The timing and held-Lease regression support this diagnosis.
No current nil-execution defect or runtime restart is inferred.

Focused command:
`go test -count=1 -json ./internal/controller -run '^TestStagePlannerRecovery(RetriesLeaseContention|PreservesJoinedContentionFailure)$'`.
Before correction, exit 1: the bounded retry regression FAILed with raw
`project admission lease is held by another worker`; the joined-error guard
PASSed. Private log:
`/tmp/tide-stage-endpoint-namespace-20261004/planner-contention-red.jsonl`.
A focused correction converts only the exact contention sentinel in planner
recovery/publication into a one-second, nil-error retry. Joined cleanup/recovery
failures remain errors. This is separate, not yet qualified source; the accepted
run used the earlier `1b11959f` image throughout.

A sandboxed follow-up reached the intended retry behavior, then held outcome
preparation because the retained Git fixture could not keep its required shared
group permissions. The pre-existing settled-planner continuation test held at
the same point. Those runs are failures, not green evidence; their private logs
are retained. The same focused checks are being verified with filesystem
permissions available, without weakening the production permission fence.

Qualification limits: fresh browser correlation is NOT RUN. All six worker
stdout captures are zero bytes; terminal messages and immutable receipts prove
execution but do not establish complete log-source coverage. Fixture prices
are not provider billing or a representative coding benchmark. This serial
fixture establishes no independent executor overlap. Initial clean failure and
historical overlaid acceptance remain intact. A02, complete A01 browser checks,
full Stage-suite watchdog, other A01–A19 procedures and release requirements
remain open.


Focused verification with the required filesystem permissions completed with
exit 0: 4 top-level tests / 5 subtests, zero skips, 10.775s package time.
The exact selector also exercised continuation after settled planner recovery
and all five unarchived-historical-planner rejection cases.
`planner-contention-green-unsandboxed.jsonl` SHA256:
`d75d200be8ee00d6de3b1a5187c9d71f1b696d9f860bf53b14da822ad0f05d39`.
Both the RED and permission-limited failures remain retained privately.
Repository lint and unit qualification for this focused source are still pending.


The contention correction passed required `make lint-fix` (exit 0, zero issues,
189.212s including custom linter rebuild) and `make test` (exit 0, 154.763s total;
unit phase 139.539s within the unchanged 300s CI bound). Executed: 2,117 top-level
tests / 2,358 subtests / 45 packages, zero skips/failures/watchdog timeouts.
All four observed owned API/etcd servers exited naturally. Frozen source stayed
exact: 1,643 entries, manifest SHA256
`7ac51e1505ccce395c704a009ce900c329d2457d1e0ad7bfd545d0601ec9b3e5`.
Unit log SHA256 `7025ba43b415db2df1d51994c7c000c70b1da996f1c2f9badee33ce666032cc4`.
[evidence/stage-planner-contention.json](evidence/stage-planner-contention.json)
keeps RED, permission-limited failures, focused PASS and lint/unit results separate.
The new Stage regressions are excluded from ordinary unit by the existing tier
selectors and executed by the recorded focused command; unit does not replace
that evidence. Full Stage-suite qualification remains failed at its earlier
watchdog. Test routing audit is in progress. A fresh clean build and runtime
qualification of this correction have not yet run.


Test routing audit completed with exit 0: 2,637 top-level tests assigned completely
and disjointly; both new regressions belong to `test-controller-stage-protocol`
(60 top-level tests in that tier). This inventory check executes no runtime
acceptance scenarios and does not turn the earlier full Stage failure into PASS.
The reviewed source correction and its bounded evidence are ready for a local
checkpoint; no push or production deployment is implied.


### 2026-10-04 — Contention correction clean rebuild and fresh A02 start

Local checkpoint `a0fbf612a495da72346cb8660f53e0c9b9d09ba6` preserves the
focused source correction, regressions and qualification. Normal commit hooks
ran; chart hooks were naturally inapplicable, with no explicit skip. Only the
three unrelated planning edits remain tracked modifications, and their captured
hashes are exact. The earlier clean native A01 result is preserved separately in
`06ea7d24`; the original preservation branch remains unchanged.

A fresh Git archive of `a0fbf612` matches all 1,640 committed qualification
inputs; three established ignored dashboard/web/dist files are absent, while
committed embedded outputs match. Archive SHA256:
`bb920115acd1127fa5a4c50b970cfa8c1a8b1d8bc9e1f2c60b7319cfc39d276f`.
The initial archive check used the wrong output-directory prefix and stopped
before build-script preparation; an attempted invocation found no script and
ran no build. The check was corrected against the previous verified ignored-file
list, without adding overlays or altering source.

All seven serial repository Dockerfile builds PASS: manager 81.608s,
dashboard 25.635s, worker 1.729s, credproxy 1.531s, push 1.393s, reporter 1.761s,
Git HTTP 0.961s. Five companion config identities match the preceding clean
build. Host CLI from the same archive PASSes in 56.032s, Go 1.26.3 darwin/amd64,
SHA256 `da67e4598005cfd4ae8185cb575d76fc18845ff9ae542416aab8174688ddcb2b`.
Only changed manager/dashboard images were loaded into the dedicated Kind
cluster (exit 0, 36.757s); all seven runtime manifest/config identities verify
through CRI. Zero development overlays or historical image bases were used.
Cache-assisted procedure reproducibility is proven at this scope; universally
byte-identical rebuilds and snapshot-pinned OS package repositories are not.

Only isolated Deployment UID `06067e0c-8e39-4351-aeff-ac3cdd84fbef` was updated.
Its new Ready Pod `stage-manager-77bc796ccd-kxhzm`, UID
`64b4c770-8e8a-4f1e-ba17-ec1c3296f194`, has zero restarts and exact clean image
`docker.io/library/tide-stage-qualified-manager@sha256:60a6b515442e7cc64569bb65fd14e142b1966cb5bdf663d6ef6e96b5bc007042`.
Explicit development opt-in, namespace boundary, policies, profiles and volumes
remain in place. Original deployments and their historical records are retained.

Fresh A02 Project `repository-a02-parallel-1791155808`, UID
`cc414d97-adaa-4a88-a875-603f9a4e4246`, was created at 23:17:32 UTC through the
clean CLI (exit 0, 3.462s). The unchanged canonical inference fixture and parallel
template retain Project cap 200 cents, Stage verification 20 cents / 12 minutes,
zero quality repairs and existing worker clocks. No UID allowlist patch was
performed. The retained observer captures actual Jobs/Pods/conditions and exits
unsuccessfully on settled Unknown; its original 1,200 x 2-second bound remains.
Expected structure without retries is four Stages, three Tasks, fourteen roles
and 14 fixture cents / 280 tokens, but these are prospective assertions, not
observed acceptance. Actual executor overlap, accepted branch/dependency hold,
pinned verifier base, exact charges and root/Project acceptance must still pass.
Fresh browser correlation is NOT RUN. Build/runtime-start evidence is in
[evidence/stage-planner-contention.json](evidence/stage-planner-contention.json);
private observations are at
`/tmp/tide-stage-planner-contention-20261004/a02-parallel`.


### 2026-10-04 — Fresh clean A02 FAIL: serial executors and stale integration candidate

The fresh `a0fbf612` run fails the required positive worker overlap. First
executor `tide-stage-task-3c9c7e7c22521f478c92fdeb1e504284b86cc077`,
Task UID `f5efd440-cc21-43eb-80be-9ff61d090f3f`, Job UID
`beaf61dd-e916-44ec-85d6-c46883f80c29`, Pod UID
`24cd3074-162e-4853-9220-a8a93b465af2`, ran its subagent container
23:22:44–23:23:20 UTC. Third executor
`tide-stage-task-b06ce3358c00f75f0e75577e0e4d3af42f78c820`, Task UID
`18fecfba-e4a4-48c1-8863-5beddec6612a`, Job UID
`8718e32e-37bb-4297-a012-f8979651d757`, Pod UID
`f68c3855-11c5-4e9c-9b68-715bfad89ccb`, started at 23:23:25. The
five-second gap makes this criterion FAIL regardless of eventual acceptance.
Task intents were requested at 23:22:03 and 23:22:41; original creation intents
at 23:22:17 and 23:22:56. Protected Job activation and startup consumed the
remaining interval. Capacity configuration alone did not deliver concurrency.

Both executors and both independent checks completed and settled. First Task
accepted; third Task acceptance repeatedly fails with the exact manager error
`project integration head changed; checkpoint requires new independent checks`.
The current Task condition still shows an earlier Lease conflict, so it does
not expose the present acceptance blocker. The checked input/output refs and
paid evidence are retained. `TaskAcceptancePublisher.publish` rejects a head
that differs from the checked base and does not contain the checked integration
candidate. That publication fence must remain; the missing bounded recheck path
needs correction rather than promotion of an unchecked combination. Exact Git
head/base SHA comparison was not collected; the source-conditional manager
failure establishes the mismatch at this scope.

The fixture currently has four Stages and three Tasks. All eight admitted roles
are Completed and exactly settled: 8 fixture cents / 160 tokens, no Unknown or
pending usage, no active owned Jobs. Dependent Task
`c9f8a616-5370-46eb-8d82-da0900b28fd1` still has no execution intent or reservation.
No parent or Project acceptance is claimed. Namespace API inspection also finds
zero Milestone, Phase or Plan resources; no placeholder containers were created.
The bounded public summary
[evidence/stage-clean-a02-concurrency.json](evidence/stage-clean-a02-concurrency.json)
retains all eight native role/input/output identities, Job/Pod image and timing,
charges, exact failure and limitations.

After those irreversible fixture criteria failed and all admitted roles settled,
only the exact owned evidence observer PID 13924 was verified and SIGTERM'ed.
The enclosing tool session 11040 exited 241; observer result is -15. This is an
intentional failed-procedure capture, not a watchdog PASS or proof of terminal
Project/Stage state. No runtime resource, original execution, cap, clock or paid
record was changed by stopping that observer. The failed live resources remain
available for inspection and their normal recovery semantics.

Reassessment: multiple parallel fixtures now lack actual executor overlap.
Do not rerun unchanged merely to obtain a different timing sample. Next work is
to measure Lease-held preparation/binding/activation costs and repeated witness
reads, then implement and qualify bounded independent rechecking after sibling
integration advancement. Task dispatch already has a one-second contention
retry; blindly repeating the Stage timer correction there is insufficient.
The manager's controller-runtime configuration disables ordinary client QPS
throttling by default; the explicit 10-QPS ledger config belongs only to optional
MCP registration, which this fixture does not use. A QPS increase is therefore
not an evidenced fix. Preserve all final uncached write fences, original retry
windows/budgets, prior paid check archives and independent acceptance.
Fresh browser correlation, the representative coding workflow and the rest of
A01–A19/full adoption remain open. No additional source correction has been
applied to the failed A02 run.


## 2026-10-04 — Suspended-Job contention correction and measured admission reads

Continuation from `110b18c5`; full adoption and the next concurrent-acceptance
milestone remain open. No new paid Kind fixture was rerun. The deployed manager
remains the clean `a0fbf612` image, and its failed A02 resources, original checks,
Git history, accounting and caps remain unchanged.

A focused regression reproduces an additional bounded-retry defect for both
suspended executor and independent verifier Jobs. Dispatch receives the original
Project Lease-busy sentinel, then calls completion to protect accounting for
possibly created work. `errors.Join(err, nil)` wraps that sentinel, preventing
the existing exact executor comparison from recognizing cooperative contention.
The verifier dispatch observation also lacked equivalent bounded handling. The
corrected fixture fails both pure-busy cases before the production change;
both joined-authoritative-failure cases already pass. Two earlier verifier
fixture attempts incorrectly changed historical executor timing/reservation
relationships; their logs are retained but are not product failure evidence.
The authoritative fixture preserves the original valid settled executor.

The correction preserves error identity when cleanup returns no failure and
handles only the exact verifier Lease-busy sentinel as a one-second held retry.
Non-nil cleanup errors remain joined, condition write errors remain visible,
and admission/settlement/Job/Lease authority is unchanged. Three production
files contain 11 added and 3 removed lines. New regression cases preserve
executor/check evidence and create no reservation while held. The first broader
sandbox run passes all four new subtests but hits the existing shared Git
permission fence in planner recovery. The same native selector passes outside
that restriction: three top-level tests / four subtests. Production shared
permission checks are preserved.

An optional test-only read probe instruments the existing API acceptance fixture.
It records object type, operation, count and duration without recording request
keys, arguments, object contents or credentials. Every original read executes;
CompletionReader and endpoint admission retain their respective transports.
The first exact Ginkgo focus selects zero API specs, so its passing harness is
excluded from API qualification. Corrected focus executes two of 454 specs:
Task acceptance and missing Task acceptance contract, both PASS; 452 specs are
excluded by focus. This is real envtest API/Git/Lease behavior with synthetic
worker outcomes, not Kind worker, inference or browser qualification.

Thirteen executor-reconciliation observations measure the following interrupted
boundaries: intent 457 reads / 2.273s, reservation 252 / 1.229s, creation 941 /
4.449s, binding 483 / 2.177s and activation 488 / 2.208s. Creation includes 261
Project Gets, 163 Stage Gets, 144 Task Gets, 98 Stage Lists and 98 Task Lists,
plus the other retained categories. The profile excludes direct Client.Get,
mutations, background work and worker/inference time. Envtest retains its
existing controller-runtime v0.24.1 defaults of QPS 1000 / Burst 2000; the
ordinary deployed manager client disables QPS throttling. These measurements
justify investigating repeated witnesses, but do not prove the cause of Kind's
five-second executor gap or establish a speedup. Preserve final fresh authority
checks when reducing read amplification.

Source review finds a separate missing composition: the Task check writer can
replace an exactly archived settled predecessor with the next independent
attempt, but the controller does not schedule a new check after the Project
integration head advances. Native Task checks have a 900-second verifier worker
cap plus 60-second Job grace; the Stage outcome loop's original first-outcome
clock does not establish an overall Task recheck clock. Therefore merely adding
a next-attempt call would not qualify bounded rechecking. The next correction
must compose finite deadline and coverage from retained original subject and
sequential paid history, preserve lost-promotion acceptance recovery, and hold
on missing/conflicting history, exhausted coverage or changed authority. No
unchecked combination is promoted and no unbounded replacement loop is enabled.

The final 1,645-entry qualification manifest SHA256 is
`722bfb0019c71c70890e02d8eea3137b66441814d59998bcfad24e25a7914121`.
`make lint-fix` PASS / zero issues / 255.877s. `make test` PASS / 2,117 top-level /
2,358 subtests / 45 packages / zero skips or failures, overall 322.027s including
preparation; unit wall 297.999s passes the unchanged 300s CI bound with only
2.001s headroom. Four owned API/etcd servers exited naturally. Source hashes
remain exact before/after checks. A separately launched test-inventory
compilation briefly overlaps the unit run, encounters a sandbox module-cache
permission error, and is stopped with its exact owned process/descendants
verified. That log and stop record are retained; routing verification is rerun
separately after unit completion and PASSes: 2,638 top-level tests
assigned completely and disjointly; the new test belongs to
`test-controller-task-protocol`. This timing is not stable performance margin.

The current acceptance matrix is shortened to 53 lines, retaining all A01–A19
statuses while moving historical detail into this record and linked evidence.
No new repository image build or deployment is claimed for this subsequent
source. Clean A01 remains a scoped native PASS; A02 remains FAIL. Browser
correlation, bounded native Task rechecking, efficient admission, representative
coding measurement and full adoption/release acceptance remain unfinished.
Private qualification packet: `/tmp/tide-stage-task-contention-20261004`.

Bounded public evidence: [suspended-Job correction and admission read profile](evidence/stage-task-contention-and-read-cost.json).


## 2026-10-04 — Bounded Task checking after integration advancement

Continuation from `7688a251`; the full adoption goal and concurrent-acceptance
milestone remain open. No new Kind fixture, image deployment or production
opt-in is part of this source checkpoint. Deployed qualification remains clean
native A01 on `1b11959f` and failed clean A02 on `a0fbf612`; their retained native
receipts, clocks, caps and money are preserved.

A new real-API scenario reproduces the missing transition before the correction:
its paid approved check cannot publish after a synthetic sibling advances the
Project branch. One of 455 specs executes and fails with the existing integration
head-change error. The publication fence is preserved. The controller now writes
an independent next check intent for a descendant base, retaining the original
executor/candidate and paid predecessor. Ordinary reservation, suspended Job
creation, binding and activation still execute separately under current authority.
A lost promotion response continues through existing acceptance recovery rather
than creating another check for an already integrated checkpoint.

The schema record explicitly defines infrastructure rechecks separately from
quality repairs. The same settled executor's first independent check establishes
one window from retained resolved `verification.maxDuration`, optional
`verification.budgetCents` and `integration.maxInfrastructureAttempts` (1–3 total
checks, including the first). Sequential native paid history supplies the clock,
policy and cumulative charges. Missing/conflicting history holds progression.
New first intents and rechecks retain reduced worker caps where necessary; later
validation uses their original RequestedAt, never a fresh window. Worker runtime
and Job grace must still fit at every admission write. Final acceptance checks
actual completed time and cumulative charged cost; an elapsed current clock does
not revoke otherwise valid completed evidence or existing accepted work. Existing
first-attempt transport remains verifiable without rewriting its saved input.
These per-Task limits do not replace all-role Project headroom, ancestry/gates,
Stage envelopes or the Stage outcome loop's separate authority.

One intermediate API run exposes the shared verifier Job builder's fixed fallback:
its deadline ignores the retained shorter cap. Passing explicit verifier caps
corrects that deadline and retains full envelope/spec/token checks. Unstarted
reservation expiry now remains reachable with dispatch disabled and billing held.
It settles zero only after authoritative Job/Pod absence, keeps earlier charges,
recovers pending accounting and archives the exact terminal receipt. Attempted
creation/suspended work follows conservative Unknown cleanup at the earlier of
its activation limit and original shared deadline; uncertainty is charged, never
translated into free work or accepted output.

Intermediate diagnostics are retained separately. A two-scenario API run passes,
but its boundary table contains a 60-second/61-second fixture arithmetic error;
the corrected equality includes the full Job grace. Lint rejects two functions
above the existing complexity threshold and an ineffective UID/string comparison.
Named base-selection and paid-history helpers replace the long functions; the
comparison now checks matching types. The first complete Task tier passes 52 tests
and fails one current-window subtest whose receipt begins in 1970 while only its
activation time was moved to the present. The corrected component test freezes
its read clock inside the original retained window, without altering any receipt
or production rule. A removed import initially blocks compilation (zero tests
executed); after removal, all seven focused expiry protections pass. No watchdog,
limit, production clock or failed Kind cap is expanded to obtain a pass.

Final qualification uses the same 1,650-entry source manifest throughout:
`b638aaadf849dd59af1ff1ae78098309b71c3998713e3511a6f104f28dedf530`.
The complete `make test-controller-task-protocol` target PASSes: 53 top-level /
244 subtests / zero skips or failures, 87.957s overall. Native
`TestTaskAcceptanceContract` PASSes: one top-level / eight subtests. `make lint-fix`
PASSes with zero issues, 154.678s. `make test` PASSes: 2,117 top-level / 2,358
subtests / 45 packages / zero skips or failures; 220.511s overall, unit wall
196.907s within the unchanged 300s CI bound. Six owned API/etcd servers across
unit and final API invocations exit naturally. All targets execute serially;
source hashes remain exact before and after each target.

The final focused real-API invocation executes six of 457 specs: normal Task
dispatch, acceptance/recovery, advanced-base recheck, unstarted expiry, suspended
expiry and missing acceptance contract. All six PASS; 451 specs are excluded by
focus. Its eight boundary table cases also pass and are already included in the
complete Task tier; counts are per invocation, not an inflated combined total.
API receipts retain exact identities, requested/deadline times and charges:
accepted recheck debits 13 additional fixture cents, Project total 104; unstarted
expiry adds zero, retains Project 91; suspended uncertain creation debits its
original 250-cent coverage, Project 341 and one Unknown. All clear pending usage
and process-local reservations. The Unknown fault case establishes conservative
recovery, not accepted work or complete measured provider cost. Worker output,
sibling integration and terminal Job status remain synthetic; no running worker,
inference or browser qualification is claimed. Native paid-history preservation
and existing lost-promotion/acceptance-retention recovery remain exercised.

After all five targets finish, the serial tier-inventory check PASSes: 2,639
top-level tests route completely and disjointly, including 53 Task-controller
tests. Inventory log SHA256: `c78ef5fbecfdf99f6eb64f5e0b3efc4e7f33a1f91b15144aa3c3bc595fad6540`.
This inventory validates routing, not execution of the remaining tiers.

Admission read amplification remains a measured cost target, not a demonstrated
Kind root cause or speedup. The contention correction and this bounded-check
composition now justify a fresh, changed-source concurrent run after clean image
builds. Actual container overlap, accepted dependency ordering, all Task/Stage/
Project acceptance, exact accounting and browser correlation remain mandatory.
Full A03–A19, workbench roster ownership, release/rollback/coexistence, F-93 and
default-parallel etcd qualification remain open. The representative coding workflow
follows that milestone and must measure accepted output, every human intervention,
elapsed time and complete cost. Synthetic fixture cents do not establish coding
usefulness or provider ROI.

Private packet: `/tmp/tide-stage-task-recheck-20261004`; earlier candidates and
failures remain retained. Public bounded summary: [Task check-window qualification](evidence/stage-task-check-window.json).


## 2026-10-04 — Clean bounded-check builds and fresh concurrent observation

The preceding goal turn made progress: source checkpoint `cd961494` retains the
bounded-check composition, serial required checks and exact qualification limits.
This continuation verifies the current worktree and builds that commit from a
clean Git archive, not from the unrelated planning edits or retained raw files.
Archive SHA256 `c7cb9282f693ef7f553fd60fb74e795de587c8a7c2bc867fbd517f710ed64543`
matches all 1,647 committed qualification entries. The three ignored frontend
outputs are absent and their committed embedded copies match; dashboard Docker
build regenerates the frontend through its normal lockfile build. Zero overlays.

All seven repository image builds PASS serially on linux/amd64. Manager uses
`make docker-build`; dashboard, worker/verifier, credential proxy, push, reporter
and fixture Git HTTP server use their existing repository Dockerfiles. Manager
build takes 109.959s and dashboard 35.823s; five others reuse valid build cache
and produce the same config identities as their preceding clean builds. Source
entries remain exact afterward. CLI uses the established readonly-module,
trimpath, buildvcs=false recipe and PASSes in 48.489s with Go 1.26.3 darwin/amd64;
no Go overlays/workspace flags. Binary SHA256:
`58f0553f7f81f6974058389a977df7692bac154a4ec66a7c73ded168d18ff49f`.
An exploratory `tide project apply --help` fails because no `project` subcommand
exists; the actual supported `tide apply` help and retained command resolve the
syntax before any API write.

Only the changed manager/dashboard images load into dedicated Kind
`tide-stage-check-20261001` (34.136s, exit 0). All seven manifest aliases resolve
through CRI to the exact fresh built config IDs. New manager manifest is
`sha256:9d6e2483363982292d6f37c1c4872de67a9e3914e9136bd96f87a84159092be9`;
config ID is `sha256:e12997be6677fb391d3323cc35d8e9223eea5b906aefe7d855ffdcb106bcf304`.
Namespace-scoped rollout tests the original Deployment UID and image, changes
only its image and source annotation, and PASSes in 3.660s. Ready Pod
`stage-manager-6b577b4477-kdfst`, UID `c3c52e66-502d-437a-9197-cda7f07dd325`,
reports exact digest and zero restarts. Flags, endpoints, capacity, money, RBAC,
webhooks and PVCs are unchanged; no production enablement.

Pre/post verification retains every existing Docker identity: all 161 original
image IDs are among 163 afterward; all three containers and 13 volumes remain.
Disk headroom falls from about 1.9 GiB to 1.2 GiB without pruning/restart. All 14
retained Project/Stage/Task specs, execution receipts and Project accounting
remain exact after rollout. Canonical inference fixture SHA256
`f8714592871e1fa85f5211c613a3ee1e4950a7547001856e2381d0fbeef6fbe4` matches
the existing mounted ConfigMap; no fixture delay or inference response changes.

The clean CLI applies new Project `repository-a02-bounded-1791166030`, UID
`60a5734a-9a38-40dc-80f2-e3a9312eb1e4`, at 02:07:11 UTC (apply exit 0, 0.435s).
It uses original 12-minute/20-cent verification policy, 200-cent Project cap,
12-second parallel inference delay and the freshly verified worker digest.
Observer PID 36404/session 75125 captures exact owned runtime state and terminal
logs. Its root planner has completed/settled the first fixture cent; observation
is still in progress. No overlap or new concurrent acceptance PASS is claimed.
Older failed runs retain their original clocks, caps, money and evidence.

Dashboard build/load does not deploy or qualify the fresh browser. Native A01
stays scoped PASS on `1b11959f`; preceding clean A02 stays FAIL on `a0fbf612`.
Full acceptance, remaining tiers, import/coexistence/rollback/release, F-93 and
default-parallel etcd remain open. Cache reuse is recorded; byte-identical future
images and snapshot-pinned OS repositories are not established.

Private packet: `/tmp/tide-stage-bounded-check-build-20261005`. Bounded inspected
summary: [clean bounded-check builds](evidence/stage-bounded-check-repository-build.json).


## 2026-10-04 — Fresh overlap failure and native bounded replacement acceptance

Continue the existing `cd961494` Project and observer; do not restart its fixture
or enlarge its original caps. Actual first executor container runs 02:13:54–
02:14:37 UTC, exit 0; third runs 02:14:57–02:15:38, exit 0. Positive overlap is
zero with a 20-second gap. A02 remains FAIL even though both independent Tasks
now accept. The changed source corrects the previously stalled replacement path,
not the measured worker overlap.

Third Task UID `52189643-6e2a-46fe-b714-48a8b987e736` accepts on its first check;
first Task UID `d6efd74a-de6c-48d8-8354-d7c1c95b722d` accepts after independent
check 2, ID `tide-stage-check-d9fa46fdc39d0ebb9d988a489cdb4cc6c8850f15`, Job UID
`8dd759ea-9bfe-4921-b2b2-8294da7cd649`. Native Git reads authenticate both
acceptance receipts, all three paid-check archives and both first-Task inputs.
The first executor, subject and candidate remain identical; the second check base
is exactly the accepted third Task's integrated commit. Its original paid receipt
compares exactly to the pre-replacement settled native status.

Original first requested time is 02:15:06 UTC, deadline 02:27:06. Second requested
time is 02:18:20 and finish 02:19:51, within that unchanged deadline. Checks cost
1 + 1 = 2 fixture cents against original 20-cent budget and three-total-check bound.
Retained worker caps are 480s then 335s; actual second Job deadline is 395s,
including the original 60s grace. Acceptance references and hashes retain the
original execution evidence. The private verifier initially asserts duration
spelling `12m`; canonical retained value is `12m0s`. Rechecking the same 720s
policy passes without source, money, clock or runtime edits.

Manager logs retain repeated unaccepted-Stage prerequisite errors, Lease resource
version conflicts and two endpoint-Job change errors. They identify scheduling
and read-cost investigation targets; this observation does not prove a specific
latency cause. The dependent Task remains unrequested at the recorded snapshot.
Grandchild outcome progression is under the same live observer PID 36404/session
75125. Do not call the Project accepted or its partial ledger final. Dashboard
and browser, complete affected tiers and the full adoption goal remain open.

Bounded inspected summary: [fresh bounded-check runtime](evidence/stage-bounded-check-a02-runtime.json).
Raw logs, captures and authenticated native artifacts remain under
`/tmp/tide-stage-bounded-check-build-20261005/a02-parallel`.


## 2026-10-04 continuation: bounded clean A02 capture terminates with Stage expiry held

The same `cd961494` fixture and observer (PID 36404, tool session 75125) completed
its unchanged 1,200-observation bound at `2026-10-05T02:47:20Z`; the owning command
ended exit 1. It was not restarted. Executor intervals retain their 20-second
gap. Immutable native acceptance exists for both independent Tasks, including
the first Task's bounded second check on the advanced integration base. The
nested grandchild Stage accepted. The containing branch, dependent Task, root
Stage and Project did not complete acceptance. Complete browser qualification
was not run. The [bounded runtime receipt](evidence/stage-bounded-check-a02-runtime.json)
now records the terminal capture and exact scope limits.

The containing branch Stage `5a522358-27d8-4f4f-9267-f11c36aeb52d` retained outcome
`tide-stage-outcome-e02031efe744fd4f7c046a29382f06909157bf4c`, requested at
`02:27:10Z` and bound at `02:29:05Z` to original Job
`2c877df1-36ae-4638-9057-7ddf8bb4d34f`. Direct native Git reads authenticated its
input SHA and original loop membership: twelve-minute policy, 480-second worker,
60-second Job grace, and a five-minute activation window. At `02:46:46Z` the
Job remained suspended without activation, StartTime or a worker Pod, beyond
both original deadlines (`02:34:05Z` activation / `02:39:10Z` verification).
The native execution state `Running` denotes the bound Job, not worker activity.
The condition reported that the remaining duration cannot fit the original
worker plus Job grace. No deadline, cap, fixture delay, receipt, UID or money was
edited to turn this failure into acceptance.

At the terminal observation, ten roles had settled for ten fixture cents / 200
tokens; the containing outcome retained its original ten-cent reservation.
Final Project accounting is not reconciled on the deployed source. The latest
third-Task Ready condition also returned to `TaskAcceptancePending` after its
immutable acceptance was recorded; current condition stability remains
unqualified. Both independent Tasks were created one second apart, in the same
admitted Stage with no execution dependencies. Long admission and condition
churn are diagnostic targets, not an established Kind latency cause or speedup.

Source inspection confirmed that `stageOutcomeAwaitingActivation` yielded to
activation indefinitely for suspended original Jobs without checking expiry.
A new component regression first failed on a sandbox shared-Git permission
restriction; the authorized rerun failed on the actual open-reservation bug.
A focused expiry correction then passed the original case, current activation,
and completed-work recovery after expiry. Interruption, UID/owner/cost and Pod
inventory checks passed four top-level tests / eleven subtests in 222.837s.
These fixtures have synthetic API identities and output, and are not Kind or
production qualification.

Review then identified usable-output preservation as an additional accounting
case. The initial source passed lint (zero issues / 276.108s), but its owned unit
process group was deliberately stopped before final qualification; exit -15,
37 top-level / 15 subtest partial passes, no observed owned API/etcd servers.
Those partial results are not a unit gate. A meaningful new regression failed
both usable-runtime-output and already-retained-native-output cases. The refined
correction stops expired original transport and routes usable output through
normal exact settlement; only missing/invalid runtime output takes conservative
Unknown. Both cases and the original missing-output regression then passed
(two top-level / two subtests, 64.087s).

The final captured source has 1,652 qualified files, manifest SHA-256
`8c82fc77842fc52037bf30ac8925a82b762e79901c2503fcacdf5c61d33856bf`.
Required lint, unit, complete outcome completion tier and test-routing checks
are running serially against that snapshot. No new source checkpoint, clean
image build or deployed recovery pass is claimed at this record. Private raw
logs, snapshots, interrupted process identities and native evidence remain in
`/tmp/tide-stage-outcome-expiry-20261005` and the original clean-build packet.
The three unrelated planning edits retain their original hashes. A02 remains
FAIL; concurrent execution through stable acceptance and complete accounting
remains the next bounded delivery. The representative coding workflow has not run.


### Final source qualification for suspended outcome expiry

All four serial targets finished exit 0 on the same 1,652-file source manifest
`8c82fc77842fc52037bf30ac8925a82b762e79901c2503fcacdf5c61d33856bf`:

- `make lint-fix`: zero issues, 261.769s.
- `make test`: 2,117 top-level passes / 45 packages, no skips/failures;
  2,358 immediate subtests plus 15 deeper subtests = 2,373 at all depths.
  Unit wall 204.103s satisfies the 300s CI limit; target total 225.952s.
  Four owned API/etcd processes ended naturally and are absent.
- `make test-controller-outcome-completion`: complete 21 top-level / 57 subtests,
  no skips/failures, Go package 1,008.048s / target 1,020.978s, within the unchanged
  20-minute watchdog. This includes all missing/deleting, late-Unknown, write-cut,
  current-activation and completed-after-expiry cases alongside the new regression.
- `make verify-test-tiers`: 2,644 inventoried tests, complete and disjoint routing;
  all 21 affected completion tests are assigned to the required tier, 122.196s.

Source bytes match before/after every target. Exact commands, log hashes, scopes
and interrupted diagnostic results are retained in the
[outcome expiry source receipt](evidence/stage-outcome-activation-expiry.json).
This qualifies the focused source correction, with synthetic API/Job identities
and worker output backed by real local Git proofs. Clean image/CLI rebuild,
Kind expiry cleanup of the original failed attempt, browser observation and
concurrency acceptance are separate checks and have not run for this source.
The original three planning edits still match their protected hashes. No original
runtime status, deadline, cap, fixture delay or accounting was edited. Full goal open.

The focused source checkpoint is `afc2fdfbd6ed241c90b7640645f8b58b51bb9014`
(`fix(stage): recover expired suspended outcome Jobs`), four explicitly staged
paths including the bounded source receipt. Normal hooks ran without overrides
(the two path-scoped chart hooks naturally had no files); pre-commit restored
all unstaged source/history/planning edits. All 1,652 qualified source bytes and
the three protected planning hashes remain exact. `main` and the preservation
branch are unchanged. No remote publication or new runtime pass is claimed.


### 2026-10-05 — Clean expiry build and original failed-attempt recovery

The documentation checkpoint `0a345ef77ee237316718c9da503e07b211f790d4`
records terminal A02 failure and final source qualification. Normal hooks passed
with no overrides; the index is empty, all 1,652 source hashes and the three
protected planning hashes are exact, and `main`/preservation remain unchanged.

A clean `git archive afc2fdfbd6ed241c90b7640645f8b58b51bb9014` authenticates
1,649 committed qualification entries; the three ignored frontend dist outputs
match committed embedded copies. Archive SHA-256
`324f33eb7e7ea671590b80e9148ae8d5a8f58ab0aba3fb0e43ca3ea53d19d7c5`.
All seven repository image recipes pass with zero overlays: manager 181.071s,
dashboard 40.723s; worker/proxy/push/reporter/Git HTTP 0.983–2.022s with valid
unchanged cached identities. The CLI's first command was denied access to the
host Go cache; its retained diagnostic is not a build gate. The same authorized
`go build -mod=readonly -trimpath -buildvcs=false ... ./cmd/tide` passes in
142.672s with Go 1.26.3 darwin/amd64, no GOFLAGS/GOWORK, and the prior identical
CLI hash `58f0553f7f81f6974058389a977df7692bac154a4ec66a7c73ded168d18ff49f`.
All source hashes match after building. Existing 163 Docker images are preserved
(165 after two changed images), along with all three containers and 13 volumes;
no prune/restart/disk change. Exact commands, times, logs and platform/config/CRI
identities are in [build evidence](evidence/stage-outcome-expiry-repository-build.json).
This is a documented clean-source recipe with captured identities and allowed
cache reuse, without a byte-identical/hermetic rebuild claim.

Only changed manager/dashboard images load into the dedicated Kind cluster
(35.639s); all seven runtime digest aliases authenticate through CRI. Only the
existing isolated manager rolls out, with UID/resource-version/image tests
(4.560s). Ready Pod `stage-manager-c77d99cb4-cm45r`, UID
`26026df4-8b48-4aca-a8e4-7dc70ce92b8f`, has zero restarts and exact manager digest
`sha256:a309ade4187e709839f8cc3115bd7a8b733a985ca56ff7b7b09c3d730763d01f`.
Arguments, capacity, resource/storage configuration, inference configuration,
RBAC, PVCs, and non-manager Pods retain their original state. Dashboard is built
and loaded, without a fresh deployment/browser qualification claim.

The original failed A02 Project `60a5734a-9a38-40dc-80f2-e3a9312eb1e4`, Stage
`5a522358-27d8-4f4f-9267-f11c36aeb52d` and outcome
`tide-stage-outcome-e02031efe744fd4f7c046a29382f06909157bf4c` retain original
input, revision, Job identity, requested/dispatch clocks, loop and reservation.
No fixture restart, clock/cap change, manual status write or Job deletion occurs.
The manager durably records Unknown, stops original Job
`2c877df1-36ae-4638-9057-7ddf8bb4d34f`, then settles its original conservative
10-cent reservation exactly once. The observer completes exit 0 after 38 captures
/ 224.275s, including 65.873s of stable terminal accounting. Eleven native paid
archives reconcile 20 fixture cents (ten known charges plus one Unknown) and
200 tokens, with no pending usage or active worker Pods. The original input hash
is verified; the new archive exactly matches the settled execution. All 107
previous native references across four retained Projects keep their original
commits, and every retained Project/Stage/Task spec is unchanged. Native receipt
and observation hashes are in [live recovery evidence](evidence/stage-outcome-activation-expiry.json).
Private raw evidence stays in `/tmp/tide-stage-outcome-expiry-build-20261005`.

This closes the scoped expired-reservation recovery finding on the original
failed attempt; it does not create accepted output or revive its exhausted
window. A02 retains its 20-second executor gap and failed containing/join/Project
acceptance. The trade-off is conservative Unknown accounting when no usable
output exists, rather than stranding an obligation or claiming zero cost from
Job absence. Known-output preservation has source coverage, not this live case.
Admission latency and stable accepted-condition publication are next bounded
corrections. Fresh changed-source concurrent acceptance and browser correlation,
complete A03–A19, representative coding measurement, F-93/default-parallel etcd,
coexistence, rollback and release remain open; production Stage dispatch stays gated.


### Accepted Task condition publication — observed RED and focused API GREEN

The clean-build/original-expiry evidence checkpoint is
`d9cbe49d36c90d5aa0e69c3e4371b1e535c96bb4`, seven explicitly staged documentation
paths with normal hooks/no overrides. All 1,652 qualified source bytes and three
protected planning files remain exact; index empty, main/preservation unchanged.

The next observed A02 defect is generic cleanup/check condition publication
resetting StageReady to TaskAcceptancePending after immutable native acceptance.
The existing actual API acceptance scenario now directly exercises both writers.
Before implementation change it fails on the exact True-to-False transition
(1 of 457 specs, 81.585s; command total 135.542s, exit 1). Its two observed owned
API/etcd servers ended naturally. The correction reuses `ObserveAcceptedTask`,
with existing Task-version and ancestry fences, before preserving a prior accepted
condition. The prior condition only selects the read path; no Lease/admission,
integration, settlement or native acceptance-publication authority is granted.
Dispatch, check and fallback observation paths retain their original optimistic
Task-version status patch. Independent-check message now describes retained
acceptance evidence without incorrectly asserting acceptance is still pending.

The identical focused API command then passes (1 of 457, 87.564s; total 137.952s,
exit 0). Four observation cases preserve accepted state and transition time across
both writers and normal/Lease-busy observations. A failed proof-fence read,
unreadable native repository and current Task verification hold clear Ready;
ordinary acceptance restores it afterward. Original executor/check identity,
Project charge and native acceptance remain exact in the existing fixture.
This uses real envtest API/Lease/native Git with synthetic worker output and Job
terminal status. The 456 excluded API specs are not a broad API gate.

The captured 1,652-file source manifest is
`014df0309e4cf157a24f3a1cb76cc910a887fb4161c26bdf28658fcab4084d7d`.
Lint/unit, complete affected Task protocol tier, native acceptance contract,
focused API and complete test routing are running serially. No source checkpoint,
new image/deployment, live Ready stability, read-amplification improvement or
concurrency pass is claimed yet. Current isolated manager remains `afc2fdfb`.
The trade-off is an extra fresh proof read before retaining an accepted observation;
fewer false Ready transitions/events are intended, with latency still unmeasured.
See [focused receipt](evidence/stage-task-accepted-condition.json). Private evidence
is `/tmp/tide-stage-accepted-condition-20261005`. Full goal and A02 remain open.


### Accepted-condition final source qualification

All six serial required targets pass on manifest
`014df0309e4cf157a24f3a1cb76cc910a887fb4161c26bdf28658fcab4084d7d`:
lint zero issues / 283.323s; unit 2,117 top-level / 45 packages, 2,358 immediate
plus 15 deeper subtests (2,373 total), unit wall 197.095s <= 300s CI / target
220.359s; complete Task protocols 53 / 244 in 76.292s; native acceptance contract
1 / 8 in 13.920s; real API 1 of 457 specs in 84.900s / target 105.875s, 456
excluded; complete/disjoint routing of 2,644 tests in 130.699s. No source changes,
failures or test skips outside the explicit API filter. Observed owned API/etcd
servers end naturally and are absent after each target (unit two, focused API two).
Commands, counts, exclusions, process audits and log hashes are in
[the source receipt](evidence/stage-task-accepted-condition.json). The correction
is ready for a local source checkpoint, without a changed-source clean-build,
live stability, throughput, browser, complete A02 or production claim.

A separate read-only deployment audit confirms the two deployed managers watch
`stage-first` and `stage-qualified-014c27b3` respectively. The qualification
manager has no CPU limit (100m request / 512Mi memory limit). This does not support
a manager CPU-throttling or cross-deployment watch hypothesis. Current admission
still holds one Project Lease through preparation, reservation, suspended Job
creation, binding and activation, with repeated fresh authority reads. Earlier
component read profiles and the observed 67-second independent-intent separation
remain diagnostic evidence; they do not establish a Kind speedup or exact cause.


The accepted-observation source checkpoint is `7f712273c619e12b7305b2fb736d2d7674a2e851`
(`fix(stage): preserve verified accepted Task observations`): four source paths
plus the scoped receipt. Normal hooks pass without overrides and restore all
unstaged history/planning edits. All 1,652 qualified source bytes and protected
planning hashes are exact, and the index is empty. Clean build and live stability
remain separate qualification steps; no remote publication occurs.


### 2026-10-05: private recovery evidence transfer and clean accepted-condition build

The `7f712273` clean CLI build passes in 46.091s with Go 1.26.3 on
darwin/amd64. Container builds initially remain NOT RUN because the dedicated
Docker VM has only 589,888 KiB available. No prune, settings change, engine
restart or live etcd directory modification is used in this continuation.
Both healthy development clusters have verified private logical etcd snapshots.

The task-created offline `/var/lib/tide-etcd-recovery-20261004` directory is
canonical, disjoint from live `/var/lib/etcd`, has no nested mounts, and is not the
running etcd data directory. A private GNU tar archive preserves its bytes,
ownership, modes, timestamps, links, ACLs and xattrs. The initial compare exits 2:
Docker `exec` omitted `-i`, so tar received no stdin. Corrected and final fresh
byte/metadata comparisons both exit 0 before the duplicated offline directory
is removed. Archive: 90,546,712 bytes, SHA-256
`b1de024fddfabc5c80a9dc716f9d7fda2fa0f6782ddcc459e3f8bcff1e98ce5f`.
The entire 26-file / 121,270,292-byte private packet is copied into ignored
`.acceptance-runs/stage-capacity-20261005`, byte-verified, with files 0600 and
directories 0700. Snapshots and raw recovery data remain private. The restore
procedure is retained in that packet. This preserves retained offline evidence;
it does not establish unapplied WAL completeness or resolve the earlier WAL
fault, F-93 or default-parallel etcd qualification.

Before/after checks preserve all 165 Docker images, three containers, 13 volumes,
122 TIDE object UIDs/specifications/recorded financial fields and 151 Job UIDs;
no active Jobs are observed. VM availability becomes 1,508,937,728 bytes.
The object status hash is not itself a native Git filesystem audit. Exact
procedure, snapshot status and archive failure/correction are in
[the bounded capacity receipt](evidence/stage-capacity-archival-transfer.json).

All seven images now build from the `7f712273` Git archive with zero overlays:
manager 70.071s, dashboard 36.404s, worker 1.537s, credential proxy 1.405s,
push 4.074s, reporter 2.108s and Git HTTP server 1.804s, all exit 0. Five
cached dependency image configs are unchanged. Manager and dashboard are loaded
in 38.990s; all seven exact image-config/manifest aliases resolve through Kind
CRI. All 1,652 working-source entries and 1,649 archived-source entries remain
exact; three ignored frontend outputs remain excluded with matching committed
embedded counterparts. Build cache reuse is permitted; byte-identical rebuilds
and snapshot-pinned OS package repositories are not demonstrated.

The isolated manager rolls out in 4.341s with exact Deployment UID,
resourceVersion and previous-image tests. Its Ready Pod has zero restarts and
manager digest `sha256:8f6668c9a00eaa9d5174872c6cfc578384dd11c4a2c587e4cc3c8be026e1d034`.
Only manager image/source annotation change. All 56 non-Pod object identities
and specifications, 26 non-manager Pod UIDs and 22 original financial/execution
records remain exact. Initial Pod preservation parsing assumed the wrong app
label and failed; the corrected check uses the actual Deployment selector
`app=stage-qualified-manager`. No workload mutation follows that diagnostic.
A separate actual Git catalog confirms all 26 Stage-cluster repositories / 723
references (616 native) are byte-identical before/after. The unrelated Workbench
cluster has no local-path native repository root and is excluded from this Git
catalog check; its cluster object preservation was checked separately.

A bounded observer exits 0 after 66.109s / 12 captures. Both original independent
Task UIDs retain current-generation `TaskAccepted` conditions and unchanged
transition times for 65.270s. Original executor/check/outcome identities,
financial fields, specs and Job UIDs remain exact. The original failed Project
still has 20 fixture cents / 200 tokens, one conservative Unknown, no pending
usage and no active Project worker Pods. No attempt, deadline, cap, reservation
or fixture clock is reset. This is accepted-condition stability on the failed
run, not new concurrent execution or join/root/Project acceptance. A02 remains
FAIL. Dashboard is built/loaded but fresh deployment/browser correlation remain
NOT RUN. [Clean build and scoped live receipt](evidence/stage-accepted-condition-repository-build.json)
retains commands, logs/hashes, exact image identities and preservation limits.

Admission latency is the next correction target for the bounded concurrent
milestone. The representative coding workflow follows that milestone and remains
NOT RUN. Full A03–A19, complete Stage/API qualification, F-93/default-parallel
etcd, coexistence/import/rollback/release and production gates remain open.


### 2026-10-05 — Bound admission reads with fresh authority fences

The observed nested two-Task / three-Stage fixture uses 26 API reads for Task
containing admission and 38 for execution input, including two complete Stage
and two complete Task inventories per validation. The read-budget RED exits 1
in 23.242s. A focused correction shares observed ancestry, one inventory and one
current graph within a validation, while retaining immutable Git checks and final
fresh Project, current Stage and Task membership fences. Snapshots never cross
validation, Project Lease or mutation boundaries. Caps, deadlines and the fixed
12-second inference delay stay unchanged. No API cache is introduced.

An initial compile failure is observed and corrected before test execution; it
is retained as a diagnostic. Final tests measure 15 reads for admission and 22
for input (13 / 20 Gets plus one Stage and one Task List). Forty-eight faults
cover read failures, replacement, resourceVersion changes and deletion after
both inventories; the Project fault specifically exercises its final fence
after Git validation. Two same-context revalidation cases reject a new read
failure, excluding reuse across independent validations.

Frozen manifest `beaec1d590aaa0df99bd3fb16ad15af737b31638ef80650072c20ce242d8e651` covers 1,653 files.
All eight serial scoped targets pass: lint zero issues; unit 2,117 top-level /
2,373 all-depth subtests / 45 packages (203.362s unit wall <= 300s CI); Stage
focus 16 / 425; Task controller 53 / 244; Stage controller 60 / 176;
outcome admission/activation controller 22 / 76;
API acceptance 2 of 457 specs with 455 excluded; complete disjoint routing.
Observed owned API/etcd processes end naturally and are absent after each target.
The initial lint overlaps test strengthening and is diagnostic only; final lint
qualifies the frozen bytes. Complete Stage, outcome completion and complete API are not requalified;
the historical Stage watchdog FAIL and broader acceptance limits remain open.

Source checkpoint `9f1f5fb09130e2c441df3ee5c5b9d6df903f85dd` records five Stage source paths and the
[bounded receipt](evidence/stage-task-admission-reads.json), with normal hooks,
no overrides or publication. Qualified bytes, protected planning files, `main`
and the original preservation branch remain exact; index ends empty.

Build capacity preparation prunes only 11 freshly revalidated exact-ID regular
Go-build cache records from prior successful canonical qualification builds.
They are reclaimable, unshared and recomputable. Compiler/module cache mounts,
167 images, three containers and 13 volumes stay exact; no image/volume/container
prune, engine restart, settings change or source/runtime evidence deletion.
Available capacity becomes 1,669,820 KiB. Private selection/operation logs and
identity checks are retained. Identity preservation alone is not a native Git
filesystem audit. This differs from the earlier offline recovery evidence transfer.

The API reduction is measured fixture behavior, not a causal proof for the Kind
20-second executor gap or a measured deployment speedup. Changed-source clean
build and fresh concurrency through join/root/Project acceptance remain NOT RUN.
Failed runs and original windows are retained; A02 and the full goal stay open.
The coding workflow and complete cost case study follow successful concurrency.


### 2026-10-05 — Clean admission-read build and retained acceptance smoke qualification

The exact `9f1f5fb0` Git archive is SHA-256
`8f1fbd2e434719a684bd43c4a4fed916ad85a1e930a913e323bbd1e966640584`. All 1,650 archived qualification entries match
1,653 frozen working-source entries; three ignored frontend outputs match the
observed committed `cmd/dashboard/embed/dist` counterparts. Preparation initially
uses an assumed embedding path and fails before a build; the actual filesystem
and Git inventory establish the correct path. The original archive is retained
and compared against fresh Git archive output before corrected qualification.
Zero development overlays, no Go workspace/overlay flags and unchanged qualified
chart inputs are recorded. No source mutation follows the preparation diagnostic.

All seven repository builds pass: manager 152.572s,
dashboard 46.544s, worker 2.116s,
credential proxy 1.778s, push 1.442s,
reporter 1.818s and Git HTTP server 1.233s.
CLI passes 108.855s with Go 1.26.3 darwin/amd64. Five dependency
image configs remain exact; only changed manager/dashboard images load into Kind
(39.440s). All seven built config identities and digest references
resolve through CRI. Cache reuse is permitted; byte-identical rebuilds and
snapshot-pinned OS package repositories are not established.

The manager-only namespace rollout passes in 7.034s, fenced by
Deployment UID, resourceVersion and prior image. Ready Pod
`c2cdac76-dc00-47d5-a3e6-76189097af0e` has zero restarts and digest
`sha256:d939aab621c2c126e1c008cd9dc9ca27c03bceebf5485d9f9decf8fad0b4abe2`.
All 56 non-Pod UIDs and declared configuration, 26 non-manager Pod UIDs and 22
original financial/execution records remain exact. Baseline capture initially
fails on an assumed `pvcs` alias; canonical `persistentvolumeclaims` succeeds
before rollout. The diagnostic is read-only and retained. Config, capacity,
credentials/TLS references, PVCs, clocks, caps and fixed inference delay are not
changed. There is no new ClusterRoleBinding or production deployment.

Actual native Git catalogs preserve 26 repositories / 723 references (616 native),
SHA-256 `2f9ec8c84d309f1320f37308b30f2feea83b5c67e3b4f10f5ad0607f49a30e50`.
All 167 previous Docker image IDs remain, with 169 afterward; three containers
and 13 volumes remain exact. Available VM disk is 963,596 KiB.
No additional prune or engine restart occurs during build/load/rollout; the
separate exact-ID derived-cache preparation remains recorded in the source receipt.

A bounded observer exits 0 in 60.986s / 11 captures, preserving both
original accepted Task conditions for 60.027s, unchanged transition times,
execution/check/outcome identities, Job UIDs, specifications and Project budget.
Original failed A02 retains 20 fixture cents / 200 tokens, one Unknown and no
pending usage or active worker Pods. No failed attempt is revived. This is
retained acceptance stability, not new overlap or join/root/Project acceptance.
[Clean build and live scope receipt](evidence/stage-admission-reads-repository-build.json)
records exact commands, image/source identities, log hashes and preparation errors.

Fresh unchanged-clock A02 is next. Full Stage/API and remaining runtime/browser,
F-93/default-parallel etcd, coexistence/import/rollback/release and production
qualification stay open. Dashboard is built/loaded but fresh deployment is NOT RUN.
The representative coding workflow remains sequenced after concurrent acceptance.


### 2026-10-05 — Fresh unchanged-fixture A02 observation begins

Clean `9f1f5fb0` CLI applies a fresh parallel Project in 5.982s, exit 0:
`repository-a02-admission-1791182425`, UID `5a3227d9-608b-40e1-9892-9b18e6a4e521`,
created `2026-10-05T06:40:31Z`. Template specification and inference ConfigMap
UID/content match the retained fixture; deterministic delay stays 12 seconds.
Verification budget/window stay 20 cents / 12 minutes; Project cap stays 200 cents,
with no failed attempt/Project revival, UID allowlist patch or clock reset.
Project verification specifies maxRepairAttempts `0`; integration infrastructure
attempts use the builtin default `3` unless a containing scope overrides it.
The default comes from `ResolvePolicy`; `maxInfraRetries` is not a schema field.

Observer PID/PGID `70439` begins `2026-10-05T06:41:19.405174+00:00`, with an unchanged
40-minute capture bound, captured terminal return code on exit, private Job/Pod
transitions and per-container log command exits/hashes. Capture begins after actual
Project creation and does not redefine any runtime clock. Source/clean build
qualification and original native/object/accounting preservation precede creation.

[The live receipt](evidence/stage-admission-reads-a02-runtime.json) remains IN PROGRESS.
Positive executor overlap, branch/join/root/Project native acceptance, final exact
settlement and actual browser correlation are not yet established. Prior failed
A02 results and paid archives remain separate and retained. Full goal stays open.


### 2026-10-05 — Fresh admission-read A02 positive-overlap FAIL

Retained real container timestamps establish a 101-second gap. First executor
Job `1c7a3ffc-0bc3-492a-b8c7-36e4d51d2b13`, Task
`84559e3b-af5b-4740-8222-6046028510d9`, runs 06:47:14–06:47:59Z;
third executor Job `4bc21a54-9e49-40bc-adac-63f93d685c02`, Task
`eca4f7a5-6f1f-4c37-ab34-215f137eb447`, runs 06:49:40–06:50:22Z.
Both exit 0 and belong to the same grandchild Stage UID
`751af7b6-0d33-41a4-b283-30703f30486b`, revision 1 and matching plan digest.
No Task prerequisites are authored on either independent executor. Join Task
`2ae3373d-3e7f-40d7-997a-0cde0edf5211` remains without intent at this capture.

Intent requests are 63 seconds apart. The second executor Job is created
06:48:06Z but does not start until 06:49:35Z, then its subagent starts at
06:49:40Z. The component admission-read reduction does not demonstrate a Kind
speedup; this runtime fails overlap. No enlarged inference delay, clock, window
or cap is used, and no run is restarted. The original owned observer remains
live to collect immutable acceptance, recovery and accounting through its bound.

[Current run receipt](evidence/stage-admission-reads-a02-runtime.json) records
the failed overlap separately from pending complete acceptance/accounting.
Next investigate the remaining preparation/dispatch validations and activation
lag using actual phase evidence before another runtime attempt. Repeated
unchanged-fixture retries are not a qualification strategy.


### 2026-10-05 — Original admission-read A02 capture terminal, acceptance FAIL

The original observer exits 1 at 07:21:20.118705Z after 2,400.631s, without
restart or clock changes. Log SHA256 `7ce15224dc0f36082702180d53a317f3394a9fae39d0d979abac6b23ab23b238`.
Final capture at 07:21:17Z retains the 101s executor gap, current accepted
conditions for both independent Tasks and their grandchild Stage, and no join
execution intent/reservation. Root and Project acceptance are not observed.

Parent outcome `tide-stage-outcome-878e5e15bf62165ee15123598eafd01ab86d5683`
remains Requested, without reservation, dispatch start or Job UID, beyond its
original 07:11:19Z deadline. No zero-cost settlement or recovery is inferred.
API spend is 9 fixture cents / 180 tokens across nine settled attempts and no
active worker Pods in the final scoped inventory. Fresh immutable acceptance
archives and complete charge reconciliation are NOT independently verified.
[Terminal receipt](evidence/stage-admission-reads-a02-runtime.json) preserves
that distinction. Browser correlation and representative coding workflow remain
NOT RUN; complete A02 and the full adoption goal remain open.

Manager logs identify repeated expected prerequisite waits returned as errors,
so controller-runtime ignores their accompanying requeue delay. A focused
source correction is in progress; it is not part of the deployed `9f1f5fb0`
build and does not change this failed runtime result.


### 2026-10-05 — Failed A02 retained native archive reconciliation, scoped PASS

Read-only export at 10:59:08–10:59:10Z retains identical reference content
before/after: 47 reference files / 41 native references. Archive 460,800 bytes,
SHA256 `241ebbcbb71f71c8ba017e3d27d2123e6a535de6c7a7124b5ef916933c815730`.
Export occurs after the original observer; it is compared to the original
07:21:17Z terminal API snapshot, not a restarted qualification window.

Nine distinct immutable settlement executions exactly match terminal API state,
including owner/Project identity, original ancestry, input/output SHA256 and
charge. Sum is 9 fixture cents / 180 tokens / zero Unknown among completed
attempts. Two Task acceptance records retain matching executor and verifier
identities, approved zero-exit commands and hash-verified accepted artifacts.
Both integrated commits are contained in the exported Project branch. The
grandchild Stage acceptance execution matches its settlement and terminal API;
settlement and loop-member hashes verify.

[The runtime receipt](evidence/stage-admission-reads-a02-runtime.json) retains
all bounded record identities and checks. Current-authority Go acceptance
validators were not rerun, and the parent outcome remains unsettled in the
terminal capture. Scoped archive reconciliation does not establish positive
overlap, join/root/Project acceptance, browser correlation or complete A02.
Fixture charges exclude infrastructure and human work. The full goal stays open.


### 2026-10-05 — Expected prerequisite holds qualified and checkpointed

Manager logs on clean `9f1f5fb0` show expected missing/unstarted native
prerequisites returned as errors with a requeue result. Controller-runtime
ignores the result when an error is returned. Real API regression first fails
on the requirement that an unaccepted dependent holds normally without intent
or reservation. The first implementation also fails: it rejects every joined
error, while AdmissionLease always joins the work result and cleanup causes,
even when only one non-nil cause survives. Both failures remain recorded.

The corrected classifier unwraps single-cause joins and classifies only four
exact missing/pending native acceptance sentinels as a 30-second normal hold
after condition recording. Multiple joined causes remain errors, preserving
release/renewal/cleanup/API failures. Fresh UID/version/read/deleting Stage and
configuration faults remain errors. Dependency watches can wake earlier. No
reservation, acceptance, cap, original window, model delay or policy is waived.

[Source receipt](evidence/stage-prerequisite-holds.json) records the executed
commands, source/log hashes, red/failed-first-green/corrected-green and process
audits. Final frozen 1,655-file qualification passes:

- `make lint-fix`: exit 0 / zero issues / 247.306s, source exact.
- `make test`: 2,117 top-level / 2,373 subtest passes / 45 packages; 159.255s
  unit wall within 300s CI; four owned servers naturally absent.
- Acceptance/prerequisite contracts: 14 top-level / 419 subtests, 165.604s.
- Task controller protocols: 54 top-level / 248 subtests, 73.425s.
- Stage controller protocols: 60 top-level / 176 subtests, 326.427s.
- Focused real API: 2 of 457 specs, both pass; 100.568s target / 81.298s
  Ginkgo; 455 excluded; two owned servers naturally absent.
- Test routing: all 2,646 tests complete and disjoint, 101.213s.

Local checkpoint `4750e2fd25853c707ddf0e3db52cd3b49c1af9a3` contains six
source/test files plus the bounded receipt. Normal hooks run without overrides;
chart hooks have no applicable files, not a new chart-gate pass. Qualified
source, main, original preservation branch and three original planning hashes
remain exact; index is empty after checkpoint. No remote publication.

Clean Git archive SHA256 `2869ee72d98208bf0effe54bd4526ff03dbd5aafe06a55d15f1644b78b344b98`
matches 1,652 committed qualification files and three ignored build outputs
through their committed embedded counterparts. Development overlays: zero.
Seven repository image builds and CLI begin from that archive; build/load/
rollout/fresh A02 remain IN PROGRESS / NOT RUN until actual terminal evidence.
Read-only pre-build baseline retains 169 image IDs, three containers, 13
volumes, 109 namespace objects and 27 repositories / 769 refs (657 native).
No speedup, concurrency, complete Stage/API, browser or production claim follows
from source PASS. Full adoption and representative coding workflow remain open.


### 2026-10-05 — Clean prerequisite-hold build and isolated preservation PASS

Exact `4750e2fd` archive and 1,655-file frozen source pass all seven repository
image builds plus CLI with zero overlays. Manager takes 162.251s, dashboard
31.889s; five dependencies take 0.832–2.177s and retain their prior image IDs.
CLI takes 108.264s with Go 1.26.3 darwin/amd64, SHA256
`013e277264e05a6885524d1b7fb5a8f9433a27ce7d10cbbfb64e2e737da238ab`. Docker client/server 29.5.2; Kind 0.31.0;
kubectl client 1.34.1. All seven config identities and digest references verify
through CRI. Changed manager/dashboard images load in 36.704s.

After builds, available VM disk is 539,296 KiB. Four exact unshared, reclaimable
regular binary-build cache outputs from the successful `9f1f5fb0`/`4750e2fd`
manager/dashboard windows are reclaimed by ID. Module/compiler cache mounts
are not selected. All 171 current images, three containers and 13 volumes remain
exact; 858,908 KiB exceeds the recorded 707,543 KiB import guard. No engine
restart or image/volume deletion. This pre-load capacity step is separate from
the build-phase no-prune statement.

Manager-only rollout passes in 5.931s, with original Deployment UID/RV/image
fences. Ready Pod `a9f272e3-811f-4e63-bea3-41f743c674e7`
has zero restarts and digest
`sha256:9c1106d76cd4123d3c8dc372c57730d60bb1812c3fc71a2a1753bc98c080c511`.
All 73 non-Pod identities/configs, 35 non-manager Pods and 30 original financial/
execution fields remain exact. All 27 repositories / 769 refs (657 native)
retain SHA256 `40f2395b5610ddefe69f0921e4091fc471ed13808f5d2202c1c3fecef4c5c0a4`.
All 169 pre-build image IDs remain among 171 images; available disk after load/
rollout is 549,200 KiB. No TLS/seed/config/cap/window changes or new CRB.

Original accepted conditions remain stable for 65.454s / 12 captures; observer
exits 0 in 66.522s, retaining exact execution/check/outcome identities, Job UIDs,
specifications and original 20 fixture cents / 200 tokens / one Unknown, with
no pending usage or active Pods for that original failed Project.

Captured new-manager logs from 11:29:59–11:32:42Z contain zero occurrences of
the two targeted pending/missing Stage acceptance error messages. Thirty-five
remaining error retries are 32 exhausted Task check windows and three Lease
errors. One interval is control-flow evidence, not a throughput comparison.
[Build/live receipt](evidence/stage-prerequisite-holds-repository-build.json)
retains exact identities, commands, hashes, capacity operations and limits.
Fresh unchanged-fixture A02 is next; complete browser, Stage/API, A03–A19,
F-93/default-parallel etcd, coexistence/import/rollback/release and the real
coding-cost workflow remain open. Production remains gated.


### 2026-10-05 — Fresh prerequisite-hold A02 starts under unchanged bounds

Clean `4750e2fd` CLI applies `repository-a02-holds-1791200303` in 4.168s,
exit 0; Project UID `fe601e3a-d664-4d76-86d6-c5641598aa07`, created 11:38:27Z.
Template bytes retain SHA256 `e6c40b7804e79e07ed2b15438c8611e55586885fe1077cc5d0fc66d6a20536a7`;
specification, inference ConfigMap UID/content, 12-second delay, 12-minute
verification windows / 20-cent budgets / zero repairs and 200-cent Project cap
remain exact. No historical Project/attempt revival or UID allowlist patch.

Original observer PID/PGID `95841` begins
`2026-10-05T11:38:27.742321+00:00`, immediately after creation, with a
40-minute wall bound. It captures actual transitions and per-container log
command exits/hashes, and does not redefine runtime clock origins.
[Fresh run receipt](evidence/stage-prerequisite-holds-a02-runtime.json) is
IN PROGRESS. Positive executor overlap, native branch/join/root/Project
acceptance, final reconciliation and actual browser correlation remain unproven.
All prior failed attempts and their settled/Unknown evidence remain separate.
The representative coding workflow follows concurrent acceptance; the full
adoption goal remains open.


### 2026-10-05 — Prerequisite-hold A02 executor overlap FAIL, 18s gap

Actual retained subagent intervals: Task `e2223a58-64ec-48c5-9c97-93cbd2d7fe2f`,
Job `4f0e3062-9f2f-42dc-9f6f-489eb298961d`, Pod
`05811edc-0656-44d7-808b-e7ad9c84eb54` runs 11:47:41–11:48:21Z, exit 0.
Task `168b1b48-e38a-4f21-93f3-f01d7a188eea`, Job
`e46e690f-1b8e-4961-80fb-dbebf3b19d8d`, Pod
`b0ba6427-0085-43f7-826b-3b702ee2e4f5` runs 11:48:39–11:49:18Z, exit 0.
Both belong to grandchild Stage `97b72b96-6631-42a8-a626-e93a1b1d309e`,
revision 1 / matching digest, and have no execution dependencies. Intent requests
are 46 seconds apart. The original observer remains active for acceptance,
recovery and accounting under its original bound, without restart or clock reset.

A concurrent dashboard startup reproduction uses the clean loaded image and
namespace-only read role at 11:48:17Z. It remains unready and logs forbidden
cluster-scope Project reads; its task-owned Deployment is scaled to zero after
capture. This activity is explicit: the failed overlap is real, but the run
is not an isolated comparative throughput benchmark. Subsequent dashboard
namespace source edits are not part of the deployed `4750e2fd` runtime.
[Updated receipt](evidence/stage-prerequisite-holds-a02-runtime.json) retains
these bounds. Do not repeat an unchanged fixture without a new evidence-based
correction. Full goal and representative coding workflow remain open.


### 2026-10-05 — Prerequisite-hold A02 terminal FAIL; native charges reconcile

The original `4750e2fd` observer exits 1 at 12:18:28.883812Z after
2,401.117s. Its original 40-minute bound and all fixture clocks/caps remain
unchanged. Actual executor overlap fails with an 18-second gap. Both independent
Tasks, the grandchild Stage and its containing branch retain accepted records;
the join executor completes and settles, but join/root/Project acceptance is not
observed by the original bound. Last changed object capture is 12:16:53.911666Z;
unchanged state continues through the last original observer read. No pending
usage, unsettled execution or active worker Pod remains in that capture.

Post-observer read-only Git export is fenced before/after and matches exported
reference contents: 563,200 bytes, 60 reference files / 53 native refs, archive
SHA256 `e8b48cc15b21a2d8ab43ae5e4886d92541860f9419f61fa06953f598160e92d2`.
Twelve unique immutable settlements reconcile to 12 fixture cents / 240 tokens,
with four accepted records. Eleven executions match final captured API state;
one superseded verifier matches its earlier retained original API capture
exactly. Original ancestry, input/output/artifact hashes and accepted integration
containment verify. Current-authority Go validators are not rerun. Fixture
charges exclude infrastructure and human work. Later progression cannot change
the bounded FAIL. [Runtime receipt](evidence/stage-prerequisite-holds-a02-runtime.json)
retains terminal exit, hashes, identities, records and limits.

This is the fourth failed overlap observation. Do not repeat the unchanged
fixture or enlarge delay/windows/caps. Next runtime work must measure admission,
Lease contention, Job activation and Pod startup before selecting a correction.
Captured manager error counts identify retry load, not queue or Lease duration;
no bottleneck or comparative speedup is established. Full A02 and coding workflow
remain open.


### 2026-10-05 — Dashboard ownership/cache source checkpoint and clean build

Actual selected-Task browser showed seven Project Jobs rather than its two
owned Jobs. Focused test reproduces eight rather than two, exit 1. Correction
passes eight focused tests for native/legacy descendants, same-name peers,
UID/namespace/kind membership, deduplication, missing selection, exact Pod
binding and obsolete response cancellation. Scope membership comes from the
selected pane's Project snapshot; Project rows and Task rows retain their
respective meaning. An absent scope never falls back to Project-wide inventory.

Task-owned namespace-only dashboard startup fails on forbidden cluster-scope
Project cache reads. Add explicit `--watch-namespace`; empty default retains
all-namespace cache behavior. Real informer HTTP test passes both default and
namespace boundary cases (one top-level / two subtests), including same-name
Projects in separate namespaces. An initial mapper fixture failure is retained
separately. No namespace read role is broadened.

Canonical frontend first fails TypeScript on the new test hook returning
VitestUtils; corrected hook returns void. `make dashboard-frontend` then exits 0,
449 tests / 53 files, 36.36s test duration / 122.323s target. Generated embedded
assets match that build. `make lint-fix` exits 0 in 85.367s. `make test` exits 0 in
149.535s: 2,118 top-level / 2,375 subtest passes across 45 packages. All 1,656
source manifest entries remain exact through required checks; manager/controller
source is unchanged. Source checkpoint `3a1d3c0d` contains eight reviewed paths,
512 additions / 60 deletions, including generated asset rename and bounded
receipt. Normal hooks run without overrides; both chart hooks have no applicable
files and are not reported as executed chart qualification. Protected planning
edits, `main` and the original preservation branch remain unchanged.

Exact checkpoint archive builds through `Dockerfile.dashboard` in 134.430s,
exit 0, zero overlays, 1,653 committed inputs exact. Archive SHA256
`ea524b7d3d011d4883022ae24dc9d3f6e86fca53e40454e999b49fca6d6f3f78`;
image config `sha256:66a07828f98fcb7d86910225d56fcf798ced88c2dc0f602c8738245f1c12724d`.
This qualifies the changed dashboard; the prior seven-image/CLI runtime build
remains attached to its original `4750e2fd` checkpoint.

Capacity guard initially prevents loading (493,828 KiB available versus
610,576 KiB required). Derived binary/npm/output cache pruning is recorded.
After build completion, reclaim one exact disposable Go compilation cache,
`igh46kovong9r8qrhd5lz6vgl` (898.3 MB logical). Later Docker Go builds recompile;
module cache, all 172 images / three containers / 13 volumes, source and retained
native evidence remain preserved. Available 1,865,980 KiB exceeds the unchanged
guard. No engine restart. Kind load exits 0 in 23.459s.

Only the original task-owned dashboard Deployment is patched with UID/RV/image/
replica fences, the new image and namespace flag. Rollout exits 0 in 15.397s;
Pod UID `dc1d0371-d3fe-4ae3-8f54-a9904297e14e` is ready, zero restarts, exact
config image ID. Original namespace-only read role and manager Deployment
specification/UID remain exact. Green startup logs contain no forbidden read.
[Dashboard receipt](evidence/workbench-roster-scope.json) separates source,
clean build, startup and browser qualification. Full workbench, adoption and
representative coding workflow remain open.


### 2026-10-05 — Scoped real browser ownership/log/accounting correction PASS

Clean `3a1d3c0d` dashboard with original namespace-only read role serves real
Project/Stage/Task inventory. Actual selection shows 12 Project dispatches,
seven in the grandchild subtree and two belonging to the selected Task, with
zero foreign Task rows. One-click tree selection and exact executor Job/Pod
binding agree on original immutable identity. Accounting matches live endpoint:
12 fixture cents / 240 tokens, zero Unknown / outstanding reservations.

Initial browser driver uses the wrong log CSS selector and exits 1; corrected
selector still times out because it incorrectly assumes nonempty subagent logs.
Both failures are retained. Actual screen shows Ended / zero retained lines;
direct exact Kubernetes subagent logs exit 0 with zero bytes. Source-qualified
check verifies that truthful empty terminal state, then binds worktree-checkout
on the same Pod and compares its one retained line exactly to direct logs
(258 bytes, SHA256 `f1f8cc930af5eb57d1d198c805cf7d9f4e8d35154dc39a3c9a4a5b4d11177f38`).
No application source changes occur between browser observations.

Desktop 1440×960 and 1280×800 expose all six default panes; 390×844 explicitly
switches to Agents and exposes both selected Task dispatches. All captures are
visually inspected; page width equals viewport width, runtime exceptions zero,
failed HTTP responses zero. An initial narrow capture left Explorer selected;
final driver asserts the actual pane switch rather than silently skipping it.
Task-owned Chrome profiles are closed; no user browser tabs are changed.

[Updated receipt](evidence/workbench-roster-scope.json) retains source/checkpoint,
build/image/Pod identity, exact procedures, failures, direct-source log results,
browser checks and screenshot hashes. A13/A15 scoped defect closure PASS;
complete criteria remain NOT RUN. Browser observations occur after the original
A02 bound and cannot turn its runtime FAIL into PASS. Role/model attribution,
full workbench/recovery/coexistence/import/rollback/release and the representative
coding workflow remain open. Production remains gated.


### 2026-10-05 — Reproducible loopback profiling identifies repeated accepted-Task work

Four original parallel fixtures retain positive-overlap FAIL; no unchanged rerun,
fixture delay/cap/window change, attempt revival or production deployment occurs.
Original independent Jobs spend 20/22 seconds suspended before activation and
6/7 seconds from Pod creation to executor start. The prior manager has no CPU
quota/throttling, but consumes roughly one core while qualification Jobs are idle.
Pinned controller-runtime disables default client QPS throttling; guessed QPS and
CPU-limit changes are rejected without evidence.

Checkpoint `a32b0bc2` adds only the optional `--pprof-bind-address` flag and
controller-runtime wiring, disabled by default, plus development documentation
and bounded receipt. Existing binary help rejects it with exit 2; qualified
clean image help accepts it with exit 0. Required lint has zero issues (69.728s);
`make test` exits 0 (143.857s), 2,118 top-level / 2,375 subtests / 45 packages,
unit wall 130.007s within unchanged 300-second CI bound. All 1,656 manifest
entries remain exact. Normal hooks run; chart hooks have no applicable files.
Protected planning edits, `main` and the preservation checkpoint remain exact.

Exact Git archive SHA256
`ef8a2359709cb6509eb1bf2bc1f8ace92a14eb6a11a0351a248cd9d88d68d59a`
matches 1,653 committed build inputs and three ignored frontend outputs through
committed embeds. Repository manager Dockerfile exits 0 in 328.753s, CLI in
98.286s; zero overlays. CLI SHA256 matches the prior qualified binary. This is
a changed-manager/CLI diagnostic build, not seven newly rebuilt components.
Dashboard remains `3a1d3c0d`; other component qualification retains `4750e2fd`.

Unchanged 610,576-KiB import guard refuses 515,296 KiB free before import.
Reclaiming exact disposable npm output cache `tp8s1d0caaaor9mfz6jir1k3k`
(206.1 MB logical) does not recover physical headroom; second guard refusal is
retained. Reclaim completed-build Go compiler cache `jouo7ctgv0awf7s4pieroo17x`
(1.041 GB logical), preserving module/npm download caches, all original images,
three containers and 13 volumes. Free 1,553,156 KiB exceeds unchanged guard;
Kind import exits 0 in 22.428s. Future Docker Go builds recompile. No engine restart.

The original qualification manager restarts during shared-node build load,
exit 1, previous logs contain failed lease renewal / leader election lost.
The older preserved development manager also runs on this node. Do not attribute
the entire original dispatch gap to manager CPU, or treat this as an isolated
throughput benchmark. Original bounded fixture acceptance remains FAIL.

UID/RV/image/original-argument-fenced rollout changes only isolated manager image,
source annotation and explicit `--pprof-bind-address=127.0.0.1:6060`. Ready in
3.044s; new Pod UID `1b943a03-bd5a-4021-b117-e6213d487e85`, zero restarts,
manifest digest `sha256:fa022dcff430a32727cbcef8e2c60a9b216059c948d9a1c33548d2f63cdbfaad`
resolves to built config `sha256:6a585efaa57e7f0e9a5646dc19c0a6651459a7925c2e2a25ba55c5577ab94dce`.
Preserve 95 non-Pod UIDs/configuration, 48 non-manager Pod UIDs, 38 original
financial/execution snapshots and 28 repositories / 829 refs (711 native),
catalog SHA256 `9b7fba04a56b682771f9e002f82c8c33f1017261958743e87749639f608bdd86`.
Original accepted conditions stay stable 61.727s / 11 captures, conservative
20-cent / 200-token / one-Unknown retained settlement exact.

Temporary exact-Pod loopback port-forward obtains a private 15-second CPU profile
with Pod UID/image/restart fences before and after. Profile SHA256
`d6bfee9d0e2c4a27532ba181bf8b7ce5ded27b0e9eaad849c1e8904e658b0ad5`;
28.79 CPU sample seconds. Cumulative Task reconciliation is 56.76%, acceptance
40.47%, checker input read 29.70%, new checker input validation 25.56%, canonical
JSON 21.47%. These nested percentages are not additive. Read-only acceptance
observation and redundant independent-evidence validation warrant focused
investigation; no optimizer, improvement or fresh acceptance is qualified yet.
Port-forward closes. Raw profiles/logs/runtime captures remain private;
[bounded receipt](evidence/stage-admission-latency-profile.json) records commands,
source/image identities, executed counts, resource actions and qualification limits.


### 2026-10-05 — Accepted-Task observation candidate checkpoint; extended gate held

Runtime profile points to repeated accepted-Task validation under the Project
Lease. New actual API regression holds that Lease for another writer: existing
reconciliation returns one-second contention polling instead of ordinary
30-second accepted observation. RED exits 1, one of two selected specs fails;
log SHA256 `4275c29ff7d1fc783f79e890dc301ca8ee7a307f0b5c94c2c9820423e98eb518`.
Read-only path selects only an existing current-generation accepted condition,
then validates native acceptance, current exact independent checker evidence
and final Task UID/RV. It grants no admission/publication authority and performs
no Lease, status or reference write. Missing/stale conditions retain leased
publication; completion/accounting recovery remain earlier in reconciliation.
Initial GREEN exits 0, two of 457 specs execute, log SHA256
`fc337de6580869feee12a75a245a9b6cbb5d7864fec1a0c970f2e7f8e0f61c01`;
zero Lease reads, original lease/conditions/executions/budget exact.

Broader negative cases add a current hold and inconsistent checker output.
First lint fails goconst on the third acceptance-reason literal; shared constant
preserves the exact string. Corrected lint exits 0 / zero issues (218.289s),
required unit exits 0 (185.202s), 2,118 top-level / 2,375 subtests / 45 packages,
unit wall 166.990s within 300 seconds. Task protocol 54/248 passes (69.138s);
Stage protocol 60/176 passes (348.322s); focused Stage 14/419 passes (174.857s).
Full suites remain separately unqualified.

Checkpoint `9c2328b6` contains four Go paths plus bounded receipt (294 additions,
two deletions), with extended API/build/runtime limits explicit. Normal hooks
run without overrides, chart hooks have no applicable files. Planning/main/
preservation checkpoint remain exact. Git archive SHA256
`405e5950aec0a39f817970aac132db1f6d93dd25436d5a5d118dcf38941371a2`
matches 1,653 committed source inputs and three ignored frontend outputs through
committed embeds. Repository manager build exits 0 in 382.276s, config image
`sha256:b4c4bd3899f24fac0f44131e6b9cbbb32c99d79b293f820ef1a7297a93331a97`.
CLI launch initially races archive preparation and exits before compilation;
retry after source receipt exists exits 0 in 90.175s and matches original CLI
SHA256 `013e277264e05a6885524d1b7fb5a8f9433a27ce7d10cbbfb64e2e737da238ab`.
Zero overlays. These are changed-manager/CLI builds, not seven new component builds.

Extended API run executes five of 457 specs: four pass, one fails in 437.158s,
log SHA256 `cab738b4474b489f86fc2752eba805d5478ebf0c59c985696f1afb033e0f1096`.
Kubernetes correctly rejects the negative fixture's attempted terminal receipt
change with 422 / immutable receipt. Do not weaken the webhook. Correct only
the test: live verification hold remains writable; checker mismatch is supplied
in an observation snapshot and must fail against the retained receipt. Only
`stage_task_acceptance_api_test.go` differs from the built candidate; production
source is exact. Corrected required lint/unit, affected API case and tier routing
are IN PROGRESS. Candidate import/rollout and fresh concurrency remain NOT RUN.
Original diagnostic `a32b0bc2` manager remains deployed; original A02 is FAIL.
[Receipt](evidence/stage-accepted-observation.json) and the single current matrix
keep the partial source/build qualifications separate from runtime acceptance.


## 2026-10-05 — Corrected source qualification, isolated rollout and fresh concurrency observation

Fixture-only checkpoint `8f801da0` preserves immutable terminal receipt validation.
Corrected lint exits 0 in 176.010s; `make test` exits 0 in 192.154s,
2,118 top-level / 2,375 subtests / 45 packages, unit wall 174.424s within
300 seconds. Affected Task acceptance API executes two of 457 specs, both pass
in 99.578s; log SHA256 `4579de01bf00f3ae8b740595f8757481f51b50330d30141c85cb03674ba8b4f8`.
Tier inventory exits 0 in 115.928s: 2,647 tests complete and disjoint. Owned
API/etcd processes terminate and all 1,656 qualified source inputs remain exact.
Prior four passing API cases and focused protocols remain recorded separately;
full API is NOT RUN and full Stage retains its historical watchdog failure.

Clean `9c2328b6` manager/CLI and corrected `8f801da0` qualification differ only
in the API test file. Every production/embedded input matches, with no source
overlay. After successful builds, reclaim only one completed unshared compiler
cache: available capacity 200,380 → 1,238,704 KiB. All 173 original image IDs,
three containers, 13 volumes and dependency-download caches remain exact; no
engine restart. Future Docker Go builds must recompile. Kind import exits 0
in 22.087s; manager-only rollout exits 0 in 5.600s at 14:16 UTC. Deployment UID,
arguments, namespace configuration and loopback profiling setting are retained.
Runtime digest `sha256:b0475ecfd313323034bcf00b59a8e416d95c2cabc5a9321b12fca585ab91c148`
resolves to the built config image. All 95 non-Pod identities/configurations,
48 non-manager Pod UIDs, 38 financial/execution snapshots and 28 repositories /
829 refs (711 native) remain exact. Retained accepted Tasks remain stable for
63.804s / 11 captures with original conditions, clocks, charges and Unknown evidence.
This does not accept an older failed A02.

A fenced 15-second loopback CPU profile succeeds on the new zero-restart manager.
Task acceptance remains CPU intensive. Post-restart timing/retained state and
shared-node load prevent an isolated comparative throughput claim. Temporary
profiling port-forward is stopped; raw profile remains private.

The first fresh CLI launch fails before execution because private-artifact chmod
removed the CLI executable bit. Observer also exits before loading identity.
Retain both failures, verify the generated Project absent, restore owner execution
on the hash-identical binary, and retry with apply success required before observing.
Real repository-built CLI apply exits 0 in 5.119s; fresh Project
`repository-a02-observation-1791210201`, UID `18f74a3a-1611-4a9b-8333-efa3a9f0131e`,
created 14:23:26 UTC. Original deterministic fixture template, inference deployment,
clocks and caps are unchanged. Observer starts 14:23:27 UTC with the original
2,400-second bound; no older fixture is revived. Status is IN PROGRESS, not PASS.
Positive worker overlap, every branch/join/root/Project native acceptance, complete
attempt/accounting reconciliation and actual browser evidence remain required.
The representative coding workflow follows only after this milestone passes.
See [bounded receipt](evidence/stage-accepted-observation.json) and
[current matrix](current-acceptance.md). Full adoption and production remain open.


## 2026-10-05 — Fresh A02 demonstrates actual independent executor overlap

Same fresh Project UID `18f74a3a-1611-4a9b-8333-efa3a9f0131e`, unchanged
fixture and repository-built `9c2328b6` manager. Two grandchild revision-1 Tasks
with plan digest `73d2c2aa42542e0ee752849a5eeecb8e3e5e3652409571bab5b87b43624a46d6`
have actual subagent container overlap **17 seconds**. Third worker runs
14:37:24–14:38:03 UTC (39s); first worker runs 14:37:46–14:38:33 UTC (47s).
Both exit 0. Pod UIDs `da01ee4b-21a8-44f0-974f-a060ed5f4640` and
`18622504-85ca-4ac8-8193-ab8916463615` bind to exact original Task executor
Jobs; verifier containers are excluded from this timing measurement.
Request-to-start is 47s and 98s respectively; Pod-creation-to-start is 6s and 7s.
Positive executor overlap passes this scoped criterion. Full A02 remains IN
PROGRESS: independent check, every branch/join/root/Project acceptance, complete
ledger and actual browser evidence are still required within the original bound.
No comparative throughput or accepted-coding economics claim follows from overlap.

Inspect retained dependency-image recipes and copied source paths against
`4750e2fd` → `9c2328b6`: all worker, credproxy, push, reporter and Git HTTP inputs
are unchanged, with original built image identities retained. These are inspected
input identities, not five fresh builds or byte-identical reproducibility claims.
The dashboard imports `internal/controller`, so its `3a1d3c0d` compiled closure
contains changed controller source and cannot be called identical to `9c2328b6`.
Record that rebuild requirement separately; avoid build load during this bounded
runtime observation. [Receipt](evidence/stage-accepted-observation.json) records
exact Task/Job/Pod timing and inspected build limits.


## 2026-10-05 — Fresh accepted Task correlated in the real browser

Same bounded A02 run: both independent Tasks accept by 14:43 UTC; grandchild
Stage accepts by the 14:46:30 capture. Join Task has no execution intent while
its containing accepted-Stage prerequisite remains unavailable. Complete root/
Project acceptance and final ledger are still pending; original observer stays live.

Existing clean `3a1d3c0d` dashboard, Pod UID
`dc1d0371-d3fe-4ae3-8f54-a9904297e14e`, serves the fresh Project and accepted
third Task UID `a195ec7a-579b-4fec-9d56-294fdf264e7c` in actual Chrome 154.
Project roster 10 → grandchild subtree 7 → exact Task 2, no foreign owner rows.
One-click selection binds executor Job UID `7b84c8db-38e3-4ef3-96d7-21a430f1ec36`
and Pod UID `da01ee4b-21a8-44f0-974f-a060ed5f4640`. Empty subagent stream is
truthfully ended; checkout container emits one timestamped line matching direct
Kubernetes logs exactly (258 bytes). First driver attempt omits timestamps in
its direct expected log and fails comparison. Inspect the actual screen/DOM and
`PodLogOptions.Timestamps=true`, retain failed artifacts, then recapture direct
logs with `--timestamps`. No app code or fixture mutation. Corrected driver exits
0: exact logs, scope ownership and accounting pass. Browser snapshot reports nine
settled fixture cents / 180 tokens, zero Unknowns and one live reservation; this
is a running snapshot, not final accounting. Desktop 1440×960 and 1280×800 show
six panes; 390×844 gives one-click Agents access with both rows. All screenshots
visually inspected; no page overflow, runtime exceptions or failed HTTP responses.
Task-owned Chrome closes and dashboard loopback port-forward stops. Raw artifacts
remain private. Complete accepted artifacts/root/Project browser correlation and
candidate dashboard compiled-closure qualification remain outstanding.
See [receipt](evidence/stage-accepted-observation.json).


## 2026-10-05 — Original fresh A02 bound ends FAIL; overlap and retained ledger qualify within scope

Same Project UID `18f74a3a-1611-4a9b-8333-efa3a9f0131e`. Original observer
exits 1 at 15:03:27.750 UTC after 2,400.693s; log SHA256
`595fa5a2f135e1e101ae7d6a70ff53a8ee1cfc681fb945ccc4261a8de232124f`.
No restart or clock/cap edit. Independent executor overlap remains 17s. Both
Tasks and grandchild have current accepted conditions; containing first Stage
accepts at 14:52:41, then its current Ready becomes `StageAcceptanceUnverified`
at 14:58:27 after `native retained references changed during observation`.
Original native receipt remains retained. First join intent 14:52:53, reservation
14:54:33 and Job creation 14:56:14 all follow required accepted prerequisites;
zero premature intent observations. Join executor completes and settles, but
its check remains Requested without Job UID at the original bound. Join/root/
Project acceptance is absent. This is a complete A02 FAIL despite positive
concurrency and scoped real-browser evidence.

Post-observer export 15:04:16 API capture fences native refs before/after, with
59 references and 563,200 archive bytes. Twelve unique native settlements match
API exactly, including one superseded verifier matched to its original retained
API capture; 12 fixture cents / 240 tokens, zero Unknowns or pending usage.
Four native acceptance records verify retained artifacts/checks and branch
containment. Original terminal capture has three current accepted conditions;
retained native acceptance count is not current accepted Project success.
Independent current-authority Go validation is not rerun by this archive audit.
The join's unresolved check and original failed bound stay explicit.

Current scope is source-qualified read-only accepted Task observation, clean
manager/CLI builds, preserved original state, positive worker overlap and one
accepted Task's actual browser correlation. Full concurrent acceptance, final
browser/artifact evidence and current dashboard compiled-closure rebuild remain
open. Next correction must address remaining Stage acceptance observation/recovery
and delivery contention; unchanged reruns or expanded clocks would not qualify it.
[Runtime receipt](evidence/stage-accepted-observation-a02-runtime.json) and
[current matrix](current-acceptance.md) retain the failure and partial successes.


## 2026-10-05 — Original failed check cleans up; accepted Stage writer contention reproduces and corrects in source

Original failed A02 UID remains unchanged. Its unstarted join check expires
naturally: Requested 14:58:35 → Failed/settled at 15:10:47 UTC with zero cents,
no Job UID or output. Post-bound observation finds no active Project Pods and
unchanged 12 fixture cents / 240 tokens, zero Unknown/pending usage. A separate
15:22:47 API/native export retains the original export and fences 60 refs /
573,440 archive bytes. Reconciliation matches 13 unique settlements (12 paid,
one failed unstarted zero settlement), four retained acceptances and original
ancestry/artifacts exactly. This recovery does not accept the failed join or
change the original 40-minute FAIL.

Checkpoint `047d6954` records that bounded failure and its scoped successes.
Observe the next contention target in source: already accepted Stage observation
still acquires the same Project writer lease. Add one discriminating controller
regression holding that lease with another writer. RED exits 1: one Lease GET
and 1s retry instead of 30s; original accepted condition alone never supplies
publication authority. Focused correction selects only existing current-generation
Ready=True/StageAccepted, verifies current native proof, original Project protection,
cleared pending usage, stopped original work and final Stage UID/RV/receipt, and
performs no Lease/status/reference/reservation write on successful observation.
Missing/currently false conditions retain leased restoration/publication. Existing
accounting recovery remains before this read. Shared read validation also strengthens
the leased condition publication's final Stage fence.

GREEN exits 0 in 147.569s (package 99.434s): three selected controller cases pass.
New foreign-writer case verifies zero Lease reads and unchanged whole Stage,
Project, lease and reservations; original expiry/rollback and changed-child
invalidation remain passing. Log SHA256
`4b59dca38e99963f3d13d90929eb06995ad2dab175600095f4822c9fe151ddf2`.
These use synthetic native output and a fake authoritative Kubernetes client;
they are source evidence, not a real API counter case or runtime qualification.
Freeze 1,656 source inputs and start required lint/unit, affected Stage protocols
and complete/disjoint tier inventory. These gates are IN PROGRESS. Candidate
build/rollout/fresh complete acceptance are NOT RUN. Runtime remains qualified
`9c2328b6`; no clocks, caps, original receipts or installed config are changed.
[Focused source receipt](evidence/stage-accepted-stage-observation.json) and
[current matrix](current-acceptance.md) retain all exclusions.


## 2026-10-05 — Accepted Stage source checkpoint and required gates pass; clean build begins

Normal-hook checkpoint `2c5eed86cf22d66508073dfc94cb3d7dceb5d52a` contains
two production Go paths, one discriminating test path and the scoped receipt.
Protected planning hashes, main and the preservation branch remain exact;
the index is empty after the commit. Hook chart checks are skipped for these
paths, not claimed as executed passes. All 1,656 frozen source inputs remain
exact through lint (252.121s), unit (206.597s; measured unit wall 186.580s
below the 300s CI bound), Stage protocols (397.403s), and inventory (141.568s),
all exit 0. Unit executes 2,118 top-level tests / 2,375 subtests / 45 packages;
Stage protocols execute 61 top-level / 176 subtests. Inventory partitions
2,648 top-level tests completely and without overlap; it is not 2,648 executed
tests. Owned API-server/etcd descendants are absent after their checks.
Real API counter-case and complete API/Stage suites remain unqualified.

Clean source archive SHA256
`96ff12ab8a4187e6f5815011af08beeb4d94f67693096657b4887feb1d61f08f`
contains 1,653 matching tracked source entries; three ignored frontend build
outputs match their committed embedded counterparts. Development overlay
count is zero. Five retained dependency-image recipes/copied source prefixes
remain unchanged; this is input inspection, not five new builds. Dashboard
imports changed controller production code, so it requires its own clean rebuild.

Before building, reclaim only five verified unshared/reclaimable compiler
output cache IDs (manager x2, reporter, push, credproxy). Original 174 image IDs,
three containers and 13 volumes remain exact; no engine restart. Available
Kind-node disk rises to 1,218,908 KiB. Manager build is IN PROGRESS; CLI and
dashboard builds, isolated rollout/preservation and fresh complete A02 acceptance
remain pending. Original failed fixture clocks/caps/results are unchanged.
[Source/build receipt](evidence/stage-accepted-stage-observation.json) and
[current acceptance](current-acceptance.md) retain qualification limits.


## 2026-10-05 — Same-checkpoint manager/dashboard/CLI qualify and preserve current state; fresh A02 starts

Clean checkpoint `2c5eed86` manager build exits 0 in 400.654s, dashboard in
53.440s and CLI in 114.894s. Source archive and all 1,656 qualified working
inputs remain exact; zero overlays. Dashboard Go backend compiles current
controller changes; matching unchanged frontend steps reuse BuildKit outputs.
No new frontend test execution is claimed. CLI first sandbox attempt fails
before compilation on existing compiler-cache access; retained separately,
same-source build with cache access passes. No source workaround is introduced.

Disk reaches zero availability during compilation. Five disposable compiler
outputs and eleven obsolete source-copy caches are selected by exact verified
unshared/reclaimable IDs. Source-cache cleanup does not immediately restore
visible headroom. A proposed npm installation-cache cleanup stops at its guard
before mutation; that cache is retained. After both builds finish, completed
manager output and the completed Go compiler cache are reclaimed. All original
174 image IDs, three containers and 13 volumes remain preserved, along with
both new images; no Docker engine restart. Disk before import is 984,704 KiB.

Kind imports pass (manager 25.040s, dashboard 14.930s), with built image config
digests matching CRI and pinned manifest references. Manager rollout 4.286s
and dashboard rollout 13.443s both exit 0. Only image/source annotations change;
namespace read-only dashboard settings and existing loopback profile argument
remain exact. New Pods are ready, zero restarts. Full current preservation
passes: 115 non-Pod UIDs/configurations, 59 non-runtime Pod UIDs, 46 original
financial/execution objects, 29 repositories / 889 refs (765 native),
catalog SHA256 `532ec80fe259e1b31b0e38784c6863181a625e8334ec9d0fb110f7b99fe77c18`.
All 19 prior accepted conditions, original budgets/executions/specs/Job UIDs
stay exact for 61.149s / 10 captures (observer exit 0 in 62.514s). The previous
failed A02 does not become qualified by this stability observation.

Fresh real CLI apply exits 0 in 4.438s.
Project `repository-a02-stage-observation-1791215569`, UID `feea40fc-a2dd-4cec-a6ed-66ed710ffa8c`, created
2026-10-05T15:52:53Z, is independent of every prior failed fixture. Same
fixture template SHA256 `e6c40b7804e79e07ed2b15438c8611e55586885fe1077cc5d0fc66d6a20536a7`,
12m/20-cent verification cap, max repairs zero, 200-cent Project cap, executor
limit two and 12s inference delay remain unchanged. Original 40-minute observer
is IN PROGRESS. Positive real executor overlap, every branch/join/root/Project
current native acceptance, complete settlement/artifact audit and actual browser
correlation remain exit criteria. Representative real coding workflow remains
NOT RUN, following that complete milestone.
[Build/preservation receipt](evidence/stage-accepted-stage-observation.json),
[fresh runtime receipt](evidence/stage-accepted-stage-observation-a02-runtime.json)
and [current matrix](current-acceptance.md) record current scope and exclusions.


## 2026-10-05 — Build/start evidence checkpoint and compact current matrix

Normal-hook documentation checkpoint `0b240be6e9b9749b177e31d83c6de69e024a0c8d`
records qualified matching builds, all current-state preservation and fresh
Project identity. Source inputs, protected planning hashes and the index remain
exact after hooks. The original observer starts 2026-10-05T15:54:07.917151+00:00 (PID
33591, PGID 33591), retaining its 2,400-second bound; original
deadline is 16:34:07.917151 UTC. No observer restart or cap change.

Keep the current matrix compact: current isolated source/build scope and the
19 acceptance rows remain; superseded diagnostic/build narratives stay in this
historical record and their receipts. Prepare a separate read-only native audit
module that imports the exact clean source, uses uncached live API Get/List and
checks exactly three Tasks, four Stages and the Project against a fenced Git
export. This harness is NOT RUN; it introduces no production source or build
overlay. Live Git references must be recaptured unchanged after validation.
Fresh acceptance and representative coding economics remain unqualified.


## 2026-10-05 — Fresh same-build A02 proves 23 seconds of actual executor overlap

Fresh Project UID `feea40fc-a2dd-4cec-a6ed-66ed710ffa8c` retains the original
observer/deadline and all fixture caps. Native Stage UID
`27e7a2cb-a54a-4a78-8e05-8f86a0daa944`, revision 1, manifest digest
`73d2c2aa42542e0ee752849a5eeecb8e3e5e3652409571bab5b87b43624a46d6`
owns both independent executors. Third Task UID
`dd181a01-605f-4fcd-8b6d-6d01acd04e4a`, Job UID
`ec2e80f5-f18b-4fb1-b85c-4fb854621bc9`, Pod UID
`870af1fd-5d32-4de7-a9d0-b59b1fda4dc9` runs 16:03:12–16:03:50 UTC
(38s), exit 0. First Task UID `d3a3cb31-8a9b-4898-a4e8-9964bd5ca22b`,
Job UID `54d59b04-c0a7-4199-ac50-49330b15243f`, Pod UID
`73c392c1-f205-4b2c-857f-ab9e8e14937a` runs 16:03:27–16:04:09 (42s),
exit 0. Intersection is exactly 23 seconds; configured capacity is not used
as a substitute. Request-to-container-start is 52s / 103s; Pod creation to
container start is 5s / 6s, respectively. The runtime receipt retains intent,
reservation, dispatch-start, Job and Pod timestamps and identities.

At 16:05:39 UTC both executor receipts are Completed/settled; four planners
and both executors account for six fixture cents / 120 tokens. Independent
checks are Requested; join has no executor intent. Acceptance is not yet
observed, native cost/archive reconciliation and actual current-build browser
remain pending. Original failed runs remain unchanged. This scopes concurrency
PASS without claiming complete A02 acceptance or general throughput gain.
[Fresh runtime evidence](evidence/stage-accepted-stage-observation-a02-runtime.json)
and [current matrix](current-acceptance.md) retain that distinction.


## 2026-10-05 — Both fresh Tasks accept; same-build browser observes exact scope/log/accounting

Third Task current acceptance transitions True at 16:06:47 UTC, first observed
16:06:49.657; first Task at 16:08:58, first observed 16:09:02.575. The additional
first-Task integration check is retained in the original window/budget; executor
and earlier paid check are not discarded. Recorded running snapshot is nine
fixture cents / 180 tokens, zero Unknown-cost dispatches/reservations.

Actual Chrome 154/Node 22.22.1 browser against same-checkpoint `2c5eed86`
dashboard passes scoped checks: Project roster 9 → grandchild 6 → accepted third
Task 2, no foreign Task owner; exact executor Job UID
`ec2e80f5-f18b-4fb1-b85c-4fb854621bc9` and Pod UID
`870af1fd-5d32-4de7-a9d0-b59b1fda4dc9` selected in one action. Empty ended
subagent log and emitted worktree-checkout line match direct Kubernetes logs
with timestamps (258 bytes, SHA256
`d6e41ddd52e4e8d33b32209ec56addbb4ff608dd25d59406c0e6657d4183a1a3`).
Accounting matches real endpoint. Screenshots at 1440×960 and 1280×800 show
six panes; 390×844 reaches Agents with two rows. All three are actually viewed;
no page overflow, runtime exceptions or HTTP failures. Graph panning/clipping,
full layout/keyboard procedures and accepted artifact/root/Project browser
correlation are not qualified by this scope. Dashboard Pod UID/image/status
remain exact before/after; owned Chrome exits and loopback port-forward stops.
No API interception or backend mutation. Running accounting is not the final
complete cost/archive reconciliation.

Copied join analysis initially retained prior fixture UID literals, matching
zero current prerequisites. Retain that zero-match result as non-qualification,
replace only the evidence driver's UID mapping after validating Task/Stage
containment, and rerun all original captures. Both current Task acceptance
observations now match. Grandchild/first Stage acceptance and join intent remain
pending; no fixture clock/cap/runtime edit.
[Current runtime/browser receipt](evidence/stage-accepted-stage-observation-a02-runtime.json)
retains screenshot hashes, exact identities and qualification limits.


## 2026-10-05 — Fresh grandchild accepts; original observer boundary remains fixed

Grandchild UID `27e7a2cb-a54a-4a78-8e05-8f86a0daa944` outcome
`tide-stage-outcome-9753439819dae26bde2d0ca7288ab78de4c29016`, Job UID
`9bc20185-1569-4515-b7d5-5b8d905b3568`, is requested 16:10:47, dispatch
starts 16:12:02 and finishes 16:13:08 UTC. Original receipt settles one
fixture cent. A 16:14:47 authority attempt rejects changed verification-loop
financial sources; no source/clock/cap intervention. Current Ready=True /
StageAccepted transitions at 16:16:19, first captured 2026-10-05T16:16:23.077216+00:00.
Both independent Task accepted conditions remain current. At this observation,
10 fixture cents / 200 tokens are recorded and join intent is absent.

Containing first Stage, join, second Stage and root/Project acceptance remain
pending. Original observer deadline stays 16:34:07.917151 UTC. Independent
native/archive and final artifact/root/Project browser correlation remain pending;
no acceptance claim is inferred from a completed Job or this partial progress.
[Fresh receipt](evidence/stage-accepted-stage-observation-a02-runtime.json)
retains exact original attempt, timestamps and current acceptance scope.


## 2026-10-05 — Fresh containing Stage accepts and join intent follows all prerequisites

Containing first Stage UID `8055ef6b-3ba6-4e90-8f09-7d991e894411` current Ready=True / StageAccepted
transitions 2026-10-05T16:26:55Z, first captured 2026-10-05T16:26:56.734155+00:00.
Original outcome Job UID `77fe01ea-f6ae-4692-b79f-a1bce84e66c2` worker
container runs 16:20:28–16:20:46 UTC, exit 0, Job Complete at 16:20:51.
Worker completion precedes later accounting/acceptance; elapsed time is not
reduced to container runtime. Recorded Project spend is 11 fixture cents /
220 tokens. Both Tasks and grandchild acceptance remain current.

Join UID `5b31029f-465d-4aaf-992b-fe22ad27e923` now has its first execution
intent. Analysis replays original captures using validated current identities,
requires all four prerequisites (two Tasks, grandchild and containing Stage),
and compares their acceptance transitions with intent/reservation/Job creation.
The full result stays in the runtime receipt; join/root/Project acceptance and
final native/browser audit remain pending. Original deadline is unchanged
at 16:34:07.917151 UTC. This is partial fresh progress, not complete A02.


## 2026-10-05 — Same-checkpoint fresh A02 ends FAIL at original bound; current Stage acceptance invalidates

Original observer exits 1 after 2400.907s, ending
2026-10-05T16:34:09.006190+00:00; log SHA256 `9370c46b783a4d555a1c08c110ba88d119f2c908290d322c9c94ca2b597466d6`. No restart,
clock reset or cap enlargement. Full join/root/Project acceptance is absent.
The 23s executor overlap, both independent Task acceptances and scoped same-build
browser PASS remain scoped successes. Four native acceptances were observed
earlier; grandchild becomes Ready=False/StageAcceptanceUnverified at 16:32:47
UTC, first Stage at 16:32:48 during join advancement. Exact manager errors are
`accepted evidence changed during observation`, `native retained references
changed during observation`, and `project identity or resourceVersion changed`.
Original-bound current acceptance therefore covers only the two Tasks. Join
executor is Completed/settled; its independent check is absent at the bound.
Recorded spend is 12 fixture cents / 240 tokens, zero Unknowns.

This correction has not qualified complete concurrent acceptance. Preserve
original receipts and failure; independent fenced native export/reconciliation
and current-authority read audit are now underway. Post-bound work or recovery
will be dated separately and cannot revise this result. A 15s diagnostic profile
is captured only after the observer ends, from the same ready zero-restart manager;
loopback forward stops afterward. It is shared-node diagnostic evidence, not a
comparative throughput benchmark. Representative coding measurement remains
NOT RUN behind complete concurrency.
[Failed original-bound receipt](evidence/stage-accepted-stage-observation-a02-runtime.json)
and [current matrix](current-acceptance.md) retain exact qualification limits.


## 2026-10-05 — Failed-run native ledger reconciles; live audit retains export mismatch

Normal-hook checkpoint `b2a4ff59` preserves the original-bound FAIL before
subsequent diagnostics. Fenced native export observes API at 16:35:11.936 UTC,
563,200 archive bytes and 59 refs, with exact before/after reference content.
Independent archive comparison reconciles 12 unique paid settlements / 12 fixture
cents / 240 tokens and four retained acceptances, with exact input/output hashes,
original ancestry, verifier artifacts and terminal/original historical execution
receipts. Earlier paid first-Task check remains retained; no duplicate attempt
or accepted owner. This does not restore original-bound current acceptance.

Separate auditor module compiles against clean `2c5eed86` in 11.930s, exit 0,
no production source changes or build overlays. Uncached live Get/List plus
exported native verification executes 16:38:55–16:39:35 (39.532s), exit 1: two
Tasks and both formerly accepted Stages pass at that later API observation;
join Task, second Stage, root Stage and Project remain unaccepted/pending.
Live reference content is stable across the audit but differs from the older
export (later join-check reference); result is not exact current-state
qualification. Preserve that mismatch and take a separate fresh export before
rerunning. Later condition restoration does not change the original failure.

Fenced 15s post-bound CPU profile covers 16:35:13.994–16:35:29.450 UTC,
170,148 bytes, SHA256
`5b21a46f764456d9bac681363ae485adbfeeb559716b686d8ab601c23a4320fc`.
Same manager UID/digest, ready/zero restarts before and after; loopback forward
stops. CPU samples total 45.13s (300.84%); cumulative Task reconciliation is
50.01%, leased work 44.56%, Stage acceptance verification 21.05%, Task check
preparation 22.27%, Task acceptance 23.16%, JSON decode 20.10%. These nested
values are not additive. This shared-node post-bound profile is diagnostic, not
an isolated comparison or demonstrated speedup. Repeated semantic validation
and observation invalidation/recovery remain the next investigation targets.


## 2026-10-05 — Matching export/live audit confirms four accepted scopes, four pending

Separate fresh native export captures API at 16:42:10.406 UTC, 573,440 bytes
and 60 refs. Same clean-source read-only auditor runs 16:43:06.450–16:43:40.874
UTC (34.424s), exit 1. Reference content matches the export and remains exact
before/after the audit. Uncached live Get/List plus native acceptance validators
pass both independent Tasks and grandchild/containing Stage. Join Task lacks
an acceptance receipt; second/root Stages lack authoritative outcome execution;
Project waits for independently accepted root. All eight scopes are checked.

The original 40-minute FAIL is unchanged. Automatic restoration of two current
Stage conditions is later diagnostic evidence, not completion within the bound.
Later Project accounting records 22 cents / 240 tokens and one Unknown; this
includes conservative exposure and must not be conflated with the original
12 paid settlements / 12 fixture cents. Join-check dispatch/recovery and final
settlement reconciliation remain required. No source, cap or clock intervention.

Auditor binary SHA256 `85f0b7ac83124ea6c7db2f93b2fa62b118981940b00384d0b20efed74c446548`;
result log SHA256 `0fa66ef2fbd42b1b40c556f872e5b4bcbdbcc9b9f6e9a0d392c9216d32c681a8`.
[Runtime receipt](evidence/stage-accepted-stage-observation-a02-runtime.json)
preserves both the earlier export mismatch and this exact-match result.


## 2026-10-05 — Join dispatch exhausts retained duration headroom; Unknown remains

Read-only live capture at 16:52:26.872 UTC confirms original join executor
Completed/settled at one fixture cent, but check
`tide-stage-check-d99e0fad8591cd0ae6a61456dd2bc65ed1dfec3e` is settled Unknown,
10 cents, without a bound Job UID. Requested 16:32:48, reserved 16:34:40,
dispatch-start intent 16:35:13, terminal 16:35:59. Project totals 22 cents /
240 tokens / one Unknown; no pending usage field or active owned worker Pods
is observed. Twelve owned Jobs remain. Final Unknown native archive is not
yet independently reconciled; absence of a bound UID does not prove Create
was never attempted.

Exact manager error at 16:35:56: `task integration check window exhausted:
original duration cannot contain worker and Job grace`. Retained input has
480s worker cap and original 12-minute policy. Window deadline is 16:44:48;
480s plus 60s Job grace requires admission by 16:35:48. The observed failure
is eight seconds later. This is loss of duration headroom through admission
latency, not expiry of the whole original policy window. No cap/clock extension
or original-attempt revival. Profiled repeated validation and this dispatch
boundary now give the next focused regression a concrete timing target.


## 2026-10-05 — Final Unknown archive reconciles without accepting failed work

Separate export captures API at 16:57:42.626 UTC, 573,440 bytes and 60 refs;
reference content is exact before/after and matches the exported repository.
Independent archive comparison exits 0: 13 unique settlements reconcile exactly
to 22 fixture cents / 240 tokens, comprising 12 paid attempts (12 cents) and
one conservative Unknown (10 cents). Unknown original check input hash, exact
terminal API receipt, dispatch-start intent, reservation coverage and original
ancestry match. No output or bound Job UID is invented. All four original
acceptance records, historical paid check and verifier artifacts remain intact.

This is scoped archive/API reconciliation, not another current-authority
acceptance validator run or proof of actual provider usage for Unknown.
Original bounded FAIL, join/root/Project nonacceptance and complete browser
limits remain unchanged. No original window or cap is reset. The next focused
read-amplification regression addresses the observed admission-headroom failure.


## 2026-10-05 — Task input observation RED/GREEN reduces repeated native reads

Join headroom failure and the post-bound profile motivate a bounded Task input
read regression. First test attempt fails its fixture-coverage assertion: the
helper uses an unnested accepted prerequisite. Retain that result as a fixture
issue, not the discriminating RED. Optional deeper fixture selection now forwards
to the existing nested fixture, leaving all existing callers unchanged.

Corrected RED executes 17:02:34.254–17:03:14.026 UTC, exit 1. Each of two
independent input observations fetches accepted Stage input 10 times and
grandchild input 35 times from the original storer. `NewTaskInput` now wraps
its complete read-only construction in the existing bounded native observation,
with fresh API fences inside and native object/reference authentication before
return. No cache crosses the synchronous observation boundary.

Focused GREEN executes 17:04:33.055–17:08:16.461 UTC (223.407s), exit 0:
15 top-level / 20 subtests. Both independent observations fetch each input once;
missing-reference rejection and exact restoration remain fresh. New late native
reference mutation and existing late API prerequisite mutation reject stale
inputs. Existing native tamper/cancellation/context/conflict/bound-fallback
checks execute and pass. Counts exclude final uncached authentication and are
not a measured Kind speedup. No cap, clock, Lease or accounting gate is relaxed.

Frozen 1,656-path candidate manifest is used for serial repository lint/unit,
complete Stage protocol watchdog, affected Task/Stage controller protocols and
test-tier audit. Gates currently IN PROGRESS; candidate build and runtime NOT
RUN. Five retained dependency recipes/copied prefixes remain exact; changed
manager/dashboard/CLI require committed-source builds. Original A02 FAIL and
Unknown charge remain unchanged. [Candidate evidence](evidence/task-native-input-observation.json).


## 2026-10-05 — Candidate lint/unit gates pass; full Stage protocol starts

Same frozen source passes `make lint-fix`, exit 0, zero issues, 303.994s.
`make test` exits 0 in 233.053s: 2,118 top-level / 2,375 subtests / 45 packages;
unit phase 205.929s passes the unchanged 300s CI gate. Three observed owned
API/etcd servers are absent afterward. All 1,656 source hashes remain exact.

`make test-stage-protocol` starts 17:18:25.550 UTC, PID/PGID 44430, with its
original 20-minute package watchdog. It is IN PROGRESS, not a replacement for
the retained historical FAIL. Affected Task/Stage controller protocols and the
complete/disjoint test inventory audit follow serially. No source build or
runtime qualification is claimed for the candidate yet.


## 2026-10-05 — Complete Stage watchdog fails; independent affected gates continue

`make test-stage-protocol` terminates exit 2 at the unchanged 20m package
watchdog, 17:38:38.434 UTC, command elapsed 1,211.150s; package records
1,202.243s. It passes 271 top-level / 1,310 subtests without a recorded assertion
failure before `panic: test timed out after 20m0s`. Active stack is
`TestVerificationLoopReadBoundsRepeatedObjects` constructing
`retainedRepairCohortFixture`, through `VerificationLoopWriter.Append`.
No owned API/etcd servers; all 1,656 candidate source hashes remain exact.
Log SHA256 `11c028ac30d801638d5a0b9241f52eca7f05249d5d80ba389d8da7f375129d6a`.
This contradicts complete Stage source qualification; individual passes do not
cover the interrupted/unexecuted tail. No deadline extension or unchanged rerun.

Separate remaining-gate runner retains prior results and starts affected
`make test-controller-task-protocol` 17:39:43.415 UTC, PID/PGID 49203; Stage
controller protocols and complete/disjoint inventory follow. Final runner will
still report failure because the complete Stage group failed. The expensive
verification-loop construction/validation path is the next profiling target
after these frozen-source runs terminate. Candidate build/runtime NOT RUN.

Read-only build capacity inspection records 452 cache rows and filesystem
block size 4,096, free blocks 1,053,963, ordinary available blocks 163,775
(about 640 MiB available). No cache/image/container/volume mutation, restart or
settings change. Later build requires a preservation-backed capacity decision;
metadata marked reclaimable is not by itself proof of safe or useful reclaim.


## 2026-10-05 — Remaining affected protocols and inventory finish; limits remain

Same frozen candidate passes affected Task controller protocols in 90.539s:
54 top-level / 248 subtests; Stage controller protocols in 380.471s:
61 top-level / 176 subtests. Both commands exit 0, no skips or owned API/etcd
servers, exact source hashes. Complete/disjoint test-tier audit exits 0 in
148.239s: 2,650 top-level inventory entries, including 287 Stage protocols.
The full Stage watchdog completed 271 of those; 16 top-level cases remain
interrupted/unexecuted. Inventory completeness is not executed full coverage.

Remaining runner is terminal exit 1 because it retains the original Stage
watchdog failure. All required runs are terminal before checkpointing. This
is a reviewable source/evidence checkpoint with qualification limits, not a
qualified runtime or release. No unchanged full rerun. Profile the interrupted
verification-loop cohort construction before choosing another correction.
Candidate build/runtime and full controller API qualification remain NOT RUN;
original A02 FAIL/Unknown and full A01–A19/adoption/release/F-93 remain open.


## 2026-10-05 — Source checkpoint preserved; watchdog diagnostic changes hypothesis

Checkpoint `8b54b51ba86a0f1a4a085ee8a89a43674954561c` preserves the Task input
correction, meaningful RED/GREEN and all terminal source gate outcomes. Normal
commit hooks run; chart/version hooks skip because these paths do not match their
selectors, which is not a chart PASS. Index is empty afterward. `main` remains
`cf773f385afe5e05bf0f27724937d89cfba806bf`; preservation branch remains
`ee6b67a8b920d87986b44ff9183a7da067d8fcee`. All 1,656 source hashes and three
unrelated planning hashes remain exact. Excluded private artifacts stay in place.

Diagnostic runs only `TestVerificationLoopReadBoundsRepeatedObjects`, retaining
the 20m watchdog and frozen source. It exits 0, 17:56:56.094–17:57:20.152 UTC,
command 24.057s, test 8.21s, package 10.823s. Each independent observation reads
74 unique objects once; maximum repeated original fetch is one. CPU profile:
8.34s duration / 7.26s sampled CPU; fixture construction 72.31% cumulative,
reference catalog traversal 23.55%, JSON decoding 16.12%. Percentages overlap.
Profile SHA256 `87405abb3329596e94d2d457df468c741a7ca2220ff32ef760a2637a0862affc`.
Exact command, log hash and limits are retained in the source receipt.

The interrupted test is not individually stuck. Full-suite duration analysis
finds 271 completed tests totaling 1,194.91s before the 1,200s watchdog, with
16 tests over 20s. Slowest is `TestProjectAcceptanceRejectsChangedRootMembership`
(200.94s across seven fault cases). This supports investigating cumulative
validation/fixture cost rather than changing temporal cohort validation or
extending the watchdog. A separate diagnostic profiles that slowest completed
case. No source change or new complete-suite PASS is inferred from these checks.

The bounded delivery and representative coding measurement remain in the existing
checkpoint/delivery document. Required candidate clean build, complete runtime
acceptance and final workbench correlation remain NOT RUN. Original A02 failure,
Unknown accounting and full adoption/release requirements remain open.


## 2026-10-05 — Slowest Project acceptance case confirms validation cost

`TestProjectAcceptanceRejectsChangedRootMembership` passes alone: one top-level /
seven fault cases, 17:58:28.078–18:02:00.687 UTC, command 212.551s, test 198.04s,
package 200.876s. All frozen source hashes remain exact. CPU profile lasts
198.22s with 187.69s sampled CPU; synthetic Stage acceptance construction is
86.30% cumulative, acceptance publication 70.09%, native reference traversal
38.65%, and native boundary checking 30.00%. These nested percentages overlap.
Profile SHA256 `6a9117e1d54932540b543d461ecdedc3fa9f8598ba05a43aceeac4ab55287f6f`.

The evidence points to repeated nested validation/publication and reference
traversal, rather than a stalled cohort or assertion failure. Next focused
hypothesis: share bounded native reads within an individual read-only acceptance
authority check while keeping separate fresh checks before/after callbacks and
writes. Observe a discriminating failing read-count case before any correction;
retain mutation, context/depth and accounting rejection tests. No whole-writer
cache or shared temporal cohort inventory is justified by this profile.

Both diagnostic processes are terminal. No Go edits, deadline/cap changes or
unchanged complete-suite rerun. Complete Stage remains FAIL; candidate clean
build/runtime, complete concurrent acceptance and representative coding are NOT
RUN. The existing milestone/measurement contract now explicitly includes
assistant/operator recovery and externally assisted coding costs separately
from human actions, without excluding setup or failed attempts.
