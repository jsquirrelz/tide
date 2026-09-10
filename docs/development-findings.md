# Development findings

Findings from the September 2026 release and inference review. Status distinguishes observed source defects from runtime hypotheses and historical issues already fixed.

| ID | Status | Finding | Evidence / next action |
| --- | --- | --- | --- |
| F-01 | Fixed; verified | Current docs describe Claude-only support, point to removed pricing code, and mix release version schemes. | README.md, docs/releasing.md; align with 0.0.11 charts and the Anthropic/OpenAI LangGraph runtime. |
| F-02 | Fixed; verified | Boundary-push Test 9 stops reconciling before Eventually polls for completion. | internal/controller/project_boundary_push_test.go; drive reconciliation inside the poll and check its error. |
| F-03 | Fixed; verified | CI repeated unit/integration/lint and dashboard work across workflows. | .github/workflows/{ci.yaml,test.yml,lint.yml}; retain unique checks in one workflow and document required-check migration. |
| F-04 | Needs runtime proof | Opt-in dispatch NetworkPolicy allows only DNS and the egress proxy, but the credential sidecar forwards to external LLM endpoints. Its comments incorrectly claim upstream traffic never leaves the pod. | charts/tide/templates/dispatch-egress-networkpolicy.yaml; reproduce on an enforcing CNI and fix the full upstream path. NetworkPolicy governs every container in a pod. |
| F-05 | Open | Malformed credential-proxy upstream override JSON falls back to public provider defaults. | cmd/credproxy/main.go; production endpoint configuration must fail closed rather than silently change destination. |
| F-06 | Design gap | Provider identity currently determines SDK construction, public upstream, and token pricing. Self-hosted OpenAI-compatible models need independent endpoint identity and infrastructure accounting. | pkg/dispatch/vendor_registry.go, internal/credproxy/providers.go, verifier/pricing.py; add explicit endpoint profiles with conformance and capacity controls. |
| F-08 | Open | Legacy `secretRefs` fields remain in the API but current dispatch reads `providerSecretRef` / `providers[].secretRef` and `git.credsSecretRef`. Old docs called these aliases without a runtime fallback. | project_types.go and jobspec.go; corrected operator guidance; consider explicit deprecation or migration validation. |
| F-09 | Open | The large acceptance fixture still asks for removed CLI-era provider code; a paid run would pursue an obsolete goal. | examples/projects/large/project.yaml; label it historical until retargeted. |
| F-10 | Open | The historical acceptance wrapper hardcodes image tag `1.0.1`, while its loader covers seven of nine release images. | hack/scripts/acceptance-v1.sh and load-images-if-needed.sh; current install guidance no longer treats this wrapper as 0.0.11 release proof. |
| F-07 | Historical, fixed | The archived milestone audit still lists missing usage, noncanonical panel verdicts, cull reservation leaks, and missing verifier Go tools. | Phase 64 verification and current source close these findings; do not recreate them as open bugs. |

Live model performance and cloud costs have not been measured. No self-hosted configuration is production-conformant yet.

F-11 — Fixed; verified: the verifier-dispatch completion fixture wrote Task/Job status directly, then returned before the manager cache observed those writes. The full unit run (seed 1789000355) observed Running where Verifying was required. The helper now waits for both cached resource versions; the transition assertions remain immediate and unchanged.
