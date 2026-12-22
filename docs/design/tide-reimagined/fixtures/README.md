# Stage design fixtures (version 1)

These JSON documents are **simulated design projections**, not Kubernetes
manifests, recorded runs or dashboard endpoint responses. Do not apply them.
They make the proposed Stage contract's bounds and examples reviewable before
scaffolding the API. `uid` values are fixture identities, never assigned to real
objects. Source schema: [Stage contract](../stage-contract.md).

Run from repository root:

```sh
python3 docs/design/tide-reimagined/fixtures/check_fixtures.py
```

The standard-library checker compares each result with the fixture's expected
validity/rejection reason. Nonzero exit means a mismatch, malformed fixture or
empty inventory. The report includes actual Stage/Task/depth/fan-out counts.
It checks namespace/Project and parent UID references, containment, exclusive
child mode, explicit no-work, typed plan/accepted prerequisites, cross-graph dependency cycles, full
scope-to-leaf dependency edge counts, bounds and included policy expectations. It does not implement
webhooks, materialization, approval, accepted evidence, dispatch, settlement or
UI behavior. `observed` states and `notes` are scenario inputs, not assertions
that an execution happened.

| Fixtures | Purpose |
| --- | --- |
| tiny, nested, parallel | Direct Task ownership, depth four, independent branches and a join |
| gated, failed, rescoped | Reviewable revision/hold/failure/supersession scenarios; require runtime oracles |
| legacy | Historical: the removed fixed hierarchy with native kind/UID provenance ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)); no runtime reads it |
| no-work, reject-empty | Explicit no-work intent vs accidental empty decomposition; evidence is simulated |
| boundary-tasks, boundary-stages | 256 active Tasks and 64 active Stages within direct-child/depth bounds |
| reject-self, reject-cycle, reject-ancestor-completion | Impossible completion dependency shapes |
| reject-cross-project, reject-cross-namespace, reject-parent-uid | Ownership mismatch |
| reject-depth, reject-fanout, reject-mixed-children | Depth five, 17 children and mixed child kinds |

Typed prerequisites use real proposed reference keys (kind/name/UID/revision),
but the surrounding node inventory is a design projection. `planning-ancestor-plan`
accepts an ancestor's plan prerequisite; the corresponding accepted-outcome
fixture rejects the completion deadlock. `reject-cross-graph-cycle` requires
combined event-cycle analysis, even though planning and execution remain distinct.
`boundary-expanded-edges` accepts exactly 4096 expanded edges and
`reject-expanded-edges` rejects a single coarse dependency expanding to 16384.

The stage/task/declaration-limit negatives exercise inventory bounds.
`reject-concurrent-root-batches` puts two individually bounded pending root batches
in the same projected inventory: their union exceeds fan-out. This demonstrates
the required serialized admission decision, **not actual concurrent controller
safety**. API/controller fault tests still must prove the transaction. The
checker does not perform network, CRD, artifact-byte, approval or execution checks.
Runtime cases are mapped in [acceptance verification](../acceptance-verification.md).
