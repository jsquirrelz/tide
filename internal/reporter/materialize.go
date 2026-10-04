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

// Package reporter contains the child-CRD materialization machinery used by
// the in-namespace reader Job (cmd/tide-reporter). It is intentionally
// import-safe from cmd binaries: the only dependencies are api/v1alpha3,
// pkg/dispatch, internal/owner, and the standard K8s client libraries —
// no internal/controller back-edge.
//
// MaterializeChildCRDs, ChildrenAlreadyMaterialized, and ChildKindAllowlist
// are lifted verbatim from internal/controller/dispatch_helpers.go (plan
// 09-04) to position the spec-parent-ref idempotency guard (cascade-9/10/11
// Pitfall 3) at the create-site — the reader Job IS the create-site under
// Option C. A runner-side mirror of ChildKindAllowlist stays as
// defense-in-depth wherever a runtime reads its own child-CRD handoff files —
// today that is cmd/tide-langgraph-verifier/verifier/childcrd.py (the
// anthropic-CLI runtime's own Go-side mirror was removed in Phase 63 D-02).
package reporter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	apimachineryvalidation "k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ErrStageAdmissionRequired prevents a legacy envelope from bypassing Stage
// manifest validation and revision sealing, including a misleading empty batch.
var ErrStageAdmissionRequired = errors.New("stage topology requires revision-sealed manifest admission")

// ValidateLegacyMaterializationParent guards every legacy materialization entry
// point. Stage-mode Projects and Stages must use the Stage admission protocol.
func ValidateLegacyMaterializationParent(parent metav1.Object) error {
	switch scope := parent.(type) {
	case *tideprojectv1alpha3.Project:
		if scope != nil && scope.Spec.TopologyMode.Effective() != tideprojectv1alpha3.TopologyModeLegacy {
			return ErrStageAdmissionRequired
		}
	case *tideprojectv1alpha3.Stage:
		return ErrStageAdmissionRequired
	}
	return nil
}

// maxSharedContextBytes is the etcd DoS guard for LLM-authored SharedContext
// blobs (T-20-03-01). etcd imposes a hard ~1.5 MiB per-object limit; curated
// wave-scoped summaries are expected to be ~300–700 tokens (~300–700 bytes),
// well within this cap. 64 KiB is a conservative ceiling that provides a large
// operational headroom above realistic use while remaining far below the etcd
// limit even when the blob is stamped onto N sibling child CRDs. Fail-closed:
// oversized input returns an error before any child CRD Create is attempted.
// See CONTEXT.md D-04 and RESEARCH.md Security Domain for rationale.
const maxSharedContextBytes = 64 * 1024

// ChildKindAllowlist is the T-308 mitigation gate: only these Kinds may
// pass through MaterializeChildCRDs. Anything else returns an error
// before any K8s API call is made. The set matches the five TIDE CRD
// Kinds; non-TIDE Kinds (Pod, ConfigMap, Job, etc.) MUST never reach
// server-side-create from a planner pod's emitted ChildCRDs envelope
// (subagent pod has zero K8s verbs per Phase 2 D-A4 — the envelope is
// the only channel from the subagent process into the cluster's typed
// CRD graph).
var ChildKindAllowlist = map[string]bool{
	"Milestone": true,
	"Phase":     true,
	"Plan":      true,
	"Task":      true,
	"Wave":      true,
}

// DefaultMaxShapeCeilingTask is the compiled-in tidepool fan-out ceiling
// MaterializeChildCRDs falls back to when nothing overrides
// MaxShapeCeilingTask (D-10: the gate must never silently disable). 56-04
// wires the manager to resolve+stamp TIDE_FANOUT_MAXSHAPE_TASK onto the
// reporter container from ResolveTidepoolRails; cmd/tide-reporter/main.go
// reads that env var back at process start and overrides MaxShapeCeilingTask
// before calling MaterializeChildCRDs.
const DefaultMaxShapeCeilingTask int32 = 5

// MaxShapeCeilingTask is the tidepool fan-out ceiling MaterializeChildCRDs
// enforces for Task-scoped tidepool blocks (D-10 leg 1: a planner-emitted
// shape over this ceiling is REJECTED before any Create, never clamped).
//
// Package-level rather than a MaterializeChildCRDs parameter: the function's
// two other callers — internal/controller/dispatch_helpers.go's thin
// delegate and test/integration/envtest's reporter suite — sit outside this
// plan's file boundary and must keep their existing 5-argument call
// signature unchanged. cmd/tide-reporter/main.go is the one caller that
// overrides this at process start; every other caller inherits
// DefaultMaxShapeCeilingTask.
var MaxShapeCeilingTask = DefaultMaxShapeCeilingTask

// ErrTidepoolShapeRejected is the errors.Is sentinel a caller (cmd/tide-
// reporter/main.go) matches to distinguish a D-10 leg-1 tidepool shape
// rejection from a generic materialization failure. Never returned bare —
// always wrapped by *TidepoolShapeRejectedError via Unwrap, which carries the
// structured child/requestedN/ceiling detail the reporter relays onto the
// parent CR's rejection annotation (56-04 turns it into a synthetic re-plan
// finding).
var ErrTidepoolShapeRejected = errors.New("materialize: tidepool shape rejected")

// ErrSupersededNameCollision is the CR-04 sentinel: a fresh re-plan child's
// name is already occupied by an old, rescope-superseded child that D-01
// deliberately keeps alive ("visible, inert"). errors.Is matches it through
// the wrapped error rejectChildNameCollision returns, so a caller can
// distinguish this poisoned-batch class from a generic create failure.
var ErrSupersededNameCollision = errors.New("materialize: fresh child name collides with a rescope-superseded child")

// ErrChildOwnershipCollision means a retained name belongs to a different or unknown parent.
var ErrChildOwnershipCollision = errors.New("materialize: child name has incompatible ownership")

// TidepoolShapeRejectedError carries the structured detail behind
// ErrTidepoolShapeRejected. errors.Is(err, ErrTidepoolShapeRejected) matches
// via Unwrap; errors.As unpacks this type for the Child/RequestedN/Ceiling
// fields the reporter marshals into the rejection annotation.
type TidepoolShapeRejectedError struct {
	// ChildName is the planner-authored name of the rejected tidepool child.
	ChildName string
	// RequestedN is the planner-requested tidepool width.
	RequestedN int32
	// Ceiling is the maxShape ceiling that was exceeded.
	Ceiling int32
}

func (e *TidepoolShapeRejectedError) Error() string {
	return fmt.Sprintf("materialize: tidepool shape for child %q requests n=%d, exceeding maxShape ceiling %d — rejecting whole batch (D-10: reject, never clamp)",
		e.ChildName, e.RequestedN, e.Ceiling)
}

func (e *TidepoolShapeRejectedError) Unwrap() error {
	return ErrTidepoolShapeRejected
}

