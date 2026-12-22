# TIDE Samples

**Audience:** Operators trying TIDE end-to-end against three cost tiers.

**Status:** Three cost-spectrum samples (D-B1), all Stage Projects
(`topologyMode: stages`). The manager must watch the sample's namespace
(`controllerManager.manager.env.watchNamespace`); a paused manager
(`stageAdmissionEnabled` or `stageDispatchEnabled` false) holds the sample at
`StageReady=False/StageRuntimeUnavailable`; see
[docs/project-authoring.md](../../docs/project-authoring.md#new-stage-projects).

**Scope of this doc:**

- Cost-spectrum overview for first-time operators
- Per-sample cost / LLM / target / run summary
- Forward link to `docs/project-authoring.md` for the field-by-field walkthrough

## Cost spectrum

The three samples are ordered by the discriminator new operators care about
most — cost. Start with **small** ($0, no API key needed) before paying a cent,
then graduate to **medium** for real LLM-driven Stage planning against a local-only
remote, then to **large** for the full v1 acceptance ritual on this TIDE repo.

| Sample            | Cost  | LLM                       | Target                                              | Run with                                                |
| ----------------- | ----- | ------------------------- | --------------------------------------------------- | ------------------------------------------------------- |
| [small](small/)   | $0    | stub-subagent (canned)    | non-routable `https://git.example.internal` sentinel (ignored by stub) | `kubectl apply -f examples/projects/small/`             |
| [medium](medium/) | ~$5   | Claude (cheap model)      | in-cluster `http://` git remote (git-http-server Service)              | apply namespace + PVCs + init Job + git-http-server + project.yaml (see medium/README) |
| [large](large/)   | ~$25  | Claude (real model)       | THIS TIDE repo (`github.com/jsquirrelz/tide.git`)   | no runner yet (see large/README)                         |

**small** is the `make dry-run-v1` target (DIST-05) — $0, stub-subagent canned
envelopes, repeatable without burning API quota. The stub-subagent ignores
`targetRepo` entirely, so the RFC 2606 sentinel `https://git.example.internal/stub/no-such-repo.git`
value is load-bearing-by-virtue-of-being-ignored: the smoke test exercises the K8s
plumbing (CRD admission, controller wiring, status conditions) without any
network or LLM cost.

**medium** is the first taste of real LLM-driven Stage planning. The sample applies a
PVC + init Job (driven by `cmd/tide-demo-init`, plan 05-12) which bootstraps a
bare git repository from `examples/tide-demo-fixture/`, then an in-cluster HTTP
git server (`git-http-server` Deployment) serves that repo over `http://` inside
the cluster. TIDE clones from that in-cluster remote, plans, commits artifacts
back, and pushes — using the same pure-Go HTTP transport as production HTTPS.
Zero external dependencies.

**large** asks the LangGraph runtime to author a standalone Go task-summary
command with validation and tests. It targets this TIDE repository, uses a
single bounded scope and a $25 cap without bypass. Its former runner
(`make acceptance-v1`) targeted the removed hierarchy and was deleted; the
workload awaits a Stage acceptance runner and a paid end-to-end run.

## Prerequisites by sample

| Sample | kind cluster | TIDE charts installed | ANTHROPIC_API_KEY Secret | git push creds Secret |
| ------ | ------------ | --------------------- | ------------------------ | --------------------- |
| small  | yes          | yes                   | no                       | no                    |
| medium | yes          | yes                   | yes                      | no (anonymous in-cluster http://) |
| large  | yes          | yes                   | yes                      | yes (GitHub PAT)      |

See [docs/INSTALL.md](../../docs/INSTALL.md) for the cluster + chart install
recipe and [docs/project-authoring.md](../../docs/project-authoring.md) for
the per-field walkthrough of `Project.Spec`.

## A note on namespaces

Each sample lives in its own namespace: `tide-sample-small`,
`tide-sample-medium`, `tide-sample-large`. These are deliberately distinct
from the `tide-samples` (plural) kubebuilder fixture namespace — the two paths
serve different audiences and never share resources.
