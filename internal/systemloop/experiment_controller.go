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

package systemloop

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/finalizer"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

const (
	// experimentFinalizer guards the eval-reservation release below.
	experimentFinalizer = "tideproject.k8s/systemexperiment-cleanup"

	// experimentFinalizerCleanupTimeout mirrors internal/controller's
	// finalizerCleanupTimeout (project_controller.go) — this package cannot
	// import that unexported constant, so the value is duplicated rather
	// than shared (no coupling beyond "same reasonable bound").
	experimentFinalizerCleanupTimeout = 5 * time.Minute

	// credproxyLocalEndpoint mirrors internal/controller's unexported
	// credproxyEndpoint (dispatch_helpers.go) and jobspec.go's own
	// ANTHROPIC_BASE_URL literal — the localhost credproxy sidecar
	// endpoint every subagent container is pointed at. Structural constant,
	// not configuration.
	credproxyLocalEndpoint = "https://127.0.0.1:8443"

	// sharedPVCName mirrors internal/controller's unexported
	// defaultSharedPVCName (project_controller.go) — the chart-provisioned
	// PVC name every dispatch Job mounts (per-Project isolation via
	// subPath). Structural constant, not configuration.
	sharedPVCName = "tide-projects"

	// systemVerifierJobPrefix is podjob.VerifierJobName("system", ...)'s
	// deterministic prefix — used by the in-flight gate below.
	systemVerifierJobPrefix = "tide-verifier-system-"

	// reasonCandidateNotFound / reasonProjectNotFound are local Reason
	// strings for ConditionParentUnresolved (api/v1alpha3/shared_types.go's
	// existing "a resource's direct parent-ref names something that does
	// not exist" vocabulary, reused rather than duplicated per D-06).
	reasonCandidateNotFound = "CandidateNotFound"
	reasonProjectNotFound   = "ProjectNotFound"

	// conditionRolledBack / reasonRolledBackByUser are package-local
	// vocabulary — RolledBack is a SystemExperiment-only terminal state (no
	// other CRD in this repo has an analogous phase), so unlike
	// ConditionParentUnresolved above there is no existing shared constant
	// to reuse per D-06; mirrors experiment_completion.go's own
	// exitReasonVerifierEnvelopeUnreadable/exitReasonEvidenceRejected
	// precedent for package-scoped-only vocabulary.
	conditionRolledBack    = "RolledBack"
	reasonRolledBackByUser = "RolledBackByUser"

	// conditionProviderUnresolved / reasonModelUnconfigured are package-
	// local vocabulary (same precedent as conditionRolledBack above) for
	// the benign no-model park: an EnvelopeIn with provider.model "" passes
	// the Python verifier's envelope validation and then dies in
	// ChatAnthropic(model="") as an opaque agent-error/BLOCKED — parking
	// with a config-naming condition instead makes the missing model
	// operator-visible before any token is burned.
	conditionProviderUnresolved = "ProviderUnresolved"
	reasonModelUnconfigured     = "ModelUnconfigured"
	reasonModelResolved         = "ModelResolved"

	// conditionShadowPairMalformed / reasonSiblingCountMismatch are
	// package-local vocabulary (same precedent as conditionRolledBack above)
	// for a shadow-pair experiment whose named tidepool group does not
	// resolve to exactly two sibling Tasks — T-57-13-06: a malformed pair is
	// refused rather than judged partially.
	conditionShadowPairMalformed = "ShadowPairMalformed"
	reasonSiblingCountMismatch   = "SiblingCountMismatch"

	// shadowPairSiblingRole mirrors internal/controller/tidepool.go's
	// unexported tidepoolRoleSibling literal ("sibling") — duplicated rather
	// than imported (systemloop must not import internal/controller,
	// RESEARCH.md Pitfall 2).
	shadowPairSiblingRole = "sibling"

	// maxShadowChildSummaryBytes / maxShadowFixturePromptBytes bound the two
	// free-text fields synthesized into ShadowFloorContext before they are
	// interpolated into the judge's prompt (T-57-13-03): these strings
	// derive from LLM-authored artifacts (child names) or an
	// orchestrator-assembled CRD field (Baseline.Summary, already
	// CRD-bounded at 4096 bytes) — bounded here too, defense in depth.
	maxShadowChildSummaryBytes  = 2048
	maxShadowFixturePromptBytes = 4096
)

// VerifierOutReader mirrors task_controller.go:3190's local-interface
// precedent — a minimal, package-local seam for reading a completed
// evaluator Job's EnvelopeOut. Consumed starting in 55-05 (Running-phase
// verdict handling); declared now so ExperimentDeps's shape — and therefore
// main.go's 55-07 wiring — is stable across both plans.
type VerifierOutReader interface {
	ReadVerifierOut(ctx context.Context, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error)
}

// SiblingOutReader mirrors podjob.EnvelopeReader's ReadOut signature — a
// package-local seam (systemloop must not import internal/controller or
// internal/dispatch/podjob's concrete types, RESEARCH.md Pitfall 2) for
// reading a shadow-pair tidepool sibling's REAL emitted EnvelopeOut off the
// shared PVC. Any concrete type satisfying podjob.EnvelopeReader (e.g.
// podjob.FilesystemEnvelopeReader) implicitly satisfies this too — Go
// interfaces are structural. This is the DEFECT 1 fix
// (.planning/debug/shadow-floor-siblingchildevidence-owner-uid-mismatch-57-15-lap3.md):
// the floor evaluator's child-count evidence now comes from the same
// artifact ensureRungWinnerCarried's materializing reporter reads, not a
// live-CRD ownership scan no materialization path ever produces.
type SiblingOutReader interface {
	ReadOut(ctx context.Context, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error)
}

// ExperimentDeps carries ExperimentReconciler's injected dependencies —
// exactly the shape 55-04-PLAN.md's interfaces block defines, so 55-07's
// main.go wiring lands unchanged by 55-05/55-06.
type ExperimentDeps struct {
	// EvalReservations is a SECOND, wholly independent
	// budget.ReservationStore instance — never the Project's production
	// store (SC4 / T-55-11).
	EvalReservations *budget.ReservationStore

	// ReserveEstimateCents is the same default source as verifier dispatch
	// (podjob.DefaultCaps-derived, injected rather than hardcoded here).
	ReserveEstimateCents int64

	// VerifierImage is the evaluator subagent image ref. Empty → benign
	// park (LO-01 precedent) — never a Job built with an empty image ref.
	VerifierImage string

	// CredproxyImage is the tide-credproxy sidecar image ref.
	CredproxyImage string

	// SigningKey mints the credproxy HMAC token for the dispatched
	// evaluator Job.
	SigningKey []byte

	// ResolveProvider closes over internal/controller.ResolveProvider plus
	// the Helm chart's provider defaults — the ONE config chokepoint,
	// injected as a function so this package never imports
	// internal/controller (RESEARCH.md Pitfall 2).
	ResolveProvider func(*tideprojectv1alpha3.Project, string) pkgdispatch.ProviderSpec

	// VerifierOut reads a completed evaluator Job's EnvelopeOut. Consumed
	// starting in 55-05 — unused by this plan's Pending-phase pipeline.
	VerifierOut VerifierOutReader

	// SiblingOut reads a shadow-pair sibling's REAL emitted EnvelopeOut
	// (specifically ChildCRDs) off the shared PVC — the floor evaluator's
	// child-count evidence source (Plan 57-22 DEFECT 1 fix). MUST be a
	// fresh podjob.FilesystemEnvelopeReader{WorkspaceRoot: "/workspaces"} in
	// production, NEVER the pod-status VerifierOut reader above (its
	// termination-stub path carries no ChildCRDs and would silently
	// reproduce the bug this fixes). Wired in cmd/manager/main.go and
	// guarded by a required-field row in cmd/manager/wiring_test.go's
	// TestReconcilerWiringComplete.
	SiblingOut SiblingOutReader

	// EgressProxyEndpoint is the resolved egress-proxy Service URL (Phase 57
	// MIG-01, plan 57-10), threaded onto the evaluator Job's
	// EgressProxyEndpoint option — same config source as
	// TaskReconcilerDeps.EgressProxyEndpoint / PlannerReconcilerDeps'
	// identically-named field (main.go's single TIDE_EGRESS_PROXY_ENDPOINT
	// read). Empty = no proxy env emitted.
	EgressProxyEndpoint string
}

