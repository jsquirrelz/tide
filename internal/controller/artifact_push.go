/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package controller

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	tidemetrics "github.com/jsquirrelz/tide/internal/metrics"
)

// workspacesRoot is the manager-side mount point of the shared per-project
// workspace PVC (the tide-projects volumeMount in the chart's manager
// Deployment) — the same /workspaces/<projectUID>/workspace/... path
// convention stageEvidencePacket (task_controller.go) writes evidence
// packets through. Package variable so tests can point it at a temp dir.
var workspacesRoot = "/workspaces"

// taskFindingsProvenMissing reports whether the manager can PROVE the
// Task's verifier envelope dir exists on the shared PVC WITHOUT a
// findings.json (WR-05, Phase 53 code review). Two real skew shapes
// produce this state despite a recorded LastEvaluation: a verifier image
// predating the 53-11 findings writer (out.json + verdict written, no
// findings.json — the chart lets operators pin
// images.tideLanggraphVerifier.tag independently), and the deliberately
// tolerated write_findings OSError swallow (__main__.py). Because
// tide-push stays fail-closed (a staged task entry without findings.json
// hard-fails the ENTIRE cumulative push, boundary pushes included), a
// proven-missing entry must never be staged — the file will never appear
// (the verifier Job is complete), so staging it would freeze the
// project's whole push pipeline with no self-heal.
//
// Fail-open ONLY on unobservability: when the envelope dir itself cannot
// be statted (the manager has no PVC visibility — always true under
// envtest, same tolerated posture as stageEvidencePacket's write path)
// the Status-only taskFindingsStageable proxy stands unchanged. This is a
// skew-window narrowing on top of the fail-closed push, not a softening
// of it.
func taskFindingsProvenMissing(projectUID string, t *tideprojectv1alpha3.Task) bool {
	if projectUID == "" {
		return false
	}
	dir := filepath.Join(workspacesRoot, projectUID, "workspace", "envelopes", string(t.UID))
	if _, err := os.Stat(dir); err != nil {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, "findings.json"))
	return err != nil
}

// plannerMaterialized reports whether a level's planner has completed and its
// planning *.md envelope is GUARANTEED present on the shared PVC.
//
// Conservative by design (37-06). tide-push fails the ENTIRE cumulative push
// loud when any staged envelope lacks a *.md (37-02 D-03: "missing dir / no
// *.md -> reason artifact-stage-failed, nonzero exit, nothing pushed"). So
// over-including a still-planning level would poison EVERY other level's
// artifacts in that push. Under-inclusion, by contrast, self-heals — the next
// push carries the level once its status settles.
//
// The landed level enum reuses "Running" for BOTH planner-executing AND
// children-dispatching (see milestone/phase/plan controllers, which set
// Status.Phase="Running" at planner dispatch and again after approve). "Running"
// therefore cannot prove *.md presence and is deliberately excluded. Only the
// strictly-post-planner-completion states qualify:
//
//   - milestone / phase / plan: "AwaitingApproval" (parked at gate, planner done)
//     or "Succeeded".
//   - project: "Complete" (the project has no approve gate — D-02 auto-proceed —
//     so it is additionally admitted by the child-Milestone signal in
//     collectStageEnvelopes for early staging).
//
// NOTE (divergence from 37-06-PLAN): the plan's action text assumed a distinct
// "Planning-class" phase to exclude; the landed enum has no such phase and reuses
// "Running". The CONTRACT the plan cares about (cumulative map of planner-completed
// levels, before approve gates, single writer class) is what this predicate holds.
func plannerMaterialized(phase string) bool {
	switch phase {
	case tideprojectv1alpha3.LevelPhaseAwaitingApproval, tideprojectv1alpha3.LevelPhaseSucceeded, tideprojectv1alpha3.PhaseComplete:
		return true
	default:
		return false
	}
}

