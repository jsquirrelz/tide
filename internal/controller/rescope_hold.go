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

// rescope_hold.go — the `tide rescope` trigger (Phase 62 OVR-02): hold
// dispatch under the named node, kill its in-flight pods, stamp its
// existing direct children superseded-by-rescope, push the CLI-edited
// artifact, and re-dispatch that level's planner. D-05: Project through
// Plan are rescopable; Task has no planner beneath it and carries no
// RescopeMarker field at all — TaskReconciler is deliberately never wired.
//
// ConditionRescopeHold, once set here, is the durable signal 62-10's
// dispatch-gate chokepoint (checkOversightHolds) reads to hold everything
// under the node — this file only sets/clears it via reconcileRescope and
// rescopeSupersedeOnApproval (rescope_supersede.go); it does not itself gate
// dispatch anywhere.
package controller

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// rescopeParkMessage is the verbatim ApproveStrip rescope-park copy
// (62-UI-SPEC.md Component Contract 4 / T-62-08-04): the message every
// patch{Level}AwaitingApproval wrapper substitutes in when
// rescopeForcesApprovalPark fires, so the operator sees the supersede
// consequence before approving — destructive-consequence-before-copy is the
// house voice rule.
const rescopeParkMessage = "Re-plan parked — review the re-planned artifact above. " +
	"Approving replaces the old subtree: it will be culled and its unspent budget refunded."

// rescopeAccessor exposes the level-specific Spec.Rescope marker plus the
// RescopeAppliedRevision/RescopeSupersededRevision/Conditions/Phase/
// LoopStatus.Iteration status fields through one uniform surface, resolved
// via a type switch over the four rescopable kinds — D-05: Project through
// Plan. Task carries no RescopeMarker field at all and is excluded
// structurally (resolveRescopeAccessor returns nil for it).
type rescopeAccessor struct {
	marker             *tideprojectv1alpha3.RescopeMarker
	appliedRevision    *int64
	supersededRevision *int64
	conditions         *[]metav1.Condition
	phase              *string
	iteration          *int32
	level              string
}

// resolveRescopeAccessor returns node's rescopeAccessor, or nil for any kind
// that is not one of the four rescopable levels (mirrors cullMarkerSet's
// type-switch shape in cull_controller.go).
func resolveRescopeAccessor(node client.Object) *rescopeAccessor {
	switch v := node.(type) {
	case *tideprojectv1alpha3.Milestone:
		return &rescopeAccessor{
			marker: v.Spec.Rescope, appliedRevision: &v.Status.RescopeAppliedRevision,
			supersededRevision: &v.Status.RescopeSupersededRevision, conditions: &v.Status.Conditions,
			phase: &v.Status.Phase, iteration: &v.Status.LoopStatus.Iteration, level: "milestone",
		}
	case *tideprojectv1alpha3.Phase:
		return &rescopeAccessor{
			marker: v.Spec.Rescope, appliedRevision: &v.Status.RescopeAppliedRevision,
			supersededRevision: &v.Status.RescopeSupersededRevision, conditions: &v.Status.Conditions,
			phase: &v.Status.Phase, iteration: &v.Status.LoopStatus.Iteration, level: "phase",
		}
	case *tideprojectv1alpha3.Plan:
		return &rescopeAccessor{
			marker: v.Spec.Rescope, appliedRevision: &v.Status.RescopeAppliedRevision,
			supersededRevision: &v.Status.RescopeSupersededRevision, conditions: &v.Status.Conditions,
			phase: &v.Status.Phase, iteration: &v.Status.LoopStatus.Iteration, level: "plan",
		}
	case *tideprojectv1alpha3.Project:
		return &rescopeAccessor{
			marker: v.Spec.Rescope, appliedRevision: &v.Status.RescopeAppliedRevision,
			supersededRevision: &v.Status.RescopeSupersededRevision, conditions: &v.Status.Conditions,
			phase: &v.Status.Phase, iteration: &v.Status.LoopStatus.Iteration, level: "project",
		}
	default:
		return nil
	}
}

// checkRescopeHold returns true if node carries a ConditionRescopeHold=True
// condition. Nil-safe: a nil node, or a node kind with no RescopeMarker
// field, returns false. Mirrors checkBillingHalt's nil-safe reader shape
// (billing_halt.go).
func checkRescopeHold(node client.Object) bool {
	if node == nil {
		return false
	}
	acc := resolveRescopeAccessor(node)
	if acc == nil {
		return false
	}
	return meta.IsStatusConditionTrue(*acc.conditions, tideprojectv1alpha3.ConditionRescopeHold)
}

