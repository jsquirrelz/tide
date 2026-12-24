# Repository development qualification

<!-- quick261020-ssx:begin -->
## 2026-10-20 — bounded Task proof reuse reduces measured admission

[Source evidence](evidence/outcome-admission-optimization-20261020.json) and [integration checks](evidence/outcome-admission-integration-20261020.json) record the change at `be544f8e`, merged as `aa18d510`. Within one synchronous native observation, canonical immutable Task receipt proofs share a bounded inventory and return independently owned inputs. Fresh API/resourceVersion, Git object/reference, approval, branch/policy, writer, Lease and financial checks remain. Regressions cover mutations, cancellation, inventory conflicts, forwarding wrappers and observation closure. The original acceptance test is unchanged.

One comparable race-enabled pair measures admission **26.818 → 18.237 seconds (32.0%)**, with fourteen independent input-verification calls taking **19.016 → 10.931 inclusive seconds**. Activation completes 26.858/18.311 seconds after stored RequestedAt; its second-precision rounding is disclosed. Fixture restoration is measured separately. The warm baseline already passed; overlapping inclusive durations are not additive, and a single pair does not establish repeatable performance or erase historical failures. The original 120-second loop, 30-second worker, 60-second grace and assertions remain unchanged.

Required `make lint-fix` passes with zero issues. Required `make test` exits 0 with 47 uncached package successes and its existing heavy exclusions. Focused native, mutation and controller checks pass; the unchanged acceptance regression also passes in the complete controller attempt. Final production inputs match the measurements and focused checks.

Both complete race groups ran serially with the original 20-minute watchdog and 1,500-second outer bound. **Both remain INCOMPLETE**. Stage exits 1 on its watchdog with 292 top-level and 1,341 subtest passes, one existing optional Python-worker skip, one unfinished top-level test and 21 unstarted tests. Controller exits 1 on its watchdog with 47 top-level and 154 subtest passes, one unfinished top-level test and 140 unstarted tests. Neither reports assertion failures or DATA RACE findings; incomplete coverage does not establish race cleanliness. Complete raw logs, skips and exact coverage omissions are retained.

Both owned process groups are closed. All 604 controller/Stage Go inputs match the tested source; nine protected records, installed tool identities and three unrelated heads match their recorded state. Only the original manifested executor worktree was removed after exact SUMMARY rescue. No runtime image or Docker/Kind change was made; current cluster internals were not reaudited. No A01–A19 criterion advances. Complete source qualification, different-depth accepted concurrency, accepted browser sessions, growing streams, accessibility and representative coding remain open.
<!-- quick261020-ssx:end -->

<!-- quick261020-m9s:begin -->
## 2026-10-20 — Linux reproduces the admission timing failure

[Linux reference evidence](evidence/linux-stage-race-reference-20261020.json) records one unchanged race-enabled acceptance test at `8288821f`, using Go1.26.3 on a dedicated2CPU/3GiB Linux/ext4 worker. The real nonroot TempDir/setgid control **passes**. `TestStageAcceptanceObservationDoesNotAcquireWriterLease` then **fails** with the original worker/Job-grace admission rejection: test31.09seconds, package31.23seconds, launcher536.545seconds including cold compilation. Docker and inside-Go both exit1; no resource guard, OOM or DATA RACE report occurs. Inventories and both full race groups are **NOT RUN** after that prerequisite failure.

The same assertion now occurs on both platforms. A Darwin filesystem explanation alone is insufficient, but this does not isolate CPU, filesystem or post-RequestedAt cost. The120-second retained loop must cover its30-second worker and60-second Job grace. The exact elapsed admission interval remains unmeasured; no clock, budget, freshness check or assertion changed. Initial detached-launcher capture and the later incorrect TMPDIR probe remain separately preserved; the corrected probe uses the actual GOTMPDIR.

Parent authenticates71 artifacts and the exact SUMMARY, then rescues it before manifest-scoped cleanup. Only the new worker/filesystem/loop are closed; the accepted node, nine protected files and three unrelated heads remain unchanged. The ordinary normal gate remains PASS. Full race/native qualification and all uncompleted different-depth/browser/session/streams/accessibility/coding/adoption requirements remain open.
<!-- quick261020-m9s:end -->

<!-- quick261020-ls3:begin -->
## 2026-10-20 — focused native admission profile captured

[Profile evidence](evidence/outcome-admission-profile-20261020.json) records one unchanged, uncached race-enabled acceptance test at `199bb40e`. It **passes** in42.27seconds; the Go launcher exits0 after109.238seconds. Root/owned inputs match, allowing the existing parent-path cache; all outputs stay private. This isolated PASS does not reproduce or supersede the earlier full-group assertion failures and timeouts. No repeated attempt, source edit, clock injection or budget increase occurred.

CPU/block and runtime-trace syscall/sync/scheduler views parse. Whole-test application hotspots include dispatch14.01 cumulative CPU-seconds, input verification9.97, outcome artifact reading9.40 and Task acceptance8.33; these overlap. Native reference scanning accounts for5.63 cumulative CPU-seconds and1.35 aggregate syscall-seconds. Goroutine blocking totals are not critical-path wall. The trace lacks an explicit RequestedAt boundary, so whole-test timing cannot locate the earlier post-request failure or justify removing an authority check. Further work must preserve that uncertainty.

Parent independently verifies58 artifact/summary witnesses and the exact one-test PASS event. Nine protected paths, three unrelated heads and runtime state remain unchanged. The ordinary normal gate remains PASS; broader race/native, different-depth, browser/session/streams/accessibility and complete adoption remain open.
<!-- quick261020-ls3:end -->

<!-- quick261020-kfn:begin -->
## 2026-10-20 — broader race qualification remains incomplete

[Full Stage race evidence](evidence/full-stage-race-20261020.json) records two uncached groups at `7d83fa3b`, using the verified staff-group Go temporary directories. Both exit **1** at their unchanged **20-minute package watchdog**; neither resource guard fires. Stage completes **281 top-level / 1,330 subtest passes**, with one disclosed optional Python-wire skip, one unfinished test and25 unstarted tests. Controller completes **30 top-level /129 subtest passes** and **16 top-level /25 subtest assertion failures**, with one unfinished top-level test and140 unstarted tests, including69 Task tests. Neither emits a DATA RACE report; incomplete execution does not establish race cleanliness.

The repeated controller setup assertion rejects remaining time that cannot contain the original worker and Job grace. Its120-second loop,30-second worker and60-second grace leave30seconds for admission; observed leaves take about31–32seconds before rejecting, before their intended acceptance/expiry scenarios. Source proves the original clock starts after fixture restoration, so a simple stale pre-fixture clock explanation is refuted. Individual phase costs are unmeasured. Next work is a bounded focused profile of admission with original clocks, caps and authority checks preserved. Stage's active test had run only8seconds when the aggregate deadline fired; no individual hang is established.

Parent independently authenticates46 input/evidence/summary witnesses and reconciles every raw event, missing inventory and actual process exit. Source, tools, nine protected paths, three unrelated worktree heads and runtime state are unchanged. The ordinary normal target remains **PASS** in its separate receipt. Broader race gates and full runtime/browser/different-depth/adoption qualification remain open; no complete acceptance ID advances.
<!-- quick261020-kfn:end -->

<!-- quick261020-jo7:begin -->
## 2026-10-20 — ordinary normal test gate passes

[Normal-gate evidence](evidence/normal-gate-environment-20261020.json) records the complete installed-only `make test` target at source `1d19e64d`: exit **0** in **722.384 seconds**, both test invocations and the final coverage merge completed. All **47** package results pass (**24 newly executed, 23 cached**); no failing package or resource-guard stop occurred. Both previously failing permission tests also pass uncached under the same environment.

Installed Go 1.26.3 implements `testing.T.TempDir` beneath `GOTMPDIR`. Earlier private build directories inherited wheel group 0, outside this user's groups; setting only `TMPDIR` left the actual test directories there. The corrected attempt uses an owned `GOTMPDIR` in the user's staff group 20, with a real TempDir/setgid control before the full run. No source change, assertion change, new skip or installed-tool replacement was needed. The first outside-sandbox attempt still fails exactly those two tests and remains preserved, along with the earlier failures.

