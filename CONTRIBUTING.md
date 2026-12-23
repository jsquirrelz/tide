# Contributing to TIDE

**Audience:** Outside contributors to TIDE — engineers picking up issues, sending PRs, or scaffolding a local dev environment for the first time.

**Status:** v1.0 — covers the prerequisites, dev workflow, and PR conventions for the v1.0 release. Updated as the project's tooling evolves.

**Scope of this doc:**

- Prerequisites (Go, kubebuilder, kind, helm, Docker)
- Development workflow (`make test`, `make test-int`, `make test-e2e-kind`, `make lint`)
- Branch naming conventions
- Commit message conventions (Conventional Commits)
- DCO signoff (`git commit -s`)
- Pull request template
- Issue triage

## Prerequisites

The toolchain pins come from `CLAUDE.md` §"Technology Stack". Install them yourself — TIDE does not vendor toolchain binaries.

- **Go 1.26.x** — verify with `go version`. Install via `brew install go` (macOS) or your distro's package manager (Linux). Windows contributors use WSL2.
- **kubebuilder v4.14.0** — `brew install kubebuilder`. Required by `make manifests` and `make generate`.
- **kind v0.31.0** — `brew install kind`. Required by `make test-int` and `make test-e2e-kind` (Layer B kind tier).
- **Helm 3.16.x** — `brew install helm`. Required by `make helm` and any chart-render or chart-install step.
- **Docker** (or a compatible runtime: podman, nerdctl) — required to build container images and feed `kind load docker-image`.

A working `kubectl` on the path is also assumed for envtest setup and cluster interactions.

## Development workflow

The canonical targets cover the test pyramid. Use them so CI and local runs converge.

- `make test-fast` — the default edit loop. One build compiles every test package (without linking) and links the controller and envtest suites, then every per-push group runs concurrently, longest measured wall first, while the running groups' measured cores stay within twice the host's logical CPUs (`TEST_FAST_CPUS` overrides the budget): the controller Ginkgo suite under `ginkgo --procs=4` apart from the plain controller tests, the envtest suite under `ginkgo --procs=3`, Stage, unit, Native Git, `go vet`, the verifier suite in six pytest shards, and the dashboard tests. It prints each group's wall time and CPU seconds and the total; its exit status is the gate. It leaves out race runs, the Kind tier, Ginkgo specs labelled `heavy`, the leader-election spec and the slowest plain protocol tests named in `FULL_GATE_TESTS` (`hack/scripts/run_test_fast.py`), which the full gate keeps. Rejected: one budget of the host's cores, because groups wait on API servers, child processes and timers and the long Stage and controller groups queued for over seven minutes. The qualification drivers' offline tests (every `scripts/stage-*` directory, `hack/qualification` and `hack/scripts`) run apart as `make test-drivers`, which CI runs on every pull request. Rejected: running them as test-fast groups, because their real `helm`, `git` and `go` children hold deadlines that the loop's saturated host exhausted, failing every shard and stretching the loop past ten minutes. Name groups with `TEST_FAST_GROUPS` (for example `controller worker`). Rejected: `pytest-xdist`, because the existing shard helper needs no new dependency.
- `make test` — TEST-01 unit and controller helper tests, with the existing 360s package watchdog. CI measures `make test-only` against a 300s wall budget after preparation.
- `make test-int-fast` — all nine TEST-02 groups: existing Layer A envtest (10m watchdog), Stage Git protocols, native Git worktree/reference protocols, native financial protocols, Stage lifecycle controller protocols, outcome admission/activation, outcome completion/settlement/deletion, Task controller protocols, and the complete controller API suite (20m watchdog per group). Includes heavy and leader-election specs; requires no Kind cluster. Each group also has its own CI matrix job, with no flake retries. `hack/scripts/run_int_fast.py` runs each group's own make target after one build step that compiles, vets and links every TEST-02 package: the controller API suite first and the others beside it, longest first, three groups at a time (`INT_FAST_LANES` overrides it; 449 s on a quiet host against 590 s for two); it prints each group's wall time and CPU seconds, and its exit status is the gate. The envtest and controller API suites run under `ginkgo --procs=$(GINKGO_PROCS)`, half the logical CPUs by default, each process with its own envtest API server: on a 6-core, 12-thread Mac the controller suite took 625 s in one process and 278 s in six. Rejected: one process for the controller suite, which alone exceeds ten minutes; running the groups serially, which took 1,203 s; and starting all nine at once within twice the logical CPUs, which took 758 to 835 s with load averages over 300 and an envtest API server that failed to start in time.
- `make verify-test-tiers` — inventory every top-level Go test without starting fixtures and verify that the actual Makefile selectors assign each test exactly once across TEST-01 and TEST-02. Missing, duplicate, or empty groups fail, as does an incomplete CI matrix.
- `make test-int` — all TEST-02 groups plus Layer B Kind. Requires Docker + a dedicated Kind cluster; existing Layer B deadlines are `INTEGRATION_TIMEOUT=5700s` and `KIND_GO_TEST_TIMEOUT=90m`.
- `make test-e2e-kind` — Phase 4 dashboard + gate-flow + tail kind E2E. Builds + helm-installs the chart against a dedicated kind cluster.
- `make lint` — golangci-lint plus the DAG / dispatch / provider import firewalls and TIDE's custom analyzers (crosspool, providerfirewall, metric-cardinality).

