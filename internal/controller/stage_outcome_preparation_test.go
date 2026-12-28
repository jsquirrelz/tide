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

package controller

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// These isolated retained accepted-child objects keep their original Git UIDs.
// The adapter supplies fake list versions and Lease UIDs; this is controller
// composition evidence, with no live API, Pod or inference claim.
type outcomePreparationAPI struct{ client.Client }

func (a *outcomePreparationAPI) List(ctx context.Context, out client.ObjectList, opts ...client.ListOption) error {
	if err := a.Client.List(ctx, out, opts...); err != nil {
		return err
	}
	out.SetResourceVersion("fixture-list")
	return nil
}
func (a *outcomePreparationAPI) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if _, ok := obj.(*coordinationv1.Lease); ok {
		obj.SetUID("fixture-lease-uid")
	}
	return a.Client.Create(ctx, obj, opts...)
}
func stageOutcomePreparationFixture(t testing.TB) (client.Client, *gogit.Repository, *tidev1.Project, *tidev1.Stage, []*tidev1.Task, string) {
	return stageOutcomePreparationFixtureFrom(t, "../stage/testdata/outcome-subject")
}

func stageOutcomePreparationFixtureFrom(t testing.TB, fixture string) (client.Client, *gogit.Repository, *tidev1.Project, *tidev1.Stage, []*tidev1.Task, string) {
	t.Helper()
	dir := t.TempDir()
	f, err := os.Open(filepath.Join(fixture, "repo.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	tarReader := tar.NewReader(gz)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil || !filepath.IsLocal(header.Name) || !strings.HasPrefix(header.Name, "repo.git/") && header.Name != "repo.git" {
			t.Fatal("invalid retained fixture archive", err)
		}
		path := filepath.Join(dir, header.Name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			if header.Size > 16<<20 {
				t.Fatal("fixture archive member exceeds bound")
			}
			data, err := io.ReadAll(io.LimitReader(tarReader, 16<<20+1))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("fixture archive contains an unsupported member")
		}
	}
	raw, err := os.ReadFile(filepath.Join(fixture, "objects.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	var project *tidev1.Project
	var scope *tidev1.Stage
	var tasks []*tidev1.Task
	objects := make([]client.Object, 0, len(entries))
	for _, entry := range entries {
		var kind struct{ Kind string }
		if err := json.Unmarshal(entry, &kind); err != nil {
			t.Fatal(err)
		}
		var object client.Object
		switch kind.Kind {
		case "Project":
			project = &tidev1.Project{}
			object = project
		case stageKind:
			object = &tidev1.Stage{}
		case "Task":
			task := &tidev1.Task{}
			tasks = append(tasks, task)
			object = task
		default:
			t.Fatal("unknown retained fixture object kind")
		}
		if err := json.Unmarshal(entry, object); err != nil {
			t.Fatal(err)
		}
		if stage, ok := object.(*tidev1.Stage); ok && stage.Spec.ParentRef.Kind == "Project" {
			scope = stage
		}
		objects = append(objects, object)
	}
	workspace := filepath.Join(dir, string(project.UID), "workspace")
	if err := os.MkdirAll(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "repo.git"), filepath.Join(workspace, "repo.git")); err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.PlainOpen(filepath.Join(workspace, "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	scheme := runtime.NewScheme()
	if err := batchv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := coordinationv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	api := withTaskIndexes(withStageIndexes(fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Project{}, &tidev1.Stage{}, &tidev1.Task{}).WithObjects(objects...))).Build()
	// Compare authoritative typed observations, after fake-client normalization.
	for _, object := range objects {
		if err := api.Get(context.Background(), client.ObjectKeyFromObject(object), object); err != nil {
			t.Fatal(err)
		}
	}
	return &outcomePreparationAPI{Client: api}, repo, project, scope, tasks, dir
}

func configuredOutcomePreparation(t testing.TB) (*StageReconciler, *gogit.Repository, *tidev1.Project, *tidev1.Stage, []*tidev1.Task) {
	t.Helper()
	api, repo, project, scope, tasks, root := stageOutcomePreparationFixture(t)
	ctx := context.Background()
	project.Finalizers = append(project.Finalizers, budget.ProjectAccountingFinalizer)
	scope.Finalizers = append(scope.Finalizers, budget.StageAccountingFinalizer)
	for _, obj := range []client.Object{project, scope} {
		if err := api.Update(ctx, obj); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile("../../pkg/dispatch/testdata/inference_endpoint_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var provider dispatch.ProviderSpec
	if err := json.Unmarshal(raw, &provider); err != nil {
		t.Fatal(err)
	}
	e := provider.Endpoint
	e.Name = "fixture-two"
	e.Namespaces = []string{project.Namespace}
	e.ReserveCents = 10
	*e = e.WithDigest()
	key := []byte(strings.Repeat("fixture-signing-key", 3))
	for _, obj := range []client.Object{
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: stageSigningSecret, Namespace: project.Namespace, UID: "signing-uid"}, Data: map[string][]byte{stageSigningKey: key}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: e.SecretName, Namespace: project.Namespace, UID: "provider-uid"}},
		&corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "workspace", Namespace: project.Namespace, UID: "workspace-uid"}, Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound}},
	} {
		if err := api.Create(ctx, obj); err != nil {
			t.Fatal(err)
		}
	}
	r := &StageReconciler{Client: api, APIReader: api, WorkspaceRoot: root, SharedPVCName: "workspace", OutcomeDispatchEnabled: true, Deps: PlannerReconcilerDeps{SigningKey: key, Reservations: budget.NewReservationStore(), ReserveEstimateCents: 10, VerifierImage: "example.invalid/outcome@sha256:" + strings.Repeat("b", 64), HelmProviderDefaults: ProviderDefaults{Endpoints: map[string]dispatch.InferenceEndpoint{e.Name: *e}}, VerifyDefaults: VerifyDefaults{Vendor: "openai", Model: "outcome-fixture"}}}
	// The fixture's original loop is two minutes and its worker and Job grace
	// take ninety seconds, so wall time on a loaded or racing host can spend
	// the rest before dispatch admits the worker. Tests on this fixture keep
	// the stepped clock; a test of expiry sets OutcomeNow past the deadline.
	r.OutcomeNow = steppedOutcomeClock()
	return r, repo, project, scope, tasks
}
func TestStageOutcomeRepairNeedsFreshEndpointSlot(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r, _, project, scope, _ := configuredOutcomePreparation(t)
	endpoint := r.Deps.HelmProviderDefaults.Endpoints["fixture-two"]
	endpoint.MaxConcurrent = 1
	endpoint = endpoint.WithDigest()
	provider := dispatch.ProviderSpec{EndpointRef: endpoint.Name, Endpoint: &endpoint, Vendor: endpoint.Vendor(), Model: endpoint.Model}
	r.Deps.EndpointAdmission = &podjob.EndpointAdmission{Reader: r.APIReader, ReadyForDispatch: func() bool { return true }}
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{
		Namespace: project.Namespace, Name: "previous-outcome", UID: "first-job",
		Labels:          map[string]string{podjob.EndpointLabel: endpoint.Name},
		OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(scope, tidev1.GroupVersion.WithKind("Stage"))},
	}}
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	if err := r.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	started := metav1.Now()
	scope.Status.VerificationExecution = &tidev1.StageOutcomeExecution{StagePlannerExecution: tidev1.StagePlannerExecution{
		TargetRevision: 1, JobName: job.Name, JobUID: string(job.UID), DispatchStartedAt: &started, State: stageExecutionCompleted, Settled: true,
	}}
	check := func() error { return r.checkStageOutcomeEndpointCapacity(ctx, scope, provider) }
	scope.Status.PlannerExecution.TargetRevision = 1
	scope.Status.AdmittedRevision.Key.Revision = 1
	if err := check(); err == nil || !strings.Contains(err.Error(), "no longer active") {
		t.Fatalf("terminal Job passed current-attempt revalidation: %v", err)
	}
	scope.Status.PlannerExecution.TargetRevision = 2
	scope.Status.AdmittedRevision.Key.Revision = 2
	scope.Status.VerificationExecution.Settled = false
	if err := check(); err == nil || !strings.Contains(err.Error(), "no longer active") {
		t.Fatalf("unsettled predecessor permitted replacement: %v", err)
	}
	scope.Status.VerificationExecution.Settled = true
	scope.Status.VerificationExecution.JobUID = "other"
	if err := check(); err == nil || !strings.Contains(err.Error(), "identity changed") {
		t.Fatalf("foreign predecessor permitted replacement: %v", err)
	}
	scope.Status.VerificationExecution.JobUID = string(job.UID)
	if err := check(); err != nil {
		t.Fatalf("retained terminal Job blocked the new revision: %v", err)
	}
	busy := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Namespace: project.Namespace, Name: "busy", UID: "other-job", Labels: job.Labels}}
	if err := r.Create(ctx, busy); err != nil {
		t.Fatal(err)
	}
	if err := check(); err == nil || !strings.Contains(err.Error(), "capacity exhausted") {
		t.Fatalf("replacement borrowed a slot on a full endpoint: %v", err)
	}
	// The settled receipt cannot lend a repair a slot held by another
	// model on the same device, even when the repair uses a fresh alias.
	repair := endpoint
	repair.Name, repair.Model, repair.CapacityGroup = "repair-check", "other-model", "shared"
	repair = repair.WithDigest()
	endpoint.CapacityGroup = repair.CapacityGroup
	r.Deps.EndpointAdmission.Profiles = map[string]dispatch.InferenceEndpoint{
		endpoint.Name: endpoint.WithDigest(), repair.Name: repair,
	}
	provider = dispatch.ProviderSpec{EndpointRef: repair.Name, Endpoint: &repair, Vendor: repair.Vendor(), Model: repair.Model}
	if err := check(); err != podjob.ErrEndpointCapacityExhausted {
		t.Fatalf("repair bypassed another alias on the same device: %v", err)
	}
	if err := r.Delete(ctx, busy); err != nil {
		t.Fatal(err)
	}
	if err := check(); err != nil {
		t.Fatalf("repair did not resume after group release: %v", err)
	}
}