// ExperimentReconciler reconciles a SystemExperiment object through its full
// lifecycle: the Pending-phase pipeline (candidate/project resolution,
// SYS-03 manifest hard-block, SYS-04 budget gate, evaluator Job dispatch,
// 55-04), Running-phase verdict consumption (55-05), and the
// AwaitingApproval/Succeeded-phase human-decision arms — approve-consumes-
// and-promotes, reject-consumes-and-terminates, rollback-consumes-and-
// reverts (55-06).
type ExperimentReconciler struct {
	client.Client
	Scheme *runtime.Scheme

	MaxConcurrentReconciles int

	// WatchNamespace narrows the watch (AUTH-02). Empty = watch-all-namespaces.
	WatchNamespace string

	Deps ExperimentDeps
}

// +kubebuilder:rbac:groups=tideproject.k8s,resources=systemexperiments,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=systemexperiments/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=systemexperiments/finalizers,verbs=update
// +kubebuilder:rbac:groups=tideproject.k8s,resources=systemcandidates,verbs=get;list;watch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=systemcandidates/status,verbs=get
// +kubebuilder:rbac:groups=tideproject.k8s,resources=projects,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=projects/status,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=batch,resources=jobs,verbs=create;get;list;watch
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get

// Reconcile implements the six-step Standard-depth pattern (fetch; deletion;
// finalizer; owner label) and then dispatches on Status.Phase: Pending
// (candidate/project resolution + dispatch, 55-04), Running (verdict
// consumption, 55-05), AwaitingApproval (approve/reject consume, 55-06), and
// Succeeded (rollback consume, 55-06). ManifestBlocked/Failed/
// Rejected/RolledBack are terminal — see the default arm below.
func (r *ExperimentReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := logf.FromContext(ctx)

	var exp tideprojectv1alpha3.SystemExperiment
	if err := r.Get(ctx, req.NamespacedName, &exp); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !exp.DeletionTimestamp.IsZero() {
		return finalizer.HandleDeletion(ctx, r.Client, &exp, experimentFinalizer,
			func(_ context.Context) error {
				r.Deps.EvalReservations.Release(string(exp.UID))
				return nil
			}, experimentFinalizerCleanupTimeout)
	}

	if !controllerutil.ContainsFinalizer(&exp, experimentFinalizer) {
		controllerutil.AddFinalizer(&exp, experimentFinalizer)
		if err := r.Update(ctx, &exp); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	if exp.Labels[owner.LabelProject] != exp.Spec.ProjectRef {
		labelPatch := client.MergeFrom(exp.DeepCopy())
		owner.StampProjectLabel(&exp, exp.Spec.ProjectRef)
		if err := r.Patch(ctx, &exp, labelPatch); err != nil {
			return ctrl.Result{}, err
		}
	}

	switch exp.Status.Phase {
	case "", tideprojectv1alpha3.LevelPhasePending:
		return r.reconcilePending(ctx, &exp)
	case tideprojectv1alpha3.LevelPhaseRunning:
		return r.reconcileRunning(ctx, &exp)
	case tideprojectv1alpha3.LevelPhaseAwaitingApproval:
		return r.reconcileAwaitingApproval(ctx, &exp)
	case tideprojectv1alpha3.LevelPhaseSucceeded:
		return r.reconcileSucceeded(ctx, &exp)
	default:
		// ManifestBlocked/Failed/Rejected/RolledBack are all terminal — no
		// further action. reconcileSucceeded above already handles the one
		// non-terminal-arm case of a re-annotation against a Succeeded
		// experiment (it looks only for the rollback annotation and ignores
		// a stray/replayed approve annotation entirely); a re-annotation
		// against any of THESE four terminal phases lands here and is
		// correctly ignored too.
		logger.V(1).Info("system experiment phase is terminal; no handler",
			"name", exp.Name, "phase", exp.Status.Phase)
		return ctrl.Result{}, nil
	}
}

// reconcilePending runs the Pending-phase pipeline in the exact order
// SYS-03/SYS-04 require: each park/block step MUST precede any Job creation
// (the plan_controller.go intersection-before-dispatch precedent).
func (r *ExperimentReconciler) reconcilePending(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment) (ctrl.Result, error) {
	logger := logf.FromContext(ctx)

	// Step 1: resolve the SystemCandidate.
	var candidate tideprojectv1alpha3.SystemCandidate
	if err := r.Get(ctx, client.ObjectKey{Namespace: exp.Namespace, Name: exp.Spec.CandidateRef}, &candidate); err != nil {
		if apierrors.IsNotFound(err) {
			return r.patchParentUnresolved(ctx, exp, reasonCandidateNotFound,
				fmt.Sprintf("SystemCandidate %q not found", exp.Spec.CandidateRef))
		}
		return ctrl.Result{}, err
	}

	// Step 2: resolve the Project.
	var project tideprojectv1alpha3.Project
	if err := r.Get(ctx, client.ObjectKey{Namespace: exp.Namespace, Name: exp.Spec.ProjectRef}, &project); err != nil {
		if apierrors.IsNotFound(err) {
			return r.patchParentUnresolved(ctx, exp, reasonProjectNotFound,
				fmt.Sprintf("Project %q not found", exp.Spec.ProjectRef))
		}
		return ctrl.Result{}, err
	}

	// Step 3: SYS-03 manifest hard-block — structural, computed BEFORE any
	// dispatch, TERMINAL (never a soft park, never an LLM check).
	hits := ComputeManifestIntersection(candidate.Spec.ChangedPaths, ProtectedPaths(candidate.Spec.Kind))
	if len(hits) > 0 {
		return r.patchManifestBlocked(ctx, exp, hits)
	}

	// Step 4: SYS-04 eval-budget gate. Fail-closed: an unconfigured pool
	// (capCents <= 0) halts exactly like an exhausted one — the operator
	// allocates eval budget explicitly (D-D).
	//
	// STICKY (55-08 hazard-fix, operator decision): once
	// ConditionEvalBudgetHalt is already True on THIS experiment, headroom
	// reappearing on a routine poll is NEVER sufficient to resume it — only
	// an explicit tideproject.k8s/resume-system=true annotation
	// (AnnotationSystemResume) does. Root cause this closes: the halted
	// branches used to requeue every 30s, so the routine poll itself was
	// indistinguishable from an operator resume signal — raising
	// Project.Spec.Budget.EvalCapCents to fund ONE experiment implicitly
	// re-authorized EVERY halted experiment on its next poll (live incident:
	// a parked fixture won the in-flight race against the intended
	// experiment). A never-halted experiment with headroom at its first
	// reconcile is unaffected — stickiness applies only once a halt has
	// actually been set.
	resumeRequested := exp.GetAnnotations()[tideprojectv1alpha3.AnnotationSystemResume] == "true"
	if CheckEvalBudgetHalt(exp) && !resumeRequested {
		// Parked. No timer requeue — the AnnotationChangedPredicate
		// self-watch (SetupWithManager below) is the only trigger back into
		// this gate now, which is the point: no more silent auto-clear.
		return ctrl.Result{}, nil
	}

	capCents := project.Spec.Budget.EvalCapCents
	spentCents, err := SumSettledEvalSpend(ctx, r.Client, exp.Namespace, project.Name)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("sum settled eval spend: %w", err)
	}
	resumeHint := fmt.Sprintf(" Once resolved, the operator must explicitly resume: tide resume %s --system %s (annotation %s=true).",
		project.Name, exp.Name, tideprojectv1alpha3.AnnotationSystemResume)

	// Self-exclusion: a crash between dispatch()'s Job create and its
	// Running status patch re-runs this whole pipeline while the
	// experiment's OWN reservation is still held — without subtracting it,
	// the experiment double-counts itself (held reservation + fresh
	// estimate) and can stamp a STICKY EvalBudgetHalt for a Job that is
	// already running, forcing a manual resume while the evaluator burns
	// tokens. Mirrors the in-flight gate's own-Job-name self-exclusion
	// below; dispatch()'s Reserve overwrites the same UID, never additive.
	reservedCents := r.Deps.EvalReservations.TotalReserved() - r.Deps.EvalReservations.ReservedFor(string(exp.UID))

	halted := false
	switch {
	case capCents <= 0:
		if hErr := SetEvalBudgetHalt(ctx, r.Client, exp, tideprojectv1alpha3.ReasonEvalBudgetNotConfigured,
			"Project.Spec.Budget.EvalCapCents is unset or zero; the operator must allocate eval budget before System-loop experiments dispatch."+resumeHint); hErr != nil {
			return ctrl.Result{}, hErr
		}
		halted = true
	case !EvalHeadroom(capCents, spentCents, reservedCents, r.Deps.ReserveEstimateCents):
		if hErr := SetEvalBudgetHalt(ctx, r.Client, exp, tideprojectv1alpha3.ReasonEvalBudgetExceeded,
			"eval-budget pool has no headroom for this experiment's dispatch."+resumeHint); hErr != nil {
			return ctrl.Result{}, hErr
		}
		halted = true
	default:
		if cErr := ClearEvalBudgetHalt(ctx, r.Client, exp); cErr != nil {
			return ctrl.Result{}, cErr
		}
	}

	if resumeRequested {
		// Consume the one-shot resume annotation via its OWN patch,
		// regardless of outcome above (mirrors the approve/reject/rollback
		// consume-before-terminal-write ordering elsewhere in this file) —
		// a resume that still finds no headroom re-halts (sticky again)
		// rather than looping; the operator must resume again once they've
		// acted.
		newAnno := consumeAnnotation(exp, tideprojectv1alpha3.AnnotationSystemResume)
		annoBase := exp.DeepCopy()
		exp.SetAnnotations(newAnno)
		if pErr := r.Patch(ctx, exp, client.MergeFrom(annoBase)); pErr != nil {
			return ctrl.Result{}, pErr
		}
	}

	if halted {
		// Sticky — no timer requeue. See the STICKY comment above.
		return ctrl.Result{}, nil
	}

	// Step 5: LO-01 benign park — no verifier image configured.
	if r.Deps.VerifierImage == "" {
		logger.Info("verifier image not configured (TIDE_VERIFIER_IMAGE empty); leaving experiment parked in Pending without dispatching an evaluator job",
			"name", exp.Name)
		return ctrl.Result{}, nil
	}

	// Step 5.b: benign park — no model resolves for the system dispatch
	// tier. levelOverrideKey maps "system" to the task tier, so this only
	// fires on installs with no Levels.Task.Model, no project-wide
	// Spec.Subagent.Model, AND no chart task-tier default. Condition +
	// requeue mirror patchParentUnresolved's self-healing posture: a later
	// config fix dispatches without operator intervention on the object.
	if provider := r.Deps.ResolveProvider(&project, "system"); provider.Model == "" {
		return r.patchModelUnconfigured(ctx, exp)
	}

	// Step 6: in-flight gate. Cap-before-acquire, self-excluding this
	// experiment's own deterministic Job name (ESC-04 precedent,
	// level_verify.go) — a fresh experiment's own attempt-1 Job never
	// exists yet at this point, so the count is exclusively OTHER
	// in-flight system-evaluator dispatches.
	jobName := podjob.VerifierJobName("system", string(exp.UID), 1)
	inFlight, cErr := systemExperimentInFlightCount(ctx, r.Client, exp.Namespace, jobName)
	if cErr != nil {
		return ctrl.Result{}, fmt.Errorf("system experiment in-flight count: %w", cErr)
	}
	if inFlight >= 1 {
		logger.V(1).Info("system evaluator dispatch deferred: concurrency cap reached", "inFlight", inFlight, "name", exp.Name)
		return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
	}

	// Step 7: dispatch.
	return r.dispatch(ctx, exp, &candidate, &project)
}

