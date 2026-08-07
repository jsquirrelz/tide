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

// promotion_span.go is internal/systemloop's FIRST span emission (Phase 62
// Plan 05, OBS-06 D-15). Before this file, the System loop wrote real
// evidence to Status but emitted zero OpenTelemetry spans — System-loop
// promotions and rollbacks were structurally invisible to Phoenix. Both
// emitters here follow span_emission.go's synthesizeEvaluatorSpan spine
// exactly (deterministic TraceID from the owning Project's UID, a Remote
// parent SpanContext reconstructed from the Project's persisted
// ProjectTraceSpanID, create-and-close within one call, and the same
// tracing-dark no-op-provider guard) — this package cannot import
// internal/controller (RESEARCH.md Pitfall 2), so the small shared spine is
// duplicated here rather than shared.
package systemloop

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	"github.com/jsquirrelz/tide/pkg/otelai"
)

// spanIDFromHexOrZero parses a persisted status hex string into a
// trace.SpanID, returning the zero/invalid value on empty or malformed
// input — never errors, mirroring internal/controller's identical helper
// (span_emission.go) so every {Level}TraceSpanID-style field, set or unset,
// degrades the same way across both packages.
func spanIDFromHexOrZero(hex string) trace.SpanID {
	if hex == "" {
		return trace.SpanID{}
	}
	id, err := trace.SpanIDFromHex(hex)
	if err != nil {
		return trace.SpanID{}
	}
	return id
}

// resolveExperimentProject fetches the Project exp.Spec.ProjectRef names —
// the shared "no Project, no deterministic TraceID, skip rather than emit
// an unanchored span" precondition both emitters below share. A NotFound
// (or any other Get error) both return ok=false; callers never fabricate a
// TraceID from a missing Project.
func resolveExperimentProject(ctx context.Context, c client.Client, exp *tideprojectv1alpha3.SystemExperiment) (*tideprojectv1alpha3.Project, bool) {
	var project tideprojectv1alpha3.Project
	if err := c.Get(ctx, client.ObjectKey{Namespace: exp.Namespace, Name: exp.Spec.ProjectRef}, &project); err != nil {
		return nil, false
	}
	return &project, true
}

// synthesizeExperimentEvaluationSpan synthesizes a retroactive span for a
// SystemExperiment's terminal evaluator verdict (OBS-06 D-15) — the System
// loop's own EVALUATOR-kind sibling of Phase 51's Task-loop
// synthesizeEvaluatorSpan. Call exactly once per experiment, from
// patchRunningTerminal immediately AFTER its r.Status().Patch succeeds
// (WR-05 — emitting first duplicated the span on any patch Conflict), gated
// on the caller's pre-patch exp.Status.Evaluation == nil (D-62-05b) — a
// second reconcile of an already-terminal experiment never reaches this
// call at all (reconcileRunning's own early return), so this function does
// not re-check that guard itself.
//
// A SystemExperiment whose Spec.ProjectRef resolves to no Project skips
// emission and returns false — the same "span loss over an unanchored
// span" policy synthesizePlannerSpan/synthesizeEvaluatorSpan already
// accept. Emission never fails the caller: every branch returns a bool,
// never an error, so a tracing-dark run or an unresolvable Project simply
// logs (at Info, non-fatal) and returns false.
func synthesizeExperimentEvaluationSpan(
	ctx context.Context,
	c client.Client,
	exp *tideprojectv1alpha3.SystemExperiment,
	out pkgdispatch.EnvelopeOut,
	verdict pkgdispatch.Verdict,
	parkedForApproval bool,
) bool {
	project, ok := resolveExperimentProject(ctx, c, exp)
	if !ok {
		logf.FromContext(ctx).Info("skipping experiment evaluation span emission: Project not resolvable", "experiment", exp.Name, "project", exp.Spec.ProjectRef)
		return false
	}
	traceID, err := otelai.TraceIDFromUID(string(project.UID))
	if err != nil {
		logf.FromContext(ctx).Error(err, "skipping experiment evaluation span emission: TraceIDFromUID failed", "experiment", exp.Name)
		return false
	}

	// Remote:true — SystemExperiment has no {Level}TraceSpanID of its own
	// (it lives at the project level, not nested under milestone/phase/
	// plan/task), so every evaluation span parents directly on the
	// Project's own persisted root span.
	parentSpanID := spanIDFromHexOrZero(project.Status.ProjectTraceSpanID)
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     parentSpanID,
		TraceFlags: trace.FlagsSampled,
		Remote:     true,
	})
	spanCtx := trace.ContextWithSpanContext(ctx, sc)

	tracer := otel.Tracer("tide.dispatch")
	now := time.Now()
	_, span := tracer.Start(spanCtx, "system.evaluation", trace.WithTimestamp(now))

	evaluatorVersion := ""
	if out.RunEvidence != nil && len(out.RunEvidence.EvaluatorVersions) > 0 {
		evaluatorVersion = out.RunEvidence.EvaluatorVersions[0]
	}
	span.SetAttributes(otelai.EvaluationAttributes(string(verdict), evaluatorVersion)...)
	span.SetAttributes(otelai.SessionID(string(project.UID)))

	// D-05/OBS-01 parallel (span_emission.go): loop.* identity, gated on a
	// non-empty AttemptID — never fabricated for a degraded/unreadable
	// envelope that carries no run identity at all.
	if out.AttemptID != "" {
		candidateVersion := ""
		if out.Git != nil {
			candidateVersion = out.Git.HeadSHA
		}
		span.SetAttributes(otelai.LoopAttributes(
			otelai.LoopKindEvaluator, out.AttemptID, out.LoopRunID,
			out.Usage.Iterations, candidateVersion, string(out.TerminalReason),
		)...)
	}

	// parkedForApproval covers BOTH terminal branches that leave the
	// experiment at AwaitingApproval (patchRunningTerminal's
	// VerdictApproved case and the ShadowPair floor-judgment case) — either
	// way, a human decision is now required, matching
	// synthesizeEvaluatorSpan's own VerdictBlocked-only precedent for the
	// Task loop.
	if parkedForApproval {
		span.SetAttributes(otelai.HumanIntervention())
	}

	// IN-05: every sibling emitter sets a span status; this one did not, so
	// system.evaluation spans arrived Unset in Phoenix while every other
	// TIDE span arrived Ok. The span records that an evaluation COMPLETED —
	// the verdict itself is carried by evaluation.* attributes, not by span
	// status (a REPAIRABLE/BLOCKED verdict is evidence, not an emitter
	// error), so Ok is correct regardless of verdict.
	span.SetStatus(codes.Ok, "")
	span.End(trace.WithTimestamp(now))

	// 46-REVIEW WR-01 parallel: a tracing-dark run mints no real SpanID.
	thisSpanID := span.SpanContext().SpanID()
	if !thisSpanID.IsValid() || thisSpanID == parentSpanID {
		return false
	}
	return true
}

