# Adoption acceptance verification map

Contract review map, 2026-09-14. Amended 2026-12-22: the legacy hierarchy is
removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). A18 is retired, A19 is restated for import and the operator
pause, and no row requires a legacy Project. These are required future procedures, not
passing test claims. Executed results and source/image identities belong in
[adoption-record.md](adoption-record.md). Step 1's fixture check is structural
only; it cannot turn any row below into a runtime/UI PASS.

Use isolated Kind for runtime workflows, the production CLI and manager image,
deterministic planner/executor/verifier responses, and the production dashboard
served against that cluster. Retain exact commands once the commands exist,
resource UIDs, revision/attempt IDs, Job/Pod conditions, API response captures,
accounting snapshots and complete process exit codes. Do not replace missing
production endpoints with browser-only fixtures in the real-endpoint pass.

| ID | Intended fixture/procedure | Discriminating required evidence |
| --- | --- | --- |
| A01 | `tiny`: create Stage-mode Project through CLI, one task-owning Stage, two Tasks; run to accepted completion | Real Stage/Task objects and accepted current revision; zero Milestone/Phase/Plan containers or their planners; inspect all Jobs, not only expected labels |
| A02 | `nested` and `parallel`: execute root/inner/deeper/leaf with identical explicit policies; block join while left/right run concurrently | Timestamp overlap of independent Jobs; no join dispatch before both accepted prerequisites; resolved policy source at each depth; no depth-specific dispatch branch |
| A03 | Negative fixture family plus API requests for self/cyclic/cross-project/cross-namespace/recreated-UID/ancestor completion refs; race two otherwise valid batches across each bound | API rejection reason; pending/sealed revision state; no child Job created from rejected batch; full expanded-cycle and concurrent-limit envtest regressions, not only offline checker |
| A04 | Inject failures before/after each child Create and after materialization-seal write; restart manager and replay the same manifest | Exact manifest child set restored, matching hashes/UIDs; unrelated same-name child rejected; no duplicate Job or admitted child from unsealed revision |
| A05 | `gated`: approve revision 1, publish material revision 2, try old digest and ambiguous target, then approve exact new binding | CLI nonzero refusals/candidate list; no future dispatch under stale binding; exact current artifact/policy digest and current approval visible in inspector |
| A06 | `failed`: BLOCKED verifier and failed child; inject Project-halt write failure, restart, reconcile sibling, inspect UI/CLI recovery then resume | Parent never succeeds; hold repairs and blocks new applicable planner/executor/verifier work; sibling positive control after resume; exact blocker UID/revision and recovery command; the halt regression first written for the removed hierarchy holds in Stage mode |
| A07 | Independently inject infrastructure failure, repairable quality verdict, integration failure and acceptance failure; restart during each bounded attempt | Distinct counters, reasons, execution IDs and artifacts; no infrastructure retry consumed as quality iteration; max-attempt boundary enforced; preserved evidence after restart |
| A08 | `rescoped`: revise left branch while right runs; include pinned dependency from join to old left revision | Superseded objects/artifacts retained; join revalidates before dispatch; right continues; no identity reuse, implicit acceptance waiver or old-work reactivation |
| A09 | Concurrent grandchildren contend for ancestor envelopes/concurrency; restart with unknown settlement and missing terminal Jobs | Every ancestor and Project cap binds; executor-only envelope coverage; reserved unknown remains conservative; durable inventory reconstruction; one attributable charge per execution across roles |
| A10 | Inject failures around admission, Job creation, settlement, acknowledgement and artifact acceptance; remove terminal Jobs through TTL | Repeated/restarted reconciliation preserves Job/charge/refund/artifact uniqueness; exact IDs and balances before/after; no orphan charge erased by missing Job |
| A11 | Production browser, deterministic eight-agent read fixture and real Project: 1440×960, 1280×800, 390×844 | Desktop screenshots show six useful panes; all eight agents reachable; narrow screenshot and scroll measurements show no page overflow and one-selection pane access |
| A12 | Pointer and keyboard resize; move/type-select; Monitor/Debug/Review presets; hide/restore; focus/Escape; named save/reload/reset; inject malformed/old stored layout | Interaction record plus persisted schema; limits/minimums hold; selections and pins survive; invalid layout recovers to default without losing current Project identity |
| A13 | Select Stage, Task, each role's agent and event; pin logs/evidence; rename title; copy/open canonical and name-only links; use Back | Each unpinned pane follows exact UID/revision in one action; pins remain labeled; Back restores selection without geometry reset; no name-only identity collision |
| A14 | Delay Project A responses then switch to B; omit a Pod; disconnect/reconnect SSE; pause/resume/follow; end workload | Old requests/subscriptions canceled or ignored by scoped identity; no A logs/counts/costs labeled B; correct ended/error/missing states; bounded buffers and viewport/scroll retained |
| A15 | Real planner, executor, verifier and reducer Jobs with retries and multi-ancestor membership; compare API roster/log source with Kubernetes | Deduplicated durable dispatch set across all supported roles; one-click exact Pod/container stream; roster source availability truthful; domain events sourced independently of logs |
| A16 | Known settled/reserved/unknown costs and overlapping envelopes; artifact produced but not vetted/shared/deployed; stale gate and missing attribution | Correct coverage and headroom; no duplicated ancestor spend or invented attribution; distinct revision-bound deliverable facts; copying CLI command changes no observed runtime state |
| A17 | Keyboard-only tree and dependency list; screen-reader/named-region inspection; reduced motion; keyboard separators and log/event announcement controls | Browser focus/ARIA/keyboard interaction record; graph alternatives equivalent; controlled announcements; responsive panes remain navigable |
| A18 | Retired 2026-12-22: it existed only to prove legacy and Stage coexistence, and the hierarchy is removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)) | None |
| A19 | Import retained artifacts into a new Stage Project with `tide stage-import`; pause Stage admission, dispatch and both with admitted work present; restart and settle; re-enable | Distinct new run/execution IDs with source provenance; no old charge replay; the pause prevents new Projects, seals or Jobs while admitted settlement/recovery continues; re-enabling resumes held work; CRDs and the Stage controller retained |