// dispatch reserves eval-pool headroom, renders the evaluator prompt, mints
// a signed token, builds the evaluator Job via the existing
// podjob.BuildJobSpec/JobKindVerifier seam (which derives the same
// deterministic podjob.VerifierJobName("system", uid, 1) internally — the
// in-flight gate above computes it independently only to query for OTHER
// experiments' Jobs, so it is not threaded through here), and patches the
// experiment to Running with its recorded candidate identity/version
// (SYS-01).
func (r *ExperimentReconciler) dispatch(
	ctx context.Context,
	exp *tideprojectv1alpha3.SystemExperiment,
	candidate *tideprojectv1alpha3.SystemCandidate,
	project *tideprojectv1alpha3.Project,
) (ctrl.Result, error) {
	logger := logf.FromContext(ctx)
	uid := string(exp.UID)

	// Phase 57 D-01/D-02/D-03: a shadow-pair experiment derives its floor
	// prompt's context from the live sibling Tasks BEFORE any reservation is
	// made — a malformed pair or a still-running sibling must never burn
	// eval-pool headroom. Everything downstream of this block (reservation,
	// token mint, Role="verifier", Level="system", JobKindVerifier caps, the
	// in-flight gate already checked by the caller) is UNCHANGED; only which
	// prompt renderer runs differs.
	var floorCtx *ShadowFloorContext
	if exp.Spec.ShadowPair != nil {
		fc, notReady, dErr := r.deriveShadowFloorContext(ctx, exp)
		if dErr != nil {
			return ctrl.Result{}, dErr
		}
		if fc == nil {
			// Not ready yet (a sibling has not reached a terminal phase) —
			// requeue without dispatching and without touching the eval
			// reservation.
			return notReady, nil
		}
		floorCtx = fc
	}

	reserved := false
	if r.Deps.ReserveEstimateCents > 0 {
		r.Deps.EvalReservations.Reserve(uid, r.Deps.ReserveEstimateCents)
		reserved = true
	}
	releaseOnError := func() {
		if reserved {
			r.Deps.EvalReservations.Release(uid)
			reserved = false
		}
	}

	var prompt string
	var pErr error
	if floorCtx != nil {
		// The absolute-floor shadow-pair judgment (D-03/D-04) — never
		// replaces the comparative renderer below; both coexist permanently
		// (see RenderShadowFloorPrompt's own doc comment).
		prompt, pErr = RenderShadowFloorPrompt(*floorCtx)
	} else {
		prompt, pErr = RenderSystemEvaluatorPrompt(SystemEvalContext{
			CandidateKind:        candidate.Spec.Kind,
			CandidateVersion:     candidate.Spec.Version,
			CandidateDescription: candidate.Spec.Description,
			Model:                candidate.Spec.Identity.Model,
			PromptVersion:        candidate.Spec.Identity.PromptVersion,
			RuntimeVersion:       candidate.Spec.Identity.RuntimeVersion,
			ChangedPaths:         candidate.Spec.ChangedPaths,
			BaselineRef:          exp.Spec.Baseline.Ref,
			BaselineSummary:      exp.Spec.Baseline.Summary,
		})
	}
	if pErr != nil {
		releaseOnError()
		return ctrl.Result{}, fmt.Errorf("render system evaluator prompt: %w", pErr)
	}

	verifierCaps := podjob.DefaultCaps(nil, podjob.JobKindVerifier)
	wallClock := verifierCaps.WallClockSeconds
	token, sErr := credproxy.Sign(r.Deps.SigningKey, uid,
		time.Duration(wallClock+podjob.DefaultWallClockGraceSeconds)*time.Second)
	if sErr != nil {
		releaseOnError()
		return ctrl.Result{}, fmt.Errorf("mint system evaluator signed token: %w", sErr)
	}

	envIn := pkgdispatch.EnvelopeIn{
		APIVersion:    pkgdispatch.APIVersionV1Alpha1,
		Kind:          pkgdispatch.KindTaskEnvelopeIn,
		TaskUID:       uid,
		Role:          "verifier",
		Level:         "system",
		Branch:        project.Status.Git.BranchName,
		LoopRunID:     uid,
		AttemptID:     fmt.Sprintf("%s-%d", uid, 1),
		Provider:      r.Deps.ResolveProvider(project, "system"),
		ProxyEndpoint: credproxyLocalEndpoint,
		SignedToken:   token,
		Prompt:        prompt,
	}
	envInJSON, mErr := json.Marshal(envIn)
	if mErr != nil {
		releaseOnError()
		return ctrl.Result{}, fmt.Errorf("marshal system evaluator envelope: %w", mErr)
	}

	var secretUID string
	if project.Spec.ProviderSecretRef != "" {
		var secret corev1.Secret
		if gErr := r.Get(ctx, client.ObjectKey{Namespace: exp.Namespace, Name: project.Spec.ProviderSecretRef}, &secret); gErr == nil {
			secretUID = string(secret.UID)
		}
	}

	agentName, agentEmail := resolveExperimentAgentIdentity(project)
	// EstimatedCostCents deliberately omitted (0): stamping the
	// estimated-cost label would let the PRODUCTION
	// budget.RederiveReservations pass absorb this eval-pool Job's
	// reservation on manager restart (T-55-21 pool commingle) — the eval
	// pool restarts at zero and never rederives (cmd/manager/main.go).
	// RederiveReservations additionally skips level=system Jobs
	// structurally; the omission here keeps the label truthful too.
	job := podjob.BuildJobSpec(podjob.BuildOptions{
		Kind:                podjob.JobKindVerifier,
		ParentObj:           exp,
		Level:               "system",
		Project:             project,
		Attempt:             1,
		SignedToken:         token,
		EnvelopeInJSON:      envInJSON,
		SubagentImage:       r.Deps.VerifierImage,
		CredproxyImage:      r.Deps.CredproxyImage,
		AgentName:           agentName,
		AgentEmail:          agentEmail,
		SecretUID:           secretUID,
		PVCName:             sharedPVCName,
		ProjectUID:          string(project.UID),
		ReadOnly:            true,
		EgressProxyEndpoint: r.Deps.EgressProxyEndpoint,
	})
	// BuildJobSpec's JobKindVerifier case stamps role/level/task-uid but not
	// the project label (mirrors dispatchLevelVerifier's identical post-build
	// stamp, level_verify.go) — systemExperimentInFlightCount doesn't need
	// it, but keeping every dispatched Job project-labeled is the uniform
	// discovery convention every other Job in this codebase follows.
	if job.Labels == nil {
		job.Labels = map[string]string{}
	}
	job.Labels[owner.LabelProject] = project.Name
	if job.Spec.Template.Labels == nil {
		job.Spec.Template.Labels = map[string]string{}
	}
	job.Spec.Template.Labels[owner.LabelProject] = project.Name

	if oErr := owner.EnsureOwnerRef(job, exp, r.Scheme); oErr != nil {
		releaseOnError()
		return ctrl.Result{}, fmt.Errorf("ensure owner ref on system evaluator job: %w", oErr)
	}
	if cErr := r.Create(ctx, job); cErr != nil {
		if !apierrors.IsAlreadyExists(cErr) {
			releaseOnError()
			return ctrl.Result{}, fmt.Errorf("create system evaluator job: %w", cErr)
		}
		logger.Info("system evaluator job already exists; treating as successful dispatch", "job", job.Name)
	}

	statusPatch := client.MergeFrom(exp.DeepCopy())
	exp.Status.Phase = tideprojectv1alpha3.LevelPhaseRunning
	identity := candidate.Spec.Identity
	exp.Status.CandidateIdentity = &identity
	exp.Status.CandidateVersion = candidate.Spec.Version
	// Snapshot the promotable surface the evidence covers (SYS-01 TOCTOU
	// defense): the approve arm promotes from THIS snapshot via
	// ApplyPromotionFromSnapshot, never a re-read of the live candidate —
	// see SystemExperimentStatus.CandidateKind's doc comment.
	exp.Status.CandidateKind = candidate.Spec.Kind
	exp.Status.CandidateTarget = candidate.Spec.Target.DeepCopy()
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:    tideprojectv1alpha3.ConditionRunning,
		Status:  metav1.ConditionTrue,
		Reason:  "EvaluatorDispatched",
		Message: fmt.Sprintf("Dispatched evaluator job %s for candidate %s@%s", job.Name, candidate.Name, candidate.Spec.Version),
	})
	// A dispatch reaching here resolved a real model — clear any lingering
	// no-model park stamped by an earlier reconcile (step 5.b).
	if meta.IsStatusConditionTrue(exp.Status.Conditions, conditionProviderUnresolved) {
		meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
			Type:    conditionProviderUnresolved,
			Status:  metav1.ConditionFalse,
			Reason:  reasonModelResolved,
			Message: "provider model resolves; evaluator dispatched",
		})
	}
	if err := r.Status().Patch(ctx, exp, statusPatch); err != nil {
		return ctrl.Result{}, err
	}

	logger.Info("dispatched system evaluator", "name", exp.Name, "job", job.Name, "candidate", candidate.Name)
	return ctrl.Result{}, nil
}

