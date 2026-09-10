---
id: 260910-gsp
status: passed
scope: cold recovery and HTTP/2 component qualification
production_gate: BLOCKED
date: 2026-09-10
---

# Verification

| Required outcome | Evidence | Result |
| --- | --- | --- |
| Controlled rollback | Spent=2 before fence; all forwarding Pods absent; original registration recreated with spent=0 | PASS for logical rollback |
| Old registrar fenced | Direct Create Unauthorized while closed, after account recreation/rebinding and after reopening | PASS |
| Old signing/client authority rejected | Unexpired old JWT denies at two gateways and independent adapter; old same-URI client certificate denies; fresh credentials and calls pass | PASS for cold replacement |
| Old connection cannot forward | Previously authenticated h2 connection fails after deletion; independent capture has zero old-connection forwards | PASS |
| Real restart evidence | Both policy Pod UIDs change; exhaustion retained and remaining capacity succeeds | PASS; replaces historical F-58 claims |
| Actual policy path ready | Non-debiting adapter-denial probe precedes raw assertions at startup and after replacement | PASS |
| HTTP/2 processing bounds | 16/32 reach processing on one connection; 32/128 across four connections/two replicas; remainder receive overload 503 | PASS for fixed fixture |
| Accounting and retries | 24 forwards=24 debits; 12 completions+12 timed-out forwards; unique attempts forward once; exactly 36 approved total calls | PASS |
| Bytes/deadline/error | Input 413/no forward, output 502, five-second timeout, one upstream 503 attempt, following positive control | PASS |
| Bounded workload observation | Four stable Pod UIDs, zero restarts, 33 memory samples below limits; slow-operation peak=10 | PASS within stated measurement limits |
| Independent collector | Scheduled Job deletes old sentinel only, preserves recent/existing state | PASS |
| Regression and required checks | Go lint/full required unit tier, nine configuration/eight evidence groups, acceptance tooling, syntax/CI wiring, chart reproducibility | PASS |
| Ownership/privacy | All owned clusters removed; no cloud/paid calls; private captures outside Git; user directory untouched | PASS |

Final run: 47 passed records, one intentional false production-enablement record.
See the [summary](260910-gsp-SUMMARY.md) for image/evidence identity and diagnostic
iterations. The report does not establish a physical etcd restore, automatic
fencing, hot/overlapping trust rotation, remote cancellation, representative
controller capacity, multi-node HA or a combined manager/Job/Cilium/third-party
path. M0–M3 and production remain BLOCKED; memory is independently unimplemented.
