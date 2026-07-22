---
title: protectedPaths rails — approval-park when a diff touches high-risk paths
trigger_condition: The first time an executor touches a chart/CI/release surface unsupervised and the operator wishes it had parked, OR when planning Oversight arc v2, OR before the first all-auto-gates unattended run
planted_date: 2026-07-22
---

# protectedPaths rails — approval-park on high-risk path globs

Project-spec list of path globs (e.g. `charts/**`, `.github/**`, release scripts) that,
when an executor task's diff touches them, forces that task's verdict to park for human
approval **regardless of gate profile**. The five-loop note's `protectedPaths` /
`highRiskChanges` idea ([five-loop-model.md](../notes/five-loop-model.md)) made concrete
as a dispatch-layer rail.

Considered for the v1.0.10 Oversight command-surface arc
([oversight-command-surface-design.md](../notes/oversight-command-surface-design.md)) and
deliberately deferred — v1 is exactly cull/rescope/budget/approve. This is a *rail*
(standing policy the human sets once), not a *verb* (a moment-of-decision action), which
is why it didn't fit the verb arc.

Design sketch when it lands: evaluated at verdict-processing time against the task's diff
file list; a match downgrades auto-approve to park, with the matched globs surfaced as the
park's reason. Honors the Oversight thesis — the human sets the dial (the glob list),
machinery only enforces it.
