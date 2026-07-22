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

// vendor_capabilities.go is the ADAPT-01 runtime-neutral adapter seam's
// routing datum. SelfInstruments answers "does this image's Subagent
// implementation emit OpenInference spans natively, in-process, during
// Run()?" — the manager consults this at reporter-spawn time (never the
// reporter itself, which trusts only the manager-computed boolean carried on
// the Job — D-02) to decide whether internal/reporter/tracesynth.go's
// events.jsonl parser (the anthropic-CLI runtime's own trace adapter) should
// run at all.
//
// Re-keyed image, not vendor (Phase 54 D-01/D-03): self-instrumenting-ness is
// a property of the FRAMEWORK a container image embeds, never of the LLM
// provider entity Vendor now carries — LangGraph is a framework, not a
// vendor. The registry below is a compiled closed set of image
// basenames (Phase 58's unified authoring image joins it later).
//
// Default-safe (D-03, Pitfall 7): every unrecognized, empty, or unparseable
// image returns false. A false "native" assumption silently produces zero
// spans; a false "synthesize" assumption produces (at worst, once a self-
// instrumenting runtime exists) visible duplicates — always fail toward
// visibility, never toward silence.
package dispatch

import "strings"

// selfInstrumentingImages is the compiled closed set of image repository
// basenames whose Subagent implementation emits OpenInference spans
// natively, in-process (openinference-instrumentation-langchain for the
// LangGraph-framework verifier image today).
var selfInstrumentingImages = map[string]bool{
	"tide-langgraph-verifier": true,
}

// SelfInstruments reports whether image's Subagent implementation emits
// OpenInference spans natively, in-process, so the reporter should skip
// internal/reporter/tracesynth.go's events.jsonl-based synthesis entirely
// for dispatches using that image.
//
// image is normalized before lookup (A1 anti-false-positive guard): a
// digest suffix ("@sha256:...") is stripped, then the ref is truncated to
// its last path segment, then a trailing ":<tag>" is stripped from that
// segment — so "ghcr.io/jsquirrelz/tide-langgraph-verifier:1.0.9" and
// "ghcr.io/jsquirrelz/tide-langgraph-verifier@sha256:abcd..." both resolve
// to the same "tide-langgraph-verifier" basename, while
// "ghcr.io/langgraph-tools/other-image:1" does NOT match — "langgraph"
// appearing in a non-basename path segment is never sufficient, only an
// EXACT basename match against the compiled registry counts.
func SelfInstruments(image string) bool {
	return selfInstrumentingImages[imageBasename(image)]
}

// imageBasename strips a digest suffix, any registry/org path prefix, and a
// trailing tag from image, returning the bare repository name. Empty or
// unparseable input returns "" (never matches the compiled set).
func imageBasename(image string) string {
	if image == "" {
		return ""
	}
	if i := strings.Index(image, "@"); i >= 0 {
		image = image[:i]
	}
	repo := image
	if i := strings.LastIndex(image, "/"); i >= 0 {
		repo = image[i+1:]
	}
	if i := strings.LastIndex(repo, ":"); i >= 0 {
		repo = repo[:i]
	}
	return repo
}
