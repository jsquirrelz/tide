---
phase: quick
plan: 261019-ovw
subsystem: qualification
tags: [runtime, cpu, native-audit]
requires: []
provides:
  - Actual failed setup and collector evidence with preserved original clocks
  - Corrected operator registry, pending native startup and zero-verb Job identities
affects: [qualification]
tech-stack:
  added: []
  patterns:
    - Original failures remain immutable during bounded diagnostic continuation
key-files:
  created:
    - docs/design/tide-reimagined/evidence/stage-approved-cpu-comparison-20261019.json
  modified:
    - scripts/stage-cpu-comparison/run.py
    - scripts/stage-cpu-comparison/test_runtime.py
    - docs/design/tide-reimagined/current-acceptance.md
    - docs/design/tide-reimagined/adoption-record.md
    - docs/design/tide-reimagined/development-qualification.md
    - .planning/STATE.md
key-decisions:
  - Keep original setup and collector FAIL; no repeated baseline admission or clock reset
requirements-completed: []
status: incomplete
duration: 99min
completed: 2026-10-19
---

# Approved CPU runtime diagnostic

Source corrections 550e603f5b591061f1f5844aead4e8a9352cb602, 4af85fc7,
5ae8f50d and collector lifecycle 39c7d34ab539d50ad3520e31c702f11b530e5270 use normal hooks.

Task1 authenticated exact node/container/StartedAt/2CPU/3GiB, capacity, seven
resident pins, webhook exclusions and protected files/three unrelated heads.
Explicit approval covers two serial<=2400s windows and shared-node2→4→2CPU,
unchanged3GiB/no restart/verified rollback. No redundant approval was requested.

Task2 original command exited1 after317.007s: setup FAIL, zero Projects/windows.
Canonical manager parser rejected a computed registry digest. Tested narrow repair
changed that field under UID/RV fences; bounded continuation admitted one baseline
Project, then exited1 after29.362s when Git preceded initialization. Registry
RED/GREEN76 tests, pending-root RED/GREEN77 and missing zero-verb Job identities
RED/GREEN78 tests remain recorded. Both helper aliases were already resident;
no image build/pull/import or application Go change occurred.

Observation resumed on the SAME Project UID and conservative original repair-ready
+2400 deadline, with a recorded gap. Observer actually exited1 after1799.608s when
refs changed across export44. Last complete audit43 failed authority/history/
finance/temporal; incomplete44 remains forensic evidence. Strict baseline FAIL is
immutable. Separate1800s read-only settlement history and any late native capture
are outside that window. The4CPU comparison was not admitted because canonical stopped/settled baseline work was not verified. No baseline was readmitted.
The final late audit also failed all four domains and terminal disposition, with
four planner roles, two executor roles, one check role and no Stage outcomes.

Independent executor Pod intervals were sequential. Selected actual logs show
shared Project admission lease contention. One resource sample reports API server
about0.773core, other retained managers0.728core, baseline namespace0.059core.
Memory is near3GiB with measured stalls and zero recorded OOM kills. These are
scoped observations, not sole-cause or CPU-only improvement proof.

Collector fixes address observed host metadata growth, normal ref changes and a
separately reproduced closing-time failure. Exact durable CAS/member verification
precedes retirement of duplicate working bytes; all original raw phases/API/ref/
audit receipts remain. Transient samples confer no acceptance or renewed deadline.
Closing receipts precede exhaustion truthfully; callers spend the original budget.
Meaningful REDs, malformed/missing/cancelled negatives, exact3archive reconstruction
and ordinary native CLI replay are retained. Final84 tests actually pass, zero
skips. An intermediate84-case run failed one obsolete timing assertion and remains
recorded. These fixes were not loaded by the original baseline observer. Synthetic
qualification does not pass live gates; business clocks/budgets remain unchanged.

Task3 rescued both exact executor SUMMARY copies and immutable ownership manifest.
Initial SDK refused base_mismatch after root created the branch at PLAN instead
of manifestbase. Only tested correction replayed onto originalbase; all nine
package bytes matched, then SDK merged/removed only owned resources, pending[].
Final protected paths/three unrelated heads match current baseline. EarlierAA70
linter loss remains unrecovered; functionalCF399 is the disclosed current copy.
Independent final node verification retains exact identity/StartedAt/2CPU/3GiB.
Normal delivery hooks and actual SDK schema/structure/summary checks are retained.

Actual processes, hashes, recipes, native verdicts and limits are durable in
`docs/design/tide-reimagined/evidence/stage-approved-cpu-comparison-20261019.json`.
Full A01–A19/different-depth/browser/session/streams/coding and unwaived source/race/
normal gates remain outstanding. No acceptance ID or full goal is complete.
Next work is shared-node/admission-path latency diagnosis from retained evidence;
no new workload is silently added.

## Self-Check

PASS for scoped source, evidence delivery, ownership and preservation checks.
Original runtime verdicts and outstanding acceptance work are recorded above.
