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

package podjob

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// Note: JobKind type + JobKindExecutor/JobKindPlanner constants are defined in
// caps.go (Phase 04.1 P1.3) alongside DefaultCaps. This file consumes them.

// Container and volume name constants exported so Plan 09 (TaskReconciler) and
// Plan 13 (integration tests) can reference them by name rather than by string literal.
const (
	// ContainerNameEnvelopeWriter is the name of the init container that writes
	// EnvelopeIn JSON to the per-Project PVC slice before the subagent starts.
	ContainerNameEnvelopeWriter = "envelope-writer"

	envelopeInBase64Env = "ENVELOPE_IN_B64"

	// ContainerNameCredproxy is the name of the K8s 1.33 native-sidecar init
	// container that runs the HTTPS credential proxy (Plan 05). Its RestartPolicy
	// is Always — this is the marker that makes it a native sidecar.
	ContainerNameCredproxy = "tide-credproxy"

	// credproxyReadyAddrEnv names the loopback listener a Stage worker waits
	// for before model construction; its presence replaces the sidecar's
	// kubelet startup gate (see stageTransport).
	credproxyReadyAddrEnv = "TIDE_CREDPROXY_ADDR"

	// ContainerNameSubagent is the name of the main subagent container.
	ContainerNameSubagent = "subagent"

	// VolumeProjectWorkspace is the volume name for the shared PVC mount.
	// The PVC "tide-projects" is chart-provisioned; per-Project isolation is
	// via subPath: {project-uid}/workspace (Blocker #2/#3 architecture).
	VolumeProjectWorkspace = "project-workspace"

	// VolumeCertShared is the emptyDir volume shared between the credproxy
	// sidecar and the subagent container for the self-signed TLS certificate
	// minted by the sidecar at pod startup (D-C2).
	VolumeCertShared = "cert-shared"

	// VolumeVerifierScratch is the emptyDir volume mounted at /scratch on the
	// subagent container when BuildOptions.ReadOnly is true (Phase 48 D-08).
	// Read-write, for incidental writes the verifier makes while /workspace
	// is mounted ReadOnly.
	VolumeVerifierScratch = "verifier-scratch"

	// ServiceAccountSubagent is the name of the ServiceAccount with zero K8s
	// verbs used by subagent pods (D-A4). Plan 12's Helm chart creates the SA.
	ServiceAccountSubagent = "tide-subagent"

	// DefaultWallClockGraceSeconds is added to Task.Spec.Caps.WallClockSeconds
	// when setting Job.spec.activeDeadlineSeconds. This gives the harness's
	// internal SIGTERM a chance to fire and write the EnvelopeOut before K8s
	// kills the pod (per Claude's-Discretion in 02-RESEARCH.md Open Question #3).
	DefaultWallClockGraceSeconds = 60

	// DefaultTTLSecondsAfterFinished is the historical dispatch Job TTL.
	// Deprecated: new dispatch Jobs retain receipts for their source lifetime.
	DefaultTTLSecondsAfterFinished = 600
)

