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

package kind_integration

// tournament_test.go — Layer B kind integration test for Phase 61 FAN-05
// plan 61-07: the zero/cheap-spend, stub-image mechanics prong proving the
// WHOLE cost-gated tournament-selection round end-to-end at the plan seam
// — the "cheap-tier laps shake out mechanics first" backstop (D-15) that
// unblocks the billable proof (61-08). Mirrors generate_filter_ceiling_
// test.go's Describe/It shape (feature + guarantee in the description,
// Label("kind"), Serial) — the closest end-to-end analog (61-CONTEXT.md:
// "the closest analog end-to-end: config gate + planner-emitted request
// authority... park-never-degrade... deterministic pick... salvage record +
// prune... atomic round reservation... both-legs live proof").
//
// Per Pitfall 6/T-61-06 (a read-back bug folding every candidate to
// BLOCKED), this spec drives the FULL path on a live single-node kind
// cluster with stub images:
//   - config-declared leg: N=3 candidate planner siblings dispatch off the
//     shared chart gate's own N (subagent.tournament.levels.plan.n:3,
//     testdata/tournament-fixture/config-declared.yaml) against
//     tourn-cfg-plan (no spec.tournament field on the CR at all).
//   - planner-emitted leg: N=2 candidates dispatch off tourn-pe-plan's own
//     spec.tournament.n:2 request, proving request-N overrides the chart
//     default (61-CONTEXT D-10).
//   - Each candidate lands its OWN independent K=2 panel verdict
//     (dispatchTournamentPanel — N*K Jobs total, zero head-to-head Job —
//     D-01/D-02).
//   - rankTournamentCandidates' deterministic D-03 tie-break (severity
//     score -> blockers -> findings -> lowest LabelTidepoolIndex) picks a
//     winner; since every panel seat in this fixture is untoken (resolves
//     to the stub's default APPROVED verdict), every candidate ties and the
//     tie breaks to s0 — mirrored from generate_filter_ceiling_test.go's
//     identical precedent.
//   - The REAL "+1" graft-merge Job (ensureTournamentMerge,
//     tournament_merge.go) dispatches as a synthetic (N+1)th tidepool
//     member, is re-stamped LabelTidepoolWinner on its own Succeeded (never
//     the original bracket winner sibling — D-05's own "supersedes the
//     bracket winner's own stamp"), and its real child ("stub-task-1")
//     materializes under the seam via the UNMODIFIED ensureRungWinnerCarried
//     — the SAME winner-only materialization tail every other rung winner
//     uses (57-19/22/23).
//   - The round's salvage record stages via a dedicated tide-push Job
//     (D-08) and the bracket-candidate branch prune Job dispatches (D-08,
//     59 D-11 carried) — TournamentSalvagePruned flips True on the round's
//     own reduce Task once both steps have been attempted.
//   - rails-overmaxshape leg: tourn-rail-plan's Project sets
//     spec.fanout.maxShape:2 below the shared chart gate's n:3 — the round
//     parks BEFORE any seed Task is ever created (TournamentRoundParked /
//     TournamentOverMaxShape on the Plan itself), zero siblings, no OOM, no
//     silent degrade (D-03).
//   - mutual-exclusion leg: tourn-mx-plan authors BOTH spec.generateFilter
//     AND spec.tournament — the D-12 admission check parks loudly
//     (DynamicWorkflowConflict / TournamentGenerateFilterBothEnabled)
//     BEFORE either round trigger fires, so NEITHER a generate-filter NOR a
//     tournament seed Task is ever created.
//
// All four scenarios run CONCURRENTLY from ONE shared namespace + a single
// Helm posture (subagent.tournament.levels.plan enabled, generateFilter
// left at its OWN chart default OFF) — cheaper than a per-scenario release
// lifecycle (constrained-VM recipe, CLAUDE.md) and a stronger proof that
// the four scenarios' rounds don't interfere with each other when the SAME
// manager reconciles them in parallel. A single It asserts all four via
// separate By() sections, mirroring generate_filter_ceiling_test.go's own
// single-It/multiple-By() shape.
//
// Salvage/prune's non-winner branch prune is asserted as ATTEMPTED, not as
// "branches actually deleted" — the SAME structural asymmetry generate_
// filter_ceiling_test.go's own header comment discloses: a zero-spend
// planner-role stub candidate never commits a tide/wt-<uid> branch in the
// first place (dispatchPlannerSuccess is checked FIRST on Role=="planner"
// and returns before ever touching a worktree), so there is genuinely
// nothing to delete; stageAndPruneTournamentRound treats a prune-Job
// FAILURE as non-fatal (an Event, not a block), so this spec asserts the
// prune Job was DISPATCHED and the round's own TournamentSalvagePruned
// once-only marker still reaches True regardless of the prune Job's own
// outcome.
import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