## Fixture inventory and review decisions

- Tiny, nested, parallel, gated, failed and rescoped are required design
  shapes. The legacy shape is historical since the hierarchy was removed. Fixture `observed` fields are proposed snapshots, explicitly simulated.
- `boundary-tasks` fills 256 Tasks with 16 per executable Stage; `boundary-stages`
  fills 64 Stages with at most 16 direct children. `nested` reaches depth 4.
  These are topology bounds, not load or responsiveness qualification.
- `no-work` and `reject-empty` distinguish intentional evidence-backed no-work
  from accidental empty children. Runtime acceptance remains required for both
  ordinary completion and no-work.
- Policy examples distinguish inherited false from absence and compose
  concurrency minima. Additional runtime tests must pin effective-policy
  sources, stale approval invalidation and ancestor budget contention.
- The fixture checker validates only its documented projection. It does not
  implement Stage admission, child materialization, accounting, manifests or the UI.

Review outcome (contract/1): design review complete for step 1. The concrete
[policy/status/action schema](stage-schema.md) now defines optional/explicit-zero
semantics, revision-targeted operations, root creation and parent admission
membership. The latter closes a design gap: parent UID alone cannot distinguish
children from two revisions of the same Stage. The default root requires no
Project planner Job. Legacy Plan's lack of an own envelope is now explicit.

All 33 fixture expectations pass. Added typed planning-plan versus accepted
prerequisites, dependency UID/revision mismatch, cross-graph cycles, 4096/16384
expanded-edge cases, stage/task/declaration ceilings, containment cycle and
combined pending-root-batch rejection. Two in-memory checker mutations (allow
depth five; remove parent UID validation) are detected by the corresponding
negative fixtures. These checks validate the design projection only. Actual
race safety, artifact-byte validation and API dispatch holds still need the
production tests mapped above; they are not implied by step 1 completion.

A01–A10 are supported by the new schema/protocol and remain runtime NOT RUN.
A11–A17 map to the unchanged accepted workbench contract and remain production
UI NOT RUN. A18–A19 mapped to explicit legacy adaptation, import and rollback
contracts and remained coexistence NOT RUN at review time (A18 is now retired and
A19 restated; see the amendment above). This review makes no new browser
write capability, deployment service or legacy in-place migration part of scope.
Scaffolding remains gated on step 0's runtime prerequisite and the delivery
sequence; the contract itself no longer has an unresolved schema decision.

## Commands already verified to exist

Repository checks include `make lint-fix`, `make test`, `make test-int`,
`make verify-no-aggregates`, and `make verify-dashboard-freshness`. Inspect
current Makefile/scripts before running. Frontend scripts live in
`dashboard/web/package.json`. New Stage-specific CLI/test names must be added
and verified when implemented; this map does not advertise hypothetical
commands as currently runnable.