Iterate with `make test-fast`. The full gate is what CI runs: `make test`, `make test-int-fast`, `make verify-test-tiers`, `make test-drivers`, `make lint` and `make test-langgraph-verifier`, plus `make test-int-kind` nightly and `make test-stage-race` for Stage changes. Run it before sending a PR. CI runs these checks on pull requests; the heavier Kind integration and E2E suites run nightly and on demand.

For Stage changes, `make test-stage-race` runs the Stage package and all
`TestStage` and `TestNative` controller tests under the race detector, once each,
at the same time in two containers. The containers share the Docker VM's CPUs
and split its free memory: the VM's total less what running containers use and
0.5 GiB of headroom, at most 4 GiB per group. If a group would get under 2 GiB,
the groups run one after the other with 4 GiB each, and the summary says so.
Serially the groups take about 13 minutes (about 2,600 and 3,600 CPU seconds on a
6-core, 12-thread Mac); at once they took 589 s. Rejected: one container for both
groups, which merges their logs, and fixed per-container limits, which
overcommit the VM when other containers hold part of it.
This optional check needs Python 3, Docker and GNU `timeout` or `gtimeout`. Both
groups run on `linux/amd64` in the shipping Go builder image, offline and
against a read-only checkout, because the macOS race runtime can crash forked
`git` processes before they start. The selected controller tests use fake
clients, so the container needs no envtest binaries. Set `STAGE_RACE_SERIAL=1`
to run the containers one after the other, or `STAGE_RACE_HOST=1` to run both
groups serially on the host. Allow up to 25 minutes per group, including the
20-minute Go test deadline. Both groups run to the end even if one fails. Each invocation prints its directory under
`.acceptance-runs/` with live JSONL logs, stderr and a `summary.txt` listing
skipped tests and the first error per failing group.

## Branch naming

Use a typed prefix that matches the change shape:

- `feat/<short-name>` — new feature, new CRD field, new reconciler path.
- `fix/<short-name>` — bug fix or regression repair.
- `docs/<short-name>` — documentation-only change (no code touched).
- `refactor/<short-name>` — non-functional code reshape (no behavior change, no public-API change).

The short-name is kebab-case and limited to one line — for example, `feat/per-namespace-rolebinding` or `fix/lease-renewal-clock`.

## Commit messages

TIDE uses [Conventional Commits](https://www.conventionalcommits.org/). Use a typed prefix that mirrors the branch-naming verb:

- `feat(scope): description` — adds capability.
- `fix(scope): description` — repairs a defect.
- `docs(scope): description` — documentation-only.
- `chore(scope): description` — tooling, build, or housekeeping (no production behavior change).

The `scope` field is the rough subsystem (`controller`, `dashboard`, `chart`, `cli`, `api`, `dispatch`, `git`, …). Keep the subject line under 72 characters; put detail in the body.

## DCO signoff

All commits must carry the `Signed-off-by:` trailer that the [Developer Certificate of Origin](https://developercertificate.org/) requires. The simplest way is to let git add it for you:

```
git commit -s -m "feat(controller): wire per-namespace rolebinding"
```

The `-s` flag appends `Signed-off-by: Your Name <your@email>` to the commit message using `git config user.name` and `git config user.email`. CI rejects commits without DCO signoff.

## Pull request template

Every PR description should contain three things:

- **Linked issue** — the GitHub issue (or `.planning/`-tracked work item) this PR closes. Use `Closes #N` / `Fixes #N` so the merge auto-closes the issue.
- **Test plan** — which test command proves this works (`make test`, `make test-int`, a targeted `go test ./...`), plus any manual verification the reviewer should repeat.
- **Breaking change?** — explicitly call out CRD schema changes, public API surface changes, Helm value renames/removals, and RBAC scope changes. If the answer is "no," say so — silence reads as "unclear."

## Issue triage

When opening an issue, route it to the right surface:

- **Bugs** — include a reproduction recipe plus the relevant `kubectl get/describe/logs` output (controller logs at `kubectl logs -n tide-system deploy/tide-controller-manager`, CRD status at `kubectl get <crd> <name> -o yaml`). Without observed output, bug reports are not actionable.
- **Feature requests** — reference the v1.x section of `.planning/REQUIREMENTS.md` if your request is already on the roadmap; otherwise describe the operator-facing outcome you want.
- **Questions** — open a [GitHub Discussion](https://github.com/jsquirrelz/tide/discussions), not an Issue. Issues are for actionable, trackable work; questions are conversation.