// BuildOptions carries all inputs required to build a Job spec.
// Supports both executor (task) and planner (milestone/phase/plan) Kinds.
// Phase 04.1 P1.2: extended with Kind, ParentObj, Level, and Caps so planner
// Jobs share the full Phase 2 dispatch contract.
type BuildOptions struct {
	// Kind discriminates planner from executor Jobs. Required.
	// JobKindExecutor: task dispatch (Task reconciler).
	// JobKindPlanner: planner dispatch (Milestone/Phase/Plan reconcilers).
	Kind JobKind

	// Task is the Task CRD being dispatched (executor Kind only).
	Task *tidev1alpha3.Task

	// ParentObj is the parent CRD for both Kinds. For JobKindExecutor this is
	// the Task; for JobKindPlanner this is the Milestone, Phase, or Plan.
	// Used for Job name + label derivation (Phase 04.1 P1.2).
	ParentObj metav1.Object

	// Level is the dispatch level string: "project"|"milestone"|"phase"|"plan"|"task".
	// Drives the planner Job name format + level label (Phase 04.1 P1.2). "project"
	// predates this phase (project-level planner dispatch that authors
	// MILESTONE.md) and is documented here rather than left out-of-spec; the D-02
	// subagent.levels rename (internal/controller/dispatch_helpers.go
	// levelOverrideKey) remaps which Levels.<X> override slot each of these five
	// values resolves against — this Level string itself is unchanged by that
	// rename.
	Level string

	// Project is the owning Project (for namespace + ProviderSecretRef).
	Project *tidev1alpha3.Project

	// Attempt is the nth dispatch attempt counter (D-B5).
	Attempt int

	// SignedToken is the HMAC-signed token minted by the controller at Job-create
	// time. Passed to the subagent container as ANTHROPIC_API_KEY and
	// ANTHROPIC_AUTH_TOKEN (D-C1). The proxy validates the token before forwarding.
	SignedToken string

	// EnvelopeInJSON is the marshalled EnvelopeIn that the envelope-writer init
	// container will write to /workspace/envelopes/{parentUID}/in.json.
	EnvelopeInJSON []byte

	// SubagentImage is the image ref for the subagent container (Plan 04 stub for
	// Phase 2; Plan 12's Helm values bind it to the production image in Phase 3+).
	SubagentImage string

	// CredproxyImage is the image ref for the tide-credproxy sidecar (Plan 05).
	CredproxyImage string

	// SecretUID is the K8s UID of the Project's providerSecretRef Secret.
	// Stamped as label tideproject.k8s/provider-secret-uid so Plan 07's PreCharge
	// can find active Jobs at Manager restart.
	SecretUID string

	// PVCName is the name of the shared PVC ("tide-projects" — chart-provisioned).
	// Single PVC for all Projects; per-Project isolation via subPath (Blocker #2/#3).
	PVCName string

	// ProjectUID is the UID of the owning Project. Used as the subPath prefix:
	// {project-uid}/workspace. Kubelet enforces subPath isolation across Projects.
	ProjectUID string

	// Caps applied via DefaultCaps (Phase 04.1 P1.3 — single source of truth
	// for the wall-clock floor; both executor and planner Kinds route through
	// the same helper, preventing token-validity vs Job-deadline drift).
	// nil → DefaultCaps applies the Kind-appropriate floor automatically.
	Caps *tidev1alpha3.Caps

	// PricingOverridesJSON is the D-02 transport: raw validated JSON forwarded
	// opaquely to the subagent container as TIDE_PRICING_OVERRIDES_JSON. The
	// manager does not interpret prices — it passes the validated string through.
	// Non-empty → env var stamped on the container. Empty → env var absent.
	// Populated at the controller call site in Plan 14-05 (not in this plan).
	PricingOverridesJSON string

	// TraceParent is the W3C traceparent string for this level's own subagent
	// dispatch Job, sourced from the IMMEDIATE PARENT's persisted span ID
	// (Phase 43 PROP-01). Empty when there is genuinely no parent span yet
	// available (Project's own dispatch is the sole such case — FormatTraceparent
	// already returns "" for a zero/invalid parent, so no special-case branch
	// is needed at the call site).
	TraceParent string

	// EstimatedCostCents is the D-05 pre-charge estimate in cents. Stamped as
	// label tideproject.k8s/estimated-cost on executor Jobs so that
	// budget.RederiveReservations can restore the in-process ReservationStore
	// after a manager restart (same restart-rederivation pattern as
	// tideproject.k8s/provider-secret-uid for rate-limiter buckets). Omitted
	// when 0 (pre-Phase-14-compatible; RederiveReservations treats absence as
	// 0 reserved — Pitfall 5). Only stamped on JobKindExecutor (executor
	// sessions are the run-1 overshoot source; planner Jobs are gated via
	// the BudgetBlocked condition).
	EstimatedCostCents int64

	// AgentName / AgentEmail are the committer/author identity the in-Job git
	// commit sites stamp on every commit (SIGN-01 / D-03). The controller stamps
	// RESOLVED values here (Project spec → chart value → compiled default) via
	// resolveAgentIdentity — the values are never empty (the compiled default
	// backstops), so injection into the subagent env is UNCONDITIONAL, unlike the
	// operator-gated PricingOverridesJSON transport above.
	AgentName  string
	AgentEmail string

	// ReadOnly marks this dispatch as a read-only verifier variant (Phase 48
	// D-08). When true: the /workspace mount is ReadOnly, a separate
	// verifier-scratch emptyDir is added at /scratch for incidental writes,
	// and ReadOnlyRootFilesystem flips true on the subagent container.
	// Git-write/push credentials are NEVER added to a Job built by
	// BuildJobSpec regardless of this flag — they are already isolated to the
	// separate tide-push Job (push_helpers.go), so no additional omission
	// logic is needed here; TestBuildJobSpec_Verifier_NoGitCredsInAnyContainer
	// pins this as a regression test so a future refactor cannot silently
	// re-introduce them.
	//
	// Resolved (Phase 51 TASK-04): when ReadOnly is true, BuildJobSpec adds a
	// SECOND VolumeMount of the same project-workspace volume, scoped via
	// subPath to envelopes/<uid>/ and read-write, mounted at
	// /workspace/envelopes/<uid> — so out.json can be written even though
	// /workspace itself stays ReadOnly.
	ReadOnly bool

	// GateCommand carries the canonical single gateCommand from the locked
	// VerificationSpec (Phase 51 TASK-04) for the verifier LLM's
	// run_gate_command tool. The FULL authored pass-criteria list the
	// verifier executes out-of-band travels via the envelope
	// (VerifyContext.Commands, written to the PVC by Plan 06), NOT this env
	// var — do not pack a list into it. Non-empty → TIDE_GATE_COMMAND is
	// stamped on the subagent container (mirrors the
	// PricingOverridesJSON/TraceParent conditional-append shape). Empty →
	// env var absent (non-verifier dispatches never carry it).
	GateCommand string

	// WorktreeCheckoutImage is the tide-push image ref used for a SECOND init
	// container on a JobKindVerifier Job, provisioning a read-only, detached
	// worktree checkout for a level that never runs an executor Job
	// (Phase/Milestone/Project — Phase 52 D-07, RESEARCH.md §"The missing
	// worktree"). Empty → no checkout init container: Task-level verifiers
	// inherit the SAME-Task-UID executor's worktree (harness.EnsureWorktree)
	// and never set this. Set together with WorktreeBranch by non-task
	// verifier dispatch sites (52-07 plan-check / 52-08 level-verify); Task
	// dispatch never sets either field.
	WorktreeCheckoutImage string

	// WorktreeBranch is the run branch (project.Status.Git.BranchName) the
	// level-verify worktree-checkout container checks out at its current
	// tip. Empty → no checkout init container (see WorktreeCheckoutImage doc
	// — the two fields are set together or not at all).
	WorktreeBranch string

	// StageTaskCheck selects a private exact-commit integration checkout for
	// native Stage Task verification. The checked builder validates transport
	// only; the controller must retain check intent/accounting before create.
	StageTaskCheck *dispatch.StageTaskCheckContext

	// StageOutcomeCheck selects a separate read-only verification checkpoint
	// for the original Stage owner. Current admission and retained-input authority
	// remain controller obligations before creating and activating the Job.
	StageOutcomeCheck *dispatch.StageOutcomeCheckContext

	// OTLPEndpoint is the manager's own OTEL collector endpoint (D-11,
	// Plan 54-04), forwarded onto the subagent container unchanged so its
	// TracerProvider resolves the SAME collector value the manager's own
	// otelinit reads. Mirrors reporter_jobspec.go's ReporterOptions.OTLPEndpoint
	// exactly, but this is genuinely NEW plumbing for this Job type — the
	// long-running verifier/subagent Job never had OTLP env before this plan
	// (the reporter Job is a separate, short-lived Job type that already had
	// it). Empty → tracing-dark no-op: none of the three OTLP env vars are
	// stamped (otelinit precedent).
	OTLPEndpoint string

	// OTLPHeadersSecret is the per-namespace Secret NAME (never a decoded
	// value) whose OTEL_EXPORTER_OTLP_HEADERS key is mounted via secretKeyRef
	// with Optional:true — a missing mirror degrades to unauthenticated
	// export rather than blocking dispatch. Only consulted when OTLPEndpoint
	// is also non-empty. Mirrors the controller package's reporter_jobspec.go
	// ReporterOTLPHeadersSecretName/ReporterOTLPHeadersSecretKey contract;
	// podjob cannot import that package (dispatch import firewall), so the
	// key name is a local constant (otlpHeadersEnvVarName) naming that
	// contract instead.
	OTLPHeadersSecret string

	// EgressProxyEndpoint is the full proxy URL (scheme + host + port)
	// resolved by the chart for the shared egress-proxy Service (Phase 57
	// MIG-01, plan 57-10). When set, HTTPS_PROXY/HTTP_PROXY/NO_PROXY (both
	// letter cases) are stamped on the subagent container so its subprocess
	// traffic routes through the allowlist the plan 57-09 NetworkPolicy
	// requires. Empty means no proxy env is emitted at all — the PodSpec
	// stays byte-identical to pre-egress behavior (mirrors every other
	// "empty = off" chokepoint in this struct).
	EgressProxyEndpoint string

	// ShadowCandidateUID / ShadowReferenceUID are the shadow-pair floor
	// evaluator's sibling Task UIDs (quick task 260729-lge2). Set ONLY by
	// the systemloop shadow dispatch when it builds the evaluator's
	// JobKindVerifier Job; empty on every other Job. Non-empty →
	// TIDE_SHADOW_CANDIDATE_UID / TIDE_SHADOW_REFERENCE_UID are stamped on
	// the subagent container so the pod-side deterministic pre-step
	// (cmd/tide-langgraph-verifier/verifier/shadow_evidence.py) can read
	// each sibling's out.json from its OWN mounted project PVC — the
	// manager itself no longer reads sibling envelopes cross-namespace.
	// Empty = off, mirrors GateCommand/EgressProxyEndpoint's "empty = off"
	// doc voice.
	ShadowCandidateUID string
	ShadowReferenceUID string

	// FilterCandidateUID is the generate-and-filter dispatch's ONE candidate
	// Task UID (Phase 59 FAN-04) — empty = off, the one candidate this
	// filter-verifier judges blind — no reference leg, unlike shadow-pair.
	// Set ONLY by the generate-filter dispatch when it builds a per-candidate
	// K=1 verifier Job; empty on every other Job. Non-empty ->
	// TIDE_FILTER_CANDIDATE_UID is stamped on the subagent container so the
	// pod-side deterministic pre-step
	// (cmd/tide-langgraph-verifier/verifier/filter_evidence.py) can read that
	// ONE candidate's out.json from its own mounted project PVC. Independent
	// of ShadowCandidateUID/ShadowReferenceUID — setting one does not affect
	// the other.
	FilterCandidateUID string

	// EnvelopeSeatSuffix, when non-empty, is appended to the parentUID
	// used for the /workspace/envelopes/<uid> PVC directory
	// (in.json/out.json/findings.json) — WITHOUT altering the
	// tideproject.k8s/task-uid Job/Pod LABEL or the TIDE_TASK_UID env var
	// credproxy binds its token-subject check against (D-C3); both stay
	// the real parentUID unconditionally regardless of this field.
	//
	// Phase 58 FAN-03: K adversarial-verification judge-panel seats
	// dispatched for the SAME Task share one Task UID. Without this field
	// every seat's envelope-writer init container would write in.json to
	// the IDENTICAL PVC path — whichever seat's pod writes last would
	// silently overwrite every other seat's envelope, and every seat's
	// subagent would then read the SAME (wrong) seat's Lens/vendor/model
	// instead of its own, defeating the whole panel's diversity guarantee.
	// A non-empty suffix (dispatchVerifier's K>1 branch only) gives each
	// seat its own envelope directory: TIDE_ENVELOPE_DIR is stamped onto
	// the envelope-writer's write target, TIDE_ENVELOPE_PATH is stamped
	// onto the subagent's read target (the SAME override already honored
	// by claude-subagent and the tide-langgraph-verifier Python
	// entrypoint — both fall back to the TIDE_TASK_UID-derived default
	// when unset), and the ReadOnly variant's second (RW envelopes/)
	// VolumeMount targets the suffixed directory. Empty (every
	// pre-Phase-58 caller) preserves today's exact
	// /workspace/envelopes/<parentUID> path, byte-identical.
	EnvelopeSeatSuffix string
}

// otlpHeadersEnvVarName is the OTEL_EXPORTER_OTLP_HEADERS env var / secret
// data key name. Mirrors the controller package's reporter_jobspec.go
// ReporterOTLPHeadersSecretKey constant — podjob cannot import that package
// (dispatch import firewall enforced by `make lint`'s verify-dispatch-imports
// target), so the literal is duplicated here rather than shared.
const otlpHeadersEnvVarName = "OTEL_EXPORTER_OTLP_HEADERS"