// shadowPairMalformedError names a shadow-pair experiment whose tidepool
// group does not resolve to exactly two sibling Tasks (T-57-13-06) — a
// malformed pair is refused rather than judged partially.
type shadowPairMalformedError struct {
	group string
	got   int
}

func (e *shadowPairMalformedError) Error() string {
	return fmt.Sprintf("shadow-pair tidepool group %q resolved to %d sibling tasks, want exactly 2", e.group, e.got)
}

// deriveShadowFloorContext resolves exp.Spec.ShadowPair's tidepool group
// into the two sibling Tasks (index 0 = reference/CLI, index 1 =
// candidate/LangGraph — LabelTidepoolIndex, numerically sorted, decides
// order, never name order) and builds a ShadowFloorContext from their live
// state.
//
// Returns (nil, ctrl.Result{RequeueAfter: ...}, nil) when the pair resolves
// but a sibling has not reached a terminal phase yet — judging a
// still-running sibling would produce a verdict on incomplete artifacts.
// Returns (nil, ctrl.Result{}, err) for a malformed pair (a named
// *shadowPairMalformedError, condition surfaced first) or any other read
// failure — the caller propagates err from Reconcile so controller-runtime
// requeues with its own backoff, dispatching no Job either way.
func (r *ExperimentReconciler) deriveShadowFloorContext(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment) (*ShadowFloorContext, ctrl.Result, error) {
	sp := exp.Spec.ShadowPair

	siblings, lErr := listShadowPairSiblings(ctx, r.Client, exp.Namespace, sp.TidepoolGroup)
	if lErr != nil {
		return nil, ctrl.Result{}, lErr
	}
	if len(siblings) != 2 {
		mErr := &shadowPairMalformedError{group: sp.TidepoolGroup, got: len(siblings)}
		if pErr := r.patchShadowPairMalformed(ctx, exp, mErr.Error()); pErr != nil {
			return nil, ctrl.Result{}, pErr
		}
		return nil, ctrl.Result{}, mErr
	}

	// Numeric index order, never name order (T-57-13-02): a lexical sort of
	// "10" vs "2" would silently swap candidate and reference.
	sort.Slice(siblings, func(i, j int) bool {
		iv, _ := strconv.Atoi(siblings[i].Labels[owner.LabelTidepoolIndex])
		jv, _ := strconv.Atoi(siblings[j].Labels[owner.LabelTidepoolIndex])
		return iv < jv
	})
	referenceTask, candidateTask := &siblings[0], &siblings[1]

	if !siblingTerminal(referenceTask) || !siblingTerminal(candidateTask) {
		return nil, ctrl.Result{RequeueAfter: 10 * time.Second}, nil
	}

	refCount, refSummary, rErr := siblingChildEvidence(ctx, r.Client, exp.Namespace, sp.Rung, referenceTask.UID)
	if rErr != nil {
		return nil, ctrl.Result{}, rErr
	}
	candCount, candSummary, cErr := siblingChildEvidence(ctx, r.Client, exp.Namespace, sp.Rung, candidateTask.UID)
	if cErr != nil {
		return nil, ctrl.Result{}, cErr
	}

	return &ShadowFloorContext{
		Rung:                  sp.Rung,
		FixturePrompt:         boundShadowText(exp.Spec.Baseline.Summary, maxShadowFixturePromptBytes),
		CandidateBranch:       pkggit.TaskBranchName(string(candidateTask.UID)),
		CandidateChildCount:   candCount,
		CandidateChildSummary: candSummary,
		ReferenceBranch:       pkggit.TaskBranchName(string(referenceTask.UID)),
		ReferenceChildCount:   refCount,
		ReferenceChildSummary: refSummary,
		CandidateImage:        dispatchOverrideImage(candidateTask),
		ReferenceImage:        dispatchOverrideImage(referenceTask),
	}, ctrl.Result{}, nil
}