// tidepoolProbe generically detects a "tidepool" JSON key on ANY child's raw
// spec, regardless of the child's Kind — Milestone/Phase/Plan/Wave specs have
// no Tidepool Go field, so a planner-authored tidepool block on one of those
// kinds would silently vanish under a typed json.Unmarshal into their real
// Spec struct. Probing generically first lets the pre-flight loop reject
// "tidepool on a non-Task Kind" (grow-per-consumer) before any Create.
type tidepoolProbe struct {
	Tidepool json.RawMessage `json:"tidepool,omitempty"`
}

// ChildrenAlreadyMaterialized reports whether the parent already has >=1
// child CRD of its expected child kind in the parent's namespace, matched
// by the parent-specRef field (Phase.spec.milestoneRef / Plan.spec.phaseRef /
// Task.spec.planRef / Milestone.spec.projectRef), with metav1.IsControlledBy
// as a belt-and-suspenders fallback.
//
// cascade-11: the cascade-10 spec-ref idempotency guard covered only the
// fresh-dispatch path (reconcilePlannerDispatch). The handleJobCompletion →
// MaterializeChildCRDs path was UNGUARDED, so a Milestone that dispatched its
// planner Job before its sibling Phase was visible (multi-doc kubectl apply
// race) would, on planner-Job completion, unconditionally materialize a
// spurious stub child subtree. Guarding dispatch is racy against not-yet-applied
// siblings; the guard must live at the race-free materialization point. The
// parent-specRef is set synchronously at child-apply time (race-free); ownerRef
// is set asynchronously by the child's reconciler, so IsControlledBy is only a
// fallback. This is the symmetric completion of the dispatch guards at
// milestone_controller.go:245 and phase_controller.go:206.
//
// 62-15: an EXISTING child carrying owner.LabelSupersededByRescope is
// excluded from this count — found live during 62-15 Task 2's own re-lap,
// this is the materialization-side twin of rescope_hold.go's
// rescopeChildExcluded (the reconciler-side dispatch guard, in
// internal/controller, which this package deliberately does not import —
// see the file doc comment). Without the exclusion, a Phase's rescope-
// triggered fresh planner dispatch would run to completion but its reporter
// Job could never materialize the new Plan: the OLD, superseded Plan is
// still visible with a matching specRef, so this guard read that alone as
// "already materialized" and silently dropped the fresh re-plan's own
// children forever — a rescoped node could hold its ConditionRescopeHold
// forever with dispatch never resuming. An old, rescope-superseded child
// stays visible and inert (D-01) but must never count as evidence a FRESH
// re-plan has already been materialized.
//
// bare-Project / genuine self-bootstrap is unaffected: at the first materialize
// the parent has 0 existing children of the expected kind — guard returns false
// — the genuine first child is materialized once; a later reconcile finds it by
// specRef — idempotent skip.
//
// parent must be one of *Project, *Milestone, *Phase, or *Plan. Any other type
// (or a List error) returns (false, err-or-nil) so the caller proceeds to
// materialize — fail-open preserves bare-Project bootstrap.
func ChildrenAlreadyMaterialized(ctx context.Context, c client.Client, parent metav1.Object, intended []string) (bool, error) {
	existing, err := existingChildNames(ctx, c, parent)
	if err != nil {
		return false, err
	}
	if len(existing) == 0 {
		// Fresh bootstrap (including bare-Project self-bootstrap): nothing to
		// be idempotent about.
		return false, nil
	}

	want := make(map[string]struct{}, len(intended))
	for _, n := range intended {
		want[n] = struct{}{}
	}

	// cascade-11 refusal, unchanged in effect: a live child this envelope does
	// NOT claim means the parent's real children came from somewhere else (the
	// multi-doc kubectl apply race). Authoring on top of them is exactly the
	// spurious stub subtree this guard exists to prevent, so report
	// already-materialized and let the caller skip.
	for _, n := range existing {
		if _, ours := want[n]; !ours {
			return true, nil
		}
	}

	// Every live child is one this envelope intends, so the only question left
	// is whether the previous run finished. A STRICT SUBSET means it did not —
	// the reporter died partway through its per-child Create loop — and the old
	// "≥1 child exists" test reported that truncated batch as complete, exited
	// 0, and left the remaining children uncreated with the parent polling
	// observed<expected forever. Proceed instead; MaterializeChildCRDs is
	// per-child AlreadyExists-idempotent, so the overlap is free.
	have := make(map[string]struct{}, len(existing))
	for _, n := range existing {
		have[n] = struct{}{}
	}
	for _, n := range intended {
		if _, present := have[n]; !present {
			return false, nil
		}
	}
	return true, nil
}

// existingChildNames returns the names of parent's live (non-rescope-superseded)
// children of its expected child kind. Membership is the parent-specRef field —
// set synchronously at child-apply time, so it is race-free — with
// metav1.IsControlledBy as a belt-and-suspenders fallback for the ownerRef the
// child's own reconciler sets asynchronously.
//
// An unknown parent type returns no names, which makes the caller fail open
// (proceed to materialize) and preserves bare-Project bootstrap.
func existingChildNames(ctx context.Context, c client.Client, parent metav1.Object) ([]string, error) {
	ns := parent.GetNamespace()
	name := parent.GetName()
	var names []string

	switch p := parent.(type) {
	case *tideprojectv1alpha3.Project:
		var children tideprojectv1alpha3.MilestoneList
		if err := c.List(ctx, &children, client.InNamespace(ns)); err != nil {
			return nil, fmt.Errorf("idempotency: list milestones: %w", err)
		}
		for i := range children.Items {
			if rescopeSupersededChild(&children.Items[i]) {
				continue
			}
			if children.Items[i].Spec.ProjectRef == name || metav1.IsControlledBy(&children.Items[i], p) {
				names = append(names, children.Items[i].Name)
			}
		}
	case *tideprojectv1alpha3.Milestone:
		var children tideprojectv1alpha3.PhaseList
		if err := c.List(ctx, &children, client.InNamespace(ns)); err != nil {
			return nil, fmt.Errorf("idempotency: list phases: %w", err)
		}
		for i := range children.Items {
			if rescopeSupersededChild(&children.Items[i]) {
				continue
			}
			if children.Items[i].Spec.MilestoneRef == name || metav1.IsControlledBy(&children.Items[i], p) {
				names = append(names, children.Items[i].Name)
			}
		}
	case *tideprojectv1alpha3.Phase:
		var children tideprojectv1alpha3.PlanList
		if err := c.List(ctx, &children, client.InNamespace(ns)); err != nil {
			return nil, fmt.Errorf("idempotency: list plans: %w", err)
		}
		for i := range children.Items {
			if rescopeSupersededChild(&children.Items[i]) {
				continue
			}
			if children.Items[i].Spec.PhaseRef == name || metav1.IsControlledBy(&children.Items[i], p) {
				names = append(names, children.Items[i].Name)
			}
		}
	case *tideprojectv1alpha3.Plan:
		var children tideprojectv1alpha3.TaskList
		if err := c.List(ctx, &children, client.InNamespace(ns)); err != nil {
			return nil, fmt.Errorf("idempotency: list tasks: %w", err)
		}
		for i := range children.Items {
			if rescopeSupersededChild(&children.Items[i]) {
				continue
			}
			if children.Items[i].Spec.PlanRef == name || metav1.IsControlledBy(&children.Items[i], p) {
				names = append(names, children.Items[i].Name)
			}
		}
	}
	return names, nil
}