const (
	tournamentNS = "tournament-fixture-test"

	// tournamentPENS is the SECOND, isolated namespace the planner-emitted
	// leg lives in — see testdata/tournament-fixture/planner-emitted.yaml's
	// own header comment for the full "stub-task-1 name collision"
	// rationale: two tournament rounds at the SAME rung (plan) in the SAME
	// namespace would both try to materialize a winner-carried child
	// literally named "stub-task-1" (cmd/stub-subagent's
	// dispatchPlannerSuccess names it unconditionally, not scoped by round).
	tournamentPENS = "tournament-fixture-test-pe"

	// tournamentCfgN/tournamentCfgK mirror the shared chart posture opened
	// by testdata/tournament-fixture/config-declared.yaml (subagent.
	// tournament.levels.plan: n:3, panel.k:2) — the config-declared leg's
	// candidate/seat counts.
	tournamentCfgN = 3
	tournamentCfgK = 2

	// tournamentPEN is tourn-pe-plan's own spec.tournament.n:2 request —
	// deliberately DIFFERENT from tournamentCfgN, proving the request
	// overrides the chart default (D-10).
	tournamentPEN = 2

	// tournamentSalvagePrunedCondition mirrors internal/controller/
	// generate_filter_salvage.go's package-local
	// conditionTournamentSalvagePruned constant — a literal string copy
	// (that package is not importable from this test package; the
	// constant's own doc comment states it is deliberately package-local,
	// mirroring hosting_chain.go's identical GenerateFilterRoundParked/
	// TournamentRoundParked precedent).
	tournamentSalvagePrunedCondition = "TournamentSalvagePruned"

	// tournamentRoundParkedCondition/tournamentOverMaxShapeReason mirror
	// internal/controller/hosting_chain.go's package-local
	// conditionTournamentRoundParked/reasonTournamentOverMaxShape.
	tournamentRoundParkedCondition = "TournamentRoundParked"
	tournamentOverMaxShapeReason   = "TournamentOverMaxShape"
)

// tournamentFixtureDir resolves testdata/tournament-fixture/, mirroring
// genFilterFixtureDir's/verifyPanelChartDir's own filepath.Join convention.
func tournamentFixtureDir(name string) string {
	return filepath.Join("testdata", "tournament-fixture", name)
}

