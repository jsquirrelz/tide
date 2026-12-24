# Learnings for TIDE: swarms, verification and memory

Reviewed 2026-09-10 UTC. This review combines the two requested articles, a local self-improvement audit and current TIDE source. External results are evidence for experiments, not measurements of TIDE. Private audit details, identifiers and copied business examples are intentionally absent.

## What the sources support

**Cursor, July 20, 2026.** Its swarm experiments suggest a strong planner can make cheaper workers useful, but model combinations and task decomposition matter more than a universal cheap-worker rule. Explicit ownership and shared decisions reduce incompatible implementations. It also describes reviewer separation, compact project guidance and tests withheld from builders. The useful economic unit includes the whole swarm. This is a vendor's limited experiment, not a complete model-pair comparison or independent proof of TIDE quality. [Agent swarm model economics](https://cursor.com/blog/agent-swarm-model-economics).

**Bun, July 8, 2026.** The rewrite account favors eliminating bug classes structurally, keeping stable behavior tests while changing implementation, using independent review contexts, fixing workflows that repeatedly generate defects, and testing release behavior across platforms. Build success can conceal stubs; merges and activity do not establish release readiness. These lessons support better contracts and verification in TIDE. They do not justify rewriting a Go Kubernetes operator in Rust or importing the article's agent count. [Bun in Rust](https://bun.com/blog/bun-in-rust).

**Local audit.** Reviewed the lab's overview, loop conventions, synthesis, improvement plan, experiment templates, verification/re-measurement records, handoff artifacts and memory-identity diagnostic. The strongest transferable lessons concern evidence quality: installed capability is not observed use; a review-ready artifact is not a wired runtime path; missing telemetry is not proof of missing behavior. A memory-fragmentation hypothesis was corrected when worktrees were found to share parent-repository memory. Several experiments had pending measurement windows. Neither their outcomes nor claimed productivity gains should be treated as established. Use stable identity and re-measure premises before changing the architecture.

## Decisions mapped to this repository

The recommendations below are deductions from those sources and TIDE's existing implementation, rather than further claims about the articles' systems.

| Priority | Incorporate | Concrete TIDE change / evidence |
| --- | --- | --- |
| Now | Keep release claims tied to the shipped path | Release docs now identify source 0.0.11; CI duplication and two cache/reconciliation test races were fixed first. Published artifacts and live model gates remain distinct from local source checks. |
| Now | Prevent silent fallback at configuration boundaries | Invalid credential-proxy overrides now fail at startup, including routes with no key. Explicit endpoint selection must not silently become a public-provider call. |
| Next | Treat cost as cost per verified outcome | Endpoint experiments count planning, execution, independent verification, retries, repair, MCP/memory work and idle inference capacity. Token price and successful HTTP responses alone cannot pick a production model. |
| Next | Scope shared decisions and ownership before fan-out | Extend the bounded envelope/context contract with decision references, owned paths, interface/schema digests and dependencies. Use existing Stage and Task dependency edges; do not add an unrestricted recursive swarm scheduler. |
| Next | Verify with independent evidence | Keep deterministic failures dominant over LLM judgments. Use protected, held-out behavior fixtures and record test inventory, executed/skipped counts, revision, configuration and artifact digest. Audit the measurements as well as the implementation. |
| Next | Capture handoffs at structural boundaries | Produce a small handoff at Task completion, verification feedback and recovery. Store artifacts/evidence/blockers/next action; retrieve details on demand. Do not require the model to remember a ceremonial shutdown prompt. |
| Next | Separate knowledge from authority | Project memory accepts observations and proposals. Validated procedures require experiments and promotion through the existing System loop. Retrieved content cannot change credentials, tool grants or correctness policy. |
| Next | Make isolation enforceable | `cwd` plus a shell does not confine an executor to its worktree. Keep trusted memory and evidence outside writable Project mounts; test tampering and network denial in real containers. See F-12. |
| Later, measured | Use model heterogeneity deliberately | Compare a frontier planner with smaller executors at fixed tasks, budgets and verification. Retain a stronger verifier where experiments support it. Promote per-role configurations using existing candidates/experiments, not a global cheapest-model switch. |
| Later, measured | Address shared-file contention | Large controller/runtime files are maintenance and merge-contention candidates. Extract cohesive pure resolvers or helpers when a second consumer or concrete conflict justifies it; keep behavioral fixtures stable through refactors. File size alone is not proof of a bug. |
| Later, measured | Add specialist review lenses | Where defect data warrants it, use bounded independent reviews for correctness, isolation and operational behavior. Count their resource/spend reservations. More reviewers are not automatically better. |
| Defer | Recursive harness grammar, automatic prompt rewriting, graph memory, custom VCS | Existing dispatch, fan-out/reduce, gates, PVC artifacts and System experiments already supply the relevant primitives. Additional abstraction needs a demonstrated second use and workload evidence. |

Relevant source seams: `pkg/dispatch/envelope.go`, `internal/dispatch/podjob/jobspec.go`, `internal/systemloop/`, `internal/controller/task_controller.go`, and `cmd/tide-langgraph-verifier/verifier/{agent,tools,__main__}.py`. The [MCP/memory design](mcp-memory-design.md) and [inference plan](inference-endpoints.md) turn the next items into interfaces and release gates. The [findings register](development-findings.md) distinguishes fixed defects from design risks.

## Evaluation contract to adopt

Each experiment should carry the following small record alongside the existing candidate/experiment artifacts. This is a proposed extension, not a new CRD or a claim that all fields already ship:

| Field | Meaning |
| --- | --- |
| Hypothesis and intervention | One change class whose effect can be attributed: endpoint, model mix, retrieval policy or prompt. Routine correctness fixes do not need to wait for an experiment. |
| Baseline identity | Source revision, image/runtime/model revisions, endpoint/provider selection, tool catalog digest, memory snapshot and test-suite digest. |
| Workload and budget | Fixed held-out tasks, parallelism, context/output limits, total spend/resource cap and evaluation window. |
| Outcome evidence | Independently executed behavior tests, accepted artifacts and declared failure/skip counts. A file called `PASS` is not evidence by itself. |
| Guard metrics | False success, cross-scope access, recurrent bugs, p95 time, total cost, peak memory, tool/context overhead and human repair. |
| Attribution limits | Sample size, paired runs, variance, missing telemetry and confounds such as model/provider changes. |
| Decision and rollback | KEEP / REVERT / EXTEND / INCONCLUSIVE, evidence reference, promoted digest and exact previous value. Human approval remains authoritative. |

Measure actual tool execution and useful recall, not just installed tool count or stored memory volume. Treat an unused tool as a candidate for investigation, not automatic removal. Compare a compact index plus on-demand reads with eager context loading. Measure startup tokens and latency before introducing a second catalog or retrieval layer.

A retained lesson should name a concrete failure class, applicability and counter-evidence. Expire or supersede it when its premise changes. Successful recovery from a bad assumption is useful learning; preserving the bad assumption as permanent memory is not.
