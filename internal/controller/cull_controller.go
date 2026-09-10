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

// cull_controller.go — CullReconciler (Phase 62 OVR-01): the project-scoped
// owner of the cull cascade. It watches Milestone/Phase/Plan/Task for a
// nil->set spec.culled transition (or deletion) and re-runs runCullCascade
// against the owning Project. No dispatch, no planning — a pure reconciler
// over runCullCascade's pass sequence (cull_cascade.go).
package controller

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/owner"
)

// CullReconciler is the project-scoped owner of the Oversight cull cascade.
type CullReconciler struct {
	client.Client
	Scheme *runtime.Scheme

	MaxConcurrentReconciles int

	// WatchNamespace narrows the watch (AUTH-02). Empty = watch-all-namespaces.
	WatchNamespace string

	// ReservationStore is the manager's single production in-process
	// pre-charge store (Phase 62 OVR-03) — the SAME instance TaskReconciler
	// receives via TaskReconcilerDeps.Reservations, never a second one
	// (D-10). cullRefund releases every culled Task's reservation against
	// it. Nil-receiver-safe (ReservationStore's methods all no-op on nil),
	// matching every other consumer.
	ReservationStore *budget.ReservationStore
}

// IN-06: milestones/phases carry `patch` because cullRefund patches their
// SPEC — retireOwnEnvelope closes a culled seed's own envelope and
// patchAllocatedCents credits the ancestor's. That worked before only
// because controller-gen unions every marker in this package and the
// milestone/phase controllers happen to grant patch; if the controllers are
// ever split onto separate ServiceAccounts, refunds would 403 silently.
// Declare what this reconciler's own wired code actually uses.

// +kubebuilder:rbac:groups=tideproject.k8s,resources=projects,verbs=get;list;watch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=milestones,verbs=get;list;watch;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=phases,verbs=get;list;watch;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=plans,verbs=get;list;watch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=tasks,verbs=get;list;watch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=milestones/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=phases/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=plans/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=tasks/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=batch,resources=jobs,verbs=get;list;watch;delete

// Reconcile Gets the Project the request names and, when found and not
// being deleted, runs one cull-cascade pass with cullRefund(r.ReservationStore)
// wired as RefundFn (62-07 fills the 62-04 seam). A Conflict error from
// runCullCascade's optimistic-locked status patch requeues rather than
// logging-and-dropping (T-62-04-02).
func (r *CullReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var project tideprojectv1alpha3.Project
	if err := r.Get(ctx, req.NamespacedName, &project); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !project.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	opts := cullCascadeOpts{RefundFn: cullRefund(r.ReservationStore)}
	if _, err := runCullCascade(ctx, r.Client, &project, opts); err != nil {
		if apierrors.IsConflict(err) {
			return ctrl.Result{Requeue: true}, nil
		}
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// cullMarkerSet reports whether obj carries a non-nil spec.culled marker,
// across every level kind the watch covers.
func cullMarkerSet(obj client.Object) bool {
	switch o := obj.(type) {
	case *tideprojectv1alpha3.Milestone:
		return o.Spec.Culled != nil
	case *tideprojectv1alpha3.Phase:
		return o.Spec.Culled != nil
	case *tideprojectv1alpha3.Plan:
		return o.Spec.Culled != nil
	case *tideprojectv1alpha3.Task:
		return o.Spec.Culled != nil
	default:
		return false
	}
}

// cullMarkerChangedPredicate fires the watch only on a nil->set spec.culled
// transition (Update), a Create that already carries the marker, or any
// deletion — an unfiltered watch on every Task update would re-run the
// whole cascade on every heartbeat (T-62-04-04).
func cullMarkerChangedPredicate() predicate.Funcs {
	return predicate.Funcs{
		CreateFunc: func(e event.CreateEvent) bool {
			return cullMarkerSet(e.Object)
		},
		UpdateFunc: func(e event.UpdateEvent) bool {
			return !cullMarkerSet(e.ObjectOld) && cullMarkerSet(e.ObjectNew)
		},
		DeleteFunc: func(event.DeleteEvent) bool {
			return true
		},
		GenericFunc: func(event.GenericEvent) bool {
			return false
		},
	}
}

// childToProjectMapper derives the owning Project's request key from
// owner.LabelProject — the same label the dashboard and `tide approve`
// already discover children by. Returns no requests for an unlabeled child.
func childToProjectMapper(_ context.Context, obj client.Object) []reconcile.Request {
	projectName := obj.GetLabels()[owner.LabelProject]
	if projectName == "" {
		return nil
	}
	return []reconcile.Request{{
		NamespacedName: client.ObjectKey{Namespace: obj.GetNamespace(), Name: projectName},
	}}
}

// SetupWithManager watches the Project as primary and adds a filtered
// watch on each of the four child kinds, gated by cullMarkerChangedPredicate
// so an unrelated child update never re-runs the cascade.
func (r *CullReconciler) SetupWithManager(mgr ctrl.Manager) error {
	nsPred := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		if r.WatchNamespace == "" {
			return true
		}
		return obj.GetNamespace() == r.WatchNamespace
	})
	markerPred := cullMarkerChangedPredicate()
	return ctrl.NewControllerManagedBy(mgr).
		For(&tideprojectv1alpha3.Project{}).
		Watches(
			&tideprojectv1alpha3.Milestone{},
			handler.EnqueueRequestsFromMapFunc(childToProjectMapper),
			builder.WithPredicates(markerPred),
		).
		Watches(
			&tideprojectv1alpha3.Phase{},
			handler.EnqueueRequestsFromMapFunc(childToProjectMapper),
			builder.WithPredicates(markerPred),
		).
		Watches(
			&tideprojectv1alpha3.Plan{},
			handler.EnqueueRequestsFromMapFunc(childToProjectMapper),
			builder.WithPredicates(markerPred),
		).
		Watches(
			&tideprojectv1alpha3.Task{},
			handler.EnqueueRequestsFromMapFunc(childToProjectMapper),
			builder.WithPredicates(markerPred),
		).
		WithEventFilter(nsPred).
		WithOptions(controller.Options{MaxConcurrentReconciles: r.MaxConcurrentReconciles}).
		Named("cull").
		Complete(r)
}
