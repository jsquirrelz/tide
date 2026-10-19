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
status: in-progress
duration: ongoing
completed: 2026-10-19
---

# Approved CPU runtime diagnostic

Source corrections `550e603f5b591061f1f5844aead4e8a9352cb602`,
`4af85fc7` and `5ae8f50d`; registry integration `b6b5df7c`.

Task1 completed current identity/capacity/pin/webhook and protected-state preflight.
The user explicitly approved two fresh serial<=2400s windows, shared-nodeCPU2→4→2,
unchanged3GiB/no restart/verified rollback. No redundant approval is required.

Task2 original command actually exited1 after317.007s with setup FAIL, zero admitted
Projects and zero observers. Generated operator registry included digest; manager
canonical parser rejected it. Independent rollback verified exact2CPU/3GiB and
unchanged node/container/StartedAt. A narrow correction was RED then GREEN; full76
cases passed with existing built audit. Initial76-case run with1skip remains.

The bounded unadmitted-setup continuation repaired only that field under UID/RV
checks and completed readiness. It admitted baseline Project once, then collector
Git exited128 before root/repository existed. This original result remains FAIL.
The pending-root/intent check now precedes Git: meaningful two-subcase RED and
77-case full GREEN. A comprehensive resource audit identified the missing canonical
zero-verb tide-subagent/tide-push identities; neither gets a Role/RoleBinding.
Both unchanged busybox helper aliases are already resident at the same digest.
Resource regression RED and full78-case GREEN/zero skips pass. Native application
Go/images, budgets, pools and workload clocks remain unchanged.

Read-only observation resumed on the SAME Project UID and original conservative
deadline: prior repair-ready monotonic finishedAt+2400, earlier than actual original
admission-clock start. Baseline is never readmitted. Five recipe controls verify
no baseline admission, no deadline renewal, expired/late/unsettled aborts, strict
FAIL preservation and rollback. Six earlier continuation controls preserve UID/RV
fences and prevent duplicate field repair. Current observer is RUNNING; every
native audit remains strict, and comparison requires authenticated terminal quiet.
Continuous observation is not claimed, and end-to-end CPU-only causality is
confounded by setup corrections/gap. Original strict result remains FAIL.

Task3 exact SUMMARY copies were rescued before SDK cleanup. Initial SDK refused
base_mismatch: root created branch at PLAN instead of manifestbase. Only the tested
two-file correction was replayed onto unchanged originalbase; allnine packagebytes
match. SDK then merged/removed only owned worktree/branch, pending[]. Original
manifest and both original SUMMARY hashes remain in the receipt. Root preserves
unrelated dirty files/modes and three unrelated heads. Earlier originalAA70linter
loss remains unrecovered; compatibleCF399functionalcopy is current baseline.

Actual source, processes, authorization, deadlines, receipts, credential-free
continuation recipes and unwaived limits are durable in
`docs/design/tide-reimagined/evidence/stage-approved-cpu-comparison-20261019.json`.
Full A01–A19/different-depth/browser/session/streams/coding and required source/race/
normal gates remain open. No completed acceptance ID or full-goal claim is made.
Terminal review, independent rollback and final preservation checks remain pending.

## Self-Check

PASS for recorded source corrections and truthful interim delivery. Runtime
observation and final verification remain outstanding; this is an interim record.
