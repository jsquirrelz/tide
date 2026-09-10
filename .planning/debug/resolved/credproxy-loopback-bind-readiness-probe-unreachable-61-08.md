---
status: resolved
slug: credproxy-loopback-bind-readiness-probe-unreachable-61-08
created: 2026-08-04
updated: 2026-08-13
---

# Debug session: credproxy sidecar readiness/startup race — loopback-only bind vs TCPSocketAction

**Session:** Phase 61 plan 08 Task 1 (live billable tournament proof), 2026-08-04/05.
**Status:** Root-caused, NOT self-fixed (Rule 4 — shared, security-sensitive, wide-blast-radius file; operator-directed gap closure recommended).

## Symptom

Across 5+ independent live billable dispatch laps on `tide-test`, real candidate/panel Task
pods intermittently (increasing in frequency under host contention, but reproducible even
at a settled `loadavg` of ~3-4) failed with:

- `subagent` container: `exitCode:1`, `"reason":"claude exit 1: "`, `"terminalReason":
  "tool_failure"`, **zero tokens used** (`inputTokens:0`, `outputTokens:0`) — the `claude`
  CLI exited before completing (or even starting) its first real API call.
- `tide-credproxy` sidecar: its OWN log confirms it successfully started
  (`"credproxy listening on 127.0.0.1:8443"`), then shut down cleanly moments later.
- Pod events show `Warning Unhealthy ... Readiness probe failed: dial tcp
  <PodIP>:8443: connect: connection refused` (repeated ~3-4 times over ~20-40s) immediately
  followed by `Normal Killing ... Stopping container tide-credproxy`.

Initially misdiagnosed (in this session's own first-pass RESULT.md) as pure host-level CPU
contention (elevated `/proc/loadavg`, other sessions' orphaned envtest processes). That
diagnosis was PARTIALLY correct (host contention IS a real, confirmed aggravating factor —
see `61-08-billable-proof/RESULT.md`'s "Blocking condition" section for the coordinator's own
confirmation that clearing contention did not fully resolve the symptom) but incomplete: the
underlying mechanism is a STRUCTURAL race in the pod spec, not purely external contention.

## Root cause (confirmed via direct source read + live evidence, not speculation)

1. **`cmd/credproxy/main.go`** binds its HTTPS listener via the `--listen-addr` CLI flag,
   hardcoded default `"127.0.0.1:8443"` (line 66). The flag is never overridden by any Job
   spec (`internal/dispatch/podjob/jobspec.go` never passes `--listen-addr`).
2. **`internal/dispatch/podjob/jobspec.go`** sets an env var `TIDE_PROXY_LISTEN=0.0.0.0:8443`
   on the credproxy container (line 519) — but `cmd/credproxy/main.go` **never reads this env
   var anywhere** (confirmed: `grep -n "TIDE_PROXY_LISTEN" cmd/credproxy/main.go` returns
   only the doc-comment-adjacent flag default, never an `os.Getenv` call). This is dead
   config: the Job spec's stated intent (bind on all interfaces) is silently not honored:
   credproxy always binds loopback-only, regardless.
3. **The `ReadinessProbe`** on the credproxy container (`jobspec.go:551-557`) is a
   `TCPSocketAction{Port: 8443}` with no explicit `Host` — per Kubernetes semantics, kubelet
   performs this check FROM THE NODE, connecting to `<PodIP>:8443`. A TCP SYN destined for
   the Pod's real IP can never reach a socket bound only to `127.0.0.1` (basic Linux
   networking — the destination address in the packet must match the bound address; loopback
   binds do not accept traffic arriving via the pod's `eth0`/veth interface even though it is
   the same network namespace). **This readiness probe can structurally never succeed**,
   independent of timing, load, or credproxy's actual health.
4. **No `StartupProbe`, `initialDelaySeconds`, or any other explicit ordering gate exists**
   between the credproxy sidecar (K8s 1.33 native sidecar, `RestartPolicy: Always`) and the
   main `subagent` container. Per native-sidecar semantics, the main container starts once
   the sidecar's container process has begun running — NOT once it is "Ready" (a broken,
   always-failing readiness probe cannot gate anything even if it were intended to), and NOT
   once its actual TLS listener is bound. Confirmed live: `Started` events for credproxy and
   subagent are typically ~1 second apart; credproxy's own cert-minting +
   `net.Listen()`/TLS-listener setup is not instantaneous, especially under any CPU
   scheduling delay.
5. **Net effect — a genuine startup race**: the subagent's very first HTTPS request to its
   configured `ANTHROPIC_BASE_URL=https://127.0.0.1:8443` can arrive before credproxy's
   listener is bound, receiving `ECONNREFUSED`. The `claude` CLI does not appear to retry
   this specific failure mode — it exits immediately (`exit 1`), before any token usage,
   which the pod-completion logic surfaces as `terminalReason: tool_failure`.

