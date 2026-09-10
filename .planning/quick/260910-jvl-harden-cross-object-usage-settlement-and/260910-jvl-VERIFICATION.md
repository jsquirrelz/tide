---
id: 260910-jvl
status: partial
gate_decision: BLOCKED
production_gate: BLOCKED
---

# Verification scope

Only the F-66 rolling-window correction is verified at this checkpoint.
Cross-object settlement is still unimplemented; this is not an M0–M3 sign-off.

| Check | Result |
| --- | --- |
| Stale snapshot after another reset and seven-cent charge | RED erased the charge; GREEN preserves cost, tokens and new window. |
| Reset/charge interleaved between read and write | RED erased the charge; GREEN conflicts, re-reads and preserves it. |
| Write failed before commit / response lost after commit | RED changed caller state; GREEN leaves it unchanged and safely retries, retaining any subsequent new-window charge. |
| Same-name Project with replacement UID | RED changed replacement tally; GREEN rejects without modification. |
| Controller budget gate after reset failure | RED returned nil; GREEN returns the reset error without changing the gate input. |
| Existing reset cases / marker and unknown-cost retention | Passed. |
| `make lint-fix` | Exit 0, zero issues. |
| `make test` | Exit 0; complete Go unit/envtest tier, including budget and controller packages. |
| `git diff --check` | Passed. |
| Combined Kind/Cilium recovery after this code change | Not run; remains open. |

Initial post-fix comparisons failed because the fake client stamps object
metadata during setup and API serialization normalizes timestamp location.
The fixture now takes its before-snapshot after setup and uses Kubernetes
semantic equality. Focused and full checks were rerun after that correction.
The controller's pre-fix RED was rerun after correcting a test's type name;
compilation failure was not counted as behavioral evidence.

Raw logs are retained in private temporary storage. The new reset checks use
the fake Kubernetes client with injected write boundaries. The full required
tier also exercises controller/envtest cases; no new cluster recovery claim is
derived from these unit checks.
