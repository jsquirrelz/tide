# Inference endpoints: preparation and evaluation

Status: preparation slice for source release 0.0.11, reviewed 2026-09-10 UTC. Production dispatch still supports the existing Anthropic/OpenAI paths. **Named endpoint dispatch, OpenRouter promotion and self-hosted model conformance are not implemented or proven here.** No cloud resources or billable model requests were made for this review.

## Separate identity from protocol

An endpoint needs its own alias, protocol, canonical base URL, model ID/revision, credential binding, network destination, capability evidence, usage source and capacity limit. An OpenAI-compatible server is not necessarily OpenAI's service and must not inherit its model pricing. Resolve these together once, stamp a digest in the dispatch envelope, and use that resolved profile in Job construction, the SDK and accounting.

The current vendor registry and proxy routes couple several of these choices. Widening an enum alone would leave gaps. Implement in this order:

1. Add operator-owned endpoint profiles and Project/role references, preserving existing provider defaults. Validate HTTPS/private trust, model selection and required credentials before dispatch; reject unknown or incomplete profiles.
2. Resolve endpoint, protocol, model, auth, network policy, usage and concurrency through one configuration path. Bind a dispatch token to the permitted endpoint rather than exposing every configured upstream credential route.
3. Wire the envelope, credential proxy and pinned Python SDK without a fallback to a public URL. Preserve the endpoint's path prefix and pin provider routing for comparisons.
4. Add usage provenance and reservations before production selection. Unknown usage is unknown; self-hosting consumes paid capacity even if token price is zero.
5. Exercise actual planner/executor/verifier Jobs and only then promote a role's endpoint configuration through the existing evidence/approval mechanism.

Two prerequisites are fixed in this change: malformed upstream overrides now fail closed, and the credential sidecar receives the configured forward-proxy environment. Its upstream traffic leaves the pod, so it needs the same enforced egress path. Loopback is excluded from proxying; internal inference Services are not accidentally excluded by a broad `.svc` bypass. Existing host allowlists remain explicit. Local transport/pod tests and TLS CONNECT allow/deny tests pass. A dedicated Cilium/Kind probe also passed the actual sidecar → Squid → fake TLS upstream path, denied an unapproved host and blocked direct upstream access. Real model/endpoint conformance remains required.

## A runnable, opt-in protocol probe

The [probe](../cmd/tide-langgraph-verifier/spike/inference_probe.py) uses the pinned LangChain runtime. It validates a selected profile without making requests by default. The [example profiles](../examples/inference/endpoints.json) are for this experiment only; they are not Project configuration or a production credential-proxy override file.

From the repository root, after setting up the runtime with `make test-langgraph-verifier`:

```sh
cmd/tide-langgraph-verifier/.venv/bin/python \
  cmd/tide-langgraph-verifier/spike/inference_probe.py \
  --profiles examples/inference/endpoints.json \
  --endpoint local --model YOUR_EXPLICIT_MODEL_ID
```

Add `--execute --max-tokens 128 --timeout 60` to perform up to three requests: select a multiplication tool, consume its result and stream a reply. SDK retries are disabled. Timeout applies to SDK requests and checks between stream chunks; this is not a strict whole-process deadline or a monetary budget enforcement system. Run billable experiments only inside an agreed external spend/deadline bound. Reasoning models may need a separately chosen output allowance; a short-budget failure does not establish general model incapability.

