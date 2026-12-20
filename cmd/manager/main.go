/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Command manager is the TIDE controller's entry point.
// Per CTRL-01 + CTRL-03 + CTRL-04 + POOL-01 + POOL-02 + BOOT-01.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/config"
	"github.com/jsquirrelz/tide/internal/controller"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/internal/systemloop"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"

	// Phase 4 D-O2: blank-import the central metric registry so its init()
	// registers all 7 Phase 4 counters/histograms on
	// sigs.k8s.io/controller-runtime/pkg/metrics.Registry at Manager start.
	// The registry is then surfaced via the existing --metrics-bind-address
	// flag (default :8443). See internal/metrics/doc.go for the inventory.
	_ "github.com/jsquirrelz/tide/internal/metrics"
	// Phase 4 D-O3: OTel TracerProvider lifecycle. NewTracerProvider returns
	// a no-op TP when OTEL_EXPORTER_OTLP_ENDPOINT is unset so `kind` clusters
	// without a collector still work; otherwise constructs the real SDK TP
	// with the OTLP gRPC exporter. The deferred Shutdown flushes the batch
	// span processor before the binary exits.
	"github.com/jsquirrelz/tide/internal/otelinit"
	"github.com/jsquirrelz/tide/internal/pool"

	// All webhooks serve v1alpha3 (Phase 40 crank, plan 40-03) — the prior
	// schema-revision package was renamed, not kept alongside it (D-01
	// reinstall-only: no transitional multi-version webhook registration).
	webhookv1alpha3 "github.com/jsquirrelz/tide/internal/webhook/v1alpha3"
	// +kubebuilder:scaffold:imports
)

// preChargeTimeout bounds the POOL-02 PreCharge call at Manager startup.
// Best-effort — if the apiserver List blocks past this deadline the call
// returns context.DeadlineExceeded and we log non-fatally and continue.
const preChargeTimeout = 30 * time.Second

// decodeSigningKeyFromEnv reads TIDE_SIGNING_KEY from the environment and
// returns the raw bytes after verifying the key is at least 32 bytes long.
// Fail-fast: returns an error (caller must os.Exit(1)) if the env var is
// missing or too short (HARN-03 requirement).
//
// WR-04: the Helm template renders the data key as
// `randAlphaNum 64 | b64enc | quote`. K8s base64-decodes Secret `data:`
// values once on its way to envFrom, so by the time this binary sees
// TIDE_SIGNING_KEY the value is the plaintext 64-char alphanum string —
// already the signing key bytes. An additional base64.DecodeString
// (previously here) would treat the alphanum as base64 and produce a
// truncated, partly-random byte slice whose length and entropy were
// undefined. Use the env value directly.
//
// The Secret data key is TIDE_SIGNING_KEY (env-friendly — no dashes) so
// `envFrom: [{secretRef: {name: tide-signing-key}}]` on both the Manager
// Deployment and the credproxy sidecar auto-populates this env var directly
// (Blocker #1 fix — matches the Helm template data key in signing-secret.yaml).
func decodeSigningKeyFromEnv() ([]byte, error) {
	raw := os.Getenv("TIDE_SIGNING_KEY")
	if raw == "" {
		return nil, fmt.Errorf("TIDE_SIGNING_KEY env var is required (HARN-03)")
	}
	key := []byte(raw)
	if len(key) < 32 {
		return nil, fmt.Errorf("TIDE_SIGNING_KEY too short: %d bytes (need >= 32)", len(key))
	}
	return key, nil
}

// hmacSelfTest signs a probe token with the manager's in-process signing
// key and verifies the round-trip via the same credproxy.Sign +
// credproxy.Verify code path the dispatcher uses. Catches in-process key
// corruption (e.g. the historical env-var-decode regression where the
// Helm-rendered alphanum key was double-decoded as base64 and silently
// truncated) at boot, before the first dispatch fails with a confusing
// "auth" error per task.
//
// WR-11 scope note: this self-test cannot detect Manager↔credproxy chart
// misconfiguration — credproxy runs as a sidecar of dispatched task Pods
// and is not reachable at manager-startup. What it CAN prove is that the
// key bytes the manager will hand to the dispatcher do round-trip
// correctly through the canonical Sign/Verify pair. A future plan that
// adds a reachable health endpoint on credproxy can extend this with a
// real on-wire probe.
func hmacSelfTest(signingKey []byte) error {
	const probeTaskUID = "manager-startup-probe"
	token, err := credproxy.Sign(signingKey, probeTaskUID, time.Minute)
	if err != nil {
		return fmt.Errorf("hmac self-test: Sign failed: %w", err)
	}
	if err := credproxy.Verify(signingKey, token, probeTaskUID); err != nil {
		return fmt.Errorf("hmac self-test: Verify failed (signing-key integrity broken): %w", err)
	}
	return nil
}

