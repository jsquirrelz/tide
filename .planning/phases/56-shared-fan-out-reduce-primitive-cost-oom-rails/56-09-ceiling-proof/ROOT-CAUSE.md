# 56-09 Ceiling-Load Proof — Run 1 Result + Root Cause

**Run:** 2026-07-23, fresh `tide-test` kind cluster, stub-subagent image, zero API spend.
**Ginkgo result:** 1 spec, FAILED at the final assertion (`tidepool_ceiling_test.go:244`). Run time 264s.

## What PASSED (the FAN-02 / SC4 substance — the reason this proof exists)

Every tidepool mechanic asserted before the final step passed on a real cluster:

1. group-a's 3 siblings materialized with sibling labels and dispatched (3 of 4 cap slots).
2. **group-b HELD** — `ConditionTidepoolWaveCapHeld=True` (3+2 > cap 4), with **zero Jobs** created for its siblings while held (the hold engaged, not just the end state).
3. Releasing group-a drove it terminal; **group-b's hold cleared** and it dispatched.
4. **Both quorum reduces converged `Succeeded` with ZERO reduce Jobs** (D-04 deterministic class).
5. Each group stamped exactly one quorum winner.
6. **NO OOM anywhere** — `grep OOMKilled|exit-137` across all pods = 0; manager restarts = 0. SC4's run-2b counter-evidence holds.

## What FAILED and WHY (root cause — a test-fixture realism gap, NOT a product bug)

Final assertion: `ceiling-plan` should reach `Status.Phase=Succeeded` once both reduces are terminal. It stayed empty (`""`) and timed out after 90s.

Manager-log forensics (exported to `/var/folders/.../kind-logs-tide-test/...`):
- The Plan reconciled 170× but never emitted a wave-integration or succession log.
- Plan succession (`plan_controller.go:2560` `BoundaryDetected` → `patchPlanSucceeded`) sits AFTER the per-wave integration gate loop (`plan_controller.go:2545` `reconcileWaveBoundary`).
- `reconcileWaveBoundary` RESPONSIBILITY B dispatches a **tide-push integration Job** to merge the winner sibling's `tide/wt-<uid>` branch into the run branch, then requeues (`handled=true`) until that Job succeeds — returning BEFORE the succession gate every reconcile.
- The stub-subagent **does** leave a real `tide/wt-<uid>` branch (`cmd/stub-subagent/main.go:145`), so there is a real branch to integrate.
- **The ceiling Project uses a fake, unreachable target repo:** `withTargetRepo("https://github.com/example/tidepool-ceiling.git")` (`tidepool_ceiling_test.go:100`). The integration push can never reach it, so the gate never completes and the Plan never reaches succession.

The working Plan-succession kind test (`medium_http_test.go`) avoids this by standing up a **real in-cluster git remote** (`git-http-server...svc.cluster.local/demo-remote.git` via the `tide-git-http-server` image + a demo-remote PVC + demo-init Job) so the integration push lands.

## Classification

Test-fixture realism gap. The tidepool primitive (cap rails + quorum reduce) works correctly and OOM-free. The final assertion overreaches the ceiling proof's stated scope (SC4 = cap-hold + no-OOM + quorum under load); parent-Plan succession *through real winner-only git integration* is FAN-01 / D-07 / D-14.2 — the **billable proof (56-10)**, which was staged WITH a real in-cluster remote.

## Fork for resolution

- **Option A — make the ceiling fixture realistic (zero-spend, stronger).** Add the in-cluster `tide-git-http-server` + demo-remote PVC + demo-init Job to the ceiling fixture (the exact pattern 56-10's fixture already authored), so the winner-only integration push lands and the Plan reaches Succeeded — proving the FULL path (cap + quorum + winner integration + succession) with zero API spend, de-risking the billable run.
- **Option B — narrow the ceiling assertion to its SC4 scope.** Drop the "Plan reaches Succeeded" assertion (which needs real git integration) and keep the cap-hold + quorum + no-OOM assertions (all passing); let the billable proof (56-10, real repo) prove winner-integration→Plan-succession.

Recommendation: **A** — prove the winner-only integration + Plan succession zero-spend before spending real money on 56-10, and kill the "wired but never ran" risk without relying solely on a billable run. 56-10's fixture already contains the reusable real-remote pattern.