// rescopeSupersededChild reports whether obj carries
// owner.LabelSupersededByRescope — an old, rescope-superseded child
// (D-01: visible, inert, but never evidence a fresh re-plan is already
// materialized). Duplicates rescope_hold.go's rescopeChildExcluded rather
// than importing internal/controller (this package's file doc comment: "no
// internal/controller back-edge").
func rescopeSupersededChild(obj metav1.Object) bool {
	_, excluded := obj.GetLabels()[owner.LabelSupersededByRescope]
	return excluded
}

// stampParentRef overrides the child's parent-reference spec field with the
// authoritative name of the parent the reporter is actually creating it under.
//
// defect #17: the planner LLM authors the parent-ref as free text and can
// mis-number it (observed live: a Phase authored under
// Milestone/milestone-01-time-formatting carried spec.milestoneRef=
// "milestone-02-time-formatting"). The phase controller resolves the parent
// via spec.milestoneRef → NotFound → silent infinite requeue, wedging the whole
// subtree. The reporter already knows the real parent (it sets the ownerRef to
// it via EnsureOwnerRef); the parent-ref is load-bearing (field-indexed:
// taskPlanRefIndexKey on .spec.planRef; idempotency guards match by
// milestoneRef/phaseRef/planRef/projectRef) so it must be CORRECT, not removed.
// Stamping it from the real parent name — overriding whatever the LLM authored —
// prevents the entire mismatched-parent-ref class at the create site, the same
// way ownerRef is already authoritative rather than LLM-trusted.
func stampParentRef(obj client.Object, parentName string) {
	switch o := obj.(type) {
	case *tideprojectv1alpha3.Milestone:
		o.Spec.ProjectRef = parentName
	case *tideprojectv1alpha3.Phase:
		o.Spec.MilestoneRef = parentName
	case *tideprojectv1alpha3.Plan:
		o.Spec.PhaseRef = parentName
	case *tideprojectv1alpha3.Task:
		o.Spec.PlanRef = parentName
		// Wave has no parent-ref spec field (it is derived, not declared) —
		// nothing to stamp.
	}
}

// MaterializeChildCRDs server-side-creates child CRDs from
// EnvelopeOut.ChildCRDs.
//
// Each child is allocated to its concrete *tideprojectv1alpha3 pointer
// based on Kind (only the allowlist-approved Kinds advance to creation —
// T-308 mitigation). The child's Spec is decoded from child.Spec.Raw via
// json.Unmarshal directly into the typed Spec field. ObjectMeta.Name is
// child.Name; Namespace is the parent's namespace. OwnerRef is set via
// internal/owner.EnsureOwnerRef (which enforces same-namespace per
// Pitfall 23 and sets Controller=true / BlockOwnerDeletion=true). The
// child's parent-reference spec field is stamped from the real parent name
// (defect #17) — the LLM-authored value is never trusted.
//
// AlreadyExists on Create is treated as idempotent success (mirrors
// Phase 2 task_controller.go:397-403 SUB-03 / Pitfall F watch-lag race
// handling). Any other error short-circuits the loop and returns —
// callers should patch their parent's Status.Phase=Failed.
//
// opts (Phase 59 Plan 13) is threaded straight down into ExpandTidepool for
// a Task child carrying a tidepool block — see WithPromptWriter. Every
// pre-59-13 caller passes zero opts and is byte-identical.
func MaterializeChildCRDs(ctx context.Context, c client.Client, scheme *runtime.Scheme, parent metav1.Object, children []pkgdispatch.ChildCRDSpec, opts ...ExpandTidepoolOption) error {
	if err := ValidateLegacyMaterializationParent(parent); err != nil {
		return err
	}
	// Pre-flight: enforce Kind allowlist + tidepool shape rails BEFORE any K8s
	// API call. Any violation aborts the WHOLE batch (planner contract
	// violation — the envelope is poisoned; refuse to materialize any of it).
	for _, child := range children {
		if !ChildKindAllowlist[child.Kind] {
			return fmt.Errorf("MaterializeChildCRDs: kind %q not in allowlist (allowed: Milestone, Phase, Plan, Task, Wave); refusing to create — T-308 mitigation", child.Kind)
		}
		// T-20-03-01: reject oversized SharedContext before any Create (etcd DoS guard).
		// maxSharedContextBytes (64 KiB) is a conservative ceiling well below etcd's
		// ~1.5 MiB per-object limit; curated wave-scoped blobs are expected ~300–700 bytes.
		if len(child.SharedContext) > maxSharedContextBytes {
			return fmt.Errorf("MaterializeChildCRDs: child %q SharedContext size %d bytes exceeds maxSharedContextBytes (%d); refusing to create — T-20-03-01 etcd DoS guard", child.Name, len(child.SharedContext), maxSharedContextBytes)
		}

		// Phase 63 plan 63-14 (T-63-14-02/T-63-14-04/T-63-14-05): the same
		// batch-poisoning posture as the Kind allowlist and tidepool shape
		// checks above, applied to the new model-authored inline Prompt
		// field. Every check here aborts the WHOLE batch before any Create.
		if child.Prompt != "" {
			// T-63-14-04 (Spoofing): a non-Task Kind has nowhere to stamp an
			// inline prompt — TaskSpec is the only spec type with a
			// PromptPath destination.
			if child.Kind != "Task" {
				return fmt.Errorf("MaterializeChildCRDs: child %q kind %q carries a non-empty Prompt; inline prompts are Task-scoped only", child.Name, child.Kind)
			}
			// T-63-14-04 (Spoofing): a Task carrying BOTH SourcePath and
			// Prompt has an ambiguous origin — neither shipped producer
			// (the CLI subagent's SourcePath-stamping PVC read, or the
			// LangGraph planner's inline Prompt emission) emits both, so any
			// such envelope is poisoned by construction.
			if child.SourcePath != "" {
				return fmt.Errorf("MaterializeChildCRDs: child %q carries BOTH SourcePath and Prompt — ambiguous origin, refusing the whole batch", child.Name)
			}
			// T-63-14-02 (Denial of Service): same 64 KiB ceiling as
			// SharedContext above, enforced on UTF-8 bytes.
			if len(child.Prompt) > maxSharedContextBytes {
				return fmt.Errorf("MaterializeChildCRDs: child %q Prompt size %d bytes exceeds maxSharedContextBytes (%d); refusing to create — T-63-14-02 etcd DoS guard", child.Name, len(child.Prompt), maxSharedContextBytes)
			}
		}

		// Phase 56 FAN-01/FAN-02 (D-10 leg 1): a tidepool block is Task-scoped
		// only (T-56-03-02) and must carry a Reduce and a shape within
		// MaxShapeCeilingTask. Probe generically first — Milestone/Phase/Plan/
		// Wave specs have no Tidepool Go field, so a typed decode would
		// silently swallow a planner-authored tidepool block on the wrong Kind.
		var probe tidepoolProbe
		if err := json.Unmarshal(child.Spec.Raw, &probe); err != nil {
			return fmt.Errorf("MaterializeChildCRDs: unmarshal %q tidepool probe: %w", child.Name, err)
		}
		if len(probe.Tidepool) == 0 || string(probe.Tidepool) == "null" {
			continue // no tidepool block — ordinary child, nothing to validate.
		}
		if child.Kind != "Task" {
			return fmt.Errorf("MaterializeChildCRDs: tidepool block on non-Task kind %q rejected for child %q — tidepool is Task-scoped only (T-56-03-02)", child.Kind, child.Name)
		}
		var tp tideprojectv1alpha3.TidepoolSpec
		if err := json.Unmarshal(probe.Tidepool, &tp); err != nil {
			return fmt.Errorf("MaterializeChildCRDs: unmarshal %q tidepool spec: %w", child.Name, err)
		}
		if tp.Reduce == nil {
			return fmt.Errorf("MaterializeChildCRDs: tidepool for child %q has a nil reduce — an unreducible group is rejected", child.Name)
		}
		if tp.N > MaxShapeCeilingTask {
			return &TidepoolShapeRejectedError{ChildName: child.Name, RequestedN: tp.N, Ceiling: MaxShapeCeilingTask}
		}
	}

	for _, child := range children {
		members, err := buildChildMembers(child, opts...)
		if err != nil {
			return err
		}

		for _, obj := range members {
			obj.SetNamespace(parent.GetNamespace())

			// defect #17: stamp the parent-ref from the REAL parent, overriding the
			// LLM-authored value, before EnsureOwnerRef. ownerRef and parent-ref now
			// agree on the same authoritative parent.
			stampParentRef(obj, parent.GetName())

			// D-01 (CUTS-01): stamp the canonical project label from the parent at
			// create-site. Fail-open when the parent has no project label (StampProjectLabel
			// is a no-op on empty string — RESEARCH Pitfall 1).
			// 15-WR-03: *Project special-case — a Project does not carry
			// tideproject.k8s/project pointing at itself, so resolve the project
			// name from parent.GetName() when the parent IS a Project.
			projectName := parent.GetLabels()[owner.LabelProject]
			projectUID := parent.GetLabels()[owner.LabelProjectUID]
			if _, isProject := parent.(*tideprojectv1alpha3.Project); isProject {
				projectName = parent.GetName()
				projectUID = string(parent.GetUID())
			}
			owner.StampProjectLabel(obj, projectName)
			// The identity anchor propagates by inheritance exactly like the name
			// label: children of a Project get its real UID; children of any lower
			// level carry the parent's own anchor forward. A parent without one
			// (legacy) leaves the child unanchored — never guess from a name.
			owner.StampProjectUIDLabel(obj, projectUID)

			if err := owner.EnsureOwnerRef(obj, parent, scheme); err != nil {
				return fmt.Errorf("MaterializeChildCRDs: ensure owner ref on %s/%s: %w", child.Kind, obj.GetName(), err)
			}

			if err := c.Create(ctx, obj); err != nil {
				if !apierrors.IsAlreadyExists(err) {
					return fmt.Errorf("MaterializeChildCRDs: create %s/%s: %w", child.Kind, obj.GetName(), err)
				}
				// AlreadyExists is idempotent only for a non-superseded child
				// with the intended immutable controller owner. This applies
				// to expanded tidepool members (siblings + reduce) too.
				if cErr := rejectChildNameCollision(ctx, c, obj, child.Kind); cErr != nil {
					return cErr
				}
			}
		}
	}
	return nil
}

