# Combined manager/MCP qualification

Status: local combined path passed; remaining qualification in progress;
**production remains BLOCKED**. This runner
exercises the shipped manager, reporter, LangGraph runtime, credential sidecar,
agentgateway and policy adapter in one owned Cilium/Kind cluster. It uses local
deterministic HTTPS inference and two anonymous TLS MCP fixtures. It does not
call a model provider, access a cloud account or create cloud resources.

Run from the repository root with Docker, Kind, Helm, kubectl and the existing
locked Python environment used by the component qualification:

```sh
docker build -t tide-mcp-combined-manager:local -f Dockerfile .
docker build -t tide-mcp-qualified-client:local -f cmd/tide-langgraph-verifier/Dockerfile .
docker build -t tide-mcp-combined-credproxy:local -f images/credproxy/Dockerfile .
docker build -t tide-mcp-combined-reporter:local -f images/tide-reporter/Dockerfile .
docker build -t tide-mcp-policy:local -f images/mcp-policy/Dockerfile .
docker build -t tide-mcp-spike-egress:local -f images/tide-egress-proxy/Dockerfile .
python3 -m unittest discover -s hack/probe-mcp-combined -p 'test_*.py'
cmd/tide-langgraph-verifier/.venv/bin/python hack/probe-mcp-combined/run.py
```

Add `--receipt-recovery` to qualify settled manager restart and source-lifetime
receipt retention. This mode requires six original planner/executor/verifier
Jobs and their exact controlling Pod receipt bytes, six fixture cents and eighty
tokens, a changed Ready manager Pod UID, and unchanged evidence beyond the former
600-second TTL. It adds up to eleven minutes. It does not qualify interruption
during settlement, legacy TTL migration, or panel/reduce runtime recovery.

`--settlement-recovery` installs an owned admission fault that rejects a new
executor acknowledgement while permitting the pre-charge source check. The
runner requires a real charged Project pending record and an unacknowledged
Running Task, stops the manager, removes the fault, and restarts. It checks
recovered acknowledgement, exact final usage and original dispatch identities,
then performs another settled restart. It does not synthesize pending usage or
completion receipts. Combine both flags to include the historical TTL wait.

`--missing-executor-receipt` is a separate expected-failure run. An owned
Project-status admission fault allows the four planner charges and holds the
executor charge. After its real Job completes, the runner stops the manager,
removes only the original executor Pod, adds a legacy Job TTL and changes the
manager endpoint reserve. Recovery must migrate the TTL, acknowledge unknown
usage from the original Job estimate/profile, fail the unavailable outcome
without a verifier dispatch, and retain identical accounting after another
restart. Independent Git/MCP checks still prove the executor performed its work.

`--panel-recovery` qualifies a three-seat quorum panel. After all real seats
approve, a Pod-list RBAC denial must cause retry without charge or outcome
advancement. After access is restored, changed manager defaults and an unlabelled
duplicate Pod must preserve the original pinned cohort and block collection.
Removing one original receipt must retain the other seats' known usage, estimate
only the missing seat, and fail the unavailable outcome despite quorum. Another
manager restart checks that the aggregate is not charged again.

The runner generates a unique cluster name and private kubeconfig. It captures
source, image identities, manifests, request bodies, logs and receipts outside
the repository with restrictive permissions. Those files contain disposable
credentials and must remain private. It cleans up only its owned cluster on
normal exit, exceptions and handled interrupts; SIGKILL cannot run cleanup.
Do not edit the runner during a qualification run. Inspect its saved source
alongside diagnostic tracebacks if an earlier run overlapped source edits.

The input Git repository is seeded locally and its existing `main` branch is
declared in Project status. Clone, import and remote push are outside this
fixture. The fixture does not manufacture dispatch envelopes, MCP grants,
planner output files or Task completion status. Actual planner Jobs emit the
hierarchy through their SDK; actual reporters materialize it. The executor must
use the MCP bridge to retrieve a fresh upstream value and commit it. A separate
read-only checker compares the output and Git content with that value.

The runtime uses its actual local OCI digest in the catalog and Job specification.
The component profile's authentication, final request-only processor, bounds and
no-retry policy are retained; `policy_profile.py` explicitly changes Project
scope and the two TLS backends. Each backend requires its own disposable key.
This derived profile requires its own qualification and does not promote the
component profile or any production catalog.

The named endpoint and Squid allowlist use the full Service hostname. A TCP-ready
Pod is insufficient: the preflight must receive the inference fixture's actual
403 through Squid and verified TLS, without a provider key or inference work.
The task explicitly requests 240 seconds plus the existing 60-second Job grace,
fitting the fixed five-minute MCP credential window. Other roles receive no MCP
grant in this profile.

