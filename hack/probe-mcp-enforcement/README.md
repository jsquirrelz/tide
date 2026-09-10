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
