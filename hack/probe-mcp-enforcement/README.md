# MCP enforcement component spike

Run from the repository root with Docker running and the repository's locked Python environment installed:

```sh
cmd/tide-langgraph-verifier/.venv/bin/python hack/probe-mcp-enforcement/run.py
cmd/tide-langgraph-verifier/.venv/bin/python hack/probe-mcp-enforcement/ledger.py
```

Run the commands sequentially. Public images may be pulled on first use; all images are pinned by digest. OPA's selected image requires `linux/amd64` emulation on ARM64. Its attempted native pull had no matching manifest. The Envoy limiter uses commit `8fe6ea42`: upstream's most recent numbered release is 1.4.0 from 2020, while current builds use commit tags. Do not replace the pin with `latest` or the GitHub `releases/latest` result.

`run.py` starts OPA Envoy 1.20.2, two Envoy rate-limit processes and Valkey 8.1.3. It checks simple and 2020-12 schema behavior, direct ExtMCP protocol compatibility, shared/concurrent counters, limiter restart, unknown descriptors, window replenishment and loss of an explicitly nonpersistent store. Host ports bind only to loopback on a dedicated Docker bridge. There is no claim of denied outbound egress in this component experiment. No external service URLs are configured.

`ledger.py` starts PostgreSQL 18.6 with networking disabled and a disposable named volume. Separate SQL sessions test exactly two admissions among 16 concurrent calls, missing/wrong/expired/revoked grant denial, restricted registration/refill privileges, committed counts after a forced server crash, and denial after a row is deleted. Trust authentication is fixture-only, reachable through `docker exec`; there are no published database ports. The fixture does not test replica failover, rollback restore, registration API authentication, schema validation or complete policy enforcement.

Both runners remove their own containers and storage/network resources on completion or interruption. Private temporary directories retain receipts, image pins and component logs. User-owned clusters and files are not accessed. A failed assertion means the recorded expected observation changed or the probe failed; inspect the retained logs before changing expectations. All records can pass while production remains **BLOCKED**, because several expected observations are incompatibilities. `run.py` states that explicitly in its final record.

See the [adoption decision and next implementation contract](../../docs/mcp-enforcement-spike.md). These are component experiments, not production deployment files. In particular, the OPA policy accepts a schema in test input solely to probe its builtin; a production caller must never choose its authorization schema.

## Forwarding, compatibility and ledger qualification

The follow-up [qualification and ledger decision](../../docs/mcp-qualification.md) records observed outcomes and limits. The original runners below do not install the production adapter; `production.py` is the separate source integration probe described at the end.

```sh
# Build the fixture's Python runtime from the repository's hashed dependencies.
docker build -t tide-mcp-qualified-client:local -f cmd/tide-langgraph-verifier/Dockerfile .
cmd/tide-langgraph-verifier/.venv/bin/python hack/probe-mcp-enforcement/forward.py

# Four bounded anonymous public MCP requests; no model API or credentials.
PYTHONPATH=cmd/tide-langgraph-verifier cmd/tide-langgraph-verifier/.venv/bin/python hack/probe-mcp-enforcement/compatibility.py

# Requires Kubebuilder v4.14.0 and the repository's controller-gen-v0.20.1 binary.
TIDE_KUBEBUILDER=/path/to/kubebuilder uv run --no-project --python 3.13 \
  --with 'psycopg[binary]==3.3.5' --with 'httpx==0.28.1' --with 'pyyaml==6.0.3' \
  python hack/probe-mcp-enforcement/compare.py
```

Run separately for timing comparisons. `forward.py` owns a Docker bridge, six pinned gateway containers and an anonymous capturing upstream/ExtMCP fixture. It reproduces unsafe mutation/header propagation, checks final ordering, full upstream header replacement, fail-closed processor outage, byte/deadline bounds, no error retries and request-concurrency rejection. HTTP/h2c deliberately isolates forwarding behavior; JWT, TLS and CNI were evaluated elsewhere and are not requalified here. Its final production record is explicitly blocked; all other checks assert their expected outcome. The fixture records raw anonymous requests only into a private temporary directory; never send real credentials or private arguments to it. The runtime image ID is recorded with the gateway digest.

`compatibility.py` targets only the public Microsoft Learn endpoint with a fixed documentation query, disabled ambient proxies/redirects, byte limits and a 60-second absolute collection deadline. It saves third-party wire data outside the repository. Its `--replay-evidence /private/capture/directory` option repeats SDK compatibility checks without network access. The extra supported-handshake replay is synthetic and isolates output-schema compatibility; it does not establish gateway protocol translation or M1. A compatibility failure is an expected report, not a reason to strip schemas or silently change versions.

`compare.py` scaffolds an experimental Grant API using Kubebuilder in its temporary directory, regenerates manifests with controller-gen, and creates exactly one fresh digest-pinned Kind cluster with a dedicated kubeconfig. It compares conditional status updates against the existing PostgreSQL SQL fixture over persistent client connections. The PostgreSQL container publishes only a loopback port with a random password and removes its anonymous data volume. CEL rejects registration changes, decreasing spent counts, removed status and reversal of revocation. Impersonated fixture principals test registrar/policy RBAC; timed primitive operations use the test administrator. This historical comparison adds no production CRD. The later ledger/adapter implementation below supplies the admission service; recovery fencing and representative combined qualification remain open.

