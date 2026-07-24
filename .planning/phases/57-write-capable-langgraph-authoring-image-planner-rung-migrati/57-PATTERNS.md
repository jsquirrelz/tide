# Phase 57: Write-Capable LangGraph Authoring Image — Pattern Map

**Mapped:** 2026-07-24
**Files analyzed:** 26 (new/modified)
**Analogs found:** 22 / 26

**Scope note:** RESEARCH.md's `<code_context>`/`<architecture patterns>` already carries grep-verified excerpts for: role-gated tool registry (`agent.py` `TOOLS`/`build_agent`), deterministic post-loop commit (`internal/harness/commit.go`), `--check` drift gate (Makefile `verify-chart-reproducible`), CRD sub-schema extraction, `ToolStrategy` list-field structured output (`verdict.py` `GateDecision`), `run_gate_command`, and the `reduce=judge` dispatch (`task_controller.go`). This file does not re-quote those; it fills the five gaps the orchestrator flagged plus the full file classification table.

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|---|---|---|---|---|
| `cmd/tide-langgraph-verifier/verifier/tools.py` | utility (tool functions) | request-response (subprocess) | itself (extend) | exact — grow `read_file`/`write_file`/`edit_file` next to `git_read`/`run_gate_command` |
| `cmd/tide-langgraph-verifier/verifier/agent.py` | service (agent factory) | request-response | itself (extend) | exact — `build_agent`/`TOOLS` becomes `ROLE_REGISTRY` |
| `cmd/tide-langgraph-verifier/verifier/envelope.py` | model/serializer | file-I/O | itself (extend) | exact — `write_envelope_out` grows a `child_crds` kwarg |
| `cmd/tide-langgraph-verifier/verifier/childcrd.py` | model | transform | `verifier/verdict.py` (Pydantic model + fail-closed parse idiom) | role-match |
| `cmd/tide-langgraph-verifier/verifier/models/{milestone,phase,plan,task}_spec.py` | model (generated) | transform | none (net-new generated-code class) | no analog — see below |
| `cmd/tide-langgraph-verifier/scripts/gen_models.py` | utility (codegen driver) | batch | `hack/scripts/verify-chart-reproducible` pattern (Makefile, shell) / no Python precedent | partial |
| `cmd/tide-langgraph-verifier/verifier/tests/test_childcrd.py` | test | transform | `verifier/tests/test_verdict.py` | exact |
| `cmd/tide-langgraph-verifier/verifier/tests/test_commit.py` | test | file-I/O | `verifier/tests/test_envelope.py` (`fixture_worktree`-style git setup) | role-match |
| `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` | test | request-response | itself (extend — fail-closed registry cases) | exact |
| `cmd/tide-langgraph-verifier/verifier/__main__.py` | controller (entrypoint) | request-response | itself (extend) | exact |
| `cmd/tide-langgraph-verifier/Dockerfile` | config | file-I/O | itself (extend COPY list) | exact |
| `cmd/tide-langgraph-verifier/requirements-dev.in` | config | — | itself (append pin) | exact |
| `Makefile` (new `verify-langgraph-schema` target) | config | batch | `verify-chart-reproducible` (`Makefile:859-867`) | exact |
| `api/v1alpha3/task_types.go` (`TidepoolSpec` override field) | model (CRD type) | CRUD | `TidepoolSpec`/`ReduceSpec` themselves (`task_types.go:166-227`) — additive-field-on-existing-struct precedent | exact |
| `internal/reporter/materialize.go` (`ExpandTidepool`) | service | CRUD | itself (`:444-479`, extend) | exact |
| `internal/reporter/materialize_test.go` | test | CRUD | itself (`TestMaterializeChildCRDsTidepoolExpansion`, extend) | exact |
| `config/crd/bases/tideproject.k8s_tasks.yaml` | config (generated) | — | itself, regenerated via `make manifests` | exact |
| `charts/tide/values.yaml` (`subagent` image-key collapse + `subagent.egress`) | config | — | itself (`subagent:` block, `:281-341`) | exact |
| `charts/tide/templates/egress-proxy-deployment.yaml` (NEW) | config (chart template) | request-response | `charts/tide/templates/dashboard-deployment.yaml` (second app Deployment in this chart) | role-match |
| `charts/tide/templates/egress-proxy-service.yaml` (NEW) | config (chart template) | — | `charts/tide/templates/dashboard-service.yaml` | role-match |
| `charts/tide/templates/egress-proxy-configmap.yaml` (NEW, ACL) | config (chart template) | — | `charts/tide/templates/configmap.yaml` | role-match |
| `charts/tide/templates/dispatch-egress-networkpolicy.yaml` (NEW) | config (chart template) | — | `config/network-policy/allow-metrics-traffic.yaml` (structure only — ingress, not egress; see Gap 2) | partial — no egress precedent exists |
| `images/tide-egress-proxy/Dockerfile` (NEW, D-10 forward-proxy image) | config | file-I/O | `images/credproxy/Dockerfile` (closest "small project-owned proxy image" analog) | role-match |
| `.github/workflows/release.yaml` (`build-images` matrix) | config | batch | itself, `tide-langgraph-verifier` matrix entry (`:317-322`) | exact |
| `test/integration/kind/examples_image_pin_test.go` | test | batch | itself, extend scan set | exact |
| `test/integration/kind/egress_policy_test.go` (NEW) | test | event-driven | `test/integration/kind/examples_image_pin_test.go` (plain-go-test-in-kind-package convention) | role-match |
| `internal/subagent/common/templates/<new floor-judge>.tmpl` | config (prompt template) | request-response | `internal/subagent/common/templates/task_reduce.tmpl` / `system_verifier.tmpl` (semantics explicitly NOT to copy verbatim — see Gap 5) | role-match |
| `internal/subagent/common/prompt_templates.go` | service | transform | itself (`LoadPromptTemplate`, `PromptTemplateVersion` bump precedent at `v6`, `:35-52`) | exact |
| `internal/eval/render_test.go` + `internal/eval/testdata/ratchets/*.txt` | test | transform | itself (`ratchetAssert`, `:282-301`) | exact |

