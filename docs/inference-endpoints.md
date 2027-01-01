# Inference endpoints: configuration and evaluation

Status: implemented in the 0.0.11 source line, verified with deterministic fixtures on 2026-09-10 UTC. Named endpoint configuration, dispatch, credential routing, SDK construction, accounting provenance and capacity admission are integrated. Actual planner/executor/verifier Jobs passed through the TLS credential sidecar in isolated Kind. **Live OpenRouter/model conformance, quality, billing and infrastructure economics remain unproven.** No cloud resources or billable model requests were used.

## One resolved endpoint identity

An operator profile binds alias, namespace grants, protocol, canonical HTTPS URL, model/revision, credential and optional private CA references, usage policy and capacity. The manager computes its SHA-256 digest and carries that exact profile in the dispatch envelope and Job/Pod annotations. The sidecar and runtime verify the digest; usage carries its alias/digest. API compatibility never implies a service's identity or token pricing.

Projects select references, not URLs or credentials. Resolution uses the existing level mapping: `levels.<level>.endpoint` overrides `subagent.endpoint`; `subagent.verifierEndpoint` overrides either for verifier Jobs and panel seats. Explicit model/vendor overrides conflicting with the selected profile fail dispatch. An unknown reference, namespace without a grant, missing credential or bad trust bundle reference holds dispatch. Existing Anthropic/OpenAI defaults continue when no endpoint is selected.

The namespace grant is an operator delegation to Projects in that namespace. Profile names, URLs and Secret references are configuration metadata visible in envelopes/Job annotations; Secret **values** remain only in the credential sidecar. Keep private configurations and environment inventories outside the public repository.

## Configure the manager and Project

Set `TIDE_INFERENCE_ENDPOINTS` on the manager Deployment to a JSON array, directly or through an operator-owned ConfigMap `valueFrom`. This is a startup snapshot: roll out the manager after changing it. No Helm values contract was added. Use an environment-specific Deployment overlay/post-renderer. Omit `digest`; the manager derives it. Duplicate names/JSON keys, unknown fields, invalid URLs and incomplete policies fail startup.

This anonymous self-hosted example is configuration syntax, not a running service:

```json
[
  {
    "name": "private-coder",
    "namespaces": ["agents"],
    "protocol": "openai-chat",
    "baseURL": "https://inference.example.invalid/api/v1",
    "model": "served-coder",
    "revision": "weights-template-server-r1",
    "secretName": "inference-key",
    "secretKey": "api-key",
    "caSecretName": "inference-ca",
    "maxConcurrent": 1,
    "reserveCents": 100,
    "usageMode": "unknown"
  }
]
```

Provision the named API-key Secret and optional CA Secret (`ca.crt`) in every granted workload namespace, along with the normal signing key/workspace/runtime prerequisites. Omit `caSecretName` for system trust. Credentials must be nonempty even for a private server: authenticate the serving gateway. Never disable TLS verification. `revision` is an operator assertion covering weights, template/parser and serving version; TIDE records it but cannot attest remote weights.

In an existing Project:

```yaml
spec:
  subagent:
    endpoint: private-coder
    verifierEndpoint: private-coder
```

Use a separately evaluated verifier profile when appropriate; role independence still comes from a separate Job, read-only verifier and deterministic gates. Remove conflicting explicit legacy model/vendor settings at the selected tier. Protocols are `anthropic` and `openai-chat`. OpenAI-compatible bases end in `/v1` (including prefixes such as `/api/v1`); Anthropic bases precede `/v1/messages`. HTTPS is mandatory; userinfo, query/fragment, encoded/dot path segments and trailing slashes are rejected.

