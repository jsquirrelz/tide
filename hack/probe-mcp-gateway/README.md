# MCP gateway compatibility spike

Disposable Kubernetes experiment for an **adopted agentgateway data plane**. It does not install TIDE controllers, add a TIDE MCP server, or enable MCP in production dispatch. The wire servers are deterministic test fixtures; clients use the official MCP Python SDK.

Run from a checkout with Docker, Kind, kubectl, Helm, curl, ripgrep, Python 3 and uv:

```sh
bash hack/probe-mcp-gateway/run.sh
```

The script creates a fresh, uniquely named Kind cluster with its own kubeconfig, installs Cilium 1.20.1 from a checksummed chart, builds two local test images, runs the probes, and removes only that cluster on exit. It never uses the default kubeconfig. No model calls or cloud operations occur. Downloads require network access and Docker must have enough resources for Kubernetes and Cilium.

The printed temporary directory contains ephemeral test credentials, rendered manifests and receipts. Keep it out of Git. Certificates expire after one day; JWTs after one hour. The signing private key exists only in the renderer's memory. Production lockfiles and Helm values are unchanged; this directory has its own hash-locked Python requirements. Gateway image, fixture base and Kind node are digest-pinned. Rebuilding local test images is intentional.

## Topology and scope

- `mcp-gateway`: standalone agentgateway Deployment behind private TLS ClusterIP, plus the existing TIDE Squid image. This deployment mode requires no Gateway API or agentgateway CRDs.
- `mcp-upstream`: `alpha` and `beta`, each with a different service credential and TLS key. Both expose `read`, `slow`, `forbidden`, a resource and a prompt. They support legacy initialization and current discovery, and return tool results as SSE.
- `mcp-client-a` / `mcp-client-b`: non-root SDK probe Pods with no Kubernetes token or workspace/evidence PVC. Each has caller JWTs and the CA only. The signed Project/namespace/role/dispatch/grant claims model the output of a future trusted issuer; the spike does not implement that issuer.
- Cilium enforces client egress to gateway, Squid and DNS; upstream ingress permits only gateway Pods. Squid allows only the gateway hostname. Both permitted and forbidden paths are exercised.

`render.py` creates a Kubernetes List on stdout, including Secrets. `probe.py` runs inside each client; `lifecycle.py` performs the repeatable rollout/replica/revocation/credential-failure matrix using an explicit spike kubeconfig. Receipts contain check names and outcomes, never tokens or arguments. The renderer is for fixtures only: it is not an operator configuration API.

## Required explicit policy

JWT mode is `strict`, with explicit issuer/audience and required standard claims. HTTP authorization validates the Project/namespace/role/dispatch/grant combination before MCP discovery; MCP authorization filters tools and independently checks target plus tool name. There are no grants for resources or prompts. Backend authentication always substitutes the target's service credential; no JWT passthrough is configured.

The release's built-in JWT validation accepted a future `nbf` in the initial negative test. The tested configuration therefore includes this **allow condition**, along with the scope checks:

```cel
timestamp(int(jwt.nbf)) <= request.startTime &&
timestamp(int(jwt.exp)) > request.startTime
```

Expression errors must deny access. Test an authorized caller as well as all denied callers; a malformed expression that denies everyone is not a successful security test. `requiredClaims` checks presence, not arbitrary custom claim values. `request.startTime` is a native CEL timestamp, and this release's `int()` does not accept timestamps.

Names always include their server alias. Both gateway and fixtures are stateless for these tests. `failureMode: failClosed` is explicit; separate route/catalog failure domains are needed when one upstream must remain available during another's outage. A pooled catalog also negotiates the intersection of upstream protocol versions; the gateway does not promise protocol translation.

## What passing does not establish

This is a data-plane spike, not completion of M0–M3. Production still needs trusted workload-to-Project grant issuance, dispatch snapshots, revocation propagation bounds, a bounded schema/result bridge, a real third-party server and actual executor Job integration. No distributed rate-limit, in-flight rollout draining, stateful session affinity, OAuth refresh, performance/HA, remote DNS-rebinding or upstream redirect guarantee is inferred from these fixtures. Client timeout is not proof that remote work was cancelled. The gateway has no evidence mount, but real TIDE evidence isolation remains an integration gate.

See [the adoption record](../../docs/mcp-gateway-spike.md) for observed results and the next implementation slice.
