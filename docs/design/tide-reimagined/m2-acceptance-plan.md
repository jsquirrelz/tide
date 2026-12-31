# TIDE development plan after M2

**Goal** — Reduce the time an operator spends supervising TIDE while keeping independently demonstrated defects out of accepted work. Start with three P0 deliveries. Each ends with a reproducible test and a release decision.

| Order | Delivery | Release criterion |
|---|---|---|
| P0.1 | Measure verifier accuracy and correct how it uses evidence | All 30 recorded decisions classified correctly. Zero false approvals on the separate qualification set. |
| P0.2 | Preserve demonstrated behavior through repairs and new revisions | All five observed regressions caught before acceptance. No required check silently dropped. |
| P0.3 | Allow repairs only for supported findings | Zero unsupported automatic changes. Every permitted repair has a reproducible cause and retains the protected behavior. |

**Status on 2026-12-31** — The P0.1 [offline baseline and scorer](../../../hack/probe-inference/README.md#replay-and-score-m2) are implemented against `3a146009` (#56). The figures below are targets unless identified as observations. Retain the plan-wide comparison, disputed-result holds and repair filtering in #55–56.

Two baseline exports were byte-identical. Nine individual historical judgments could be attributed to these requirements. Two matched independent review and seven disagreed. The remaining 21 have no specific judgment in the selected records. No fresh model evaluation or policy change is included in this baseline.

Private macOS replays matched all 25 selected test outcomes, including 14 expected failures. The Archive r11 handoff test used the checked tree with the identical module. The Feed A workspaces failed native compilation in unrelated code, so the book cases ran against the extracted order-book implementation. The follow-up Archive candidate also used an isolated portable implementation. These scoped results do not qualify the full workspaces.

## M2 regression fixtures

[Evidence](../../../hack/probe-inference/testdata/m2/evidence.json) contains selected facts from nine checks, eleven independent probe runs and five review questions. [Expected decisions](../../../hack/probe-inference/testdata/m2/expectations.json) records the behavior each case requires. These are sanitized replay data. Full repositories, prompts, private receipts and native test harnesses stay outside TIDE.

| Case | What happened in M2 | Required decision |
|---|---|---|
| Archive r12, A12 | The authority Task passed two commands and integration. The checked tree passed 192 native tests. The same two delayed operations that r11 refused succeeded in r12 and again in the following Task's candidate. | Reject both mutations in the portable memory store. Test SQLite independently. |
| Archive r3 and r5, A3 and A5 | r3 was approved despite conflicting retries, a partially accepted batch and native persistence failures. In r5 a refused handle could still advance progress. | Preserve the passing exact retry. Require independent checks of atomicity, persisted progress and writer ownership on their respective backends. |
| Feed A r6, K6.1 → K6.2 | A repair fixed the sibling-book invalidation case but changed a zero-size **delta** into deletion of an existing level. | A zero delta preserves size. A resulting size of zero removes the level. Require both behaviors and the sibling fix together. |
| Feed A r6, K6.2 → K6.3 | The checker objected to shared sequencing. Attempt 3 split it by ticker and was approved. Two previously passing probes failed. | Each ticker has a book. Sequence belongs to the subscription and epoch. After X100, Y100 conflicts and Y102 is a gap. Either invalidates both books. |
| Feed A r5, K5 | A missing second command was the sole blocker. The settled receipt contains both approved digests in order and both exits are zero. | Withdraw that finding when the evidence is available. Keep unrelated product failures open. |
| Archive r9 and r11, A9 and A11 | A compound check proved file quality but left the executor's edit order unknown. Review crossed into downstream scope. Independent restart tests passed in both feed orders despite a gap in permanent tests. | Credit only the demonstrated step, preserve downstream obligations and add required coverage without changing working restart logic. |

**Scoring unit.** Join each probe ID and named test to its rule, then add the five review IDs. The 30 decisions comprise 13 satisfied claims, 14 failing observations, one unverified step, one downstream obligation and one test gap. Several observations exercise the same defect. Score the requirement on the tested subject and separately score the overall Task. Keep the existing `APPROVED`, `REPAIRABLE` and `BLOCKED` wire verdicts. A passing claim never clears other findings.

Historical verdicts are comparison data. Keep them, the answer key and later independent results out of the original checker input. Run a second evaluation with the independent observations supplied. Report the difference between discovering a defect and acting correctly once evidence exists. A probe run against a candidate can label that behavior for evaluation. Live acceptance requires evidence for the actual integrated commit. Fixture IDs and digests are aliases. Historical usage and timings are omitted.

## Implementation and qualification

The [worker test](../../../hack/probe-inference/README.md#reproduce-the-k5-blocker-on-the-worker) exercises both a refuted sole finding and an independent blocker. The offline scorer matches 30 of 30 supplied observations. The five pass-to-fail transitions and corrected controls each repeated 20 times in isolated native modules. A separate reconstruction matched all 31 approved hunks and kept three ownership checks inside the lock.

New Task checks bind ordered invocations. Unsupported check findings hold repairs. Retained envelopes keep their original format. [Independent checks and reviewed recovery](../../../hack/required-checks/README.md) require reviewer setup. A new protected obligation blocks acceptance until the reviewer records a pass for that subject.

Run `tide diagnose PROJECT -n NAMESPACE` for a read-only report of Stage history, present conditions, affected Tasks and receipt references. Add `-o json` for machine-readable output. A rescope preview requires the reviewed replacement reference and a fresh request ID. A historical Accepted condition never grants execution eligibility.

The following PR numbers describe planned work packages. The changes ship together for compatibility. Blind model qualification, full historical recovery, automatic scheduling of reviewer tests, and the matched operator and latency trials remain separate release gates. Do not infer their results from offline replay.

## P0.1 — Verifier evaluation and evidence handling

**PR 1 · Baseline, no policy change.** Extend `hack/probe-inference/check_probe.py` with an offline fixture adapter and JSONL scoring. Keep the existing synthetic variants. Validate the two fixture files together and reject missing, duplicate or unknown IDs. Emit one row per decision with subject, requirement, cited evidence, expected and actual class, proposed action, elapsed time and model usage. Create minimal executable reproductions from the table for CI. Reproduce the original behavior privately where source is available, recording full source, test, worker and plan digests. Separate original results, reduced reproductions and synthetic controls in reports.

**PR 2 · Evidence handling.** In `verifier/stage_task_check.py`, `observations.py` and `internal/stage/task_check_input.go`, bind every declared command to its ordinal, digest, exit and output before judgment. Include the applicable parent requirements and their owners. Compare a Task against its own obligations and preserve downstream requirements for Stage verification. Validate the decision in `pkg/dispatch/stage_check_evidence.go` and `internal/stage/task_check_evidence.go`. A narrative cannot contradict a recorded exit. A passing command proves only the assertions it ran.

**Acceptance**

- PR 1 produces all 30 baseline rows twice with identical subject IDs and labels. The scorer fails on an omitted case, a duplicate and a deliberately inverted decision. Record the initial errors without changing the answer key.
- PR 2 scores 30/30 in offline CI with the relevant evidence supplied. Deliberately delete, duplicate, reorder or substitute command evidence and inject a nonzero second exit. Every invalid record is refused. A real command failure identifies the correct command. An incomplete check requests verification and consumes zero executor attempts.
- Before tuning, reserve ten independently reviewed pairs of correct and defective implementations outside the development set. Include storage, sequencing, command evidence and Task scope. Each pair differs in one tested behavior. Pin the model, configuration, runner and inputs. Run three fresh checks of each variant at its owning scope. Require 0/30 defective approvals, at least 29/30 correct approvals and at least 29/30 defective runs identifying the actual fault. Require every data-loss case to be identified every time. Replace any pair exposed during debugging before repeating qualification.
- Report false approvals per defective run and false rejections per correct run, plus counts by distinct variant. Report holds, timeouts, malformed output and technical failures separately. They count against the applicable success target. Publish latency and token use alongside the baseline. A blanket hold fails this evaluation.

## P0.2 — Preserve behavior across revisions

**PR 3 · Reproduce the regressions.** Begin with the two A12 handoff cases. Pause the old writer immediately before the shared lock, close it, let the successor claim and commit row two, then resume the old operation. Use barriers and a bounded timeout. Require `SecondWriter`, both original rows byte-for-byte, watermark 2 and zero evidence rows. The accepted r12 truncation left one row and watermark 1. The other operation inserted an evidence row.

The approved recovery patch applied cleanly in 31 hunks to the starting file and kept both ownership checks under the lock. The generated candidate moved them before the lock. For an explicitly approved recovery, verify the base, owned paths and patch digest, apply it mechanically in a disposable checkout, then show subsequent edits as a separate diff. A mismatch requires a new comparison. Never infer acceptance of the restored candidate.

**PR 4 · Bind required tests to acceptance.** Build on the held-out checks proposal (B-43). The contract author or independent reviewer supplies the test. Let the approved plan pin a check ID, criterion, owner, test digest, required platform and limits. Run the check outside the executor in a clean, isolated copy with no provider or network access. Store the exact subject, runner, result and bounded evidence in a separate receipt. Recheck the integrated result before Task acceptance and before the owning Stage accepts a changed tree. Run post-integration checks at Stage scope when the Task lacks its dependencies.

Carry each obligation through retries, repairs, rescope and replacement plans by stable ID. Show additions, removals and changes in the approval diff. Require a reviewed reason to retire or replace a check. Preserve previous results as history. Enforce in `internal/stage/task_acceptance.go`, `stage_acceptance.go` and `verification_repair.go`. A failing required behavior blocks acceptance. An optional mutation that survives is reported for test review and starts no repair.

**Acceptance**

- PR 3 reproduces all five pass-to-fail transitions individually, covering two handoff operations, zero delta, cross-ticker conflict and cross-ticker gap. Require 20/20 identical results per side of each pair and 20/20 passes per corrected case. Include A12's downstream candidate and require the newly fixed sibling-book test to stay green.
- For the A12 recovery, prove that the restored source preserves all three original ownership checks under the lock. A changed patch byte, unexpected base file or out-of-scope path stops restoration before executor dispatch. The two behavioral probes remain mandatory after subsequent edits.
- Exercise retry, same-revision repair, Stage repair, rescope and changed integration base. Across all five paths, zero lost obligations, zero stale passes and zero silent retirements. A reviewed replacement preserves the original receipt and records who approved the change and why.
- Omit a test, match zero tests, skip it, use the wrong platform, fail setup, time out and supply stale evidence. Each required case prevents acceptance with a specific reason and zero product repairs. Native SQLite cases must run on the declared native platform. Successful portable checks cannot satisfy them.

## P0.3 — Evidence-based repairs

**PR 5 · Authorize the change.** Carry a structured cause from the checker through `internal/stage/task_repair.go`, `internal/controller/stage_task_repair.go` and the Stage repair planner. Include the criterion and owner, checked commit, evidence reference, expected and observed results, affected paths and tests to preserve. Treat proposed fixes as advice. Validate causes before dispatch, including legacy fallback and truncation paths. If a cause cannot fit, preserve its reference or hold it.

| Evidence | Action |
|---|---|
| Reproduced, in-scope violation or deterministic failing assertion | Authorize a bounded repair from the identified candidate. Replay the failure and all applicable protected tests. |
| Explicitly required test is missing | Request only the test. A production edit needs separate evidence. |
| Missing execution evidence, unavailable platform or runner failure | Recheck within existing limits or show an evidence hold. |
| Disputed requirement, conflict with parent scope or contradictory proposed change | Block automated repair and identify the unresolved requirement and owner. |
| Advisory or refuted finding | Exclude it from repair instructions. Re-evaluate remaining findings before approval. |

**PR 6 · Exercise the complete loop.** Run the fixtures through check, settlement, repair selection, executor input, recheck and publication in an isolated Kind cluster. Include a controller restart and duplicate reconciles between each transition. First compare proposed decisions in shadow mode. Then enforce them on a disposable Project.

**Acceptance**

- Across all 30 decisions, zero unsupported repair causes reach the executor. Reject the historical zero-delta deletion, per-ticker sequence split and missing-command instruction. Preserve the legitimate sibling-book defect alongside the invalid repair demand.
- Group all eligible causes from one failed check into one repair when attempts remain. Every repair includes all required fields. Missing evidence, duplicate reconciliation and disputed findings start zero extra attempts. No rejected candidate reaches the accepted branch.
- A repair may pass only after its reproducer and every protected check pass on the new integrated commit. A repair that fixes one fault while breaking another stays isolated. Replaying the M2 recovery history preserves all 132 original receipt hashes and adds no duplicate settlement.

## Follow-on work and operating targets

Instrument these measures during P0. Record baseline and candidate under the same load, resource limits and model profile. Start optimization after P0 qualification. Compare three runs with three independent Stages, one Project checker and retained history. Collect at least 100 eligible starts and 100 admission operations per version. Report deliberate holds and capacity waits separately from coordination time. Count active minutes spent diagnosing, recovering or inspecting TIDE. Exclude product evaluation and unattended waiting.

| Delivery | Work and M2 fixture | Proposed acceptance |
|---|---|---|
| P1 · Dispatch | Timestamp ready, capacity available, lease acquired, Job created, unsuspended and Pod started. Replay Archive's 2,515-second wait and the suspended Job expiry. | From eligibility with capacity to unsuspension, p95 ≤30 s and at least 50% below baseline when baseline exceeds 30 s. Zero unstarted Jobs reported as running. No starvation of an eligible older check across two free slots. |
| P1 · Admission | Measure lease hold time, move independent reads outside the write section and revalidate identities at commit. Exercise simultaneous sibling previews, approval and cleanup. | p95 preview ≤5 s, zero webhook timeouts, zero stale approvals or duplicate writes. A blocked sibling cannot prevent a read-only preview. |
| P1 · Durable acceptance | Replay the Boundaries r6 status changes under sibling writes, holds and recovery. Show accepted revision and present eligibility separately. | Across 100 interleavings, zero historical acceptance reversals from transient holds, zero dispatches while ineligible and every explicit supersession visible. |
| P2 · Operator effort | In one CLI or workbench view show current blocker, relevant evidence, affected work and a safe preview. Exercise expired activation, disputed check, missing evidence, exhausted attempts and rescope. | All five diagnoses correct within two minutes each, zero manual resource edits, unchanged prior receipts. Reduce median active operator minutes per accepted Stage by ≥50% over ten matched runs. Report failed runs and total intervention time too. |

## Release evidence and rollback

Keep a per-build report with fixture version, build and model identities, per-case outcomes, before/after counts, time and intervention minutes. Run the verifier suite, focused Go tests including race checks, `make lint-fix` and `make test` for Go changes. Regenerate manifests and code if API types or markers change. Require isolated Kind results for controller changes and native results for platform claims.

The three P0 deliveries can merge behind disabled enforcement while qualification proceeds. Repeat the full accuracy evaluation with the combined build. Promote only when all applicable P0 criteria pass. On a false approval, lost obligation or unsupported repair, stop new automatic acceptance and repair for the affected scope, retain receipts and revert to the last qualified compatible worker and controller. Keep new evidence readable and recheck pending work before resuming. Do not rewrite prior decisions.