Parent independently verifies logs, both recipe invocations, exact merged coverage suffix, all 20 handoff witnesses, nine protected paths and three unrelated worktree heads. This supersedes the current ordinary-target FAIL disposition below. The target's existing exclusions remain; broader Stage/native/race gates, different-depth concurrency, browser/session/growing streams/accessibility, representative coding and complete A01–A19 adoption remain open. Runtime images and cluster state are unchanged.
<!-- quick261020-jo7:end -->

<!-- quick261019-uix:begin -->
## 2026-10-20 — isolated admission diagnostic passes

[Isolated admission evidence](evidence/stage-isolated-admission-20261020.json) records two fresh same-depth four-Stage/three-Task runs on a dedicated Kind node with verified **4 CPU/6 GiB** cgroup limits. Both original finite windows pass canonical authority, complete history, finance and temporal checks, including dependent join, root and Project acceptance. They finish in839.472/936.133seconds; independent executor containers overlap25/9seconds. Each run accounts for15 settled attempts,15 simulated cents and300tokens, including one check retry. Setup300seconds, observer2400seconds, pools, prices, reserves and worker rules remain unchanged; no Project is readmitted.

The first run's timing collector remains **INCOMPLETE** because it rejected the deployed logger's ISO timestamps. A tested parser correction is validated by the distinct second run:4,314 safe records across all24operations and all four roles. Original native PASS, failed timing capture, supplemental observations and earlier failed experiments remain separate. Parent independently verifies all74 retained phase archives and reproduces both accepted native results through the ordinary CLI after reconstruction.

Independent claim→Pod creation measures11/21seconds in the first run and5/7seconds in validation; the prior shared-node diagnostic measured231–233seconds. This is an observed resource-bundle improvement, not controlled CPU-only attribution. Inclusive timing scopes are non-additive wall durations. Validation still shows expensive outcome admission: maximum90.856seconds total,43.919seconds in binding and30.994seconds in preparation. No semantic performance optimization or authority bypass is introduced.

Default-inert timing source is integrated and the manager image is source-bound to`fc6f4f2a`; a build-bound reader retains all seven canonical file hashes and rejects wrong source/image/file identities. Lint,91 Python/backend tests with zero skips, four parser controls,23 API tests and focused43-top/64-subcase race checks pass. The normal target remains **FAIL**:44 packages pass; dashboard API and import CLI shared-permission/setgid checks fail. Historical full-race and other unwaived gates remain open.

All five original Docker containers stay stopped with images/mounts/volumes preserved. The first accepted fixture's four support deployments are scaled to zero after canonical quiet; its data remains. The validated namespace stays available on`tide-isolated-uix-20261020-r1` through its private kubeconfig. Nine protected paths and three unrelated worktree heads verify; default configuration is unchanged. Different-depth concurrency, complete A01–A19, browser/session/growing streams/accessibility and representative coding remain unqualified. **No complete acceptance ID advances.**
<!-- quick261019-uix:end -->

<!-- ovw-runtime-start -->
## Approved CPU diagnostic — 2026-10-19

[Runtime evidence](evidence/stage-approved-cpu-comparison-20261019.json) records the
approved shared-node2→4→2CPU/unchanged3GiB experiment. The original baseline is
**FAIL**. Setup rejected generated registry input; a bounded correction admitted
one baseline Project, whose collector then probed Git before initialization.
Missing Job ServiceAccounts were corrected. The resumed observer kept its
original deadline and collection gap, then stopped when refs changed across
export44. Its last complete audit failed authority, history, finance and temporal
checks. No baseline readmission or deadline extension occurred.

The4CPU comparison was not admitted because canonical stopped/settled baseline work was not verified. Separate bounded read-only settlement history and any late
native audit are outside the original window and cannot promote its result.
The final late native audit also failed all four domains and terminal disposition:
four planner roles, two executor roles, one check role and no Stage outcomes.
The two independent executor Pods ran sequentially. Logs show Project admission
lease contention; a resource sample shows substantial CPU use by retained older
managers/API server, plus memory pressure near3GiB. These observations do not
establish a sole cause or an end-to-end CPU-only performance improvement.

Collector fixes preserve changing-ref samples without acceptance, reserve closing
time inside the original budget, and retire only verified duplicate working bytes
while retaining exact CAS evidence. All84 Python/backend tests pass with zero
skips; three archives reconstruct exactly and ordinary native CLI replay reproduces
the positive synthetic result. These fixes were not loaded by the original
observer. Application Go/images and business budgets are unchanged. Final node
CPU/memory/identity verification is in the receipt. Full adoption, different-depth
acceptance, browser/session/streams, coding and unwaived source/race/normal gates
remain open. Earlier7q1 preparation approval-pending statements are historical,
superseded by this approved execution; no accepted requirement ID advances here.
<!-- ovw-runtime-end -->

Stage adoption remains unqualified for production. The manager defaults continue
to disable new Stage admission, planning, Task execution and independent outcome
dispatch. Existing completion and accounting recovery retain their separate paths.

The [2026-10-19 guarded CPU preparation receipt](evidence/stage-guarded-runtime-preparation-20261019.json)
qualifies the new audit/observer tooling offline for a bounded diagnostic run.
It does not qualify production adoption. Full unfiltered lint and normal tests
remain unqualified; their actual failures, host permission limitation and the
original custom-linter preservation failure are retained in the receipt.

`python3 scripts/stage-cpu-comparison/run.py` emits an inert resource/command plan;
`validate` checks the two reviewed fresh resource identities without live actions.
Execution requires an exact separately approved authorization, the reviewed
qualification JSON, built audit hash and a fresh private output root. The private
review packet contains `qualification-reviewed.json` and
`authorization-proposal-NOT-APPROVED.json`; the latter has `approved: false` and
cannot authorize execution. Package hashes are bound to all nine script/fixture
files. Runtime credentials/certificates are generated only during approved setup.

The proposal targets `tide-host-backed-20261007-control-plane`, pinned node UID,
container ID and StartedAt. It creates `stage-cpu-baseline-7q1-20261019` and then
`stage-cpu-comparison-7q1-20261019`. Setup is bounded to 300 seconds per namespace,
each original observer to 2400 seconds, quiet capture and rollback to 60 seconds
each. CPU follows 2 → 4 → 2, memory stays 3221225472 bytes, and all retained node
workloads share the temporary CPU quota. Identity and memory are fenced before
quota changes and verified afterward; rollback runs on every terminal path.

The original three-Task/four-Stage policy stays intact: planner/executor pools
1/2, inference concurrency 3, reserve 10 cents, Project 200 cents, verification
20 cents/12 minutes, and worker/other sleeps 12/2 seconds. Actual source tests
prove 720 seconds nominal check policy yields 480 worker seconds after 180
activation and 60 stop grace, while later requests retain smaller remaining caps.
No original request or observer clock is renewed. All actual historical roles
are audited, with fourteen as a minimum. Exact native acceptance/history/finance
and real independent Pod overlap are required; CPU-pressure improvement alone
does not qualify acceptance. A complete exhausted failed baseline can proceed
only after independently authenticated stopped and settled work. It remains FAIL
in the final comparison; missing or unsafe evidence aborts before 4 CPU.

The receiver preserves 128 captures per original window, with a separate quiet
scope sharing the same 2 GiB execution budget. Original 2 GiB archive/expanded
and 100000-member bounds remain. Conservative extraction allowances are consumed
before file/directory growth, with per-write free-space/deadline checks and final
actual inventory. Host free floor 7516192768 bytes plus margin 625229824 bytes is
checked separately from VM `/` overlay and node `/var` PVC/log capacity, each of
which retains floor plus margin of 625229824 bytes apiece. Free values are never
added. Shared free-space checks are not atomic reservations, and unknown future
growth is not guaranteed to fit: guard refusal records FAIL/partial evidence.

Default plan and validation were independently rerun after integration. Seven
resident image pins/56 blobs and fresh-namespace exclusion from 25 retained
webhooks were authenticated without build, import or live mutation. Full
different-depth/runtime/browser/coding acceptance remains a separate obligation.

The development configuration replaces the six retained Go source overlays:

- `--development-stage-runtime` explicitly enables the development Stage runtime.
- `--watch-namespace=<isolated-namespace>` is required when that flag is enabled;
  an empty or invalid namespace fails startup before manager construction.
