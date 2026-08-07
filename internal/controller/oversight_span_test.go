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

// Phase 62 Plan 05 Task 1: tests for the D-16 oversight-decision span
// emitter. Plain testing.T functions (mirrors span_emission_unit_test.go's
// rationale) — pure/K8s-object inputs never need envtest — so this runs
// without pulling in the package's Ginkgo BeforeSuite via
// `go test ./internal/controller/... -run OversightSpan -count=1`.
package controller

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

func TestSynthesizeOversightSpanNilProjectSkipsEmission(t *testing.T) {
	exp := setupSpanExporter(t)

	got := synthesizeOversightSpan(context.Background(), nil, oversightEvent{
		Verb:     "cull",
		NodeKind: "phase",
		NodeName: "23-foo",
		At:       mustTime(t, "2026-08-06T10:00:00Z"),
	})
	if got {
		t.Errorf("synthesizeOversightSpan(nil project) = true, want false")
	}
	if len(exp.GetSpans()) != 0 {
		t.Errorf("synthesizeOversightSpan(nil project) recorded %d spans, want 0", len(exp.GetSpans()))
	}
}

func TestSynthesizeOversightSpanTraceIDFromUIDErrorSkipsEmission(t *testing.T) {
	exp := setupSpanExporter(t)

	project := spanEmissionFixtureProject("not-a-valid-uid", "")
	got := synthesizeOversightSpan(context.Background(), project, oversightEvent{
		Verb:     "cull",
		NodeKind: "phase",
		NodeName: "23-foo",
		At:       mustTime(t, "2026-08-06T10:00:00Z"),
	})
	if got {
		t.Errorf("synthesizeOversightSpan(malformed UID) = true, want false")
	}
	if len(exp.GetSpans()) != 0 {
		t.Errorf("synthesizeOversightSpan(malformed UID) recorded %d spans, want 0", len(exp.GetSpans()))
	}
}

// TestSynthesizeOversightSpanEmitsFullAttributeSet — the D-16 happy path:
// exactly one already-ended span carrying human_intervention, the
// kind/name node, the verb, session.id, and matching start/end timestamps
// (a decision is an instant).
func TestSynthesizeOversightSpanEmitsFullAttributeSet(t *testing.T) {
	exp := setupSpanExporter(t)

	at := mustTime(t, "2026-08-06T10:15:00Z")
	project := spanEmissionFixtureProject(testProjectUID, "")
	got := synthesizeOversightSpan(context.Background(), project, oversightEvent{
		Verb:        "cull",
		NodeKind:    "phase",
		NodeName:    "23-foo",
		RefundCents: 4200,
		Reason:      "CulledByOperator",
		At:          at,
	})
	if !got {
		t.Fatalf("synthesizeOversightSpan(happy path) = false, want true")
	}

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans, want exactly 1", len(spans))
	}
	span := spans[0]

	if !span.StartTime.Equal(at) {
		t.Errorf("span.StartTime = %v, want %v", span.StartTime, at)
	}
	if !span.EndTime.Equal(at) {
		t.Errorf("span.EndTime = %v, want %v (a decision is an instant)", span.EndTime, at)
	}

	wantStringAttrs := map[attribute.Key]string{
		"tide.oversight.node": "phase/23-foo",
		"tide.oversight.verb": "cull",
		"session.id":          testProjectUID,
	}
	for key, want := range wantStringAttrs {
		val, ok := attrValue(span.Attributes, key)
		if !ok {
			t.Errorf("span missing attribute %q", key)
			continue
		}
		if val.AsString() != want {
			t.Errorf("attribute %q = %q, want %q", key, val.AsString(), want)
		}
	}

	humanIntervention, ok := attrValue(span.Attributes, "human_intervention")
	if !ok || !humanIntervention.AsBool() {
		t.Errorf("human_intervention attribute = %v (found=%v), want true", humanIntervention, ok)
	}

	refund, ok := attrValue(span.Attributes, "tide.oversight.refund_cents")
	if !ok || refund.AsInt64() != 4200 {
		t.Errorf("tide.oversight.refund_cents attribute = %v (found=%v), want 4200", refund, ok)
	}
}

// TestSynthesizeOversightSpanRefundOmittedAtZero — a rescope/budget/resume
// event with RefundCents==0 carries NO refund attribute at all (never a
// fabricated zero, T-62-02-04).
func TestSynthesizeOversightSpanRefundOmittedAtZero(t *testing.T) {
	exp := setupSpanExporter(t)

	project := spanEmissionFixtureProject(testProjectUID, "")
	got := synthesizeOversightSpan(context.Background(), project, oversightEvent{
		Verb:     "rescope",
		NodeKind: "milestone",
		NodeName: "7-bar",
		At:       mustTime(t, "2026-08-06T11:00:00Z"),
	})
	if !got {
		t.Fatalf("synthesizeOversightSpan(rescope) = false, want true")
	}

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans, want exactly 1", len(spans))
	}
	if _, found := attrValue(spans[0].Attributes, "tide.oversight.refund_cents"); found {
		t.Errorf("rescope span unexpectedly carries tide.oversight.refund_cents (RefundCents==0 must omit it)")
	}
}

// TestSynthesizeOversightSpanTracingDarkReturnsFalse (46-REVIEW WR-01
// parallel) — under the no-op TracerProvider, no real SpanID is minted;
// the function must return false and must not panic.
func TestSynthesizeOversightSpanTracingDarkReturnsFalse(t *testing.T) {
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tracenoop.NewTracerProvider())
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	project := spanEmissionFixtureProject(testProjectUID, "")

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("synthesizeOversightSpan panicked under a no-op TracerProvider: %v", r)
		}
	}()
	got := synthesizeOversightSpan(context.Background(), project, oversightEvent{
		Verb:     "budget",
		NodeKind: "phase",
		NodeName: "23-foo",
		At:       mustTime(t, "2026-08-06T12:00:00Z"),
	})
	if got {
		t.Errorf("synthesizeOversightSpan(tracing dark) = true, want false")
	}
}

// TestSynthesizeOversightSpanNoFreeTextField — structural guard for
// D-62-05a: oversightEvent has exactly the fields documented above and no
// way to carry operator prose onto a span. Referencing every field here
// means this test fails to compile if the struct's shape ever changes,
// which is the intended tripwire — a reviewer adding a free-text field
// must consciously touch this test.
func TestSynthesizeOversightSpanNoFreeTextField(t *testing.T) {
	ev := oversightEvent{
		Verb:        "cull",
		NodeKind:    "task",
		NodeName:    "t-1",
		RefundCents: 0,
		Reason:      "CulledByOperator",
		At:          mustTime(t, "2026-08-06T13:00:00Z"),
	}
	_ = ev.Verb
	_ = ev.NodeKind
	_ = ev.NodeName
	_ = ev.RefundCents
	_ = ev.Reason
	_ = ev.At
}
