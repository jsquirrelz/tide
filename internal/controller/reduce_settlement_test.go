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
	"context"
	"encoding/json"
	"fmt"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/owner"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

var _ = Describe("Reduce settlement API recovery", Label("envtest"), func() {
	It("persists the aggregate lane and recovers its acknowledgement without an envelope", func() {
		ctx := context.Background()
		project := makeProjectForTask("reduce-settlement-api-project")
		DeferCleanup(func() { cleanupProject(project.Name) })
		source := &tide.Task{
			ObjectMeta: metav1.ObjectMeta{Name: "reduce-settlement-api-source", Namespace: project.Namespace},
			Spec: tide.TaskSpec{PlanRef: "fixture-plan", FilesTouched: []string{"source.go"}, DeclaredOutputPaths: []string{"output.txt"}, PromptPath: "fixture/prompt.json",
				Tidepool: &tide.TidepoolSpec{N: 2, Reduce: &tide.ReduceSpec{Strategy: reduceStrategyFilter, MinSuccess: 1}}},
		}
		Expect(k8sClient.Create(ctx, source)).To(Succeed())
		DeferCleanup(func() { cleanupTask(source.Name) })
		stale := source.DeepCopy()
		apiClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		interrupted := false
		c := interceptor.NewClient(apiClient, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			if task, ok := obj.(*tide.Task); ok && task.Status.ReduceRolledUpUID != "" && !interrupted {
				interrupted = true
				return fmt.Errorf("fixture interrupted source acknowledgement")
			}
			return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
		}})
		usage := dispatch.Usage{EstimatedCostCents: 10, InputTokens: 8, OutputTokens: 2, CostUnknown: true}
		Expect(budget.RollUpReduceUsage(ctx, c, project, source, usage)).NotTo(Succeed())
		Expect(interrupted).To(BeTrue())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.PendingUsage).NotTo(BeNil())
		Expect(project.Status.Budget.PendingUsage.Lane).To(Equal("reduce"))
		Expect(project.Status.Budget.PendingUsage.SourceCostCents).To(Equal(int64(10)))
		Expect(budget.FinishPendingUsage(ctx, k8sClient, k8sClient, project)).To(Succeed())
		Expect(budget.RollUpReduceUsage(ctx, k8sClient, project, stale, usage)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(source), source)).To(Succeed())
		Expect(source.Status.ReduceRolledUpUID).To(Equal(budget.ReduceDispatchID(source)))
		Expect(source.Status.LoopStatus.CostCents).To(Equal(int64(10)))
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(10)))
		Expect(project.Status.Budget.TokensSpent).To(Equal(int64(10)))
		Expect(project.Status.Budget.UnknownCostDispatches).To(Equal(int64(1)))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
	})
})