// taskFindingsStageable reports whether a Task's verifier findings are safe to
// stage onto the run branch (Finding 10 / 53-03; consumed by both this file's
// collectStageEnvelopes loop and plan 53-10's Task verdict-final push
// trigger, which MUST apply the identical eligibility check — this is the
// shared, named predicate the plan requires).
//
// Deliberately does NOT reuse plannerMaterialized: that predicate's phase
// vocabulary (AwaitingApproval/Succeeded/Complete keyed off PLANNER
// completion) doesn't fit a Task's verify-loop phase vocabulary, and reusing
// it would admit a pre-verify Succeeded Task (Task's "Running exit 0, no
// verification contract" path — OQ2) with no verdict at all.
//
// Verdict-final AND evaluation-recorded (supersedes RESEARCH Assumption A4's
// unguarded VerifyHalted arm): a Task qualifies only when BOTH hold —
//
//  1. Status.Phase is one of the three verdict-final phases: VerifyHalted
//     (the escalate-leg halt), Succeeded (an APPROVED verdict consumed via
//     markVerifiedSucceeded), or AwaitingApproval (the ESC-02 requireApproval
//     park — the operator needs the findings to decide `tide approve`,
//     mirroring plannerMaterialized already admitting AwaitingApproval for
//     the other four kinds). Verifying/Running (mid-loop) are excluded —
//     never stage mid-iteration.
//  2. Status.LoopStatus.LastEvaluation != nil. applyLoopStatus
//     (task_controller.go:2505-2530) sets LastEvaluation if-and-only-if
//     out.Verdict != nil — i.e. the verifier's own envelope was read AND
//     carried a parsed verdict. haltVerify calls applyLoopStatus
//     unconditionally on every halt leg (VerifierEnvelopeUnreadable,
//     VerifierVerdictMissing, VerifyBlocked, ...), so a VerifyHalted Task
//     whose verifier crashed before producing a verdict (an unreadable
//     envelope) still has a nil LastEvaluation and is excluded by guard (2)
//     alone. This guard is REQUIRED on every arm, VerifyHalted included: a
//     PVC envelope dir can exist (the executor's own out.json created it)
//     with no verdict ever recorded, and tide-push hard-fails the ENTIRE
//     cumulative push if any staged entry's dir lacks findings.json
//     (cmd/tide-push/main.go:1242-1252) — poisoning every other level's
//     artifacts in that push.
//
// uid->srcDir verified: entries key by the Task's own UID (t.UID below), and
// tide-push resolves srcDir as filepath.Join(cfg.Workspace, "envelopes",
// es.UID) (cmd/tide-push/main.go's stageEnvelopeArtifacts). The verifier Job
// dispatched for a Task (dispatchVerifier, task_controller.go:2164) is built
// with podjob.BuildOptions.Task = the same Task, and BuildJobSpec's
// JobKindVerifier branch derives its envelope dir from opts.Task.UID
// (internal/dispatch/podjob/jobspec.go) — so the Task's own UID is exactly
// the directory the verifier writes its envelope into. The mapping is
// correct as-is; no ENTRY-construction fix was needed.
//
// LastEvaluation-as-presence-proxy + the WR-05 disk check: the verifier's
// write_findings (cmd/tide-langgraph-verifier/verifier/__main__.py, T-53-28)
// writes findings.json iff a parseable verdict was assembled — the EXACT
// condition applyLoopStatus's LastEvaluation predicate reads through the
// role-aware ReadVerifierOut relay (out.Verdict != nil) — so disk presence
// tracks this predicate 1:1 in the common case. Two skew shapes remain
// (see taskFindingsProvenMissing above): a verifier image predating the
// 53-11 writer, and the deliberately tolerated write_findings OSError
// swallow. Every staging site (collectStageEnvelopes' task loop, the
// ensureTaskEntries union, and maybeTriggerTaskFindingsPush's trigger
// gate) therefore ALSO requires taskFindingsProvenMissing to be false:
// when the manager can observe the envelope dir on the shared PVC it must
// not stage an entry it can prove would poison the fail-closed push. When
// the PVC is not observable (envtest), this Status-only predicate alone
// governs — the tightest check expressible from Task.Status.
func taskFindingsStageable(t *tideprojectv1alpha3.Task) bool {
	if t.Status.LoopStatus.LastEvaluation == nil {
		return false
	}
	switch t.Status.Phase {
	case tideprojectv1alpha3.LevelPhaseVerifyHalted, tideprojectv1alpha3.LevelPhaseSucceeded, tideprojectv1alpha3.LevelPhaseAwaitingApproval:
		return true
	default:
		return false
	}
}