---

## Pattern Assignments (the five requested gap areas)

### Gap 1 — Python package layout, test conventions, Dockerfile/requirements pinning, Makefile targets

**Analog:** `cmd/tide-langgraph-verifier/` itself (verified live tree, 2026-07-24)

**Current layout (grep-confirmed):**
```
cmd/tide-langgraph-verifier/
├── Dockerfile                  # single-stage, python:3.13-slim-bookworm@sha256:..., --require-hashes
├── pyproject.toml              # [tool.pytest.ini_options] testpaths = ["verifier/tests"]
├── requirements.in             # runtime, patch-exact pins only (`make verify-langgraph-pins` gate)
├── requirements.txt            # hash-locked, pip-compile output (committed)
├── requirements-dev.in         # dev-only, patch-exact (currently just pytest==9.1.1)
├── requirements-dev.txt        # hash-locked dev lockfile (committed)
└── verifier/
    ├── __init__.py
    ├── __main__.py             # entrypoint: main(in_path=..., termination_message_path=..., build_model=..., run_agent_fn=...)
    ├── agent.py                # create_agent wiring
    ├── envelope.py              # EnvelopeIn/EnvelopeOut wire-shape
    ├── redact.py / tracing.py  # OTel/OpenInference instrumentation
    ├── tools.py                # @tool functions
    ├── verdict.py               # GateDecision/Verdict Pydantic models
    └── tests/
        ├── __init__.py
        ├── conftest.py          # shared fixtures: fixture_worktree, envelope_in_dict, gate_decision_dict, GOLDEN_FIXTURE paths
        ├── test_agent.py
        ├── test_envelope.py
        ├── test_findings_artifact.py
        ├── test_sanity.py
        ├── test_tools.py
        ├── test_tracing.py
        └── test_verdict.py
```