var _ = Describe("Tournament-selection round — zero/cheap-spend bracket + graft-merge mechanics at the plan seam (FAN-05)", Label("kind"), Serial, func() {
	BeforeEach(func() {
		skipIfCRDsOnlyMode()

		By("Reconfiguring the shared \"tide\" release: tournament enabled at the plan level (n:3, k:2 dominance panel) + panel-verifier repointed to the stub image")
		out, err := runHelm(tournamentHelmArgs(true)...)
		Expect(err).NotTo(HaveOccurred(), "helm upgrade (tournament enabled) failed: %s", out)
		waitForControllerReady()

		createNamespace(tournamentNS)
		createNamespace(tournamentPENS)

		By("Applying the fixture Namespaces + tide-secrets Secrets (two namespaces — see namespace-pe.yaml's header comment)")
		Expect(applyFile(tournamentFixtureDir("namespace.yaml"))).To(Succeed())
		Expect(applyFile(tournamentFixtureDir("namespace-pe.yaml"))).To(Succeed())

		By("Provisioning a REAL in-cluster git remote (git-http-server + demo-remote-pvc) — salvage staging/prune need a real push target")
		loadRequiredImage(mediumHTTPDemoInitImage)
		loadRequiredImage(mediumHTTPServerImage)
		Expect(applyYAML(mediumDemoRemotePVCYAML(tournamentNS))).To(Succeed(),
			"demo-remote-pvc must be created in "+tournamentNS)
		Expect(applyYAML(mediumDemoRemoteInitJobYAML(tournamentNS))).To(Succeed(),
			"demo-remote-init Job must be applied into "+tournamentNS)
		Eventually(func() error {
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfigPath,
				"wait", "--for=condition=Complete",
				"job/demo-remote-init", "-n", tournamentNS, "--timeout=10s")
			cmdOut, cmdErr := cmd.CombinedOutput()
			if cmdErr != nil {
				return fmt.Errorf("demo-remote-init Job not yet Complete: %w\n%s", cmdErr, cmdOut)
			}
			return nil
		}, 2*time.Minute, 5*time.Second).Should(Succeed(),
			"demo-remote-init Job must reach Complete within 2 minutes")

		Expect(applyYAML(mediumGitHTTPServerYAML(tournamentNS))).To(Succeed(),
			"git-http-server Deployment+Service must be applied into "+tournamentNS)
		Eventually(func() error {
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfigPath,
				"wait", "--for=condition=Available",
				"deployment/git-http-server", "-n", tournamentNS, "--timeout=10s")
			cmdOut, cmdErr := cmd.CombinedOutput()
			if cmdErr != nil {
				return fmt.Errorf("git-http-server Deployment not yet Available: %w\n%s", cmdErr, cmdOut)
			}
			return nil
		}, 2*time.Minute, 5*time.Second).Should(Succeed(),
			"git-http-server Deployment must reach Available within 2 minutes")

		By("Applying the four disjoint scenario trees (config-declared, planner-emitted, rails-overmaxshape, mutual-exclusion)")
		Expect(applyFile(tournamentFixtureDir("hierarchy.yaml"))).To(Succeed())
		Expect(applyFile(tournamentFixtureDir("planner-emitted.yaml"))).To(Succeed())
		Expect(applyFile(tournamentFixtureDir("rails-overmaxshape.yaml"))).To(Succeed())
		Expect(applyFile(tournamentFixtureDir("mutual-exclusion.yaml"))).To(Succeed())

		// Every target Plan below bypasses the planner entirely
		// (config-declared-shaped hand-authoring) — reconcileWaveMaterialization's
		// own convergence (needed for a winner-carried Task child to make its
		// Plan reach Succeeded) is gated on ValidationState=Validated, stamped
		// by handlePlannerJobCompletion in a REAL planner flow. Mirrors
		// generate_filter_ceiling_test.go's / tidepool_ceiling_test.go's
		// identical precondition setup, extended to all four target Plans
		// (tourn-pe-plan lives in the SECOND namespace, tournamentPENS).
		for _, target := range []struct{ ns, name string }{
			{tournamentNS, "tourn-cfg-plan"},
			{tournamentPENS, "tourn-pe-plan"},
			{tournamentNS, "tourn-rail-plan"},
			{tournamentNS, "tourn-mx-plan"},
		} {
			ns, name := target.ns, target.name
			Eventually(func() error {
				var pl tideprojectv1alpha3.Plan
				if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: ns}, &pl); err != nil {
					return err
				}
				if pl.Status.ValidationState == "Validated" {
					return nil
				}
				patch := client.MergeFrom(pl.DeepCopy())
				pl.Status.ValidationState = "Validated"
				return k8sClient.Status().Patch(ctx, &pl, patch)
			}, 30*time.Second, time.Second).Should(Succeed(),
				"%s/%s must accept the ValidationState=Validated stamp", ns, name)
		}
	})

	AfterEach(func() {
		if CurrentSpecReport().Failed() {
			for _, ns := range []string{tournamentNS, tournamentPENS} {
				dumpNamespaceState(ns)
				dumpCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
				cmd := exec.CommandContext(dumpCtx, "kubectl", "--kubeconfig", kubeconfigPath,
					"get", "task,plan,phase,milestone,project", "-n", ns, "-o", "yaml")
				cmdOut, _ := cmd.CombinedOutput()
				cancel()
				GinkgoWriter.Printf("--- kubectl get task,plan,phase,milestone,project -o yaml (%s) ---\n%s", ns, string(cmdOut))
			}
			exportKindLogs()
		}
		deleteNamespaceAndWait(tournamentNS)
		deleteNamespaceAndWait(tournamentPENS)

		By("Restoring the shared \"tide\" release to its baseline tournament config")
		out, err := runHelm(tournamentHelmArgs(false)...)
		Expect(err).NotTo(HaveOccurred(), "helm upgrade (tournament reverted) failed: %s", out)
		waitForControllerReady()
	})

	It("drives a real bracket + graft-merge round to winner-only materialization + salvage + prune at both trigger legs, and parks (never degrades) the rails/D-12 legs", func() {
		By("=== config-declared leg: tourn-cfg-plan (N=3 from the shared chart gate, no spec.tournament field) ===")
		var cfgPlan tideprojectv1alpha3.Plan
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "tourn-cfg-plan", Namespace: tournamentNS}, &cfgPlan)).To(Succeed())
		cfgRound := tournamentAssertRoundConverges(tournamentNS, "tourn-cfg-plan", string(cfgPlan.UID), tournamentCfgN, tournamentCfgK)
		tournamentAssertSalvageAndPrune(tournamentNS, cfgRound)

		By("=== planner-emitted leg: tourn-pe-plan (N=2 from spec.tournament.n, overriding the chart's n:3; its own isolated namespace) ===")
		var pePlan tideprojectv1alpha3.Plan
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "tourn-pe-plan", Namespace: tournamentPENS}, &pePlan)).To(Succeed())
		peRound := tournamentAssertRoundConverges(tournamentPENS, "tourn-pe-plan", string(pePlan.UID), tournamentPEN, tournamentCfgK)
		tournamentAssertSalvageAndPrune(tournamentPENS, peRound)

		By("=== rails-overmaxshape leg: tourn-rail-plan (fanout.maxShape:2 below the chart's n:3 -> park, zero siblings) ===")
		tournamentAssertOverMaxShapePark(tournamentNS, "tourn-rail-plan")

		By("=== mutual-exclusion leg: tourn-mx-plan (both spec.generateFilter AND spec.tournament authored -> D-12 park, neither round fires) ===")
		tournamentAssertMutualExclusionPark(tournamentNS, "tourn-mx-plan")

		GinkgoWriter.Println("FAN-05: zero/cheap-spend tournament-selection round verified live — both trigger legs, N*K panel, deterministic bracket rank, real graft-merge dispatch, winner-only materialization via winner-carry, salvage staged, prune attempted; the rails over-maxShape park and the D-12 mutual-exclusion park both hold (zero siblings, zero OOM, zero silent degrade)")
	})
})

