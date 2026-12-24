# CLAUDE.md

Guidance for Claude Code in this repository. Global working rules (observe first, execute obvious non-destructive steps, verify before claiming, stop brute-forcing) live in `~/.claude/CLAUDE.md`; this file adds only what is specific to TIDE.

## What TIDE is

A Kubernetes-native orchestrator for agentic coding work. A human applies a `Project` (outcome prompt, target repository, credentials); TIDE plans and executes it through dispatched subagent Jobs, integrates the results on a run branch, verifies them independently, and accounts for every provider charge.

**The current model is Stages:** `Project → Stage → optional nested Stages → Tasks`. A Stage is a durable, bounded outcome with context, acceptance criteria, policies and owned work. Dependency edges, not depth, decide ordering and permit parallel execution. Behavior follows declared capabilities and policies, never an implicit depth number. Approval, completion, verification, integration and acceptance stay distinct facts.

Specs, in order of authority: `docs/design/tide-reimagined/stage-adoption-spec.md` (decision and vocabulary), `stage-contract.md` (API, identity, admission), `stage-schema.md` (policy, status and action members). Current results: `current-acceptance.md` (the matrix) and `adoption-record.md` (evidence and history). The older Milestone → Phase → Plan → Task → Wave model was removed; see `legacy-hierarchy-removal.md`.

## Fixed contracts and confirm-first actions

Always confirm or refuse first:

- **Edits to `charts/tide/values.yaml`** — a fixed contract; the binary catches up to the chart, never the reverse. Chart templates are generated: change `hack/helm/augment-tide-chart.sh` and run `make helm`; the pre-commit hook rejects hand edits under `charts/` that a fresh `make helm` would not reproduce.
- `git push` of any kind, `git push --force`, history rewrites, `git reset --hard` outside a worktree's own correction.
- `kind delete cluster` outside an explicit clean-rerun sequence.
- `rm -rf` on `.git/`, `.planning/`, `.claude/` or anything holding uncommitted work.
- Production deployment is a separate, explicit decision. The chart enables `stageAdmissionEnabled` and `stageDispatchEnabled` by default; setting either false pauses Stage work and never rolls back to the removed hierarchy, which has no runtime to return to.
- `kubectl delete crd` of the retained Milestone, Phase, Plan or Wave CRDs: it deletes every stored object of those kinds, irreversibly.

## Conventions

- **API group `tideproject.k8s`** (deliberate made-up TLD), sole served version `v1alpha3`. Never `tide.io`. Scaffold kinds and webhooks with Kubebuilder; never hand-write generated CRDs, DeepCopy code or `PROJECT` entries.
- **Identity is UID-checked.** References carry `{kind, name, uid}` and are checked against actual objects; a same-name object with a different UID is a different scope.
- **LLM-authored child specs and Stage proposals are JSON** (`runtime.RawExtension`). Robustness lives in the parser and prompt, not a format change.
- **Fail closed.** Unknown role, unparseable verdict, missing envelope or unverifiable evidence resolves to the safe terminal state, never a silent success.
- **Cross-language wire parity is pinned by one Go-emitted golden** in `pkg/dispatch/testdata/`, read by both `go test` and pytest. When Go validates a field the Python worker emits, a golden or test must cover the worker's side too.
- **Defects land RED-first**: a test reproducing the incident precedes the fix, the fix goes in at the root, and the test is proven by mutation (revert the fix, see RED).
- **Extend existing test tables and files; don't fork them.**
- **Expected holds are typed outcomes, not errors.** Declare a hold with `stage.Wait(reason, after, err)` (it clears by itself and is polled) or `stage.Park(reason, err)` (an exhausted window, attempt bound or settled budget that only an operator or watched change clears) and return it. The Stage and Task reconcilers end through one exit (`reconcileExit`): an outcome alone, through single-cause wraps and joins, becomes a requeue with no error, so controller-runtime's exponential error backoff never delays it; an outcome joined with any other failure stays an error. Lasting outcomes (10 s or longer, and parked ones) are published as the object's `Waiting` condition with the reason slug. Lease contention is `LeaseContended` and retries after one second. Never swallow a hold into `nil` at a call site: the exit cannot see it.
- **Prompt-template byte ratchets are strict** for the planner and executor templates: trim a template, update its ratchet in the same commit.
- `go test -run` silently passes on zero matches, and a filename ending in a GOOS/GOARCH suffix (`_arm_test.go`, `_linux_test.go`) never compiles. Grep test names before citing them; check `go list -f '{{.IgnoredGoFiles}}'` when a new test passes without running.
- Commits carry no attribution trailer.

## Verification