// rejectChildNameCollision inspects whatever object already occupies
// obj's name after an AlreadyExists Create, and refuses the whole batch when
// that occupant is an old, rescope-superseded child.
//
// Rescope-superseded children are deliberately never deleted — they stay
// "visible, inert" until the operator approves the replacement (D-01). The
// 62-15 fix let the reporter BATCH proceed when only superseded children
// exist (ChildrenAlreadyMaterialized), but per-object collisions still fell
// through to the blanket AlreadyExists-is-idempotent-success swallow: a
// fresh re-plan emitting a child with a superseded child's name created
// NOTHING, the old object then satisfied the parent's idempotency guards as
// if it were the fresh child, and at approval the supersede cascade culled
// it by label. That unit of re-planned work was permanently lost, its name
// occupied forever (every reporter re-run hits the same AlreadyExists), and
// nothing surfaced the loss. Collision is likely at the Plan level, where
// task names follow a deterministic task-NN convention, and plausible at
// higher levels where a revision keeps most child names.
//
// Fail-closed and loud — the same posture as this function's other planner-
// contract violations (Kind allowlist, tidepool shape), which also poison
// the whole batch. Renaming the fresh child behind the planner's back was
// rejected: every spec.dependsOn edge in the same envelope references the
// original names, so a suffix would silently break the declared DAG.
//
// A non-superseded occupant is idempotent only when its immutable controller
// owner matches the intended parent. Read failures require retry, including
// deletion between Create and Get; no missing child counts as materialized.
func rejectChildNameCollision(ctx context.Context, c client.Client, obj client.Object, kind string) error {
	// DeepCopyObject yields a fresh object of the same concrete type; the Get
	// overwrites every field, so no state from the un-created obj survives.
	existing, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return fmt.Errorf("MaterializeChildCRDs: unexpected DeepCopyObject type %T for %s/%s", obj, kind, obj.GetName())
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(obj), existing); err != nil {
		return fmt.Errorf("MaterializeChildCRDs: inspect existing %s/%s after AlreadyExists: %w", kind, obj.GetName(), err)
	}
	if !rescopeSupersededChild(existing) {
		expected, actual := metav1.GetControllerOf(obj), metav1.GetControllerOf(existing)
		if expected == nil || expected.UID == "" || actual == nil || actual.UID != expected.UID || actual.Kind != expected.Kind || actual.Name != expected.Name || actual.APIVersion != expected.APIVersion {
			return fmt.Errorf("MaterializeChildCRDs: existing %s/%s does not have the intended controller owner: %w", kind, obj.GetName(), ErrChildOwnershipCollision)
		}
		if wanted, found := obj.GetLabels()[owner.LabelProjectUID], existing.GetLabels()[owner.LabelProjectUID]; wanted != "" && found != "" && wanted != found {
			return fmt.Errorf("MaterializeChildCRDs: existing %s/%s has a conflicting Project UID: %w", kind, obj.GetName(), ErrChildOwnershipCollision)
		}
		return nil
	}
	return fmt.Errorf(
		"MaterializeChildCRDs: fresh child %s/%s collides with a rescope-superseded child of the same name "+
			"(label %s=%q); refusing the whole batch rather than silently dropping the re-planned work — "+
			"re-run the rescope with a distinct child name: %w",
		kind, obj.GetName(), owner.LabelSupersededByRescope,
		existing.GetLabels()[owner.LabelSupersededByRescope], ErrSupersededNameCollision,
	)
}