- Project, Stage and Task webhooks admit new Stage work only in that namespace.
  Foreign material changes and new revision seals remain held; metadata/status
  recovery remains writable. (Note 2026-12-22: legacy Task admission, writable
  when this was recorded, is removed in every namespace; see [legacy-hierarchy-removal.md](legacy-hierarchy-removal.md).)
- `TIDE_VERIFIER_IMAGE=<image>@sha256:<digest>` uses the existing shared verifier
  configuration for Task and Stage checks. Native runtime resolution still
  validates the pinned image, provider/model, policy and bounded caps. No
  historical Project UID allowlist or image replacement source overlay is needed.

The optional manager flag `--pprof-bind-address` defaults to an empty address,
which disables runtime profiling. For an isolated development manager, use
`--pprof-bind-address=127.0.0.1:6060` and a temporary port-forward to that exact
Pod. Keep CPU profiles and raw diagnostic output private; they can contain
runtime details. Record the extra argument, source/image identity and observation
window with qualification evidence. Profiling does not establish acceptance or
change admission gates, leases, reservations, worker caps or expiry windows.

Use a fresh namespace in a dedicated Kind cluster for the next fixture. The
existing development manager watches `stage-first`; preserve that namespace and
its failed/Unknown attempts. Configure the new manager's cache, reservation
recovery, webhook routing, endpoint credentials and workspace for the isolated
namespace. Namespace scoping is not a substitute for Project leases, identity
validation, accepted dependency readiness or accounting fences.

Build the qualification images from a clean repository revision using the
repository Dockerfiles, for example:

```sh
make docker-build IMG=tide-stage-manager:<revision>
docker build -f Dockerfile.dashboard -t tide-stage-dashboard:<revision> .
```

These are local build commands, not push/deployment commands. The dashboard
Dockerfile runs the frontend build from `package-lock.json` before embedding it.
Capture the target platform explicitly when it differs from the builder host.
The pinned Go, Node and runtime base image digests are in the Dockerfiles; retain
their resolved identities and toolchain/package versions with each build.

Runtime qualification also needs repository builds and recorded identities for
the worker, verifier, credential proxy, push/reporter and deterministic inference
fixture. Passing a host manager compile does not prove those images, overlays,
Job activation or acceptance. Do not layer the qualification binary over an
older development image to conceal build dependencies.

The preservation checkpoint's clean archive at
`/tmp/tide-git-checkpoint-20261004/clean-source` successfully compiled the manager
with:

```sh
go build -mod=readonly -trimpath -buildvcs=false \
  -o /tmp/tide-git-checkpoint-20261004/checkpoint-manager ./cmd/manager
```

That was a host compile of `ee6b67a8`, with Go 1.26.3 on darwin/amd64 and zero
overlays. It predates the development flag and is not the milestone image build.
Its Git archive matches 1,619 qualification entries. Three ignored frontend
build outputs are intentionally absent; their committed embedded counterparts
match the retained hashes, and a fresh frontend build remains required.

The baseline binary refused the new development flag with exit 2. The new focused
tests cover explicit namespace requirements, foreign admission rejection,
authoritative Project/parent identities, empty-scope rejection, recovery writes
and retained namespace-scoped reservation recovery. Broad qualification and
fresh runtime acceptance are recorded separately in the
[current matrix](current-acceptance.md) and [adoption history](adoption-record.md).

The clean `014c27b3` archive now builds the manager, dashboard, worker/verifier,
credential proxy, push, reporter and fixture Git HTTP server through their
repository Dockerfiles. All seven images are loaded into the dedicated Stage Kind
cluster and have explicit manifest-digest aliases verified through CRI. The CLI
also compiles from that archive with Go 1.26.3 and no Go overlay/workspace flags.
The manager compiler is Go 1.26.4; the worker carries Go 1.26.5 and Python 3.13.14.
Exact commands, input/image identities, logs and installed Python versions are in
[repository build evidence](evidence/stage-repository-build-qualification.json).
The original disk-full build failure and subsequent capacity/recovery actions
remain recorded. Build cache reuse is permitted; byte-identical images and
snapshot-pinned operating-system package repositories are not demonstrated.
Original manager/dashboard deployments remain unchanged. The fresh namespace
uses a namespaced RoleBinding to the existing manager role, with no new
ClusterRoleBinding. Its webhook registrations select only the fresh namespace.
Namespace access probes and authoritative missing-Project rejection pass.
Inference profile `namespaces`, revision, URL and CA reference must all be
reconciled with the installation; copying a previous namespace grant is rejected.
The first zero-overlay A01 run failed during endpoint Job admission because one
query still requested cluster-wide inventory. Its Unknown attempt and 10-cent
conservative settlement remain retained; it will not be revived. The namespace-inventory correction is checkpointed at `1b11959f`, passes
required lint/unit checks, and all seven images plus the CLI rebuild from its
verified Git archive. Each exact runtime digest resolves through CRI. Only the
new qualification manager rolls out; the corresponding A01 Project later accepts.
Namespaced installations own only their configured inventory; separately
installed managers still require disjoint endpoint capacity. Empty-scope
installations retain cluster-wide inventory.
See [runtime evidence](evidence/stage-clean-runtime-qualification.json).
Clean native A01 subsequently accepts on `1b11959f`; clean A02 on `a0fbf612`
fails positive executor overlap and advancement-bound check replacement. The
contention/bounded-check composition now builds all seven images and the CLI
from clean `cd961494`, with exact CRI identities and no overlays. Its isolated
manager was Ready; the fresh unchanged parallel fixture ended FAIL at its bounded
capture: no executor overlap, and a containing outcome remained suspended past
its original windows. Bounded Task replacement acceptance passed independently.
The focused expiry correction `afc2fdfb` passes source qualification and all seven
clean image builds plus CLI. Its manager rollout preserves namespace configuration,
and the original expired outcome stops and settles Unknown once. Eleven paid
archives reconcile 20 fixture cents / 200 tokens; no pending usage or active
worker Pods remain. This is recovery of a failed attempt, without new acceptance.
See [expiry build evidence](evidence/stage-outcome-expiry-repository-build.json)
and [live recovery](evidence/stage-outcome-activation-expiry.json). Dashboard
is built/loaded, but fresh workbench deployment and browser correlation remain
pending. See [current build evidence](evidence/stage-bounded-check-repository-build.json).


The accepted-condition correction `7f712273` subsequently passes all seven clean
repository image builds plus CLI, zero overlays and exact Kind CRI identities.
Only the isolated manager image/source annotation rolls out. A bounded live
observation preserves both retained TaskAccepted conditions for 65 seconds /
12 captures, with original accounting and 26 native repository catalogs exact.
This does not accept the failed A02 run or establish latency/concurrency gains.
Dashboard remains built/loaded with fresh deployment and browser qualification
pending. See [the latest build receipt](evidence/stage-accepted-condition-repository-build.json).

The subsequent `9f1f5fb0` admission-read correction now passes all seven clean
repository image builds plus CLI and verified Kind identities, with zero overlays.
Only the isolated manager image/source annotation changes; both original accepted
conditions stay stable for 60 seconds / 11 captures, with original accounting and
26 Git catalogs exact. [Current build receipt](evidence/stage-admission-reads-repository-build.json)
records scope and limits. No fresh concurrent acceptance or browser gain is claimed.

## Isolated host-backed Kind storage

The 2026-10-07 [storage receipt](evidence/stage-host-backed-kind-storage-20261007.json)
qualifies one development node, `tide-host-backed-20261007`, for subsequent
candidate integration. Its task-owned 12 GiB sparse host file is loop-mounted
ext4; `/var/lib/containerd`, kubelet, etcd, local-path PVCs and Pod/container logs
use that filesystem. Actual containerd 2.2.0 overlay snapshots, a tiny OCI import
and clean marker remount pass before Kind creation. The original 7 GiB host floor
and 625,229,824-byte import margin remain unchanged.

Kind 0.31.0 uses the pinned v1.33.7 base through its original entrypoint. Because
Kind's automatic `/var` volume would copy about 463 MiB onto the nearly full
shared VM, a minimal audited derived node layer adds a wrapper and whiteouts
`/var`; exact fresh-image seed files are preserved on the owned ext4 filesystem
and restored once. No retained cluster's live store is copied. The node receives
2 CPU / 3 GiB limits before upstream initialization. Bootstrap passes in
116.55 / 600 seconds. Private kubeconfig/context leave the default unchanged.