Current acceptance is incomplete. Combined scope/bypass/error/recovery tests,
one actual approved public third-party MCP server, representative load, memory
and M3/live model evidence remain required. A green local happy path cannot
clear [M0–M3](../../docs/mcp-memory-design.md#delivery-sequence-and-release-gates).

`--round-baseline filter` and `--round-baseline tournament` request a two-candidate
Plan round through the real phase-planner SDK response. Tournament seats come
from the manager's three-seat quorum configuration. These separate baseline
runs check the expected evaluator count and select the final artifact Task by
its locked output contract. They do not inject receipt faults or prove recovery.

`--round-recovery tournament` holds the round with an owned admission fault on
the reduce Task's panel-landed status write, which precedes Project charging.
It requires six real completed seat receipts held uncharged, proves the hold is
stable across a manager restart, then removes one original seat Pod before
releasing the fault. Settlement must add exactly the persisted panel usage
once — readable seats keep their known usage, only the missing seat uses its
own per-Job estimate as one unknown dispatch — and the candidate with the
unavailable outcome can never be approved: the remaining valid candidate wins
and the run completes. A final restart proves nothing is recharged.
`--round-recovery filter` instead denies the reduce acknowledgement after the
charge has committed its bounded pending record, proves the held settlement is
stable across restart, then releases the fault and requires acknowledgement to
clear the pending record without adding the committed cost again.

`--regen-recovery` drives a real zero-clear regeneration: the inference
fixture returns BLOCKED verdicts for first-round seam evaluators only, and an
owned admission fault denies the regeneration seed Task create. The recorded
decision checkpoint must be durable with exactly one advanced seam iteration
and no seed while held, survive a manager restart unchanged, then replay after
release: the same recorded round dispatches, its regeneration candidates are
approved, the superseded first reduce stays parked, and the run completes
green through the winner and independent checker. A final restart preserves
the decision, iteration and settled outcome.
`--negative-matrix` runs the combined denial/limit battery around one real
dispatch. An owned admission fault first denies the executor Job create while
the shipped manager retries: at least two fresh candidate registrations must
accumulate unspent with no executor Job, and after release exactly one fresh
grant is debited once. After the Task succeeds, production-issued raw
credentials drive the gateway/policy path from an executor-scoped pod: missing
bearer, ungranted tool, both overlapping-alias directions, an unregistered
signed grant, foreign-project and foreign-namespace claims,
invalid/extra/oversized arguments and an oversized transport body
deny without debits — except the overlapping-alias grant's own in-snapshot
call, which the independent adapter debits once before the route's
authorization denies it without any upstream forward (commit-before-pass;
trusted catalog resolution never issues a grant outside route scope); a
two-call grant exhausts exactly at its limit with
hostile caller headers never reaching the upstream; an upstream 503 forwards
once, is not retried, and keeps its committed debit; an expired grant denies.
Direct upstream and Squid CONNECT bypasses must be blocked by the network
boundaries. The verifier Job must carry no MCP credential, and a final settled
manager restart must preserve the exact ledger, Job set and Project accounting
over an observation window.

`--trust-recovery` proves stale registrar fencing and cold trust replacement
on the combined path. After the first dispatch settles, the manager, both
gateways and both policy replicas stop together; the manager ServiceAccount is
recreated, the signing key/JWKS/policy verification key are replaced, and the
gateway-to-policy authority rotates to a new CA (the worker-facing gateway
server identity keeps the original trust). The superseded Project's cascade is
removed and a second full shipped dispatch — planners, reporters, executor
grant registration under the new registrar identity, verifier and the
independent committed-result check — must complete under only the new trust.
A pre-rotation registrar token must receive Unauthorized without creating a
ledger entry, an unexpired old-key JWT must deny at both gateways, the
pre-rotation debit must remain exactly as settled beside exactly one fresh
debit, and each round must have forwarded exactly once with nothing reaching
the overlapping upstream. Gateway-client old-certificate denial remains
component-level evidence (`hack/probe-mcp-enforcement`).

`--third-party` drives the one approved anonymous public read-only
documentation server (Microsoft Learn) through the shipped manager → executor
Job → gateway path. Before cluster creation the runner performs anonymous
discovery only, pins the live search tool's input/output schemas through the
production digest engine as per-run probe inputs, and requires the assessed
`2025-06-18` negotiation. The catalog and route authorize exactly that one
tool with a deliberate 128 KiB response/15-second deadline class, gateway
pods receive bounded public 443 egress for this lap only, and the fixed
anonymous query carries no private information. The executor commits the
validated structured JSON, and the independent checker proves it structurally:
non-empty results whose URLs stay on the approved origin, committed in a
clean worktree. Local alpha/beta fixtures must receive zero calls. Live
metadata acceptance is never a production catalog approval.

`--memory` qualifies the M2 memory service on the combined path (build
`tide-memory:local` from `images/tide-memory/Dockerfile` first). The service
fixture runs one writer over a private PVC with its own signing trust. The
real executor recalls, reads the approved tool and proposes an observation;
after verified completion the marker-gated bounded ingest Job delivers the
deterministic handoff. Checks: accepted handoff with attempt provenance and
the observation still proposed; product-receipt replay a no-op and a
conflicting replay rejected; service pod replacement recovering the exact
record set and generation; a TTL sentinel expiring after the rebuild;
self-accepted and foreign-evidence proposals rejected; a wrong-key
credential and a foreign scope denied; operator forget preconditioned on
generation, surviving another rebuild and blocking re-ingest of the deleted
content; tampered record bytes never served while a foreign scope stays
functional; and a manager restart spawning no duplicate ingest.

New production defects and limits are tracked in
[development findings](../../docs/development-findings.md).

The recorded local run completed ten shipped TIDE Jobs and a separate read-only
checker: four planners, four reporters, executor and independent verifier. One
authorized upstream call matched one durable debit, and the checker matched
the exact returned value in the clean committed worktree. Fourteen offline
fixture tests cover inference tool correlation, exact evidence and failure
propagation. See the [verification checkpoint](../../.planning/quick/260910-hvk-qualify-manager-dispatched-mcp-jobs-unde/260910-hvk-VERIFICATION.md).

The runner exports and verifies the runtime archive before cluster creation,
then imports images before Cilium bootstrap. `--runtime-archive PATH` can reuse
an existing Docker-saved archive; its sole image reference and config digest
must match the current local runtime image. Export/import timings are recorded
separately. The imported manifest/config identity check remains mandatory.