The `Warning Unhealthy` / `Normal Killing` sequence observed in every failing pod's events is
almost certainly NOT the readiness probe killing the sidecar directly (Kubernetes readiness
probe failures alone do not restart/kill a container — only liveness/startup probe failures
do, and no liveness probe is defined here) — it is the NORMAL native-sidecar teardown that
fires once the main container (subagent) reaches a terminal state, coincidentally logged in
the same narrow time window as the (permanently, separately, harmlessly) failing readiness
checks. The readiness-probe warnings are real but likely inert noise; the exit-1 race above
is the actionable defect.

## Why this was not caught by any prior billable proof

Every prior real-dispatch billable proof on this codebase (Phases 56/57/58/59/60, and this
session's own successful "lap 2" — 10/10 real candidate + panel dispatches) used the
IDENTICAL credproxy sidecar/probe configuration and mostly succeeded. This is consistent
with a genuinely narrow race window (credproxy's listener bind is normally fast enough,
sub-second, that the subagent's first request rarely loses the race) that widens under
elevated host CPU contention (this session's own `/proc/loadavg` readings up to 7.73,
confirmed aggravated by concurrent unrelated-session processes) — but the underlying
STRUCTURAL gap (no StartupProbe, a readiness probe that can never succeed given the loopback
bind) has been latent since credproxy's sidecar wiring, unrelated to Phase 61.

## Recommended fix shape (NOT implemented this session — Rule 4 / operator-directed)

This is intentionally NOT self-fixed in this plan: `internal/dispatch/podjob/jobspec.go` is
a shared, foundational file used by EVERY dispatch across the whole system (every level,
every role), and `cmd/credproxy/main.go` sits on the credential/security boundary
(CLAUDE.md: "LLM API traffic already terminates at the localhost credproxy sidecar... and
never crosses the pod network boundary" — a deliberate security property). A same-session fix
under time pressure to a file this central, without the normal plan/review/verify cycle, is
exactly the kind of rushed change this project's own doctrine warns against.

Two candidate fix shapes for a follow-up gap-closure plan to evaluate (not a decision made
here):

- **(a) Switch the credproxy `ReadinessProbe` (and add a matching `StartupProbe`) from
  `TCPSocketAction` to `ExecAction`** (e.g. `exec: command: ["/credproxy", "-check-ready"]`
  or a minimal `nc -z 127.0.0.1 8443` / a tiny purpose-built healthcheck subcommand) — `Exec`
  probes run via the container runtime's exec mechanism, which attaches to the target
  container's own network namespace, so they CAN reach a loopback-only bind. Adding a
  `StartupProbe` with this exec check would correctly gate the main container's start on
  credproxy's real readiness, closing the race, without changing credproxy's deliberate
  loopback-only bind (preserves the security property).
- **(b) Revive the dead `TIDE_PROXY_LISTEN` config** (either wire it into
  `cmd/credproxy/main.go` via `os.Getenv`, or remove the unused env var from `jobspec.go` if
  the loopback-only bind is intentionally fixed/non-configurable) — this is a smaller,
  independent cleanup regardless of which probe-type fix is chosen; leaving dead
  Job-spec-authored env vars that the binary silently ignores is itself worth closing.

Either fix should land with a live billable re-proof under artificially-induced contention
(e.g. a `stress`/`yes` loop on the kind node, or simply re-running this plan's own fixture)
to confirm the race is actually closed, not just theoretically addressed.

## Evidence

- `internal/dispatch/podjob/jobspec.go:498-566` (credproxy container spec, ReadinessProbe,
  `TIDE_PROXY_LISTEN` env, no StartupProbe)
- `cmd/credproxy/main.go:60-66,128,144,153` (`--listen-addr` flag, default
  `"127.0.0.1:8443"`, never reads `TIDE_PROXY_LISTEN`)
- Live pod evidence (multiple laps, `tide-tournament-fixture` namespace,
  `tide-test` kind cluster, this session): subagent `state.terminated` showing
  `exitCode:1`, `"reason":"claude exit 1: "`, `inputTokens:0`; credproxy's own log showing
  successful bind followed by clean shutdown; pod events showing the Unhealthy/Killing
  sequence. Full lap-by-lap detail in
  `.planning/phases/61-tournament-selection-cost-gated-opt-in/61-08-billable-proof/RESULT.md`.

## Closure (2026-08-13, v1.0.10 milestone-close triage)

Fix verified landed at HEAD: readiness and startup probes are now exec `credproxy -check-ready` (internal/dispatch/podjob/jobspec.go:561,581), which dials --listen-addr in-container — the root fix for the TCPSocketAction-on-pod-IP vs loopback-only-bind race this session diagnosed.