Independent API, etcd, CoreDNS, local-path, actual PVC write/image execution,
DNS and Kubernetes Service connectivity pass. Exactly one owned-node restart
preserves ConfigMap data/resourceVersion, four fixture UIDs, PVC marker
inode/size/mtime/hash, Node UID, 10 Pod UIDs and 11 image identities. Final gates
finish in 231.25 / 300 seconds; real DNS recovers at 227.07 seconds after a
failure despite cached Ready. Initial helper-image, RBAC and DNS failures remain
recorded. Pod restarts are 1, or 2 for local-path; they are not reset.

Parent independently confirms current readiness, traffic, storage devices and
marker/image/object identity. All 94 retained financial scopes/specs and 39
accepted conditions remain exact. Retained manager/dashboard UIDs, pins,
readiness and restarts 4/2 remain unchanged, as do Docker settings and default
kubeconfig bytes/context. Full retained Pod-status exactness fails: the existing
repository seed init-container deliberately exits on an existing repository and
continues retrying (253 to 258). Its original UID/PVC and listener recovery remain
preserved. Historical zero-restart failure and seed idempotence gap stay open.

This is one development node and one restart, not host-reboot or production
storage durability qualification. The file remains in a private `/tmp` packet;
the wrapper's stale initial loop attachment was retired and its active loop is
retained. Inspect actual receiving-filesystem footprint plus the original margin
before each candidate import. No TIDE candidate is deployed and no inference or
A02 acceptance occurs here. Next: canonical manager import, fresh current
dashboard/support builds, and the unchanged concurrent Task/join acceptance run.


## Canonical candidate and original concurrent run — 2026-10-07

[Build/runtime/browser receipt](evidence/stage-host-backed-candidate-runtime-20261007.json)
records current canonical deployment on the isolated host-backed node. Six fresh
repository Dockerfile builds pass within their original 1,800-second bounds;
authenticated manager reuse passes exact comparison of 473 relevant inputs across
28 repository packages. All seven direct containerd imports preserve the original
7 GiB host floor and 625,229,824-byte margin and resolve their actual CRI identities.
There are zero development overlays. Clean CLI and dashboard freshness pass,
including 519 tests in 54 files. The prior nine manager source gates are retained
provenance for unchanged inputs; no new Go source gate run is claimed.

The recovered original fixture keeps its source bytes, two-executor capacity,
12-second worker sleep, 12-minute Stage windows, 200 fixture-cent Project cap,
20 fixture-cent verification cap and 2,400-second observation. Historical harness
source is absent; private read-only observers/auditors were reconstructed with
unchanged production validators and explicit negative checks. Their container
selector/current-slot accounting limitations remain recorded. Parent independently
verifies 115 validator source hashes, a stable native export and actual Pod times.

Fresh Project UID `719364fe-44d6-48c6-9f95-18a074b35120` accepts all three Tasks and
three non-root Stages. Actual independent executors run 23:47:25–23:48:06 and
23:48:19–23:49:01 UTC: **13-second gap, concurrency FAIL**. Across 853 original
snapshots the join executor has no intent before both prerequisites and their
containing branch accept. Earlier dependent Stage planning is retained separately;
it does not establish an early join Task dispatch. The independent Tasks share
the deepest leaf; different-depth concurrent execution remains unproven.

Root outcome requests at 00:06:15 UTC, reserves at 00:07:40 and marks dispatch at
00:08:09. Its suspended Job is created at 00:08:48, before the 00:09:15 full-worker
admission cutoff. No Pod or worker activates. The original 480-second worker cap
plus 60-second Job grace cannot fit after that cutoff; the 12-minute loop ends
00:18:15. Original activation expiry is 00:13:09. Recovery binds Running identity
and settles Unknown at 00:14:28. Root/Project acceptance fails. Final accounting
is **24 fixture cents / 280 tokens / one Unknown**: 14 completed-role cents plus
10 conservative Unknown cents. Production obligation reconstruction derives zero
remaining reservations; all current roles settle and no active runtime Job/Pod
remains. Full original authority/historical audit remains failed, including absent
planner/executor loop IDs. No IDs, clocks, budgets or caps are repaired in evidence.
The original observer exits 1 at 2,400.019 seconds. Transient acceptance/lease and
integration-check history remain retained. A later CPU profile supports investigating
authority/preparation overhead but does not prove the earlier executor-gap cause.

Parent verifies the deployed canonical HTML/JS/CSS bytes and actual manager/dashboard
Pod pins with zero candidate restarts. The retained Chrome observer passes 43 main
and 24 artifact records: all eight scopes, 14 retained Jobs, exact planner/executor/
check/outcome Pod/subagent sources, two prerequisite edges/two waves, native receipts,
accounting, 18 artifact contents/provenance and six-pane access at 1024/390 pixels.
Desktop/compact screenshots are inspected. Console exceptions/errors and API HTTP
failures are zero. Subagent streams end without retained payload lines; growing
streams and native select-popup behavior remain unqualified. Initial selector,
serialization and native-popup failures are retained. Only the owned hung browser
is recovered; keyboard Debug/Reset presets provide evidence-pane access. The root
charge archive remains visible without an accepted outcome record or output.

All 94 retained specs and every non-condition status field remain exact, including
`verificationExecution`, loops, Git and root bindings; 39 accepted conditions,
124 Pod UIDs/pins, old manager/dashboard restarts 4/2, Docker settings/disk size,
default kubeconfig/context, three unrelated tracked edits and other worktrees remain
exact. The known failing seed init count advances 261→276. Full retained Pod-status
exactness and historical zero-restart preservation remain failed. The original
financial projection omitted the schema's `verificationExecution`; the broader
parent comparison now covers it and all non-condition fields.

The exact executor SUMMARY is backed up before manifest-scoped worktree/branch
retirement. Candidate node/namespace/PVCs, immutable archives and builder cache/
backup remain. This qualifies canonical deployment and presentation of a failed
run; **A02 and full adoption remain unqualified**. Next: diagnose and correct the
observed admission/preparation delay and suspended activation path, then rebuild
the changed manager canonically and repeat a fresh unchanged bounded run. Different-
depth proof, representative coding measurements and remaining A01–A19 stay open.

A later main observer startup recheck exits 1 on the owned Chrome debugger’s original
5-second timeout before any context is created. The separate earlier 43 main / 24
artifact PASS records remain retained; browser-session reliability is unqualified.
Only exact task-owned browser/port-forward listeners are retired after evidence.


## Changed preparation candidate qualification — 2026-10-08

[Public receipt](evidence/stage-preparation-candidate-runtime-20261008.json) and
[deployed-browser observer](evidence/stage-preparation-candidate-browser-20261008.mjs)
complete quick task `261007-wzl` as a qualification delivery. **Original runtime
FAIL; A02/full adoption remain unqualified.** The goal remains active.

The immutable `cfb97890` archive authenticates 4,113 Git blobs and all 1,174
qualified Go/module/Make inputs at SHA256
`7f618e853ad781269d80b5acd4437704d55a86b7588189bef00a27cae5f15cf8`.
Both manager and dashboard import the changed controller and are freshly built
through repository Dockerfiles, with zero overlays. Builds pass in 95.44 and
94.20 seconds under original 1,800-second bounds. Freshness passes 519 tests in
54 files and exact regenerated embedded assets in 99.51 seconds. All five support
closures and the 250-input CLI authenticate unchanged; their exact binaries/images
are reused. OCI/config/rootfs and seven current CRI checks pass. Fresh direct
manager/dashboard imports take 8.03/8.18 seconds. New manifest digests are
`2c2d8015448a9a5107906bdc18c1db513f505dbfba638dcfd8ddb86d9dae468e`
and `b979e77eb4c8daec47c8cbacc9f0ef499efeeceac14db4092c915fca7a6029d8`.
Original capacity guards, shared Docker settings and selected builder remain
preserved; the exclusive owned builder is quiesced before admission.