// listShadowPairSiblings lists every sibling-role Task labeled with the
// given tidepool group in ns — re-implementing
// internal/controller/tidepool.go's listTidepoolSiblings locally (systemloop
// must not import internal/controller, RESEARCH.md Pitfall 2; the same
// duplication discipline plan_controller.go applies to the reporter's
// annotation constants).
func listShadowPairSiblings(ctx context.Context, c client.Client, ns, group string) ([]tideprojectv1alpha3.Task, error) {
	var list tideprojectv1alpha3.TaskList
	if err := c.List(ctx, &list, client.InNamespace(ns), client.MatchingLabels{
		owner.LabelTidepoolGroup: group,
		owner.LabelTidepoolRole:  shadowPairSiblingRole,
	}); err != nil {
		return nil, fmt.Errorf("list shadow-pair siblings for group %q: %w", group, err)
	}
	return list.Items, nil
}

// siblingTerminal reports whether t has reached a terminal phase
// (Succeeded or Failed) — mirrors internal/controller/tidepool.go's
// tidepoolTerminalCount predicate.
func siblingTerminal(t *tideprojectv1alpha3.Task) bool {
	switch t.Status.Phase {
	case tideprojectv1alpha3.LevelPhaseSucceeded, tideprojectv1alpha3.LevelPhaseFailed:
		return true
	default:
		return false
	}
}

// shadowChildKindForRung maps a shadow-pair's dispatch rung to the child
// Kind that rung's sibling authors when it dispatches as a planner —
// mirroring internal/controller/dispatch_helpers.go's levelOverrideKey
// dispatch-level table (a "project"-level planner authors MILESTONE.md, a
// "milestone"-level planner authors phase briefs, a "phase"-level planner
// authors PLAN.md, a "plan"-level planner authors the task DAG), the exact
// per-Kind reconciler shape (ProjectReconciler dispatches Level="project"
// and counts child Milestones, MilestoneReconciler dispatches
// Level="milestone" and counts child Phases, and so on down to
// PlanReconciler/Level="plan"/child Tasks).
func shadowChildKindForRung(rung string) string {
	switch rung {
	case "project":
		return "Milestone"
	case "milestone":
		return "Phase"
	case "phase":
		return "Plan"
	case "plan":
		return "Task"
	default:
		return ""
	}
}