// BuildJobSpec returns a complete *batchv1.Job for executor or planner dispatch
// at the given attempt number, ready for client.Create. The caller is responsible
// for invoking internal/owner.EnsureOwnerRef on the returned Job AFTER
// BuildJobSpec returns, per the Phase 1 helper-package-usage rule in PATTERNS.md.
//
// Key contracts:
//   - Job name: deterministic per Kind (executor: JobName, planner: PlannerJobName).
//   - backoffLimit: 0 — retries are controller-side via attempt counter (Pitfall 9).
//   - Two init containers: envelope-writer (standard), tide-credproxy (native sidecar).
//     Stage pods drop the envelope-writer; their worker writes in.json itself.
//   - Subagent container receives only the signed token, never the raw provider secret (D-C4).
//   - PVC subPath: {project-uid}/workspace enforces per-Project isolation (Blocker #2/#3).
//
// Phase 04.1 P1.2: opts.Kind discriminates planner from executor Kinds. The
// Kind-invariant PodSpec (envelope-writer + credproxy sidecar + subagent container
// with signed-token env + PVC subPath + 3 SecurityContexts + ActiveDeadline via
// DefaultCaps) is shared; per-Kind divergence is Job name + label set only.
func BuildJobSpec(opts BuildOptions) *batchv1.Job {
	// 1. Compute the active deadline.
	//    Phase 04.1 P1.3 fix: route through DefaultCaps so that nil/zero caps
	//    apply the Kind-appropriate floor (executor=300s, planner=600s) —
	//    matches the controller's token mint validity and prevents the 60s
	//    active deadline + 360s token validity drift documented in audit P1.3.
	//    Phase 04.1 P1.2: use opts.Caps + opts.Kind so planner Kinds apply
	//    the 600s planner floor via the Kind-discriminated DefaultCaps API.
	kind := opts.Kind
	if kind == "" {
		kind = JobKindExecutor // backward compat: pre-P1.2 callers that omit Kind
	}
	var capsInput *tidev1alpha3.Caps
	switch kind {
	case JobKindExecutor:
		if opts.Task != nil {
			capsInput = opts.Task.Spec.Caps
		}
	default:
		capsInput = opts.Caps
	}
	caps := DefaultCaps(capsInput, kind)
	wallClockSeconds := int64(caps.WallClockSeconds)
	activeDeadline := wallClockSeconds + DefaultWallClockGraceSeconds

	// 2. Build labels + Job name — the only per-Kind divergence (Phase 04.1 P1.2).
	//    Shared label: project-uid, attempt, provider-secret-uid.
	//    Kind-specific: role, level, <level>-uid, task-uid (planner) or task-uid (executor).
	//    Planner pods carry BOTH tideproject.k8s/<level>-uid AND tideproject.k8s/task-uid
	//    (set to parentUID) so that PodStatusEnvelopeReader.ReadOut, which queries by
	//    task-uid, finds planner pods without a separate label key per level.
	var jobName string
	var parentUID string
	labels := map[string]string{
		owner.LabelAttempt:                    fmt.Sprintf("%d", opts.Attempt),
		"tideproject.k8s/provider-secret-uid": opts.SecretUID,
	}
	applyDispatchReservationLabels(labels, opts)

	switch kind {
	case JobKindPlanner:
		if opts.ParentObj != nil {
			parentUID = string(opts.ParentObj.GetUID())
		}
		jobName = PlannerJobName(opts.Level, parentUID, opts.Attempt)
		labels["tideproject.k8s/role"] = "planner"
		labels["tideproject.k8s/level"] = opts.Level
		if opts.Level != "" && parentUID != "" {
			labels[fmt.Sprintf("tideproject.k8s/%s-uid", opts.Level)] = parentUID
			// PodStatusEnvelopeReader queries by task-uid; planner pods also carry
			// this label (keyed by parentUID) so the shared reader finds them.
			labels["tideproject.k8s/task-uid"] = parentUID
		}
	case JobKindVerifier:
		// Phase 51 TASK-04/ESC-04, generalized level-generic in Phase 52
		// P02 (RESEARCH Pitfall 1): mirrors case JobKindPlanner's
		// ParentObj-based parentUID resolution so BuildJobSpec builds a
		// verifier Job for ANY level's parent object — a nil opts.Task
		// no longer panics. Own deterministic name + role label so the
		// verifier Job never collides with — and is separately countable
		// from — the executor Job for the same parent/attempt.
		if opts.ParentObj != nil {
			parentUID = string(opts.ParentObj.GetUID())
		}
		jobName = stageTaskTransportPath(opts, VerifierJobName(opts.Level, parentUID, opts.Attempt))
		labels["tideproject.k8s/role"] = "verifier"
		labels["tideproject.k8s/level"] = opts.Level
		// T-52-05 (accept): verifierInFlightCount filters on role+project
		// only, never the task-uid VALUE, so keeping this label key
		// (populated with parentUID for any level) preserves compat; the
		// level label above makes consumers level-aware.
		labels["tideproject.k8s/task-uid"] = parentUID
		if opts.Level != "" && parentUID != "" {
			labels[fmt.Sprintf("tideproject.k8s/%s-uid", opts.Level)] = parentUID
		}
		// D-05: stamp estimated-cost label for restart rederivation via
		// budget.RederiveReservations. The verifier shares the executor's
		// per-task reservation key; without this label a restart while the
		// verifier is in-flight drops the reservation (the terminated executor
		// Job is skipped, and the active verifier Job would be unlabeled).
		if opts.EstimatedCostCents > 0 {
			labels["tideproject.k8s/estimated-cost"] = strconv.FormatInt(opts.EstimatedCostCents, 10)
		}
	default: // JobKindExecutor (and legacy callers with Kind=="")
		if opts.Task != nil {
			parentUID = string(opts.Task.UID)
		}
		jobName = stageTaskTransportPath(opts, JobName(opts.Task.UID, opts.Attempt))
		labels["tideproject.k8s/task-uid"] = string(opts.Task.UID)
		labels["tideproject.k8s/role"] = "executor"
		// D-05: stamp estimated-cost label for restart rederivation via
		// budget.RederiveReservations. Omit when 0 (pre-Phase-14-compatible;
		// absence treated as 0 reserved — Pitfall 5).
		if opts.EstimatedCostCents > 0 {
			labels["tideproject.k8s/estimated-cost"] = strconv.FormatInt(opts.EstimatedCostCents, 10)
		}
	}

	// 2b. Phase 62 Plan 05 (OBS-06 D-62-05d): propagate the dispatching
	// object's tidepool sibling-group identity onto the Job it labels, so
	// internal/controller's retroactive span synthesizers can read
	// tide.tidepool.* straight off completedJob.Labels without a signature
	// change that would otherwise ripple into every one of their five
	// caller files. opts.Task takes priority (the executor/verifier's own
	// dispatch object); opts.ParentObj is the fallback (the generic
	// level-verify path, e.g. a filter-verify dispatch against a tidepool
	// sibling with no opts.Task set). Every other level's object carries
	// none of these three keys, so this is a no-op there — mirrors
	// buildLevelEnrichmentWithLabels' own "absent, never fabricated"
	// discipline.
	applyTidepoolLabels(labels, opts)

	// 3. Compute the PVC subPath for per-Project isolation (Blocker #2/#3).
	// subPath must be a relative path (K8s rejects absolute). When ProjectUID is empty
	// (planner Job created before Project resolves), use parentUID as the path prefix
	// so the path is still relative and unique. In production ProjectUID is always set.
	subPathPrefix := opts.ProjectUID
	if subPathPrefix == "" {
		subPathPrefix = parentUID
	}
	subPath := subPathPrefix + "/workspace"

	// 4. Determine the parent UID to use in the envelope-writer env var.
	//    For executors this is task UID; for planners it is the parent CRD UID.
	//    The env var drives the in.json path inside the PVC slice.
	envelopeUID := parentUID

	// envelopePathUID is the directory-naming UID for the envelope-writer's
	// PVC path (in.json/out.json/findings.json) and, when ReadOnly, the
	// second VolumeMount's MountPath/SubPath. Distinct from envelopeUID
	// (which stays the real parentUID for TIDE_TASK_UID / credproxy token
	// binding, D-C3) only when opts.EnvelopeSeatSuffix is set — see that
	// field's doc comment (Phase 58 FAN-03 K-panel seats). Empty suffix
	// (every pre-Phase-58 caller) is byte-identical to envelopeUID.
	envelopePathUID := stageTaskTransportPath(opts, envelopeUID+opts.EnvelopeSeatSuffix)
	envelopeDir := "/workspace/envelopes/" + envelopePathUID

	// 5. Build envelope-writer init container (standard init — NOT a sidecar).
	// Writes EnvelopeIn JSON to {envelopeDir}/in.json via base64-decode.
	// TIDE_ENVELOPE_DIR carries the (possibly seat-suffixed) target
	// directory; TIDE_TASK_UID stays the real parentUID unconditionally
	// (D-C3 credproxy binding).
	envelopeB64 := base64.StdEncoding.EncodeToString(opts.EnvelopeInJSON)
	envelopeWriter := corev1.Container{
		Name:  ContainerNameEnvelopeWriter,
		Image: "busybox:stable",
		Command: []string{"sh", "-c",
			`mkdir -p "$TIDE_ENVELOPE_DIR" && echo "$ENVELOPE_IN_B64" | base64 -d > "$TIDE_ENVELOPE_DIR/in.json"`,
		},
		Env: []corev1.EnvVar{
			{Name: "TIDE_TASK_UID", Value: envelopeUID},
			{Name: "TIDE_ENVELOPE_DIR", Value: envelopeDir},
			{Name: envelopeInBase64Env, Value: envelopeB64},
		},
		VolumeMounts: []corev1.VolumeMount{
			{
				Name:      VolumeProjectWorkspace,
				MountPath: "/workspace",
				SubPath:   subPath,
			},
		},
		SecurityContext: &corev1.SecurityContext{
			RunAsUser:                new(int64(1000)),
			RunAsGroup:               new(int64(1000)),
			RunAsNonRoot:             new(true),
			AllowPrivilegeEscalation: new(false),
			ReadOnlyRootFilesystem:   new(true),
			Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		},
	}

	// 6. Build tide-credproxy init container with RestartPolicy: Always (K8s 1.33 native sidecar).
	// The sidecar MUST have RestartPolicy Always to mark it as a native sidecar — this is the
	// K8s 1.33 marker that causes the Job to complete when the main container exits, while
	// kubelet terminates the sidecar in reverse spec order (RESEARCH.md Pattern 2).
	//
	// cascade-13: credproxy injection is gated on a provider secret. The proxy's job is to
	// firewall + authenticate real provider calls (D-C1); with no ProviderSecretRef there is
	// no upstream to proxy and credproxy's requireEnv("ANTHROPIC_API_KEY") would crash the pod
	// (Init:CrashLoopBackOff). When absent, we skip credproxy AND the cert-shared volume/mount
	// + the subagent's cert env so the PodSpec stays valid (no mount → missing-volume API error)
	// and coherent (no dangling SSL_CERT_FILE pointing at an empty emptyDir). The $0 stub
	// subagent makes no provider call, so dropping the localhost base-url plumbing is harmless.
	//
	// Phase 63 D-10: credproxy is ALSO enabled when a Project carries no singular
	// ProviderSecretRef but at least one providers[] entry has its own SecretRef —
	// e.g. an Anthropic-only Project migrating a second provider in via its own
	// Secret before ever setting the (now-legacy) singular field.
	credproxyEnabled := opts.Project != nil &&
		(opts.Project.Spec.ProviderSecretRef != "" || anyProviderSecretRef(opts.Project.Spec.Providers))

	credproxy := corev1.Container{
		Name:  ContainerNameCredproxy,
		Image: opts.CredproxyImage,
		// RestartPolicy: Always is the K8s 1.33 native-sidecar marker.
		RestartPolicy: ptr.To(corev1.ContainerRestartPolicyAlways),
		Env: []corev1.EnvVar{
			{Name: "TIDE_TASK_UID", Value: envelopeUID},
			// Phase 04.1 P4.2: inject operator-extended allowlist as JSON array.
			// marshalAllowedRoutes returns "[]" when Providers is empty or has no
			// AllowedRoutes — credproxy treats this as baseline-only mode.
			{Name: "TIDE_ALLOWED_ROUTES", Value: func() string {
				if opts.Project != nil {
					return marshalAllowedRoutes(opts.Project.Spec.Providers)
				}
				return "[]"
			}()},
		},
		EnvFrom: buildCredproxyEnvFrom(opts),
		VolumeMounts: []corev1.VolumeMount{
			{
				Name:      VolumeCertShared,
				MountPath: "/etc/tide/proxy",
			},
		},
		// credproxy binds loopback-only (127.0.0.1:8443, a deliberate security
		// property — T-61-09-01). A TCPSocketAction is dialed by kubelet FROM
		// THE NODE against the Pod IP and can structurally never reach a
		// loopback bind; an ExecAction instead runs via the container
		// runtime's exec mechanism, attaching to the credproxy container's OWN
		// network namespace, so it CAN reach 127.0.0.1.
		ReadinessProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				Exec: &corev1.ExecAction{
					Command: []string{"/usr/local/bin/credproxy", "-check-ready"},
				},
			},
		},
		// StartupProbe is the ACTUAL ordering gate for legacy pods (Stage pods
		// move the gate into the worker; see withCredproxy): per K8s >=1.28 native-sidecar
		// semantics (RestartPolicy: Always above), kubelet waits for THIS probe
		// to succeed before starting subsequent app containers (the subagent).
		// Without it, the subagent's first HTTPS call to the credproxy listener
		// races credproxy's cert-mint + net.Listen()/TLS bind — a lost race
		// produces ECONNREFUSED and a zero-token tool_failure exit (the 61-08
		// D-15 startup race). PeriodSeconds/FailureThreshold give credproxy a
		// ~30s bind budget under constrained-VM CPU contention; timing stays a
		// code constant here, not a chart knob (values.yaml is a FIXED contract
		// — T-61-09-04).
		StartupProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				Exec: &corev1.ExecAction{
					Command: []string{"/usr/local/bin/credproxy", "-check-ready"},
				},
			},
			PeriodSeconds:    1,
			FailureThreshold: 30,
			TimeoutSeconds:   2,
		},
		SecurityContext: &corev1.SecurityContext{
			RunAsUser:                new(int64(1000)),
			RunAsGroup:               new(int64(1000)),
			RunAsNonRoot:             new(true),
			AllowPrivilegeEscalation: new(false),
			ReadOnlyRootFilesystem:   new(true),
			Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		},
	}

	credproxy.Env = append(credproxy.Env, buildCredproxyEgressEnv(opts)...)

	// 7. Build the main subagent container. The subagent receives only the signed token
	// (not the raw provider secret) — D-C4 secret isolation contract.
	subagentEnv := []corev1.EnvVar{
		{Name: "TIDE_TASK_UID", Value: envelopeUID},
		// D-C1: signed token replaces the real API key in the subagent process.
		// INVARIANT (Phase 63 code review IN-05): these token env fallbacks
		// exist for ANTHROPIC ONLY — no OPENAI_API_KEY is set here,
		// deliberately. The OpenAI path hard-depends on a non-empty envelope
		// signedToken (env.raw["signedToken"] in the LangGraph image — the
		// plan-63-10 token-ordering fix). This asymmetry is load-bearing: an
		// empty-token dispatch path keeps working for anthropic (these vars
		// mask it) but breaks ONLY OpenAI, invisibly, so never reintroduce
		// one — and never "fix" the asymmetry by adding an OPENAI_API_KEY
		// fallback that would paper over a broken signedToken instead.
		{Name: "ANTHROPIC_API_KEY", Value: opts.SignedToken},
		{Name: "ANTHROPIC_AUTH_TOKEN", Value: opts.SignedToken},
		// SIGN-01 / D-03: stamp the resolved agent identity so the in-Job harness
		// commit reads it via pkggit.AgentIdentity(). Unconditional — the controller
		// resolves a non-empty value (compiled default backstops); planner Kinds
		// carry it too (harmless, uniform injection beats kind-discrimination).
		{Name: pkggit.EnvAgentName, Value: opts.AgentName},
		{Name: pkggit.EnvAgentEmail, Value: opts.AgentEmail},
	}
	subagentMounts := []corev1.VolumeMount{
		{
			Name:      VolumeProjectWorkspace,
			MountPath: "/workspace",
			SubPath:   subPath,
			ReadOnly:  opts.ReadOnly, // Phase 48 D-08: verifier variant mounts /workspace read-only
		},
	}
	if opts.ReadOnly {
		// Phase 48 D-08: separate read-write scratch volume for incidental
		// writes since /workspace is now ReadOnly for this variant.
		subagentMounts = append(subagentMounts, corev1.VolumeMount{
			Name:      VolumeVerifierScratch,
			MountPath: "/scratch",
		})
		// Phase 51 TASK-04 (resolves the former :199-204 forward-note): a
		// SECOND VolumeMount of the SAME project-workspace volume, scoped via
		// subPath to envelopes/<uid>/ under the existing per-Project subPath
		// and mounted read-write at the matching nested path — out.json
		// cannot be written through the ReadOnly /workspace mount above, but
		// a narrower, independently-mounted subPath can. This does NOT widen
		// the RO worktree contract: only the envelopes/<uid>/ subtree is
		// writable, matching where the manager already reads
		// out.json from (doc.go's /workspaces/{project-uid}/workspace/
		// envelopes/{task-uid}/out.json). Uses envelopePathUID (not
		// envelopeUID) so a Phase 58 FAN-03 K-panel seat's mount targets its
		// OWN suffixed directory — byte-identical to envelopeUID when
		// EnvelopeSeatSuffix is empty.
		subagentMounts = append(subagentMounts, corev1.VolumeMount{
			Name:      VolumeProjectWorkspace,
			MountPath: envelopeDir,
			SubPath:   subPath + "/envelopes/" + envelopePathUID,
		})
		// WR-02 fix: /scratch is the SOLE writable path under
		// ReadOnlyRootFilesystem — redirect TMPDIR/HOME there so
		// httpx/anthropic/langchain (which routinely write to /tmp and
		// $HOME/.cache for token caches, tmpfiles, etc.) don't hit EROFS at
		// runtime once Phase 51 dispatches this variant.
		subagentEnv = append(subagentEnv,
			corev1.EnvVar{Name: "TMPDIR", Value: "/scratch"},
			corev1.EnvVar{Name: "HOME", Value: "/scratch"},
		)
	}
	// D-02: stamp TIDE_PRICING_OVERRIDES_JSON only when the operator has configured
	// pricing overrides. Prices are public list rates (T-14-03: accept, not secret);
	// the env var is absent when not configured to keep the PodSpec clean.
	if opts.PricingOverridesJSON != "" {
		subagentEnv = append(subagentEnv, corev1.EnvVar{
			Name:  "TIDE_PRICING_OVERRIDES_JSON",
			Value: opts.PricingOverridesJSON,
		})
	}
	// Phase 51 TASK-04: stamp TIDE_GATE_COMMAND only when the caller has set
	// the canonical single gateCommand (verifier dispatches; Plan 06 sets
	// this from the locked VerificationSpec). Absent on non-verify dispatches.
	if opts.GateCommand != "" {
		subagentEnv = append(subagentEnv, corev1.EnvVar{
			Name:  "TIDE_GATE_COMMAND",
			Value: opts.GateCommand,
		})
	}
	// Phase 43 PROP-01: stamp TRACEPARENT only when the immediate parent's span ID
	// is available. Empty when there is genuinely no parent span (Project's own
	// dispatch is the sole such case). TRACEPARENT is the standard OTel
	// autoinstrumentation env var — the runtime-neutral contract per PROJECT.md.
	if opts.TraceParent != "" {
		subagentEnv = append(subagentEnv, corev1.EnvVar{
			Name:  "TRACEPARENT",
			Value: opts.TraceParent,
		})
	}
	// Quick task 260729-lge2: stamp TIDE_SHADOW_CANDIDATE_UID/
	// TIDE_SHADOW_REFERENCE_UID only when the systemloop shadow dispatch has
	// set the sibling UIDs. Absent on every non-shadow dispatch (empty = off,
	// mirrors GateCommand/TraceParent above). Extracted to its own function
	// (mirrors buildOTLPEnv below) to keep BuildJobSpec under gocyclo's limit.
	subagentEnv = append(subagentEnv, buildShadowEnv(opts)...)
	// Phase 59 FAN-04: stamp TIDE_FILTER_CANDIDATE_UID only when a
	// generate-and-filter dispatch has set the one candidate UID. Absent on
	// every non-filter dispatch (empty = off, mirrors buildShadowEnv above).
	subagentEnv = append(subagentEnv, buildFilterEnv(opts)...)
	// D-11 (Plan 54-04): stamp OTLP env only when the manager has an OTLP
	// endpoint configured. Extracted to its own function (mirrors
	// buildWorktreeCheckoutContainer's extraction below) to keep this
	// function's own cyclomatic complexity down (gocyclo).
	subagentEnv = append(subagentEnv, buildOTLPEnv(opts)...)
	// Phase 58 FAN-03: point the subagent's envelope READ at its own
	// seat's PVC directory when EnvelopeSeatSuffix is set. Extracted to
	// its own function (mirrors buildOTLPEnv/buildShadowEnv above) to keep
	// this function's own cyclomatic complexity down (gocyclo).
	subagentEnv = append(subagentEnv, buildEnvelopeSeatEnv(opts, envelopeDir)...)
	subagentEnv = append(subagentEnv, buildStageWorktreeEnv(opts, kind, envelopePathUID)...)
	subagentEnv = append(subagentEnv, buildStageTaskCheckJobEnv(opts)...)
	// cascade-13: only wire the localhost-credproxy plumbing (base-url + cert trust + cert
	// mount) when credproxy is actually injected. Without it, SSL_CERT_FILE would point at an
	// empty emptyDir and the cert mount would reference a removed volume (hard API error).
	if credproxyEnabled {
		subagentEnv = append(subagentEnv,
			// D-C1 / Phase 63 D-09: subagent points to the localhost credproxy —
			// never reaches a provider directly. Both base-URL vars are set
			// unconditionally and symmetrically: each provider SDK reads only its
			// own env var, so setting both is inert for the unused provider, and
			// gating on the resolved vendor would force a new Vendor field through
			// BuildOptions purely for env selection (63-RESEARCH §Anti-Patterns).
			// The /anthropic suffix is the forward-looking symmetric form of the
			// route credproxy's own back-compat leg (lookupRoute) still resolves
			// unprefixed — a pod built from an older image, or a Project pinned to
			// an older manager, keeps working unmodified against that leg.
			//
			// OPENAI_BASE_URL carries a trailing /v1 (plan 63-10 Task 1, live
			// finding): unlike the Anthropic Python SDK, whose resource paths
			// already embed "/v1/messages" in full, the OpenAI SDK's resource
			// paths are bare ("/chat/completions") and expect /v1 to already be
			// part of base_url (its own un-overridden default is
			// "https://api.openai.com/v1" — see openai/openai-python
			// _client.py). Without this suffix, a real request lands on
			// credproxy as "/openai/chat/completions", which credproxy's
			// hardcoded allowlist ("/v1/chat/completions") correctly refuses
			// with 403 "forbidden: route not allowed" (confirmed live via
			// hack/scripts/spike-openai-tls.sh before this fix landed) — never
			// reaching OpenAI at all. This is an OpenAI-SDK-specific base_url
			// convention, not a credproxy allowlist gap; the allowlist stays
			// "/v1/..."-prefixed to match the real upstream API shape.
			corev1.EnvVar{Name: "ANTHROPIC_BASE_URL", Value: "https://127.0.0.1:8443/anthropic"},
			corev1.EnvVar{Name: "OPENAI_BASE_URL", Value: "https://127.0.0.1:8443/openai/v1"},
			// Trust the sidecar's self-signed cert for both Node.js and Go runtimes.
			corev1.EnvVar{Name: "SSL_CERT_FILE", Value: "/etc/tide/proxy/ca.crt"},
			corev1.EnvVar{Name: "NODE_EXTRA_CA_CERTS", Value: "/etc/tide/proxy/ca.crt"},
		)
		subagentEnv = append(subagentEnv, buildCredproxyReadyEnv(opts, kind)...)
		subagentMounts = append(subagentMounts, corev1.VolumeMount{
			Name:      VolumeCertShared,
			MountPath: "/etc/tide/proxy",
			ReadOnly:  true,
		})
	}
	// Phase 57 MIG-01 (plan 57-10): route subprocess-issued HTTP/HTTPS traffic
	// through the shared egress proxy the plan 57-09 NetworkPolicy requires.
	// Extracted to its own function (mirrors buildOTLPEnv/
	// buildWorktreeCheckoutContainer's identical extraction rationale) to
	// keep this function's own cyclomatic complexity down (gocyclo).
	subagentEnv = append(subagentEnv, buildEgressProxyEnv(opts)...)
	initContainers, envelopeEnv := envelopeTransport(envelopeWriter, stageTransport(opts, kind))
	subagentEnv = append(subagentEnv, envelopeEnv...)
	subagent := corev1.Container{
		Name:         ContainerNameSubagent,
		Image:        opts.SubagentImage,
		WorkingDir:   "/workspace",
		Env:          subagentEnv,
		VolumeMounts: subagentMounts,
		// D-A4: subagent has zero K8s verbs — no EnvFrom from K8s Secrets.
		// D-C4: raw API key is NOT in subagent's env or EnvFrom.
		SecurityContext: &corev1.SecurityContext{
			RunAsUser:                new(int64(1000)),
			RunAsGroup:               new(int64(1000)),
			RunAsNonRoot:             new(true),
			AllowPrivilegeEscalation: new(false),
			// ReadOnlyRootFilesystem is false by default — the subagent writes to
			// /workspace. Phase 48 D-08: true for the ReadOnly verifier variant,
			// which writes incidental output to /scratch instead.
			ReadOnlyRootFilesystem: new(opts.ReadOnly),
			Capabilities:           &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		},
	}

	// 8. Compose the PodSpec.
	// cascade-13: credproxy (native sidecar) and the cert-shared emptyDir it produces are
	// included together or skipped together. credproxy is the sole producer of the cert
	// volume; gating both keeps the PodSpec valid (no mount references a removed volume).
	//
	// Phase 52 D-07: the level-verify worktree-checkout init container is
	// composed ONLY for JobKindVerifier dispatches whose caller has set BOTH
	// WorktreeCheckoutImage and WorktreeBranch — see
	// buildWorktreeCheckoutContainer's doc comment for the full rationale
	// (extracted to its own function to keep BuildJobSpec's own cyclomatic
	// complexity down; gocyclo).
	if wc, ok := buildWorktreeCheckoutContainer(opts, kind, parentUID, subPath); ok {
		initContainers = append(initContainers, wc)
	}
	volumes := []corev1.Volume{
		{
			Name: VolumeProjectWorkspace,
			VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
					ClaimName: opts.PVCName,
				},
			},
		},
	}
	if credproxyEnabled {
		initContainers = withCredproxy(initContainers, credproxy, stageTransport(opts, kind))
		volumes = append(volumes, corev1.Volume{
			Name: VolumeCertShared,
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
		})
	}
	if opts.ReadOnly {
		// Phase 48 D-08: the /scratch emptyDir backing the subagent's
		// verifier-scratch mount (added to subagentMounts above).
		volumes = append(volumes, corev1.Volume{
			Name: VolumeVerifierScratch,
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{},
			},
		})
	}
	podSpec := corev1.PodSpec{
		ServiceAccountName: ServiceAccountSubagent,
		SecurityContext: &corev1.PodSecurityContext{
			FSGroup: new(int64(1000)),
			// RunAsUser MUST accompany RunAsGroup at the pod level — the docker/CRI
			// runtime rejects the sandbox ("runAsGroup is specified without a
			// runAsUser") otherwise. Matches the per-container RunAsUser=1000.
			RunAsUser: new(int64(1000)),
			// RunAsGroup pins the primary gid to 1000 (matching fsGroup) so files
			// the executor authors on the shared PVC are group-owned 1000, not gid
			// 0. Without it, RunAsUser=1000 alone leaves the primary group at root,
			// and the tide-push integration/push Job (uid 65532, member of group
			// 1000 via fsGroup) cannot write the executor's gid-0 files
			// (repo.git objects, /workspace/envelopes). Cross-uid PVC sharing needs
			// a shared PRIMARY group, which fsGroup (supplemental only) does not give.
			RunAsGroup: new(int64(1000)),
		},
		InitContainers: initContainers,
		Containers:     []corev1.Container{subagent},
		Volumes:        volumes,
		RestartPolicy:  corev1.RestartPolicyNever,
	}

	// 9. Compose the Job.
	// Derive namespace: use Project.Namespace when present; otherwise fall back
	// to ParentObj.GetNamespace() (planner Jobs with no Project resolved yet).
	jobNamespace := ""
	if opts.Project != nil {
		jobNamespace = opts.Project.Namespace
	} else if opts.ParentObj != nil {
		jobNamespace = opts.ParentObj.GetNamespace()
	}
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      jobName,
			Namespace: jobNamespace,
			Labels:    labels,
		},
		Spec: batchv1.JobSpec{
			BackoffLimit: new(int32(0)),
			// Retain receipts through billing and outcome consumption. The source
			// owner reference governs cleanup; a completion timer cannot do so.
			ActiveDeadlineSeconds: new(activeDeadline),
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
				},
				Spec: podSpec,
			},
		},
	}
}