The executor prepares `stage-candidate-wzl-20261008` with four Ready zero-restart
infrastructure Pods, fresh local keys, exact original fixture bytes/topology and
the original 12s sleep, 480s worker plus 60s grace, 12m Stage windows, 200/20
fixture-cent caps, concurrency 1/2/3 and Node limits 2 CPU/3 GiB. Stored inference
bytes remain exact; an explicit owned in-memory launcher changes only fresh local
authentication. Actual Git clone/push/delete, all three TLS profiles, Pod/API/etcd
readiness and native child-positive/root-Unknown-negative probes pass. Ten installed
CRD schemas remain exact. Six structured preflight failures and metadata-discovery
errors are retained; no production change or bound relaxation qualifies them.
The executor returns before Project admission or original observer start, with all
owned build/probe handles terminal and its reader retired by exact UID.

Parent's original run and deployed browser results are recorded in the
[current matrix](current-acceptance.md) and linked receipt: same-leaf container
overlap 1s and join ordering pass, but root/Project/native authority fails after
root Unknown with no observed/bound Job. Final 24 fixture cents/280 tokens include
14 authenticated completed cents and 10 Unknown cents across 15 distinct attempts.
Derived obligations/pending/active work are zero. Terminal browser 43+24 records
passes failed-run presentation; full adoption, different-depth concurrency,
accepted-fixture/browser reliability and representative coding remain open.
Source broader race failures and optional Python-wire skip remain. Reassess complete
intent/reservation/dispatch/Job construction and creation work with fresh authority
callbacks before another canonical unchanged run. Preserve original clocks/caps.


## 2026-10-08 complete admission source handoff

The [complete admission source receipt](evidence/stage-full-outcome-admission-source-20261008.json) records integrated `1e39a5ab`/`fe5d047b`:
required non-race and Stage race PASS, controller real-clock race FAIL, one optional
Python wire SKIP. Every final1,175 gate input matches committed/integrated bytes.
Requested host median improves18.65%, with5,221 reads/124objects/44fresh catalogs
preserved. Phase-fixed replay time and inferred historical catalog limit this to
host work; moving-window/live causation remains unproven. Only expiry race failure
is independently baseline-reproduced; other failures remain coverage limits.

Fresh manager, dashboard, CLI and all native auditors are required. Support host
graphs alone do not qualify reuse; authenticate canonical Linux/recipe/module/ignore
closure and exact image identities. No runtime/Secret/provider/OCI action occurs in
this source slice. Continue under original resource/time/cap/preservation guards
with canonical builds and the sole unchanged2400s fixture/deployed browser. A02
remains FAIL and the full adopted goal remains active.


## 2026-10-08 canonical parser candidate capacity block


Canonical parser candidate quick task261008-8ld is **capacity-blocked**:
[host/build/capacity receipt](evidence/stage-parser-candidate-runtime-20261008.json).
Clean archive/all1175 inputs, fresh CLI/three auditors and five support Linux/OCI
closure proofs pass. Shared VM free616079360 is9150464 bytes below the unchanged
625229824 floor before new operation footprints. Host and node reserves pass;
Docker allocation69227MiB/settings hash remain exact. Builder never resumes;
manager/dashboard/freshness/import/install/preflight/original2400s runtime/browser
are NOT RUN. No namespace/Project/clock/charge is created. Proposed4GiB disk expansion
and any required Docker restart remain unapproved; no settings change occurred.
Historical preservation checks pass with no fresh complete before/after runtime
qualification. Full adoption remains active and A02 remains FAIL.


## 2026-10-12 — approved capacity recovered; canonical parser run fails before root acceptance

The [capacity recovery](evidence/stage-candidate-capacity-recovery-20261012.json)
and [canonical build/runtime/native/preservation receipt](evidence/stage-parser-candidate-runtime-20261012.json)
record the approved 69,227→73,323MiB disk increase and shared Docker restart.
All other settings, three clusters, storage identities and3,165 retained native
Git object/ref hashes are preserved. Recovery keeps the original seed failures
and restores QDH/WZL Git listeners additively, without reseeding or changing history.
The active node filesystem is nowloop0 with its original UUID; the owned cache
isloop1. Both remain mounted and retained. Restart increments are explicit.

Clean archive `b214e39b` contains4,123 blobs; all1,175 qualified inputs match.
Canonical manager/dashboard builds pass114.48/206.38s; frontend519tests/54files and
freshness pass. Seven OCI/CRI identities, full support Linux/source closure reuse,
served assets and four Ready zero-restart installation Pods authenticate. October8
host binaries are reauthenticated against current complete inputs, not called new
October12 builds. Missing original support archives and launcher bytes remain
provenance limits; exact rootless BuildKit binaries/330files are recovered.

Parent admits Project `41f4e074-6a1f-44ca-8691-aeec348d539c` exactly once and starts
one original2,400s observer. It exits1 at2,400.013s with827 snapshots. Independent
workers run13:55:37–13:56:26 and13:56:48–13:57:38UTC: a22s gap, so concurrency fails.
The join waits for accepted prerequisites and executes, but its original check is
requested14:13:58, marked14:15:18, created suspended14:15:57 and settled Unknown
14:20:43UTC. Across93 original snapshots that Job never unsuspends and no controlling
Pod appears. Manager logs repeatedly report that the original check window cannot
contain worker duration and Job grace. Exact per-call latency is not instrumented;
no clocks/caps/sleeps/source/configuration are changed to manufacture acceptance.

Final native state accepts two Tasks/two Stages, with root and Project unaccepted.
Thirteen original attempts retain12 completed fixture cents/240tokens plus10 Unknown
cents:22cents total. Pending usage, reservations and active Jobs/Pods are zero.
All three separate600s-bounded read-only terminal audits exit1 after46.39s and leave
the original result unchanged. Authority rejects missing join-check/root acceptance;
history rejects the Unknown output/archive and exact completed-role total mismatch;
accounting rederives0reservations but rejects two missing outcome intents. Two
existing Stage verification loops validate. This is a recorded failure, not a full
financial/history or root acceptance PASS.

Workbench verification uses the actual deployed assets and exact current UIDs.
Sixteen keyboard/layout checks pass after correcting the hidden-pane probe to use
its actual Layout checkbox. Four accepted first-Task files match provenance and
rendered JSON/text; the live leaf artifact probe fails when native acceptance becomes
unverified, then native acceptance recovers. The first terminal probe assumes an
outcome exists and fails on the genuinely unrequested root. Corrected probes require
explicit UI absence while retaining accepted-scope requirements. Two concurrent
browser contexts then time out and the owned debugger HTTP endpoint becomes
unresponsive; failed receipts, original profile and an AppKit keyboard-routing stack
sample are retained. Only that owned Chrome is replaced. Sequential main verification
passes43checks; sequential artifact verification passes22checks across16files. No global zero-error,
growing-log, audible screen-reader, full Markdown-text or session reliability claim.

Retained94 old scopes/39accepted conditions, both eight-scope candidate histories,
all non-condition statuses,3,165 Git hashes, CRD schemas/storage/Pod UID/spec/image
identities, default kubeconfig and three unrelated dirty files/worktrees remain
exact. Original seed init retries advance1562→1570, QDH19→27 andWZL18→27 during the
run; strictzeroRestart remains failed. Exact owned SUMMARY bytes are rescued and
manifest-only SDK cleanup removes only the unchanged executor worktree/branch.
The fullA01–A19 adoption goal, different-depth concurrency, accepted-browser
reliability and representative coding remain incomplete. Next delivery measures
and reduces full dependent Task-check admission work while preserving every original
authority boundary/window, rather than extending deadlines.

Owned original observer, browser profiles/debuggers, port-forward and all recorded probes are terminal. Parent verifies65 recordedPIDs absent; the replacement Chrome closes normally. New candidate namespace/PVCs/node/cache and both browser profiles remain retained. Full adoption remains incomplete.

## October 12 dependent Task-check source delivery

The [source receipt](evidence/stage-dependent-task-check-admission-source-20261012.json) records `810b3c8a`, integrated by `5b1cab3f`. Each synchronous input/window proof gets a fresh native observation with final uncached object/catalog fences before unchanged financial and Lease checks. Complete reconstructed count3 requested/reserved paths reduce native reads2366→1400 and2030→1202, with host medians18.103→12.316s and15.729→10.762s. API kind counts, durable write order, object sets and14/12 independent callbacks match; the supplemental counter records all Lease writes. Plain single controls confirm reduction without native profiling hooks.