// tournamentHelmArgs builds the full `helm upgrade --install tide <chart>`
// argument list for the shared release (mirrors genFilterHelmArgs'/
// verifyPanelHelmArgs' own baseline exactly — duplicated per this
// codebase's own established per-file convention). enable=true additionally
// opens the tournament gate at the plan level (n:3, k:2 dominance panel via
// -f testdata/tournament-fixture/config-declared.yaml) and repoints the
// panel-verifier dispatch image at the ALREADY kind-loaded stub-subagent,
// so BOTH the candidate planner dispatches and their K-seat panel verdicts
// resolve to a deterministic, zero-spend path. enable=false omits both,
// restoring the chart's own defaults (tournament OFF at every level, D-15;
// a real, unreachable-in-kind tide-langgraph-verifier image).
func tournamentHelmArgs(enable bool) []string {
	nonce := fmt.Sprintf("%d", time.Now().UnixNano())
	args := []string{
		"upgrade", "--install", "tide", tournamentChartDir(),
		"--create-namespace", "-n", kindControllerNamespace,
		"--kubeconfig", kubeconfigPath,
	}
	if enable {
		// D-11: opens ONLY the tournament gate at "plan" — the shared
		// release's generateFilter gate stays at its own chart default OFF
		// (T-61-05: the gate is opened only in the fixture override, never
		// the shipped default), so the mutual-exclusion scenario's D-12
		// park proves it fires from CR-level dual-authorship alone.
		args = append(args, "-f", tournamentFixtureDir("config-declared.yaml"))
	}
	args = append(args,
		"--set", "controllerManager.manager.image.repository=controller",
		"--set", "controllerManager.manager.image.tag=test",
		"--set", "controllerManager.manager.image.pullPolicy=IfNotPresent",
		"--set", "images.stubSubagent.tag=test",
		"--set", "images.stubSubagent.pullPolicy=IfNotPresent",
		"--set", "subagent.defaults.image=ghcr.io/jsquirrelz/tide-stub-subagent:test",
		"--set", "images.credProxy.tag=test",
		"--set", "images.credProxy.pullPolicy=IfNotPresent",
		"--set", "images.tideReporter.tag=test",
		"--set", "images.tideReporter.pullPolicy=IfNotPresent",
		"--set", "images.tideImport.tag=test",
		"--set", "images.tideImport.pullPolicy=IfNotPresent",
		"--set", "images.tideLanggraphVerifier.tag=test",
		"--set", "images.tideLanggraphVerifier.pullPolicy=IfNotPresent",
		"--set", "images.tidePush.tag=test",
		"--set", "images.tidePush.pullPolicy=IfNotPresent",
		"--set-string", "controllerManager.manager.podAnnotations.tideproject\\.k8s/restart-nonce="+nonce,
		"--set", "workspaces.pvc.accessModes={ReadWriteOnce}",
		"--set", "dashboard.enabled=false",
	)
	if !enable {
		// Restore the real (unreachable-in-kind) verifier image the chart
		// ships by default — -f is omitted above so subagent.tournament.
		// levels.plan reverts to the chart's own enabled:false/panel:null.
		args = append(args, "--set", "images.tideLanggraphVerifier.repository=ghcr.io/jsquirrelz/tide-langgraph-verifier")
	}
	args = append(args, "--wait", "--timeout", "5m")
	return args
}

// tournamentChartDir resolves charts/tide the same way applyController()/
// genFilterChartDir()/verifyPanelChartDir() do — duplicated per this
// codebase's own established per-file convention.
func tournamentChartDir() string {
	chartDirRel := filepath.Join("..", "..", "..", "charts", "tide")
	chartDir, err := filepath.Abs(chartDirRel)
	Expect(err).NotTo(HaveOccurred(), "resolve charts/tide dir")
	return chartDir
}

// tournamentRoundName mirrors internal/controller/hosting_chain.go's
// unexported tournamentRoundName exactly (a literal reconstruction — that
// function is unexported and this test package cannot import internal/
// controller without creating an import cycle risk across the kind suite's
// own established package boundary, generate_filter_ceiling_test.go's own
// genFilterRoundName precedent).
func tournamentRoundName(level, targetUID string) string {
	return fmt.Sprintf("tide-tournament-%s-%s", level, targetUID)
}

// tournamentSiblingName mirrors reporter.ExpandTidepool's deterministic
// sibling naming ("<logicalName>-s<i>"), matching genFilterSiblingName's/
// ceilingSiblingNames' identical precedent.
func tournamentSiblingName(round string, i int) string {
	return fmt.Sprintf("%s-s%d", round, i)
}

// tournamentMergeMemberName mirrors internal/controller/tournament_merge.go's
// unexported tournamentMergeMemberName exactly (reduce.Name + "-merge").
func tournamentMergeMemberName(round string) string {
	return round + "-merge"
}

// tournamentTaskPhase reads a Task's Status.Phase in ns ("" if not found
// yet) — mirrors genFilterTaskPhase's identical precedent.
func tournamentTaskPhase(ns, name string) string {
	t := &tideprojectv1alpha3.Task{}
	if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: ns}, t); err != nil {
		return ""
	}
	return t.Status.Phase
}

