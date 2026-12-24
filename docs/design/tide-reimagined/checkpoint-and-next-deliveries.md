# Checkpoint limits and next deliveries

Recorded 2026-10-04 at the user's request. Preserve the existing work, then qualify
concurrent execution through acceptance, then measure one representative coding
workflow. This narrows the next delivery without closing the full adoption goal.
Current results live only in [current-acceptance.md](current-acceptance.md).
The dated checkpoint/build notes below preserve historical qualification;
[adoption-record.md](adoption-record.md) records subsequent results.

## Preserved checkpoint

Base: `cf773f385afe5e05bf0f27724937d89cfba806bf` on `main`.
Local branch: `checkpoint/tide-stage-adoption-20261004`.

- `25fc4b61`: runtime/schema/accounting/worker/tests, 626 paths.
- `2abc7e88`: workbench/read services/generated bundle, 89 paths.
- The documentation checkpoint containing this record preserves the maintained
  design/history, eight inspected evidence summaries and the current matrix.
These commits capture existing work; they do not assert release readiness.
No remote publication is part of this checkpoint.

Continuation work is isolated on `refactor/stage-concurrency-qualification`.
Focused source checkpoints include `cd961494` (bounded independent checks),
`afc2fdfb` (expired suspended outcome cleanup) and `7f712273` (verified accepted
condition retention). Their source gates, clean builds and scoped live results
are recorded separately; A02 remains FAIL. Normal hooks run without overrides
for these continuation checkpoints. `main`, the original preservation branch,
unrelated planning edits and excluded private artifacts remain preserved.

The `8b54b51b` checkpoint records the bounded Task input observation correction
and its source qualification limits. It preserves the latest failed concurrent
run and its final conservative Unknown reconciliation. Current acceptance stays
in the short matrix; a passing focused diagnostic cannot supersede a complete
suite failure. No candidate runtime improvement is claimed before a clean build
and fresh bounded run.

The first commit attempt failed the chart reproducibility hook: five chart files
differed after `make helm`. The hook-modified bytes were backed up privately, and
all original source/chart bytes restored from the captured snapshot/index. The
preservation commits explicitly skip only that known failing hook; this is not a
passing gate or a permanent hook configuration change. Four original whitespace
errors in the generated Stage chart are also preserved. Chart reconciliation is
required before a qualified build/release. The later `014c27b3` continuation
regenerates the charts through the supported workflow and passes the normal
reproducibility hook without a skip; the original preservation commits remain
unchanged.

The private preservation packet `/tmp/tide-git-checkpoint-20261004` contains the
pre-checkpoint status, base identity, binary-capable tracked patch, per-file
hash/size inventory and exact staging lists. All excluded files remain in place.
Raw runtime logs, Git repository archives, compressed snapshots, local binaries,
Python caches, nested worktrees, prompts and unrelated planning edits are not
mass-staged. Bounded evidence summaries may be committed after inspection.
Pattern scanning is supplementary; it does not attest that all retained private
artifacts are safe to publish. The checkpoint is a recoverable source baseline,
not a curated series attributing every prior edit to an individual change.

Qualification is limited by [current-acceptance.md](current-acceptance.md).
At preservation time, Go source passed lint and ordinary unit checks; complete Stage qualification FAILED at its unchanged 20-minute watchdog
(227 top-level / 705 subtest passes); financial requalification passed 9 top-level / 33 subtests. Earlier all-tier
results describe earlier snapshots. The then-current manager had six development
overlays and lacks subsequent read/cleanup changes. The dashboard's pin build
uses canonical source but its thin local image layering is not the repository
Dockerfile qualification requested for the next milestone. Subsequent work
reconciled those overlays through explicit development configuration and built
all seven images from repository archives. The namespace-inventory correction
on `1b11959f` now has clean native A01 acceptance (six settled roles / 6 fixture
cents / 120 tokens), with a demonstrated 1,002-second parent contention delay.
See [clean A01 evidence](evidence/stage-clean-a01-direct-two.json). The focused
contention correction on `a0fbf612` now passes lint, unit and all seven clean
repository image builds. Fresh A02 retains unchanged fixture/caps but fails
executor overlap and acceptance after sibling integration-head advancement.
Subsequent source corrections address Lease contention and bounded independent
rechecking; a clean changed-source build/run and fresh workbench correlation
remain unqualified.

The subsequent source correction addresses suspended executor/verifier Lease contention
without changing admitted work. A local API profile now measures hundreds of
repeated witness reads at individual admission boundaries; it is evidence for
investigating read amplification, not a demonstrated Kind speedup. Qualification
and exact limits are recorded in the chronological adoption record. The combined
source now builds cleanly as `cd961494` and replaces only the
isolated manager image. Its fresh run has not changed the prior A02 FAIL.

## Next bounded milestone: concurrent execution and acceptance

