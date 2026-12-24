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

// Package gates — see doc.go for package overview.
package gates

import (
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Annotation key constants — the operator's write-back surface.
//
// Threat-model notes:
//   - Replay: ConsumeApprove returns a NEW annotation map with the
//     approve-<level> key removed; caller patches once. Re-triggering the gate
//     requires a fresh annotation write.
//   - Rejection: tideproject.k8s/reject carries a human-readable reason as
//     its VALUE; an empty value is NOT treated as rejection so a clear via an
//     empty annotate does not accidentally halt the object.
const (
	// AnnotationApprovePrefix — caller appends the level suffix (today only
	// "system", for SystemExperiment promotion). Value MUST be the literal
	// string "true" for approval to count (strict).
	AnnotationApprovePrefix = "tideproject.k8s/approve-"

	// AnnotationReject — `tide reject` writes this annotation with a
	// human-readable reason as the VALUE. The reconciler halts and leaves
	// resources in place for inspection. `tide resume` clears it.
	AnnotationReject = "tideproject.k8s/reject"
)

// CheckApprove returns true iff obj.GetAnnotations()[approve-<level>] equals
// the literal string "true" (strict). Any other value (including "TRUE",
// "false", or empty) returns false.
//
// It matches only the EXACT level key: approve-<a> never approves <b>.
func CheckApprove(obj client.Object, level string) bool {
	if obj == nil {
		return false
	}
	v, ok := obj.GetAnnotations()[AnnotationApprovePrefix+level]
	return ok && v == "true"
}

// CheckRejected returns true iff obj carries the tideproject.k8s/reject
// annotation with a NON-EMPTY value. An empty value is treated as
// no-rejection so a clear-via-empty kubectl annotate does not accidentally
// halt the run.
func CheckRejected(obj client.Object) bool {
	if obj == nil {
		return false
	}
	v, ok := obj.GetAnnotations()[AnnotationReject]
	return ok && v != ""
}

// RejectedReason returns the reject annotation value (the operator-supplied
// reason). Returns the empty string when the annotation is missing or empty.
func RejectedReason(obj client.Object) string {
	if obj == nil {
		return ""
	}
	return obj.GetAnnotations()[AnnotationReject]
}

// ConsumeApprove returns a NEW map with the approve-<level> key removed and
// all other annotations preserved. Does NOT mutate the object's Annotations
// map — the caller is responsible for the Patch (mirrors
// budget.ConsumeBypass).
//
// Returns a non-nil empty map when the object has no annotations (avoids the
// caller having to nil-check before patching).
func ConsumeApprove(obj client.Object, level string) map[string]string {
	return consumeKey(obj, AnnotationApprovePrefix+level)
}

// ConsumeReject returns a NEW map with the reject annotation removed; same
// purity contract as ConsumeApprove. Used by the `tide resume` flow.
func ConsumeReject(obj client.Object) map[string]string {
	return consumeKey(obj, AnnotationReject)
}

// consumeKey is the shared implementation of the Consume* helpers. Returns a non-nil map with `key` removed.
func consumeKey(obj client.Object, key string) map[string]string {
	if obj == nil {
		return map[string]string{}
	}
	src := obj.GetAnnotations()
	out := make(map[string]string, len(src))
	for k, v := range src {
		if k != key {
			out[k] = v
		}
	}
	return out
}
