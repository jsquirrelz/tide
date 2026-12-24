---
id: 260912-kzu
status: complete
gate_decision: BLOCKED
production_gate: BLOCKED
---

# Memory M2 verification — 2026-09-12

## Implementation evidence

- `aa45b298` service core: single-writer file backend (immutable records,
  atomic generation manifests, tombstones, torn-publish fallback to the last
  complete generation), five scoped operations over authenticated HTTPS with
  the dedicated `tide-memory` audience and recall/ingest/operator roles.
  Behavior tests: stamping, scope-keyed dedup, idempotent/conflicting
  ingest, scope isolation, accepted-over-proposed ranking, expiry at the
  boundary, torn-publish recovery, forget surviving rebuild and blocking
  resurrection, generation preconditions, quota/size bounds, role
  separation, claims-only scoping, poisoned-proposal rejection.
- `2593a383` handoff and recall: Project.spec.memory accepted through the
  generation targets; executor-only scoped recall credential/destination
  (required recall refuses an unconfigured installation; optional degrades
  visibly); marker-gated bounded ingest Job (`tide-memory -ingest`)
  delivering the deterministic handoff; runtime memory_search/get/propose
  with provenance rendering, untrusted-content banner and the prompt
  budget. Full Go tier 45 packages ok; 565 Python tests; lint zero; charts
  reproducible.
- `14cf8974` pod-selectable ingest labels, bounded trusted TTL narrowing
  (part of the replay-conflict digest), operator retention override.

## Runtime qualification — runner `5ac56fd3`+fixes / `--memory`

Lap 3 passed all 31 records and exited 0 on a fresh owned Kind/Cilium
cluster. Evidence `tide-mcp-combined-iavqo15u`, report SHA256
`264c7d7d2311cf0f4f2cee3e7cdfe3d32ad291c3bc9da0cfe1307b2219c833dc`, log
`/tmp/tide-m2-memory-lap3.log`; saved sources match the commit and
owned-cluster absence was independently confirmed. Images: manager with
`00f0fed6`, runtime `211a9183…` (fresh archive
`bf99cc4e…` re-exported), memory service `83d0184a…`.

Observed live on the shipped path: the real executor searched memory, read
the approved MCP tool, proposed an observation and committed the verified
result; the marker-gated ingest Job delivered the deterministic handoff
(accepted, provenance naming the verified attempt) while the observation
stayed proposed. Replaying the product's exact receipt was a no-op at
generation 2 and a conflicting replay returned 409. Deleting the service
pod recovered the exact record set and generation. A 90-second TTL sentinel
expired and stayed hidden after the rebuild. Self-accepted and
foreign-evidence proposals returned 400; a credential signed by the wrong
key returned 401; a foreign scope saw zero records. Operator forget
required the current generation (412 on stale), removed the observation,
survived another rebuild and blocked re-ingest of the deleted content
(409). Overwriting a record file on the PVC was never served — the scope
failed closed while a foreign scope stayed functional. A manager restart
spawned no duplicate ingest (durable marker, exactly one Job).

## Lap history (product defects found by the lap, root-fixed RED-first)

- Lap 1: the combined dispatch looped on "MCP credentials must originate at
  admission" — prepareMemory reused mcpEnvelope, whose origin guard rejects
  the credential prepareMCP had just attached; memory/MCP composition was
  untested. Fixed with its own container lookup and origin guard plus a
  composition regression (`00f0fed6`).
- Lap 2: the executor failed on a missing `verifier.memory_client` module —
  the runtime image's deliberate per-file COPY list needs every new module
  (`2aea16c1`).

M2 is qualified. M3 workload/live-inference evidence, representative load
and the deployment gates remain. Production remains BLOCKED.