Discriminating RED, GREEN and reverted-source RED, required lint/unit/protocol gates, fullAPI458/458 and affected race pass. Stage has one optional Python wire SKIP. Six historical outcome-race failures remain unqualified. Catalog reconstruction, fixed historical check clock and local fake API/credentials/PVC/Lease/Job are explicit diagnostic limits; no live API latency or original-window causation is proven. The original827snapshot run remains failed with22seconds executor gap and10-cent Unknown. A canonical current-source build and genuinely fresh unchanged bounded fixture/browser are required next; full adoption remains incomplete.

<!-- quick261012-ie2:begin -->
## 2026-10-12 — canonical dependent Task-check candidate: original runtime FAIL

[Canonical runtime and browser receipt](evidence/stage-dependent-task-check-candidate-runtime-20261012.json) authenticates the clean `fd0924aa` archive, 4,130 Git blobs, 1,175 qualified inputs, fresh manager/dashboard builds, 519 frontend tests, seven OCI/CRI identities and four host tools. Manager/dashboard builds pass in 107.461/82.321 seconds; loaded binaries match the canonical images. Project UID `fd9505b7-cd78-4fc4-8657-9ffd80cac718` in namespace `stage-check-candidate-ie2-20261012` is admitted once. The original observer runs from 18:03:06.980 to its 18:43:06.980 UTC deadline, exits 1 at 2,400.007 seconds and records 754 snapshots. Its immutable result SHA is `bffb6ee01b2b80e88553ad68ecde819c38660bd6768a28304109c1606fe7c0ae`.

Only the third Task accepts. First executor Job `43e938b1-4683-4b3f-8a5b-fc6200ef5ea0` remains suspended without a controlling Pod; the dependent Task never requests execution. All four Stages and the Project remain unaccepted. Seven attempts retain six completed fixture cents, 120 tokens and one outstanding 10-cent reservation. No Unknown or pending usage is observed, but complete accounting, overlap and progression fail. The first token cannot cover the full 1,260-second Job after 18:19:47 UTC; its decoded expiry is 18:40:47 UTC. This is the observed rejecting gate. Callback latency has not been measured. Verification maximum 480+60/540 seconds and executor floor 1200+60/1260 seconds are unchanged; the earlier first check's 461 seconds is a derived shorter duration.

Separate terminal audits have a 600-second bound and finish in 16.231 seconds with authority/history/accounting exits 1/1/1. History identifies the first execution's missing acknowledgement/output; accounting rederives 10 reserved cents and four missing outcome intents. Live and late native exports retain stable reference fingerprints. Neither proves stability of every orphan object or original acceptance.

Live scoped keyboard/layout checks pass 22 assertions. Full layout and remaining accessibility groups complete 37/35 interactions, but both procedures exit 1 on five inspector/artifact HTTP 409 and eleven workflow HTTP 409 responses. Native subagent stdout is empty; growing payloads remain unqualified. Terminal main records 39 checks before its 900-second watchdog terminates it without a final result or complete error census. Terminal artifacts exits 1 after two native-receipt checks when its direct accepted-Task artifact fetch returns HTTP 409; no artifact files receive complete equality/provenance checks. The screenshot shows the UI's separately fetched accepted artifact. Successful follow-up reads do not erase failures. [Terminal observer source](evidence/stage-dependent-task-check-candidate-browser-20261012.mjs) preserves native identities and accepted-attempt assertions. Failed-state presentation does not establish accepted-root reliability.

Retained identities, specs, non-condition financial histories, Git hashes, settings, default configs and unrelated work remain preserved. Three existing seed retry counts advance 1611→1623, 68→81 and 68→80; four condition records change, so strict zero-restart preservation is false. Every recorded owned PID and captured Chrome descendant is absent after closure; user Chrome remains. The launcher omits its final Chrome exit receipt, which stays unknown. Only the manifested executor worktree/branch is removed after exact SUMMARY rescue. Full A01–A19, different-depth concurrency and representative coding remain incomplete. Next: diagnose complete Task executor admission/activation and bounded recovery, preserving original caps, token validity and clocks; investigate browser read reliability separately.

<!-- quick261012-ie2:end -->

<!-- quick261012-s7o:begin -->
## 2026-10-13 — expiry/condition canonical candidate: original runtime FAIL

[Canonical candidate receipt](evidence/stage-expiry-condition-candidate-runtime-20261013.json) authenticates clean revision `5b972c98`, all 4,145 archived Git blobs, fresh canonical manager/dashboard builds (118.830/50.633 seconds), 519 frontend tests, seven OCI/CRI images, four reused authenticated host tools and actual served assets. Support images are reused with current complete source/recipe/OCI/runtime closures; old support build logs are unavailable. Linux support package comparisons used host Go1.26.3, with separate full Go1.26.4 image compiler/stdlib and actual binary evidence. No source change or repeated source qualification occurs in this delivery.

Project `c7af4aa1-7a99-40f2-a5ee-84387c4c1a9a` is admitted once into `stage-condition-candidate-s7o-20261013`. The original 01:10:39.633→01:50:39.633 UTC observation exits 1 at 2,400.011725 seconds, with 731 original snapshots and immutable result SHA `39df0b76dce16599237b227b8f8abd3e37bf90e1f2c493d4fb9cf5f66590d96b`. All four planners complete; the first executor runs genuinely for 112 seconds and settles one cent/20 tokens. The third executor never gets a Pod and settles Unknown at ten cents; the first independent check also settles Unknown at ten cents. Seven actual executions account diagnostically for 25 recorded cents/100 tokens, zero outstanding reservations/pending usage or active work. No Task, Stage, root or Project accepts; independent overlap is zero and the join never requests execution. Recovery completion does not qualify accepted authority or full role finance.

Twenty-seven genuine native phase exports and every original snapshot hash verify. Strict authority/history/accounting exit 1/1/1 in a 25.029-second audit entirely inside the original window; a separate 600-second-bound late read-only audit finishes in 9.145 seconds with the same exits and unchanged original result. Four missing outcome intents and incomplete/Unknown role histories remain FAIL. The one upfront-enabled profile samples 19.99 seconds/1.06 CPU seconds; its native inventory stack is context only, with no per-callback timings, bottleneck causation or speed claim.

Live controls pass 22 checks; a genuine first-Task source passes 37 layout checks. Accessibility completes 17 checks then fails on CDP full-AX timeout; one workflow HTTP409 body is captured exactly as `native workflow changed during read`. Its failure screenshot/final AX are absent because Chrome became unresponsive. Meaningful/growing live payload remains FAIL. The [original strict terminal procedure](evidence/stage-expiry-condition-candidate-browser-20261013.mjs) fails before CDP because the third executor has no Pod. A fresh supplemental test browser passes seven selection/Back/Forward/delayed-switch checks and one first-Task JSON artifact's content/provenance checks. Original offscreen-click and single-file-tab assumptions fail and remain retained; focused probe corrections follow actual screen/source inspection. The full artifact procedure fails on the third Task's native absence. These supplements do not establish accepted-session, complete artifact, audible assistive-technology or growing-stream reliability.

All retained object/spec/image identities, noncondition financial histories, native Git hashes, settings/default configs, tools and unrelated edits/worktrees remain exact. Three old seed retries advance 1688→1705,145→162,144→161; twelve condition records change, so strict zero-restart preservation is false. Original test Chrome exit is -15; supplementary Chrome exit is 0. All 36 recorded owned PIDs are absent; user Chrome574/Crashpad644 remain. The forward's child exit is unknown because its launcher missed the final child status; absence is independently proven. Only the original manifested executor worktree/branch is SDK integrated/removed (`ok:true`, one `merged_removed`, no pending), after exact SUMMARY rescue. The mounted cache builder remains Running+Paused with guest PID108572, explicitly retained rather than terminated.

The original ie2/8ld failures and required outcome/full-Stage source race FAILs remain unchanged. Full A01–A19, different-depth concurrency, accepted root/Project/native history, workbench live/session reliability and representative coding remain incomplete. Next: a separate GSD source diagnosis of complete Task executor/check admission and activation latency under unchanged caps, token validity and clocks; browser read reliability remains independent work.
<!-- quick261012-s7o:end -->

<!-- quick261012-ux8:begin -->
## 2026-10-13 — complete Task admission diagnostics; production unchanged