// applyTidepoolLabels propagates the dispatching object's tidepool
// sibling-group identity onto the Job's label set (Phase 62 Plan 05,
// OBS-06 D-62-05d), so internal/controller's retroactive span synthesizers
// can read tide.tidepool.* straight off completedJob.Labels without a
// signature change that would otherwise ripple into every one of their five
// caller files. opts.Task takes priority (the executor/verifier's own
// dispatch object); opts.ParentObj is the fallback (the generic
// level-verify path, e.g. a filter-verify dispatch against a tidepool
// sibling with no opts.Task set). Every other level's object carries none
// of these three keys, so this is a no-op there — mirrors
// buildLevelEnrichmentWithLabels' own "absent, never fabricated" discipline.
func applyTidepoolLabels(labels map[string]string, opts BuildOptions) {
	var tidepoolSrc map[string]string
	if opts.Task != nil {
		tidepoolSrc = opts.Task.GetLabels()
	} else if opts.ParentObj != nil {
		tidepoolSrc = opts.ParentObj.GetLabels()
	}
	for _, k := range []string{owner.LabelTidepoolGroup, owner.LabelTidepoolRole, owner.LabelTidepoolIndex} {
		if v := tidepoolSrc[k]; v != "" {
			labels[k] = v
		}
	}
}

