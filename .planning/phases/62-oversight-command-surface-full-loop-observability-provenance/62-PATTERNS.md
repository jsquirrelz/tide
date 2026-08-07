# Phase 62: Oversight Command Surface + Full-Loop Observability Provenance - Pattern Map

**Mapped:** 2026-08-06
**Files analyzed:** 27 (new + modified)
**Analogs found:** 24 / 27 (3 genuinely novel primitives — see §No Analog Found)

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|---|---|---|---|---|
| `cmd/tide/cull.go` (+`cull_test.go`) | CLI verb | request-response (annotation/spec patch) | `cmd/tide/cancel.go` (destructive --force/--dry-run) + `cmd/tide/approve.go` (annotation-patch) | role-match, composite |
| `cmd/tide/rescope.go` (+`rescope_test.go`) | CLI verb | request-response + file-I/O (goal-file push) | `cmd/tide/approve.go` (explicit-target write) + `internal/controller/artifact_push.go` (staging) | role-match, composite |
| `cmd/tide/budget.go` (+`budget_test.go`) | CLI verb | request-response (ordered spec patch pair) | `cmd/tide/approve.go` (`approveWave`'s Get+MergeFrom+Patch shape) | role-match |
| `cmd/tide/kindname.go` (+`kindname_test.go`) | utility | transform (string parse+validate) | `cmd/tide/approve.go`'s `approveWaveRE` + `IsDNS1123Label` validation | exact |
| `cmd/tide/subcommands.go` | config (registration) | — | itself (extend) | exact |
| `cmd/tide/resume.go` | CLI verb | request-response (extend) | itself — `resumeSystem`'s explicit-target sticky-halt resume | exact (self-extend) |
| `cmd/tide/describe_budget.go` | CLI verb | request-response (read) | itself (extend for envelope display) | exact (self-extend) |
| `internal/controller/cull_cascade.go` (+2 test files) | controller (reconcile helper) | event-driven (cascade walk + kill + refund) | `internal/controller/billing_halt.go`/`failure_halt.go` (halt-class shape) + `depgraph.go` (scope resolution) | role-match, composite |
| `internal/controller/rescope_hold.go` (+test) | controller (reconcile helper) | event-driven (hold + re-plan trigger) | `internal/controller/level_status.go`'s `consumeApproveAndResume` (annotation consume-and-resume two-step) | role-match |
| `internal/controller/budget_envelope.go` (+2 test files) | controller (reconcile helper) | event-driven (dispatch-gate check) | `internal/controller/budget_blocked.go` (bidirectional set/clear condition) | exact |
| `pkg/dag/reachability.go` (+test) | utility (graph primitive) | transform (BFS) | `pkg/dag/kahn.go` (`ComputeWaves` — same package, same Edge/NodeID types, same O(V+E) doctrine) | role-match |
| `internal/systemloop/promotion_span.go` | service (span emission) | event-driven | `internal/controller/span_emission.go`'s `synthesizeEvaluatorSpan` (retroactive synthesis) | role-match |
| `internal/controller/span_emission.go` (extend) | service (span emission) | event-driven | itself — `synthesizePlannerSpan`/`synthesizeEvaluatorSpan` | exact (self-extend) |
| `internal/budget/reservation.go` (extend) | service (accounting) | CRUD (reserve/settle/release) | itself — `HasHeadroom`/`ReserveGroup` | exact (self-extend) |
| `pkg/otelai/attrs.go` (extend) | utility (attribute builders) | transform | itself — `FailureDetail`/`EnvelopeDegraded`/`HumanIntervention` marker-attribute shape | exact (self-extend) |
| `api/v1alpha3/shared_types.go` (extend) | model (CRD const vocabulary) | — | itself — the Billing/Failure/Verify Condition+Reason const-block triad | exact (self-extend) |
| `api/v1alpha3/milestone_types.go`, `phase_types.go` (extend) | model (CRD spec) | — | `milestone_types.go`'s own `GenerateFilter`/`Tournament` additive-optional-pointer-field + mutual-exclusion-CEL pattern | exact |
| `api/v1alpha3/plan_types.go`, `task_types.go` (extend) | model (CRD spec) | — | same milestone_types.go additive pattern; `task_types.go`'s own `VerificationSpec` Locked→Superseded CEL for the Culled-immutability shape | exact |
| `api/v1alpha3/loop_types.go` (field removal) | model (CRD schema) | — | Phase 40 API-crank removal precedent (no single file; grep-verified checklist below) | exact (documented removal checklist) |
| `pkg/dispatch/envelope.go` (field removal) | model (wire type) | — | itself — `VerifyContext.EvaluatorRef` field to strip | exact (self-modify) |
| `internal/controller/dispatch_helpers.go` (extend + field removal) | controller (dispatch chokepoint) | event-driven | itself — `checkDispatchHolds` (chokepoint to extend) + its own `EvaluatorRef: spec.Evaluator` line (to remove) | exact (self-extend + self-modify) |
| `internal/controller/level_verify.go`, `plan_controller.go`, `task_controller.go` (field removal only) | controller | event-driven | itself — 3 `EvaluatorRef: verification.Evaluator` lines to delete | exact (self-modify) |
| `dashboard/web/src/components/StatusBadge.tsx`, `ConditionBadge.tsx` (extend) | component (React) | request-response (GET-rendered) | itself — `STATUS_TABLE`/`CONDITION_TABLE` verbatim-vocabulary-map pattern | exact (self-extend) |
| `dashboard/web/src/components/TaskDetailDrawer.tsx` (extend) | component (React) | request-response | itself — `actionsForStatus` + `ClipboardCopyAction` copy-command affordance | exact (self-extend) |
| `docs/observability.md` (extend) | docs | — | itself — existing Phoenix query recipe section | exact (self-extend) |
| `test/integration/kind/oversight_verbs_test.go` | test (Layer B) | event-driven (live pod kill assertion) | `test/integration/kind/*_test.go` sibling specs (no single strong analog read this session — see RESEARCH §Validation Architecture) | role-match |

## Pattern Assignments

### `cmd/tide/cull.go` (CLI verb, request-response)

**Analogs:** `cmd/tide/cancel.go` (destructive confirmation + dry-run) and `cmd/tide/approve.go` (kind-scoped annotation/spec patch)

**Imports pattern** (`cancel.go` lines 26-42):
```go
import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)
```

**Destructive-confirmation + dry-run gate** (`cancel.go` lines 44-66, adapt `--force` guard verbatim; D-09/Claude's-Discretion note explicitly says "cull should probably echo the cascade scope like `tide cancel --dry-run` does"):
```go
func cancelRun(
	ctx context.Context, c client.Client, ns, projectName string, force, dryRun bool, out, errOut io.Writer,
) error {
	if !force {
		return errors.New(
			"tide: cancel is destructive — pass --force to confirm cascading delete of project, children, and PVC",
		)
	}
	var proj tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: project %q not found in namespace %q", projectName, ns)
		}
		return fmt.Errorf("get project: %w", err)
	}
	if dryRun {
		return cancelDryRun(ctx, c, ns, projectName, out, errOut)
	}
	// ... proceed with the mutating Delete/Patch ...
}
```

**Annotation/spec-patch write shape** (`approve.go` lines 536-551, `patchApproveLevel` — cull's marker write follows this exact DeepCopy→MergeFrom→mutate→Patch shape, but on `Spec.Culled` not annotations, since D-06 requires a durable spec field, not a one-shot consumed annotation):
```go
func patchApproveLevel(ctx context.Context, c client.Client, obj client.Object, level string) error {
	original := obj.DeepCopyObject().(client.Object)
	patch := client.MergeFrom(original)

	anno := obj.GetAnnotations()
	if anno == nil {
		anno = map[string]string{}
	}
	anno[gates.AnnotationApprovePrefix+level] = "true"
	obj.SetAnnotations(anno)

	if err := c.Patch(ctx, obj, patch); err != nil {
		return fmt.Errorf("patch %s/%s: %w", level, obj.GetName(), err)
	}
	return nil
}
```

**Dry-run scope enumeration** (`cancel.go` lines 91-160, `cancelDryRun` — WR-06's "surface List errors, never silently swallow" lesson applies directly to cull's dry-run cascade-scope preview): follow the identical per-kind `client.List` + `client.InNamespace` + label filter + error-surfaced-as-warning shape, but scope the List to the `ForwardReachable` result set (see `pkg/dag/reachability.go` below) instead of the whole-project label match.

**Cobra constructor** (`cancel.go` lines 163-191, `newCancelCmd`):
```go
func newCancelCmd() *cobra.Command {
	var force, dryRun bool
	c := &cobra.Command{
		Use:   "cancel <project>",
		Short: "Destructively cancel a Project (cascade delete)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := K8sClient()
			if err != nil { return err }
			ns, err := resolveNamespace()
			if err != nil { return err }
			if ns == "" { ns = "default" }
			return cancelRun(cmd.Context(), c, ns, args[0], force, dryRun, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	c.Flags().BoolVar(&force, "force", false, "Required confirmation for the destructive cascade delete")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "Print what would be deleted without performing the delete")
	return c
}
```
Adapt for `tide cull <kind>/<name>`: swap the single positional `<project>` arg for the D-09 `kind/name` grammar (parsed via the new `cmd/tide/kindname.go`, see below), keep `--force`/`--dry-run` verbatim.

**Job-kill pattern** (`cmd/tide/resume.go` lines 532-559, `deleteStaleWaveJobs` — mirror for cull's in-flight-pod kill, D-02 "kill now"; use `DeletePropagationBackground`, NOT the `cancel.go` whole-project `Foreground` policy — RESEARCH A4 explains why: Foreground blocks on GC completion and cull must return promptly):
```go
func deleteStaleWaveJobs(ctx context.Context, c client.Client, ns, planUID string, out io.Writer) error {
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs, client.InNamespace(ns)); err != nil {
		return fmt.Errorf("list jobs: %w", err)
	}
	prefix := fmt.Sprintf("tide-push-wave-%s-", planUID)
	policy := metav1.DeletePropagationBackground
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if !strings.HasPrefix(job.Name, prefix) { continue }
		err := c.Delete(ctx, job, &client.DeleteOptions{PropagationPolicy: &policy})
		if err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete job %s: %w", job.Name, err)
		}
		if out != nil {
			fmt.Fprintf(out, "tide: deleted stale wave-integration job %s\n", job.Name)
		}
	}
	return nil
}
```
For cull, filter Jobs by `owner.LabelProject` + owner-ref UID membership in the `ForwardReachable` result set instead of a name prefix.

---

### `cmd/tide/kindname.go` (utility, transform — NEW shared parser)

**Analog:** `cmd/tide/approve.go` lines 59-66 (`approveWaveRE`) + `strconv`/`validation.IsDNS1123Label` validation chain (lines 156-171 in `approveWave`)

```go
// approveWaveRE validates the --wave flag SHAPE — non-empty plan name +
// slash + non-negative integer. WR-07 fix: the loose character class
// `[a-z0-9.-]+` accepted invalid plan names ... After matching this regex,
// the plan-name component is additionally validated against
// k8s.io/apimachinery/pkg/util/validation.IsDNS1123Label.
var approveWaveRE = regexp.MustCompile(`^[^/]+/\d+$`)

func approveWave(ctx context.Context, c client.Client, ns, projectName, waveFlag string) error {
	if !approveWaveRE.MatchString(waveFlag) {
		return fmt.Errorf("--wave must be <plan-name>/<integer>; got %q", waveFlag)
	}
	parts := strings.SplitN(waveFlag, "/", 2)
	planName := parts[0]
	if errs := validation.IsDNS1123Label(planName); len(errs) > 0 {
		return fmt.Errorf("--wave: plan name %q is not a valid DNS-1123 label: %s", planName, strings.Join(errs, "; "))
	}
	// ...
}
```
D-09's `kind/name` grammar (`milestone/7-bar`, `phase/23-foo`, `plan/x`, `task/y`) is a 4-way kind switch over this exact shape: regex-validate `^(milestone|phase|plan|task)/[^/]+$`, split on the first `/`, then `validation.IsDNS1123Label` the name component — reuse this WR-07-hardened precedent rather than a bespoke string split (per RESEARCH's "Don't Hand-Roll" table row 2).

---

### `cmd/tide/rescope.go` (CLI verb, request-response + file-I/O)

**Analogs:** `cmd/tide/approve.go`'s `approveSystem` (explicit-target write, never discovered) for the spec-marker write half; `internal/controller/artifact_push.go` for the goal-file staging half (D-04: "one verb invocation" writes both).

**Explicit-target write shape** (`approve.go` lines 118-151, `approveSystem`):
```go
func approveSystem(ctx context.Context, c client.Client, ns, projectName, experimentName string, out io.Writer) error {
	var exp tidev1alpha3.SystemExperiment
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: experimentName}, &exp); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: system experiment %q not found in namespace %q", experimentName, ns)
		}
		return fmt.Errorf("get system experiment: %w", err)
	}
	if exp.Spec.ProjectRef != projectName {
		return fmt.Errorf("tide: system experiment %q belongs to project %q, not %q", experimentName, exp.Spec.ProjectRef, projectName)
	}
	if exp.Status.Phase != tidev1alpha3.LevelPhaseAwaitingApproval {
		return fmt.Errorf("tide: system experiment %q is not awaiting approval (phase: %q)", experimentName, exp.Status.Phase)
	}
	if err := patchApproveLevel(ctx, c, &exp, "system"); err != nil {
		return err
	}
	fmt.Fprintf(out, "tide: approved system experiment %q ...\n", experimentName, projectName)
	return nil
}
```
Rescope follows this Get→validate-target-state→patch shape for the `Spec.Rescope{Revision, Radius}` marker write on the D-09-addressed node, never a discovery chain.

**Staging path notes** — `internal/controller/artifact_push.go` (502 lines; the run-branch `.tide/` staging → `tide-push` → gitfetch-backed artifacts API chain) governs how the CLI-edited goal text lands as the artifact the re-run planner reads. Read this file directly at plan-authoring time for the exact push-Job/branch-naming shape; not excerpted here since the CLI's push call site (not the push mechanism itself) is what plan authors need to design against. `cmd/dashboard/router_test.go`'s GET-only invariant is UNRELATED to this push path (D-13 constrains the dashboard, not the CLI) — do not conflate the two.

---

### `cmd/tide/budget.go` (CLI verb, request-response)

**Analog:** `cmd/tide/approve.go`'s `approveWave` (Get project → Get target → validated MergeFrom/Patch)

```go
var proj tidev1alpha3.Project
if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil { /* NotFound → friendly error */ }

var plan tidev1alpha3.Plan
if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: planName}, &plan); err != nil { /* NotFound → friendly error */ }

patch := client.MergeFrom(plan.DeepCopy())
anno := plan.GetAnnotations()
// ... mutate ...
if err := c.Patch(ctx, &plan, patch); err != nil {
	return fmt.Errorf("patch plan %s: %w", planName, err)
}
```
`tide budget set <kind>/<name> --amount N` is one Get+MergeFrom+Patch on `Spec.Budget.AllocatedCents`. `tide budget move --from <kind>/<name> --to <kind>/<name> --amount N` (D-11) is TWO such patches, ORDERED: shrink `--from` first (validate `remaining >= amount` before patching), then grow `--to` — never in one client-side transaction, so a crash between patches leaves total allocation strictly smaller (fail-safe, per D-11). Model each patch as an independent call to the same single-target helper `budget.go` uses for `set`.

---

### Halt-class controllers: `cull_cascade.go` / `rescope_hold.go` / `budget_envelope.go`

**Analog:** `internal/controller/billing_halt.go` (full file, 129 lines) + `internal/controller/failure_halt.go` (full file, 131 lines) + `internal/controller/budget_blocked.go` (full file, 116 lines) — THE halt-class trio-now-quartet shape.

**The shape to copy exactly** (`billing_halt.go` lines 72-129):
```go
// checkX returns true if the Project has an X=True condition ...
// Nil-safe: a nil project returns false.
func checkBillingHalt(project *tideprojectv1alpha3.Project) bool {
	if project == nil {
		return false
	}
	return meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionBillingHalt)
}

func setBillingHaltIfNeeded(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, reason string, jobStart time.Time) error {
	if project == nil {
		return nil
	}
	if !isBillingFailureReason(reason) {
		return nil
	}
	// resume time-fence: fail-closed on zero jobStart or unparseable annotation
	if !jobStart.IsZero() {
		if resumeVal, ok := project.Annotations[tideprojectv1alpha3.AnnotationBillingResumedAt]; ok {
			if resumedAt, err := time.Parse(time.RFC3339, resumeVal); err == nil {
				if jobStart.Before(resumedAt) {
					return nil // stale pre-resume evidence; no-op
				}
			}
		}
	}
	patch := client.MergeFrom(project.DeepCopy())
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:    tideprojectv1alpha3.ConditionBillingHalt,
		Status:  metav1.ConditionTrue,
		Reason:  tideprojectv1alpha3.ReasonCreditBalanceTooLow,
		Message: "...",
		LastTransitionTime: metav1.Now(),
	})
	return c.Status().Patch(ctx, project, patch)
}
```

**Bidirectional set/clear variant** (`budget_blocked.go` lines 62-116 — `budget_envelope.go` needs THIS shape, not the one-way billing/failure halt, because the envelope condition must self-clear when the operator raises the cap, per D-12a "Raising the envelope is necessary but not sufficient" — actually D-12a says NOT auto-clear; re-read: unlike `budget_blocked.go`'s auto-clear-on-headroom, the scoped `BudgetExhausted` is STICKY — D-12a explicitly overrides the auto-clear behavior this analog shows. Copy the idempotent-set half of `budget_blocked.go` but DROP its auto-clear-on-headroom half; clearing happens ONLY via `tide resume`, mirroring `billing_halt.go`/`failure_halt.go` instead):
```go
func setBudgetBlockedIfNeeded(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, reservedCents int64) error {
	if project == nil { return nil }
	capExceeded := budget.IsCapExceeded(project)
	if capExceeded {
		existing := meta.FindStatusCondition(project.Status.Conditions, tideprojectv1alpha3.ConditionBudgetBlocked)
		if existing != nil && existing.Status == metav1.ConditionTrue {
			return nil // idempotent
		}
		patch := client.MergeFrom(project.DeepCopy())
		meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{ /* ... True, ReasonBudgetCapReached ... */ })
		return c.Status().Patch(ctx, project, patch)
	}
	// budget_blocked.go's auto-clear half — DO NOT copy this half for the
	// scoped BudgetExhausted halt; D-12a requires sticky + explicit `tide resume`.
	// ...
}
```

**Key node-scoped adaptation**: all three of the trio's functions take `*Project` and stamp `Project.Status.Conditions`. The new `checkBudgetExhausted(node client.Object) bool` / `setBudgetExhaustedIfNeeded(ctx, c, node client.Object, ...)` and cull/rescope equivalents must be NODE-typed (Milestone/Phase for budget; Milestone/Phase/Plan/Task for cull; Project-through-Plan for rescope) — same `meta.IsStatusConditionTrue`/`meta.SetStatusCondition`/`client.MergeFrom`+`c.Status().Patch` primitives, but keyed on the specific dispatched node, not the Project. See RESEARCH Open Question 4: model as a NEW parallel `checkOversightHolds(ctx, node client.Object, ancestors []client.Object) (held bool, result ctrl.Result)` called alongside `checkDispatchHolds` at the same five sites — do not grow `checkDispatchHolds`'s own signature (keeps its existing five call-site contract stable).

**Resume-verb integration** (`cmd/tide/resume.go` lines 130-226 for the pattern to mirror at the NODE level — currently Project-only): `tide resume` clears `ConditionBillingHalt`/`ConditionFailureHalt`/`ConditionVerifyHalt` via re-fetch → `client.MergeFrom` → `meta.RemoveStatusCondition` → `c.Status().Patch`, THEN a SEPARATE metadata patch stamping the `AnnotationXResumedAt` RFC3339 fence:
```go
haltCond := meta.FindStatusCondition(proj.Status.Conditions, tidev1alpha3.ConditionBillingHalt)
if haltCond != nil {
	hadBillingHalt := haltCond.Status == metav1.ConditionTrue
	patch2 := client.MergeFrom(proj.DeepCopy())
	meta.RemoveStatusCondition(&proj.Status.Conditions, tidev1alpha3.ConditionBillingHalt)
	if err := c.Status().Patch(ctx, &proj, patch2); err != nil { /* ... */ }
	if hadBillingHalt {
		// re-fetch, THEN a separate metadata patch — different subresource,
		// different resourceVersion window
		ann[tidev1alpha3.AnnotationBillingResumedAt] = time.Now().UTC().Format(time.RFC3339)
		proj.SetAnnotations(ann)
		if err := c.Patch(ctx, &proj, metaPatch); err != nil { /* ... */ }
	}
}
```
D-12a: `tide resume <kind>/<name>` targets the SPECIFIC node carrying the scoped `BudgetExhausted` — extend `resumeRun` with a fourth explicit-target branch (parallel to `--wave`/`--system`) that Gets the node by kind/name (via `kindname.go`) and applies this exact clear+fence-stamp two-step, node-scoped.

---

### `pkg/dag/reachability.go` (utility, transform — NEW primitive)

**Analog:** `pkg/dag/kahn.go` (full file, 97 lines) — same package, same `NodeID`/`Edge` types, same k8s-free doctrine (`verify-dag-imports` guard), same O(V+E) determinism-via-sort discipline.

```go
package dag

import (
	"fmt"
	"sort"
)

type NodeID = string

type Edge struct {
	From NodeID
	To   NodeID
}

// ComputeWaves ... Complexity: O(V + E). Per the spec's "schedule is derived,
// not cached" principle this is intentionally cheap so the reconciler can
// call it on every reconcile.
func ComputeWaves(nodes []NodeID, edges []Edge) ([][]NodeID, error) {
	indegree := make(map[NodeID]int, len(nodes))
	// ... builds succ map from edges, BFS-peels zero-indegree layers ...
}
```
`ForwardReachable(edges []Edge, seeds []NodeID) []NodeID` is a sibling top-level function in the SAME file or a new `reachability.go` in the SAME package — reuse the `NodeID`/`Edge` types verbatim (no new graph vocabulary), and mirror `kahn.go`'s doc-comment convention (complexity note, "derived not cached" framing) and its `reachability_test.go`'s black-box table-test style (infer from `kahn_test.go` if present — not read this session, grep before authoring).

**Consumer wiring** — `internal/controller/depgraph.go` (full file, 264 lines) is the resolver `ForwardReachable`'s caller composes with: `buildScopeResolver` (lines 62-91) turns a `tide cull phase/23-foo` argument into a Task-name seed set via `resolveScope` (lines 107-152), and `buildGlobalEdges` (lines 201-264) builds the full `[]dag.Edge` list the SAME way `assembleProjectDepGraph` does for wave derivation:
```go
// resolveScope expands scopeName to the set of member Task names across
// EVERY Kind level the name matches (Task, Plan, Phase, Milestone) ...
// unions the members of all matching levels so no true edge is ever dropped
func (r *scopeResolver) resolveScope(scopeName string) []string { /* ... */ }

func buildGlobalEdges(resolver *scopeResolver, tasks []..., plans []..., phases []...) []dag.Edge {
	var edges []dag.Edge
	edgeSet := make(map[string]struct{})
	addEdge := func(from, to string) {
		key := from + "\x00" + to
		if _, dup := edgeSet[key]; !dup {
			edgeSet[key] = struct{}{}
			edges = append(edges, dag.Edge{From: from, To: to})
		}
	}
	// 6a/6b/6c fan-out through resolver.resolveScope ...
	return edges
}
```
The cull cascade controller composes these exactly as `assembleProjectDepGraph` does: `buildScopeResolver(tasks, plans, phases, ms)` → `resolver.resolveScope(culledNodeName)` for seeds → `buildGlobalEdges(resolver, ...)` for the edge list → `dag.ForwardReachable(edges, seeds)` → map each returned Task name back to its owning Plan/Phase/Milestone via the SAME resolver's reverse-lookup maps (`tasksByPlan`/`planToPhase`/`phaseToMS`) to determine which higher-level CRs also need the Culled marker.

---

### Reservation store extension: `internal/budget/reservation.go`

**Analog:** itself — `HasHeadroom` (lines 163-204) is the target shape; `ensureTidepoolGroupReservation`'s D-13 incremental-charge fix (`internal/controller/tidepool_rails.go` lines 463-494) is the closest existing precedent for a SUBSET-scoped headroom check against the same store.

```go
// HasHeadroom ... Blocking condition (D-05): dispatch blocks when
// spent + reserved + estimate >= cap ... committed+estimatedCents < cap
// (strict less-than).
func (s *ReservationStore) HasHeadroom(project *tidev1alpha3.Project, estimatedCents int64) bool {
	if s == nil { return true }
	if project == nil { return true }
	// ... resolves tightest of AbsoluteCapCents/RollingWindowCapCents ...
	committed := project.Status.Budget.CostSpentCents + s.TotalReserved()
	return committed+estimatedCents < capCents
}
```

**The subtree-scoped incremental-charge precedent** (`tidepool_rails.go` lines 463-494 — D-13's fix for the exact "re-checking the FULL total against a pool that already holds part of it" bug OVR-03's envelope enforcement must avoid from day one):
```go
var total int64
for _, cents := range estimates { total += cents }

// D-13 idempotent admission: the headroom gate must charge only the
// INCREMENTAL reservation this call adds — not the full group total.
// HasHeadroom sums TotalReserved() internally, which ALREADY includes any
// reservation a prior admission made. Re-checking the full total double-
// counts the group's own reservation.
var groupAlreadyReserved int64
for uid := range estimates {
	groupAlreadyReserved += reservations.ReservedFor(uid)
}
incremental := max(total-groupAlreadyReserved, 0)

if incremental > 0 && !reservations.HasHeadroom(project, incremental) {
	// park
}
reservations.ReserveGroup(estimates)
```
For OVR-03, a new `TotalReservedFor(taskUIDs []string) int64` helper (summing `ReservedFor(uid)` across a caller-supplied UID set, computed once per dispatch-gate check via `buildScopeResolver.resolveScope`) is the analog of `TotalReserved()` scoped to a subtree — no new store, same `sync.Map`-backed `ReservationStore` (D-10). `ReservedFor` (lines 133-147) is the exact building block:
```go
func (s *ReservationStore) ReservedFor(taskUID string) int64 {
	if s == nil { return 0 }
	if v, ok := s.m.Load(taskUID); ok {
		return v.(int64)
	}
	return 0
}
```

---

### Span emission: `internal/systemloop/promotion_span.go` + `internal/controller/span_emission.go` extension

**Analog:** `internal/controller/span_emission.go`'s `synthesizeEvaluatorSpan` (lines 327-453) — the closest existing precedent for an event-triggered (not Job-dispatch-triggered) retroactive span.

**The shape to copy verbatim** (trace spine, lines 352-368):
```go
traceID, err := otelai.TraceIDFromUID(string(project.UID))
if err != nil {
	logf.FromContext(ctx).Error(err, "skipping ... span emission: TraceIDFromUID failed", ...)
	return trace.SpanID{}, true, false
}
sc := trace.NewSpanContext(trace.SpanContextConfig{
	TraceID: traceID, SpanID: parentSpanID, TraceFlags: trace.FlagsSampled, Remote: true,
})
ctx = trace.ContextWithSpanContext(ctx, sc)

tracer := otel.Tracer("tide.dispatch")
_, span := tracer.Start(ctx, spanName, trace.WithTimestamp(startTime))
span.SetAttributes(otelai.EvaluatorInvocation(vendor, spanName, "verifier", level)...)
span.SetAttributes(otelai.SessionID(string(project.UID)))
// ... evaluation.result / evaluation.version ...
if out.Verdict != nil && out.Verdict.Verdict == pkgdispatch.VerdictBlocked {
	span.SetAttributes(otelai.HumanIntervention())
}
sampled := span.SpanContext().IsSampled()
span.End(trace.WithTimestamp(endTime))

thisSpanID := span.SpanContext().SpanID()
if !thisSpanID.IsValid() || thisSpanID == parentSpanID {
	return trace.SpanID{}, true, false // tracing-dark run — no-op provider
}
return thisSpanID, sampled, true
```

**Oversight event marker composition** (D-16 needs a NEW `otelai.OversightEvent(node, verb, refundCents)` helper following the `FailureDetail`/`EnvelopeDegraded` marker-attribute convention, `pkg/otelai/attrs.go` lines 309-334):
```go
// FailureDetail returns the two D-03 failure-classification attributes ...
//   - tide.exit_code=<exitCode>  (D-05: no module counterpart)
//   - tide.reason=<reason>       (D-05: no module counterpart)
func FailureDetail(exitCode int, reason string) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.Int(keyExitCode, exitCode),
		attribute.String(keyReason, reason),
	}
}

// EnvelopeDegraded returns the single D-04 marker attribute ...
//   - tide.envelope.degraded=true
func EnvelopeDegraded() attribute.KeyValue {
	return attribute.Bool(keyEnvelopeDegraded, true)
}
```
D-16's oversight span composes: `otelai.HumanIntervention()` (already defined, `attrs.go` lines 517-522, currently only called from the verifier-BLOCKED path at `span_emission.go:409`) + the new `otelai.OversightEvent(node, verb, refundCents)` (tide.-prefixed per the const-block convention at `attrs.go` lines 92-109, since node/verb/refund are TIDE-specific, unlike the shared `loop.*` family) + `otelai.SessionID(string(project.UID))`.

**Promotion span hook site** (`internal/systemloop/experiment_completion.go` lines 194-236, `patchRunningTerminal` — the natural, ALREADY-EXISTING hook for the promotion-decision span; D-15 notes `internal/systemloop` emits ZERO spans today):
```go
func (r *ExperimentReconciler) patchRunningTerminal(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment, out pkgdispatch.EnvelopeOut) (ctrl.Result, error) {
	// ... verdict classification ...
	patch := client.MergeFrom(exp.DeepCopy())
	exp.Status.Evaluation = &tideprojectv1alpha3.EvaluationSummary{ /* ... */ }
	exp.Status.CostCents = out.Usage.EstimatedCostCents
	switch {
	case verdict == pkgdispatch.VerdictApproved:
		exp.Status.Phase = tideprojectv1alpha3.LevelPhaseAwaitingApproval
		// ... ConditionWaveOrLevelPaused stamp ...
	// ... other branches ...
	}
	// NEW (Phase 62): call the new promotion_span.go synthesizer HERE,
	// same call-site shape as synthesizeEvaluatorSpan's completion-handler
	// callers — create-and-close within this single function body, never
	// held open across the Reconcile() return.
}
```

---

### CRD schema additive fields: `api/v1alpha3/milestone_types.go` / `phase_types.go` / `plan_types.go` / `task_types.go`

**Analog:** `milestone_types.go`'s own `GenerateFilter`/`Tournament` pair (lines 49-69) — the established additive-optional-pointer-field-with-mutual-exclusion-CEL pattern for adding a new declarative spec surface to an existing level type without touching unrelated fields.

```go
// GenerateFilter is a generate-and-filter round request (Phase 59
// FAN-04/D-04) this Milestone's parent planner may attach when emitting
// this child. Presence alone does not fire a round — the chart-config
// gate ... plus rails resolution at dispatch admission decide whether it
// fires, exactly as tidepool.n does not self-admit. Mutually exclusive
// with Tournament (61-CONTEXT.md D-12) — authoring both on the same child
// is a config error parked at admission, never a silent precedence pick.
// +optional
GenerateFilter *GenerateFilterRequest `json:"generateFilter,omitempty"`

// +optional
Tournament *TournamentRequest `json:"tournament,omitempty"`
```
Follow this exact shape for `Spec.Culled *CulledMarker` / `Spec.Rescope *RescopeMarker` / `Spec.Budget *BudgetEnvelope` (D-12b: sparse/optional, nil = unset — draws from ancestor). Do NOT collapse into inline scalar fields; a pointer-to-struct marker matches the "presence alone does not fire X" discretion pattern this codebase already uses for gated declarative surfaces.

**CEL immutability precedent** (`task_types.go` line 90, `VerificationSpec`'s Locked→Superseded transition rule — D-06's exact template):
```go
// +kubebuilder:validation:XValidation:rule="oldSelf.phase != 'Locked' || self == oldSelf || self.phase == 'Superseded'",message="verification is immutable once Locked; supersede to a new version to change it"
```
Per RESEARCH Pitfall 6, the cull marker's rule is the SIMPLER one-way form (once set, can never change or clear) — `!has(oldSelf.culled) || self.culled == oldSelf.culled` — not the three-way Locked/Superseded branch (cull has no supersede-in-place state; wrong-cull recovery is D-06's "rescope the parent," a different node entirely).

**Tidepool-shape immutability sibling** (`task_types.go` line 470, an even closer one-way analog):
```go
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="tidepool shape is immutable once set"
```

**Self-dependency CEL precedent** (`milestone_types.go` line 137, for reference on where object-level — not field-level — CEL markers live in this codebase):
```go
// +kubebuilder:validation:XValidation:rule="!has(self.spec.dependsOn) || !(self.metadata.name in self.spec.dependsOn)",message="a milestone cannot depend on itself"
```

**Status marker precedent for exactly-once semantics** (`milestone_types.go` lines 83-100, `MilestoneRolledUpUID`/`MilestoneSpanEmittedUID` — the durable per-attempt marker shape Pitfall 3 (refund/cascade double-fire) requires, keyed by Job UID not name):
```go
// MilestoneRolledUpUID is the name of this Milestone's planner Job whose Usage
// was successfully rolled up into the Project budget. Prevents double-counting
// when the reporter Job has TTL-GC'd before a reconcile re-observes it.
// +optional
MilestoneRolledUpUID string `json:"milestoneRolledUpUID,omitempty"`

// MilestoneSpanEmittedUID is the UID of the planner Job whose completion has
// already had its dispatch span synthesized. Gates one-span-per-Job-attempt
// emission INDEPENDENT of envReadOK ...
// +optional
MilestoneSpanEmittedUID string `json:"milestoneSpanEmittedUID,omitempty"`
```
A `CulledRefundedUID`/similar marker on the culled node's own status (mirroring `TidepoolWinnerSettledUID`'s "{taskUID}-{attempt}" keyed idempotency, per RESEARCH's Common Pitfall 3 and Don't-Hand-Roll table) prevents double-refund on a re-reconcile.

---

### Condition/Reason/Phase vocabulary: `api/v1alpha3/shared_types.go`

**Analog:** itself — the Billing (Phase 13) / Budget (Phase 14) / Failure (Phase 25) / Verify (Phase 51/52) const-block quartet (lines 264-384), each following the identical `Condition<X>` + `Reason<Y>` + `Annotation<X>ResumedAt` triad with a doc-comment block explaining "what SETS it / what READS it / what CLEARS it."

```go
// Phase NN condition + reason vocabulary — <short description> (<REQ-ID>).
const (
	// Condition<X> — <what it means>; new dispatch is halted <scope> until
	// <recovery action>. Set by <writer>; read by <readers>; cleared by <clearer>.
	Condition<X> = "<X>"

	// Reason<Y> — <specific trigger>.
	Reason<Y> = "<Y>"

	// Annotation<X>ResumedAt — RFC3339 timestamp stamped by `tide resume`
	// when clearing the <X> condition. Consumed by the reconciler backstop
	// to ignore evidence from before the resume timestamp.
	Annotation<X>ResumedAt = "tideproject.k8s/<x>-resumed-at"
)
```
`ConditionBudgetExhausted`/`ReasonSubtreeBudgetExhausted`/`AnnotationBudgetResumedAt` is the fourth-generation member (RESEARCH Assumption A5 — naming is Claude's Discretion, this shape is not). The `LevelPhase*` const block (lines 631-683) is the sibling precedent for the new `LevelPhaseCulled` terminal — a bare string constant alongside `LevelPhaseFailed`/`LevelPhaseVerifyHalted`, with the SAME "distinct halt class, never a reinterpretation of X" doc-comment discipline `LevelPhaseVerifyHalted`'s comment (lines 665-682) models.

---

### Schema removal: `api/v1alpha3/loop_types.go` + 4 call sites (OVR-04)

**Fields to remove** (`loop_types.go` lines 57-66, 187-200 — read directly, matches RESEARCH's checklist exactly):
```go
// Autonomy declares how much of the bounded exit/escalation path runs
// without a human in the loop.
// +optional
Autonomy AutonomyLevel `json:"autonomy,omitempty"`

// EvaluatorRef names the evaluator config this LoopPolicy resolves
// against (same-namespace name ref, mirroring PlanRef/PhaseRef/
// MilestoneRef — plain string, not corev1.LocalObjectReference).
// +optional
EvaluatorRef string `json:"evaluatorRef,omitempty"`
```
and the `AutonomyLevel` type + `AutonomyAutonomous`/`AutonomySupervised` consts (lines 187-200).

**Confirmed production call sites to strip** (grep-verified this session, matches RESEARCH's checklist byte-for-byte):
```
internal/controller/dispatch_helpers.go:1007   EvaluatorRef: spec.Evaluator,      (inside ResolveLoopPolicy)
internal/controller/level_verify.go:445        EvaluatorRef: spec.Evaluator,
internal/controller/plan_controller.go:1498    EvaluatorRef: verification.Evaluator,
internal/controller/task_controller.go:3378    EvaluatorRef: verification.Evaluator,
internal/controller/task_controller.go:3456    EvaluatorRef: verification.Evaluator,
```
`dispatch_helpers.go`'s `ResolveLoopPolicy` (around line 1003-1008) returns the struct literal that carries this field — removing `EvaluatorRef` narrows the return to:
```go
return tideprojectv1alpha3.LoopPolicy{
	Level:            tideprojectv1alpha3.LoopLevel(level),
	MaxIterations:    maxIter,
	EscalationPolicy: escalation,
	// EvaluatorRef line REMOVED (OVR-04)
}
```

**Envelope-side field** (`pkg/dispatch/envelope.go` lines 697-699, `VerifyContext.EvaluatorRef`):
```go
// EvaluatorRef names the evaluator config this dispatch resolves against
// (same-namespace name ref, plain string — not corev1.LocalObjectReference).
EvaluatorRef string `json:"evaluatorRef,omitempty"`
```
Confirmed: `pkg/dispatch/testdata/envelope_in_golden.json` carries no `verify` block (planner-envelope fixture) — needs no golden change per RESEARCH. `VerificationSpec.Evaluator` (the RAW authored field, `task_types.go` line 133, distinct from `LoopPolicy.EvaluatorRef`) is confirmed present and is Open Question 1 — surface to the plan-check step before removing; CONTEXT.md's locked text names only `LoopPolicy.Autonomy`/`LoopPolicy.EvaluatorRef`.

---

### Dashboard read-only additions

**Analog:** `dashboard/web/src/components/StatusBadge.tsx`'s `STATUS_TABLE` (lines 64-176) and `ConditionBadge.tsx`'s `CONDITION_TABLE` (lines 35-66) — verbatim-vocabulary `Record<Value, Row>` maps, one row per badge, each carrying `icon`/`iconName`/`label`/`colorVar`/`srDescription`.

```tsx
const CONDITION_TABLE: Record<string, ConditionRow> = {
  BudgetBlocked: {
    icon: Wallet, iconName: "Wallet", label: "Budget blocked",
    colorVar: "var(--color-status-blocked)",
    srDescription: "Budget cap reached — dispatch halted. Raise spec.budget.absoluteCapCents or apply the bypass annotation to resume",
  },
  VerifyHalt: {
    icon: OctagonPause, iconName: "OctagonPause", label: "Verify halted",
    colorVar: "var(--color-status-blocked)",
    srDescription: "Verification halted without an approved verdict — dispatch held. Review staged findings and run `tide resume`",
  },
};
```
`BudgetExhausted` (scoped) is a new `CONDITION_TABLE` row, same `--color-status-blocked` family (policy-halted, recoverable — not a failure), a distinct lucide glyph never reused within the blocked family (per the file's own "no shared glyph within a color family" rule). `Culled` is a new `StatusBadge.tsx` `STATUS_TABLE` row — distinct from `Failed` (own colorVar/iconName/label, per the file's `VerifyHalted`-distinctness-from-`Failed` precedent, asserted by its own `.test.tsx`).

**Copy-command affordance** — `dashboard/web/src/components/TaskDetailDrawer.tsx`'s `actionsForStatus` (lines 134-190+) + `ClipboardCopyAction.tsx` (full file, 103 lines):
```tsx
function actionsForStatus(task: TaskDetailData): ActionButton[] {
  const proj = task.projectName;
  switch (task.status) {
    case "AwaitingApproval":
      return [
        { variant: "primary", label: "Approve", command: `tide approve ${proj}` },
        { variant: "destructive", label: "Reject", command: `tide reject ${proj}` },
      ];
    case "Paused":
      return [
        { variant: "primary", label: "Resume", command: `tide resume ${proj}` },
        { variant: "destructive", label: "Cancel", command: `tide cancel ${proj} --force` },
      ];
    // ...
  }
}
```
```tsx
<ClipboardCopyAction command={cmd} label="Copy" variant="primary" />
```
D-13's "display + copy-command; mutations stay CLI-only" is this EXACT existing pattern — a `Culled`/`BudgetExhausted`/rescope-parked node's drawer gets a new `actionsForStatus` case returning `ClipboardCopyAction` buttons templated with the exact `tide cull <kind>/<name>` / `tide budget set ...` / `tide resume <kind>/<name>` command strings, never a fetch-mutating handler. `cmd/dashboard/router_test.go`'s GET-only invariant stays untouched — no new dashboard API mutation routes.

## Shared Patterns

### Halt-class dispatch gate (applies to `cull_cascade.go`, `rescope_hold.go`, `budget_envelope.go`)
**Source:** `internal/controller/billing_halt.go` + `failure_halt.go` + `budget_blocked.go` (full files)
**Apply to:** every new halt/park condition this phase introduces
- `check<X>(obj) bool` — nil-safe reader via `meta.IsStatusConditionTrue`
- `set<X>IfNeeded(ctx, c, obj, ...) error` — idempotent writer via `client.MergeFrom` + `meta.SetStatusCondition` + `c.Status().Patch`
- A resume time-fence (`Annotation<X>ResumedAt`, RFC3339) read by the setter, stamped by `tide resume`'s clear path — fail-closed on zero timestamp or unparseable annotation (always falls through to re-stamping the halt)
- Wired into the shared chokepoint (`checkDispatchHolds`, `dispatch_helpers.go:1390-1439`) or a new parallel `checkOversightHolds` sibling called at the same five sites (RESEARCH Open Question 4)

### Annotation/spec-patch write (applies to all three CLI verbs)
**Source:** `cmd/tide/approve.go` lines 536-551 (`patchApproveLevel`) + lines 192-202 (`approveWave`'s inline Get+MergeFrom+Patch)
**Apply to:** `cull.go`, `rescope.go`, `budget.go`
```go
original := obj.DeepCopyObject().(client.Object)
patch := client.MergeFrom(original)
// ... mutate obj.Spec.<Field> or obj.Annotations ...
if err := c.Patch(ctx, obj, patch); err != nil {
	return fmt.Errorf("patch %s/%s: %w", kind, obj.GetName(), err)
}
```
Use `client.MergeFromWithOptimisticLock{}` (not plain `MergeFrom`) on any node whose `Status.Phase` can also transition via a human-triggered `tide approve`/`tide resume` path concurrently — RESEARCH Pitfall 4, mirroring `level_status.go`'s three `AwaitingApproval` park wrappers.

### Exactly-once durable marker (applies to cull refund, rescope cull-at-approval, budget breach-park)
**Source:** `api/v1alpha3/milestone_types.go` lines 83-100 (`MilestoneRolledUpUID`/`MilestoneSpanEmittedUID`) — the "stamp a durable per-attempt UID marker BEFORE the side effect" idiom
**Apply to:** refund arithmetic (cull), atomic old-cull-plus-materialize (rescope approval), park-once semantics (budget breach)
Stamp the marker on the node's OWN status in the SAME patch (or an immediately-preceding patch) that performs the side effect; a re-reconcile that observes the marker already present treats the side effect as already-done — never re-fires.

### Retroactive span synthesis (applies to `promotion_span.go` + the new oversight-event emitter)
**Source:** `internal/controller/span_emission.go` lines 91-293 (`synthesizePlannerSpan`) and 327-453 (`synthesizeEvaluatorSpan`)
**Apply to:** every new span emission site this phase adds
- Create AND close within one function call — never held open across `Reconcile()` return
- `otelai.TraceIDFromUID(string(project.UID))` for the deterministic TraceID; skip emission (never emit with a random/zero TraceID) on nil project or a TraceIDFromUID error
- `trace.NewSpanContext({..., Remote: true})` — parent is always reconstructed from durably-persisted status, never a locally-held live SpanContext
- Guard against the tracing-dark no-op-provider case: `if !thisSpanID.IsValid() || thisSpanID == parentSpanID { return ..., false }`

### CEL immutability (applies to the cull marker)
**Source:** `api/v1alpha3/task_types.go` line 90 (`VerificationSpec`'s Locked→Superseded rule) and line 470 (`TidepoolSpec`'s `self == oldSelf` one-way rule)
**Apply to:** the cull marker field on every cullable level's spec
```
+kubebuilder:validation:XValidation:rule="!has(oldSelf.culled) || self.culled == oldSelf.culled",message="cull marker is immutable once set"
```

## No Analog Found

Three primitives are genuinely novel (RESEARCH's own "three genuinely novel pieces" — zero prior implementation in this codebase). Planner should design these fresh, using the closest partial-match analogs cited, not treat them as pure extensions:

| File | Role | Data Flow | Reason |
|---|---|---|---|
| `pkg/dag/reachability.go` (`ForwardReachable`) | utility (graph primitive) | transform | `globalDependentsMapper` (task_controller.go) is a ONE-HOP watch mapper, not a transitive BFS; `computeGlobalIndegree` counts unsatisfied predecessors of ONE task, not a forward closure. `pkg/dag/kahn.go` is the closest sibling (same package, same types, same doctrine) but solves a different problem (layered topo-sort, not reachability) — partial match only, see Pattern Assignments above for the recommended shape. |
| Subtree spend derivation (lands inside `budget_envelope.go` + `internal/budget/reservation.go` extension) | service (accounting) | transform (derived, never cached) | `Project.Status.Budget.CostSpentCents` is the ONLY settled-spend storage in the codebase today, and it is project-wide. `LoopStatus.CostCents` is declared but NEVER assigned in production code (grep-verified zero non-test call sites) — RESEARCH Pitfall 1/2's "wired but never ran" class. No existing per-node settled-cost derivation to copy; must be designed fresh per RESEARCH's recommendation (wire `LoopStatus.CostCents` at Task terminal-success, derive Milestone/Phase totals by summing descendant Tasks via `buildScopeResolver.resolveScope` at read time). |
| Sibling-group span correlator (lands inside `span_emission.go`'s `buildLevelEnrichment` extension) | utility (attribute builder) | transform | `LabelTidepoolGroup`/`LabelTidepoolRole`/`LabelTidepoolIndex` (confirmed present, `internal/owner/label.go` lines 52-63) exist as K8s labels on sibling/reduce CRs, but nothing threads a group identifier onto the corresponding OTel spans today — each sibling Task's `LoopRunID` is its own UID, not a shared group value. `buildLevelEnrichment` (`span_emission.go` lines 503-557) is the closest existing enrichment plumbing to extend (RESEARCH's recommended option (a): add a `tidepool_group`/`tidepool_role` key gated on the Task carrying `LabelTidepoolGroup`), but the group-correlation concept itself has no prior span-side implementation. |

## Metadata

**Analog search scope:** `cmd/tide/`, `internal/controller/` (halt-class files, `depgraph.go`, `dispatch_helpers.go`, `level_status.go`, `span_emission.go`, `tidepool_rails.go`), `internal/budget/`, `internal/gates/`, `internal/systemloop/`, `pkg/dag/`, `pkg/dispatch/`, `pkg/otelai/`, `api/v1alpha3/` (schema files), `dashboard/web/src/components/` (badge + drawer + clipboard-action components), `internal/owner/`.
**Files read directly this session:** `cmd/tide/{approve,cancel,resume,describe_budget,subcommands,root_flags}.go`; `internal/controller/{billing_halt,failure_halt,budget_blocked,depgraph,span_emission,level_status,tidepool_rails(partial),dispatch_helpers(partial)}.go`; `pkg/dag/kahn.go`; `internal/budget/reservation.go`; `pkg/otelai/attrs.go`; `internal/gates/annotation.go`; `api/v1alpha3/{loop_types,task_types(partial),project_types(partial),shared_types(partial),milestone_types}.go`; `pkg/dispatch/envelope.go` (partial); `internal/systemloop/experiment_completion.go` (partial); `internal/owner/label.go` (grep); `dashboard/web/src/components/{StatusBadge,ConditionBadge,ClipboardCopyAction,TaskDetailDrawer(partial)}.tsx`.
**Pattern extraction date:** 2026-08-06