// tournamentAssertRoundConverges drives ONE tournament round through the
// WHOLE mechanics path (n candidates, k seats each) and asserts every
// must_have truth this plan's acceptance criteria states, up to (but not
// including) the salvage/prune assertions (a separate helper, since they
// must run AFTER this function proves the round itself reached Succeeded —
// stageAndPruneTournamentRound only fires from ensureTournamentMerge's own
// carryDone branch). ns lets the caller isolate a leg into its own
// Namespace (planner-emitted.yaml's own "stub-task-1 collision" rationale).
// Returns the round's own name for the caller's salvage assertion.
func tournamentAssertRoundConverges(ns, planName, planUID string, n, k int) string {
	GinkgoHelper()
	round := tournamentRoundName("plan", planUID)
	siblings := make([]string, n)
	for i := range siblings {
		siblings[i] = tournamentSiblingName(round, i)
	}

	By(fmt.Sprintf("[%s] waiting for the seed/reduce Task %q to materialize (round-trigger fired)", planName, round))
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: round, Namespace: ns}, &tideprojectv1alpha3.Task{})
	}, 3*time.Minute, 2*time.Second).Should(Succeed(), "seed/reduce Task %s must materialize", round)

	By(fmt.Sprintf("[%s] waiting for N=%d siblings to materialize with the tidepool label triple, Rung=plan", planName, n))
	for _, name := range siblings {
		nm := name
		Eventually(func() error {
			return k8sClient.Get(ctx, client.ObjectKey{Name: nm, Namespace: ns}, &tideprojectv1alpha3.Task{})
		}, 3*time.Minute, 2*time.Second).Should(Succeed(), "sibling %s must materialize", nm)
	}
	for i, name := range siblings {
		t := &tideprojectv1alpha3.Task{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: ns}, t)).To(Succeed())
		Expect(t.Labels[owner.LabelTidepoolGroup]).To(Equal(round), "sibling %s tidepool-group label", name)
		Expect(t.Labels[owner.LabelTidepoolRole]).To(Equal("sibling"), "sibling %s tidepool-role label", name)
		Expect(t.Labels[owner.LabelTidepoolIndex]).To(Equal(fmt.Sprintf("%d", i)), "sibling %s tidepool-index label", name)
		Expect(t.Spec.Rung).To(Equal("plan"), "sibling %s must be dispatched at Rung=plan", name)
		Expect(t.Labels[owner.LabelTidepoolWinner]).NotTo(Equal("true"),
			"sibling %s must NEVER carry the winner label — only the merge member is re-stamped the winner (D-05)", name)
	}

	By(fmt.Sprintf("[%s] asserting the DAG is not multiplied by N: exactly %d Tasks carry this round's tidepool-group label (N siblings + 1 reduce; the merge member carries NO group label at all)", planName, n+1))
	var roundTasks tideprojectv1alpha3.TaskList
	Expect(k8sClient.List(ctx, &roundTasks, client.InNamespace(ns), client.MatchingLabels{owner.LabelTidepoolGroup: round})).To(Succeed())
	Expect(roundTasks.Items).To(HaveLen(n+1), "round %s must have exactly N siblings + 1 reduce Task, never more", round)

	By(fmt.Sprintf("[%s] waiting for all %d siblings to dispatch as PLANNER Jobs and Succeed (zero spend, stub image)", planName, n))
	for _, name := range siblings {
		nm := name
		Eventually(func() string { return tournamentTaskPhase(ns, nm) }, 4*time.Minute, 2*time.Second).
			Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded), "sibling %s should dispatch as a plan-rung planner and succeed", nm)
	}

	siblingUIDs := make([]string, n)
	for i, name := range siblings {
		t := &tideprojectv1alpha3.Task{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: ns}, t)).To(Succeed())
		siblingUIDs[i] = string(t.UID)
	}

	By(fmt.Sprintf("[%s] asserting no OOM on any candidate's planner Pod", planName))
	tournamentAssertNoOOMForTaskUIDs(ns, siblingUIDs)

	By(fmt.Sprintf("[%s] waiting for all N*K=%d panel verifier Jobs to reach terminal (K=%d seats per candidate, zero head-to-head Job)", planName, n*k, k))
	stubs := tournamentAwaitPanelVerdicts(ns, siblingUIDs, k)
	Expect(stubs).To(HaveLen(n), "every candidate must have K=%d readable panel-seat termination stubs", k)
	for _, uid := range siblingUIDs {
		seatStubs, ok := stubs[uid]
		Expect(ok).To(BeTrue(), "candidate %s must have a readable panel", uid)
		Expect(seatStubs).To(HaveLen(k), "candidate %s must have exactly K=%d panel-seat verdicts", uid, k)
		for seat, stub := range seatStubs {
			Expect(stub.GateDecision).To(Equal("APPROVED"), "candidate %s seat %s (untoken model) must report APPROVED", uid, seat)
			Expect(stub.FindingsCount).To(Equal(1), "candidate %s seat %s must attach exactly one advisory finding", uid, seat)
		}
	}

	By(fmt.Sprintf("[%s] waiting for the graft-merge member %q to dispatch as a PLANNER Job and Succeed (the real \"+1\" — D-05)", planName, tournamentMergeMemberName(round)))
	mergeName := tournamentMergeMemberName(round)
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: mergeName, Namespace: ns}, &tideprojectv1alpha3.Task{})
	}, 3*time.Minute, 2*time.Second).Should(Succeed(), "merge member %s must materialize", mergeName)
	Eventually(func() string { return tournamentTaskPhase(ns, mergeName) }, 5*time.Minute, 2*time.Second).
		Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded), "merge member %s should dispatch as a plan-rung planner and succeed", mergeName)

	// The winner re-stamp (stampTidepoolWinner) + winner-carry
	// (ensureRungWinnerCarried) happen in ensureTournamentMerge — a SEPARATE
	// reconcile of the round's own reduce Task triggered by watching the
	// merge member, not synchronous with the merge member's own Job-completion
	// reconcile that set Status.Phase=Succeeded above. Eventually, not a
	// single Get, avoids a real race between those two reconciles.
	var mergeMember tideprojectv1alpha3.Task
	Eventually(func() string {
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: mergeName, Namespace: ns}, &mergeMember); err != nil {
			return ""
		}
		return mergeMember.Labels[owner.LabelTidepoolWinner]
	}, 2*time.Minute, 2*time.Second).Should(Equal("true"),
		"merge member must be re-stamped the winner (D-05 — supersedes the bracket winner's own, never-stamped, sibling)")
	Expect(mergeMember.Spec.Rung).To(Equal("plan"), "merge member must be dispatched at Rung=plan")
	Expect(mergeMember.Spec.Tidepool).To(BeNil(), "merge member must be a lone Rung-carrying Task with NO Tidepool block")

	By(fmt.Sprintf("[%s] asserting the deterministic bracket pick: a tie among identical stub verdicts breaks to the lowest LabelTidepoolIndex (s0), embedded in the merge prompt's WINNER section", planName))
	Expect(mergeMember.Spec.SharedContext).To(ContainSubstring("WINNER (your base):"),
		"merge prompt must carry the WINNER section")
	Expect(mergeMember.Spec.SharedContext).To(ContainSubstring(siblings[0]),
		"the deterministic tie-break winner must be sibling s0 (%s), embedded in the merge prompt", siblings[0])
	for _, runnerUp := range siblings[1:] {
		Expect(mergeMember.Spec.SharedContext).To(ContainSubstring(runnerUp),
			"every floor-clearing runner-up (%s) must appear as graft material in the merge prompt (coverage, not just the first)", runnerUp)
	}

	By(fmt.Sprintf("[%s] asserting no OOM on the merge member's own planner Pod", planName))
	tournamentAssertNoOOMForTaskUIDs(ns, []string{string(mergeMember.UID)})

	// Winner-carry (ensureRungWinnerCarried) is itself multi-reconcile
	// (carryPending parks until the materializing reporter Job completes),
	// and the round's own reduce Task only stamps Succeeded AFTER carryDone
	// + salvage-stage/prune — so child materialization is only GUARANTEED
	// complete once the round itself reaches Succeeded (mirrors generate_
	// filter_ceiling_test.go's identical ordering: assert winner-child
	// materialization AFTER the round's own Succeeded wait, never before).
	By(fmt.Sprintf("[%s] asserting the round's own reduce Task converges Succeeded (bracket rank + real graft-merge dispatch + winner-carry + salvage-stage + prune-attempt all complete)", planName))
	Eventually(func() string { return tournamentTaskPhase(ns, round) }, 10*time.Minute, 3*time.Second).
		Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded), "round %s's reduce Task should converge Succeeded", round)

	By(fmt.Sprintf("[%s] asserting the merged artifact materialized under the seam via winner-carry (stub-task-1, owned by the REAL target Plan, never a scratch anchor)", planName))
	tournamentAssertWinnerChildMaterialized(ns, "stub-task-1", planUID, fmt.Sprintf("plan %s target", planName))

	return round
}