// siblingChildEvidence counts the live children a rung-marked sibling
// (identified by siblingUID) has authored, and returns a bounded prose
// summary of their names. Children are ordinary CRs owned via a
// Controller=true owner ref (internal/owner.EnsureOwnerRef →
// controllerutil.SetControllerReference, reporter.MaterializeChildCRDs's
// create path) — the same Controller+UID predicate
// internal/controller/level_status.go's countChildren uses, re-implemented
// locally here (systemloop must not import internal/controller).
func siblingChildEvidence(ctx context.Context, c client.Client, ns, rung string, siblingUID types.UID) (count int, summary string, err error) {
	kind := shadowChildKindForRung(rung)
	if kind == "" {
		return 0, "", fmt.Errorf("shadow-pair: unknown rung %q", rung)
	}

	var list client.ObjectList
	switch kind {
	case "Milestone":
		list = &tideprojectv1alpha3.MilestoneList{}
	case "Phase":
		list = &tideprojectv1alpha3.PhaseList{}
	case "Plan":
		list = &tideprojectv1alpha3.PlanList{}
	case "Task":
		list = &tideprojectv1alpha3.TaskList{}
	}
	if err := c.List(ctx, list, client.InNamespace(ns)); err != nil {
		return 0, "", fmt.Errorf("shadow-pair: list %s children for rung %q: %w", kind, rung, err)
	}

	items, eErr := meta.ExtractList(list)
	if eErr != nil {
		return 0, "", fmt.Errorf("shadow-pair: extract %s child list for rung %q: %w", kind, rung, eErr)
	}

	var names []string
	for _, item := range items {
		obj, ok := item.(metav1.Object)
		if !ok {
			continue
		}
		for _, ref := range obj.GetOwnerReferences() {
			if ref.UID == siblingUID && ref.Controller != nil && *ref.Controller {
				names = append(names, obj.GetName())
				break
			}
		}
	}
	sort.Strings(names)
	return len(names), boundShadowChildSummary(names), nil
}

// boundShadowChildSummary joins names into bounded prose for
// ShadowFloorContext's optional Children line (T-57-13-03: an
// artifact-derived, LLM-influenced string bounded before it is interpolated
// into the judge's prompt). Empty names yields "" (the template omits the
// line entirely).
func boundShadowChildSummary(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return boundShadowText(strings.Join(names, ", "), maxShadowChildSummaryBytes)
}

// boundShadowText truncates s to at most max bytes, appending a truncation
// marker when it does — the shared bounding primitive both
// ShadowFloorContext free-text fields go through (T-57-13-03).
func boundShadowText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…(truncated)"
}

// dispatchOverrideImage returns t.Spec.DispatchOverride.Image, or "" when no
// override is set — ShadowFloorContext's CandidateImage/ReferenceImage
// omit their "Image:" line on empty (optional field).
func dispatchOverrideImage(t *tideprojectv1alpha3.Task) string {
	if t.Spec.DispatchOverride == nil {
		return ""
	}
	return t.Spec.DispatchOverride.Image
}

// patchShadowPairMalformed stamps conditionShadowPairMalformed on exp — the
// "surface it as a condition" half of a malformed pair's refusal (the
// caller separately returns the named error so controller-runtime requeues
// with backoff).
func (r *ExperimentReconciler) patchShadowPairMalformed(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment, message string) error {
	patch := client.MergeFrom(exp.DeepCopy())
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:    conditionShadowPairMalformed,
		Status:  metav1.ConditionTrue,
		Reason:  reasonSiblingCountMismatch,
		Message: message,
	})
	return r.Status().Patch(ctx, exp, patch)
}

// reconcileAwaitingApproval is the human-decision arm the whole plan exists
// for: "evidence is necessary, human approval is sufficient." Reject wins
// over a simultaneous approve (the conservative order — mirrors D-05's
// reject-before-approve precedent at the planner-tier dispatch-entry hold,
// generalized here to the experiment's own reject annotation since
// promotion approval is explicit-target-only, T-55-07, never
// project-discovered) — unless a promotion is already recorded, in which
// case the in-flight approve completes first (see the in-code comment).
// No annotation at all is a permanent park — no requeue-based
// auto-advance; the AnnotationChangedPredicate self-watch (SetupWithManager
// below) is the only trigger — EXCEPT when a recorded promotion marks a
// crash-interrupted approve, which self-heals to Succeeded annotation-free.
func (r *ExperimentReconciler) reconcileAwaitingApproval(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment) (ctrl.Result, error) {
	// Reject wins over a simultaneous approve — but only while no promotion
	// is recorded yet. Once exp.Status.Promotion exists the approve
	// sequence is in flight (its Project.Spec patch may already have
	// landed): rejecting at that point would strand an applied promotion on
	// a Rejected experiment with no rollback arm — completing the approve
	// below (which preserves the rollback path) is the only safe exit.
	if exp.Status.Promotion == nil && gates.CheckRejected(exp) {
		return r.patchRejected(ctx, exp, gates.RejectedReason(exp))
	}
	approved := gates.CheckApprove(exp, "system")
	if !approved && exp.Status.Promotion == nil {
		return ctrl.Result{}, nil
	}
	// Reached with either a live approve annotation, or a recorded
	// promotion whose terminal write is still outstanding — the annotation
	// was consumed one-shot and then the Succeeded status patch failed (or
	// the manager crashed). Without this approve-in-flight retry the
	// experiment would sit at AwaitingApproval forever with the promotion
	// already recorded/applied and zero signal that anything is pending.

	// Idempotency guard: skip re-calling ApplyPromotion once
	// exp.Status.Promotion is already recorded — a retry after a
	// mid-sequence failure below (e.g. the annotation-consume patch
	// conflicts) must not re-derive PreviousValue off a Project spec
	// ApplyPromotion may have already mutated on the first attempt (see
	// promotion.go's ApplyPromotion doc comment for the full crash-window
	// reasoning). The guard skips only the RECORD step: a levelsPatch
	// record whose spec patch never landed (crash/API error between
	// ApplyPromotion's two writes) is re-applied FROM THE RECORD below —
	// otherwise the retry would stamp Succeeded ("approved and applied")
	// while Project.Spec was never mutated, and a later rollback would
	// "restore" a value already in place, silently masking the miss.
	if exp.Status.Promotion == nil {
		var project tideprojectv1alpha3.Project
		if err := r.Get(ctx, client.ObjectKey{Namespace: exp.Namespace, Name: exp.Spec.ProjectRef}, &project); err != nil {
			if apierrors.IsNotFound(err) {
				return r.patchParentUnresolved(ctx, exp, reasonProjectNotFound,
					fmt.Sprintf("Project %q not found", exp.Spec.ProjectRef))
			}
			return ctrl.Result{}, err
		}
		if exp.Status.CandidateKind != "" {
			// SYS-01 TOCTOU defense: promote from the dispatch-time
			// snapshot the evidence actually covers — the live candidate is
			// deliberately NOT re-read here, so mutating it between the
			// AwaitingApproval park and the human approve (bait-and-switch
			// on Target.Value) changes nothing about what lands.
			if err := ApplyPromotionFromSnapshot(ctx, r.Client, exp, &project); err != nil {
				return ctrl.Result{}, fmt.Errorf("apply promotion from snapshot: %w", err)
			}
		} else {
			// Legacy fallback: experiments dispatched before the snapshot
			// fields existed carry no CandidateKind — resolve the live
			// candidate exactly as the pre-snapshot code did.
			var candidate tideprojectv1alpha3.SystemCandidate
			if err := r.Get(ctx, client.ObjectKey{Namespace: exp.Namespace, Name: exp.Spec.CandidateRef}, &candidate); err != nil {
				if apierrors.IsNotFound(err) {
					return r.patchParentUnresolved(ctx, exp, reasonCandidateNotFound,
						fmt.Sprintf("SystemCandidate %q not found", exp.Spec.CandidateRef))
				}
				return ctrl.Result{}, err
			}
			if err := ApplyPromotion(ctx, r.Client, exp, &candidate, &project); err != nil {
				return ctrl.Result{}, fmt.Errorf("apply promotion: %w", err)
			}
		}
	} else if exp.Status.Promotion.Mechanism == promotionMechanismLevelsPatch {
		var project tideprojectv1alpha3.Project
		if err := r.Get(ctx, client.ObjectKey{Namespace: exp.Namespace, Name: exp.Spec.ProjectRef}, &project); err != nil {
			if apierrors.IsNotFound(err) {
				return r.patchParentUnresolved(ctx, exp, reasonProjectNotFound,
					fmt.Sprintf("Project %q not found", exp.Spec.ProjectRef))
			}
			return ctrl.Result{}, err
		}
		if err := ReapplyPromotion(ctx, r.Client, exp, &project); err != nil {
			return ctrl.Result{}, fmt.Errorf("re-apply recorded promotion: %w", err)
		}
	}

	// Consume the one-shot approve annotation via its OWN patch BEFORE the
	// terminal status write (T-04-G2 mitigation — mirrors
	// consumeApproveAndResume's ordering, internal/controller/level_status.go).
	// Skipped on the approve-in-flight retry above: the annotation is
	// already gone, and an empty consume patch would be pure noise.
	if approved {
		newAnno := gates.ConsumeApprove(exp, "system")
		annoBase := exp.DeepCopy()
		exp.SetAnnotations(newAnno)
		if err := r.Patch(ctx, exp, client.MergeFrom(annoBase)); err != nil {
			return ctrl.Result{}, err
		}
	}

	patch := client.MergeFrom(exp.DeepCopy())
	exp.Status.Phase = tideprojectv1alpha3.LevelPhaseSucceeded
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:    tideprojectv1alpha3.ConditionSucceeded,
		Status:  metav1.ConditionTrue,
		Reason:  tideprojectv1alpha3.ReasonApprovedByUser,
		Message: "SystemExperiment promotion approved and applied",
	})
	if err := r.Status().Patch(ctx, exp, patch); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// reconcileSucceeded is the rollback consume arm: a Succeeded (promoted)