// collectStageEnvelopes builds the cumulative, deterministically-ordered
// <uid>:<kind>/<name> staging map of every planner-completed level in the
// Project's namespace (37-06 / DASH-02). Each entry maps a level's PVC-side
// envelope dir (keyed by UID) to its human-readable run-branch destination
// prefix <kind>/<name>, matching the layout contract plan 37-02 stages into
// .tide/planning/<kind>/<name>/.
//
// Listing idiom mirrors assembleProjectDepGraph (project_controller.go): the
// Project's Milestone/Phase/Plan/Task children are namespace-scoped (one
// Project per namespace), listed with client.InNamespace. Only
// planner-materialized levels (see plannerMaterialized) are included so the
// resulting push never stages an envelope that lacks a *.md; Tasks use the
// distinct taskFindingsStageable predicate (verdict-final + evaluation-
// recorded, Finding 10 / 53-03) so a task-kind entry never stages without a
// parsed verdict.
//
// The Project itself is included when its own planner has completed — proven by
// any materialized child Milestone (the reporter creates Milestones from the
// project planner's out.json, so their existence implies MILESTONE.md is on the
// PVC) or a Complete Project.
//
// Ordering is by (kind, name) so byte-identical restages are no-ops through the
// 37-02 clean-tree skip.
func collectStageEnvelopes(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project) ([]string, error) {
	if project == nil {
		return nil, nil
	}

	type entry struct{ kind, name, uid string }
	var entries []entry

	inNS := client.InNamespace(project.Namespace)

	var msList tideprojectv1alpha3.MilestoneList
	if err := c.List(ctx, &msList, inNS); err != nil {
		return nil, fmt.Errorf("list milestones: %w", err)
	}
	for i := range msList.Items {
		m := &msList.Items[i]
		if plannerMaterialized(m.Status.Phase) && m.Status.MilestoneReporterSpawnedUID != "" {
			entries = append(entries, entry{"milestone", m.Name, string(m.UID)})
		}
	}

	var phList tideprojectv1alpha3.PhaseList
	if err := c.List(ctx, &phList, inNS); err != nil {
		return nil, fmt.Errorf("list phases: %w", err)
	}
	for i := range phList.Items {
		p := &phList.Items[i]
		if plannerMaterialized(p.Status.Phase) && p.Status.PhaseReporterSpawnedUID != "" {
			entries = append(entries, entry{"phase", p.Name, string(p.UID)})
		}
	}

	// Plan 63-10 live finding (Rule 1 root fix): plannerMaterialized alone is
	// an UNSOUND signal for a Plan that skips planner decomposition entirely
	// — the conformance fixture's own directly-applied, hand-authored Plan
	// (a real, supported pattern: a Plan admitted with a pre-existing owned
	// Task, ValidationState stamped without ever dispatching a planner)
	// reaches Status.Phase=Succeeded via its OWNED TASK'S OWN ChildCount-
	// gated succession — a state transition entirely independent of planner
	// completion — yet plannerMaterialized(Status.Phase) alone can't tell
	// the two apart, since BOTH a genuinely-decomposed Plan and a hand-
	// authored one converge on the identical terminal phase. The result: a
	// hand-authored Plan gets swept into collectStageEnvelopes even though
	// NO planning *.md was ever written for it (handlePlannerJobCompletion
	// never spawns a reporter for it — confirmed live: a stray/rogue
	// plan-level dispatch CAN still fire against an already-Locked Plan
	// under "Levels.plan resolves for ANY plan-level dispatch", but its
	// completion is redundant once the Plan's real Task already drove it to
	// a terminal Phase, so no reporter Job is ever created), and
	// tide-push's fail-closed stage-envelopes check (T-37-02) correctly
	// refuses the ENTIRE cumulative push — silently blocking real code
	// integration too, since a single failed envelope poisons the whole
	// Job. PlanReporterSpawnedUID is the EXISTING durable marker
	// (plan_controller.go) stamped if-and-only-if a reporter Job was
	// actually spawned for this Plan — set only on a GENUINE planner
	// materialization, proving an artifact exists; sticky once set (never
	// cleared), so a legitimately re-planned Plan's earlier-attempt marker
	// still qualifies it. Requiring it here closes the false-positive
	// without touching the reporter-spawn gate itself (Rule 1: the spawn
	// logic's "don't re-materialize an already-childed Plan" behavior is
	// correct; the staging predicate trusting Status.Phase alone was the bug).
	var planList tideprojectv1alpha3.PlanList
	if err := c.List(ctx, &planList, inNS); err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	for i := range planList.Items {
		p := &planList.Items[i]
		if plannerMaterialized(p.Status.Phase) && p.Status.PlanReporterSpawnedUID != "" {
			entries = append(entries, entry{"plan", p.Name, string(p.UID)})
		}
	}

	var taskList tideprojectv1alpha3.TaskList
	if err := c.List(ctx, &taskList, inNS); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	for i := range taskList.Items {
		t := &taskList.Items[i]
		if taskFindingsStageable(t) && !taskFindingsProvenMissing(string(project.UID), t) {
			entries = append(entries, entry{"task", t.Name, string(t.UID)})
		}
	}

	// Project itself: its MILESTONE.md envelope exists once the project planner
	// completed. Any materialized child Milestone proves that (reporter output), and
	// a Complete project always qualifies. The project has no approve gate (D-02),
	// so early inclusion is a pure fidelity win — never a correctness risk.
	if project.Status.Phase == tideprojectv1alpha3.PhaseComplete || len(msList.Items) > 0 {
		entries = append(entries, entry{"project", project.Name, string(project.UID)})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].kind != entries[j].kind {
			return entries[i].kind < entries[j].kind
		}
		return entries[i].name < entries[j].name
	})

	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, stageEntry(e.kind, e.name, e.uid))
	}
	return out, nil
}