// Charge each of the six production branches through its real handler. The
// winner-processing marker cannot acknowledge a failed or uncertain charge.
func TestReduceSettlementRecovery(t *testing.T) {
	for _, family := range []string{reduceStrategyJudge, reduceStrategyFilter, reduceStrategyTournament} {
		for _, winner := range []bool{false, true} {
			for _, fault := range []string{"stale", "tally_failed", "tally_response_lost", "ack_failed", "outcome_failed", "outcome_response_lost", "missing_persisted_usage"} {
				if fault == "missing_persisted_usage" && family != reduceStrategyTournament {
					continue
				}
				t.Run(fmt.Sprintf("%s/winner=%v/%s", family, winner, fault), func(t *testing.T) {
					ctx := context.Background()
					scheme := fakeSchemeWithAll(t)
					project := newFilterTestProject("settlement-project")
					reduce := newFilterReduceFixture("settlement-reduce", 1)
					reduce.Spec.Tidepool.Reduce.Strategy = family
					reduce.Status.Attempt = 1
					reduce.Status.Phase = tide.LevelPhaseRunning
					sibling := newFilterCandidateFixture("settlement-sibling", 0)
					sibling.Labels[owner.LabelTidepoolGroup] = reduce.Name
					sibling.Labels[owner.LabelTidepoolRole] = tidepoolRoleSibling
					phase := &tide.Phase{ObjectMeta: metav1.ObjectMeta{Name: "seam", Namespace: project.Namespace, UID: "seam-uid"}}
					plan := &tide.Plan{ObjectMeta: metav1.ObjectMeta{Name: "host", Namespace: project.Namespace, UID: "host-uid"}, Spec: tide.PlanSpec{PhaseRef: phase.Name}}
					verdict := dispatch.VerdictBlocked
					if winner {
						verdict = dispatch.VerdictApproved
					}
					usage := dispatch.Usage{EstimatedCostCents: 10, InputTokens: 8, OutputTokens: 2, CostUnknown: true}
					if family == reduceStrategyTournament {
						reduce.Spec.Tidepool.Rung = "phase"
						sibling.Spec.Rung, sibling.Spec.PlanRef = "phase", plan.Name
						reduce.Status.TournamentPanelLandedUID = fmt.Sprintf("%s-1", reduce.UID)
						reduce.Status.PersistedPanelDecisions = []tide.TournamentPanelDecision{{CandidateName: sibling.Name, Verdict: string(verdict)}}
						reduce.Status.PersistedPanelUsage = usageToPersisted(usage)
						if fault == "missing_persisted_usage" {
							reduce.Status.PersistedPanelUsage = nil
						}
					}
					base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, reduce, sibling, phase, plan).
						WithStatusSubresource(project, reduce, sibling, phase, plan).Build()
					if err := base.Get(ctx, client.ObjectKeyFromObject(reduce), reduce); err != nil {
						t.Fatal(err)
					}
					stale := reduce.DeepCopy()
					injected := false
					c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
						charge, ack, outcome := false, false, false
						if p, ok := obj.(*tide.Project); ok {
							charge = p.Status.Budget.CostSpentCents == 10
						}
						if task, ok := obj.(*tide.Task); ok && task.UID == reduce.UID {
							ack = reduceBillingMarker(task, family) != ""
							outcome = task.Status.TidepoolWinnerSettledUID != ""
						}
						matches := charge && (fault == "tally_failed" || fault == "tally_response_lost") || ack && fault == "ack_failed" || outcome && (fault == "outcome_failed" || fault == "outcome_response_lost")
						if !injected && matches {
							injected = true
							if fault == "tally_response_lost" || fault == "outcome_response_lost" {
								if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
									return err
								}
							}
							return fmt.Errorf("fixture interrupted %s", fault)
						}
						return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
					}})
					reader := newMapEnvReader()
					out := dispatch.EnvelopeOut{Usage: usage, Verdict: &dispatch.GateDecision{Verdict: verdict}}
					reader.SetOut(string(sibling.UID), out)
					if winner {
						out.Reduce = &dispatch.ReduceOutcome{Winner: sibling.Name}
					}
					reader.SetOut(string(reduce.UID), out)
					r := &TaskReconciler{Client: c, Scheme: scheme, Deps: TaskReconcilerDeps{EnvReader: reader, Reservations: budget.NewReservationStore()}}
					reservationKey := string(reduce.UID)
					switch family {
					case reduceStrategyFilter:
						reservationKey = filterVerifierReservationKey(string(sibling.UID))
					case reduceStrategyTournament:
						reservationKey = fmt.Sprintf("%s-seat0", filterVerifierReservationKey(string(sibling.UID)))
					}
					r.Deps.Reservations.Reserve(reservationKey, 25)
					complete := func(task *tide.Task) error {
						siblings := []tide.Task{*sibling.DeepCopy()}
						switch family {
						case reduceStrategyJudge:
							_, err := r.handleJobCompletion(ctx, task, project, nil)
							return err
						case reduceStrategyFilter:
							_, err := r.handleTidepoolFilterCompletion(ctx, task, project, siblings)
							return err
						default:
							_, err := r.dispatchTournamentReduce(ctx, task, project, siblings)
							return err
						}
					}
					err := complete(reduce)
					if fault == "missing_persisted_usage" {
						if err == nil {
							t.Error("missing persisted usage accepted as zero")
						}
						if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
							t.Fatal(err)
						}
						if err := base.Get(ctx, client.ObjectKeyFromObject(reduce), reduce); err != nil {
							t.Fatal(err)
						}
						if project.Status.Budget.CostSpentCents != 0 || reduceBillingMarker(reduce, family) != "" || reduce.Status.TidepoolWinnerSettledUID != "" {
							t.Fatal("unproven panel charge was acknowledged")
						}
						return
					}
					if fault == "stale" {
						if err != nil {
							t.Fatal(err)
						}
					} else {
						if !injected || err == nil {
							t.Errorf("interrupted charge/outcome must retry: injected=%v err=%v", injected, err)
						}
						want := int64(25)
						if fault == "outcome_failed" || fault == "outcome_response_lost" {
							want = 0
						}
						if got := r.Deps.Reservations.ReservedFor(reservationKey); got != want {
							t.Errorf("reservation=%d want=%d", got, want)
						}
						if err := base.Get(ctx, client.ObjectKeyFromObject(reduce), stale); err != nil {
							t.Fatal(err)
						}
					}
					if err := complete(stale); err != nil {
						t.Fatal(err)
					}
					if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
						t.Fatal(err)
					}
					if err := base.Get(ctx, client.ObjectKeyFromObject(reduce), reduce); err != nil {
						t.Fatal(err)
					}
					if b := project.Status.Budget; b.CostSpentCents != 10 || b.TokensSpent != 10 || b.UnknownCostDispatches != 1 || b.PendingUsage != nil {
						t.Errorf("one charge required: %+v", b)
					}
					if reduce.Status.LoopStatus.CostCents != 10 || reduceBillingMarker(reduce, family) == "" {
						t.Errorf("missing source acknowledgement/cost: marker=%q cost=%d", reduceBillingMarker(reduce, family), reduce.Status.LoopStatus.CostCents)
					}
					if family != reduceStrategyTournament && !winner && reduce.Status.Phase != tide.LevelPhaseFailed {
						t.Errorf("failed outcome was lost: phase=%s", reduce.Status.Phase)
					}
				})
			}
		}
	}
}

func reduceBillingMarker(task *tide.Task, family string) string {
	if family == reduceStrategyJudge {
		return task.Status.ExecutorRolledUpUID
	}
	data, _ := json.Marshal(task.Status)
	var record struct {
		ReduceRolledUpUID string `json:"reduceRolledUpUID"`
	}
	_ = json.Unmarshal(data, &record)
	return record.ReduceRolledUpUID
}