// buildOTLPEnv returns the subagent container env vars for D-11 (Plan 54-04)
// OTLP export wiring — mirrors the controller package's
// reporter_jobspec.go:373-396 env-block shape exactly:
// OTEL_EXPORTER_OTLP_ENDPOINT (plain value) + the hardcoded
// OTEL_BSP_MAX_EXPORT_BATCH_SIZE=6 literal (NOT a Helm value — values.yaml is
// a FIXED contract) when OTLPEndpoint is non-empty, plus an optional
// secretKeyRef-sourced OTEL_EXPORTER_OTLP_HEADERS when OTLPHeadersSecret is
// also set. Empty OTLPEndpoint returns nil — zero OTLP env vars (tracing-dark
// no-op), even if OTLPHeadersSecret is set. Extracted to its own function
// (mirrors buildWorktreeCheckoutContainer below) to keep BuildJobSpec's own
// cyclomatic complexity down (gocyclo).
// buildShadowEnv returns the TIDE_SHADOW_CANDIDATE_UID/TIDE_SHADOW_REFERENCE_UID
// env vars for a systemloop shadow-evaluator dispatch (quick task 260729-lge2),
// or nil for every non-shadow dispatch (empty = off, mirrors buildOTLPEnv's
// tracing-dark no-op). Extracted from BuildJobSpec to keep its cyclomatic
// complexity under gocyclo's limit (same discipline as buildOTLPEnv below).
func buildShadowEnv(opts BuildOptions) []corev1.EnvVar {
	var env []corev1.EnvVar
	if opts.ShadowCandidateUID != "" {
		env = append(env, corev1.EnvVar{
			Name:  "TIDE_SHADOW_CANDIDATE_UID",
			Value: opts.ShadowCandidateUID,
		})
	}
	if opts.ShadowReferenceUID != "" {
		env = append(env, corev1.EnvVar{
			Name:  "TIDE_SHADOW_REFERENCE_UID",
			Value: opts.ShadowReferenceUID,
		})
	}
	return env
}