// buildChildMembers decodes one ChildCRDSpec into the client.Object(s) that
// must be created for it. The common case returns a single-element slice
// (Name already set to child.Name). A Task child carrying a valid tidepool
// block (Spec.Tidepool != nil — pre-flight already validated shape/Kind/
// Reduce above) expands into N sibling Task objects plus one reduce Task
// object via expandTidepool (D-02/D-03) instead of the single ordinary
// object — extending the existing per-Kind decode, never forking a parallel
// materialization path.
func buildChildMembers(child pkgdispatch.ChildCRDSpec, opts ...ExpandTidepoolOption) ([]client.Object, error) {
	switch child.Kind {
	case "Milestone":
		ms := &tideprojectv1alpha3.Milestone{}
		if err := json.Unmarshal(child.Spec.Raw, &ms.Spec); err != nil {
			return nil, fmt.Errorf("MaterializeChildCRDs: unmarshal Milestone %q spec: %w", child.Name, err)
		}
		// D-05/D-07: stamp the parent-curated blob byte-identically (mirrors
		// tk.Spec.PromptPath = child.SourcePath at the Task branch below).
		ms.Spec.SharedContext = child.SharedContext
		ms.SetName(child.Name)
		return []client.Object{ms}, nil
	case "Phase":
		ph := &tideprojectv1alpha3.Phase{}
		if err := json.Unmarshal(child.Spec.Raw, &ph.Spec); err != nil {
			return nil, fmt.Errorf("MaterializeChildCRDs: unmarshal Phase %q spec: %w", child.Name, err)
		}
		// D-05/D-07: stamp SharedContext byte-identically onto the Phase spec.
		ph.Spec.SharedContext = child.SharedContext
		ph.SetName(child.Name)
		return []client.Object{ph}, nil
	case "Plan":
		pl := &tideprojectv1alpha3.Plan{}
		if err := json.Unmarshal(child.Spec.Raw, &pl.Spec); err != nil {
			return nil, fmt.Errorf("MaterializeChildCRDs: unmarshal Plan %q spec: %w", child.Name, err)
		}
		// D-05/D-07: stamp SharedContext byte-identically onto the Plan spec.
		pl.Spec.SharedContext = child.SharedContext
		pl.SetName(child.Name)
		return []client.Object{pl}, nil
	case "Task":
		tk := &tideprojectv1alpha3.Task{}
		if err := json.Unmarshal(child.Spec.Raw, &tk.Spec); err != nil {
			return nil, fmt.Errorf("MaterializeChildCRDs: unmarshal Task %q spec: %w", child.Name, err)
		}
		if child.Prompt != "" {
			// Phase 63 plan 63-14: an ordinary (non-rung) plan-level
			// LangGraph planner has no worktree/file-write tool, so it
			// cannot populate SourcePath the way the CLI subagent (a PVC
			// file read) or a rung-marked write-capable sibling can. It
			// instead carries its Task child's complete executor
			// instruction INLINE on the envelope (child.Prompt); the
			// orchestrator — never the model — decides where that content
			// lands on disk and writes it BEFORE this Task is ever Created,
			// so a Task never exists pointing at a file that does not.
			//
			// T-63-14-01 (Tampering): child.Name becomes a filesystem path
			// segment below — validate it as a DNS-1123 subdomain (the same
			// character class Kubernetes itself requires of the name) and
			// refuse anything else BEFORE composing the path.
			// FilesystemPromptWriter's own empty/absolute/".."-escape
			// rejection and under-root resolution check stay as the second
			// line of defense.
			if errs := apimachineryvalidation.IsDNS1123Subdomain(child.Name); len(errs) > 0 {
				return nil, fmt.Errorf("MaterializeChildCRDs: child %q name is not a safe DNS-1123 subdomain for an inline-prompt artifact path segment: %s", child.Name, strings.Join(errs, "; "))
			}
			cfg := &expandTidepoolConfig{}
			for _, opt := range opts {
				opt(cfg)
			}
			// T-63-14-05 (Denial of Service): a caller with no PVC access
			// (the Manager) supplies no promptWriter/childPromptDir at all —
			// fail closed here rather than silently materializing a Task
			// whose PromptPath was never written (the empty-PromptPath
			// class defect #10b already guards against for the SourcePath
			// shape).
			if cfg.promptWriter == nil || cfg.childPromptDir == "" {
				return nil, fmt.Errorf("MaterializeChildCRDs: child %q carries an inline Prompt but no promptWriter/childPromptDir is configured — refusing to create a Task pointing at an unwritten prompt artifact", child.Name)
			}
			artifactPath := fmt.Sprintf("%s/%s.json", strings.TrimSuffix(cfg.childPromptDir, "/"), child.Name)
			content, mErr := json.Marshal(promptArtifactFile{Spec: promptArtifactSpec{Prompt: child.Prompt}})
			if mErr != nil {
				return nil, fmt.Errorf("MaterializeChildCRDs: marshal inline prompt artifact for child %q: %w", child.Name, mErr)
			}
			// The write happens BEFORE SetName/Create below so a Task never
			// exists pointing at a file that does not. Content is
			// deterministic from child.Prompt, so a retry rewrites
			// identical bytes — mirroring PromptWriter's own idempotency
			// note; a concurrent reconcile losing the create race just
			// re-writes the same artifact harmlessly.
			if wErr := cfg.promptWriter(artifactPath, string(content)); wErr != nil {
				return nil, fmt.Errorf("MaterializeChildCRDs: write inline prompt artifact for child %q to %q: %w", child.Name, artifactPath, wErr)
			}
			tk.Spec.PromptPath = artifactPath
		} else {
			// Wire the executor instruction artifact (defect #10b): the prompt is
			// NOT inline on the Task spec — it lives at .spec.prompt inside the
			// originating children/<name>.json on the PVC. The subagent stamped
			// that file's workspace-relative path onto child.SourcePath; copy it to
			// PromptPath so the controller reads the prompt fresh at each dispatch.
			// PromptPath is required (MinLength=1) at the API boundary, so a missing
			// SourcePath fails Create with a clear validation error rather than
			// silently dispatching an empty-prompt executor (the #4 class).
			tk.Spec.PromptPath = child.SourcePath
		}
		// D-05/D-07: stamp SharedContext byte-identically onto the Task spec
		// (mirrors the PromptPath stamp above; CACHE-02 lock is enforced at
		// dispatch time by buildEnvelopeIn which omits it).
		tk.Spec.SharedContext = child.SharedContext
		if tk.Spec.Tidepool != nil {
			return ExpandTidepool(child.Name, tk, opts...)
		}
		tk.SetName(child.Name)
		return []client.Object{tk}, nil
	case "Wave":
		wv := &tideprojectv1alpha3.Wave{}
		if err := json.Unmarshal(child.Spec.Raw, &wv.Spec); err != nil {
			return nil, fmt.Errorf("MaterializeChildCRDs: unmarshal Wave %q spec: %w", child.Name, err)
		}
		wv.SetName(child.Name)
		return []client.Object{wv}, nil
	default:
		// Unreachable — allowlist was checked above. Defensive.
		return nil, fmt.Errorf("MaterializeChildCRDs: kind %q unreachable after allowlist", child.Kind)
	}
}

