---
id: 260912-kzu
status: complete
production_gate: BLOCKED
---

# Memory M2 — handoff and recall — complete; production BLOCKED

The independent scoped project-memory service from docs/mcp-memory-design.md
is implemented and runtime-qualified: a single-writer private file backend
with atomic generation manifests, tombstones and torn-publish recovery;
five scoped operations (search/get/propose/ingest/forget) behind a dedicated
credential audience with recall/ingest/operator roles; deterministic
marker-gated handoff ingest at verified Task completion; and executor-only
bounded recall tools with provenance rendering and a prompt budget.
Project.spec.memory (mode/recall/maxPromptTokens) is an accepted API field;
memory never gates the gateway or completion, required recall fails closed,
optional recall degrades visibly, and the chart remains untouched (the
service deploys as a qualification fixture; chart integration is a separate
reviewed change).

The `--memory` combined lap passed all 31 records (evidence hashes and the
full gate mapping in [verification](260912-kzu-VERIFICATION.md)): exact
accepted-generation recovery across service kills, ingest deduplication and
conflict rejection, poisoning/foreign-scope/wrong-key denials, expiration
after index rebuild, preconditioned deletion that blocks resurrection,
tamper fail-closed behavior with scope-isolated availability, and no
duplicate ingest across a manager restart. Two integration defects the lap
itself exposed were root-fixed RED-first (`00f0fed6`, `2aea16c1`).

Key commits: `aa45b298`, `2593a383`, `14cf8974`, `5ac56fd3`, `00f0fed6`,
`2aea16c1`. Remaining beyond this task: M3 representative workload and
live-inference evidence, representative controller load, deployment gates.
No paid calls or cloud/account operations were used.
