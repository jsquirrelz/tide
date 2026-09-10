---
id: 260910-gsp
status: completed
mode: quick-validate-inline
production_gate: BLOCKED
date: 2026-09-10
---

# Cold recovery, trust replacement and HTTP/2 qualification

The authorized component slice is complete. A fresh owned Kind run passed 47
checks and retained a separate false production-enablement record. The trusted
fixture coordinator models a logical ledger rollback with forwarding stopped;
it does not implement automatic fencing or perform a physical etcd restore.

## Commits

- `18454ee5` — GSD plan and inline validation.
- `c4abfa27` — actual recovery/trust/resource drill, harness corrections, existing
  CI regressions and public qualification/recovery guidance.

## Delivered and observed

- Explicit policy Deployment restarts require changed Pod UIDs. Both replacements
  preserved exhaustion; remaining capacity succeeded. Historical 22/27-record
  restart claims are corrected rather than retained as evidence (F-58).
- Startup and replacement require the actual adapter's non-debiting invalid-
  argument denial through each gateway. Authenticated discovery alone bypasses
  the tools/call processor (F-59).
- An unspent registration was captured, spent twice and recreated with its old
  immutable spec and zero spent state while all gateway/policy Pods were absent.
  Old registrar credentials received Unauthorized before and after recreation/
  rebinding of the account name. New registration used the production Go issuer
  and fresh dispatch IDs.
- RSA signing material and anonymous CA/client trust were replaced with all
  consumers stopped. The old JWT remained unexpired and denied at both gateways
  and the independent adapter. The old same-URI client certificate denied while
  fresh identity passed. The restored old entry stayed unspent after replay.
- A held HTTP/2 connection became unusable across Pod deletion; the client
  reported PING in CLOSED state after shutdown. Independent final upstream
  capture proved that no old-connection attempt forwarded.
- TLS ALPN required h2. A 32-stream single-connection burst produced 16 processing
  responses and 16 overload 503s. Four simultaneous connections, two per gateway,
  produced 32 processing responses and 96 overload 503s among 128 attempts.
- Unique attempt keys reconciled 24 slow forwards to 24 durable debits: 12
  successful responses and 12 timeouts after forwarding, no repeated forwards.
  The complete capture contained exactly 36 approved calls. Client success is
  not the attempted-call counter (F-60).
- Input overflow returned 413 without forwarding, output overflow 502, the
  seven-second upstream operation hit the five-second gateway deadline, and
  upstream 503 was not retried. A subsequent positive call succeeded.
- All four gateway/policy Pod UIDs stayed stable with zero restarts under load.
  Thirty-three kubelet samples had working-set peaks totaling 43.22 MiB, each
  below its 256 MiB configured limit. This is sampled component memory, not a
  hard RSS high-watermark or representative controller capacity result.
- The real scheduled collector deleted only the old sentinel, retained the
  grace-period sentinel and preserved every existing grant spec/status.

## Verification and private evidence

Passed: required `make lint-fix` (zero issues), complete `make test` unit tier
including envtest, nine configuration and eight evidence regression groups,
three acceptance-tool tests, Python AST parsing, existing CI wiring, chart
reproducibility, relative links/anchors, privacy and diff checks. The implementation
commit hook passed. No verifier application source/dependency changed; the
earlier 550 Python application tests were not rerun or claimed as fresh evidence.

Final private evidence basename: `tide-mcp-production-4g63jb2l`. It contains the
report, exact per-attempt results, captured requests, resource ledger and kubelet
samples, image identities and disposable credentials. Nothing from that private
directory is committed. Gateway, Kind, policy image and profile pins are
unchanged from the prior qualification. The derived test-only client image ID is
`sha256:87bdba524bac055d8f556e5c6db4a739b865fc82d273d7cbb8df142d54fb2e2c`;
its HTTP/2 dependencies are explicitly version-pinned in Dockerfile.resources.

Five diagnostic runs preceded the final passing run: the Deployment selector
defect, an inconclusive kubectl discovery/validation credential check (changed to
direct resource Create with retained diagnostics), post-restart connection
refusal, the held client's HTTP/2 shutdown exception, and incorrect success/
forward accounting. The latter observed 25 slow forwards but 14 completions.
These are not additional complete qualification passes. All six owned clusters
were removed. Other clusters and `.playwright-mcp/` were untouched. No paid
inference, cloud/account operations or public MCP upstream calls occurred.

## Remaining gates

Production remains BLOCKED. Next combine the real manager, executor Job, gateway,
policy/ledger and approved third-party server under Cilium with deterministic
inference. Include stale-manager fencing, registration/Job retries, trust
replacement, raw/proxy bypass denials and representative controller load.
Physical etcd restore, external recovery automation, clock-skew monitoring,
multi-node availability, production replica/resource enforcement and performance
targets remain open. The hot-grant burst produced conservative denials/timeouts;
no exact bottleneck or production capacity is inferred. Independent memory M2
follows, then M3 workload/live inference gates with required authorization.

See [qualification](../../../docs/mcp-qualification.md),
[recovery contract](../../../docs/mcp-recovery.md), and
[findings](../../../docs/development-findings.md).