For OpenRouter, copy the profile outside the public repository, replace `REPLACE_WITH_EXPLICIT_PROVIDER` with a provider slug serving the chosen model, and provide `OPENROUTER_API_KEY` in the process environment. The placeholder is rejected on execution. The probe requests explicit provider order, disables fallback outside that order and requires parameter support. Use one provider for a controlled comparison. OpenRouter otherwise supports routing/fallback behavior that can change which backend serves a model. [Provider routing](https://openrouter.ai/docs/guides/routing/provider-selection).

Reports omit URLs, keys, raw model output and exception messages. They contain protocol checks, latency and reported token usage. Missing token accounting fails the accounting check; `cost_usd` stays `null` because this probe does not reconcile a bill. The test suite exercises three real SDK HTTP requests against a controlled local server, including a missing-usage case. This proves the probe's wiring, not any model's quality, a deployed proxy, or TIDE end-to-end behavior. The probe validates only the selected profile's full connection settings.

## Local open-weight inference

Use a native Apple Silicon server for a Mac trial, with one request in flight and a deliberately bounded context. Ollama provides a convenient OpenAI-compatible API; MLX-LM is an alternative for native Apple Silicon experimentation. Compatibility must include tool calls, result IDs, structured output and streamed usage, not just chat. [Ollama API](https://docs.ollama.com/api/openai-compatibility), [MLX-LM](https://github.com/ml-explore/mlx-lm).

Start with a small quantized tool-capable model to test the transport. Qwen3-8B is a documented candidate, not a claimed current quality winner. For coding-quality comparisons, consider Qwen3-Coder-30B-A3B-Instruct if memory capacity permits; its active parameter count does not describe the total weights that must be stored. Pin weights, quantization, tokenizer, chat template, tool parser and serving version. [Qwen3-8B model card](https://huggingface.co/Qwen/Qwen3-8B), [Qwen3-Coder model card](https://huggingface.co/Qwen/Qwen3-Coder-30B-A3B-Instruct).

As a rough lower-bound calculation, 8 billion parameters at 4 bits occupy 4 GB and 30 billion occupy 15 GB, before quantization metadata, runtime buffers and KV cache. This is arithmetic, not a measured footprint or recommendation to fill all available RAM. Context length and concurrent sequences add substantial memory; leave room for the OS, builds and Kubernetes. Verify available memory privately before downloading weights. No weights were downloaded and local throughput was not measured in this review.

Run the host endpoint on loopback for the probe. A pod's loopback is the pod, not the host Mac; a later isolated-cluster trial needs an explicit reachable authenticated endpoint and approved network path. Do not expose an unauthenticated local development server to the LAN to make a pod test pass.

## Cloud comparison and AWS recommendation

| Platform | Practical serving route | Tradeoff |
| --- | --- | --- |
| AWS — selected | A private, dedicated GPU serving tier using a pinned vLLM container; start with one GPU and explicit capacity, then integrate with the existing Kubernetes network boundary | Best fit for the selected deployment direction; GPU quota, availability, idle spend, storage and node lifecycle still need an isolated environment and measured sizing. |
| GCE | The same server on a GPU VM or GKE GPU node pool | Portable alternative; compare available accelerator memory and regional capacity. No reason to add a second cloud to the first deployment. [GPU machine types](https://docs.cloud.google.com/compute/docs/gpus). |
| Azure | The same server on an NC-family VM or AKS GPU node pool | Similar portability, with a different quota/identity/operations surface. Evaluate only if deployment constraints change. [NC family](https://learn.microsoft.com/en-us/azure/virtual-machines/sizes/gpu-accelerated/nc-family). |

AWS G6/L4 and G6e/L40S are concrete single-GPU sizing candidates. The specification distinguishes usable GiB from marketing GB; compare usable memory, not just the GPU name. A small quantized model may fit on L4, while a larger model/context/concurrency combination may warrant L40S or more. This is a sizing hypothesis; choose after measuring the chosen weights and workload. [EC2 accelerated instance specifications](https://docs.aws.amazon.com/ec2/latest/instancetypes/ac.html).

vLLM provides compatible serving and batching, but model-specific templates and tool parsers still require conformance tests. Its documentation warns that `--api-key` does not protect every HTTP route, including an inference-capable route outside the protected prefixes. Put the server behind an authenticated, route-restricted private gateway and restrict direct access to its port. [vLLM serving and authentication limitations](https://docs.vllm.ai/en/latest/serving/online_serving/openai_compatible_server/).

Keep controllers and build workloads off GPU nodes; request/limit GPU capacity explicitly. Bound accepted sequences and queue time; make TIDE's dispatch reservations reflect server capacity. Measure cold starts and model load time before choosing scale-to-zero. Avoid initial distributed inference or an autoscaling stack that cannot be justified by measured load. Pin model/image artifacts, authenticate internal traffic, and keep deployment identity, secrets and environment inventories outside this public repository.

No AWS control-plane inspection or deployment is part of this preparation. The eventual environment must be explicitly selected and provisioned independently; these notes contain no environment identifiers.

## Economics and promotion gates

Use **total cost per independently verified Task**, not advertised dollars per million tokens:

```text
hosted total = inference + routing/other service fees + retries + review/repair
self-hosted total = GPU instance time (including idle/load)
                  + CPU/control plane + storage + transfer + operations
combined outcome cost = (hosted + self-hosted + MCP/memory costs) / verified Tasks
```

Avoid counting the same reservation and settled usage twice. Track token counts and currency provenance separately; report unknown settlement explicitly. Compare self-hosted hourly cost against the hosted requests actually displaced at measured utilization and equal quality. No current dollar price or break-even result is asserted here: region, instance purchase mode, provider choice and workload are still unspecified.

| Gate | Required evidence | Current state |
| --- | --- | --- |
| Configuration and local protocol fixture | No silent endpoint fallback; exact route/path, tools/result IDs, stream and usage; malformed input rejected | Implemented and locally tested for the preparation code. |
| Named endpoint dispatch | Resolver/envelope/Job/SDK/accounting agree on one profile; no unapproved route or key | Design only; API and runtime integration pending. |
| Real protocol and container path | Chosen model, tool parser, structured verdicts, TLS, 401/429/5xx, timeouts, stream interruption, usage reconciliation | Pending; a local fake server does not clear this. |
| Enforced networking | Actual dispatch → credential proxy → egress proxy → chosen upstream; permitted host works and forbidden host fails | TLS CONNECT and dedicated Cilium/Kind fake-upstream allow/deny proof passed; actual model endpoint conformance remains pending. |
| Coding quality | Fixed held-out tasks, independent tests, no false success, paired comparison at fixed memory/tool configuration | Pending; no paid/live model run performed. |
| Capacity and economics | Concurrency/queue/OOM bounds, p95 time, idle cost and cost per verified Task | Pending measurements. |
| MCP/memory and promotion | Scoped read-only tools, durable recall/recovery/deletion, no workspace trust bypass, exact rollback | Follow [MCP/memory M0–M3](mcp-memory-design.md); not yet implemented. |

The [learning review](agent-learning-review.md) defines the experiment record and explains why model mix, compact context and independent verification should be measured together. The immediate next implementation is the named endpoint contract, followed by MCP/memory boundaries and real-path conformance, before any deployment sign-off.