[Admission source receipt](evidence/stage-complete-task-admission-source-20261013.json) records test-only `749a4af1`, integrated by `f4385185`. All 568 production Go files and 4,148 unselected Git blobs remain exact. Three public executor/check recovery controls per role preserve expired authority and exact conservative native charges; two real-API controls reject changed role identity before native/financial work. Historical captured-token replay proves expiry rejection before MAC checking, without authenticating the original MAC. No measured material redundancy justified a production optimization; no speed or deployed latency claim follows.

Private synthetic real-API/native controls qualify 38 executor/check phase cells across three independently recreated count and three matched timer-only runs. All 53 selected production bodies, two already-activated public observation wrappers and 67 filesystem storage declarations have witnesses; 30 filesystem functions execute, with 14,881/14,876/14,872 total entry calls. Parent independently matches selected outcomes and summary values to raw events. Counts use inclusive interval/captured-stack attribution without goroutine IDs; exact native bytes, syscalls, iterator items and isolated CPU remain unobserved. Process CPU includes concurrent manager work and excludes separate API/native children. Timer/stack/rusage overhead remains. Complete happy composition disables lost-response injections only privately; separately executed canonical tests retain the original recovery/fault/worker-refusal controls. Already-activated public routing observes completion and does not imply starter validation. Older observed per-invocation API counts are unavailable, rather than zero.

Fourteen corrected affected checks exit 0, including lint/unit/protocol/native/finance/authority, full API465/465 and four affected race groups. Original required StageOutcome3top/5sub and full Stage8top/8sub race failures remain unresolved. Early qualification environment fields are unavailable for eleven rows; authenticated launcher removal and canonical command/module receipts support the scope, with nested child environments unread. Helper/fixture/lint/sandbox and parent reader failures remain retained. The parent changed review approach after three schema-reader failures. Two model-capacity errors interrupted executor closure; the parent independently authenticates all 3,931 proof entries, full source/compiler/dependency/overlay/embed inputs and exact original SUMMARY.

SDK integration/cleanup runs once with the original four-field manifest/base, reports actual `ok:true`, one `merged_removed` and no pending entry, and removes only that worktree/branch. Parent confirms the merged tree, three unrelated heads and nine protected byte hashes; named node/namespace/Project/PVC UIDs and the 2CPU/3GiB node/paused mounted builder remain exact. All 101 recorded direct roots are terminal; 1,950 known descendant identities are absent. Their nonwaitable exits remain unknown, 24 early runs lack a descendant census, and the final proof helper's wait result is unavailable. No broader process or historical packet preservation is inferred.

The immutable original s7o2400-second runtime remains FAIL with zero accepted scopes, no executor overlap and two settled Unknown attempts. Native/browser/session/live failures, A01–A19, accepted root/Project/complete native finance and representative coding remain incomplete. Next: separately measure shared-cluster API/resource behavior before another unchanged runtime trial, retaining original authorization, caps, clocks and worker rules. This source delivery does not grant runtime adoption.
<!-- quick261012-ux8:end -->

<!-- quick261013-3cm:begin -->
## 2026-10-13 — current cluster reads and resource diagnosis

[Read diagnosis receipt](evidence/stage-cluster-read-diagnosis-20261013.json) records three serial rounds in 83.176 seconds. All 30 direct round probes exit 0 without timeouts. Actual Docker/cgroup limits are 2 CPU/3 GiB, despite Kubernetes advertising 12 CPU/8,026,120 KiB. CPU usage is 1.991/2.004/1.999 equivalents; 99.24%/100%/100% of periods throttle and CPU some-pressure occupies 53.34%/53.19%/49.08% of sampled intervals. These aggregate current observations include concurrent cluster and probe work; they do not establish original s7o causation or per-controller CPU.

Small API reads take 0.150–0.227 seconds, including startup/transport; fixed native filesystem reads take 0.225–0.241 seconds, including Docker exec. Three selected files retain identical metadata/hashes. No Git binary exists in the node, so decode, iterator and full native authority remain unmeasured. Controls cannot be subtracted as exact server latency. Memory ends at 93.2–93.8% of limit with no new max/OOM events or memory-pressure increase; IO some-pressure stays below 0.3%. Aggregate API metrics do not isolate individual probes.

Parent independently authenticates 116 proof files, seven handoff artifacts, 4,154 tracked source files against working bytes/Git, seven host tools and 65 loaded closure-helper modules; raw CPU/memory/pressure/IO/API delta arithmetic and all 66 direct wait receipts match. Three pre-existing dirty documents are preserved separately. Initial helper/sandbox/import/suffix errors and two parent review assertions remain recorded. The executed measurement helper lacks a contemporaneous launch hash: reconstructed prior bytes and current bytes are separately authenticated. Guest binaries/system libraries, earlier per-invocation module closures and descendant census are unavailable; guest/tool-shell/transient child exits remain UNKNOWN. No browser/proxy/forward or source tests ran.

Exact original executor SUMMARY SHA `203b4a8b82300ea37be939b4922016cb089ee92089e5ff7e07b4e4b9ea55d831` is rescued before cleanup. Original-manifest SDK reports actual exit 0, `ok:true`, one `merged_removed`, no pending entry; only the owned path/branch/registration disappears. Parent HEAD stays `b3f0c7c5`: there is no source merge commit. Nine protected byte/mode/symlink records and four tool mtimes, original result and three unrelated heads remain exact. Retained four object UIDs and paused builder match recorded closure; loop UUIDs were checked only at capability discovery. No whole native financial or unsupplied historical/browser preservation claim follows.

Next: prepare two fresh serial namespace/run fixtures at 2 CPU versus separately approved 4 CPU, memory held at 3 GiB, exact canonical source/compiler/images and unchanged original 2400-second clocks, caps, token minima, pool/worker rules and full 14-role assertions. Proposed node update is `docker update --cpus 4 tide-host-backed-20261007-control-plane`, followed by verified rollback to `--cpus 2`; no restart. This affects every workload on the retained node and requires separate explicit quota approval. Namespace isolation is not full cluster isolation. Compare measured dispatch phases and CPU pressure while independently requiring accepted overlap/join/root/Project/history/finance. Fast reads oppose a general transport/fixed-read stall; lower pressure alone will not qualify acceptance.

Original s7o runtime, required StageOutcome/full-Stage race failures and browser/session/live failures remain unresolved. Full A01–A19, different-depth concurrency, complete native finance/history and representative coding remain incomplete. No requirement completes in this diagnostic delivery.
<!-- quick261013-3cm:end -->

<!-- quick261013-4gw:begin -->
## 2026-10-13 — CPU comparison preflight: preparation gates remain

[CPU preparation receipt](evidence/stage-cpu-comparison-preparation-20261013.json) records read-only preflight for two fresh serial 2CPU/3GiB and proposed 4CPU/3GiB windows. Both exact namespace/Project identities return genuine NotFound. All seven existing OCI archives/configs/layers/diffIDs authenticate, selected manager/dashboard binaries match, and 56 resident containerd manifest/config/layer blob hashes match. Parent independently verifies archive closure, seven config vectors and both binaries. No build/import/deploy/admit/quota/runtime/browser/profile occurs. Canonical compiler/dependency closure receipt bytes authenticate; full installed file sets and absent original support build logs are not newly recovered.

Measured host/VM/node availability is 14,158,217,216/4,524,376,064/7,646,478,336 bytes. After unchanged floors and an explicit 625,229,824-byte margin, headroom is 6,016,794,624/3,273,916,416/6,396,018,688 bytes. Node `/var` and PVC storage share loop0 and are counted once. Cache free is unavailable because the paused builder process is outside the node PID namespace; its failed exact read is retained and the builder is not executed or unpaused. Resident image reuse adds no import bytes, but future writable layers, metadata, native growth, logs, snapshots and retained exports still lack a proven finite full footprint.

The existing exporter permits 128 archives at 2 GiB each per original window and checks size after writing. Its permissive two-window allowance is 549,755,813,888 bytes, excluding extraction/other evidence; this is not a proven fixture-generative bound or a justified disk request. The observed 1,355,776-byte native tree is not a future guarantee. Current receiving headroom therefore does not qualify the prepared experiment. No floors, caps, clocks or assertions are lowered to bypass that gate.

