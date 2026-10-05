# Current adoption acceptance

Updated 2026-10-05. PASS applies only to the stated source and scope.
[History](adoption-record.md) retains detailed results and failures;
[procedures](acceptance-verification.md) define full acceptance.
Full adoption and production deployment remain unqualified.

| ID | Current result | Proven scope / remaining acceptance |
| --- | --- | --- |
| A01 | Scoped native PASS; browser NOT RUN | [`1b11959f` two-Task run](evidence/stage-clean-a01-direct-two.json): Tasks/root/Project accepted, six settlements, 6 fixture cents / 120 tokens, no Unknown/pending usage. Complete browser correlation remains. |
| A02 | Historical overlap PASS; complete FAIL | [`2c5eed86` run](evidence/stage-accepted-stage-observation-a02-runtime.json): 23s executor overlap and two accepted Tasks; join/root/Project absent at the original 40-minute exit 1. Scoped native/browser evidence passes; final 13 settlements reconcile 12 paid plus 10 Unknown fixture cents / 240 tokens. Fresh `8ed8dfee` overlap **FAIL** (24s gap); complete acceptance **FAIL** (observer exit 1 after 1,942.071s): two Tasks/nested Stage accepted, join/root/Project absent. Eleven settlements reconcile 10 paid + 10 Unknown fixture cents / 200 tokens; no pending usage. Unchanged clocks/caps. |
| A03 | Complete runtime NOT RUN | Topology/reference rejection, races and no partial dispatch. |
| A04 | Complete runtime NOT RUN | Interrupted child reporting/materialization and restart. |
| A05 | Complete runtime NOT RUN | Stale/ambiguous/current revision-bound approval. |
| A06 | Complete runtime NOT RUN | Failure, halt-write interruption and operator resume. |
| A07 | Complete runtime NOT RUN | [Scoped expiry cleanup PASS](evidence/stage-outcome-activation-expiry.json), with conservative Unknown; full retry/repair/acceptance/restart remains. |
| A08 | Complete runtime NOT RUN | Rescope, independent continuation and pinned dependencies. |
| A09 | Complete runtime NOT RUN | Simultaneous ancestor/Project limits, restart and Unknown. |
| A10 | Complete runtime NOT RUN | Write interruptions, TTL cleanup and uniqueness. |
| A11 | Complete browser NOT RUN | Desktop/eight-agent/narrow viewport procedure. |
| A12 | Complete browser NOT RUN | [Scoped pins PASS](evidence/workbench-pin-persistence.json); full layout procedure remains. |
| A13 | Complete browser NOT RUN | [Scoped roster/selection PASS on `3a1d3c0d`](evidence/workbench-roster-scope.json); full selection/deep-link/Back remains. |
| A14 | Complete browser NOT RUN | Delayed switching, stale responses, disconnect/pause/end. |
| A15 | Complete browser NOT RUN | [Scoped exact streams PASS on `3a1d3c0d`](evidence/workbench-roster-scope.json); all roles and independent Events remain. |
| A16 | Complete browser NOT RUN | Accounting coverage/attribution, artifacts/checks/gates and command handoffs. |
| A17 | Complete browser NOT RUN | Keyboard/accessibility/dependency alternatives/announcements. |
| A18 | NOT RUN | Continuing legacy/Stage coexistence and original evidence preservation. |
| A19 | NOT RUN | Distinct-run import lineage and rollback with settlement/continuing legacy work. |

Current isolated installation: [`8ed8dfee`](evidence/stage-acceptance-validation-observation.json),
canonical repository-built manager/dashboard, zero overlays. Kind identity,
rollout and preservation **PASS**; 23 retained accepted conditions stay exact
for 62.479s / ten captures. Fresh complete A02/browser remain unqualified.

Latest qualified source candidate: [`8ed8dfee`](evidence/stage-acceptance-validation-observation.json).
All nine required/affected source gates **PASS**, including complete Stage
(289 top-level / 1,412 subtests, 908.119s within the original 20-minute limit)
and unit (2,118 / 2,375 across 45 packages). Full controller API and the new
real-API counter-case are **NOT RUN**; inventory is not executed full coverage.
Historical input reads fall 5/17 → 1/1 with fresh authentication/callback rejection.
No deployed latency gain is claimed.

Pending [Task check-input/settlement candidate](evidence/stage-task-check-input-observation.json):
focused/lint/unit **PASS**; affected protocols **IN PROGRESS**.
New canonical builds and fresh runtime/browser **NOT RUN**.

Clean archive, CLI and canonical manager/dashboard images **PASS**; zero overlays.
Five retained support-image recipe/copied-input audits **PASS**, not fresh rebuilds.
Dashboard attempts 1/2 **FAIL: capacity guards**; one retry startup is refused.
Serialized attempt 3 **PASS** in 797.451s, with unchanged timeout/guards.
Failures, lossless preservation audits and the restored tool-symlink scope error
remain in [history](adoption-record.md). Kind load/rollout/preservation **PASS**;
fresh complete runtime/browser remain unqualified. Original images/volumes
and accounting/native references remain preserved.

[Next bounded delivery](checkpoint-and-next-deliveries.md): concurrent execution
through join/Stage/root/Project acceptance, exact accounting and real browser
correlation. Then one representative coding workflow measuring accepted output,
human intervention, elapsed time and complete cost. That coding workflow is
**NOT RUN**; fixture cents do not establish its economics.

F-93/default-parallel etcd, remaining A01–A19, adoption and release qualification
remain open. Full adoption and production deployment remain unqualified.