// rescopeForcesApprovalPark reports whether node has an outstanding rescope
// whose replacement has not yet been approved — i.e. a rescope has been
// requested (Spec.Rescope != nil) and Revision is strictly greater than
// RescopeSupersededRevision (D-62-08c). Called at each of the four
// planner-completion gate-policy hooks to override the resolved policy to
// approve, UNCONDITIONALLY — OVR-02's "never gate-config-dependent".
func rescopeForcesApprovalPark(node client.Object) bool {
	acc := resolveRescopeAccessor(node)
	if acc == nil || acc.marker == nil {
		return false
	}
	return acc.marker.Revision > *acc.supersededRevision
}

// reconcileRescope is the rescope trigger sequence. Returns held=true only
// while THIS reconcile pass is actively processing a not-yet-applied
// revision (either it just performed the hold/kill/stamp/push/dispatch-clear
// sequence, or it is waiting on a retriable step) — the caller should return
// res immediately rather than also falling through to its own dispatch path
// this pass. Once a revision is fully applied (RescopeAppliedRevision ==
// Spec.Rescope.Revision), held is false and the caller's normal dispatch
// path runs every subsequent reconcile — the freshly re-plans through to a
// park via rescopeForcesApprovalPark, exactly like an ordinary run.
// ConditionRescopeHold itself stays True in status the whole time (62-10
// reads it directly for the DESCENDANT dispatch hold; this return value is
// narrower and reconciler-local).
//
// Sequence (idempotent — safe to retry from any point after a crash, per the
// AppliedRevision-stamped-last discipline below):
//  1. stamp ConditionRescopeHold=True (skipped if already true).
//  2. stamp LabelSupersededByRescope on every EXISTING direct child.
//  3. kill in-flight Jobs owned by the node's ownership subtree.
//  4. non-Project levels: push the edited artifact to the run branch.
//  5. delete the node's own (any-state) deterministic planner Job for the
//     three "-1"-only-suffixed levels (milestone/phase/project) so a fresh
//     Create is not silently swallowed as AlreadyExists; Plan's own job name
//     already incorporates LoopStatus.Iteration, so step 6's bump alone
//     produces a fresh name there.
//  6. bump LoopStatus.Iteration, clear Status.Phase to "" so the caller's own
//     dispatch tail re-engages on a later reconcile, and stamp
//     RescopeAppliedRevision LAST.
func reconcileRescope(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	project *tideprojectv1alpha3.Project,
	node client.Object,
	level string,
	deps PlannerReconcilerDeps,
	sharedPVCName string,
) (held bool, res ctrl.Result, err error) {
	logger := logf.FromContext(ctx)

	acc := resolveRescopeAccessor(node)
	if acc == nil || acc.marker == nil {
		return false, ctrl.Result{}, nil
	}
	if acc.marker.Revision <= *acc.appliedRevision {
		// Already applied for this revision (or the hold is done and only
		// awaiting approval) — let the caller's own dispatch path run.
		return false, ctrl.Result{}, nil
	}
	if project == nil {
		// Project not yet resolvable — requeue and retry; nothing has been
		// mutated yet, so no partial-sequence cleanup is needed.
		return true, ctrl.Result{RequeueAfter: time.Second}, nil
	}

	revision := acc.marker.Revision

	// Step 1: stamp ConditionRescopeHold=True (idempotent — skip if already set).
	if !meta.IsStatusConditionTrue(*acc.conditions, tideprojectv1alpha3.ConditionRescopeHold) {
		base, ok := node.DeepCopyObject().(client.Object)
		if !ok {
			return true, ctrl.Result{}, fmt.Errorf("reconcileRescope: unexpected DeepCopyObject type %T", node)
		}
		patch := client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})
		meta.SetStatusCondition(acc.conditions, metav1.Condition{
			Type:   tideprojectv1alpha3.ConditionRescopeHold,
			Status: metav1.ConditionTrue,
			Reason: tideprojectv1alpha3.ReasonRescopeInProgress,
			Message: "Rescope in progress: dispatch under this node is held while the goal is re-planned. " +
				"Once the re-plan parks, approve to supersede the old subtree, or issue a new rescope to revise again.",
		})
		// T-62-08-03 adjacent: a fresh rescope must not carry forward a stale
		// ApprovedByUser/ResumedByUser condition recorded before the goal
		// changed — the gate-policy hook's alreadyApproved check
		// (milestone/phase/plan/project _controller.go) would otherwise
		// wrongly bypass the unconditional park this same revision requires.
		meta.RemoveStatusCondition(acc.conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused)
		if pErr := c.Status().Patch(ctx, node, patch); pErr != nil {
			return true, ctrl.Result{}, pErr
		}
	}

	// Step 2: stamp LabelSupersededByRescope on every existing direct child.
	if sErr := stampRescopeSupersededChildren(ctx, c, node, revision); sErr != nil {
		return true, ctrl.Result{}, sErr
	}

	// Step 3: kill in-flight Jobs owned by the node's OWNERSHIP subtree —
	// deliberately not the dependency closure cull_cascade.go walks: a
	// rescope invalidates what is UNDER the node, not what depends on it.
	subtreeUIDs, uErr := rescopeOwnershipSubtreeUIDs(ctx, c, project, node)
	if uErr != nil {
		return true, ctrl.Result{}, uErr
	}
	if _, kErr := killSubtreeJobs(ctx, c, project, subtreeUIDs); kErr != nil {
		return true, ctrl.Result{}, kErr
	}

	// Step 4: for non-Project levels, push the edited artifact to the run
	// branch BEFORE the re-planner dispatches — it must never read the
	// pre-edit text. Project's goal text is Spec.OutcomePrompt itself
	// (D-62-08e): no artifact staging step. A push failure requeues rather
	// than log-and-continue (unlike the parked-arm retry sites elsewhere),
	// since a rescope's whole point is the freshly edited text.
	if level != "project" {
		if apErr := triggerArtifactPush(ctx, c, scheme, project, level, deps.TidePushImage, sharedPVCName, deps.HelmProviderDefaults); apErr != nil {
			// errGitWriterBusy is normal serialization (Pitfall 7), not a
			// failure: another run-branch writer (boundary or wave-integration
			// push) is in flight and the D-02 gate deferred this one. Honor
			// the sentinel's contract with a short requeue — no Warning Event,
			// no reconcile error, no rate-limiter backoff. The IN-04a
			// escalation below is reserved for genuine push failures.
			if errors.Is(apErr, errGitWriterBusy) {
				logger.V(1).Info("rescope artifact push deferred: git-writer busy", "level", level, "node", node.GetName())
				return true, ctrl.Result{RequeueAfter: 5 * time.Second}, nil
			}
			// IN-04a: surface and back off. This used to log at Info and
			// requeue a flat 5s FOREVER — a persistently failing push (a wedged
			// git-writer, bad credentials) spun silently at 12 retries/minute
			// with nothing an operator watching Events or error metrics would
			// ever see. Returning the error hands the retry to
			// controller-runtime's rate limiter (exponential, capped) and puts
			// it on the reconcile-error metrics; the Warning Event names the
			// stall on the node itself. Still unbounded by design — a rescope's
			// whole point is the freshly edited text, so giving up would strand
			// the hold with stale text on disk.
			logger.Error(apErr, "rescope artifact push trigger failed; backing off and retrying", "level", level, "node", node.GetName())
			if deps.Recorder != nil {
				deps.Recorder.Eventf(node, corev1.EventTypeWarning, "RescopeArtifactPushFailed",
					"Could not stage the edited goal artifact for %s/%s: %v — dispatch stays held until it lands",
					level, node.GetName(), apErr)
			}
			return true, ctrl.Result{}, fmt.Errorf("rescope artifact push for %s/%s: %w", level, node.GetName(), apErr)
		}
	}

	// Step 5: clear the node's own deterministic planner Job so a fresh
	// dispatch is not silently swallowed as AlreadyExists.
	if level != "plan" {
		if dErr := deleteRescopePlannerJob(ctx, c, node, level); dErr != nil {
			return true, ctrl.Result{}, dErr
		}
	}

	// Step 6: re-dispatch the node's planner with an incremented loop
	// iteration (dispatchPlanRepair's precedent, plan_controller.go), then
	// stamp RescopeAppliedRevision LAST — a crash before this patch retries
	// the whole (idempotent) sequence from Step 1; a crash after it never
	// re-enters for this revision.
	base, ok := node.DeepCopyObject().(client.Object)
	if !ok {
		return true, ctrl.Result{}, fmt.Errorf("reconcileRescope: unexpected DeepCopyObject type %T", node)
	}
	patch := client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})
	*acc.iteration++
	*acc.phase = ""
	*acc.appliedRevision = revision
	if pErr := c.Status().Patch(ctx, node, patch); pErr != nil {
		return true, ctrl.Result{}, pErr
	}

	synthesizeOversightSpan(ctx, project, oversightEvent{
		Verb:     "rescope",
		NodeKind: level,
		NodeName: node.GetName(),
		Reason:   tideprojectv1alpha3.ReasonRescopeInProgress,
		At:       time.Now(),
	})

	return true, ctrl.Result{RequeueAfter: time.Second}, nil
}