// buildFilterEnv returns the TIDE_FILTER_CANDIDATE_UID env var for a
// generate-and-filter dispatch (Phase 59 FAN-04), or nil for every
// non-filter dispatch (empty = off, mirrors buildShadowEnv's identical
// no-op convention). Unlike buildShadowEnv, FilterCandidateUID carries no
// reference leg — generate-filter judges the one candidate blind against
// the seam spec, never against a baseline sibling. Extracted from
// BuildJobSpec to keep its cyclomatic complexity under gocyclo's limit
// (same discipline as buildShadowEnv/buildOTLPEnv).
func buildFilterEnv(opts BuildOptions) []corev1.EnvVar {
	if opts.FilterCandidateUID == "" {
		return nil
	}
	return []corev1.EnvVar{
		{Name: "TIDE_FILTER_CANDIDATE_UID", Value: opts.FilterCandidateUID},
	}
}

// buildEnvelopeSeatEnv returns the TIDE_ENVELOPE_PATH override that points
// the subagent's envelope READ at envelopeDir/in.json — the SAME override
// already honored by claude-subagent (Go) and the tide-langgraph-verifier
// Python entrypoint, both falling back to the TIDE_TASK_UID-derived
// default when unset — or nil for every dispatch that leaves
// EnvelopeSeatSuffix empty (every pre-Phase-58 caller, empty = off,
// mirrors buildShadowEnv/buildOTLPEnv's identical no-op convention).
// Extracted from BuildJobSpec to keep its cyclomatic complexity under
// gocyclo's limit (same discipline as buildShadowEnv/buildOTLPEnv).
func buildEnvelopeSeatEnv(opts BuildOptions, envelopeDir string) []corev1.EnvVar {
	if opts.EnvelopeSeatSuffix == "" && stageTaskTransportID(opts) == "" {
		return nil
	}
	return []corev1.EnvVar{
		{Name: "TIDE_ENVELOPE_PATH", Value: envelopeDir + "/in.json"},
	}
}

