---
id: 260910-gsp
status: completed
mode: quick-validate-inline
production_gate: BLOCKED
---

# Qualify MCP recovery fencing, trust rotation and resource bounds

Continue from `9935db5f` using the checked anonymous profile. Execute inline
under the GSD Codex adapter. No cloud/account access, paid inference, private
deployment references, default installation enablement or chart values edits.
Leave `.playwright-mcp/` untouched. Serialize commits with generation/tests.

## Task 1 — Exercise explicit recovery and cold trust replacement

Extend the owned Kind component harness with a bounded recovery drill. Capture an
unspent registration, exhaust it, close both gateway/policy paths and revoke the
registrar principal, then recreate the older ledger object while forwarding is
closed. This deliberately models restored spent capacity; it is not an etcd
backup/restore or automatic rollback detector. Replace signing and gateway-client
trust while processes are stopped; restart every consumer. Prove the old
registrar credential, old JWT (at gateway and independent adapter), and old
same-URI client certificate cannot regain authority, while fresh registration
and calls work. Check original JWTs are still unexpired so expiry cannot create
a false positive. Document the required external operational fence and limits.

Files: `hack/probe-mcp-enforcement/{production.py,production_client.py,register/main.go}`
and small scoped helpers as needed; `config/mcp/qualification/` only if reviewed
contract changes are required.

## Task 2 — Measure resource boundaries over HTTP/2

Use real TLS ALPN HTTP/2 multiplexing through both gateway/policy paths; reject
protocol fallback. Exercise same-connection and aggregate bursts, message/output
caps and deadline behavior, with captured upstream counts and peak concurrency.
Collect process/cgroup memory and restart evidence under bounded synthetic load.
Keep finite grant admission distinct from frontend slots and remote lifetime.
Report representative controller load as still open if no actual manager runs;
the combined manager/Job/Cilium qualification follows this component slice.
Add meaningful regression tests for harness failure propagation and evidence
assertions. Reuse the existing CI job rather than adding overlapping workflows.

## Task 3 — Verify and record evidence and limitations

Run relevant offline harness/configuration checks, required Go lint/full tests
after the registration helper changes, and chart reproducibility. Run the full
extended component probe in a fresh owned Kind cluster with a dedicated
kubeconfig, retaining earlier admission/collector checks. Remove only the owned
cluster. Record confirmed defects separately from hypotheses in development
findings and refresh qualification/deployment guidance. Commit tasks atomically
and complete SUMMARY/VERIFICATION/STATE without changing historical milestones.

## Inline plan validation

PASS: the three tasks map to the requested next prerequisite, use existing
production issuer/adapter/ledger and checked inputs, and have observable positive
and negative controls. A logical state rollback and cold replacement can qualify
this narrower operational procedure, but do not establish disaster-recovery
automation, overlapping rotation, multi-node availability or production capacity.
Combined M0–M1, independent memory M2 and workload/live inference M3 stay open.

## Completion

All three scoped tasks completed in `c4abfa27`. Actual testing found and corrected
F-58/F-59/F-60; the final 47-check run passed. See the
[summary](260910-gsp-SUMMARY.md) and [verification](260910-gsp-VERIFICATION.md).
Physical recovery, combined qualification, representative controller load and
M0–M3 remain open; production is BLOCKED.