// experiment carrying AnnotationSystemRollback=true has its promotion
// reverted via ApplyRollback (T-55-19: reads the recorded
// Level/Field/PreviousValue back — never a re-derivation). No annotation at
// all is a pure no-op — a Succeeded experiment with no rollback request just
// stays Succeeded; this arm never inspects the approve annotation (a stray
// or replayed approve-system=true against an already-Succeeded experiment is
// silently ignored, satisfying the T-04-G2 replay-defense behavior row).
func (r *ExperimentReconciler) reconcileSucceeded(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment) (ctrl.Result, error) {
	if exp.GetAnnotations()[tideprojectv1alpha3.AnnotationSystemRollback] != "true" {
		return ctrl.Result{}, nil
	}

	var project tideprojectv1alpha3.Project
	if err := r.Get(ctx, client.ObjectKey{Namespace: exp.Namespace, Name: exp.Spec.ProjectRef}, &project); err != nil {
		if apierrors.IsNotFound(err) {
			return r.patchParentUnresolved(ctx, exp, reasonProjectNotFound,
				fmt.Sprintf("Project %q not found", exp.Spec.ProjectRef))
		}
		return ctrl.Result{}, err
	}

	// ApplyRollback persists project's spec revert AND exp.Status.RolledBackAt
	// via its own status patch (self-contained, mirrors ApplyPromotion) —
	// so exp already correctly reflects RolledBackAt server-side before the
	// annotation-consume patch below runs.
	message, err := ApplyRollback(ctx, r.Client, exp, &project)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("apply rollback: %w", err)
	}

	// Consume the one-shot rollback annotation via its OWN patch BEFORE the
	// terminal status write — same T-04-G2 ordering as the approve arm
	// above, via the local consumeAnnotation purity-contract helper (gates
	// package's own consumeKey is unexported; this mirrors its shape
	// exactly rather than duplicating a public export for one call site).
	newAnno := consumeAnnotation(exp, tideprojectv1alpha3.AnnotationSystemRollback)
	annoBase := exp.DeepCopy()
	exp.SetAnnotations(newAnno)
	if pErr := r.Patch(ctx, exp, client.MergeFrom(annoBase)); pErr != nil {
		return ctrl.Result{}, pErr
	}

	patch := client.MergeFrom(exp.DeepCopy())
	exp.Status.Phase = tideprojectv1alpha3.SystemExperimentPhaseRolledBack
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:    conditionRolledBack,
		Status:  metav1.ConditionTrue,
		Reason:  reasonRolledBackByUser,
		Message: message,
	})
	if err := r.Status().Patch(ctx, exp, patch); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// patchRejected stamps the SYS-01 reject path: Status.Phase =
// SystemExperimentPhaseRejected (TERMINAL — distinct from the D-05
// resumable-pause reject model Milestone/Phase/Plan use, since a
// SystemExperiment's evidence packet is never re-evaluated in place) with
// ExitReason set to the operator's own reject-annotation reason text, and
// the reject annotation consumed one-shot. No promotion is ever applied on
// this path — the candidate's evidence packet stays exactly as recorded by
// 55-05's reconcileRunning.
func (r *ExperimentReconciler) patchRejected(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment, reason string) (ctrl.Result, error) {
	// Terminal status write FIRST, annotation consume SECOND — the inverse
	// of the approve arm's consume-first ordering, deliberately: if the
	// consume patch below fails, the retry finds the phase already Rejected
	// and lands in Reconcile's terminal default arm — the operator's
	// decision is preserved. Consume-first lost the reject entirely when
	// the status write failed (annotation gone, CheckRejected false, the
	// experiment parked at AwaitingApproval with zero signal). The T-04-G2
	// replay defense is preserved by the phase itself: a replayed reject
	// annotation against the now-terminal phase is already a no-op.
	patch := client.MergeFrom(exp.DeepCopy())
	exp.Status.Phase = tideprojectv1alpha3.SystemExperimentPhaseRejected
	exp.Status.ExitReason = reason
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:    tideprojectv1alpha3.ConditionFailed,
		Status:  metav1.ConditionTrue,
		Reason:  tideprojectv1alpha3.ReasonRejectedByUser,
		Message: fmt.Sprintf("Rejected: %s", reason),
	})
	if err := r.Status().Patch(ctx, exp, patch); err != nil {
		return ctrl.Result{}, err
	}

	newAnno := gates.ConsumeReject(exp)
	annoBase := exp.DeepCopy()
	exp.SetAnnotations(newAnno)
	if err := r.Patch(ctx, exp, client.MergeFrom(annoBase)); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// consumeAnnotation mirrors internal/gates's unexported consumeKey exactly