For OpenRouter, use `protocol: "openai-chat"`, `baseURL: "https://openrouter.ai/api/v1"`, the exact catalog model ID, an explicit `openRouterProvider` slug and its namespace-local key. The proxy overwrites routing with that pin (`order`, `only`, `allow_fallbacks: false`, `require_parameters: true`), and refuses alternate model lists. Prefer the complete provider endpoint slug when comparing a specific backend; a base provider slug can include its variants. No provider/model slug is preselected or claimed conformant. [Provider routing](https://openrouter.ai/docs/guides/routing/provider-selection).

## Stage planner deadlines by endpoint

The manager accepts an optional JSON object in
`TIDE_STAGE_PLANNER_WALL_SECONDS_BY_ENDPOINT`. Each key must be an alias in
the operator's endpoint registry. Each value specifies a whole number of
seconds from 1 through 86400. Invalid entries, duplicate keys and unknown
aliases prevent startup.

For example, set `{"planning":2700}` and select `planning` in
`spec.subagent.levels.stage.endpoint` to allow 45 minutes per Stage planner
attempt. Unlisted endpoints and unnamed providers retain the 1800-second
default. Root and nested Stage planners share the selection. Repair planners
also respect the time left in the verification loop. Task workers and
verifiers retain their own budgets, even when using the same endpoint. A
Project's `subagent.levels.stage.limits.wallClockSeconds` wins over this map.

The manager records the wall clock in the immutable planner input. The
Job adds 60 seconds of grace and its credential adds another five minutes
for activation. Admission leases cover the dispatch transaction. Endpoint
digests remain unchanged. One request has its own limit, described below.

Drain affected attempts before changing a budget and restarting the manager.
A retained attempt requires its original inputs. Remove the alias from the
map to restore its default for future attempts.

## Planner request size by endpoint

Set `TIDE_STAGE_PLANNER_REQUEST_BYTES_BY_ENDPOINT` on the manager to a JSON
object such as `{"planning":212992}`. This optional setting selects named
`openai-chat` endpoints. Each integer from 4096 through 2097152 caps the
serialized bytes sent upstream for a Stage planner request. Choose a conservative
byte allowance for the model and leave room for its chat template, tools and
full reply. Byte counts and token counts differ. Cumulative token budgets alone
cannot prevent an individual request from overflowing a context window.

Deploy the matching manager and credential proxy together when the affected
Jobs are idle. The manager sets the limit only on the selected planner sidecar.
Project worker images and endpoint digests stay pinned. Unlisted endpoints,
Task Jobs and independent reviews keep their existing behavior.

The proxy keeps recent repository reads first and marks omitted text in older
`read_file` and `git_read` results. It preserves original instructions, assistant
decisions, tool IDs, draft operations, validation results and output allowance.
The proxy changes only the outgoing copy, so the worker keeps its full history.
If protected content alone exceeds the bound, the request fails locally with
HTTP 413. The existing 2 MiB inbound limit still applies before processing.
Remove the endpoint from the map to disable the bound for future Jobs.

## Executor request size by endpoint

Set `TIDE_STAGE_EXECUTOR_REQUEST_BYTES_BY_ENDPOINT` on the manager to a JSON
object such as `{"coding":212992}` to bound a Stage Task executor on a named
`openai-chat` endpoint. The byte range, inbound limit and rollout precautions
above also apply here. Deploy the matched manager and credential proxy when
affected Jobs are idle. The two role maps are independent, even on a shared
endpoint. Unlisted executors, independent verifiers and reviewers keep their
existing transport. No Project edits or worker rebuilds are needed.

The proxy shortens only the outbound copy of an oversized request. It matches
tool results by call ID and retains recent output first. It marks omitted
repository text and command output, keeping the exit code and, when space
allows, the end of the diagnostic output. If those omissions still leave the
request too large, the proxy may replace older `write_file` and `edit_file`
payloads with explicit markers. Only a single call with a matching success
acknowledgment qualifies. The latest successful edit, failed edits, file paths,
instructions, repair findings, command arguments and tool IDs stay intact.
The executor can read current file contents again.

Protected history alone can still trigger a local HTTP 413. A byte bound
cannot guarantee that a provider's tokenizer will fit every input. Select the
bound with room for the provider's template and reply. The full worker
transcript, checkpoints, verification requirements, cumulative budgets and
attempt limits are unchanged. Remove the alias to disable the bound for
future Jobs after affected attempts have drained.

## Request timeout by endpoint

`requestTimeoutSeconds` is an optional field of an endpoint profile: a whole
number of seconds from 1 through 86400. The worker ends a request when the
server sends nothing for that long. A server that does not stream sends nothing
until its reply is complete, so set the field above the longest reply that you
expect. Without it the limit is 600 seconds. A request never outlives its Job,
so raise the Stage planner deadline with it.

## Slow and local models

A model that needs a minute for a reply gets few replies into a run that was sized
for a faster one. Give its Projects time, and let the end of progress stop a run
that gets nowhere:

```yaml
spec:
  subagent:
    levels:
      stage: {endpoint: private-coder, limits: {wallClockSeconds: 7200}}
      task: {endpoint: private-coder, limits: {wallClockSeconds: 14400, finishSeconds: 120}}
```

Set `requestTimeoutSeconds` above the longest reply that you expect, including the
time to read a long prompt after another run used the server. Checkpoints need no
setting: they cost no inference, and a run that is cut off anyway continues from the
last one.

The field is part of the profile digest. A profile without it keeps its digest.
TIDE's egress proxy allows the longest value. Any other proxy in front of the
server has an idle limit of its own, such as `proxy_read_timeout` in nginx.
Raise that too. Prepare the worker, credential-proxy and egress-proxy images
before you set the field. Older workers and credential proxies refuse the
profile, and an older egress proxy ends a request after 15 silent minutes.

Rejected: a gateway that sends whitespace while a model works. It hides a dead
server from the limit, and it is one more service to configure and to trust.

## Several requests at once

`maxConcurrent` is the number of model Jobs that TIDE runs against a profile together. A server
that handles several requests at once finishes more in the same time, and each one takes longer.
Set the number to what the server is configured for, and measure: a request that is only queued
behind others gains nothing.

A check compares each result that it doubts in a question of its own. Those questions are short and
do not depend on each other, so one check also asks up to `maxConcurrent` of them at once, at most
eight. Several checks at the same time can therefore hold more requests than Jobs. A server queues
them, and a provider that refuses a request because it is busy is asked again. The credential proxy
of a Job lets as many requests through at once, and one from an older version lets only one through:
install the proxy and the worker together.

A finished Task that waits for its check keeps one slot for that check. New work takes the others.
A Project checks one Task at a time, because each check integrates into the same run branch and
outdates the ones beside it. The Task that finished first is checked first, unless something else
holds it. Its executors, planners and Stage checks run beside it.

`executorConcurrency` in the chart is a separate limit. It bounds the running executors of the whole
installation, whatever their endpoint, because they build and test and need memory.

Before you raise the number, raise `requestTimeoutSeconds` too, and the limit of any proxy between
TIDE and the server. A long reply takes longer beside others. A profile in a `capacityGroup` stays
at one Job, whatever its own number says.

## Two models behind one server

[shared-server-endpoints.json](../examples/inference/shared-server-endpoints.json) is
a fictional manager registry for two models behind one HTTPS gateway. Both opt into
`"capacityGroup": "shared-server"`. The group reserves **one model Job at a time**
across aliases, Projects and namespaces watched by this installation. Keep
`maxConcurrent` on every profile. The stricter limit applies. Group names use
the same lower-case syntax as endpoint names. Omit the field to retain
per-alias admission and the original digest format. Empty and null values
fail startup. URLs, model names and credentials never imply shared capacity.

For an existing Stage Project in the granted namespace, this example uses
one model to plan and verify and the other to implement changes. TIDE prefers
no model: names, addresses and limits are the operator's configuration.

```yaml
spec:
  subagent:
    levels:
      stage:
        endpoint: planning-model
      task:
        endpoint: coding-model
    verifierEndpoint: planning-model
```

The selected profile supplies the explicit model and protocol. A Stage
selection covers root, nested and repair planning. Task attempts and executor
repairs use the Task selection. The read-only Task and outcome checks use
the verifier selection. Approval, independent checks, budget limits and
delivery controls still apply. A Task model override cannot change profiles.
Use a local selection for every model role in use. Unselected roles retain
their normal defaults.

### Operator rollout and rollback

1. Pause new dispatch through existing controls. Drain the affected Jobs and
   Pods, including suspended work, before moving aliases, changing pinned
   profiles or downgrading. Preserve receipts and resolve outstanding attempts
   through the normal recovery process. Keep the previous registry, role
   settings and image pins for rollback.
2. Replace the example destination, Secret references, model IDs, revisions,
   namespace grants, timeouts and budget estimates. A served alias can name a
   modified variant. Confirm the exact artifact behind it before using results
   from that model. Pin weights, quantization,
   template and serving build in each revision. Use scoped keys and enforce
   exact local routing at the gateway. Disable upstream fallback and restrict
   egress. The profile digest binds configuration. TIDE cannot attest to
   weights loaded behind a gateway or manage model swaps.
3. Prepare compatible worker and credential-proxy images before enabling
   grouped profiles. Set the manager registry snapshot and roll the elected
   manager with compatible image pins. Wait for reservation recovery. Verify
   a small approved canary with both aliases, checking Job and Pod stamps,
   usage digests, served model, capacity hold and release. Keep the gateway
   serialized through unload, load and readiness. An unavailable exact model
   must fail closed. Include cold loads in timeout and capacity measurements.
4. To roll back, pause and drain again. Restore the saved Project selections
   and registry together with compatible images, then verify recovery before
   resuming. Older versions do not understand grouped digests. Keep a single
   alias or an external serving quota if reverting to per-alias limits.

A further model can use its own profile with the same `capacityGroup` after
separate qualification of structured planner tool calls, actual prompt and
output context, latency, timeouts, memory and sequential swaps. Selecting it at `levels.stage` affects every
Stage planner. Root-only selection and benchmark-based Task routing are
outside this configuration.

## Credential and network boundary

The worker SDK uses only the authenticated loopback TLS sidecar, regardless of ambient public SDK base-URL variables. The sidecar receives only the selected key and signing key. It permits one exact POST inference route and model; other protocols, query/path aliases, alternate model lists and redirected upstream responses fail closed. Bodies are capped at 2 MiB. SDK retries are disabled for named endpoints, with a 16,384-token output ceiling and the profile's request timeout, or the rest of the Job's wall clock when that is shorter. The default of 600 seconds is enough for a full reply at 30 tokens a second. A server that counts the ceiling against its context, or a model with a lower output limit, may refuse the request. A reply that reaches the ceiling inside a tool call loses that call. Servers report this differently: as a broken call, as a reply without one, or, like Ollama, as HTTP 500. The worker tells the model and asks again, twice in a row at most. After that the dispatch fails as the model's own failure, which a Task may repair. Any other server error is a provider failure and ends the dispatch at once. The timeout is not a strict wall-clock or currency ceiling for an entire Job.

The optional endpoint CA is mounted only into the sidecar. Upstream traffic retains the existing forward-proxy environment and TLS verification. Endpoint selection does **not** grant network access: configure the destination in the existing egress proxy allowlist and enforced NetworkPolicy separately. There is no broad `.svc` bypass. Prior isolated Cilium/Kind evidence established sidecar → Squid → fake TLS upstream allow/deny and direct-access denial; the new three-role fixture uses ordinary Kind networking and does not replace that network acceptance gate.

For cluster inference services behind the forward proxy, use the full Service
hostname, such as `inference.example.svc.cluster.local`, consistently in the
endpoint, certificate and allowlist. The combined fixture's shorter `.svc`
hostname resolved through the container's host resolver but failed through
Squid; the full hostname passed actual planner inference under Cilium. Check the
complete proxy/TLS route before dispatch; Pod TCP readiness alone is insufficient.

## Capacity and accounting

A shared admission coordinator serializes uncached Job list/create across all production dispatch roles. Manager startup gates this coordinator and all five production reconcilers until an uncached reservation snapshot is published. A recovery read failure stops startup. The shared F-67 obligation projection retains queued, running and completed-unsettled Jobs and excludes acknowledged dispatches. Failed reads or ambiguous identity/estimates keep recovery closed; runtime interrupted-settlement qualification remains open. Nonterminal Jobs are durable capacity reservations keyed by the stable alias across granted namespaces. A manager restart retains them; profile revision changes do not erase them. Named configuration requires leader election. Each sidecar allows one inference request in flight; overlapping requests receive 429. Limits count whole Jobs, including workspace setup/tool execution, so they conservatively bound inference concurrency.

One active manager installation owns a capacity domain. Separate installations,
ungrouped aliases and direct clients need disjoint capacity or a serving-side
quota. Within a group, the manager counts suspended and deleting Jobs, terminal
Jobs with active or terminating Pods, and live Pods retained after Job deletion.
Job and Pod evidence is deduplicated by namespace, Job name and UID. Admission
checks both the original stamped group and current alias membership. This
protects a transition while the old identity remains observable. A stale
profile cannot authorize a new dispatch or activate a retained Job. Restore
its exact profile or reconcile that attempt before proceeding.

Finished work goes first. While a Task waits for its check on an endpoint, a free
slot is not given to a new executor or planner there, in any Project, nor to the
check of a Task that finished later. The later Job holds with
`EndpointCapacityExhausted` and names the Task. This is a preference: if the check
does not start within a minute, for example because an operator holds it, new work
goes ahead and that Task holds nothing again. A Stage check is never held.

Busy capacity returns the existing retryable `EndpointCapacityExhausted`
hold before creation intent. A fresh reconciliation reads durable occupancy.
Incomplete inventories fail closed. Grouped scans require uncached list
access to Jobs and Pods in the watch scope, bounded at 4096 objects of each
kind. Size retention accordingly. A released compute slot does not erase an
unsettled budget obligation. Keep serving-side queue, context, sequence and
GPU memory limits as independent controls.

Every named profile requires positive `reserveCents`. Admission compares Project spend plus outstanding Job estimates (at least that reserve) against configured budget caps. A planner or executor on a profile with a fixed rate also stops before a reply that would cost more than the caps had left when it started. These are conservative dispatch estimates, **not** a transactional billing ledger or a hard monetary ceiling: settlement lag, Jobs that run at the same time, panel reservations and infrastructure charges need independent quotas and reconciliation.

- `usageMode: "unknown"`: retain the positive reserve as the budget debit, emit `costUnknown: true` and `costSource: "reservation-unsettled"`. Token counts remain useful. Use this for self-hosted infrastructure or unreconciled provider charges.
- `usageMode: "fixed"`: also require integer `inputCentsPerMillion` and `outputCentsPerMillion`. Complete SDK usage yields an upward-rounded configured token estimate with `costSource: "endpoint-fixed-rate"`. Cached tokens are included once at the stated input rate. Explicit zero rates can yield known zero **token** cost; they say nothing about infrastructure/fees.
- When **both** fixed rates on the validated dispatch pin are zero, missing token counts or a missing receipt still imply zero token cost. TIDE keeps any known token counts, leaves the execution outcome unchanged and releases the reservation through normal settlement. A shared fallback requires every seat to qualify. Existing settlements stay unchanged.
- Other named Pod receipts with missing/partial usage retain unknown settlement and at least the dispatch-stamped estimate. Ordinary Task completion also recovers that estimate when Pods are absent: executor and verifier handlers settle unknown usage before terminal progression, while API read failures remain retryable. Task panels bind receipts to the current terminal Job UIDs. Readable seats retain their reported usage, including known zero; missing usage receives the original shared estimate apportioned per seat, with the individual endpoint reserve floor. Rounding may conservatively add less than one cent per missing seat. Historical Jobs without an estimate cannot supply a quantified fallback; startup recovery stays closed for reconciliation. A missing or malformed outcome receipt blocks Task panel approval even under quorum; valid dissent still follows the selected reduction policy. Original-Job binding and missing-receipt recovery are implemented for single executor/planner/verifier and filter/tournament readers. Task verifier and tournament cohorts pin original configuration before dispatch. Missing original Jobs, ambiguous ownership and legacy dispatched cohorts without their checkpoint stop collection rather than adopting current defaults. Project `status.budget.unknownCostDispatches` counts unknown usage rollups (a combined panel is one rollup). This diagnostic is cumulative across budget-window resets; expiration of a spend window does not establish a previously unknown cost. Panel persistence retains endpoint/cost provenance.

Root-planner usage and its marker commit in one Project patch. Child planners use one bounded `status.budget.pendingUsage` record: tally plus pending record commit together, then the controller acknowledges the source before clearing it. This record represents an already charged dispatch; manually clearing it before acknowledgement discards deduplication evidence. Project reconciliation can recover an interrupted acknowledgement or a deleted source without refunding its charge. Ordinary Task executors and independent Task verifiers use separate finite markers; their source acknowledgement also commits cumulative Task cost before completion or repair dispatch. Higher-level verifier and reduce charge sites also use recoverable acknowledgements. F-63/F-67/F-68 remain open for the documented combined recovery qualification; F-70 separately tracks filter-regeneration outcome recovery. The protocol cannot reconstruct ambiguous historical charges from old markers alone.

New planner/executor/verifier Jobs retain their receipts for the owning source’s lifetime. Startup removes legacy non-System dispatch TTLs before publishing reservations; an uncertain migration write keeps admission closed. Billing acknowledgement alone does not permit receipt deletion because outcome recovery may still need it. Source deletion still permits Kubernetes owner-based cleanup. This retains more Job history for long-lived sources and cannot recover evidence already deleted. Local fault tests and an owned Kind/Cilium settled-restart/receipt-lifetime run pass. An executor interruption and a missing-Pod/legacy-TTL run also passed: fallback used the original Job estimate despite changed manager defaults, and another restart did not recharge it. A pinned Task-panel run also passed API denial, unlabelled duplicate ownership, changed defaults, mixed known/unknown usage and restart checks; unavailable quorum outcomes halted verification. Filter/tournament receipt/cohort runtime qualification remains tracked under F-68.

Automatic provider-bill reconciliation and a GPU idle-cost collector remain absent. Named endpoints never inherit public vendor prices. Existing default-provider accounting was also corrected to avoid pricing SDK-normalized cached input twice.

## Deterministic integration evidence

Go tests cover strict profile parsing, the shared Go/Python digest fixture, namespace/model resolution, all three Job builders, restricted credentials, TLS route/model/redirect denial, OpenRouter pinning, per-sidecar request concurrency, and concurrent admission across restart and budget limits. Python tests exercise the installed SDK and real planner/executor/verifier graphs with tools, structured outputs, complete/missing usage and 401/429/500 responses.

The [isolated Kind fixture](../hack/probe-inference/README.md) builds actual Jobs through `BuildJobSpecChecked`, uses a fake authenticated TLS inference service, and verifies persisted artifacts through a read-only checker. All three Jobs passed with the same endpoint digest and 16 input/4 output tokens each: the planner emitted a child Task and planning artifact, the executor committed its declared output, and the verifier returned APPROVED after its deterministic gate. This covers the container/sidecar/SDK/workspace path. It does not run the manager reconciler in-cluster; resolver/admission are covered by Go tests, and whole-controller live promotion remains a separate gate.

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
| Configuration and local protocol fixture | No silent endpoint fallback; exact route/path, tools/result IDs, stream and usage; malformed input rejected | Implemented; Go/Python fixtures pass. |
| Named endpoint dispatch | Resolver/envelope/Job/SDK/accounting agree on one profile; no unapproved route or key | Implemented; deterministic role Jobs and persisted artifacts pass in isolated Kind. |
| Real protocol and container path | Chosen model, tool parser, structured verdicts, TLS, 401/429/5xx, timeouts, stream interruption, usage reconciliation | Pending; a local fake server does not clear this. |
| Enforced networking | Actual dispatch → credential proxy → egress proxy → chosen upstream; permitted host works and forbidden host fails | TLS CONNECT and dedicated Cilium/Kind fake-upstream allow/deny proof passed; actual model endpoint conformance remains pending. |
| Coding quality | Fixed held-out tasks, independent tests, no false success, paired comparison at fixed memory/tool configuration | Pending; no paid/live model run performed. |
| Capacity and economics | Concurrency/queue/OOM bounds, p95 time, idle cost and cost per verified Task | Pending measurements. |
| MCP/memory and promotion | Scoped read-only tools, durable recall/recovery/deletion, no workspace trust bypass, exact rollback | MCP grant/client/ledger components are implemented; combined M0–M1 remains open. Memory M2 is unimplemented and M3 is pending. See [MCP/memory gates](mcp-memory-design.md). |

The [learning review](agent-learning-review.md) defines the experiment record and explains why model mix, compact context and independent verification should be measured together. The next MCP work is reusable checked configuration/lifecycle and combined manager/Job/gateway qualification, followed by independent memory. Real-model conformance, economics and M0–M3 evidence remain required before deployment sign-off.