// tournamentAwaitPanelVerdicts waits for every candidate's own K-seat panel
// (labeled role=verifier + task-uid=<candidateUID>) to reach terminal, then
// reads each seat's termination message directly (the SAME channel verify_
// panel_ceiling_test.go's verifyPanelListSeatPods / generate_filter_ceiling_
// test.go's genFilterAwaitFilterVerdicts read). Returns a map keyed by
// candidate UID -> (seat index string -> TerminationStub).
func tournamentAwaitPanelVerdicts(ns string, candidateUIDs []string, k int) map[string]map[string]pkgdispatch.TerminationStub {
	GinkgoHelper()
	for _, uid := range candidateUIDs {
		u := uid
		Eventually(func() (int, error) {
			var jobs batchv1.JobList
			if err := k8sClient.List(ctx, &jobs, client.InNamespace(ns), client.MatchingLabels{
				verifierRoleLabel: verifierRoleValue,
				taskUIDLabel:      u,
			}); err != nil {
				return 0, err
			}
			n := 0
			for i := range jobs.Items {
				if isJobTerminalVerifier(&jobs.Items[i]) {
					n++
				}
			}
			return n, nil
		}, 4*time.Minute, 2*time.Second).Should(Equal(k), "candidate %s's K=%d panel-seat Jobs must all reach terminal", u, k)
	}

	out := make(map[string]map[string]pkgdispatch.TerminationStub, len(candidateUIDs))
	for _, uid := range candidateUIDs {
		var pods corev1.PodList
		Expect(k8sClient.List(ctx, &pods, client.InNamespace(ns), client.MatchingLabels{
			verifierRoleLabel: verifierRoleValue,
			taskUIDLabel:      uid,
		})).To(Succeed())
		Expect(pods.Items).NotTo(BeEmpty(), "panel-seat Pods for candidate %s must exist once its Jobs are terminal", uid)
		seatStubs := make(map[string]pkgdispatch.TerminationStub, k)
		for _, p := range pods.Items {
			seat, ok := p.Labels[owner.LabelVerifySeat]
			Expect(ok).To(BeTrue(), "panel-seat pod %s must carry the verify-seat label", p.Name)
			for _, cs := range p.Status.ContainerStatuses {
				if cs.Name != podjob.ContainerNameSubagent {
					continue
				}
				Expect(cs.State.Terminated).NotTo(BeNil(), "panel-seat pod %s subagent container must be terminated", p.Name)
				Expect(cs.State.Terminated.Reason).NotTo(Equal("OOMKilled"), "panel-seat pod %s must not OOM", p.Name)
				var stub pkgdispatch.TerminationStub
				if json.Unmarshal([]byte(cs.State.Terminated.Message), &stub) == nil {
					seatStubs[seat] = stub
				}
			}
		}
		out[uid] = seatStubs
	}
	return out
}