type endpointInventoryCounter struct {
	client.Reader
	jobLists int
}

func (c *endpointInventoryCounter) List(ctx context.Context, out client.ObjectList, opts ...client.ListOption) error {
	if _, ok := out.(*batchv1.JobList); ok {
		c.jobLists++
	}
	return c.Reader.List(ctx, out, opts...)
}

// The endpoint preflight grants nothing and Job creation repeats the binding
// check under the admission lock. Dispatch preparation consults it once; the
// many input revalidations before financial and Job writes never repeat it.
func TestStageOutcomeEndpointPreflightRunsOncePerPreparation(t *testing.T) {
	t.Parallel()
	r, repo, project, scope, _ := configuredOutcomePreparation(t)
	ctx := context.Background()
	counter := &endpointInventoryCounter{Reader: r.APIReader}
	r.Deps.EndpointAdmission = &podjob.EndpointAdmission{Reader: counter, ReadyForDispatch: func() bool { return true }}
	lease, err := testAdmissionLeaseStore(r.APIReader, r.Client).Acquire(ctx, project, "endpoint-preflight-once")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	// Each preflight lists the endpoint inventory twice: one observation and its fence.
	prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
	if err != nil {
		t.Fatal(err)
	}
	if counter.jobLists != 2 {
		t.Fatalf("new intent preparation ran %d endpoint inventory lists, want one preflight", counter.jobLists)
	}
	counter.jobLists = 0
	if _, err := r.verifyStageOutcomeDispatchInput(ctx, repo, prepared, project, lease, false); err != nil && counter.jobLists == 0 {
		t.Log("verify-input stopped before endpoint observation:", err)
	}
	if counter.jobLists != 0 {
		t.Fatalf("dispatch input revalidation repeated the endpoint preflight: %d inventory lists", counter.jobLists)
	}
	counter.jobLists = 0
	if _, err := r.prepareStageOutcomeWithLease(ctx, repo, prepared, lease); err != nil {
		t.Fatal(err)
	}
	if counter.jobLists != 2 {
		t.Fatalf("retained intent preparation ran %d endpoint inventory lists, want one preflight", counter.jobLists)
	}
}