// stageEntry formats a single <uid>:<kind>/<name> staging-map entry (37-06
// layout contract). Shared by collectStageEnvelopes' List-derived entries and
// triggerArtifactPush's ensure-entry union (plan 53-10) so the two paths
// never diverge on entry shape.
func stageEntry(kind, name, uid string) string {
	return fmt.Sprintf("%s:%s/%s", uid, kind, name)
}

// ensureTaskEntries unions each ensure Task's own <uid>:task/<name> staging
// entry into envelopes, deduped against what's already present (plan 53-10).
// A Task's verdict-final status patch and the informer-cache-backed List
// collectStageEnvelopes just ran are not ordered with respect to each other —
// the just-patched Task that triggered THIS push may not yet be visible to
// that List. Without this union, a stale snapshot could push a cumulative map
// missing the exact Task the caller is trying to surface, and — because the
// push Job is single-flight — the frozen VerifyHalted project would never
// retry until some LATER level's boundary push happened to re-collect it.
// Callers that pass no ensure Tasks (the four existing planner-tier call
// sites) get back envelopes unchanged.
//
// projectUID feeds the same WR-05 taskFindingsProvenMissing gate the
// collector applies — an ensure entry whose envelope dir observably lacks
// findings.json would hard-fail the whole push and must never ride it.
func ensureTaskEntries(envelopes []string, projectUID string, ensure []*tideprojectv1alpha3.Task) []string {
	if len(ensure) == 0 {
		return envelopes
	}
	present := make(map[string]struct{}, len(envelopes))
	for _, e := range envelopes {
		present[e] = struct{}{}
	}
	for _, t := range ensure {
		if t == nil || taskFindingsProvenMissing(projectUID, t) {
			continue
		}
		entry := stageEntry("task", t.Name, string(t.UID))
		if _, ok := present[entry]; ok {
			continue
		}
		envelopes = append(envelopes, entry)
		present[entry] = struct{}{}
	}
	return envelopes
}

// candidateArtifactProvenMissing mirrors taskFindingsProvenMissing's shape
// (Phase 59 FAN-04 D-09/Task 1 fail-closed doctrine): true only when the
// manager can PROVE a generate-and-filter candidate sibling's own envelope
// dir exists on the shared PVC WITHOUT any planning *.md. Staging this
// candidate's round-entry anyway would hard-fail tide-push's
// stageEnvelopeArtifacts glob for the WHOLE cumulative push (cmd/tide-push/
// main.go's kind != "task" branch requires at least one *.md match) — the
// same class of poison-the-whole-push failure taskFindingsProvenMissing
// guards task-kind entries against.
//
// Fail-open ONLY on unobservability: when the dir cannot be read at all (no
// PVC visibility — always true under envtest, same posture as
// taskFindingsProvenMissing) this returns false so a genuinely-unreachable
// PVC never falsely excludes a candidate that IS recoverable.
func candidateArtifactProvenMissing(projectUID string, sibling *tideprojectv1alpha3.Task) bool {
	if projectUID == "" {
		return false
	}
	dir := filepath.Join(workspacesRoot, projectUID, "workspace", "envelopes", string(sibling.UID))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false // unobservable — fail-open, mirrors taskFindingsProvenMissing
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			return false // has a planning *.md on disk — not missing
		}
	}
	return true // dir exists, no *.md anywhere — provably missing
}