// tournamentAssertNoOOMForTaskUIDs asserts every named Task's own dispatch
// Pod (role-agnostic: planner Jobs carry no verifier-role label) terminated
// WITHOUT an OOMKilled reason — mirrors genFilterAssertNoOOMForTaskUIDs'/
// verify_panel_ceiling_test.go's identical per-seat OOM check.
func tournamentAssertNoOOMForTaskUIDs(ns string, taskUIDs []string) {
	GinkgoHelper()
	for _, uid := range taskUIDs {
		var pods corev1.PodList
		Expect(k8sClient.List(ctx, &pods, client.InNamespace(ns), client.MatchingLabels{taskUIDLabel: uid})).To(Succeed())
		for _, p := range pods.Items {
			for _, cs := range p.Status.ContainerStatuses {
				if cs.Name != podjob.ContainerNameSubagent {
					continue
				}
				if cs.State.Terminated != nil {
					Expect(cs.State.Terminated.Reason).NotTo(Equal("OOMKilled"), "pod %s (task-uid %s) must not OOM", p.Name, uid)
				}
			}
		}
	}
}

// tournamentAssertWinnerChildMaterialized asserts the merge member's real
// child (childName) exists and is owned (Controller=true) by the REAL
// target object (targetUID) — never a scratch hosting anchor. Mirrors
// genFilterAssertWinnerChildMaterialized's identical Kind-probing shape.
func tournamentAssertWinnerChildMaterialized(ns, childName, targetUID, desc string) {
	GinkgoHelper()
	var unstructuredChild client.Object
	for _, probe := range []client.Object{
		&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{},
		&tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{},
	} {
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: childName, Namespace: ns}, probe); err == nil {
			unstructuredChild = probe
			break
		}
	}
	Expect(unstructuredChild).NotTo(BeNil(), "merge member's real child %q must exist (%s)", childName, desc)

	owned := false
	for _, ref := range unstructuredChild.GetOwnerReferences() {
		if string(ref.UID) == targetUID && ref.Controller != nil && *ref.Controller {
			owned = true
		}
	}
	Expect(owned).To(BeTrue(), "merge member's real child %q must be owned (Controller=true) by the REAL target (%s), never a scratch anchor", childName, desc)
}

// tournamentAssertSalvageAndPrune asserts D-08's round-close orchestration
// ran to completion: the stage Job (the round's salvage record — all N
// candidates + bracket scores + merge provenance) reached Succeeded, the
// prune Job (bracket-candidate tide/wt-<uid> branch deletion) was
// DISPATCHED (its own outcome is non-fatal by design — see this file's own
// header comment), and the round's own TournamentSalvagePruned once-only
// marker reached True.
func tournamentAssertSalvageAndPrune(ns, round string) {
	GinkgoHelper()
	var reduce tideprojectv1alpha3.Task
	Expect(k8sClient.Get(ctx, client.ObjectKey{Name: round, Namespace: ns}, &reduce)).To(Succeed())
	reduceUID := string(reduce.UID)

	stageJobName := fmt.Sprintf("tide-push-tournament-stage-%s", reduceUID)
	var stageJob batchv1.Job
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: stageJobName, Namespace: ns}, &stageJob)
	}, 3*time.Minute, 2*time.Second).Should(Succeed(), "salvage-record stage Job %s must be dispatched", stageJobName)
	Eventually(func() bool {
		var j batchv1.Job
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: stageJobName, Namespace: ns}, &j); err != nil {
			return false
		}
		return isJobSucceededShort(&j)
	}, 4*time.Minute, 2*time.Second).Should(BeTrue(), "salvage-record stage Job %s must reach Complete (D-08)", stageJobName)

	pruneJobName := fmt.Sprintf("tide-push-tournament-prune-%s", reduceUID)
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: pruneJobName, Namespace: ns}, &batchv1.Job{})
	}, 4*time.Minute, 2*time.Second).Should(Succeed(), "bracket-candidate branch prune Job %s must be dispatched once the stage succeeds (D-08, T-59-10-01 ordering carried)", pruneJobName)

	Eventually(func() string {
		var t tideprojectv1alpha3.Task
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: round, Namespace: ns}, &t); err != nil {
			return ""
		}
		c := meta.FindStatusCondition(t.Status.Conditions, tournamentSalvagePrunedCondition)
		if c == nil {
			return ""
		}
		return string(c.Status)
	}, 4*time.Minute, 2*time.Second).Should(Equal("True"), "round %s's TournamentSalvagePruned marker must reach True", round)
}

