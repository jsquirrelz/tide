---
id: 260910-fr2
status: completed
mode: quick-validate-inline
production_gate: BLOCKED
date: 2026-09-10
---

# Checked MCP configuration and lifecycle qualification

Correction from quick 260910-gsp: the 27-record run below did not prove policy
process replacement. Its Deployment label selector matched no objects (F-58).
Repeated exhaustion still denied; restart evidence is superseded by explicit
Deployment operations with changed Pod UIDs in the recovery follow-up.

The authorized prerequisite is complete. Current findings and MCP/inference
references now distinguish implemented components, historical failed candidates
and remaining combined qualification. The same checked anonymous gateway and
policy/collector profile drives the owned Kind runner; it is not an enabled
installation or a validator for arbitrary production deployment values.

## Commits

- `bdb95792` — GSD plan and bounded qualification scope.
- `440845f5` — reconcile findings, architecture/registration claims and references.
- `7d3ef131` — pin reusable configuration; qualify readiness and scheduled cleanup;
  add existing-CI mutation checks and record remaining limits.

## Delivered

- Exact byte pins and rendering checks reject extra fields/routes/processors,
  malformed/duplicate JSON and drift. Only explicit policy targets and local
  image tags vary. Independent safety assertions cover JWT/time/scope, final
  request-only authenticated ExtMCP, full upstream header replacement, retries,
  deadlines, bytes, replica allocation and collector lifecycle.
- Two policy paths share one real Kubernetes ledger; two gateway Pods have 16
  configured request slots each. `Recreate` avoids rollout surge and accepts
  update downtime. No autoscaler or production capacity guarantee was added.
- Separate collector service account/CronJob has finite scheduling/run deadlines,
  no retries, bounded history/TTL and CPU/memory limits. It mounts no signing or
  TLS Secret. The fixture waits for quota hard/used status and authenticated
  discovery before raw admission assertions; assertions are not retried.
- The approved profile contains only `/mcp`. Historical stripped-bearer runtime
  evidence is retained; offline mutations now reject that diagnostic config,
  and the actual run still rejects a caller without authentication. A removed
  route's 404 is not counted as bearer-isolation evidence.

## Verification

A fresh isolated Kind run using the normal policy image passed **27 checks**;
production-enablement is a separate intentional false record. Exactly two of 32
concurrent raw requests were admitted across the two gateway/policy paths.
Restart exhaustion, remaining capacity, revocation, outage, mTLS identity and
exactly four expected upstream calls/isolated headers all passed.

The actual scheduled collector reported one deletion. It removed an entry twenty
minutes past expiry, retained an entry five minutes past expiry, and left all
existing grant specs/statuses unchanged. The runner removed its owned cluster.

Nine offline configuration test groups (with dangerous mutation subcases), the
three existing acceptance-tool tests, Python syntax/CI wiring, Markdown relative
links/anchors, changed-file privacy and `make verify-chart-reproducible` passed.
The implementation commit's chart hook also passed. No Go or verifier application
implementation changed; the previous full Go/550 Python results were not rerun
or relabeled as new evidence. No generated chart drift or values change occurred.

Private runtime evidence basename: `tide-mcp-production-_3dv7gg_`. Logs:
`tide-fr2-production.log`, `tide-fr2-charts.log`, `tide-fr2-commit.log`.
The policy image identity is
`sha256:89d4c2a3808b87c758d5affd5d3a31894d9a0c9bba7e189f75c61f769087541e`;
agentgateway and Kind use the existing digest pins. Captures, disposable
credentials and deployment values remain outside Git.

## Findings and next work

F-13/F-15/F-25/F-30/F-31 and related claims now reflect implementation plus
component evidence. F-24/F-42/F-43/F-55/F-56 have checked fixture mitigations;
F-34/F-54 include actual readiness/collector evidence. F-57 records configuration
footguns: desired replicas omit rollout surge, and CronJob `Forbid` does not
serialize manual Jobs. Their fixture controls do not prove aggregate overload or
HA behavior; no such exploit or failure is claimed.

Next qualify recovery fencing and signing/gateway-client trust rotation,
HTTP/2/aggregate resource ceilings and representative controller load, then the
combined manager → executor Job → gateway → approved third-party route under
Cilium. Use deterministic inference and preserve sandbox/Git/evidence boundaries.
Independent memory M2 and workload/live inference M3 follow. Production remains
BLOCKED. No cloud/account operations or paid calls occurred. User-owned
`.playwright-mcp/` was untouched. GSD validation and execution ran inline.
