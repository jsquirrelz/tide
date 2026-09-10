---
status: complete
---

# Hardening verification

Implemented command/file write isolation, rejected obsolete credential fields, repaired acceptance configuration and added TLS CONNECT regression coverage. The revised zero-cost acceptance wrapper passed end to end; all hardening changes are locally committed.

## Verified

- A pre-fix local probe replaced the `.git` pointer through `write_file`; the regression now refuses it. File writes also resist parent symlinks and hard-link aliasing.
- Bubblewrap restricts command writes and Git metadata, hides proc, isolates PID lifetime and fails startup before model construction when unsupported. Trusted checkout/commit/publication remain outside the command sandbox.
- The actual image passed adversarial tests in Docker and a non-root Kind pod: sibling evidence/runtime/Git mutations denied; background children removed after success and timeout; normal task writes, shared-branch finalization and a staged Go test succeeded.
- A dedicated Kind Kubernetes 1.33.7 cluster with Cilium 1.20.1 passed the rendered TIDE policy plus actual credential-sidecar → Squid CONNECT → fake TLS inference path. An unapproved proxy destination failed; direct access to the otherwise reachable upstream timed out while DNS worked. The cluster was removed afterward.
- Real API-server regressions failed before the credential CEL changes, then passed. Existing stored Projects are not automatically migrated; documentation names the replacement fields.
- `make lint-fix`: zero issues. `make test`: exit 0, including controller (75.227s) and credential-proxy tests. TLS tests preserve default transport and verify hostname/certificates, with an explicit test trust root for macOS portability.
- `make test-langgraph-verifier`: 460 passed (16.80s). Portable unit tests use a test-only sandbox seam; real container probes provide enforcement evidence.
- Manifest generation, Helm regeneration/lint/render, shell checks and three offline acceptance regressions passed. CI checks the image inventory against the release matrix. Actionlint passed after fixing an existing command substitution in the chart-drift diagnostic.

## Scope and findings

Acceptance now derives image tags from chart appVersion, loads all nine images, builds the checkout by default, uses a private temporary kubeconfig, and provisions both sample namespaces consistently. API/Git Secret names match the sample and values stay out of process arguments. The obsolete provider scaffold was replaced with a bounded standalone Go workload.

New findings: direct `.git` overwrite, paid-path missing resources/incorrect Secret, namespace/proc compatibility, and CI diagnostic command substitution. These are fixed or documented as runtime constraints. Unbounded command-output capture remains an open resource-control follow-up (F-20).

No cloud account operations, deployment to shared clusters, paid model calls, git pushes or private deployment references were used. Local Docker proof required a seccomp exception for that disposable container; the Kind pod passed without a pod override or added capabilities. Other node policies and proc-dependent tools still need compatibility validation. Accepted memory/gateway identity isolation and live model conformance remain separate implementation gates.

## Commits

- `e3ed8dcb`: command sandbox, safe file writes, regression probes and runtime requirements.
- `99a15bc7`: credential admission and generated CRDs/chart.
- `3923e120`: real TLS CONNECT allow/deny tests.
- `355eaf48`: acceptance inventory, workload, namespace bootstrap, CI checks and operator guidance.

## Acceptance result and remaining gates

- Revised zero-cost wrapper: exit 0, Project `Complete`, all ten orchestration Jobs succeeded. Built/loaded all nine release images from the checkout. Local evidence is retained under the ignored `.acceptance-runs/` directory. The dedicated acceptance cluster was removed after inspection.
- The final reporter/push bootstrap addition was separately applied successfully in a fresh namespace on that disposable cluster, with no Project or model calls. Script syntax, ShellCheck and offline regression tests passed afterward. The final dashboard port-forward diagnostic now targets service port 80.
- Paid acceptance of the revised large workload is intentionally not run. Real-model quality/cost, arbitrary tool compatibility, gateway/memory authorization and production node policy remain separate gates.
- Added-line/new-file privacy and whitespace checks passed. No generated artifact was edited by hand; no chart defaults changed. User-owned untracked files were untouched.