**New files land as siblings inside this exact layout** — `verifier/childcrd.py` next to `verdict.py`; `verifier/models/` and `scripts/gen_models.py` as new top-level additions (matches RESEARCH.md's Recommended Project Structure, confirmed against the live tree — no conflicting existing `models/` or `scripts/` directory).

**Test-file convention** (`verifier/tests/test_envelope.py:1-2`, `verifier/tests/test_verdict.py` header, and `conftest.py:1-8`): one `test_<module>.py` per `verifier/<module>.py`; a one-line module docstring naming the phase/decision it proves; `tmp_path`-based file I/O (no mocked filesystem); fixtures come from `conftest.py`, never redefined per-file (`test_envelope.py:17-24` explicitly notes it duplicates a threading helper rather than cross-import another test module — "no cross-test-module imports exist in this package today"). New `test_childcrd.py` should follow `test_verdict.py`'s golden-fixture-parity pattern (`test_envelope_out_golden_fixture_parity`, `test_envelope.py:214-266`) if a Go-side fixture is added for `ChildCRDSpec`.

**Dockerfile COPY discipline** (`Dockerfile:45-53`): explicit per-file `COPY`, never a blanket `COPY verifier/`. Any new runtime module (`childcrd.py`, `models/*.py`) MUST be added to this explicit list or it silently won't ship — the build-time entrypoint guard (`Dockerfile:73`, `RUN cd / && python -c "import verifier, verifier.__main__, ..."`) only catches modules actually imported by `__main__`, so a `models/` package imported only by `childcrd.py` needs its own import added to that guard line or it can go stale without failing the build.

**Requirements pinning** (`requirements.in:1-4`, `requirements-dev.in:1-6`): comment header cites the phase/decision, patch-exact only (`X.Y.Z`, no ranges), `make verify-langgraph-pins` (`Makefile:902-922`) greps both files with regex `^[A-Za-z0-9_.-]+==[0-9][0-9A-Za-z.-]*$` and fails on anything else. `datamodel-code-generator==0.71.0` is dev-only → goes in `requirements-dev.in`, following the exact one-line-per-pin + slopcheck-verified-in-comment convention `requirements-dev.in:5-6` already uses for `pytest`.

**Makefile targets to extend, not duplicate** (verified line numbers):
- `docker-build-langgraph-verifier` (`Makefile:402-404`) and the `docker-buildx-snapshot` matrix entry (`Makefile:399-400`) — both hardcode the image name `tide-langgraph-verifier`; D-09's unification means these stay pointed at the same Dockerfile/image (no new target needed), but any renamed image key must update both.
- `test-langgraph-verifier` (`Makefile:884-890`) — `uv venv` + `uv pip install --require-hashes` + `pytest verifier/tests/ -x -q`. New test files are picked up automatically (no target change needed) since `pyproject.toml`'s `testpaths` covers the whole `verifier/tests/` dir.
- `verify-langgraph-pins` (`Makefile:902-922`) — automatically covers `requirements-dev.in`'s new `datamodel-code-generator` line; no change needed.
- **NEW** `verify-langgraph-schema` target — RESEARCH.md already specifies this exactly (mirrors `verify-chart-reproducible`, `Makefile:859-867`); add immediately after `verify-langgraph-pins` in the `##@ LangGraph Pin Gate` section.
- **`##@ LangGraph Verifier Test Infra`** section header (`Makefile:882`) is a natural place to add a `gen-langgraph-models` convenience target (regenerate in place, no `--check`) alongside the `--check`-mode CI gate.

---

### Gap 2 — Chart surface: `subagent.defaults`/`subagent.levels` idiom + how a rendered manifest is templated/tested; D-10's NetworkPolicy + forward-proxy

**Analog:** `charts/tide/values.yaml:258-341` (subagent block, verified) + `charts/tide/templates/dashboard-deployment.yaml` (full file read) + `config/network-policy/allow-metrics-traffic.yaml` (full file read)

**`subagent` block idiom** (`values.yaml:281-341`):
```yaml
subagent:
  defaults:
    image: ghcr.io/jsquirrelz/tide-claude-subagent
    model: claude-sonnet-4-6
    vendor: anthropic
  levels:
    milestone:
      model: claude-opus-4-8
    phase:
      model: claude-sonnet-4-6
    plan:
      model: claude-sonnet-4-6
    task:
      model: claude-haiku-4-5
  verify:
    model: ""
    vendor: ""
    posture: auto
    levels:
      task:
        enabled: true
```
Every value has an extensive comment block above it explaining the precedence chain (CR-authored > chart value > compiled default) and which Go helper resolves it (`resolveImage`, `ResolveProvider`, `levelOverrideKey` — all in `internal/controller/dispatch_helpers.go`, already cited in CONTEXT.md/RESEARCH.md). **D-09's image-key collapse** should follow this exact shape: collapse `subagent.defaults.image` (CLI) and a currently-absent verifier image key into one `subagent.defaults.image` that is role-agnostic, OR add a `subagent.levels.<level>.image` override — mirror the existing per-level `model` override, not a parallel structure. **D-10's `subagent.egress.<class>.allowedHosts`** should land as a new top-level sibling block (`subagent.egress:`) directly below `subagent.verify:`, following the same nested-map-keyed-by-class convention `subagent.verify.levels.<level>` already establishes.

**Chart-rendered Deployment template idiom** (`charts/tide/templates/dashboard-deployment.yaml`, full file, 128 lines): `{{- if .Values.dashboard.enabled }}` top-level guard; `metadata.name: {{ include "tide.fullname" . }}-dashboard`; `{{- include "tide.labels" . | nindent 4 }}` label injection; container `image: "{{ .Values.X.image.repository }}:{{ .Values.X.image.tag | default .Chart.AppVersion }}"`; `securityContext: runAsNonRoot: true` at pod level + `allowPrivilegeEscalation: false / capabilities.drop: [ALL] / readOnlyRootFilesystem: true` at container level; env vars conditionally rendered with `{{- if .Values.X }}` guards and a comment explaining why (e.g. `:66-77` PROM_ENDPOINT). **This is the direct template to copy for `egress-proxy-deployment.yaml`** — same `.enabled` guard idiom, same security-context floor, same env-from-values pattern (ACL config would flow as an env var or a mounted ConfigMap rather than baked into the image).

**Chart template testing:** `Makefile:714-715` `helm-lint-validate` (`helm lint` + `helm template` renders without error) is the baseline gate every new template must pass; `Makefile:859-867` `verify-chart-reproducible` is the drift gate if templates are helmify-generated from `hack/helm/` sources rather than hand-authored in `charts/tide/templates/` directly — **confirm at plan time which authoring path this chart uses for hand-added templates** (dashboard-deployment.yaml's presence directly under `charts/tide/templates/` suggests hand-authored is acceptable for non-CRD-derived templates).

**D-10 NetworkPolicy — no direct analog exists (confirmed).** `config/network-policy/allow-metrics-traffic.yaml` (full file, 25 lines) is the only NetworkPolicy example in the repo, and it is **ingress-only**, scoped to the **manager** pod (`podSelector: control-plane: controller-manager`), kustomize-wired via `config/network-policy/kustomization.yaml`'s flat `resources:` list (2 entries: `allow-webhook-traffic.yaml`, `allow-metrics-traffic.yaml`). Structural elements worth copying: the `apiVersion: networking.k8s.io/v1` / `kind: NetworkPolicy` shape, the `app.kubernetes.io/name: tide` + `app.kubernetes.io/managed-by: kustomize` label convention, and the `podSelector.matchLabels` targeting idiom. **Everything else — `policyTypes: [Egress]`, `egress: [...]` rules, the deny-all-except-proxy shape — has zero precedent in this codebase and must be authored fresh**, consistent with RESEARCH.md's finding that D-10 is greenfield. Confirm whether the new policy lives in `config/network-policy/` (kustomize, then helmified into `charts/tide/templates/`) or is hand-authored directly in `charts/tide/templates/` like `dashboard-deployment.yaml` — the two existing files are kustomize-sourced but the dashboard files are not, so this chart mixes both authoring paths; match whichever convention the plan's other net-new templates use for consistency.

**Forward-proxy image Dockerfile analog:** `images/credproxy/Dockerfile` is the closest "small, project-owned, single-purpose sidecar/proxy image with a pinned base and a rendered config" precedent in this repo (referenced in `Makefile:392` buildx matrix and `.github/workflows/release.yaml` matrix, structurally parallel to the `component: tide-credproxy, dockerfile: images/credproxy/Dockerfile` matrix entry the new `tide-egress-proxy` component should mirror).

---

### Gap 3 — Additive optional field on an existing v1alpha3 type, CEL + `make manifests` zero-diff discipline

**Analog:** `api/v1alpha3/task_types.go:166-227` — `TidepoolSpec`/`ReduceSpec` themselves are the most recent precedent (Phase 56) for exactly this pattern: an additive, optional, CEL-validated field on an existing spec type.

**Concrete precedent to copy for D-01's per-sibling `TidepoolSpec` override field:**
```go
// +kubebuilder:validation:XValidation:rule="!has(self.reduce) || self.reduce.minSuccess <= self.n",message="reduce.minSuccess cannot exceed tidepool n"
type TidepoolSpec struct {
	// N is the fan-out width...
	// +kubebuilder:validation:Minimum=2
	N int32 `json:"n"`

	// Reduce declares the pluggable convergence strategy for this group...
	// +optional
	Reduce *ReduceSpec `json:"reduce,omitempty"`
}
```
Key conventions verified in this exact struct (all directly reusable for D-01's new field):
- **Doc comment above the type** narrates the phase/decision (`Phase 56 FAN-01/FAN-02`), the water-metaphor tie-in, the scope fence ("Scope (OQ-2 resolution): the tidepool block lands on TaskSpec ONLY this phase... Do NOT add it to Plan/Phase/Milestone/Wave specs here"), and explicitly calls out that a **future phase will reuse this exact mechanism, not new schema** — precisely the framing D-01 needs since CONTEXT.md's own text says `ExpandTidepool`'s doc already names Phase 57's shadow-pair as the caller.
- `+optional` / `omitempty` for a pointer field (`Reduce *ReduceSpec`) is the pattern for an optional per-sibling override (e.g. `Override *SiblingOverride \`json:"override,omitempty"\``).
- CEL cross-field validation goes on the **struct-level** `+kubebuilder:validation:XValidation:rule=` marker (not per-field) when the rule spans multiple fields (`self.reduce.minSuccess <= self.n`); simple scalar bounds (`Minimum=2`) go on the field itself.
- A design-intent comment ("T-56-01-01 (DoS mitigation): N's floor is CEL-enforced... but its CEILING is deliberately NOT expressed in CEL") documents *why* a constraint is absent — worth mirroring if D-01's override field has a similarly deliberate non-constraint (e.g. no CEL enum on `Image` since it's a free-form image ref).

**`make manifests` zero-diff discipline:** not a separate target to invoke manually — `config/crd/bases/tideproject.k8s_tasks.yaml` is `controller-gen` output; run `make manifests` after the Go struct change and commit the regenerated CRD YAML in the same commit (mirrors the `verify-chart-reproducible` drift-gate philosophy already established for charts). No CI gate specifically re-verifies CRD-YAML-matches-Go-struct was found in this session's grep pass — treat `make manifests && git diff --exit-code config/crd/` as the manual equivalent, following `Makefile:855-857`'s `go mod tidy` diff-check idiom (`@go mod tidy` then `@git diff --exit-code go.mod go.sum || { ...exit 1; }`) as the closest scripted-diff-gate template if a Makefile target is added for this.

**`ExpandTidepool` extension point** (`internal/reporter/materialize.go:444-479`, cited exhaustively in CONTEXT.md/RESEARCH.md — not re-quoted here): today it `DeepCopy`s ONE base spec per sibling; D-01 adds a conditional field-merge step reading the new override field before materializing sibling N (sibling-0 = CLI image, sibling-1 = LangGraph image per D-02's literal N=2).

---

### Gap 4 — New published image's full blast radius (checklist, D-10's `tide-egress-proxy`)

Verified by tracing every place `tide-langgraph-verifier` (the most recently added image, Phase 48) is registered — this is the complete checklist a new `tide-egress-proxy` image must also touch:

| # | Location | tide-langgraph-verifier precedent (verified) | New image action |
|---|---|---|---|
| 1 | Dockerfile location | `cmd/tide-langgraph-verifier/Dockerfile` (co-located with source, not `images/`) | Precedent varies — `credproxy`/`tide-push`/`tide-reporter` all live under `images/<name>/Dockerfile` instead; **`images/tide-egress-proxy/Dockerfile`** is the better match since the proxy has no other Go/Python package home (mirrors `images/credproxy/`, a sidecar-class image) |
| 2 | `Makefile` single-arch dev build target | `docker-build-langgraph-verifier` (`Makefile:402-404`) | Add `docker-build-egress-proxy` following the identical one-line `$(CONTAINER_TOOL) build -t ghcr.io/jsquirrelz/tide-egress-proxy:test -f images/tide-egress-proxy/Dockerfile .` shape |
| 3 | `Makefile` multi-arch snapshot matrix | `docker-buildx-snapshot` (`Makefile:382-400`) — one `buildx build` stanza per component, 8 total today | Add a 9th stanza |
| 4 | `Makefile` kind test-int preload | `test-int-kind-prep`-style block (`Makefile:186-221`) builds + `kind load docker-image ...:test --name tide-test` for every image a Layer-B test might dispatch | Add build + `kind load` lines if `egress_policy_test.go` needs the real proxy image live in-cluster (per RESEARCH.md's Wave-0 gap, this is likely required) |
| 5 | `.github/workflows/release.yaml` build matrix | `component: tide-langgraph-verifier, dockerfile: cmd/tide-langgraph-verifier/Dockerfile` entry (`:317-322`, confirmed inside the `needs: [helmify-verify]` `build-images` job, `if: !contains(github.ref, '-rc.')`) | Add a matching `component: tide-egress-proxy, dockerfile: images/tide-egress-proxy/Dockerfile` matrix entry |
| 6 | `.github/workflows/ci.yaml` | Not directly checked this session for a langgraph-verifier-specific step beyond the shared `helmify-verify`/lint gates — RESEARCH.md's CI Gates section already flags `make lint`/`verify-dashboard-freshness`/kind image-pin tests as gaps; no per-image CI step pattern found beyond the release matrix | Confirm no image-specific CI step is needed beyond `make lint`/`helm-lint-validate`, which already run generically |
| 7 | Chart image key | `subagent` block, `values.yaml:281-341` (verified) — currently NO verifier-image key exists in the chart at all (RESEARCH.md's own finding: "not yet chart-referenced (Phase 53 wires the chart)") | New `subagent.egress.<class>.allowedHosts` config PLUS a proxy-image key (e.g. `egressProxy.image.repository`/`.tag`, mirroring `dashboard.image.*` shape seen in `dashboard-deployment.yaml:39-40`) |
| 8 | `verify-chart-images-published` gate | `Makefile:873-875`, `hack/scripts/verify-chart-images-published.sh` — asserts every `ghcr.io/jsquirrelz/*` image the chart references is built by the release matrix | Automatically covers the new image once step 5 (matrix) and step 7 (chart key) both land — no script change needed, but this is the gate that WILL fail if either is missed |
| 9 | `test/integration/kind/examples_image_pin_test.go` | Scans `examples/projects/` YAML + README for versioned image refs, asserts tag == chart `appVersion` (`:29-97`, confirmed structure) | If any example Project YAML pins `tide-egress-proxy:<version>`, it's automatically covered by the existing regex scan; otherwise no direct action unless a new example is added referencing it |
| 10 | Release recipe / `bump-version` | STATE.md / CLAUDE.md's own release lessons ("the mandatory chart appVersion bump" cascade) — `hack/scripts/bump-version.sh` | Confirm the new image tag is driven by the same `${GITHUB_REF_NAME#v}` / chart `appVersion` convention (`release.yaml` "Derive image tag" step) — no per-image special-casing found in `bump-version.sh` today, so this should be automatic |

**Highest-risk omission class (per this project's own release history):** step 7 (chart image key) is the one most likely to be forgotten in isolation — `tide-langgraph-verifier` itself was built/published (step 5) for TWO phases (48 and its live use) before being chart-wired in Phase 53, per RESEARCH.md's own note. Do not let `tide-egress-proxy` repeat that gap inside a single phase; land steps 5 and 7 in the same plan/commit.

---

### Gap 5 — Prompt template + golden + byte-ratchet co-bump (D-03's floor-semantics judge template)

**Analog:** `internal/subagent/common/prompt_templates.go` (full relevant section read, `:30-100`) + `internal/eval/render_test.go` (`ratchetAssert`, grep-confirmed `:129-301`) + `internal/eval/testdata/ratchets/` (directory listing, verified)

**Template registration** (`prompt_templates.go:32-100`):
```go
//go:embed templates/*.tmpl
var templateFS embed.FS

// v6 (Phase 56 FAN-01 Plan 07): added templates/task_reduce.tmpl (role=
// "reduce", the judge strategy's dispatch prompt) to the set this const
// versions.
const PromptTemplateVersion = "v6"

func LoadPromptTemplate(role, level string) (*template.Template, error) {
	name := fmt.Sprintf("templates/%s_%s.tmpl", level, role)
	tmpl, err := template.ParseFS(templateFS, name)
	...
}
```
Filename convention is strictly `<level>_<role>.tmpl` — a new floor-semantics judge template variant needs either a new `role` value (if it's genuinely a different dispatch role than `"reduce"`) or must live alongside `task_reduce.tmpl` reusing `role="reduce"` with an internal branch. **RESEARCH.md's Anti-Pattern explicitly warns**: "the existing read-only verifier's `task_reduce.tmpl` judge shape" and `system_verifier.tmpl`'s "meets or improves on baseline" wording is "explicitly the WRONG semantic per D-04" — do not edit `task_reduce.tmpl`/`system_verifier.tmpl` in place; add a **new** template file (e.g. `templates/task_reduce_floor.tmpl` or extend `LoadPromptTemplate`'s dispatch key with a variant suffix).

**MAINTENANCE RULE, verified verbatim** (`prompt_templates.go:42-47`): *"bump this const in the SAME commit as any prompt-template content change... a stale value silently corrupts [cross-attempt evidence comparison] by claiming two attempts ran the same prompt when they did not."* — `PromptTemplateVersion` goes from `"v6"` to `"v7"` in the same commit that adds the new template file, with a new one-line changelog comment matching the `v6` entry's style (`// v7 (Phase 57 D-03): added templates/<new-file>.tmpl (role=..., the floor-semantics shadow-pair judge prompt)`).

**Byte-ratchet mechanism — important scope finding:** `internal/eval/testdata/ratchets/` currently contains **only 5 files**: `milestone_planner.txt`, `phase_planner.txt`, `plan_planner.txt`, `project_planner.txt`, `task_executor.txt` (directory listing, verified). `internal/eval/render_test.go`'s `ratchetAssert` calls (`:131-155`) cover exactly these 5 (role, level) pairs — **`task_reduce.tmpl` and the `*_verifier.tmpl` templates have NO ratchet today**, despite `PromptTemplateVersion` already being at `v6` because of `task_reduce.tmpl`'s addition. This means:
- The byte-ratchet discipline is currently scoped to **planner + executor** templates only, not verifier/reduce templates.
- **A new floor-semantics judge template does not strictly need a new ratchet file to match existing precedent** (the reduce/verifier family has none) — but CONTEXT.md's stated principle ("golden + ratchet co-bump" applies broadly per the phase's "prompt template + golden + byte-ratchet" framing) suggests this phase may be the moment to *close* that gap rather than perpetuate it, since D-03's judge template is genuinely novel (floor semantics, not comparative) and worth pinning. Flag this as a **planner decision point**, not a locked pattern: either (a) follow the existing precedent and add no ratchet (matching `task_reduce.tmpl`'s own treatment), or (b) extend `ratchetAssert`'s coverage to include the new template, which requires also adding ratchets retroactively for `task_reduce`/`*_verifier` or accepting an inconsistent ratchet set.

**`ratchetAssert`'s STRICT semantics** (`render_test.go:284-290`, comment text verified): *"any divergence — growth OR shrink — fails, forcing a deliberate ratchet update in the same commit as the template change... A growth-only ratchet would let a later trim silently leave a loose ceiling."* If the new template does join the ratchet set, the ratchet file (`testdata/ratchets/<name>.txt`) is a single committed integer (rendered byte length) updated by hand in the same commit as any template edit — never auto-generated by a `-update` flag in this codebase's current form (confirmed by the "fatal error" language for missing/malformed files at `render_test.go`'s comment, no `-update`/`UPDATE_GOLDEN` env var found in the grepped section).

---

## Shared Patterns

### Fail-closed everywhere
**Source:** `verifier/verdict.py:classify_verdict` (`:68-91`, fail-closes to `BLOCKED` on empty/malformed/unrecognized input), `verifier/envelope.py` (`terminal_reason` "NEVER silently defaulted to completed"), `agent.py`'s `TOOLS` allowlist.
**Apply to:** D-11's role registry (unknown Role → empty tool list, not superset), D-13's structured-output-miss handling, D-14's children-dir write validation.

### Orchestrator-declared, never-model-chosen values
**Source:** `verifier/tools.py:run_gate_command` (`:156-215`) — `del command` then read exclusively from `TIDE_GATE_COMMAND` env.
**Apply to:** D-08's new allowlisted-bash tool (identical shape); Pattern 2 in RESEARCH.md (deterministic post-loop commit — `TIDE_AGENT_NAME`/`TIDE_AGENT_EMAIL` env-sourced, never a tool argument).

### Explicit per-file COPY + build-time import guard (Dockerfile)
**Source:** `cmd/tide-langgraph-verifier/Dockerfile:45-53` (explicit COPY list) + `:73` (`RUN cd / && python -c "import verifier, ..."`).
**Apply to:** every new Python module this phase adds — omission from either line is a silent-ship-broken-image defect class this project has hit before (OBS-05/Pitfall 7 comment at `Dockerfile:70-72` names exactly this).

### Patch-exact pin discipline + slopcheck-in-comment
**Source:** `requirements.in`/`requirements-dev.in` (both files, full read) + `Makefile:902-922` `verify-langgraph-pins`.
**Apply to:** `datamodel-code-generator==0.71.0` and the eventual forward-proxy image's own dependency surface if it has one.

### Chart `.enabled` guard + security-context floor
**Source:** `charts/tide/templates/dashboard-deployment.yaml:1, 33-36, 121-126`.
**Apply to:** the new egress-proxy Deployment/Service/ConfigMap templates — `runAsNonRoot`, `allowPrivilegeEscalation: false`, `capabilities.drop: [ALL]`, `readOnlyRootFilesystem: true` are the non-negotiable floor already established for every other Deployment in this chart.

## No Analog Found

| File | Role | Data Flow | Reason |
|---|---|---|---|
| `charts/tide/templates/dispatch-egress-networkpolicy.yaml` | config | — | Zero egress NetworkPolicy exists anywhere in this repo (confirmed by RESEARCH.md and this pass's grep of `config/network-policy/`); only an ingress precedent exists. Author fresh per RESEARCH.md's Pattern/Pitfall 2 guidance (forward-proxy + deny-all-except-proxy, never `ipBlock`-hostname). |
| `cmd/tide-langgraph-verifier/verifier/models/{milestone,phase,plan,task}_spec.py` | model | transform | Generated code, no hand-authored precedent — `scripts/gen_models.py` (also no analog) is what produces them; RESEARCH.md's Pattern 3/4 fully specifies the generation mechanics. |
| `internal/subagent/common/templates/<new floor-judge>.tmpl` | config | request-response | Genuinely new prompt semantics (floor, not comparative) — do not adapt `system_verifier.tmpl`'s wording; RESEARCH.md's Pitfall/Anti-Pattern section is the authoritative guidance here, not a copyable file. |

## Metadata

**Analog search scope:** `cmd/tide-langgraph-verifier/` (full tree), `charts/tide/` (`values.yaml`, `templates/`), `config/network-policy/`, `api/v1alpha3/task_types.go`, `internal/reporter/materialize.go`, `internal/subagent/common/` (`prompt_templates.go`, `templates/`), `internal/eval/` (`render_test.go`, `testdata/ratchets/`), `Makefile`, `.github/workflows/release.yaml`, `images/credproxy/`.
**Files scanned:** ~30 read/grepped directly this session (see file paths cited inline with line numbers).
**Pattern extraction date:** 2026-07-24