The `4e5185dd` preparation correction is now canonically built and deployed in
the fresh isolated [2026-10-08 candidate](evidence/stage-preparation-candidate-runtime-20261008.json).
Fresh manager/dashboard builds, guarded imports, 519 frontend tests and current
seven-image identity checks pass. The original 2,400-second run still fails:
independent subagent intervals overlap by one second and join ordering passes;
all three Tasks and three non-root Stages accept, but root/Project do not. Root
settles Unknown after the original full-worker cutoff with no observed/bound Job
or worker. Exact rejecting call/error is not captured. Final 24 fixture cents /
280 tokens include 10 conservative Unknown cents and the original replacement
check; no pending usage, reservation or active role work remains. Deployed failed-
run browser presentation passes 67 terminal records; full adoption stays open.

Complete-path source measurement is now recorded in the [complete admission source receipt](evidence/stage-full-outcome-admission-source-20261008.json).
Correction `1e39a5ab` combines fresh-payload JSON inspection, reducing requested
host median72.47s→58.95s while keeping every independent current-authority boundary.
The inferred historical catalog and phase-fixed replay clock do not establish live
causation or moving-window eligibility. Required non-race gates and Stage race pass;
controller real-clock race fails six tests, with only expiry baseline-proven.
Other race boundaries and optional actual Python wire remain coverage limits.

Next delivery: fresh canonical manager AND dashboard, fresh tide CLI and all three
native auditors from committed source; support reuse only after complete canonical
Linux/recipe/module/ignore closure authentication. Preserve original host7GiB and
VM/node/cache625229824-byte floors, build/import bounds, Node2CPU/3GiB and all retained
failed histories. Then parent starts the sole fresh unchanged2400s fixture and
actual deployed browser. Require complete root/Project acceptance and exact all-role
historical accounting without Unknown/pending/reservations/duplicates before PASS.
Different-depth independent concurrency, accepted-fixture browser reliability,
remaining A01–A19 and representative coding remain following criteria.


Use a fresh deterministic parallel fixture in a dedicated Kind cluster: two
independent Tasks and a join Task, with explicit policy at nested depths. Retain
failed older runs and immutable settlement archives; do not reset their original
verification clocks, revive expired attempts or reuse execution identity.

Exit criteria:

1. A clean checkout builds manager, worker/verifier dependencies and dashboard
   using documented repository commands, pinned inputs and a captured toolchain.
   Record commit, source hashes, exact commands, image digests and runtime flags.
2. Two independent executor containers have positive timestamp overlap. Queue
   lag, Job admission, activation and container start/finish times explain the
   concurrency result; configured worker capacity alone is insufficient.
3. Both branches pass integration/independent verification and artifact
   acceptance. The join has no intent, reservation or Job before both accepted
   prerequisites; it then accepts, followed by Stage/root acceptance.
4. Original checks retain their pinned input/base when another branch advances.
   Any infrastructure retry stays within the original window and budget and
   preserves prior attempt/Unknown evidence. No deadline or cap is enlarged to
   make a failed run pass.
5. Every role's execution has exact identity, charge/reservation/settlement
   evidence. No duplicate Job, charge, refund or accepted artifact; final pending
   usage and reservations reconcile. An Unknown result prevents milestone PASS.
6. The real browser matches selected scope, Jobs, accepted artifacts, logs and
   accounting. Complete process exits and transient statuses are captured before
   TTL cleanup. Required affected test tiers pass on the same source.

An initial failure is diagnostic evidence, not permission to broaden the
milestone into the entire remaining acceptance suite. Full A03–A19 and release
requirements remain on the adoption goal after this bounded delivery.

The shared window and automatic integration-head recheck path in criterion 4 now
have [scoped source qualification](evidence/stage-task-check-window.json). The
controller retains the original executor/subject and sequential paid history,
reduces Job caps to fit the original window, and holds on missing/conflicting
history, exhausted coverage or changed authority. Existing lost-promotion
acceptance recovery remains available after expiry. Unstarted expiry requires
Job/Pod absence for zero settlement; attempted creation remains conservative
Unknown. These API cases use synthetic worker output and sibling integration.
They do not establish worker overlap or clean runtime acceptance. The clean
`cd961494` build and fresh fixture now establish the next runtime
observation: it ended exit 1 at the unchanged capture bound, with a 20-second
executor gap and a containing outcome Job suspended past both original windows.
Both independent immutable Task acceptances and grandchild Stage acceptance are
retained, but parent/join/Project acceptance and final accounting fail at that capture. The focused
expiry correction `afc2fdfb` now passes clean build and original live cleanup: one
conservative Unknown charge, stopped original Job, 20 fixture cents / 200 tokens,
no pending usage or active worker Pods, with all original clocks/receipts intact.
[Recovery evidence](evidence/stage-outcome-activation-expiry.json) does not accept
the failed branch or close A02. The accepted-condition correction `7f712273`
passes the required source checks, all seven clean repository image builds plus
CLI and a scoped live observation: both accepted conditions remain stable for
65 seconds / 12 captures. All 26 retained Stage-cluster repositories and 723
references (616 native) remain exact. This
[build and observation](evidence/stage-accepted-condition-repository-build.json)
does not close the failed fixture. Admission latency is the next correction target;
preserve failed runs until fresh concurrent execution through acceptance passes.

## Reconcile the six development overlays

