# TIDE

[![CI](https://github.com/jsquirrelz/tide/actions/workflows/ci.yaml/badge.svg)](https://github.com/jsquirrelz/tide/actions/workflows/ci.yaml)
[![Release](https://github.com/jsquirrelz/tide/actions/workflows/release.yaml/badge.svg)](https://github.com/jsquirrelz/tide/actions/workflows/release.yaml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

TIDE is a Kubernetes-native control plane for autonomous coding work. It turns an outcome into a tree of Stages and Tasks, dispatches subagents as their dependencies are accepted, verifies results independently, tracks cost, and pushes reviewable run branches.

TIDE stands for **Topologically-Indexed Dependency Execution**. The important part is practical: work is ordered by declared dependencies, not by prose, convention, or a single long prompt.

The current source release version is **0.0.11** (chart and image tags). Historical
`v1.0.x` release records predate the version-number restart; they remain design
and verification history. See [release guidance](docs/releasing.md) for publication checks.

## Why TIDE

TIDE is built for agentic software work that is too large, too expensive, or too risky to hand to one context window.

- **Explicit dependency graph.** A Stage Project contains nested Stages and executable Tasks. Planning prerequisites and execution dependencies determine which work is ready.
- **Parallelism without guessing.** Work with no unaccepted dependency can run concurrently. Dependency edges, not depth, decide ordering.
- **Reviewable artifacts.** Each Stage revision pins its plan, children and acceptance criteria in Git. Tasks produce diffs. Approval binds to the exact revision a human reviewed.
- **Kubernetes operational model.** TIDE ships as CRDs, controllers, Jobs, RBAC, Helm charts, a read-only dashboard, and a kubeconfig-native CLI.
- **Cost and safety controls.** Real LLM runs support budget caps, Stage and Task model selection, Stage approval, secret-mounted credentials, gitleaks scanning, and push-to-run-branch behavior.
- **Reviewed reuse.** `tide stage-import` starts a new Stage Project from retained work after a human reviews the mapping. Nothing is copied as approved or accepted.

## How It Works

For a new [Stage Project](docs/project-authoring.md#new-stage-projects), set
`spec.topologyMode: stages`. Each Stage describes an outcome and admits a
revision of its children. An executor produces candidate changes. Independent
checks and retained evidence determine whether a Task or Stage can be accepted.
The read-only workbench can show the selected
revision and the operator command needed to approve it.

Stages are the only model. The chart enables Stage admission and dispatch by
default (`stageAdmissionEnabled`, `stageDispatchEnabled`; set either false to
pause new work) and runs Projects in one namespace,
`controllerManager.manager.env.watchNamespace` (the release namespace when
empty). Admission rejects a Project without `topologyMode: stages`. The earlier
Milestone/Phase/Plan/Wave hierarchy was removed; see
[legacy-hierarchy-removal.md](docs/design/tide-reimagined/legacy-hierarchy-removal.md).

Read [docs/concepts.md](docs/concepts.md) for the full mental model.

## Quickstart: $0 Local Demo

This path installs TIDE into a local kind cluster and runs the checked-in `small` sample. It uses the stub subagent, makes no LLM API calls, and requires no API key.

Prerequisites: `docker` or compatible runtime, `kubectl`, `helm`, and `kind`. See [docs/INSTALL.md](docs/INSTALL.md) for per-OS setup and troubleshooting.

```bash
VERSION=0.0.11

kind create cluster --name tide-demo

# cert-manager is required by the TIDE chart's webhook and metrics certificates.
kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/v1.20.2/cert-manager.yaml
kubectl -n cert-manager rollout status deployment/cert-manager --timeout=120s
kubectl -n cert-manager rollout status deployment/cert-manager-cainjector --timeout=120s
kubectl -n cert-manager rollout status deployment/cert-manager-webhook --timeout=120s

# Install CRDs first, then the controller/dashboard chart.
helm install tide-crds oci://ghcr.io/jsquirrelz/tide-charts/tide-crds \
  --version "${VERSION}" -n tide-system --create-namespace
# The manager runs Projects in one namespace; point it at the sample's.
helm install tide oci://ghcr.io/jsquirrelz/tide-charts/tide \
  --version "${VERSION}" -n tide-system \
  --set controllerManager.manager.env.watchNamespace=tide-sample-small

kubectl rollout status deployment/tide-controller-manager -n tide-system --timeout=5m
kubectl rollout status deployment/tide-dashboard -n tide-system --timeout=5m

# Apply the $0 sample from the matching release tag.
kubectl apply -f "https://raw.githubusercontent.com/jsquirrelz/tide/v${VERSION}/examples/projects/small/project.yaml"

# Mirror the chart-generated signing key into the sample namespace.
SIGNING_KEY=$(kubectl get secret tide-signing-key -n tide-system -o jsonpath='{.data.TIDE_SIGNING_KEY}')
kubectl apply -f - <<EOF
apiVersion: v1
kind: Secret
metadata: { name: tide-signing-key, namespace: tide-sample-small }
type: Opaque
data: { TIDE_SIGNING_KEY: ${SIGNING_KEY} }
EOF

# The stub subagent answers every dispatch; the Project reports StageReady
# once every root Stage is accepted.
kubectl wait --for=condition=StageReady project/small-project \
  -n tide-sample-small --timeout=10m
```

To inspect the run visually:

```bash
kubectl port-forward -n tide-system svc/tide-dashboard 8080:80
open http://localhost:8080
```

The small sample is intentionally not a production template. It uses a stub image and a placeholder repo URL so operators can verify CRD admission, controller wiring, status conditions and the dashboard without spending money.

## Running Against A Real Repo

Real TIDE runs spend LLM budget and push commits. Before pointing TIDE at a repository that matters, read [docs/production.md](docs/production.md).

The safety contract in v1 is:

- TIDE pushes to `tide/run-<project>-<unix-time>`, not to your default branch.
- Pushes use branch-scoped `--force-with-lease`; TIDE does not merge for you.
- Provider keys and git PATs live in same-namespace Kubernetes Secrets and are mounted into Job pods, not embedded in manifests.
- Push Jobs run gitleaks before publishing artifacts.
- `budget.absoluteCapCents: 0` means unlimited spend for a real subagent. Set a non-zero cap for production.
- `stageDefaults.approval.mode: required` holds each Stage revision until an operator approves that exact revision.

For Stage authoring, start with the [new Project fields](docs/project-authoring.md#new-stage-projects).

```yaml
apiVersion: tideproject.k8s/v1alpha3
kind: Project
metadata:
  name: example-project
  namespace: tide-example
spec:
  schemaRevision: v1alpha3
  topologyMode: stages
  stageDefaults:
    approval:
      mode: required
  targetRepo: https://github.com/example-org/example-repo.git
  outcomePrompt: |
    Add a small, well-tested capability to this repository.
    Keep the scope narrow and make the final branch reviewable.

  providerSecretRef: tide-anthropic-creds

  budget:
    absoluteCapCents: 2500
    rollingWindowCapCents: 1000
    rollingWindowDuration: 24h

  subagent:
    image: ghcr.io/jsquirrelz/tide-langgraph-verifier:0.0.11
    model: claude-sonnet-4-6
    levels:
      task:
        model: claude-haiku-4-5

  git:
    repoURL: https://github.com/example-org/example-repo.git
    credsSecretRef: tide-git-creds
```

See [docs/project-authoring.md](docs/project-authoring.md) for the full `Project.Spec` reference and sample walkthroughs.

## Operator Surfaces

TIDE ships four main operator surfaces:

- **CRDs:** `Project`, `Stage` and `Task` under `tideproject.k8s`, plus `SystemExperiment`, `SystemCandidate`, and the optional [MCPGrant ledger](docs/mcp-grants.md).
- **Helm charts:** `tide-crds` for CRDs and `tide` for controller, dashboard, RBAC, webhooks, metrics, and runtime config.
- **CLI:** `tide` and `kubectl tide` manage Projects, watch status, inspect budgets, stream task logs, approve, rescope, cull and resume Stages, and import retained work into a new Stage Project. See [docs/cli.md](docs/cli.md).
- **Dashboard:** read-only workbench for Stage Projects: revisions, logs, budget state, and telemetry. Mutating actions are shown as CLI commands instead of browser-side writes. See [docs/dashboard.md](docs/dashboard.md).

## Examples

Samples live under [examples/projects](examples/projects/):

| Sample | Cost | Purpose | External credentials |
| --- | ---: | --- | --- |
| [small](examples/projects/small/) | $0 | Stub-subagent smoke test for install and dispatch plumbing | None |
| [medium](examples/projects/medium/) | about $5 | Real Claude run against an in-cluster HTTP git remote | Anthropic API key |
| [large](examples/projects/large/) | about $25 | Bounded Go coding acceptance; revised workload awaiting live proof | Anthropic API key and GitHub PAT |

Start with `small`. Use `medium` only after the dashboard, signing key, namespace resources, and provider Secret path are clear. The `large` sample authors a bounded standalone Go example under a $25 cap; its revised workload still needs paid end-to-end acceptance.

## Status And Limits

TIDE is useful today, but the boundaries are intentional:

- The shared LangGraph runtime supports Anthropic and OpenAI, gated by recorded provider conformance. OpenRouter and self-hosted endpoints are not enabled yet.
- Production git transport is HTTPS plus PAT. `file://` is rejected, and SSH support has host-key caveats.
- Concurrent execution requires a ReadWriteMany workspace PVC. The `$0` small sample uses ReadWriteOnce because it is serialized for kind/minikube smoke testing.
- One namespace per Project is the supported multi-tenant pattern. Cross-namespace Secret refs are not supported.
- The dashboard is read-only. Approve, reject, resume, and cancel flows go through the CLI or Kubernetes annotations.
- Supply-chain signing and SLSA provenance are deferred to later hardening work.

## Documentation

- [Install guide](docs/INSTALL.md): prerequisites, Helm install, namespace bootstrap, first sample, uninstall.
- [Concepts](docs/concepts.md): Projects, Stages, Tasks, dependencies and vocabulary.
- [Project authoring](docs/project-authoring.md): `Project.Spec`, cost-tiered samples, provider settings.
- [Production checklist](docs/production.md): repo safety, budget safety, cluster sizing, approval, limitations.
- [Gates](docs/gates.md): Stage approval policy, `tide approve`, and other human holds.
- [CLI](docs/cli.md): install paths and verb reference.
- [Dashboard](docs/dashboard.md): deployment, access, auth posture, telemetry.
- [Observability](docs/observability.md): logs, metrics, traces, ServiceMonitor, PromQL proxy.
- [Git hosts](docs/git-hosts.md): PAT setup for GitHub, GitLab, and Gitea.
- [Troubleshooting](docs/troubleshooting.md): symptom, cause, and recovery recipes.

## Development

Common contributor commands:

```bash
make test-fast     # default loop: per-push groups in parallel, no race/kind/heavy specs
make test          # unit tier
make test-int-fast # Native Git/financial + Stage protocols + full API + envtest
make lint          # golangci-lint plus custom analyzers
make helm          # regenerate Helm charts
```

The full gate is CI: `make test`, `make test-int-fast` (with heavy and leader-election specs) and the verifier suite per push; the heavier kind integration and e2e suites run in nightly CI and are available locally through `make test-int` and `make test-e2e-kind`.

## Contributing, Security, License

- Contributions: [CONTRIBUTING.md](CONTRIBUTING.md)
- Security reports: [SECURITY.md](SECURITY.md)
- License: [Apache-2.0](LICENSE)