func TestStageOutcomePreparationUsesOriginalLeaseAndAcceptedChildren(t *testing.T) {
	t.Parallel()
	r, repo, project, scope, _ := configuredOutcomePreparation(t)
	ctx := context.Background()
	lease, err := testAdmissionLeaseStore(r.APIReader, r.Client).Acquire(ctx, project, "preparation-test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	before := scope.Status.PlannerExecution.DeepCopy()
	prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
	if err != nil {
		t.Fatal(err)
	}
	e := prepared.Status.VerificationExecution
	if e == nil || e.State != stageExecutionRequested || e.Reservation != nil || e.JobUID != "" || e.OwnerUID != string(scope.UID) {
		t.Fatal("preparation borrowed planner authority or dispatched work")
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, prepared)
	if err != nil {
		t.Fatal(err)
	}
	if len(input.Subject.Children) != 2 || input.Caps.WallClockSeconds != 30 {
		t.Fatal("preparation lost accepted children or loop duration")
	}
	loop, err := stageadmission.ReadVerificationLoop(ctx, repo, prepared.Namespace, prepared.Spec.ProjectRef, input.Subject.Stage, e.ID)
	if err != nil || loop.CheckInitialOutcome(prepared) != nil {
		t.Fatal("preparation omitted immutable first evaluation membership", err)
	}
	if prepared.Status.PlannerExecution.ID != before.ID {
		t.Fatal("preparation changed planner receipt")
	}
	var jobs batchv1.JobList
	if err := r.List(ctx, &jobs); err != nil || len(jobs.Items) != 0 || r.Deps.Reservations.TotalReserved() != 0 {
		t.Fatal("preparation created work or coverage", err)
	}
	again, err := r.prepareStageOutcomeWithLease(ctx, repo, prepared, lease)
	if err != nil || again.Status.VerificationExecution.ID != e.ID {
		t.Fatal("preparation retry replaced original intent", err)
	}
}

func TestStageOutcomePreparationHoldsChangedAuthority(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"disabled", "recovery", "pending usage", "Stage protection", "Project protection", "lost Lease", "Project billing", "Stage verification halt", "planner unsettled", "changed accepted child", "loop budget zero", "loop estimate above cap", "workspace unbound", "signing identity", "memory"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			r, repo, project, scope, tasks := configuredOutcomePreparation(t)
			ctx := context.Background()
			lease, err := testAdmissionLeaseStore(r.APIReader, r.Client).Acquire(ctx, project, "held-fixture")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lease.Release(ctx) }()
			update := func(obj client.Object, status bool) {
				var err error
				if status {
					err = r.Status().Update(ctx, obj)
				} else {
					err = r.Update(ctx, obj)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "disabled":
				r.OutcomeDispatchEnabled = false
			case "recovery":
				r.Deps.Reservations = budget.NewRecoveringReservationStore()
			case "pending usage":
				project.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
				update(project, true)
			case "Stage protection":
				scope.Finalizers = nil
				update(scope, false)
			case "Project protection":
				project.Finalizers = nil
				update(project, false)
			case "lost Lease":
				if err := lease.Release(ctx); err != nil {
					t.Fatal(err)
				}
			case "Project billing":
				meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Held"})
				update(project, true)
			case "Stage verification halt":
				meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: "Held"})
				update(scope, true)
			case "planner unsettled":
				scope.Status.PlannerExecution.Settled = false
				update(scope, true)
			case "changed accepted child":
				tasks[0].Status.StageExecution.JobUID = "changed-original-job"
				update(tasks[0], true)
			case "loop budget zero":
				project.Spec.StageDefaults.Verification.BudgetCents = new(int64(0))
				update(project, false)
			case "loop estimate above cap":
				r.Deps.ReserveEstimateCents = 21
			case "workspace unbound":
				var pvc corev1.PersistentVolumeClaim
				if err := r.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: r.SharedPVCName}, &pvc); err != nil {
					t.Fatal(err)
				}
				pvc.Status.Phase = corev1.ClaimPending
				update(&pvc, true)
			case "signing identity":
				r.Deps.SigningKey = []byte("different")
			case "memory":
				project.Spec.Memory = &tidev1.MemoryRequest{}
				update(project, false)
			}
			prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
			if err == nil || prepared != nil {
				t.Fatal("held authority produced outcome intent", err)
			}
			var current tidev1.Stage
			if err := r.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil {
				t.Fatal(err)
			}
			if current.Status.VerificationExecution != nil || r.Deps.Reservations.TotalReserved() != 0 {
				t.Fatal("hold wrote independent receipt or reservation")
			}
		})
	}
}