// ExpandTidepool materializes one logical Task child carrying a tidepool
// block into base.Spec.Tidepool.N sibling Task objects (Tidepool stripped,
// sibling labels, own index) plus one reduce Task object (Phase 56 D-02/
// D-03). The reduce keeps the LOGICAL name (logicalName == child.Name) so
// downstream dependsOn references to the fanned node resolve to the reduce
// with zero rewriting — the reduce's dependsOn is extended with every
// sibling's name, and the group ID label value is the reduce's own name
// (D-15). Sibling spec = the logical child's spec minus Tidepool (same
// Prompt/PromptPath/SharedContext — diversity-per-sibling is FAN-03 scope).
//
// Exported (Phase 56 Plan 56-05 Task 2) so internal/controller's
// config-declared expansion path (a Task applied directly with
// Spec.Tidepool set, materialized by the controller rather than the
// reporter — D-01's second shape source) reuses this SAME implementation
// instead of duplicating the sibling-naming/label rules — one expansion
// implementation, two callers.
//
// Phase 57 D-01 extended this entry point with two independent mechanisms:
// SiblingOverrides (per-sibling divergence — e.g. sibling-0 the CLI image,
// sibling-1 the LangGraph image) and Rung (a uniform group-level planner
// rung stamped onto every sibling). Both are propagated onto siblings ONLY
// — the reduce CR NEVER inherits either: a judge that silently ran on a
// candidate's runtime would break evaluator independence, and one that
// dispatched as a planner instead of a judge would be nonsensical.
//
// base's ObjectMeta must carry ONLY Namespace/Labels the caller wants every
// member to inherit — never a live, already-persisted object (its
// UID/ResourceVersion would leak onto every DeepCopy'd member and break
// Create). The reporter's own caller (buildChildMembers) already satisfies
// this: tk is decoded fresh from JSON with a blank ObjectMeta.
//
// Phase 59 Plan 13 (FAN-04, RESULT.md "Root cause #1"): a generate-and-filter
// round's candidate prompt now rides the request/seed INLINE (base.Spec.
// SharedContext) rather than depending on a separately-staged PVC file — a
// staging race that six live sub-attempts on a real cluster proved
// structurally unfixable by re-timing (the round fires on the SEAM's first
// reconcile, before any external actor can win the race). When opts supplies
// a WithPromptWriter AND base is a generate-and-filter round (Rung != "" and
// PromptPath carries the generate-filter/ convention hosting_chain.go/
// tidepool.go stamp), ExpandTidepool writes base's inline SharedContext to
// that PromptPath BEFORE any sibling is built — so the prompt is present at
// the SAME instant the siblings that will read it are materialized, never a
// post-creation step. A caller with no PVC access (the Manager — Defect
// #10b, task_controller.go's expandConfigDeclaredTidepool) supplies no
// writer and this is a pure no-op, exactly like every pre-59-13 call.
func ExpandTidepool(logicalName string, base *tideprojectv1alpha3.Task, opts ...ExpandTidepoolOption) ([]client.Object, error) {
	cfg := &expandTidepoolConfig{}
	for _, opt := range opts {
		opt(cfg)
	}
	if _, wErr := WriteRoundPrompt(base, cfg.promptWriter); wErr != nil {
		return nil, wErr
	}

	n := int(base.Spec.Tidepool.N)
	overrides := base.Spec.Tidepool.SiblingOverrides
	rung := base.Spec.Tidepool.Rung
	members := make([]client.Object, 0, n+1)
	siblingNames := make([]string, 0, n)

	for i := range n {
		siblingName := fmt.Sprintf("%s-s%d", logicalName, i)
		sibling := base.DeepCopy()
		sibling.SetName(siblingName)
		sibling.Spec.Tidepool = nil
		if overrides != nil && i < len(overrides) {
			// Explicit value-copy into a fresh pointer — never share a
			// pointer into base's slice, which would alias across siblings
			// and across the caller's live object (T-57-03-02).
			ov := overrides[i]
			sibling.Spec.DispatchOverride = &ov
		}
		if rung != "" {
			// One group value, uniform by construction — there is no
			// per-sibling rung to disagree with, which is exactly why no
			// CEL uniformity rule exists for Rung.
			sibling.Spec.Rung = rung
		}
		labels := sibling.GetLabels()
		if labels == nil {
			labels = make(map[string]string, 3)
		}
		labels[owner.LabelTidepoolGroup] = logicalName
		labels[owner.LabelTidepoolRole] = "sibling"
		labels[owner.LabelTidepoolIndex] = strconv.Itoa(i)
		sibling.SetLabels(labels)
		siblingNames = append(siblingNames, siblingName)
		members = append(members, sibling)
	}

	reduce := base.DeepCopy()
	reduce.SetName(logicalName)
	reduce.Spec.DependsOn = append(append([]string{}, reduce.Spec.DependsOn...), siblingNames...)
	// The reduce CR must NEVER inherit a sibling's runtime override or the
	// group's planner rung: a judge that silently ran on a candidate's
	// image would break evaluator independence, and one that dispatched as
	// a planner instead of a judge would be nonsensical. reduce.Spec.Tidepool
	// still carries the group's Rung/SiblingOverrides — that is harmless
	// (the reduce path keys off Spec.Tidepool.Reduce != nil, and dispatch
	// reads the level from Spec.Rung, never Spec.Tidepool.Rung).
	reduce.Spec.DispatchOverride = nil
	reduce.Spec.Rung = ""
	labels := reduce.GetLabels()
	if labels == nil {
		labels = make(map[string]string, 2)
	}
	labels[owner.LabelTidepoolGroup] = logicalName
	labels[owner.LabelTidepoolRole] = "reduce"
	reduce.SetLabels(labels)
	members = append(members, reduce)

	return members, nil
}

// generateFilterPromptPathPrefix is the SAME PromptPath convention
// hosting_chain.go's triggerGenerateFilterRound and tidepool.go's
// triggerFilterRegeneration both stamp on a round's seed — the
// discriminator ExpandTidepool uses to recognize "this Task IS a
// generate-and-filter round" and never fires the inline-prompt write for an
// unrelated Rung-carrying group (e.g. a Phase 57 shadow-pair, which has its
// own real PromptPath and needs no synthesized prompt file).
const generateFilterPromptPathPrefix = "generate-filter/"

// tournamentPromptPathPrefix mirrors internal/controller's own unexported
// tournamentPromptPathPrefix (package-local here — this package cannot
// import that unexported const, the SAME rationale generateFilterPromptPathPrefix's
// own doc comment already records) — the SAME PromptPath convention 61-05's
// triggerTournamentRound stamps on a tournament round's seed, and 61-04's
// merge member stamps on itself.
const tournamentPromptPathPrefix = "tournament/"

