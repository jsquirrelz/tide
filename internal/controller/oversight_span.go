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

// oversight_span.go synthesizes retroactive spans for Oversight command
// decisions (Phase 62, D-16) — cull, rescope, budget breach, and resume —
// onto the project trace. D-16 makes spans the ONLY record of an oversight
// decision: nothing is written to etcd or the run branch, and nothing ever
// reconciles from a span, so this emitter IS the audit trail every verb
// controller (cull_cascade.go, rescope, budget-breach, resume) calls
// exactly once per decision.
package controller

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/otelai"
)

// oversightEvent describes a single human-directed Oversight command
// decision to be recorded as a span (D-16 — spans are the ONLY record;
// nothing reconciles from them).
//
// Reason carries the MACHINE condition reason the calling controller has
// already classified (e.g. "CulledByOperator", "SubtreeBudgetExhausted") —
// NEVER CullMarker.Reason or RescopeMarker.Note operator free text
// (D-62-05a). There is deliberately no free-text field on this struct: the
// redaction question internal/harness/redact.String exists to answer
// cannot be answered wrong by some future caller if the struct structurally
// cannot carry prose in the first place.
type oversightEvent struct {
	// Verb is the operator command: "cull" | "rescope" | "budget" | "resume".
	Verb string
	// NodeKind is the D-09 kind half of the node the verb acted on:
	// "milestone" | "phase" | "plan" | "task" | "project".
	NodeKind string
	// NodeName is the acted-on object's own Name.
	NodeName string
	// RefundCents is USD cents refunded by this command — 0 for a
	// non-refunding event (rescope, budget, resume). otelai.OversightEvent
	// omits the refund attribute entirely rather than emit a fabricated
	// zero (T-62-02-04).
	RefundCents int64
	// Reason is the machine condition reason driving this event — NEVER
	// operator-supplied free text (D-62-05a).
	Reason string
	// At is the decision's own instant, used as BOTH the span's start and
	// end timestamp — an oversight decision is an instant, not a duration.
	At time.Time
}

// synthesizeOversightSpan synthesizes a retroactive span for a single
// Oversight command decision (D-16), following the exact retroactive
// span-synthesis contract synthesizePlannerSpan/synthesizeEvaluatorSpan
// already establish (span_emission.go): a deterministic TraceID derived
// from the Project's own UID, a Remote parent SpanContext reconstructed
// from the Project's persisted ProjectTraceSpanID, create-and-close within
// one call, and the same tracing-dark no-op-provider guard.
//
// A nil project (no deterministic TraceID available) and a TraceIDFromUID
// error both skip emission — span loss is preferred over an unanchored
// span, the same "loss over incorrect Phoenix data" policy the
// planner/evaluator emitters already accept.
//
// Returns true only when a real span was minted and exported; false on
// every skip path, including the tracing-dark case.
func synthesizeOversightSpan(ctx context.Context, project *tideprojectv1alpha3.Project, ev oversightEvent) bool {
	if project == nil {
		logf.FromContext(ctx).Info("skipping oversight span emission: nil project (no deterministic TraceID available)", "verb", ev.Verb)
		return false
	}
	traceID, err := otelai.TraceIDFromUID(string(project.UID))
	if err != nil {
		logf.FromContext(ctx).Error(err, "skipping oversight span emission: TraceIDFromUID failed", "verb", ev.Verb, "project", project.Name)
		return false
	}

	// Remote:true — the parent span ID is reconstructed from durably
	// persisted status, possibly written by another replica, never a
	// locally-held live SpanContext (mirrors synthesizePlannerSpan's D-02
	// posture).
	parentSpanID := spanIDFromHexOrZero(project.Status.ProjectTraceSpanID)
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     parentSpanID,
		TraceFlags: trace.FlagsSampled,
		Remote:     true,
	})
	ctx = trace.ContextWithSpanContext(ctx, sc)

	tracer := otel.Tracer("tide.dispatch")
	spanName := "oversight." + ev.Verb
	// A decision is an instant, not a duration — the same timestamp opens
	// and closes the span, unlike the Job-bounded planner/evaluator spans.
	_, span := tracer.Start(ctx, spanName, trace.WithTimestamp(ev.At))

	span.SetAttributes(otelai.HumanIntervention())
	span.SetAttributes(otelai.OversightEvent(ev.NodeKind+"/"+ev.NodeName, ev.Verb, ev.Reason, ev.RefundCents)...)
	span.SetAttributes(otelai.SessionID(string(project.UID)))
	// No otelai.LoopAttributes call: oversightEvent carries no run identity
	// field at all (an operator command is not itself a loop iteration) —
	// the loop.* family is omitted entirely rather than emitted with
	// fabricated empties, mirroring LoopAttributes' own omit-when-absent
	// discipline.

	span.SetStatus(codes.Ok, "")
	span.End(trace.WithTimestamp(ev.At))

	// 46-REVIEW WR-01 parallel (span_emission.go): under a no-op
	// TracerProvider (tracing dark) Tracer.Start propagates the
	// reconstructed parent SpanContext untouched — no real SpanID is
	// minted. Return false rather than have a caller persist a
	// parent-colliding or zero-hex span ID.
	thisSpanID := span.SpanContext().SpanID()
	if !thisSpanID.IsValid() || thisSpanID == parentSpanID {
		return false
	}
	return true
}