// stampRescopeSupersededChildren stamps LabelSupersededByRescope=<revision>
// on every EXISTING direct child of node — Phases for a Milestone, Plans for
// a Phase, Tasks for a Plan, Milestones for a Project (D-62-08b). Children
// materialized by the fresh re-plan never see this call and so never carry
// the label. Idempotent: a child already stamped for THIS revision is
// skipped.
//
// CR-02: the skip matches the label's VALUE, not merely its presence.
// rescopeSupersededSeeds selects children whose label EQUALS the current
// revision string, so a presence-only skip stranded every earlier
// generation: rescope rev 1 stamps "1", the operator revises again before
// approving (ConditionRescopeHold's own message invites exactly that), rev 2
// skips the "1"-labeled children, and approving rev 2 culls only the
// "2"-labeled ones. The rev-1 children were then never culled, never
// refunded, and — nothing gates dispatch on the label itself — resumed
// running the moment the hold cleared. Re-stamping to the current revision
// keeps every superseded generation selectable by the one approval that
// replaces them all.
func stampRescopeSupersededChildren(ctx context.Context, c client.Client, node client.Object, revision int64) error {
	revStr := strconv.FormatInt(revision, 10)
	stamp := func(obj client.Object) error {
		if existing, already := obj.GetLabels()[owner.LabelSupersededByRescope]; already && existing == revStr {
			return nil
		}
		base, ok := obj.DeepCopyObject().(client.Object)
		if !ok {
			return fmt.Errorf("stampRescopeSupersededChildren: unexpected DeepCopyObject type %T", obj)
		}
		patch := client.MergeFrom(base)
		labels := obj.GetLabels()
		if labels == nil {
			labels = map[string]string{}
		}
		labels[owner.LabelSupersededByRescope] = revStr
		obj.SetLabels(labels)
		return c.Patch(ctx, obj, patch)
	}

	switch v := node.(type) {
	case *tideprojectv1alpha3.Milestone:
		var phases tideprojectv1alpha3.PhaseList
		if err := c.List(ctx, &phases, client.InNamespace(v.Namespace)); err != nil {
			return fmt.Errorf("list phases: %w", err)
		}
		for i := range phases.Items {
			if phases.Items[i].Spec.MilestoneRef != v.Name {
				continue
			}
			if err := stamp(&phases.Items[i]); err != nil {
				return err
			}
		}
	case *tideprojectv1alpha3.Phase:
		var plans tideprojectv1alpha3.PlanList
		if err := c.List(ctx, &plans, client.InNamespace(v.Namespace)); err != nil {
			return fmt.Errorf("list plans: %w", err)
		}
		for i := range plans.Items {
			if plans.Items[i].Spec.PhaseRef != v.Name {
				continue
			}
			if err := stamp(&plans.Items[i]); err != nil {
				return err
			}
		}
	case *tideprojectv1alpha3.Plan:
		// Deliberately a plain List + Spec.PlanRef filter, not
		// client.MatchingFields{taskPlanRefIndexKey: ...} — the field index
		// is registered at manager startup (suite_test.go/main.go) but not
		// on a bare fake client, and this Oversight-triggered path is not
		// hot enough to need it.
		var tasks tideprojectv1alpha3.TaskList
		if err := c.List(ctx, &tasks, client.InNamespace(v.Namespace)); err != nil {
			return fmt.Errorf("list tasks: %w", err)
		}
		for i := range tasks.Items {
			if tasks.Items[i].Spec.PlanRef != v.Name {
				continue
			}
			if err := stamp(&tasks.Items[i]); err != nil {
				return err
			}
		}
	case *tideprojectv1alpha3.Project:
		var milestones tideprojectv1alpha3.MilestoneList
		if err := c.List(ctx, &milestones, client.InNamespace(v.Namespace)); err != nil {
			return fmt.Errorf("list milestones: %w", err)
		}
		for i := range milestones.Items {
			if milestones.Items[i].Spec.ProjectRef != v.Name {
				continue
			}
			if err := stamp(&milestones.Items[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// rescopeOwnershipSubtreeUIDs returns node's own UID plus the UID of every
// CR transitively OWNED beneath it — Milestone->Phase->Plan->Task for a
// Milestone, Phase->Plan->Task for a Phase, Plan->Task for a Plan, and the
// full project inventory for a Project. Scoped to ownership, deliberately
// NOT the dependency closure cull_cascade.go walks: a rescope invalidates
// what is UNDER the node, not what depends on it.
func rescopeOwnershipSubtreeUIDs(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, node client.Object) (map[types.UID]struct{}, error) {
	uids := map[types.UID]struct{}{node.GetUID(): {}}

	var milestones tideprojectv1alpha3.MilestoneList
	if err := c.List(ctx, &milestones, client.InNamespace(project.Namespace)); err != nil {
		return nil, fmt.Errorf("list milestones: %w", err)
	}
	var phases tideprojectv1alpha3.PhaseList
	if err := c.List(ctx, &phases, client.InNamespace(project.Namespace)); err != nil {
		return nil, fmt.Errorf("list phases: %w", err)
	}
	var plans tideprojectv1alpha3.PlanList
	if err := c.List(ctx, &plans, client.InNamespace(project.Namespace)); err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(ctx, &tasks, client.InNamespace(project.Namespace), client.MatchingLabels{owner.LabelProject: project.Name}); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	var phaseNames, planNames map[string]struct{}
	switch v := node.(type) {
	case *tideprojectv1alpha3.Project:
		for i := range milestones.Items {
			uids[milestones.Items[i].UID] = struct{}{}
		}
		for i := range phases.Items {
			uids[phases.Items[i].UID] = struct{}{}
		}
		for i := range plans.Items {
			uids[plans.Items[i].UID] = struct{}{}
		}
		for i := range tasks.Items {
			uids[tasks.Items[i].UID] = struct{}{}
		}
		return uids, nil
	case *tideprojectv1alpha3.Milestone:
		phaseNames = map[string]struct{}{}
		for i := range phases.Items {
			if phases.Items[i].Spec.MilestoneRef == v.Name {
				uids[phases.Items[i].UID] = struct{}{}
				phaseNames[phases.Items[i].Name] = struct{}{}
			}
		}
		planNames = map[string]struct{}{}
		for i := range plans.Items {
			if _, ok := phaseNames[plans.Items[i].Spec.PhaseRef]; ok {
				uids[plans.Items[i].UID] = struct{}{}
				planNames[plans.Items[i].Name] = struct{}{}
			}
		}
	case *tideprojectv1alpha3.Phase:
		planNames = map[string]struct{}{}
		for i := range plans.Items {
			if plans.Items[i].Spec.PhaseRef == v.Name {
				uids[plans.Items[i].UID] = struct{}{}
				planNames[plans.Items[i].Name] = struct{}{}
			}
		}
	case *tideprojectv1alpha3.Plan:
		planNames = map[string]struct{}{v.Name: {}}
	default:
		return uids, nil
	}

	for i := range tasks.Items {
		if _, ok := planNames[tasks.Items[i].Spec.PlanRef]; ok {
			uids[tasks.Items[i].UID] = struct{}{}
		}
	}
	return uids, nil
}

// deleteRescopePlannerJob deletes the node's own deterministic planner Job —
// Milestone/Phase/Project's name is permanently suffixed "-1" (they never
// had a repair/attempt-increment concept before this plan) — so a fresh
// dispatch is not silently swallowed as AlreadyExists. Tolerates NotFound
// (already TTL-GC'd, or never created). Never called for level=="plan":
// Plan's own job name already incorporates LoopStatus.Iteration.
func deleteRescopePlannerJob(ctx context.Context, c client.Client, node client.Object, level string) error {
	var name string
	switch level {
	case "milestone":
		name = fmt.Sprintf("tide-milestone-%s-1", node.GetUID())
	case "phase":
		name = fmt.Sprintf("tide-phase-%s-1", node.GetUID())
	case "project":
		name = fmt.Sprintf("tide-project-%s-1", node.GetUID())
	default:
		return nil
	}
	background := metav1.DeletePropagationBackground
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: node.GetNamespace()}}
	if err := c.Delete(ctx, job, &client.DeleteOptions{PropagationPolicy: &background}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete planner job %s: %w", name, err)
	}
	return nil
}

// rescopeChildExcluded reports whether obj carries LabelSupersededByRescope
// — an old, rescope-superseded child that must stay held (D-01, "visible,
// inert") but must NOT count toward a level's "already authored, skip
// dispatch" idempotency guard (milestone/phase/plan _controller.go), or a
// fresh re-plan could never fire a new planner dispatch while the old
// subtree is still parked awaiting approval.
func rescopeChildExcluded(obj client.Object) bool {
	_, excluded := obj.GetLabels()[owner.LabelSupersededByRescope]
	return excluded
}