Two private Project review variants preserve the source spec except `/git/repoURL`, `/subagent/image` and `/targetRepo`. Five deliberately inert helper stubs refuse execution; complete setup, operational helper equivalence and effective inherited pool/window/reserve/token configuration remain unproven. They are explicitly not launch-ready. The original observer retains fourteen acceptance predicates and a minimum fourteen roles, while its fixed fixture leaves different-depth concurrency unproven. Draft setup900 seconds is corrected offline to the actual existing300-second contract, with the initial artifact retained. An initial inspection SyntaxError exits1 before probes; the cache read exits1 with valid partial capacity output.

Parent authenticates 82 proof files, eleven handoff artifacts, twenty original inputs, six tools, seven prepared artifacts and 4,157 working/Git tracked bytes; all 26 direct preflight waits match raw receipts. Guest/transient/tool-shell exits remain UNKNOWN and no descendant census exists. Exact executor SUMMARY SHA `18733d8eb9d274b000c6fc78494c5c8637bd789437c324af455aa1f3afcb219b` is rescued before original-manifest SDK cleanup. Actual exit0/ok:true reports one merged_removed/no pending, only the owned path/branch/registration disappears, and parent HEAD remains the PLAN base `38a073cd`; no source merge commit exists. Protected bytes/modes/symlinks/tool mtimes, original result and three unrelated heads verify.

The quota proposal remains unapproved and unexecuted. No approval request is ready while these gates remain. Next authorized work: a focused GSD correction for pre-write export capacity and lossless retained phase evidence, followed by operational helper/effective-invariant preparation; different-depth qualification remains independent. Original runtime/race/native/browser failures persist. Full A01–A19 adoption and representative coding remain incomplete; this delivery completes no acceptance requirement.
<!-- quick261013-4gw:end -->

<!-- quick261013-582:begin -->
## 2026-10-19 — guarded phase receiving: offline proof delivered, historical scope partial

[Receiver evidence](evidence/stage-phase-evidence-capacity-20261013.json) preserves credential-free helper/tests and raw qualification logs durably. The private helper checks archive allowance, a 64 MiB packet budget and actual host availability before data/metadata allocations; immutable raw chunks and separate atomic phase manifests preserve byte order, whole archive/member hashes and phase identities. Unchanged defaults remain 2 GiB archives, 128 captures, 100,000 members and 2 GiB expanded bytes. Original 2400-second/full≥14-role requirements remain external and unqualified by this helper.

Actual unsafe-emulation RED exits1 after writing2,048 bytes against an offline1,024-byte allowance. Final GREEN passes34 tests, including short I/O, dropping capacity, boundary/oversize, corruption/order, path/link safety, atomic publication and partial failure. Restoring unsafe write order still exits1 and writes1,025 bytes. Parent review found blocking publication-lock acquisition bypassed receiver deadline/cancellation: two regressions fail with a bounded0.4-second watchdog; nonblocking acquisition passes both and preserves the independent lock owner. Final34-test GREEN and synthetic byte proof rerun after this correction. Prior32-test/source/proof receipts remain archived under their hashes.

Independent parent review authenticates140 proof files, seven handoff artifacts, fifteen inputs, three tools,55 loaded closure modules and four superseded proof/SUMMARY records. A new synthetic10,240-byte native-like tar reconstructs byte-for-byte with all four regular-member hashes exact; a second phase retains a distinct manifest with no new chunks. This is not historical or accepted native evidence. The helper assumes a private single-owner/cooperatively locked store; free-space checks are not atomic reservations against unrelated writers, manifest visibility is not power-loss durability, and generic streams require bounded callbacks. Disk reconstruction must use its guarded adapter. Future growth and dedup remain unproven.

After the six-day gap, historical private helpers, raw runtime result, phase archives, original manifest and baseline files are missing while tracked public receipts survive. Task1 remains PARTIAL because original-archive rehydration and historical predicate equivalence cannot be performed. Nothing is fabricated or reauthenticated from missing bytes. Current nine protected file records/tool stats and three unrelated heads verify. Exact revised executor SUMMARY SHA `b31c393f394c7d050e05e4c4b8f35163260b5158cb8b3d60882d64669100288c` is rescued before one SDK cleanup using reconstructed original four-field ownership values verified against current Git. Actual exit0/ok:true, one merged_removed/no pending removes only the owned path/branch/registration; HEAD stays the PLAN base1d845900 and no source merge commit exists. Original manifest bytes remain unproven.

No production edit, source suite, runtime/quota/cluster/browser/build/import/profile action occurs. CPU approval readiness, complete storage/effective configuration/operational helper integration and original runtime/race/native/browser failures remain open. Next: read-only revalidation/recovery of current authoritative retained-cluster fixture/config/native evidence, then operational observer integration with original invariants. Fresh evidence must not substitute for missing historical snapshots. Full A01–A19, different-depth accepted concurrency/root/Project/native finance/history and representative coding remain incomplete; no requirement completes.
<!-- quick261013-582:end -->

<!-- quick261019-754:begin -->
## 2026-10-19 — current retained cluster and fixture inputs recovered read-only

[Current recovery evidence](evidence/stage-current-cluster-recovery-20261019.json) authenticates the retained node/namespace/Project/PVC UIDs through a new private kubeconfig; default contexts/configs remain unchanged. Docker29.5.2/desktop-linux and all three clusters are present. Node remains2CPU/3GiB, with the same container start identity; builder remains Running+Paused/PID108572. All30 direct read/projection processes actually exit0 without timeouts. No source suite, build/import/deploy/admit/quota/restart/runtime/browser/profile or old helper execution occurs.

Current canonical Project spec SHA `4ae1184f53c03db8583c0c8ea73ada1f01dab7d9a7b09fe970adbc2884906d6d` matches the prior prepared-spec witness; unadapted sourceb15174d9 is a different fixture identity. In-memory inference SHA f8714592 matches its prior witness. Raw authorization literals are excluded. Parent review corrects four conservative redactions of harmless childKey first/result values using exact literal hashes, while grouping three equal authorization-literal occurrences into one fresh-runtime placeholder. Reviewed credential-free normalized templates and safe Project/config fields are embedded durably. They are unexecuted review inputs requiring fresh credential binding and operational qualification.

Deployed-definition witnesses recover planner1/executor2, endpoint maxConcurrent3/reserve10c, dispatch reserve10c, Project200c and verification20c/12m/maxRepairAttempts0. Source fallback caps/defaults are recorded separately; active process application, historical worker480 cap, exact authored token caps and role-clock composition remain unproven. Source900-second verifier fallback is not evidence that original480 changed. Current manager/dashboard full CRI manifest/config/rootfs metadata match their public pins; current compressed blobs, loaded compiler/binaries and full seven-image closure are not rehashed in this scope.

Observed host/VM/node free bytes are28,932,530,176/4,505,042,944/7,616,057,344. After unchanged floors and625,229,824-byte margin, headroom is20,791,107,584/3,254,583,296/6,365,597,696. Node/PVC share device1792 and are counted once. Cache is unavailable through verified paths and the builder is not executed. Fixed native HEAD/main metadata/hashes match current reads; no archive or native semantic audit occurs. Bare floor satisfaction does not qualify a complete future footprint.

Parent independently authenticates73 proof refs, six handoff artifacts,19 inputs, six tools, four additional redaction/closure inputs, ten source-default witnesses and all30 direct waits. Exact executor SUMMARY SHA `b54fb08c5768f1f589626da2e64eb19f8a32e67b91e73c97bec20439ddadb605` is rescued before original-manifest SDK cleanup. Actual exit0/ok:true reports one merged_removed/no pending, removes only its owned path/branch/registration and leaves HEAD at PLAN base6e7698a8; no source merge commit exists. Current protected nine/tool stats and three unrelated heads verify. Kubeconfig payload, unfiltered arguments/environment and authorization values are never embedded.

Current evidence does not recover missing historical raw results/helpers/archives or establish six-day historical preservation. Original runtime/native/browser and required race FAILs remain unwaived. Next: concrete guarded setup/observer integration using these safe inputs, with focused role-cap provenance and producer/storage checks before separate shared-quota approval. Full A01–A19, different-depth accepted concurrency/root/Project/native finance/history, accepted session/growing streams and representative coding remain incomplete; no requirement completes.
<!-- quick261019-754:end -->