func TestStageOutcomePreparationEstimateEquality(t *testing.T) {
	t.Parallel()
	r, repo, project, scope, _ := configuredOutcomePreparation(t)
	r.Deps.ReserveEstimateCents = 20
	ctx := context.Background()
	lease, err := testAdmissionLeaseStore(r.APIReader, r.Client).Acquire(ctx, project, "equal-budget")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	if _, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease); err != nil {
		t.Fatal("equal initial loop estimate must fit", err)
	}
}

func TestStageTaskNotificationTargetsOriginalContainingStage(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"current", "old revision still wakes original", "replaced parent", "foreign Project", "legacy", "no Project", "no Stage"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			r, _, _, scope, tasks := configuredOutcomePreparation(t)
			task := tasks[0].DeepCopy()
			switch scenario {
			case "old revision still wakes original":
				task.Spec.StageRef.Revision++
			case "replaced parent":
				task.Spec.StageRef.UID = "replacement"
			case "foreign Project":
				task.Spec.ProjectRef.UID = "foreign"
			case "legacy":
				task.Spec.PlanRef = "legacy-plan"
			case "no Project":
				task.Spec.ProjectRef = nil
			case "no Stage":
				task.Spec.StageRef = nil
			}
			reads := &apiReads{Reader: r.APIReader, scheme: r.Client.Scheme(), counts: map[string]int{}}
			r.APIReader = reads
			requests := r.taskContainingStage(context.Background(), task)
			if len(reads.counts) != 0 {
				t.Errorf("Task notification read past the informer cache: %s", formatBudget(reads.counts, 1))
			}
			shouldWake := scenario == "current" || scenario == "old revision still wakes original"
			if shouldWake && (len(requests) != 1 || requests[0].NamespacedName != client.ObjectKeyFromObject(scope)) || !shouldWake && len(requests) != 0 {
				t.Fatal("notification used mutable names or unrelated lineage", requests)
			}
		})
	}
}