The experimental envelope is 32 active dispatches, 20 calls each, five-minute validity, a 32-call burst and 10 admissions/second (320 measured calls over 32 seconds per store). A concurrent ConfigMap read/update loop is an orchestration-like API probe, not a TIDE controller workload. A 250 ms p95 sustained-admission target is a selection criterion, not a production SLO. Cold burst timings include connection establishment; PostgreSQL is loopback TCP and Kubernetes uses TLS. Do not extrapolate these samples into a general database ranking or HA guarantee. The later production implementation below adopts Kubernetes; the comparison runner remains a historical store experiment.

Cleanup runs on normal exit, exceptions and SIGTERM/interrupt; SIGKILL cannot execute cleanup. Inspect only the runner's reported resource names and private logs after abnormal termination. No existing Kubernetes context is used. Store choice, runtime compatibility and production admission are distinct acceptance decisions.

## Actual public-server protocol qualification

Run `cmd/tide-langgraph-verifier/.venv/bin/python hack/probe-mcp-enforcement/protocol.py` with Docker and the existing local `tide-mcp-qualified-client:local` image. It mounts the current verifier source over that image's locked dependencies, records the image ID, creates a dedicated bridge and verified temporary TLS, and calls only the fixed public documentation search. No model API or credentials are used. It cleans up its containers/network and leaves private temporary evidence outside Git. `compatibilityPassed` is distinct from `gate_decision: BLOCKED`: this does not qualify authentication, ledger, CNI or manager/Job integration. The public endpoint negotiates `2025-06-18`; no translation or fallback is inserted.

## Production ledger and authenticated ExtMCP integration

Run sequentially with Docker, Kind, kubectl, Go and the locked Python environment:

```sh
docker build -t tide-mcp-qualified-client:local -f cmd/tide-langgraph-verifier/Dockerfile .
docker build -t tide-mcp-policy:local -f images/mcp-policy/Dockerfile .
docker build -t tide-mcp-resource-client:local -f hack/probe-mcp-enforcement/Dockerfile.resources .
python3 hack/probe-mcp-enforcement/test_configuration.py
python3 hack/probe-mcp-enforcement/test_resources.py
cmd/tide-langgraph-verifier/.venv/bin/python hack/probe-mcp-enforcement/production.py
```

`production.py` installs the generated MCPGrant CRD into one fresh digest-pinned
Kind cluster with a dedicated kubeconfig. It checks separate registrar/policy/
collector privileges, registers anonymous grants through production Go code,
then runs two actual TLS gateway paths targeting separate mTLS policy replicas
against one Kubernetes ledger. Raw callers bypass the friendly SDK, reuse RPC
IDs, and attempt invalid arguments, missing registration, budget exhaustion,
restart, revocation and policy outage. An anonymous upstream captures exact
forward counts and headers. Wrong service URI and missing client certificate
checks exercise the real gRPC listener. Fixture callers have no Kubernetes token.

The runner consumes the [checked anonymous profile](../../config/mcp/qualification/README.md)
instead of embedding a second gateway/policy configuration. It verifies the exact
rendering before applying it, uses two gateway Pods with 16 request slots each
and no rollout surge, and records profile hashes. Positive authenticated
discovery through both gateways precedes admission assertions. A non-debiting
invalid-argument probe must also receive the actual adapter denial through each
gateway, including after replacement: discovery alone bypasses ExtMCP. Policy
restarts use explicit Deployment names and require changed Pod UIDs (F-58/F-59).
The approved
profile has only `/mcp`: the earlier `/stripped` diagnostic route is now rejected
by offline mutation checks, while raw missing-bearer denial remains in the run.
The original runtime stripped-bearer evidence is retained in the qualification
history; a missing route's HTTP 404 must not be counted as that evidence.

After raw-call checks, the runner executes the [cold recovery drill](../../docs/mcp-recovery.md):
exhaust an entry, close forwarding/registration, recreate the old unspent entry,
replace trust and the registrar principal, then test old authority and fresh
positive controls. A reused HTTP/2 connection crosses actual Pod removal. The
diagnostic caller receives only disposable test gateway credentials for the
independent adapter checks; this is not a worker credential arrangement.

The derived test-only image adds pinned hyper-h2/HPACK/frame dependencies. The
resource client requires TLS ALPN `h2`, sends 32 streams on one connection and
128 streams across four connections (two per replica), and tests input/output
caps, deadlines and no retries. Unique attempt keys correlate completions and
timeouts with upstream forwards and durable debits; a timeout does not imply no
forward, and a spent slot need not produce a successful response. Kubelet working-set samples and Pod restart
checks accompany captured upstream concurrency and credential-isolation evidence.
Sampled memory is not a hard high-watermark or representative controller load.

Finally, the runner seeds anonymous retention sentinels and applies
the profile's CronJob. It waits for the actual scheduled collector to complete,
checks expired-only deletion, grace-period retention and unchanged existing
ledger state, and retains its logs. The collector has separate identity, finite
deadlines/resources and bounded Job history. Collection is independent of recovery.

The private evidence directory retains disposable credentials, captures, logs
and image identities. `TIDE_MCP_POLICY_IMAGE` selects an explicit local diagnostic
image if needed; qualification must identify the actual tested image. The Kind
fixture shortens quota resync to ten seconds and waits for both hard and used
status, without changing the quota ceiling or bypassing admission. No cloud,
ambient kubeconfig, model API or public upstream is accessed. Owned cluster
cleanup runs on normal exit, exceptions and handled interruption.

This is a component test of production source. It does not run a real manager or
executor Job, install Cilium, perform a physical etcd restore, or promote an
operator catalog/runtime image. Its report deliberately retains
`gate_decision: BLOCKED`, even when all expected checks pass. Follow M0–M3 before
production. Deployment prerequisites are in [config/mcp](../../config/mcp/README.md).