// isRoundPromptPath reports whether path carries either round-that-needs-a-
// staged-prompt convention (Phase 61 FAN-05 generalizes Phase 59-14's single
// generate-filter/ prefix to also recognize tournament/).
func isRoundPromptPath(path string) bool {
	return strings.HasPrefix(path, generateFilterPromptPathPrefix) || strings.HasPrefix(path, tournamentPromptPathPrefix)
}

// promptArtifactSpec/promptArtifactFile mirror the promptArtifact shape a
// runtime's own in-pod readPromptArtifact decodes ({"spec":{"prompt":"..."}}) —
// today cmd/tide-langgraph-verifier/verifier/__main__.py's readPromptArtifact
// (the anthropic-CLI runtime's own decoder was removed in Phase 63 D-02) —
// the SAME shape an ordinary planner-authored children/<name>.json carries, so a generate-and-filter candidate's in-pod
// prompt read is byte-identical to any other Task's, regardless of who
// produced the file. Phase 63 plan 63-14 renamed this from the original
// generateFilterPromptSpec/generateFilterPromptFile names (Plan 59-13) to a
// neutral promptArtifact-family name once it grew a SECOND write site
// (buildChildMembers' Task branch, for a planner-authored inline
// ChildCRDSpec.Prompt) beyond WriteRoundPrompt's generate-filter/tournament
// round seeds — the generate-filter name would mislead readers of the newer
// call site.
type promptArtifactSpec struct {
	Prompt string `json:"prompt"`
}

type promptArtifactFile struct {
	Spec promptArtifactSpec `json:"spec"`
}

// WriteRoundPrompt writes base's own inline candidate prompt
// (Spec.SharedContext) to base.Spec.PromptPath via w, when base is a round
// that needs a staged prompt — PromptPath carries a round prefix
// (isRoundPromptPath: generate-filter/ OR, Phase 61 FAN-05, tournament/) AND
// base carries a rung, via EITHER base.Spec.Tidepool.Rung != "" (a round
// seed — the original Phase 59-14 shape) OR base.Spec.Rung != "" (Phase 61
// D-05's merge member: a lone Rung-carrying Task with no Tidepool block at
// all, since 61-04 dispatches it as a synthetic tidepool member OUTSIDE the
// tidepool group labels — see tournament_merge.go) — the SAME write
// ExpandTidepool performs inline before building sibling members (Phase 59
// Plan 13). Extracted as its own exported function (Plan 59-14) so
// cmd/tide-reporter's --write-round-prompt mode can call it directly against
// a Task it Got by name, without needing to build sibling members it will
// never create — ExpandTidepool itself now just delegates here, so the
// write logic lives once for both callers.
//
// maxSharedContextBytes is enforced HERE (not just at MaterializeChildCRDs'
// planner-emitted-child pre-flight) so the SAME etcd-DoS ceiling (T-59-14-01)
// bounds a manager-triggered round's operator-authored
// GenerateFilterRequest.Prompt/SharedContext too — that content never passes
// through MaterializeChildCRDs at all (triggerGenerateFilterRound/
// triggerFilterRegeneration Create the seed Task directly), so without this
// check here the write-round-prompt path would be bounded only by etcd's
// ambient ~1.5 MiB object ceiling on the Task CRD itself, not the intended
// 64 KiB screen.
//
// w may be nil (a caller with no PVC access, mirroring ExpandTidepool's
// zero-opts no-op) — returns (false, nil). Returns wrote=true when the
// write-site predicate matched and the write succeeded; wrote=false when
// base is not a round that needs a staged prompt (a true no-op, not an
// error) or w is nil.
func WriteRoundPrompt(base *tideprojectv1alpha3.Task, w PromptWriter) (bool, error) {
	hasRung := (base.Spec.Tidepool != nil && base.Spec.Tidepool.Rung != "") || base.Spec.Rung != ""
	if w == nil || !hasRung || !isRoundPromptPath(base.Spec.PromptPath) {
		return false, nil
	}
	if len(base.Spec.SharedContext) > maxSharedContextBytes {
		return false, fmt.Errorf("WriteRoundPrompt: SharedContext size %d bytes exceeds maxSharedContextBytes (%d); refusing to write %q — T-59-14-01/T-20-03-01 etcd DoS guard",
			len(base.Spec.SharedContext), maxSharedContextBytes, base.Spec.PromptPath)
	}
	content, mErr := json.Marshal(promptArtifactFile{Spec: promptArtifactSpec{Prompt: base.Spec.SharedContext}})
	if mErr != nil {
		return false, fmt.Errorf("WriteRoundPrompt: marshal inline prompt for %q: %w", base.Spec.PromptPath, mErr)
	}
	if wErr := w(base.Spec.PromptPath, string(content)); wErr != nil {
		return false, fmt.Errorf("WriteRoundPrompt: write inline prompt %q: %w", base.Spec.PromptPath, wErr)
	}
	return true, nil
}

// ExpandTidepoolOption configures the optional inline-prompt-write
// capability MaterializeChildCRDs' Task branch and ExpandTidepool both share
// (Phase 59 Plan 13; widened Phase 63 plan 63-14 to cover a Task child's own
// planner-authored inline ChildCRDSpec.Prompt, not just a tidepool round
// seed). The option set now covers materialization-wide concerns, not
// tidepool expansion alone — the name is kept for backward compatibility
// with every existing call site. Functional-options so every pre-59-13 call
// site (internal/controller's manager-side expandConfigDeclaredTidepool
// included) compiles and behaves byte-identically with zero opts.
type ExpandTidepoolOption func(*expandTidepoolConfig)

type expandTidepoolConfig struct {
	promptWriter   PromptWriter
	childPromptDir string
}

// PromptWriter writes content to a workspace-relative path. Implementations
// own their own path-safety and idempotency; ExpandTidepool calls it exactly
// once per expansion, unconditionally overwriting any prior content (the
// content is deterministic from base's own spec, so a re-expand — e.g. a
// concurrent reconcile losing the create race — writes the SAME bytes, never
// a partial or conflicting file).
type PromptWriter func(path, content string) error

// WithPromptWriter supplies the write capability a caller with real
// filesystem/PVC access (the in-namespace reporter Job — Defect #10b, the
// Manager MUST NOT write cross-namespace) threads into ExpandTidepool. A
// caller with no such access (the Manager) supplies no option at all.
func WithPromptWriter(w PromptWriter) ExpandTidepoolOption {
	return func(c *expandTidepoolConfig) { c.promptWriter = w }
}

// WithChildPromptDir supplies the workspace-relative directory
// MaterializeChildCRDs' Task branch composes a deterministic per-child
// artifact path under (dir joined with the child's name plus a ".json"
// suffix) when a Task child carries a planner-authored inline
// ChildCRDSpec.Prompt (Phase 63 plan 63-14). A caller with no PVC access
// (the Manager) supplies no option at all, mirroring WithPromptWriter's own
// zero-opts no-op discipline — an inline-prompt Task child then fails
// closed (a configured writer with no directory, or vice versa, is treated
// identically to neither being configured) rather than silently
// materializing a Task with an empty PromptPath.
func WithChildPromptDir(dir string) ExpandTidepoolOption {
	return func(c *expandTidepoolConfig) { c.childPromptDir = dir }
}

