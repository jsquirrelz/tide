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

// unsupported_vendor.go — UnsupportedVendor condition helpers for Phase 54
// MIG-03 D-06.
//
// Unlike budget_blocked.go's BudgetBlocked (a single project-wide condition
// consulted by checkDispatchHolds), UnsupportedVendor is a PER-OBJECT
// condition set on the DISPATCHING CR itself — a recognized-but-not-enabled
// vendor is one level's config error, not a project-wide spend/safety hold
// (RESEARCH Open Question 2). setUnsupportedVendorCondition/
// clearUnsupportedVendorCondition operate on a *[]metav1.Condition pointer
// so every CR kind (Milestone/Phase/Plan/Task/Project) shares the identical
// bidirectional set/clear/idempotent shape without a common interface —
// each dispatch-site caller supplies &obj.Status.Conditions and performs its
// own Status().Patch, mirroring budget_blocked.go's patch pattern per CR.
//
// vendorGate is the resolution-time gate every dispatch chokepoint calls
// immediately after resolving a vendor and BEFORE building any Job/envelope:
// on not-enabled, the caller sets the condition, emits a Warning event when
// available, and returns benignly (no error, no Failed transition, no Job);
// on enabled, the caller clears the condition if currently True (the
// recover path).
package controller

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// vendorGate reports whether vendor is enabled to dispatch today —
// delegates to pkg/dispatch.IsEnabledVendor (D-05 tier-3 compiled
// registry), the resolution-time defense-in-depth leg behind CRD admission.
func vendorGate(vendor string) bool {
	return pkgdispatch.IsEnabledVendor(vendor)
}

// unsupportedVendorMessage formats the condition/event message naming the
// offending vendor, the dispatch level, and the operator remediation — used
// by both setUnsupportedVendorCondition and every gate call site's event.
func unsupportedVendorMessage(vendor, level string) string {
	return fmt.Sprintf(
		"vendor %q is recognized but not enabled for dispatch at level %q; edit the Project's vendor config (enabled: %s)",
		vendor, level, pkgdispatch.EnabledVendorNames(),
	)
}