func TestStageOutcomeReconcileContinuesAfterSettledPlannerRecovery(t *testing.T) {
	t.Parallel()
	r, _, _, scope, _ := configuredOutcomePreparation(t)
	ctx := context.Background()
	r.OutcomeDispatchEnabled = false
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, req.NamespacedName, scope); err != nil {
		t.Fatal(err)
	}
	if scope.Status.VerificationExecution != nil {
		t.Fatal("production gate created outcome intent")
	}
	c := meta.FindStatusCondition(scope.Status.Conditions, "OutcomeIntentReady")
	if c == nil || c.Reason != "OutcomeDispatchDisabled" {
		t.Fatal("settled planner recovery swallowed outcome observation", c)
	}
	r.OutcomeDispatchEnabled = true
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, req.NamespacedName, scope); err != nil {
		t.Fatal(err)
	}
	if scope.Status.VerificationExecution == nil || !meta.IsStatusConditionTrue(scope.Status.Conditions, "OutcomeIntentReady") || meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready") {
		t.Fatal("accepted children did not reach independent preparation while Stage remained unaccepted")
	}
}

func TestStageOutcomeReconcileHoldsUnarchivedHistoricalPlanner(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"different producer", "different digest", "different revision", "missing admission", "missing plan"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			r, _, _, scope, _ := configuredOutcomePreparation(t)
			ctx := context.Background()
			key := client.ObjectKeyFromObject(scope)
			switch scenario {
			case "different producer":
				scope.Spec.Plan.Artifact.ExecutionID = "different-producer"
			case "missing plan":
				scope.Spec.Plan = nil
			}
			if err := r.Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, key, scope); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "different digest":
				scope.Status.AdmittedRevision.Key.PlanDigest = strings.Repeat("a", 64)
			case "different revision":
				scope.Status.AdmittedRevision.Key.Revision++
			case "missing admission":
				scope.Status.AdmittedRevision = nil
			}
			if err := r.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, key, scope); err != nil {
				t.Fatal(err)
			}
			handled, err := r.recoverStagePlannerOutput(ctx, scope)
			if !handled || err == nil || !strings.Contains(err.Error(), "acknowledged exact charge") {
				t.Fatal("historical recovery bypassed required charge archive", handled, err)
			}
			if err := r.Get(ctx, key, scope); err != nil {
				t.Fatal(err)
			}
			if scope.Status.PlannerExecution.SettledCostCents != nil || scope.Status.VerificationExecution != nil {
				t.Fatal("historical recovery invented charge or new outcome authority")
			}
		})
	}
}