func buildOTLPEnv(opts BuildOptions) []corev1.EnvVar {
	if opts.OTLPEndpoint == "" {
		return nil
	}
	env := []corev1.EnvVar{
		{Name: "OTEL_EXPORTER_OTLP_ENDPOINT", Value: opts.OTLPEndpoint},
		{Name: "OTEL_BSP_MAX_EXPORT_BATCH_SIZE", Value: "6"},
	}
	if opts.OTLPHeadersSecret != "" {
		// Optional=true: a missing per-namespace mirror degrades to an
		// unauthenticated export (dark headers) rather than blocking
		// dispatch with CreateContainerConfigError.
		optionalTrue := true
		env = append(env, corev1.EnvVar{
			Name: otlpHeadersEnvVarName,
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: opts.OTLPHeadersSecret},
					Key:                  otlpHeadersEnvVarName,
					Optional:             &optionalTrue,
				},
			},
		})
	}
	return env
}

// buildCredproxyEgressEnv routes the sidecar's upstream connection through
// the allowed egress path. Only loopback bypasses it; private inference
// Services must use the proxy too because NetworkPolicy covers the whole pod.
func buildCredproxyEgressEnv(opts BuildOptions) []corev1.EnvVar {
	env := buildEgressProxyEnv(opts)
	for i := range env {
		if env[i].Name == "NO_PROXY" || env[i].Name == "no_proxy" {
			env[i].Value = "127.0.0.1,localhost,::1"
		}
	}
	return env
}

// buildEgressProxyEnv returns the HTTPS_PROXY/HTTP_PROXY/NO_PROXY env vars
// (both letter cases, since tools disagree on which they read — T-57-10-02)
// that route the subagent's subprocess-issued HTTP/HTTPS traffic through the
// shared egress proxy the plan 57-09 NetworkPolicy requires. Applied
// unconditionally for every JobKind (executor, planner, verifier); the
// verifier's ReadOnly mount and credential omission are unrelated to network
// egress. Empty opts.EgressProxyEndpoint means egress proxying is off — nil
// is returned, so the PodSpec stays byte-identical to pre-egress behavior.
//
// NO_PROXY MUST cover the credproxy sidecar's loopback endpoint
// (https://127.0.0.1:8443, ANTHROPIC_BASE_URL set above when
// credproxyEnabled): proxying that request would both break every LLM call
// and route provider credentials through the egress proxy — the exact
// T-57-10-01 threat this exclusion mitigates.
//
// RESEARCH.md Assumption A1: httpx (the transport under langchain-anthropic)
// honors standard HTTPS_PROXY/NO_PROXY with trust_env=True by default — this
// only matters for tool-issued HTTP calls, since the LLM call itself is
// loopback-bound and NO_PROXY-excluded.
func buildEgressProxyEnv(opts BuildOptions) []corev1.EnvVar {
	if opts.EgressProxyEndpoint == "" {
		return nil
	}
	noProxy := "127.0.0.1,localhost,::1,.svc,.svc.cluster.local"
	return []corev1.EnvVar{
		{Name: "HTTPS_PROXY", Value: opts.EgressProxyEndpoint},
		{Name: "https_proxy", Value: opts.EgressProxyEndpoint},
		{Name: "HTTP_PROXY", Value: opts.EgressProxyEndpoint},
		{Name: "http_proxy", Value: opts.EgressProxyEndpoint},
		{Name: "NO_PROXY", Value: noProxy},
		{Name: "no_proxy", Value: noProxy},
	}
}

// buildWorktreeCheckoutContainer builds the level-verify worktree-checkout
// init container (Phase 52 D-07, RESEARCH.md §"The missing worktree") and
// reports whether it applies. It is composed ONLY for JobKindVerifier
// dispatches whose caller has set BOTH opts.WorktreeCheckoutImage and
// opts.WorktreeBranch (52-07 plan-check / 52-08 level-verify; Task dispatch
// never sets these — a Task verifier inherits the SAME-Task-UID executor's
// worktree instead, harness.EnsureWorktree). ok is false (zero Container) for
// every other case — the caller must check ok before using the container.
//
// Runs the tide-push image's `--mode=worktree-checkout` — a SEPARATE process
// entirely outside the read-only Python LangGraph verifier image (EVAL-01
// import firewall) and outside the manager — to provision a read-only,
// DETACHED checkout at /workspace/worktrees/<parentUID>/ before the
// verifier's main container starts. Deliberately carries NO credential
// surface: no ANTHROPIC_API_KEY, no credproxy coupling, no GIT_PAT /
// push-credential env or volumes — this container only ever reads the
// already-cloned LOCAL bare repo already staged on the shared PVC by an
// earlier clone-mode Job (T-52-12).
func buildWorktreeCheckoutContainer(opts BuildOptions, kind JobKind, parentUID, subPath string) (corev1.Container, bool) {
	stagePlanner := stagePlannerSeat(opts, kind)
	taskID := stageTaskTransportID(opts)
	if (kind != JobKindVerifier && !stagePlanner && taskID == "") || opts.WorktreeCheckoutImage == "" || opts.WorktreeBranch == "" {
		return corev1.Container{}, false
	}
	if stagePlanner {
		parentUID += opts.EnvelopeSeatSuffix
	}
	mode := worktreeCheckoutMode
	var checkArgs []string
	if taskID != "" {
		parentUID, mode = taskID, "task-attempt-checkout"
		if opts.StageOutcomeCheck != nil {
			mode = "stage-outcome-checkout"
		}
		if opts.StageTaskCheck != nil {
			mode = "task-check-checkout"
			checkArgs = []string{"--candidate-commit=" + opts.StageTaskCheck.CandidateCommit}
		}
	}
	return corev1.Container{
		Name:  worktreeCheckoutMode,
		Image: opts.WorktreeCheckoutImage,
		Env:   buildStageTaskCheckAgentEnv(opts),
		Args: append([]string{
			"--mode=" + mode,
			// Mirrors internal/harness/worktree.go's workspaceRoot+"repo.git"
			// bare-repo path convention — the SAME "/workspace" mount path
			// every container in this PodSpec already targets.
			"--repo=/workspace/repo.git",
			"--uid=" + parentUID,
			"--branch=" + opts.WorktreeBranch,
		}, checkArgs...),
		VolumeMounts: []corev1.VolumeMount{
			{
				Name:      VolumeProjectWorkspace,
				MountPath: "/workspace",
				SubPath:   subPath,
				// Read-write (no ReadOnly here): `git worktree add` must
				// create worktrees/<parentUID>/ under /workspace. The
				// verifier's own MAIN container mount stays ReadOnly
				// (opts.ReadOnly, composed in BuildJobSpec above) — this
				// init container's broader access is scoped to one-time
				// setup, not the verifier's own read surface.
			},
		},
		SecurityContext: &corev1.SecurityContext{
			RunAsUser:                new(int64(1000)),
			RunAsGroup:               new(int64(1000)),
			RunAsNonRoot:             new(true),
			AllowPrivilegeEscalation: new(false),
			ReadOnlyRootFilesystem:   new(true),
			Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		},
	}, true
}

