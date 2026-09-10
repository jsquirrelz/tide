---
id: 260910-jvl
status: partial
gate_decision: BLOCKED
production_gate: BLOCKED
---

# Verification scope

F-66 and the three child-planner settlement paths are verified at this checkpoint.
Ten executor/verifier/reduce sites and the combined runtime proof remain open;
this is not an M0–M3 sign-off.

| Check | Result |
| --- | --- |
| Stale snapshot after another reset and seven-cent charge | RED erased the charge; GREEN preserves cost, tokens and new window. |
| Reset/charge interleaved between read and write | RED erased the charge; GREEN conflicts, re-reads and preserves it. |
| Write failed before commit / response lost after commit | RED changed caller state; GREEN leaves it unchanged and safely retries, retaining any subsequent new-window charge. |
| Same-name Project with replacement UID | RED changed replacement tally; GREEN rejects without modification. |
| Controller budget gate after reset failure | RED returned nil; GREEN returns the reset error without changing the gate input. |
| Existing reset cases / marker and unknown-cost retention | Passed. |
| Nine child-planner stale/uncertain-write cases | RED doubled a ten-cent dispatch at each level; GREEN charges once, clears pending state and acknowledges the source. |
| Six settlement write boundaries, before/after commit | All twelve interrupted-write cases recover once, including lost responses. |
| Stale source marker / stale Project tally after clear | Both rejected by conditional API writes. Stale Project return-state regression was RED before adding the final Project fence. |
| Concurrent duplicate/distinct completions | Passed with Go race detector; correct totals and no pending transaction after completion. |
| Spec changes, prior Plan attempts, deletion/recreation, cached absence, window reset | Passed; no replacement acknowledgement, duplicate charge or discarded pending record from cached absence. |
| Real Kubernetes API conditional source write / deleted-source recovery via Project reconcile | Passed in isolated envtest. |
| Existing Milestone/Phase/Plan rollup envtest cases | All three passed after waiting for fixture status-write versions. |
| `make lint-fix` | Exit 0, zero issues. |
| `make test` | Exit 0; complete Go unit/envtest tier, including budget and controller packages. |
| API generation / chart reproducibility | `make manifests generate` passed; the commit hook regenerated the Helm CRD, which was staged and passed the subsequent reproducibility check. Chart values did not change. |
| `git diff --check` | Passed. |
| Combined Kind/Cilium recovery after this code change | Not run; remains open. |

Initial post-fix comparisons failed because the fake client stamps object
metadata during setup and API serialization normalizes timestamp location.
The fixture now takes its before-snapshot after setup and uses Kubernetes
semantic equality. Focused and full checks were rerun after that correction.
The controller's pre-fix RED was rerun after correcting a test's type name;
compilation failure was not counted as behavioral evidence.

Child-planner verification initially exposed a too-broad incoming resource-version
guard: unrelated status bookkeeping caused 44 tests to return retry errors.
The final protocol checks incoming spec/dispatch identity and conditionally
validates the newly read API resource version. Changed-spec and earlier-attempt
regressions retain the important rejection behavior. The full required suite
was rerun after this change and passed.

The existing three-level fixture also read cached objects immediately after a
direct status patch, sometimes replacing the written version with an older one.
It now waits for that exact version before the first completion call. The new
stale-snapshot cases remain intentionally stale and assert both persisted tally
and source acknowledgement; the boundary was not weakened to accommodate the
fixture.

Raw logs are retained in private temporary storage. The new reset checks use
the fake Kubernetes client with injected write boundaries. The full required
tier also exercises controller/envtest cases; no new cluster recovery claim is
derived from these unit checks.