// ensureRoundEntries builds the Phase 59 FAN-04 D-09/D-10 per-candidate
// staging-map entries for a generate-and-filter round: every sibling's own
// EXISTING envelope dir — its real committed *.md + children/*.json, zero
// new PVC writes (D-10: "marginal cost near zero since the bytes already
// exist") — is staged under round/<roundName>/candidate-<index>, mirroring
// ensureTaskEntries' shape and applying the SAME fail-closed "never stage if
// unrecoverable" rule via candidateArtifactProvenMissing. Entries are sorted
// by candidate index for deterministic restages (mirrors
// collectStageEnvelopes' own sort.Slice discipline).
func ensureRoundEntries(projectUID, roundName string, siblings []tideprojectv1alpha3.Task) []string {
	type indexed struct {
		index int
		entry string
	}
	pairs := make([]indexed, 0, len(siblings))
	for i := range siblings {
		s := &siblings[i]
		if candidateArtifactProvenMissing(projectUID, s) {
			continue
		}
		idx := filterTidepoolIndex(s)
		name := fmt.Sprintf("%s/candidate-%d", roundName, idx)
		pairs = append(pairs, indexed{index: idx, entry: stageEntry("round", name, string(s.UID))})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].index < pairs[j].index })

	entries := make([]string, len(pairs))
	for i, p := range pairs {
		entries[i] = p.entry
	}
	return entries
}

// buildArtifactStageMessage returns the commit message for an artifact-stage
// push, identifying it as a planner-artifact stage and the triggering level.
// Distinct from the four fixed D-B2 boundary shapes (buildCommitMessage) so
// operators can tell artifact-stage commits from boundary commits in the
// run-branch log.
func buildArtifactStageMessage(level string) string {
	return fmt.Sprintf("tide: stage planning artifacts (%s)", level)
}

