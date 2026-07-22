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

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// CandidateReconciler reconciles a SystemCandidate object. It follows
// wave_controller.go's six-step Reconcile shape MINUS the finalizer: unlike
// Wave (or any level that reserves budget or owns dispatch Jobs),
// SystemCandidate holds no external resources and no reservation — it is a
// pure identity/manifest declaration referenced (never owned-and-cleaned-up)
// by SystemExperiment, so there is nothing to release on deletion (a
// deliberate deviation from the wave analog, not an oversight).
type CandidateReconciler struct {
	client.Client
	Scheme *runtime.Scheme

	MaxConcurrentReconciles int

	// WatchNamespace narrows the watch (AUTH-02). Empty = watch-all-namespaces.
	WatchNamespace string
}

// +kubebuilder:rbac:groups=tideproject.k8s,resources=systemcandidates,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=systemcandidates/status,verbs=get;update;patch

// Reconcile stamps owner.LabelProject from Spec.ProjectRef (operator-authored
// CRs arrive unlabeled) and sets a Ready=True condition once validated.
func (r *CandidateReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := logf.FromContext(ctx)

	var candidate tideprojectv1alpha3.SystemCandidate
	if err := r.Get(ctx, req.NamespacedName, &candidate); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	// No finalizer on this Kind (see type doc comment) — deletion needs no
	// controller-driven cleanup step.
	if !candidate.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	// Ensure owner.LabelProject = Spec.ProjectRef. Patch if missing/different
	// — operator-authored CRs arrive unlabeled, and the authoritative
	// Spec.ProjectRef always wins over any pre-existing (e.g. LLM-authored)
	// label value, mirroring owner.StampProjectLabel's own overwrite
	// doctrine. A dedicated patch base is captured immediately before this
	// mutation so the metadata patch below carries only the label diff.
	if candidate.Labels[owner.LabelProject] != candidate.Spec.ProjectRef {
		labelPatch := client.MergeFrom(candidate.DeepCopy())
		owner.StampProjectLabel(&candidate, candidate.Spec.ProjectRef)
		if err := r.Patch(ctx, &candidate, labelPatch); err != nil {
			return ctrl.Result{}, err
		}
		logger.Info("stamped project label on system candidate", "name", candidate.Name, "project", candidate.Spec.ProjectRef)
	}

	// A fresh patch base, taken AFTER the label mutation above, so the
	// status patch below carries only the Phase/Conditions diff.
	statusPatch := client.MergeFrom(candidate.DeepCopy())
	if candidate.Status.Phase == "" {
		candidate.Status.Phase = tideprojectv1alpha3.LevelPhasePending
	}
	meta.SetStatusCondition(&candidate.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Validated",
		Message:            "SystemCandidate resolved and labeled",
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, &candidate, statusPatch); err != nil {
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

// SetupWithManager wires the watch with the nsPred WatchNamespace predicate
// (AUTH-02) and MaxConcurrentReconciles. No self-watch for annotation
// changes — candidates are never gated (no approve/reject/rollback
// annotation handshake lives on this Kind; that machinery is exclusively on
// SystemExperiment).
func (r *CandidateReconciler) SetupWithManager(mgr ctrl.Manager) error {
	nsPred := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		if r.WatchNamespace == "" {
			return true
		}
		return obj.GetNamespace() == r.WatchNamespace
	})
	return ctrl.NewControllerManagedBy(mgr).
		For(&tideprojectv1alpha3.SystemCandidate{}).
		WithEventFilter(nsPred).
		WithOptions(controller.Options{MaxConcurrentReconciles: r.MaxConcurrentReconciles}).
		Named("systemcandidate").
		Complete(r)
}
