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

package dispatch

import "testing"

// TestSelfInstruments_KnownImagesDefaultFalse asserts that every currently
// shipping non-self-instrumenting image (the Claude-CLI subagent) resolves
// to "does not self-instrument" — the reporter's events.jsonl synthesizer
// (internal/reporter/tracesynth.go) must run for it (ADAPT-01).
func TestSelfInstruments_KnownImagesDefaultFalse(t *testing.T) {
	for _, img := range []string{
		"ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9",
		"ghcr.io/jsquirrelz/tide-claude-subagent@sha256:deadbeef",
		"",
	} {
		if SelfInstruments(img) {
			t.Errorf("SelfInstruments(%q) = true, want false (no self-instrumenting runtime at this image)", img)
		}
	}
}

// TestSelfInstruments_UnknownImageDefaultsFalse pins D-03's default-safe
// polarity: an unrecognized or unparseable image must default to
// "synthesize" (false), never to "assume native" (true) — a false "native"
// assumption silently drops spans, while a false "synthesize" assumption is
// at worst visible duplication (Pitfall 7).
func TestSelfInstruments_UnknownImageDefaultsFalse(t *testing.T) {
	if SelfInstruments("some-future-unregistered-image:latest") {
		t.Error("SelfInstruments on an unknown image = true, want false (D-03 fail-closed default)")
	}
}

// TestSelfInstruments_LangGraphVerifierImageTrue pins Phase 51 D-02 re-keyed
// to image (Phase 54 D-03): the tide-langgraph-verifier image self-
// instruments via openinference-instrumentation-langchain in-process, so the
// reporter must skip events.jsonl synthesis for it — proven for both a
// tag-qualified and a digest-qualified ref.
func TestSelfInstruments_LangGraphVerifierImageTrue(t *testing.T) {
	for _, img := range []string{
		"ghcr.io/jsquirrelz/tide-langgraph-verifier:1.0.9",
		"ghcr.io/jsquirrelz/tide-langgraph-verifier@sha256:cafef00d",
	} {
		if !SelfInstruments(img) {
			t.Errorf("SelfInstruments(%q) = false, want true (self-instruments via openinference-instrumentation-langchain)", img)
		}
	}
}

// TestSelfInstruments_LangGraphInNonBasenamePathSegment_False pins the A1
// anti-false-positive guard: "langgraph" appearing in a non-basename path
// segment must never match — only an EXACT basename match against the
// compiled registry counts.
func TestSelfInstruments_LangGraphInNonBasenamePathSegment_False(t *testing.T) {
	if SelfInstruments("ghcr.io/langgraph-tools/other-image:1") {
		t.Error(`SelfInstruments("ghcr.io/langgraph-tools/other-image:1") = true, want false (A1 guard: "langgraph" in a non-basename path segment)`)
	}
}