// maxPlanningArtifactBytes bounds a LangGraph ordinary planner's inline
// EnvelopeOut.PlanningArtifact content (63-14 relap gap-closure). Mirrors
// maxSharedContextBytes's ceiling exactly — the artifact is PVC/run-branch
// destined, never etcd (Phase 49 size×locality rule), but is still bounded
// against a runaway model response, the same "bound the field; never
// unbounded" discipline every other model-authored field (SharedContext,
// ChildCRDSpec.Prompt) already carries. Defense in depth: the LangGraph
// image's own emission validator (verifier.childcrd.ChildCRDEmission) is the
// PRIMARY gate that keeps an oversized artifact out of out.json in the first
// place, mirroring how MaterializeChildCRDs' Prompt DoS guard re-checks
// verifier.childcrd.ChildCRDSpec's own MAX_PROMPT_BYTES bound.
const maxPlanningArtifactBytes = 64 * 1024

// planningArtifactDirPrefix is the workspace-root-level directory
// WritePlanningArtifact creates and owns outright, mirroring
// WithChildPromptDir's prompts/<uid>/ precedent (Phase 63 plan 63-14) —
// see that option's own doc comment for the cross-uid PVC-permission
// rationale reused byte-for-byte here: envelopes/<uid>/ and worktrees/<uid>/
// are both created by a uid=1000 subagent pod with mode 0755 (no
// group-write), so the reporter Job (uid 65532, only a SUPPLEMENTAL member
// of group 1000) cannot add a new file to either. A fresh top-level
// directory the reporter itself creates under the world-writable workspace
// root sidesteps the conflict entirely. cmd/tide-push/main.go's
// stageEnvelopeArtifacts checks this as its third *.md fallback candidate,
// after envelopes/<uid>/ and worktrees/<uid>/.
const planningArtifactDirPrefix = "planning"

// planningArtifactFilenames maps a planner-completed level's ParentKind to
// the CLI-planner-convention filename its LangGraph counterpart's inline
// PlanningArtifact content is written under — mirrors each *_planner.tmpl's
// own "Author ___.md" instruction (internal/subagent/common/templates/):
// milestone_planner.tmpl authors "MILESTONE.md describing the milestone's
// outcome scope"; phase_planner.tmpl authors "the phase brief" (referenced
// by name, PHASE-BRIEF.md, in plan_planner.tmpl); plan_planner.tmpl authors
// "PLAN.md: the executable plan"; project_planner.tmpl documents "one
// MILESTONE.md per milestone (or a combined MILESTONES.md)" — a project's
// OWN single planning document (this is a project-level ordinary planner's
// artifact, decomposing into Milestones) uses that documented combined-file
// name.
var planningArtifactFilenames = map[string]string{
	"Project":   "MILESTONES.md",
	"Milestone": "MILESTONE.md",
	"Phase":     "PHASE-BRIEF.md",
	"Plan":      "PLAN.md",
}

// WritePlanningArtifact writes a LangGraph ordinary (non-rung) planner's
// model-authored EnvelopeOut.PlanningArtifact content to the shared PVC at a
// location cmd/tide-push's stageEnvelopeArtifacts can find, closing the
// plannerMaterialized/stage-envelopes gap the 63-14 relap surfaced live
// (.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/
// 63-14-relap/RESULT.md): an ordinary LangGraph planner has no file-write
// tool (D-A4) and so never produces the *.md envelope
// internal/controller/artifact_push.go's plannerMaterialized invariant
// requires.
//
// The model AUTHORS the content; the orchestrator (never the model) decides
// WHERE it lands and performs the write — the same author/write split
// ChildCRDSpec.Prompt already established (Phase 63 plan 63-14). content =="
// "" or w == nil is a pure no-op (nothing to write, or no PVC access
// configured — mirrors WriteRoundPrompt's own zero-opts no-op): a
// CLI-dispatched planner (which already writes its own *.md directly via
// its worktree) and a rung-marked write-capable planner sibling (same) never
// populate PlanningArtifact, so this is byte-for-byte inert for every
// pre-this-fix dispatch.
//
// parentKind must be one of "Project"|"Milestone"|"Phase"|"Plan" (the same
// four Kinds cmd/tide-reporter/main.go's resolveParent already restricts to
// before this is ever called) — any other value fails closed rather than
// guessing a filename.
func WritePlanningArtifact(taskUID, parentKind, content string, w PromptWriter) error {
	if content == "" || w == nil {
		return nil
	}
	if len(content) > maxPlanningArtifactBytes {
		return fmt.Errorf("WritePlanningArtifact: content size %d bytes exceeds maxPlanningArtifactBytes (%d); refusing to write — PVC DoS guard mirrors ChildCRDSpec.Prompt's own ceiling",
			len(content), maxPlanningArtifactBytes)
	}
	filename, ok := planningArtifactFilenames[parentKind]
	if !ok {
		return fmt.Errorf("WritePlanningArtifact: unrecognized parentKind %q (want Project|Milestone|Phase|Plan)", parentKind)
	}
	path := fmt.Sprintf("%s/%s/%s", planningArtifactDirPrefix, taskUID, filename)
	if err := w(path, content); err != nil {
		return fmt.Errorf("WritePlanningArtifact: write %q: %w", path, err)
	}
	return nil
}

// FilesystemPromptWriter returns a PromptWriter rooted at workspaceRoot —
// the reporter Job's own PVC mount point (cmd/tide-reporter's --workspace
// flag). Mirrors a runtime's own readPromptArtifact traversal defense
// exactly (today cmd/tide-langgraph-verifier/verifier/__main__.py's; the
// anthropic-CLI runtime's own decoder was removed in Phase 63 D-02), so a
// write and its later in-pod read agree on the same path-safety contract:
// empty/absolute paths and ".."-escapes are rejected before any OS call; the
// resolved path must stay under workspaceRoot.
func FilesystemPromptWriter(workspaceRoot string) PromptWriter {
	return func(path, content string) error {
		if path == "" {
			return fmt.Errorf("FilesystemPromptWriter: empty path")
		}
		if filepath.IsAbs(path) {
			return fmt.Errorf("FilesystemPromptWriter: path %q must be workspace-relative, not absolute", path)
		}
		clean := filepath.Clean(path)
		if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("FilesystemPromptWriter: path %q escapes the workspace (rejected: traversal defense)", path)
		}
		full := filepath.Join(workspaceRoot, clean)
		if full != workspaceRoot && !strings.HasPrefix(full, workspaceRoot+string(os.PathSeparator)) {
			return fmt.Errorf("FilesystemPromptWriter: path %q resolves outside the workspace (rejected)", path)
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return fmt.Errorf("FilesystemPromptWriter: mkdir %q: %w", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return fmt.Errorf("FilesystemPromptWriter: write %q: %w", full, err)
		}
		return nil
	}
}