- **Fast loop:** `make test-fast` runs every per-push group concurrently within twice the host's logical CPUs of measured cost (`TEST_FAST_CPUS` overrides), prints each group's wall time, CPU seconds and the total, and its exit status is the gate. It omits race runs, the kind tier, Ginkgo specs labelled `heavy` (controller and envtest), the leader-election spec and the plain tests in `FULL_GATE_TESTS`; label or list a new multi-minute test the same way. `TEST_FAST_GROUPS="controller worker"` narrows it.
- **Full gate:** CI — `make test-only` (TEST-01), the nine TEST-02 targets (`make test-int-fast` runs them three at a time, the controller API suite first, including heavy and leader-election specs in `test-controller-api`; it and `test-envtest` run under `ginkgo --procs=$(GINKGO_PROCS)`, half the logical CPUs by default), `make test-langgraph-verifier`, and nightly `make test-int-kind`; add `make test-stage-race` for Stage changes. Run the full gate before declaring a change done; `make test-fast` is the edit loop.
- `make lint` uses the custom `bin/golangci-lint` (it carries the `logcheck` plugin); the bare versioned binary fails. A shared lint cache can report stale findings: confirm with a fresh `GOLANGCI_LINT_CACHE`.
- `make test-stage-race` runs the uncached Stage race group and the Stage/Native controller race group at once, each in its own pinned Linux builder container (the macOS race runtime crashes forked git children); the selected controller tests use fake clients, not envtest. The containers share the Docker VM's CPUs and split its free memory (total minus running containers and a 0.5 GiB headroom, at most 4 GiB each); under 2 GiB per group it falls back to serial and says so. `STAGE_RACE_SERIAL=1` forces serial containers, `STAGE_RACE_HOST=1` runs both serially on the host. Run it on a quiet host; a real-clock time window in a test fails under the doubled load, so put such fixtures on an injected stepped clock.
- `make test-int-kind` exit status is the gate, not the Ginkgo summary: the package also holds plain Go tests (Helm template contracts). Read `MAKE_EXIT` and `grep -nE '^--- FAIL|^FAIL\s'`. Never run it alongside another kind cluster.
- `make verify-import-firewall verify-dispatch-imports` must stay clean; credproxy must not import controller-runtime.
- Verifier worker tests: `cmd/tide-langgraph-verifier/.venv/bin/python -m pytest -q verifier/tests`; `make test-fast TEST_FAST_GROUPS=worker` runs them in six shards.

## Live qualification

Drivers live in `scripts/stage-qualification-*` and `scripts/stage-rollback-qualification/` (stdlib Python, offline unit tests beside each). Despite its name, the latter qualifies reviewed import and the operator pause; no legacy mode exists to roll back to. Rules learned the hard way:

- Reverify cluster ownership (node container ID and node UID) before any live run; never trust a name.
- Run up to three live passes at once, each in its own namespace and Helm release. Every cluster-scoped object is named after the release, and a namespace name must contain `tide` and stay at most 40 characters. Pair a timing-sensitive procedure (A10 interruptions, A08's drain window) with a light neighbour. Watch node memory (`docker stats`), `MemoryPressure` and manager restarts. Never overlap image swaps, `make test-int-kind` or `make test-stage-race` with live passes.
- Build shipping images from a `git archive` of the commit under test, pin them by digest, and import them onto the node. Remove superseded images with `crictl rmi <configID>`; `ctr images rm <name>` leaves the CRI's `sha256:<configID>` alias and every unpacked layer.
- A failed procedure must keep its manager log and objects before later procedures restart the manager.
- Every new loop-closing path gets one live billable proof within the authorized budget; evidence informs, the human decides.
- Track and clean up every temporary Docker, kind and scratch resource you create; preserve anything of uncertain ownership.

## Stack

Go 1.26 · controller-runtime · Kubebuilder · Kubernetes ≥ 1.33 (CEL validation) · Helm 3 · Ginkgo/Gomega + envtest · kind · go-git v5 · logr + zap · prometheus/client_golang · OpenTelemetry with OpenInference span attributes · chi as a `manager.Runnable` · React 18 + TypeScript dashboard (React Flow, Tailwind v4, SSE). Never bump `k8s.io/*` independently of controller-runtime. Pin kind node images by `@sha256`.

The subagent runtime is the unified LangGraph image (`cmd/tide-langgraph-verifier`), which resolves its model through `init_chat_model`; provider selection is configuration gated by conformance records and `enabledVendors`. Never hard-code one LLM provider, git host or auth model in the controller; provider specifics live behind the credproxy route table (`internal/credproxy/providers.go`). Write prompts for literal instruction-following: state the scope of a directive explicitly, and prompt verify stages for coverage plus severity rather than conservatism.

## Architecture

- `api/v1alpha3/` — CRD types: Project, Stage, Task, the System-loop kinds and shared types.
- `internal/stage/` — Stage admission, plans and proposals, the Project admission Lease, settlement, rescope/cull/resume, outcome and check inputs.
- `internal/controller/stage_*.go` — the Stage, Stage Task and Stage outcome reconcilers; `project_controller.go` and `task_controller.go` reconcile Stage Projects and Tasks and refuse removed-hierarchy objects.
- `internal/credproxy/` + `cmd/credproxy/` — provider-credential relay inside each dispatch pod.
- `pkg/dispatch/` — the EnvelopeIn/EnvelopeOut wire contract shared by Go and Python; `pkg/git/` — integration and retained refs.
- `cmd/tide/` — the CLI (`resume`, `rescope`, `cull`, `watch`, …; see `docs/cli.md`); `cmd/manager/`; `cmd/dashboard/` serves the read-only workbench (embedded build; never hand-edit `embed/dist`).
- `cmd/tide-push/` — the in-namespace helper Job (clone and push); Stages create child objects in the controller.

Voice in docs is tight and declarative. When a doc argues a design choice, record the rejected alternatives, not just the winner.