func TestStageOutcomePreparationLeavesRoomForJobGrace(t *testing.T) {
	t.Parallel()
	r, repo, project, scope, _ := configuredOutcomePreparation(t)
	ctx := context.Background()
	lease, err := testAdmissionLeaseStore(r.APIReader, r.Client).Acquire(ctx, project, "duration-test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	prepared, err := r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, prepared)
	if err != nil {
		t.Fatal(err)
	}
	duration := input.Subject.Policy.Policy.Verification.MaxDuration.Seconds()
	if float64(input.Caps.WallClockSeconds+int(podjob.DefaultWallClockGraceSeconds)) >= duration {
		t.Fatal("initial worker and Job grace exhaust full loop before admission", input.Caps.WallClockSeconds, duration)
	}
}

func TestStageOutcomePreparationRuntimeDurationAllocation(t *testing.T) {
	t.Parallel()
	r, _, project, scope, _ := configuredOutcomePreparation(t)
	for _, test := range []struct {
		seconds int64
		worker  int
		hold    bool
	}{
		{seconds: 80, hold: true}, {seconds: 81, worker: 1}, {seconds: 120, worker: 30},
		{seconds: 600, worker: 390}, {seconds: 720, worker: 480}, {seconds: 1200, worker: 840},
		{seconds: 1260, worker: 900}, {seconds: 3600, worker: 3240}, {seconds: 86400, worker: 3600},
	} {
		t.Run(fmt.Sprint(test.seconds), func(t *testing.T) {
			policy := stageadmission.ResolvePolicy()
			policy.Policy.Verification.MaxDuration = &metav1.Duration{Duration: time.Duration(test.seconds) * time.Second}
			_, _, caps, err := r.stageOutcomePreparationRuntime(project, scope, policy)
			if (err != nil) != test.hold || !test.hold && caps.WallClockSeconds != test.worker {
				t.Fatal("original loop runtime allocation", caps.WallClockSeconds, err)
			}
		})
	}
}