// setUnsupportedVendorCondition stamps ConditionUnsupportedVendor=True on
// conditions when the resolved vendor for level is recognized but not
// enabled. Idempotent — returns false (no caller-visible change) when the
// condition is already True; returns true when a NEW True transition
// occurred, signalling the caller should Status().Patch and emit a Warning
// event. Nil-safe on conditions (a nil pointer is a caller bug, not
// guarded — mirrors budget_blocked.go's convention of trusting a non-nil
// slice pointer from &obj.Status.Conditions).
func setUnsupportedVendorCondition(conditions *[]metav1.Condition, vendor, level string) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	// Reason-aware idempotency (Phase 63 PROV-01 gap-closure): a prior True
	// condition may carry the DISTINCT D-06 reason (vendorDispatchGate's
	// ReasonVendorOverrideRequiresModel) from an earlier reconcile where the
	// model was missing but the vendor was otherwise fine. That reason must
	// not be mistaken for "already correctly UnsupportedVendor" — without
	// the Reason comparison, a Project that fixes its model but remains on
	// a not-yet-enabled vendor would get stuck showing the stale D-06
	// message forever (setStatusCondition's own patch never fires because
	// this no-op treated Status==True as sufficient).
	if existing != nil && existing.Status == metav1.ConditionTrue && existing.Reason == tideprojectv1alpha3.ReasonUnsupportedVendor {
		return false // idempotent
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionUnsupportedVendor,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonUnsupportedVendor,
		Message:            unsupportedVendorMessage(vendor, level),
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// clearUnsupportedVendorCondition flips ConditionUnsupportedVendor to False
// (Reason=VendorEnabled) ONLY when it is currently True — the recover path
// once the operator fixes the Project's vendor config (or Phase 65 grows
// the enabled set). Returns true when a change occurred (caller should
// Status().Patch); returns false when the condition is absent or already
// False (no-op, avoids a spurious patch on every green reconcile).
func clearUnsupportedVendorCondition(conditions *[]metav1.Condition) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if existing == nil || existing.Status != metav1.ConditionTrue {
		return false
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionUnsupportedVendor,
		Status:             metav1.ConditionFalse,
		Reason:             tideprojectv1alpha3.ReasonVendorEnabled,
		Message:            "Vendor is now enabled; dispatch resumed.",
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// vendorGateCheck is the uniform per-dispatch-site D-06 gate every
// chokepoint calls immediately after resolving a vendor and BEFORE building
// any Job/envelope. obj is the DISPATCHING CR (the object whose
// Status.Conditions receives the condition); conditions is a pointer to
// obj's own Status.Conditions slice — Go has no common conditions-accessor
// interface across the five CRD kinds (Milestone/Phase/Plan/Task/Project),
// so the caller supplies both from the same concrete object.
//
// parked=true means the caller must return (res, nil) immediately without
// building any Job/envelope — no error, no Failed transition, benign park.
// parked=false means dispatch may proceed; any stale True condition was
// already cleared as the recover path. recorder may be nil (mirrors every
// other reconciler's "Nil-safe: every use guarded by r.Recorder != nil"
// convention) — a nil recorder skips the Warning event, never the
// condition patch itself, so "never silent" holds on the condition alone.
func vendorGateCheck(
	ctx context.Context,
	c client.Client,
	recorder record.EventRecorder,
	obj client.Object,
	conditions *[]metav1.Condition,
	vendor, level string,
) (parked bool, res ctrl.Result, err error) {
	if !vendorGate(vendor) {
		before, ok := obj.DeepCopyObject().(client.Object)
		if !ok {
			return true, ctrl.Result{}, fmt.Errorf("vendorGateCheck: %T does not implement client.Object", obj)
		}
		patch := client.MergeFrom(before)
		if setUnsupportedVendorCondition(conditions, vendor, level) {
			if pErr := c.Status().Patch(ctx, obj, patch); pErr != nil {
				return true, ctrl.Result{}, fmt.Errorf("patch UnsupportedVendor condition: %w", pErr)
			}
			if recorder != nil {
				recorder.Event(obj, corev1.EventTypeWarning, tideprojectv1alpha3.ReasonUnsupportedVendor, unsupportedVendorMessage(vendor, level))
			}
		}
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	before, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return false, ctrl.Result{}, nil
	}
	patch := client.MergeFrom(before)
	if clearUnsupportedVendorCondition(conditions) {
		if pErr := c.Status().Patch(ctx, obj, patch); pErr != nil {
			logf.FromContext(ctx).Error(pErr, "could not clear UnsupportedVendor condition (non-fatal)")
		}
	}
	return false, ctrl.Result{}, nil
}

// setVendorOverrideRequiresModelCondition stamps ConditionUnsupportedVendor=
// True with the DISTINCT D-06 reason (ReasonVendorOverrideRequiresModel) —
// the SAME condition type vendorGateCheck's D-05 check uses, never a second
// condition type (63-07-PLAN.md's explicit instruction). Idempotent on the
// (Status, Reason) pair, mirroring setUnsupportedVendorCondition's own
// reason-aware idempotency: returns false when already True with this exact
// reason, true when a NEW True transition (or a reason CHANGE from D-05's
// ReasonUnsupportedVendor) occurred, signalling the caller should
// Status().Patch and emit a Warning event.
func setVendorOverrideRequiresModelCondition(conditions *[]metav1.Condition, message string) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if existing != nil && existing.Status == metav1.ConditionTrue && existing.Reason == tideprojectv1alpha3.ReasonVendorOverrideRequiresModel {
		return false // idempotent
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionUnsupportedVendor,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonVendorOverrideRequiresModel,
		Message:            message,
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// vendorDispatchGate is the shared D-06+D-05 chokepoint every PRIMARY
// dispatch site (Milestone/Phase/Plan/Task/Project — resolveVendor's five
// direct callers, Phase 63 PROV-01 gap-closure) calls in place of the
// former two-step `vendor := resolveVendor(...); vendorGateCheck(...)`
// pattern, so checkVendorOverrideRequiresModel (dispatch_helpers.go) rides
// every one of those five call sites BY CONSTRUCTION — a caller adopting
// this gate cannot dispatch while skipping the explicit-model check the way
// the pre-gap-closure code did (checkVendorOverrideRequiresModel existed,
// tested, with zero call sites outside its own tests).
//
// Order: checkVendorOverrideRequiresModel (D-06) runs FIRST; resolveVendor +
// vendorGateCheck (D-05) runs second, only when D-06 passes. D-06 always
// passes for the compiled-default vendor ("anthropic") by its own
// construction (dispatch_helpers.go), so this ordering is behavior-
// preserving for every existing default-vendor dispatch, and for every
// existing recognized-but-not-enabled-vendor park with an explicit model
// (D-05's own ReasonUnsupportedVendor reason and message are byte-identical
// to before when D-06 passes cleanly) — it only adds a NEW park, with a NEW
// distinct reason, for the previously-uncaught case: a non-default vendor
// with no explicit model anywhere in the chain.
//
// The verifier/tournament-seat chain (resolveVerifierVendor,
// distinctSeatVendors — task_controller.go, plan_controller.go,
// level_verify.go, tournament.go) resolves vendor through DIFFERENT chains
// than resolveVendor/ResolveProvider, so re-deriving via
// checkVendorOverrideRequiresModel here would check the wrong resolution
// against the wrong vendor — those sites ride verifierVendorDispatchGate /
// verifierSeatVendorGate (below, Phase 63 code review WR-01) instead.
func vendorDispatchGate(
	ctx context.Context,
	c client.Client,
	recorder record.EventRecorder,
	obj client.Object,
	conditions *[]metav1.Condition,
	project *tideprojectv1alpha3.Project,
	level string,
	helmDefaults ProviderDefaults,
) (parked bool, res ctrl.Result, err error) {
	if ok, message := checkVendorOverrideRequiresModel(project, level, helmDefaults); !ok {
		res, err = parkVendorOverrideRequiresModel(ctx, c, recorder, obj, conditions, message)
		return true, res, err
	}

	vendor := resolveVendor(project, level, helmDefaults)
	return vendorGateCheck(ctx, c, recorder, obj, conditions, vendor, level)
}

// parkVendorOverrideRequiresModel applies the shared D-06 park: stamp
// ConditionUnsupportedVendor=True with the distinct
// ReasonVendorOverrideRequiresModel reason (persisted via Status().Patch),
// emit the Warning event when a recorder is available, and hand back the
// benign 30s requeue every D-06 park uses. Extracted verbatim from
// vendorDispatchGate's own park branch so the verifier-chain gates (WR-01)
// park byte-identically to the five primary sites.
func parkVendorOverrideRequiresModel(
	ctx context.Context,
	c client.Client,
	recorder record.EventRecorder,
	obj client.Object,
	conditions *[]metav1.Condition,
	message string,
) (res ctrl.Result, err error) {
	before, castOK := obj.DeepCopyObject().(client.Object)
	if !castOK {
		return ctrl.Result{}, fmt.Errorf("parkVendorOverrideRequiresModel: %T does not implement client.Object", obj)
	}
	patch := client.MergeFrom(before)
	if setVendorOverrideRequiresModelCondition(conditions, message) {
		if pErr := c.Status().Patch(ctx, obj, patch); pErr != nil {
			return ctrl.Result{}, fmt.Errorf("patch UnsupportedVendor condition (D-06): %w", pErr)
		}
		if recorder != nil {
			recorder.Event(obj, corev1.EventTypeWarning, tideprojectv1alpha3.ReasonVendorOverrideRequiresModel, message)
		}
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}

// verifierVendorDispatchGate is the verifier-chain sibling of
// vendorDispatchGate (Phase 63 code review WR-01): the shared D-06+D-05
// chokepoint every SINGLE-verifier dispatch site (dispatchVerifier,
// dispatchOneFilterVerifier, plan-check, level-verify) calls in place of the
// former bare `vendor := resolveVerifierVendor(...); vendorGateCheck(...)`
// two-step. Without the D-06 half, a chart TIDE_VERIFIER_VENDOR=openai with
// no verifier model resolved openai + the borrowed executor Claude model and
// burned doomed verifier Jobs to VerifyHalted instead of parking — the exact
// failure class the primary sites' vendorDispatchGate was built to prevent.
//
// Order mirrors vendorDispatchGate exactly: D-06
// (checkVerifierVendorOverrideRequiresModel) first, D-05 (vendorGateCheck on
// the resolved verifier vendor) second — behavior-preserving for every
// existing default-vendor verifier dispatch, since D-06 always passes for
// "anthropic" by construction.
func verifierVendorDispatchGate(
	ctx context.Context,
	c client.Client,
	recorder record.EventRecorder,
	obj client.Object,
	conditions *[]metav1.Condition,
	project *tideprojectv1alpha3.Project,
	level string,
	chartDefaults VerifyDefaults,
	helmDefaults ProviderDefaults,
) (parked bool, res ctrl.Result, err error) {
	if ok, message := checkVerifierVendorOverrideRequiresModel(project, level, chartDefaults, helmDefaults); !ok {
		res, err = parkVendorOverrideRequiresModel(ctx, c, recorder, obj, conditions, message)
		return true, res, err
	}

	vendor := resolveVerifierVendor(project, level, chartDefaults, helmDefaults)
	return vendorGateCheck(ctx, c, recorder, obj, conditions, vendor, level)
}

// verifierSeatVendorGate gates ONE resolved panel/tournament seat (Phase 63
// code review WR-01): D-06 first (checkVerifierSeatVendorRequiresModel with
// the seat's own vendor and explicit-model provenance), D-05 second.
// seatExplicitModel is "" when the seat rides the shared fallback model —
// callers compare the resolved seat model against the fallback and pass ""
// on equality, because a borrowed executor Claude model under a non-default
// seat vendor is the doomed pair D-06 rejects (a configured model equal to
// the borrowed one is just as doomed, so the conflation is strictly safe).
func verifierSeatVendorGate(
	ctx context.Context,
	c client.Client,
	recorder record.EventRecorder,
	obj client.Object,
	conditions *[]metav1.Condition,
	project *tideprojectv1alpha3.Project,
	level, seatVendor, seatExplicitModel string,
	chartDefaults VerifyDefaults,
	helmDefaults ProviderDefaults,
) (parked bool, res ctrl.Result, err error) {
	if ok, message := checkVerifierSeatVendorRequiresModel(project, level, seatVendor, seatExplicitModel, chartDefaults, helmDefaults); !ok {
		res, err = parkVendorOverrideRequiresModel(ctx, c, recorder, obj, conditions, message)
		return true, res, err
	}
	return vendorGateCheck(ctx, c, recorder, obj, conditions, seatVendor, level)
}