// triggerArtifactPush dispatches the deterministic tide-push Job carrying the
// cumulative planner-artifact staging map (37-06 / DASH-02).
//
// It mirrors triggerBoundaryPush's guard chain closely — same push Job
// builder (buildPushJob), same git-writer labels, same PushOptions shape.
// Historically this trigger also shared triggerBoundaryPush's exact Job name
// (`tide-push-<project.UID>`), which the Phase 34 comment above described as
// serializing boundary and artifact pushes into ONE writer class (R-05) —
// that framing is SUPERSEDED by Phase 64.1 D-01: sharing one name let an
// artifact-only push (this function; no --integrate-task-branches) satisfy a
// later boundary-push trigger's single-flight existence check, silently
// starving the boundary push and letting a terminal push land with approved
// task commits missing from the run branch. As of Phase 64.1 Plan 02, this
// trigger owns its own name, artifactPushJobName (`tide-push-artifact-<project.UID>`),
// so the two push classes can no longer be mistaken for one another via a
// shared Job-existence check. Single-flight is now WITHIN the artifact class
// only; cross-class serialization against an in-flight boundary (or
// wave-integration) push is the D-02 in-flight-writer gate below, which
// returns errGitWriterBusy for the caller to requeue — mirroring
// triggerBoundaryPush's own gate exactly. The git-level write itself remains
// serialized regardless of either K8s-level gate — cmd/tide-push's own flock
// on tide-integrate.lock is what actually prevents two concurrent pushes from
// racing on the bare repo.
//
// Deliberate consequence, not a gap to "fix": artifact-class push Jobs are
// not observed by reconcileBoundaryPush's mid-run/terminal arms (those read
// exclusively through boundaryPushJobName), so an artifact push's landed
// headSHA no longer refreshes Status.Git.LastPushedSHA. This is safe and
// already-precedented — the wave-integration and genfilter/tournament push
// classes have always been unobserved the same way — and cmd/tide-push's own
// deriveEffectiveLease (main.go) refreshes a stale --force-with-lease anchor
// whenever the observed remote tip is already-integrated local history,
// failing closed only on genuine external divergence. Do not add mid-run
// observation of the artifact Job.
//
// Contract:
//   - nil / git-less project → silent skip (nil).
//   - empty tidePushImage → Info-logged skip (nil) — cannot create a Job with an
//     empty image.
//   - empty Status.Git.BranchName → skip (Open Q4): no run branch to push onto
//     yet; the parked-arm requeue (Task 2) retries until EnsureRunBranch stamps it.
//   - empty cumulative map → skip: nothing planner-completed yet.
//   - deterministic artifact-class push Job already exists → no-op nil
//     (single-flight within the artifact class; the cumulative map self-heals
//     on the next push).
//   - another git-writer Job (boundary or wave-integration) in flight →
//     errGitWriterBusy (D-02; requeue-not-skip, never races a second writer
//     onto the run branch).
//
// pvcName follows the triggerBoundaryPush contract: the caller's configured
// shared-PVC name (r.sharedPVCName()), empty falling back to
// defaultSharedPVCName.
//
// ensure (plan 53-10) is an optional, variadic set of Tasks whose own
// <uid>:task/<name> entry MUST ride this push even if collectStageEnvelopes'
// own List has not yet observed their status patch (see ensureTaskEntries).
// The four existing planner-tier callers pass nothing and are behaviorally
// unchanged; the Task verdict-final trigger (task_controller.go) passes the
// just-patched Task.
func triggerArtifactPush(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	project *tideprojectv1alpha3.Project,
	level string,
	tidePushImage string,
	pvcName string,
	helmDefaults ProviderDefaults,
	ensure ...*tideprojectv1alpha3.Task,
) error {
	logger := logf.FromContext(ctx)

	if project == nil {
		return nil
	}
	if project.Spec.Git == nil || project.Spec.Git.RepoURL == "" {
		return nil
	}
	if tidePushImage == "" {
		logger.Info("skipping artifact push: TidePushImage not configured", "level", level, "project", project.Name)
		return nil
	}
	if project.Status.Git.BranchName == "" {
		// Open Q4: no run branch yet → nothing to push onto. The parked-arm requeue
		// (Task 2) keeps retrying until EnsureRunBranch stamps Status.Git.BranchName.
		logger.Info("skipping artifact push: run branch not yet provisioned", "level", level, "project", project.Name)
		return nil
	}

	envelopes, err := collectStageEnvelopes(ctx, c, project)
	if err != nil {
		return fmt.Errorf("collect stage envelopes for %s artifact push: %w", level, err)
	}
	envelopes = ensureTaskEntries(envelopes, string(project.UID), ensure)
	if len(envelopes) == 0 {
		// Nothing planner-completed yet — no artifacts to stage.
		return nil
	}

	pushJobName := artifactPushJobName(project.UID)
	var existing batchv1.Job
	getErr := c.Get(ctx, types.NamespacedName{Name: pushJobName, Namespace: project.Namespace}, &existing)
	if getErr == nil {
		// Single-flight within the artifact class: an artifact push is
		// already in flight. The cumulative map self-heals on the next
		// push — nothing is lost.
		return nil
	}
	if !apierrors.IsNotFound(getErr) {
		return fmt.Errorf("get push job %s: %w", pushJobName, getErr)
	}

	// D-02 single-flight gate: exclude pushJobName itself (it does not exist
	// yet per the Get above, so this is belt-and-braces against a concurrent
	// create) and defer to any OTHER in-flight git-writer Job (boundary push
	// or wave-integration) rather than racing it onto the run branch.
	// Mirrors triggerBoundaryPush's own gate (boundary_push.go) exactly.
	inFlight, gwErr := gitWriterInFlightCount(ctx, c, project.Namespace, project.Name, pushJobName)
	if gwErr != nil {
		return fmt.Errorf("check git-writer in-flight count: %w", gwErr)
	}
	if inFlight > 0 {
		return errGitWriterBusy
	}

	agentName, agentEmail := resolveAgentIdentity(project, helmDefaults)
	pushOpts := PushOptions{
		TidePushImage:  tidePushImage,
		Branch:         project.Status.Git.BranchName,
		LastPushedSHA:  project.Status.Git.LastPushedSHA,
		CommitMessage:  buildArtifactStageMessage(level),
		LeaksConfigMap: project.Spec.Git.LeaksConfigRef,
		StageEnvelopes: envelopes,
		AgentName:      agentName,
		AgentEmail:     agentEmail,
	}
	if pvcName == "" {
		pvcName = defaultSharedPVCName
	}
	pushJob := buildPushJob(project, pvcName, pushOpts, scheme)
	// Override the deterministic name: buildPushJob bakes in
	// boundaryPushJobName, so the artifact-stage push must override it to
	// its own artifactPushJobName — the collision this trigger must never
	// again reintroduce (Phase 64.1 D-01).
	pushJob.Name = pushJobName
	if cErr := c.Create(ctx, pushJob); cErr != nil {
		if !apierrors.IsAlreadyExists(cErr) {
			return fmt.Errorf("create artifact push job: %w", cErr)
		}
		// AlreadyExists: idempotent success (single-flight race).
	}

	logger.Info("triggered artifact push", "level", level, "project", project.Name, "job", pushJobName, "envelopes", len(envelopes))
	tidemetrics.PushJobsTotal.WithLabelValues(project.Name, "artifact-stage").Inc()
	return nil
}