// synthesizePromotionSpan synthesizes a retroactive span for a System-loop
// promotion or rollback becoming durable (OBS-06 D-15) — the FIRST spans
// internal/systemloop has ever emitted for this loop-closing action. Called
// from recordPromotion (verb "promote", the shared durable-write point for
// both the config/runtime levelsPatch path and the template/prompt git
// path — D-62-05b) and from ApplyRollback (verb "rollback") immediately
// after their own status patch lands.
//
// Every promotion/rollback IS, by construction, a human-directed action —
// "evidence is necessary, human approval is sufficient" (promotion.go's own
// doc comment) — so human_intervention is always stamped, unlike the
// evaluation span above where it depends on the verdict.
//
// The span's tide.oversight.node names the target ("<level>/<field>" for a
// levelsPatch promotion; "template/prompt" for the git mechanism, which has
// no PromotionTarget at all) — reusing D-16's OversightEvent family rather
// than inventing a parallel one, per this plan's action text.
func synthesizePromotionSpan(
	ctx context.Context,
	c client.Client,
	exp *tideprojectv1alpha3.SystemExperiment,
	verb string,
	record *tideprojectv1alpha3.PromotionRecord,
) bool {
	project, ok := resolveExperimentProject(ctx, c, exp)
	if !ok {
		logf.FromContext(ctx).Info("skipping promotion span emission: Project not resolvable", "experiment", exp.Name, "project", exp.Spec.ProjectRef, "verb", verb)
		return false
	}
	traceID, err := otelai.TraceIDFromUID(string(project.UID))
	if err != nil {
		logf.FromContext(ctx).Error(err, "skipping promotion span emission: TraceIDFromUID failed", "experiment", exp.Name, "verb", verb)
		return false
	}

	parentSpanID := spanIDFromHexOrZero(project.Status.ProjectTraceSpanID)
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     parentSpanID,
		TraceFlags: trace.FlagsSampled,
		Remote:     true,
	})
	spanCtx := trace.ContextWithSpanContext(ctx, sc)

	tracer := otel.Tracer("tide.dispatch")
	now := time.Now()
	_, span := tracer.Start(spanCtx, "system."+verb, trace.WithTimestamp(now))

	node := "template/prompt"
	if record != nil && record.Mechanism != promotionMechanismGit {
		node = record.Level + "/" + record.Field
	}
	span.SetAttributes(otelai.HumanIntervention())
	// RefundCents is always 0 here — a promotion/rollback never refunds
	// budget (that is the cull cascade's own concern, D-16), so
	// OversightEvent correctly omits the refund attribute entirely.
	// The reason argument is empty: the verb ("promote"/"rollback") already
	// IS the classification, and a System-loop promotion carries no CONDITION
	// reason of its own — OversightEvent omits the attribute rather than
	// fabricate one (IN-01).
	span.SetAttributes(otelai.OversightEvent(node, verb, "", 0)...)
	span.SetAttributes(otelai.SessionID(string(project.UID)))

	// IN-05, same class as the evaluation span above: set an explicit status
	// so every TIDE span arrives with one rather than a mix of Ok and Unset.
	span.SetStatus(codes.Ok, "")
	span.End(trace.WithTimestamp(now))

	thisSpanID := span.SpanContext().SpanID()
	if !thisSpanID.IsValid() || thisSpanID == parentSpanID {
		return false
	}
	return true
}