// anyProviderSecretRef reports whether any Project.Spec.Providers entry
// carries a non-empty SecretRef (Phase 63 D-10) — used to extend
// credproxyEnabled beyond the singular ProviderSecretRef so a Project that
// has migrated a second provider's key in via its own Secret, without ever
// setting the (now-legacy) singular field, still gets credproxy injected.
func anyProviderSecretRef(providers []tidev1alpha3.ProviderConfig) bool {
	for _, p := range providers {
		if p.SecretRef != "" {
			return true
		}
	}
	return false
}

// buildCredproxyEnvFrom builds the credproxy sidecar's EnvFrom sources
// (Phase 63 D-10): the signing-key Secret is always first, followed by the
// Project's singular ProviderSecretRef (when set) and then every distinct
// non-empty Providers[].SecretRef, in Providers order. Deduplicated by
// Secret name — a per-provider SecretRef that repeats another entry's value,
// or matches the singular ProviderSecretRef, contributes no duplicate
// source. Extracted to its own function (mirrors buildOTLPEnv/
// buildShadowEnv's identical extraction rationale) to keep BuildJobSpec's
// own cyclomatic complexity down (gocyclo).
//
// Only ever wired onto the credproxy container — this is the D-C4 boundary:
// the subagent container's own env/EnvFrom never references any of these
// Secret names (TestBuildJobSpec_SubagentDoesNotReceiveProviderSecret_envFrom
// and its Phase 63 sibling pin this as a regression test).
func buildCredproxyEnvFrom(opts BuildOptions) []corev1.EnvFromSource {
	srcs := []corev1.EnvFromSource{
		{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "tide-signing-key"}}},
	}
	if opts.Project == nil {
		return srcs
	}
	seen := make(map[string]bool, len(opts.Project.Spec.Providers)+1)
	// K8s rejects empty SecretRef.Name (Required value validation) — only add
	// a source when a name is actually set.
	if ref := opts.Project.Spec.ProviderSecretRef; ref != "" {
		srcs = append(srcs, corev1.EnvFromSource{
			SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: ref}},
		})
		seen[ref] = true
	}
	for _, p := range opts.Project.Spec.Providers {
		if p.SecretRef == "" || seen[p.SecretRef] {
			continue
		}
		seen[p.SecretRef] = true
		srcs = append(srcs, corev1.EnvFromSource{
			SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: p.SecretRef}},
		})
	}
	return srcs
}

// routeJSON is the wire format for a single allowlist entry serialized into
// the TIDE_ALLOWED_ROUTES env var (Phase 04.1 P4.2; Provider field added
// Phase 63 D-09). The field names must match the credproxy.RouteSpec JSON
// tags — the two types are parallel by design (import-firewall: jobspec.go
// may import api/v1alpha3; credproxy may not).
type routeJSON struct {
	Method     string `json:"method"`
	PathPrefix string `json:"pathPrefix"`

	// Provider names the owning ProviderConfig.Name this route belongs to
	// (Phase 63 D-09), so credproxy binds each Project-supplied extra route
	// to exactly one provider's allowlist. A row whose Provider is empty is
	// consumed as "anthropic" on the credproxy side (RouteSpec.
	// effectiveProvider) — the legacy pre-Phase-63 shape, so an existing
	// Project's AllowedRoutes entries keep applying to the Anthropic route
	// unchanged without any re-authoring.
	Provider string `json:"provider,omitempty"`
}

// marshalAllowedRoutes serializes the flattened AllowedRoutes from all
// Project.Spec.Providers entries into a JSON array for the TIDE_ALLOWED_ROUTES
// env var consumed by the credproxy sidecar (Phase 04.1 P4.2; provider-tagged
// Phase 63 D-09).
//
// Returns "[]" on empty input — credproxy unmarshals this into an empty slice
// and only the hardcoded baseline allowlist applies.
func marshalAllowedRoutes(providers []tidev1alpha3.ProviderConfig) string {
	var routes []routeJSON
	for _, p := range providers {
		for _, r := range p.AllowedRoutes {
			routes = append(routes, routeJSON{Method: r.Method, PathPrefix: r.PathPrefix, Provider: p.Name})
		}
	}
	if len(routes) == 0 {
		return "[]"
	}
	b, err := json.Marshal(routes)
	if err != nil {
		return "[]" // safe default — credproxy treats as empty
	}
	return string(b)
}

func applyDispatchReservationLabels(labels map[string]string, opts BuildOptions) {
	if opts.Project != nil {
		labels["tideproject.k8s/project-uid"] = string(opts.Project.UID)
	}
	if opts.EstimatedCostCents > 0 {
		labels["tideproject.k8s/estimated-cost"] = strconv.FormatInt(opts.EstimatedCostCents, 10)
	}
}

// Stage worktree paths follow immutable attempt identity; token identity stays
// the controlling Stage UID. Legacy dispatches retain their existing paths.
func buildStageWorktreeEnv(opts BuildOptions, kind JobKind, envelopePathUID string) []corev1.EnvVar {
	if (kind != JobKindPlanner || opts.Level != stageTransportLevel) && stageTaskTransportID(opts) == "" {
		return nil
	}
	return []corev1.EnvVar{{Name: "TIDE_WORKTREE_DIR", Value: "/workspace/worktrees/" + envelopePathUID}}
}

func stagePlannerSeat(opts BuildOptions, kind JobKind) bool {
	return kind == JobKindPlanner && opts.Level == stageTransportLevel && opts.ReadOnly && opts.EnvelopeSeatSuffix != ""
}

// stageTransport reports whether opts build a Stage worker pod: a Stage
// planning seat or a Stage Task executor, check or outcome attempt. Stage
// pods always run the unified worker, which honors credproxyReadyAddrEnv.
func stageTransport(opts BuildOptions, kind JobKind) bool {
	return stagePlannerSeat(opts, kind) || stageTaskTransportID(opts) != ""
}

// withCredproxy places the credential sidecar. Legacy pods append it last and
// keep its kubelet startup gate, so their subagent starts only after the
// listener is bound. Stage pods start it first and ungated: its start and
// listener bind overlap the checkout init container instead of
// adding a serial probe step (about three seconds per Job on the qualification
// node), and the worker blocks on the same loopback listener before it
// constructs a model, failing closed when the listener never binds. Kubelet
// still restarts a crashed sidecar and terminates it after the subagent exits.
func withCredproxy(initContainers []corev1.Container, credproxy corev1.Container, stage bool) []corev1.Container {
	if !stage {
		return append(initContainers, credproxy)
	}
	credproxy.StartupProbe = nil
	return append([]corev1.Container{credproxy}, initContainers...)
}

// envelopeTransport places the dispatch envelope. Legacy pods write in.json
// from the envelope-writer init container before any runtime starts. A Stage
// worker writes it itself from the same variable before reading it (its
// envelope directory is writable in every Stage variant), so the pod does not
// spend a serial init container step, each of which waits for kubelet to
// observe the previous container's state change, on one file write.
func envelopeTransport(writer corev1.Container, stage bool) ([]corev1.Container, []corev1.EnvVar) {
	if !stage {
		return []corev1.Container{writer}, nil
	}
	for _, env := range writer.Env {
		if env.Name == envelopeInBase64Env {
			return nil, []corev1.EnvVar{env}
		}
	}
	return nil, nil
}

// EnvelopeCarrier returns the one container in spec carrying the dispatch
// envelope: a legacy pod's envelope-writer or a Stage pod's worker. An
// absent or repeated carrier is an error, never a guess.
func EnvelopeCarrier(spec *corev1.PodSpec) (*corev1.Container, error) {
	var found *corev1.Container
	for _, containers := range [][]corev1.Container{spec.InitContainers, spec.Containers} {
		for i := range containers {
			for _, env := range containers[i].Env {
				if env.Name != envelopeInBase64Env {
					continue
				}
				if found != nil {
					return nil, fmt.Errorf("dispatch envelope has several carriers")
				}
				found = &containers[i]
				break
			}
		}
	}
	if found == nil {
		return nil, fmt.Errorf("dispatch envelope carrier is absent")
	}
	return found, nil
}

// buildCredproxyReadyEnv names the loopback listener (credproxy's
// --listen-addr default) a Stage worker must reach before model construction.
func buildCredproxyReadyEnv(opts BuildOptions, kind JobKind) []corev1.EnvVar {
	if !stageTransport(opts, kind) {
		return nil
	}
	return []corev1.EnvVar{{Name: credproxyReadyAddrEnv, Value: "127.0.0.1:8443"}}
}