// (same purity contract: returns a NEW map with key removed, never mutates
// obj) — duplicated rather than exported from gates for this one
// AnnotationSystemRollback call site.
func consumeAnnotation(obj client.Object, key string) map[string]string {
	src := obj.GetAnnotations()
	out := make(map[string]string, len(src))
	for k, v := range src {
		if k != key {
			out[k] = v
		}
	}
	return out
}

// patchManifestBlocked stamps the SYS-03 hard-block: Status.Phase =
// SystemExperimentPhaseManifestBlocked with a ReasonManifestIntersection
// condition naming the intersecting paths. TERMINAL — this experiment never
// dispatches; a new SystemExperiment (or a manifest-corrected candidate)
// must be created to retry.
func (r *ExperimentReconciler) patchManifestBlocked(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment, hits []string) (ctrl.Result, error) {
	patch := client.MergeFrom(exp.DeepCopy())
	exp.Status.Phase = tideprojectv1alpha3.SystemExperimentPhaseManifestBlocked
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:    tideprojectv1alpha3.ConditionFailed,
		Status:  metav1.ConditionTrue,
		Reason:  tideprojectv1alpha3.ReasonManifestIntersection,
		Message: fmt.Sprintf("candidate's declared ChangedPaths intersects the protected path set: %s", strings.Join(hits, ", ")),
	})
	if err := r.Status().Patch(ctx, exp, patch); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// patchModelUnconfigured stamps the benign no-model park (see step 5.b in
// reconcilePending and conditionProviderUnresolved's doc comment) and
// requeues so a later config fix self-heals the stall — the same posture as
// patchParentUnresolved below.
func (r *ExperimentReconciler) patchModelUnconfigured(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment) (ctrl.Result, error) {
	patch := client.MergeFrom(exp.DeepCopy())
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:   conditionProviderUnresolved,
		Status: metav1.ConditionTrue,
		Reason: reasonModelUnconfigured,
		Message: "no model resolves for the system evaluator dispatch: set Project.Spec.Subagent.Levels.Task.Model, " +
			"Project.Spec.Subagent.Model, or the chart's task-tier default model — the experiment dispatches on a later reconcile once one resolves",
	})
	if err := r.Status().Patch(ctx, exp, patch); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}

// patchParentUnresolved stamps the shared ConditionParentUnresolved
// vocabulary (api/v1alpha3/shared_types.go, reused per D-06 rather than
// duplicated) when CandidateRef or ProjectRef names an object that does not
// exist, and requeues so a later-created parent self-heals the stall.
func (r *ExperimentReconciler) patchParentUnresolved(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment, reason, message string) (ctrl.Result, error) {
	patch := client.MergeFrom(exp.DeepCopy())
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:    tideprojectv1alpha3.ConditionParentUnresolved,
		Status:  metav1.ConditionTrue,
		Reason:  reason,
		Message: message,
	})
	if err := r.Status().Patch(ctx, exp, patch); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}

// resolveExperimentAgentIdentity resolves the (name, email) pair
// unconditionally stamped on every dispatch Job (jobspec.go's own "uniform
// injection beats kind-discrimination" doctrine — the evaluator never
// commits, but BuildJobSpec injects the identity regardless). Precedence:
// Project.Spec.Git.{AgentName,AgentEmail} -> compiled default
// (pkggit.Default{AgentName,AgentEmail}). This is internal/controller's
// resolveAgentIdentity chain MINUS its Helm-chart tier: ExperimentDeps
// carries no helm-defaults field (55-04-PLAN.md's interfaces block fixes
// ExperimentDeps's shape), so only the two tiers reachable without
// importing internal/controller are honored here.
func resolveExperimentAgentIdentity(project *tideprojectv1alpha3.Project) (name, email string) {
	name = pkggit.DefaultAgentName
	email = pkggit.DefaultAgentEmail
	if project != nil && project.Spec.Git != nil {
		if project.Spec.Git.AgentName != "" {
			name = project.Spec.Git.AgentName
		}
		if project.Spec.Git.AgentEmail != "" {
			email = project.Spec.Git.AgentEmail
		}
	}
	return name, email
}

// systemExperimentInFlightCount counts active (non-terminal, non-deleting)
// Jobs in ns whose name carries the deterministic system-evaluator prefix,
// excluding excludeJobName (this experiment's own about-to-be-created Job
// name) — the ESC-04 cap-before-acquire, self-exclusion shape
// (level_verify.go's verifierInFlightCount precedent, generalized here to a
// name-prefix check per RESEARCH.md's "no fan-out dependency" governing
// decision: exactly one system-evaluator dispatch in flight at a time,
// namespace-wide, not per-project).
func systemExperimentInFlightCount(ctx context.Context, c client.Client, ns, excludeJobName string) (int, error) {
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs,
		client.InNamespace(ns),
		client.MatchingLabels{"tideproject.k8s/role": "verifier", "tideproject.k8s/level": "system"},
	); err != nil {
		return 0, err
	}
	n := 0
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if !strings.HasPrefix(job.Name, systemVerifierJobPrefix) {
			continue
		}
		if job.Name == excludeJobName {
			continue
		}
		if job.DeletionTimestamp != nil {
			continue
		}
		if !isSystemVerifierJobTerminal(job) {
			n++
		}
	}
	return n, nil
}

// isSystemVerifierJobTerminal mirrors task_controller.go's isJobTerminal
// exactly (duplicated rather than shared — that function is unexported in
// internal/controller).
func isSystemVerifierJobTerminal(job *batchv1.Job) bool {
	for _, c := range job.Status.Conditions {
		if c.Status == corev1.ConditionTrue && (c.Type == batchv1.JobComplete || c.Type == batchv1.JobFailed) {
			return true
		}
	}
	return false
}

// SetupWithManager wires the watch with Owns(&batchv1.Job{}) (the
// dispatched evaluator Job's completion re-triggers reconciliation), the
// AnnotationChangedPredicate self-watch (approve/reject/rollback
// annotations, landing in 55-05/55-06, must re-trigger reconcile — mirrors
// wave_controller.go's identical self-watch shape), the nsPred
// WatchNamespace predicate (AUTH-02), and MaxConcurrentReconciles.
func (r *ExperimentReconciler) SetupWithManager(mgr ctrl.Manager) error {
	nsPred := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		if r.WatchNamespace == "" {
			return true
		}
		return obj.GetNamespace() == r.WatchNamespace
	})
	annotationOnly := predicate.AnnotationChangedPredicate{}
	return ctrl.NewControllerManagedBy(mgr).
		For(&tideprojectv1alpha3.SystemExperiment{}).
		Owns(&batchv1.Job{}).
		Watches(
			&tideprojectv1alpha3.SystemExperiment{},
			handler.EnqueueRequestsFromMapFunc(func(_ context.Context, obj client.Object) []reconcile.Request {
				return []reconcile.Request{{NamespacedName: client.ObjectKeyFromObject(obj)}}
			}),
			builder.WithPredicates(annotationOnly),
		).
		WithEventFilter(nsPred).
		WithOptions(controller.Options{MaxConcurrentReconciles: r.MaxConcurrentReconciles}).
		Named("systemexperiment").
		Complete(r)
}