// tournamentAssertOverMaxShapePark asserts the D-03 rails park: the named
// Plan's own TournamentRoundParked/TournamentOverMaxShape condition reaches
// True, and NO seed Task for its round EVER materializes (Consistently
// absent — the ceiling check runs before ensureRungHostingChain, so a
// parked round never creates a Task at all, unlike a Task-scoped
// ConditionTidepoolShapeParked park).
func tournamentAssertOverMaxShapePark(ns, planName string) {
	GinkgoHelper()
	var plan tideprojectv1alpha3.Plan
	Expect(k8sClient.Get(ctx, client.ObjectKey{Name: planName, Namespace: ns}, &plan)).To(Succeed())
	round := tournamentRoundName("plan", string(plan.UID))

	Eventually(func() string {
		var p tideprojectv1alpha3.Plan
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: planName, Namespace: ns}, &p); err != nil {
			return ""
		}
		c := meta.FindStatusCondition(p.Status.Conditions, tournamentRoundParkedCondition)
		if c == nil {
			return ""
		}
		return string(c.Status)
	}, 2*time.Minute, 2*time.Second).Should(Equal("True"), "%s's TournamentRoundParked condition must reach True", planName)

	var reparked tideprojectv1alpha3.Plan
	Expect(k8sClient.Get(ctx, client.ObjectKey{Name: planName, Namespace: ns}, &reparked)).To(Succeed())
	c := meta.FindStatusCondition(reparked.Status.Conditions, tournamentRoundParkedCondition)
	Expect(c).NotTo(BeNil())
	Expect(c.Reason).To(Equal(tournamentOverMaxShapeReason), "%s's park reason must be TournamentOverMaxShape", planName)

	Consistently(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: round, Namespace: ns}, &tideprojectv1alpha3.Task{})
	}, 15*time.Second, 2*time.Second).ShouldNot(Succeed(),
		"%s's over-ceiling round must NEVER materialize a seed Task — no siblings, no panel dispatch, no silent degrade (D-03)", planName)
}

// tournamentAssertMutualExclusionPark asserts the D-12 admission park: the
// named Plan's own DynamicWorkflowConflict/TournamentGenerateFilterBothEnabled
// condition reaches True, and NEITHER a generate-filter NOR a tournament
// seed Task for it EVER materializes (Consistently absent — the D-12 check
// runs BEFORE either round trigger and returns immediately on conflict).
func tournamentAssertMutualExclusionPark(ns, planName string) {
	GinkgoHelper()
	var plan tideprojectv1alpha3.Plan
	Expect(k8sClient.Get(ctx, client.ObjectKey{Name: planName, Namespace: ns}, &plan)).To(Succeed())
	tournamentRound := tournamentRoundName("plan", string(plan.UID))
	genFilterRound := fmt.Sprintf("tide-genfilter-plan-%s", plan.UID)

	Eventually(func() string {
		var p tideprojectv1alpha3.Plan
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: planName, Namespace: ns}, &p); err != nil {
			return ""
		}
		c := meta.FindStatusCondition(p.Status.Conditions, tideprojectv1alpha3.ConditionDynamicWorkflowConflict)
		if c == nil {
			return ""
		}
		return string(c.Status)
	}, 2*time.Minute, 2*time.Second).Should(Equal("True"), "%s's DynamicWorkflowConflict condition must reach True", planName)

	var reparked tideprojectv1alpha3.Plan
	Expect(k8sClient.Get(ctx, client.ObjectKey{Name: planName, Namespace: ns}, &reparked)).To(Succeed())
	c := meta.FindStatusCondition(reparked.Status.Conditions, tideprojectv1alpha3.ConditionDynamicWorkflowConflict)
	Expect(c).NotTo(BeNil())
	Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonTournamentGenerateFilterBothEnabled), "%s's park reason must be TournamentGenerateFilterBothEnabled", planName)
	Expect(c.Message).To(ContainSubstring("plan"), "park message should name the offending level")

	Consistently(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: tournamentRound, Namespace: ns}, &tideprojectv1alpha3.Task{})
	}, 15*time.Second, 2*time.Second).ShouldNot(Succeed(),
		"%s's tournament round must NEVER materialize a seed Task while conflicted (D-12)", planName)
	Consistently(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: genFilterRound, Namespace: ns}, &tideprojectv1alpha3.Task{})
	}, 15*time.Second, 2*time.Second).ShouldNot(Succeed(),
		"%s's generate-filter round must ALSO never materialize a seed Task while conflicted (D-12 blocks BOTH, never a silent precedence pick)", planName)
}