The retained overlay audit is at
`/tmp/tide-stage-verifier-recovery-20261004/development-overlay-audit.json`.
Its six diffs were inspected against the corresponding retained source snapshot.

| Source | Current development difference | Required disposition before qualification |
| --- | --- | --- |
| `cmd/manager/main.go` | Hardcoded Project admission, Task dispatch, Stage planner/outcome enablement | Repository-supported explicit development opt-in; production defaults stay disabled; test wiring and disabled recovery behavior. |
| `internal/webhook/v1alpha3/project_webhook.go` | Validator Stage admission enabled | Wire the same supported opt-in into validation; retain fail-closed defaults. |
| `internal/webhook/v1alpha3/stage_webhook.go` | Validator Stage admission enabled | Same explicit setting, with authoritative reference validation preserved. |
| `internal/webhook/v1alpha3/task_webhook.go` | Validator Stage admission enabled | Same explicit setting, with authoritative reference validation preserved. |
| `internal/controller/stage_outcome_preparation.go` | Hardcoded historical Project UID allowlist plus development UID environment variable | Replace fixture-specific source edits with explicit isolated qualification scope/configuration; preserve lease, ancestry, accounting and admission checks. |
| `internal/controller/stage_task_check_runtime.go` | Historical Project UID allowlist selects development verifier image | Use explicit supported runtime configuration and deterministic fixture deployment; retain policy, vendor/model, capacity and budget validation. |

Historical overlay differences are retained above. The repository now implements
explicit namespace-scoped development opt-in; the two fixture UID/image overlays
are retired by a fresh isolated namespace and the existing verifier image setting.
See [development configuration](development-qualification.md) and its
[evidence](evidence/stage-development-configuration.json). All seven images and
the CLI pass clean repository builds on `a0fbf612` with zero overlays. Clean native
A01 passes on `1b11959f`; clean A02 fails on `a0fbf612`. Subsequent contention and
bounded-check changes now pass all seven clean image builds plus CLI on
`cd961494`; the isolated manager is deployed with verified identity and a fresh
parallel fixture ended FAIL. The expiry correction `afc2fdfb` then passes
[clean builds](evidence/stage-outcome-expiry-repository-build.json) and original
failed-attempt cleanup without acceptance. See [prior build evidence](evidence/stage-bounded-check-repository-build.json).
Concurrent acceptance and the fresh browser remain unqualified. Do not
merge hardcoded historical UIDs into ordinary production behavior. New acceptance
must run without unrecorded Go overlays or dependency on an older local image's
filesystem. Reproducible here means a documented clean-source build and captured
dependency/image identities; byte-identical images have not been demonstrated.

## Following delivery: representative coding workflow

After the concurrent milestone passes, use a bounded real coding change with
independent verification and an explicit acceptance rubric fixed before dispatch.
Choose a small repository issue with a meaningful failing case, code change and
reviewable accepted commit; deterministic orchestration fixtures cannot establish
coding usefulness. Preserve initial repository/issue identity and final accepted
diff, tests and artifact. Do not count executor exit zero as accepted output.

Default to a small TIDE issue unless the user selects another repository. Freeze
the exact issue, regression and acceptance rubric before dispatch; issue selection
is not yet a qualified coding run. Record assistant/operator recovery separately
from direct human actions, and include any externally assisted coding calls in
the cost reconciliation. Preserve setup and operational work rather than making
the accepted result appear fully autonomous by excluding them.

Record one run receipt with:

- Accepted output: rubric, tests/review evidence, accepted commit/artifact,
  rejected iterations and any scope changes.
- Human intervention: every prompt correction, approval, manual edit, restart,
  repair and operational intervention, with count and active time. Setup time is
  separately reported rather than silently omitted.
- Elapsed time: creation/admission, first work, each attempt/check, acceptance;
  report end-to-end wall time and queue/compute/check/recovery time separately.
- Complete cost: planner, executor, verifier, reducer, reporter and repair/retry
  calls, tokens/model/rate source, TIDE charges and provider usage reconciliation.
  Report infrastructure and human cost separately when measured; explicitly mark
  unavailable values. Unknown charges prevent a claim of complete measured cost.

One workflow is a representative case study, not a general performance estimate.
Record the result whether accepted or failed, without removing interventions or
failed attempts to improve the reported outcome.

The admission-read checkpoint `9f1f5fb0` now passes eight scoped source targets
with one inventory per validation and fresh final authority fences. Its measured
nested-fixture API reduction is approximately 42%; no deployed latency improvement
is yet claimed. [Source limits](evidence/stage-task-admission-reads.json) retain
the full Stage/API exclusions. Rebuild this exact checkpoint before a fresh
unchanged-clock A02 attempt; retained failed runs are not reused or revived.

The subsequent `9f1f5fb0` admission-read correction now passes all seven clean
repository image builds plus CLI and verified Kind identities, with zero overlays.
Only the isolated manager image/source annotation changes; both original accepted
conditions stay stable for 60 seconds / 11 captures, with original accounting and
26 Git catalogs exact. [Current build receipt](evidence/stage-admission-reads-repository-build.json)
records scope and limits. No fresh concurrent acceptance or browser gain is claimed.