//nolint:gocyclo // manager entrypoint wires flags, TLS, otel, and all reconcilers; setup complexity is inherent
func main() {
	var configPath string
	var leaderElect bool
	var watchNamespace string
	var developmentStageRuntime, stageAdmissionEnabled, stageDispatchEnabled bool
	var metricsAddr string
	var pprofAddr string
	var webhookCertPath string
	// Phase 2 flags (Plan 12 wiring).
	var subagentImage string
	var credproxyImage string
	var defaultFileTouchMode string
	var rateLimitDefaultRPM int
	var rateLimitDefaultBurst int
	// Phase 14 flags (Plan 14-05 wiring — D-02/D-05 operator tuning).
	var pricingOverridesJSON string
	var budgetReservePerDispatchCents int64
	var budgetDefaultAbsoluteCapCents int64
	var budgetDefaultRollingWindowCapCents int64
	// Phase 53 flag (CFG-01/D-01 — chart config surface for the verify tier).
	var verifyLevelsJSON string
	// Phase 59 flag (D-02/D-14/D-15 — chart config surface for the
	// generate-and-filter tier). Mirrors verifyLevelsJSON's flag/parse/Deps
	// wiring exactly.
	var generateFilterLevelsJSON string
	// Phase 61 flag (D-03/D-11 — chart config surface for the tournament-
	// selection tier). Mirrors generateFilterLevelsJSON's flag/parse/Deps
	// wiring exactly, plus the reused K-panel sub-block validation.
	var tournamentLevelsJSON string

	flag.StringVar(&configPath, "config", "/etc/tide/config.yaml", "Path to runtime config YAML")
	flag.BoolVar(&leaderElect, "leader-elect", true, "Enable leader election (CTRL-03)")
	flag.StringVar(&watchNamespace, "watch-namespace", "",
		"Restrict watches to this namespace (AUTH-02). Empty = all namespaces.")
	flag.BoolVar(&stageAdmissionEnabled, "stage-admission-enabled", false,
		"Allow Stage Projects and revision seals in the watched namespace")
	flag.BoolVar(&stageDispatchEnabled, "stage-dispatch-enabled", false,
		"Allow new Stage Jobs in the watched namespace")
	flag.BoolVar(&developmentStageRuntime, "development-stage-runtime", false,
		"Enable unqualified Stage admission and dispatch only in an explicit --watch-namespace "+
			"for isolated development qualification")
	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8443",
		"Bind address for the metrics endpoint (controllerManager.manager.args in values.yaml)")
	flag.StringVar(&pprofAddr, "pprof-bind-address", "",
		"Bind address for runtime profiling (empty disables profiling; use loopback for development)")
	flag.StringVar(&webhookCertPath, "webhook-cert-path", "/tmp/k8s-webhook-server/serving-certs",
		"Path to the webhook serving cert directory "+
			"(controller-runtime CertDir; controllerManager.manager.args in values.yaml)")
	// Phase 2 flags — bound from Helm values.yaml via the controller Deployment args.
	flag.StringVar(&subagentImage, "subagent-image", "",
		"Helm default-tier image for the subagent container. CRD fields (Spec.Subagent.Image, "+
			"Spec.Subagent.Levels.<level>.Image) take precedence over this flag (Phase 13 DISPATCH-01). "+
			"When set, overrides CLAUDE_SUBAGENT_IMAGE env so the unchanged chart (still passing "+
			"--subagent-image until 13-03) dispatches the stub in kind. "+
			"(images.stubSubagent in values.yaml)")
	flag.StringVar(&credproxyImage, "credproxy-image", "",
		"Image ref for the tide-credproxy sidecar (images.credProxy in values.yaml)")
	flag.StringVar(&defaultFileTouchMode, "default-file-touch-mode", "warn",
		"Cluster-level file-touch validation mode (planAdmission.fileTouchMode in values.yaml; warn|strict)")
	flag.IntVar(&rateLimitDefaultRPM, "rate-limit-default-rpm", 60,
		"Default requests-per-minute rate limit (rateLimits.defaults.requestsPerMinute in values.yaml)")
	flag.IntVar(&rateLimitDefaultBurst, "rate-limit-default-burst", 10,
		"Default burst size for rate-limit buckets (rateLimits.defaults.burst in values.yaml)")
	// Phase 14 flags — operator billing tuning. Flag-over-config chosen for
	// consistency with --rate-limit-default-rpm (RESEARCH Open Question 1 resolved:
	// flag mirrors the established Helm→flag pattern for per-operator tunables).
	flag.StringVar(&pricingOverridesJSON, "pricing-overrides-json", "",
		"JSON map of model-ID to price overrides in cents/MTok (Helm pricing.overrides, D-02); validated at startup")
	flag.Int64Var(&budgetReservePerDispatchCents, "budget-reserve-per-dispatch-cents", 100,
		"Flat per-dispatch reservation estimate in cents (Helm budget.reservePerDispatchCents, D-05); 0 disables pre-charge")
	// 260913-ppr: charts/tide/values.yaml has documented budget.defaults.* as
	// install-wide caps since Phase 4, but nothing consumed them — an operator
	// lowering the chart default to bound a run got no enforcement at all.
	// A per-Project cap always wins; these bind only a Project that left its
	// own cap at 0 (CEL admits it, and it previously meant unlimited).
	flag.Int64Var(&budgetDefaultAbsoluteCapCents, "budget-default-absolute-cap-cents", 0,
		"Chart-tier absolute cap in cents for Projects with no cap of their own "+
			"(Helm budget.defaults.absoluteCapCents); 0 = no default")
	flag.Int64Var(&budgetDefaultRollingWindowCapCents, "budget-default-rolling-window-cap-cents", 0,
		"Chart-tier rolling-window cap in cents for Projects with no cap of their own "+
			"(Helm budget.defaults.rollingWindowCapCents); 0 = no default")
	// Phase 53 flag (CFG-01/D-01/D-04): the structured per-level verify posture
	// map. Rides a flag (not an env var) per RESEARCH Finding 8 — a single
	// structured value, same shape as --pricing-overrides-json, not 15
	// discrete TIDE_VERIFY_* env vars.
	flag.StringVar(&verifyLevelsJSON, "verify-levels-json", "",
		"JSON map of level to verify posture defaults (Helm subagent.verify.levels, D-01/D-04); validated at startup")
	// Phase 59 flag (D-02/D-14/D-15): the structured per-level generate-and-
	// filter posture map, mirroring --verify-levels-json's flag shape exactly
	// (one structured value, not four discrete TIDE_GENERATE_FILTER_* env vars).
	flag.StringVar(&generateFilterLevelsJSON, "generate-filter-levels-json", "",
		"JSON map of level to generate-and-filter posture defaults "+
			"(Helm subagent.generateFilter.levels, D-02/D-14/D-15); validated at startup")
	// Phase 61 flag (D-03/D-11): the structured per-level tournament-selection
	// posture map, mirroring --generate-filter-levels-json's flag shape
	// exactly (one structured value, incl. the reused K-panel sub-block).
	flag.StringVar(&tournamentLevelsJSON, "tournament-levels-json", "",
		"JSON map of level to tournament-selection posture defaults "+
			"(Helm subagent.tournament.levels, D-03/D-11); validated at startup")

	// Phase 3 plan 03-09 — Helm env-var wiring. Set by the controller Deployment
	// env block from charts/tide/values.yaml. Helpers in cmd/manager/env.go.
	//
	//   TIDE_PUSH_IMAGE              → ProjectReconciler.TidePushImage
	//   CLAUDE_SUBAGENT_IMAGE        → ProviderDefaults.Image (D-C2 last fallback)
	//   TIDE_DEFAULT_MODEL_MILESTONE → ProviderDefaults.Models["milestone"]  D-C4
	//   TIDE_DEFAULT_MODEL_PHASE     → ProviderDefaults.Models["phase"]      D-C4
	//   TIDE_DEFAULT_MODEL_PLAN      → ProviderDefaults.Models["plan"]       D-C4
	//   TIDE_DEFAULT_MODEL_TASK      → ProviderDefaults.Models["task"]       D-C4
	//   TIDE_LEADER_LEASE_SECONDS    → ctrl.Options.LeaseDuration            D-D1
	//   TIDE_LEADER_RENEW_SECONDS    → ctrl.Options.RenewDeadline            D-D1
	//   TIDE_LEADER_RETRY_SECONDS    → ctrl.Options.RetryPeriod              D-D1
	// PROD_OVERRIDE_REQUIRED: dev default; production deployments must override
	// via Helm values.tidePushImage (which sets TIDE_PUSH_IMAGE on the controller
	// env). The :v0.1.0-dev tag tracks main and is NOT a release-stable placeholder.
	tidePushImage := envOrDefault("TIDE_PUSH_IMAGE", "ghcr.io/jsquirrelz/tide-push:v0.1.0-dev")

	// TIDE_REPORTER_IMAGE → four reconcilers' ReporterImage field (Phase 09 plan 09-06).
	// The tide-reporter reader Job reads out.json from the project-namespace PVC and
	// materializes child CRDs via the K8s API (Option C architecture). When empty,
	// the spawn site logs an Info message and skips Job creation (mirrors TIDE_PUSH_IMAGE
	// skip in boundary_push.go:80-88). Override via Helm values.images.tideReporter.
	// PROD_OVERRIDE_REQUIRED: dev default; production deployments must override via Helm.
	reporterImage := envOrDefault("TIDE_REPORTER_IMAGE", "ghcr.io/jsquirrelz/tide-reporter:v0.1.0-dev")

	// TIDE_IMPORT_IMAGE → ImportController's ImportImage field (Phase 28 IMPORT-01).
	// The tide-import Job re-keys salvaged envelope trees from old-UID to new-UID paths.
	// When empty, ImportController skips Job creation (mirrors TIDE_REPORTER_IMAGE skip).
	// Injected by the chart (Phase 28 plan 01 tideImport block). PROD_OVERRIDE_REQUIRED.
	importImage := envOrDefault("TIDE_IMPORT_IMAGE", "ghcr.io/jsquirrelz/tide-import:v0.1.0-dev")

	// TIDE_VERIFIER_IMAGE → TaskReconciler.VerifierImage field (Phase 51 the Task loop).
	// The read-only tide-langgraph-verifier Job runs the planner-authored gate command(s)
	// against the ReadOnly worktree and writes a gate_decision verdict. When empty,
	// dispatchVerifier logs and leaves the Task benignly parked in Verifying rather than
	// creating an unschedulable Job (LO-01 — mirrors the TIDE_REPORTER_IMAGE/TIDE_PUSH_IMAGE
	// skip). Injected by the chart images.tideLanggraphVerifier block. PROD_OVERRIDE_REQUIRED.
	verifierImage := envOrDefault("TIDE_VERIFIER_IMAGE", "ghcr.io/jsquirrelz/tide-langgraph-verifier:v0.1.0-dev")

	// TIDE_VERIFIER_MODEL → VerifyDefaults.Model (Phase 53 CFG-01/D-02). Empty
	// keeps today's borrow-the-level-executor-model behavior — the chart's
	// subagent.verify.model supplies a dedicated verifier model default.
	verifierModel := envOrDefault("TIDE_VERIFIER_MODEL", "")

	// TIDE_VERIFIER_VENDOR → VerifyDefaults.Vendor (Phase 54 MIG-03/OBS-05
	// D-08). Empty means "no chart default" — verification can deliberately
	// run on a different provider than authoring (evaluator-independence
	// doctrine); resolveVerifierVendor (plan 54-03) falls through when
	// unset. Validated fail-closed below alongside the per-level defaults.
	verifierVendor := envOrDefault("TIDE_VERIFIER_VENDOR", "")

	// TIDE_EGRESS_PROXY_ENDPOINT → EgressProxyEndpoint field on
	// PlannerReconcilerDeps/TaskReconcilerDeps/systemloop.ExperimentDeps
	// (Phase 57 MIG-01, plan 57-10). The chart's default egress-proxy
	// backend renders this as a full proxy URL (scheme + host + port,
	// plan 57-09's Service name + subagent.egress.proxy.port); empty means
	// egress proxying is off — mirrors the established "empty = skip"
	// posture TIDE_VERIFIER_IMAGE/TIDE_REPORTER_IMAGE already use, never a
	// hardcoded fallback endpoint that could point dispatch pods at a
	// Service that may not exist. Injected by the chart's
	// phase57-egress-proxy-endpoint-injected block. PROD_OVERRIDE_REQUIRED.
	egressProxyEndpoint := envOrDefault("TIDE_EGRESS_PROXY_ENDPOINT", "")

	// Single source for the cluster-wide workspace PVC name, read by both the
	// ProjectReconciler and the ImportReconciler so they cannot skew. The chart
	// exposes this as workspaces.pvc.name; the import Job mounts this PVC, so a
	// rename that reaches only one reconciler would leave the Job mounting a
	// non-existent claim and the pod stuck Pending (WR-03).
	// TODO: wire TIDE_WORKSPACES_PVC_NAME through the chart from
	// workspaces.pvc.name so an operator override propagates to both reconcilers.
	sharedPVCName := envOrDefault("TIDE_WORKSPACES_PVC_NAME", "tide-projects")

	// PROD_OVERRIDE_REQUIRED: dev default; production deployments must override
	// via Helm subagent.defaults.image (which sets CLAUDE_SUBAGENT_IMAGE on the
	// controller env — the env var name is historical, see the chart template's
	// own comment; it is not CLI-specific). The :v0.1.0-dev tag tracks main and
	// is NOT a release-stable placeholder. Phase 63 plan 11 (MIG-06): the
	// compiled fallback now names the LangGraph image, matching the chart's
	// own default flip — the CLI image is deprecated (see
	// .planning/notes/cli-deprecation-decision-2026-08.md).
	claudeSubagentImage := envOrDefault("CLAUDE_SUBAGENT_IMAGE", "ghcr.io/jsquirrelz/tide-langgraph-verifier:v0.1.0-dev")
	helmProviderDefaults := tideHelmProviderDefaults(claudeSubagentImage)
	endpointProfiles, endpointErr := pkgdispatch.ParseInferenceEndpoints(os.Getenv("TIDE_INFERENCE_ENDPOINTS"))
	if endpointErr != nil {
		fmt.Fprintln(os.Stderr, "invalid inference endpoint registry:", endpointErr)
		os.Exit(1)
	}
	helmProviderDefaults.Endpoints = endpointProfiles
	// Phase 56 FAN-02: chart-supplied fan-out/reduce (tidepool) cost/OOM
	// rails, constructed ONCE and assigned onto BOTH plannerDeps and
	// TaskReconcilerDeps below — mirrors the VerifyDefaults dual-wiring
	// comment above (one config chokepoint, never a second re-resolution).
	fanoutDefaults := resolveFanoutDefaults()
	leaderLease, leaderRenew, leaderRetry := resolveLeaderElectionTiming()

	opts := zap.Options{Development: false}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()
	stageAdmissionEnabled, stageDispatchEnabled, stageAdmissionNamespace, stageDevelopmentErr := stageRuntimeGates(
		flag.CommandLine, developmentStageRuntime, stageAdmissionEnabled, stageDispatchEnabled, watchNamespace)
	if stageDevelopmentErr != nil {
		fmt.Fprintln(os.Stderr, stageDevelopmentErr)
		os.Exit(1)
	}
	if len(endpointProfiles) > 0 && !leaderElect {
		fmt.Fprintln(os.Stderr, "named endpoints require leader election for capacity admission")
		os.Exit(1)
	}

	// Phase 14 startup validation (T-14-01 / ASVS V5): validate flags before
	// constructing any component. Fail-fast: running with silently-broken billing
	// config is worse than failing to start (operator sees the error immediately).
	if pricingOverridesJSON != "" {
		if _, err := pkgdispatch.ParsePricingOverrides(pricingOverridesJSON); err != nil {
			fmt.Fprintf(os.Stderr, "invalid --pricing-overrides-json: %v\n", err)
			os.Exit(1)
		}
	}
	if budgetReservePerDispatchCents < 0 {
		fmt.Fprintf(os.Stderr, "--budget-reserve-per-dispatch-cents must be >= 0 (got %d)\n", budgetReservePerDispatchCents)
		os.Exit(1)
	}
	if budgetDefaultAbsoluteCapCents < 0 || budgetDefaultRollingWindowCapCents < 0 {
		fmt.Fprintf(os.Stderr, "--budget-default-*-cap-cents must be >= 0 (got %d, %d)\n",
			budgetDefaultAbsoluteCapCents, budgetDefaultRollingWindowCapCents)
		os.Exit(1)
	}
	// Phase 53 startup validation (T-53-03 / ASVS V5): same fail-fast shape as
	// --pricing-overrides-json above, but the PARSED map is kept (not
	// discarded) — it populates VerifyDefaults.Levels below.
	verifyLevelDefaults, err := pkgdispatch.ParseVerifyLevelDefaults(verifyLevelsJSON)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid --verify-levels-json: %v\n", err)
		os.Exit(1)
	}
	// Phase 59 startup validation (T-59-02-01 / ASVS V5): identical fail-fast
	// shape to --verify-levels-json above — the PARSED map populates
	// plannerDeps.GenerateFilterDefaults below.
	generateFilterLevelDefaults, err := pkgdispatch.ParseGenerateFilterLevelDefaults(generateFilterLevelsJSON)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid --generate-filter-levels-json: %v\n", err)
		os.Exit(1)
	}
	// Phase 61 startup validation (T-61-06 / ASVS V5): identical fail-fast
	// shape to --generate-filter-levels-json above — the PARSED map populates
	// plannerDeps.TournamentDefaults below.
	tournamentLevelDefaults, err := pkgdispatch.ParseTournamentLevelDefaults(tournamentLevelsJSON)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid --tournament-levels-json: %v\n", err)
		os.Exit(1)
	}
	// Phase 54 MIG-03/OBS-05 startup validation (D-05 tier 2 / T-54-02):
	// fail-closed on ANY chart-supplied vendor value the dispatch-time
	// registry does not enable (mirrors the ParseVerifyLevelDefaults
	// fail-fast shape above) — running with a broadly-misconfigured chart
	// default is worse than refusing to start.
	for level, v := range helmProviderDefaults.PerLevelVendors {
		if err := pkgdispatch.ValidateVendor(v); err != nil {
			fmt.Fprintf(os.Stderr, "invalid TIDE_DEFAULT_VENDOR_%s: %v\n", strings.ToUpper(level), err)
			os.Exit(1)
		}
	}
	if verifierVendor != "" {
		if err := pkgdispatch.ValidateVendor(verifierVendor); err != nil {
			fmt.Fprintf(os.Stderr, "invalid TIDE_VERIFIER_VENDOR: %v\n", err)
			os.Exit(1)
		}
	}
	// VerifyDefaults is constructed ONCE and assigned onto BOTH Deps literals
	// below (mirrors the existing VerifierImage dual-wiring — RESEARCH
	// Assumption A2: if only one Deps gets it, one dispatch tier silently
	// loses chart enablement).
	verifyDefaults := controller.VerifyDefaults{
		Image:  verifierImage,
		Model:  verifierModel,
		Vendor: verifierVendor,
		Levels: verifyLevelDefaults,
	}

	// Phase 13 DISPATCH-01 compatibility shim: if --subagent-image was passed (non-empty),
	// it overrides helmProviderDefaults.Image so the unchanged chart (still passing
	// --subagent-image={{ .Values.images.stubSubagent.* }} until plan 13-03 drops the arg)
	// continues to dispatch the stub in kind and Layer B. The flag is now the default tier
	// only — CRD fields (Spec.Subagent.Image, Spec.Subagent.Levels.<level>.Image) always
	// beat it via resolveImage in each reconciler.
	if subagentImage != "" {
		helmProviderDefaults.Image = subagentImage
	}

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))
	//nolint:logcheck // controller-runtime logr idiom; klogr LoggerWithName helper not adopted
	setupLog := ctrl.Log.WithName("setup")

	// Establish the manager's parent context early — used by both OTel
	// init below and mgr.Start at the bottom. ctrl.SetupSignalHandler
	// returns a context that is cancelled on SIGINT/SIGTERM so the
	// manager (and the batch span processor) shut down cleanly.
	signalCtx := ctrl.SetupSignalHandler()

	// Phase 4 D-O3: OTel TracerProvider boot. Returns a no-op TP when
	// OTEL_EXPORTER_OTLP_ENDPOINT is unset so `kind` clusters work
	// without an OTLP collector; otherwise builds the real SDK TP
	// with an OTLP gRPC exporter. NewTracerProvider also calls
	// otel.SetTracerProvider so reconciler code using otel.Tracer(...)
	// resolves to the right TP. Pitfall 24: provider.go does NOT pass
	// WithSampler — OTEL_TRACES_SAMPLER env var governs.
	tp, otelShutdown, err := otelinit.NewTracerProvider(signalCtx)
	if err != nil {
		setupLog.Error(err, "otel init failed")
		os.Exit(1)
	}
	_ = tp // captured by the global otel handle; named here only so it
	// remains visible if a future caller wants to thread it explicitly.

	// Phase 44 TRACE-03/D-06: capture the SAME env var otelinit just read
	// above so the reporter Job's own TracerProvider resolves the identical
	// collector (forwarded via PlannerReconcilerDeps.OTLPEndpoint below).
	// Empty = tracing dark; the reporter env block is omitted entirely.
	// Phase 47 PHX-02/D-08: the manager reads OTEL_EXPORTER_OTLP_HEADERS only
	// to learn WHETHER headers are configured — the decoded value never
	// leaves the manager process. When set, reporter Jobs are threaded the
	// FIXED headers-Secret NAME (controller.ReporterOTLPHeadersSecretName)
	// instead, and resolve the value themselves at runtime from the Secret
	// mirrored into their own project namespace via secretKeyRef (forwarded
	// via PlannerReconcilerDeps.OTLPHeadersSecret below).
	otlpEndpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	otlpHeadersSecret := ""
	if os.Getenv("OTEL_EXPORTER_OTLP_HEADERS") != "" {
		otlpHeadersSecret = controller.ReporterOTLPHeadersSecretName
	}
	defer func() {
		// Bounded shutdown — the batch processor flushes outstanding
		// spans to the collector before the process exits. Use
		// context.Background() because signalCtx is already cancelled
		// when this defer runs.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := otelShutdown(shutdownCtx); err != nil {
			setupLog.Error(err, "otel shutdown failed")
		}
	}()

	// 1. Load runtime config (CTRL-04).
	cfg, err := config.Load(configPath)
	if err != nil {
		setupLog.Error(err, "failed to load config", "path", configPath)
		os.Exit(1)
	}
	setupLog.Info("loaded config",
		"plannerConcurrency", cfg.PlannerConcurrency,
		"executorConcurrency", cfg.ExecutorConcurrency,
		"maxConcurrentReconciles", cfg.MaxConcurrentReconciles)

	// 2. Build scheme with v1alpha3 + corev1 + batchv1. v1alpha3 is the sole
	// served+storage version (Phase 40 D-01 reinstall-only removal) — nothing
	// prior is registered; checkSchemaRevisionGuard fail-closes any Project
	// authored under an earlier schema instead of relying on scheme decode.
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(tidev1alpha3.AddToScheme(scheme))
	// +kubebuilder:scaffold:scheme

	// 3. Construct the Manager (CTRL-01, CTRL-03).
	//    Phase 3 D-D1: leader-election timings come from Helm via the env-var
	//    helpers above (lease > renew > retry invariant enforced by
	//    resolveLeaderElectionTiming defaults; controller-runtime validates).
	//    Every client shares one transport so Lease work reads through one
	//    read session and its writes, through any client, reach that session.
	restConfig := ctrl.GetConfigOrDie()
	restConfig.Wrap(stage.ReadSessionTransport)
	mgr, err := ctrl.NewManager(restConfig, managerShutdownOptions(ctrl.Options{
		Scheme:                 scheme,
		LeaderElection:         leaderElect,
		LeaderElectionID:       "tide-controller-leader.tideproject.k8s",
		LeaseDuration:          &leaderLease,
		RenewDeadline:          &leaderRenew,
		RetryPeriod:            &leaderRetry,
		HealthProbeBindAddress: ":8081",
		Cache:                  managerCacheOptions(watchNamespace),
		Metrics:                managerMetricsOptions(metricsAddr),
		PprofBindAddress:       pprofAddr,
		WebhookServer:          webhook.NewServer(webhook.Options{Port: 9443, CertDir: webhookCertPath}),
	}))
	if err != nil {
		setupLog.Error(err, "unable to start manager")
		os.Exit(1)
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("informer-synced", cacheSyncHealthz(mgr)); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	// 4. Construct both parallelism pools (POOL-01).
	plannerPool := pool.New(cfg.PlannerConcurrency, "planner")
	executorPool := pool.New(cfg.ExecutorConcurrency, "executor")

	// 5. Pre-charge pools from live Jobs on restart (POOL-02).
	//    Best-effort with a 30-second deadline; errors are logged but non-fatal.
	preChargeCtx, preChargeCancel := context.WithTimeout(context.Background(), preChargeTimeout)
	defer preChargeCancel()
	if err := plannerPool.PreCharge(preChargeCtx, mgr.GetClient(), "tideproject.k8s/role=planner"); err != nil {
		setupLog.Error(err, "planner pool pre-charge failed (non-fatal)")
	}
	if err := executorPool.PreCharge(preChargeCtx, mgr.GetClient(), "tideproject.k8s/role=executor"); err != nil {
		setupLog.Error(err, "executor pool pre-charge failed (non-fatal)")
	}

	// 6. Phase 2 component wiring (Plan 12).
	//    a. HMAC signing key — fail-fast; running without it breaks HMAC validation (HARN-03).
	signingKey, err := decodeSigningKeyFromEnv()
	if err != nil {
		setupLog.Error(err, "signing key required (HARN-03)")
		os.Exit(1)
	}
	//    a.bis WR-11: Self-test the signing key by signing + verifying a probe
	//    token through the same credproxy.Sign/Verify code path the dispatcher
	//    uses. Catches in-process key corruption (e.g. the historical
	//    double-base64-decode regression) at boot rather than after the first
	//    dispatch lands and per-task auth errors start flooding the log.
	//    Does NOT prove on-wire credproxy reachability — credproxy is a
	//    per-Pod sidecar that does not exist at manager-startup time.
	if err := hmacSelfTest(signingKey); err != nil {
		setupLog.Error(err, "HMAC self-test failed at startup (WR-11)")
		os.Exit(1)
	}
	setupLog.Info("HMAC self-test passed", "key-bytes", len(signingKey))
	//    b. Budget store — in-process per-Secret-UID rate-limiter cache (D-D1).
	budgetStore := budget.NewStore()
	//    b.2 Phase 14 D-05: in-process reservation store for pre-dispatch cost
	//    estimation. The recovering store gates reconciliation/admission until
	//    the startup runnable publishes its uncached snapshot.
	reservationStore := budget.NewRecoveringReservationStore()
	// Chart-tier caps ride the production store (set once here, never mutated)
	// so the halt predicate and the reservation gate resolve the SAME effective
	// cap. The System-loop's independent eval store deliberately keeps the zero
	// value — its pool is bounded by its own eval budget, not Project caps.
	reservationStore.Defaults = budget.Defaults{
		AbsoluteCapCents:      budgetDefaultAbsoluteCapCents,
		RollingWindowCapCents: budgetDefaultRollingWindowCapCents,
	}
	//    b.3 Phase 55 SYS-04: a SECOND, wholly independent ReservationStore
	//    for the System-loop eval-budget pool. Deliberately never handed to
	//    any production reconciler (T-55-21 — the two pools must never
	//    commingle) and deliberately NOT registered with RederiveReservations
	//    below: system-evaluator Jobs carry no estimated-cost label (the
	//    ExperimentReconciler omits the estimate at Job build) AND
	//    RederiveReservations itself skips level=system Jobs, so a restart
	//    can never absorb eval-pool spend into the production store. This
	//    pool restarting at zero reserved is the PERMISSIVE direction for
	//    its cap; the namespace-wide in-flight-1 evaluator gate bounds the
	//    overshoot to a single dispatch estimate.
	evalReservations := budget.NewReservationStore()
	//    c. Rate-limit defaults from Helm values (rateLimits.defaults.* in values.yaml).
	defaults := budget.Limits{
		RequestsPerMinute: rateLimitDefaultRPM,
		BurstSize:         rateLimitDefaultBurst,
	}
	//    d. EnvelopeOut reader — prefer the completed subagent container's
	//       termination message because Task PVCs are namespace-local; keep the
	//       filesystem reader as a same-namespace/local-test fallback.
	envReader := &podjob.PodStatusEnvelopeReader{
		Client:   mgr.GetAPIReader(),
		Fallback: &podjob.FilesystemEnvelopeReader{WorkspaceRoot: "/workspaces"},
	}
	//    e. Dispatcher — wires PodJobBackend into both Plan and Task reconcilers' Phase 2
	//       dispatch paths (cascade-8 fix per .planning/debug/credproxy-backoff-suppression.md).
	//       Without this, plan_controller.go:121 and task_controller.go:167 short-circuit
	//       and no Job is ever created in production.

	mcpAdmission, mcpErr := podjob.LoadMCPAdmission(
		os.Getenv("TIDE_MCP_CATALOG_FILE"), os.Getenv("TIDE_MCP_SIGNING_KEY_FILE"),
		os.Getenv("TIDE_MCP_ISSUER"), os.Getenv("TIDE_MCP_KEY_ID"), os.Getenv("TIDE_MCP_LEDGER_NAMESPACE"))
	if mcpErr != nil {
		fmt.Fprintln(os.Stderr, "invalid MCP admission configuration:", mcpErr)
		os.Exit(1)
	}
	if mcpAdmission != nil {
		ledgerConfig := rest.CopyConfig(mgr.GetConfig())
		ledgerConfig.QPS, ledgerConfig.Burst, ledgerConfig.Timeout = 10, 32, 5*time.Second
		ledgerClient, err := client.New(ledgerConfig, client.Options{Scheme: mgr.GetScheme()})
		if err != nil {
			fmt.Fprintln(os.Stderr, "MCP registration client unavailable")
			os.Exit(1)
		}
		mcpAdmission.Ledger.Client = ledgerClient
	}
	memoryAdmission, memoryErr := podjob.LoadMemoryAdmission(
		os.Getenv("TIDE_MEMORY_SIGNING_KEY_FILE"), os.Getenv("TIDE_MEMORY_ISSUER"),
		os.Getenv("TIDE_MEMORY_KEY_ID"), os.Getenv("TIDE_MEMORY_URL"), os.Getenv("TIDE_MEMORY_CA_SECRET"))
	if memoryErr != nil {
		fmt.Fprintln(os.Stderr, "invalid memory admission configuration:", memoryErr)
		os.Exit(1)
	}
	endpointAdmission := &podjob.EndpointAdmission{
		Reader: mgr.GetAPIReader(), MCP: mcpAdmission, MemoryService: memoryAdmission,
		ExecutorCapacity: cfg.ExecutorConcurrency,
		WatchNamespace:   watchNamespace,
		ReadyForDispatch: reservationStore.RecoveryReady,
	}
	dispatcher := &podjob.PodJobBackend{
		CompletionReader:  mgr.GetAPIReader(),
		EndpointAdmission: endpointAdmission,
		Client:            mgr.GetClient(),
		Scheme:            mgr.GetScheme(),
		// Phase 13: use post-shim default tier (CRD fields resolved inline in Run).
		SubagentImage:        helmProviderDefaults.Image,
		CredproxyImage:       credproxyImage,
		SigningKey:           signingKey,
		EnvReader:            envReader,
		PVCName:              sharedPVCName,
		PricingOverridesJSON: pricingOverridesJSON,
		// SIGN-01 / D-03: chart-tier agent identity for the fixture backend's
		// inline precedence mirror (same source as the controllers' HelmProviderDefaults).
		AgentName:  helmProviderDefaults.AgentName,
		AgentEmail: helmProviderDefaults.AgentEmail,
	}

	// 7. Register all six reconcilers (CTRL-01).
	//    Phase 3 plan 03-09: TidePushImage (Project) + HelmProviderDefaults
	//    (Milestone/Phase/Plan) are wired from Helm env vars (D-C4 / D-B5).
	//
	// dispatchRecorder is the shared EventRecorder for dispatch chokepoints
	// that have no reconciler-receiver of their own to lazily wire one from
	// (PlanReconciler, TaskReconciler, and level_verify.go's shared
	// dispatchLevelVerifier — unlike Milestone/Phase/Project, which each wire
	// their own top-level r.Recorder in SetupWithManager). Built once here
	// and reused everywhere so vendorGateCheck's Warning event actually
	// fires at every dispatch chokepoint, not just the three that happen to
	// have a top-level Recorder field (Phase 54 WR-01).
	//nolint:staticcheck // SA1019: GetEventRecorderFor returns record.EventRecorder (the Recorder field type).
	dispatchRecorder := mgr.GetEventRecorderFor("tide-manager")

	// plannerDeps carries the dispatch-tier deps shared by the four
	// planner-tier reconcilers (Milestone/Phase/Plan/Project), built once and
	// assigned four times below (plan 41-06 consolidation). A forgotten
	// wiring is now a one-place mistake instead of a per-reconciler one — the
	// cascade-8 class (never-assigned Dispatcher field; see
	// .planning/debug/credproxy-backoff-suppression.md) this closes.
	plannerDeps := controller.PlannerReconcilerDeps{
		CompletionReader:     mgr.GetAPIReader(),
		EndpointAdmission:    endpointAdmission,
		Dispatcher:           dispatcher,
		EnvReader:            envReader,
		SigningKey:           signingKey,
		CredproxyImage:       credproxyImage,
		TidePushImage:        tidePushImage,
		ReporterImage:        reporterImage,
		HelmProviderDefaults: helmProviderDefaults,
		PricingOverridesJSON: pricingOverridesJSON,
		OTLPEndpoint:         otlpEndpoint,
		OTLPHeadersSecret:    otlpHeadersSecret,
		// Phase 52 D-03/D-07/D-10: plan-check + phase/milestone/project
		// level-verify dispatch through the SAME verifier image and the SAME
		// ReservationStore instance TaskReconciler receives below — one
		// project-wide budget pool, no second counter (T-52-10).
		VerifierImage:        verifierImage,
		Reservations:         reservationStore,
		ReserveEstimateCents: budgetReservePerDispatchCents,
		// Phase 53 CFG-01/D-04: chart-supplied verify-tier defaults, mirroring
		// the VerifierImage dual-wiring onto TaskReconcilerDeps below.
		VerifyDefaults: verifyDefaults,
		// Phase 59 D-02/D-14/D-15: chart-supplied generate-and-filter
		// per-level defaults, the config trigger surface the dispatch-
		// admission chain (59-06/59-07) reads. Planner-tier-only — no
		// TaskReconcilerDeps twin (generate-filter is not a Task-level
		// concept).
		GenerateFilterDefaults: generateFilterLevelDefaults,
		// Phase 61 D-03/D-11: chart-supplied tournament-selection per-level
		// defaults, mirroring GenerateFilterDefaults' wiring exactly
		// (planner-tier-only — no TaskReconcilerDeps twin, task-seam
		// tournament is out of scope this phase).
		TournamentDefaults: tournamentLevelDefaults,
		// Phase 54 WR-01: powers vendorGateCheck's Warning event at the Plan
		// planner-tier gate, the Plan plan-check verifier gate, and the
		// shared Phase/Milestone/Project level-verify gate.
		Recorder: dispatchRecorder,
		// Phase 56 FAN-02: the SAME FanoutDefaults instance TaskReconcilerDeps
		// receives below — one resolved-rails source (ResolveTidepoolRails),
		// no re-resolution drift between the planner and executor tiers.
		FanoutDefaults: fanoutDefaults,
		// Phase 57 MIG-01: the SAME egressProxyEndpoint value TaskReconcilerDeps
		// and systemloop.ExperimentDeps receive below — one config chokepoint,
		// mirrors the VerifierImage dual-wiring precedent above.
		EgressProxyEndpoint: egressProxyEndpoint,
	}
	if err := (&controller.ProjectReconciler{
		Client:                  mgr.GetClient(),
		Scheme:                  mgr.GetScheme(),
		MaxConcurrentReconciles: cfg.MaxConcurrentReconciles.Project,
		WatchNamespace:          watchNamespace,
		Deps:                    plannerDeps,
		// SharedPVCName reads the same sharedPVCName source as the other
		// reconcilers (mirrors ImportReconciler's WR-03 wiring). Previously
		// unwired here despite the field existing on ProjectReconciler — its
		// own sharedPVCName() accessor always fell back to
		// defaultSharedPVCName regardless of --workspaces-pvc-name.
		SharedPVCName:         sharedPVCName,
		StageWorkspaceRoot:    "/workspaces",
		StageAdmissionEnabled: stageAdmissionEnabled,
		StageDispatchEnabled:  stageDispatchEnabled,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Project")
		os.Exit(1)
	}
	if err := (&controller.MilestoneReconciler{
		Client:                  mgr.GetClient(),
		Scheme:                  mgr.GetScheme(),
		MaxConcurrentReconciles: cfg.MaxConcurrentReconciles.Milestone,
		PlannerPool:             plannerPool,
		WatchNamespace:          watchNamespace,
		Deps:                    plannerDeps,
		// SharedPVCName reads the same sharedPVCName source as ProjectReconciler
		// so the planner dispatch Job mounts the PVC the rest of the controller
		// writes to (mirrors ImportReconciler's WR-03 wiring).
		SharedPVCName: sharedPVCName,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Milestone")
		os.Exit(1)
	}
	if err := (&controller.PhaseReconciler{
		Client:                  mgr.GetClient(),
		Scheme:                  mgr.GetScheme(),
		MaxConcurrentReconciles: cfg.MaxConcurrentReconciles.Phase,
		PlannerPool:             plannerPool,
		WatchNamespace:          watchNamespace,
		Deps:                    plannerDeps,
		// SharedPVCName reads the same sharedPVCName source as ProjectReconciler
		// so the planner dispatch Job mounts the PVC the rest of the controller
		// writes to (mirrors ImportReconciler's WR-03 wiring).
		SharedPVCName: sharedPVCName,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Phase")
		os.Exit(1)
	}
	if err := (&controller.PlanReconciler{
		Client:                  mgr.GetClient(),
		Scheme:                  mgr.GetScheme(),
		MaxConcurrentReconciles: cfg.MaxConcurrentReconciles.Plan,
		PlannerPool:             plannerPool,
		WatchNamespace:          watchNamespace,
		Deps:                    plannerDeps,
		// Phase 15 D-05: same cluster-level default as the webhook so the reconciler
		// gate uses the same baseline mode when no Project.Spec overrides it.
		DefaultFileTouchMode: defaultFileTouchMode,
		// SharedPVCName reads the same sharedPVCName source as ProjectReconciler
		// so the planner dispatch Job mounts the PVC the rest of the controller
		// writes to (mirrors ImportReconciler's WR-03 wiring).
		SharedPVCName: sharedPVCName,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Plan")
		os.Exit(1)
	}
	if err := (&controller.WaveReconciler{
		Client:                  mgr.GetClient(),
		Scheme:                  mgr.GetScheme(),
		MaxConcurrentReconciles: cfg.MaxConcurrentReconciles.Wave,
		WatchNamespace:          watchNamespace,
		// CR-01 fix (debug #16): Dispatcher must be assigned for the observational
		// roll-up to fire — wave_controller.go:125 gates reconcileObservational on
		// r.Dispatcher != nil. Without this the Wave never populates Status.Phase /
		// Status.TaskRefs (it only sets the "dispatcher not wired" scaffold Ready
		// condition), and the dashboard collapses every task into wave 0. The
		// roll-up is purely observational and never creates Jobs, so wiring the
		// real dispatcher here is safe — it only unblocks the gate.
		Dispatcher: dispatcher,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Wave")
		os.Exit(1)
	}
	if err := (&controller.TaskReconciler{
		StageTaskDispatchEnabled: stageDispatchEnabled,
		StageWorkspaceRoot:       "/workspaces",
		Client:                   mgr.GetClient(),
		Scheme:                   mgr.GetScheme(),
		MaxConcurrentReconciles:  cfg.MaxConcurrentReconciles.Task,
		ExecutorPool:             executorPool,
		WatchNamespace:           watchNamespace,
		// SharedPVCName reads the same sharedPVCName source as ProjectReconciler
		// so the executor dispatch Job mounts the PVC the rest of the controller
		// writes to (mirrors ImportReconciler's WR-03 wiring).
		SharedPVCName: sharedPVCName,
		// Phase 04.1 P3.2 — dispatch-tier deps consolidated into a carrier struct.
		// Mirrors HelmProviderDefaults precedent on Milestone/Phase/Plan reconcilers.
		Deps: controller.TaskReconcilerDeps{
			EndpointAdmission: endpointAdmission,
			CompletionReader:  mgr.GetAPIReader(),
			Dispatcher:        dispatcher,
			Budget:            budgetStore,
			Defaults:          defaults,
			SigningKey:        signingKey,
			CredproxyImage:    credproxyImage,
			// Phase 51 the Task loop: the read-only tide-langgraph-verifier image
			// dispatchVerifier creates the independent gate-command evaluator Job with.
			VerifierImage:        verifierImage,
			EnvReader:            envReader,
			HelmProviderDefaults: helmProviderDefaults,
			// Phase 14 D-05: reservation store + per-dispatch estimate for pre-charge.
			Reservations:         reservationStore,
			ReserveEstimateCents: budgetReservePerDispatchCents,
			// Phase 14 D-02: pricing overrides forwarded opaquely to executor Jobs.
			PricingOverridesJSON: pricingOverridesJSON,
			// Phase 44 MSG-01/TRACE-03/D-06: trace-only reporter spawn deps —
			// mirrors plannerDeps' ReporterImage/OTLPEndpoint above.
			ReporterImage:     reporterImage,
			MemoryIngestImage: os.Getenv("TIDE_MEMORY_INGEST_IMAGE"),
			OTLPEndpoint:      otlpEndpoint,
			OTLPHeadersSecret: otlpHeadersSecret,
			// Phase 53 CFG-01/D-04: chart-supplied verify-tier defaults, mirroring
			// the VerifierImage dual-wiring onto plannerDeps above.
			VerifyDefaults: verifyDefaults,
			// Phase 53-10 OBS-04: the SAME tidePushImage local plannerDeps
			// receives above, so the Task verdict-final findings-push trigger
			// (maybeTriggerTaskFindingsPush) reuses the identical push image —
			// no second image source.
			TidePushImage: tidePushImage,
			// Phase 54 WR-01: the SAME shared recorder plannerDeps receives
			// above, powering vendorGateCheck's Warning event at the Task
			// executor and Task verifier dispatch gates.
			Recorder: dispatchRecorder,
			// Phase 56 FAN-02: the SAME FanoutDefaults instance plannerDeps
			// receives above — one resolved-rails source, no drift between
			// the planner and executor dispatch tiers.
			FanoutDefaults: fanoutDefaults,
			// Phase 57 MIG-01: the SAME egressProxyEndpoint value plannerDeps
			// receives above — one config chokepoint, mirrors the VerifierImage
			// dual-wiring precedent.
			EgressProxyEndpoint: egressProxyEndpoint,
			// Phase 61 D-13: the SAME tournamentLevelDefaults map plannerDeps
			// receives above — unlike GenerateFilterDefaults (no
			// TaskReconcilerDeps twin), a tournament round's K is never
			// carried on the CRD (61-CONTEXT D-02), so the TaskReconciler
			// itself (ensureTidepoolGroupReservation's reservation formula,
			// dispatchTournamentReduce/dispatchTournamentPanel's panel-seat
			// resolution) must resolve K from this map too — one config
			// chokepoint, two dispatch tiers.
			TournamentDefaults: tournamentLevelDefaults,
		},
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Task")
		os.Exit(1)
	}
	// Phase 28 IMPORT-01: ImportReconciler drives the one-shot UID-rewrite import
	// state machine for Projects carrying spec.importSource. No pool, dispatcher, or
	// signing key — the import Job reads the PVC directly via the tide-import binary.
	// SharedPVCName reads the same sharedPVCName source as ProjectReconciler.PVCName
	// so the import Job mounts the PVC the rest of the controller writes to (WR-03).
	if err := (&controller.ImportReconciler{
		Client:                  mgr.GetClient(),
		Scheme:                  mgr.GetScheme(),
		MaxConcurrentReconciles: cfg.MaxConcurrentReconciles.Project, // reuse Project concurrency
		WatchNamespace:          watchNamespace,
		ImportImage:             importImage,
		SharedPVCName:           sharedPVCName,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Import")
		os.Exit(1)
	}

	// Phase 62 OVR-01: CullReconciler is the project-scoped owner of the
	// cull cascade. Mirrors the WaveReconciler/SystemCandidateReconciler
	// block's exact idiom above (Client/Scheme/WatchNamespace/
	// MaxConcurrentReconciles + SetupWithManager + os.Exit(1) on error). No
	// new config knob is introduced — reuses the Wave concurrency default
	// (a pure status-cascade reconciler with no dispatch, like Wave/
	// SystemCandidate).
	if err := (&controller.CullReconciler{
		Client:                  mgr.GetClient(),
		Scheme:                  mgr.GetScheme(),
		MaxConcurrentReconciles: cfg.MaxConcurrentReconciles.Wave,
		WatchNamespace:          watchNamespace,
		// Phase 62 OVR-03: the SAME production ReservationStore
		// TaskReconciler receives below — one ledger, no second store (D-10).
		ReservationStore: reservationStore,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Cull")
		os.Exit(1)
	}

	// Phase 55 SYS-01/SYS-04: System loop (CandidateReconciler +
	// ExperimentReconciler) registration. Mirrors the WaveReconciler block's
	// exact idiom above (Client/Scheme/WatchNamespace/MaxConcurrentReconciles
	// + SetupWithManager + os.Exit(1) on error). No new config knob is
	// introduced — CandidateReconciler reuses the Wave concurrency default
	// (a pure identity/status reconciler with no dispatch, like Wave);
	// ExperimentReconciler is deliberately SERIAL (MaxConcurrentReconciles
	// 1): the System loop's stated model is exactly one evaluator dispatch
	// in flight namespace-wide, and both its in-flight gate (a cached-
	// informer List) and its eval-budget headroom check (TotalReserved read
	// before Reserve) are check-then-act — N concurrent reconciles of
	// different Pending experiments could each observe zero in-flight and
	// collectively overshoot EvalCapCents by (N-1) estimates. Serializing
	// the reconciler collapses both races to informer-lag only; there is no
	// throughput argument for more (one experiment at a time is the model).
	if err := (&systemloop.CandidateReconciler{
		Client:                  mgr.GetClient(),
		Scheme:                  mgr.GetScheme(),
		MaxConcurrentReconciles: cfg.MaxConcurrentReconciles.Wave,
		WatchNamespace:          watchNamespace,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "SystemCandidate")
		os.Exit(1)
	}
	if err := (&systemloop.ExperimentReconciler{
		Client: mgr.GetClient(),
		Scheme: mgr.GetScheme(),
		// Serial by design — see the block comment above (WR-05).
		MaxConcurrentReconciles: 1,
		WatchNamespace:          watchNamespace,
		Deps: systemloop.ExperimentDeps{
			EndpointAdmission: endpointAdmission,
			// SYS-04: the SECOND, wholly independent ReservationStore
			// constructed above — never reservationStore (T-55-21).
			EvalReservations: evalReservations,
			// Same sources plannerDeps.ReserveEstimateCents/VerifierImage/
			// CredproxyImage/SigningKey receive above — one config source,
			// two consumers.
			ReserveEstimateCents: budgetReservePerDispatchCents,
			VerifierImage:        verifierImage,
			CredproxyImage:       credproxyImage,
			SigningKey:           signingKey,
			// ResolveProvider closes over the one config chokepoint
			// (internal/controller.ResolveProvider) plus the same Helm
			// provider defaults every other reconciler resolves against, so
			// internal/systemloop never imports internal/controller
			// (RESEARCH.md Pitfall 2).
			ResolveProvider: func(project *tidev1alpha3.Project, level string) pkgdispatch.ProviderSpec {
				return controller.ResolveProvider(project, level, helmProviderDefaults)
			},
			// VerifierOut reuses the same envReader every other verifier
			// dispatch path reads its EnvelopeOut through — envReader already
			// implements systemloop.VerifierOutReader's ReadVerifierOut.
			VerifierOut: envReader,
			// Phase 57 MIG-01: the SAME egressProxyEndpoint value plannerDeps/
			// TaskReconcilerDeps receive above — one config chokepoint, no
			// dual-wiring miss (T-57-10-05).
			EgressProxyEndpoint: egressProxyEndpoint,
		},
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "SystemExperiment")
		os.Exit(1)
	}

	// 8. Register both webhooks (CRD-04, CRD-05).
	// defaultFileTouchMode drives cluster-level file-touch validation (Plan 11 / D-E3).
	// The Helm-chart default is "warn" (safe for fresh installs); operators opt in to
	// "strict" via --set planAdmission.fileTouchMode=strict which is passed through
	// the controller Deployment args to this --default-file-touch-mode flag.
	// Plan webhook serves v1alpha3 (Phase 40 crank, plan 40-03).
	if err := webhookv1alpha3.SetupPlanWebhookWithManager(mgr, defaultFileTouchMode); err != nil {
		setupLog.Error(err, "unable to create webhook", "kind", "Plan")
		os.Exit(1)
	}
	// Wave webhook re-registered for v1alpha3 (D-B1 re-registration).
	if err := webhookv1alpha3.SetupWaveWebhookWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create webhook", "kind", "Wave")
		os.Exit(1)
	}
	if err := webhookv1alpha3.SetupProjectWebhookWithManager(mgr, stageAdmissionNamespace); err != nil {
		setupLog.Error(err, "unable to create webhook", "kind", "Project")
		os.Exit(1)
	}

	if err := webhookv1alpha3.SetupStageWebhookWithManager(mgr, stageAdmissionNamespace); err != nil {
		setupLog.Error(err, "unable to create webhook", "kind", "Stage")
		os.Exit(1)
	}

	if err := webhookv1alpha3.SetupTaskWebhookWithManager(mgr, stageAdmissionNamespace); err != nil {
		setupLog.Error(err, "unable to create webhook", "kind", "Task")
		os.Exit(1)
	}

	if err := (&controller.StageReconciler{
		StageAdmissionEnabled:   stageAdmissionEnabled,
		PlannerDispatchEnabled:  stageDispatchEnabled,
		OutcomeDispatchEnabled:  stageDispatchEnabled,
		Deps:                    plannerDeps,
		APIReader:               mgr.GetAPIReader(),
		WorkspaceRoot:           "/workspaces",
		SharedPVCName:           sharedPVCName,
		Client:                  mgr.GetClient(),
		Scheme:                  mgr.GetScheme(),
		MaxConcurrentReconciles: cfg.MaxConcurrentReconciles.Stage,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "failed to create controller", "controller", "stage")
		os.Exit(1)
	}
	// +kubebuilder:scaffold:builder

	// 9. Register Phase 2 budget.PreCharge as a Manager Runnable (D-D1 / Pitfall C).
	//    Runs after Manager.Start completes leader-election + cache sync so the
	//    informer cache is warm when PreCharge calls client.List (plan comment: "uncached
	//    client" note in precharge.go is addressed by calling via the manager's Runnable
	//    path — the cache-backed client is warm by this point). Best-effort: errors are
	//    logged but non-fatal per Pitfall C (timestamps are not persisted per-Job, so
	//    a slight count over/under is accepted for v1).
	if err := mgr.Add(ctrlmgr.RunnableFunc(func(ctx context.Context) error {
		if err := budget.PreCharge(ctx, mgr.GetClient(), budgetStore, defaults, 60*time.Second); err != nil {
			setupLog.Error(err, "budget pre-charge failed (non-fatal, Pitfall C)")
		}
		return nil
	})); err != nil {
		setupLog.Error(err, "unable to register budget pre-charge runnable")
		os.Exit(1)
	}

	// Recovery starts alongside leader-elected controllers. The shared store
	// closes every production reconcile and Job admission until the uncached
	// snapshot is published. A read failure stops startup; it is not an empty
	// reservation set. Legacy receipt TTLs are removed before publication.
	if err := mgr.Add(ctrlmgr.RunnableFunc(func(ctx context.Context) error {
		reader := managerRecoveryReader(mgr.GetAPIReader(), watchNamespace)
		if err := budget.RecoverRetainedReservations(ctx, mgr.GetClient(), reader, reservationStore); err != nil {
			return fmt.Errorf("reservation recovery failed: %w", err)
		}
		setupLog.Info("reservation store rederived from in-flight jobs",
			"totalReservedCents", reservationStore.TotalReserved())
		return nil
	})); err != nil {
		setupLog.Error(err, "unable to register reservation rederive runnable")
		os.Exit(1)
	}

	// Stuck-state gauges. Every other metric is a counter or histogram, which
	// can only say how many times something happened; the states that page
	// someone are levels ("N objects are stuck right now"). Refreshed from a
	// List rather than incremented at each condition site, so it cannot drift
	// on an interrupted reconcile or reset to zero on restart.
	if err := mgr.Add(&controller.StuckGaugeRefresher{Client: mgr.GetClient()}); err != nil {
		setupLog.Error(err, "unable to register stuck-gauge refresher")
		os.Exit(1)
	}

	setupLog.Info("starting manager")
	if err := mgr.Start(signalCtx); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}
}

// managerGracefulShutdownTimeout is how long a stopping manager waits for its
// reconciles. It exceeds a dispatch commit unit's worst case after the
// shutdown cancels it (two requests of stage.DispatchCommitGrace), so a
// recorded dispatch start still gets its Job, and stays below the Deployment's
// terminationGracePeriodSeconds (10), so the drain ends before the kubelet
// kills the process.
const managerGracefulShutdownTimeout = 8 * time.Second

// managerShutdownOptions sets how a stopping manager hands over. It drains
// reconciles for managerGracefulShutdownTimeout and keeps renewing leadership
// until they stop. It never releases leadership on cancel: a drain that times
// out would then hand leadership over while a reconcile still writes, so a
// replacement waits for the lease to expire instead. Startup recovery cannot
// settle an attempt the old manager is still committing either way: it needs
// the Project admission Lease the commit holds (stage.DispatchCommitGrace).
func managerShutdownOptions(o ctrl.Options) ctrl.Options {
	o.GracefulShutdownTimeout = new(managerGracefulShutdownTimeout)
	o.LeaderElectionReleaseOnCancel = false
	return o
}

// managerCacheOptions honors --watch-namespace at the CACHE, which is what
// charts/tide/values.yaml has documented since Phase 1 ("wires it through to
// the Manager's cache.ByObject namespace filter") but the manager never did:
// the value reached only the reconciler predicates, so a per-namespace install
// still ran full-cluster informers over Secrets, Pods and Jobs — paying
// cluster-wide memory and watch load, and needing cluster-wide reads, for a
// scoping the operator believed they had bought.
//
// Empty means all namespaces (the documented cluster-scoped posture, AUTH-02).
// The predicates stay in place as defense in depth.
func managerCacheOptions(watchNamespace string) cache.Options {
	if watchNamespace == "" {
		return cache.Options{}
	}
	return cache.Options{DefaultNamespaces: map[string]cache.Config{watchNamespace: {}}}
}

// managerMetricsOptions serves metrics over TLS, which is how the chart has
// always scraped them: the ServiceMonitor uses scheme https on port 8443 with
// insecureSkipVerify against a self-signed cert, and docs/observability.md
// documents `curl -k https://…:8443/metrics`. controller-runtime defaults
// SecureServing to false, so the binary answered plaintext and every scrape
// failed with "server gave HTTP response to HTTPS client" — silently, which
// also hid every other failure mode from the operator.
//
// No FilterProvider: the ServiceMonitor presents no bearer token, so enabling
// authn/authz here would break scraping rather than secure it. Closing the
// unauthenticated-metrics gap needs a matching chart change and is recorded as
// a separate finding instead of half-done here.
func managerMetricsOptions(addr string) metricsserver.Options {
	return metricsserver.Options{BindAddress: addr, SecureServing: true}
}

// cacheSyncHealthz gates readiness on informer cache sync, mirroring
// cmd/dashboard/main.go. readyz was healthz.Ping, so the manager reported
// Ready before its caches synced and before the webhook server loaded certs —
// and with failurePolicy: Fail on all three webhooks at replicas: 1, every
// Project/Plan/Wave write cluster-wide was rejected during that window,
// including the manager's own child-CR creates. healthz stays Ping so the
// kubelet can still tell "starting" from "deadlocked".
func cacheSyncHealthz(mgr ctrl.Manager) healthz.Checker {
	return func(_ *http.Request) error {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if !mgr.GetCache().WaitForCacheSync(ctx) {
			return errors.New("informer cache not yet synced")
		}
		return nil
	}
}
