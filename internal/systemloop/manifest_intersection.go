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

package systemloop

import (
	"path"
	"sort"
	"strings"
)

// protectedBase is the compiled-in protected-path prefix set shared by every
// SystemCandidate kind — the System-loop's own experiment machinery
// (internal/systemloop/), the offline eval harness (internal/eval/), the
// approval-gate machinery (internal/gates/), and the compiled-in evaluator
// prompt templates (internal/subagent/common/templates/). A candidate whose
// declared ChangedPaths touches any of these is attempting to change the
// judge alongside the thing being judged — this list is compiled-in (never
// candidate-supplied or cluster-mutable) so a candidate cannot edit its own
// protected list at runtime (T-55-04).
var protectedBase = []string{
	"internal/systemloop/",
	"internal/eval/",
	"internal/gates/",
	"internal/subagent/common/templates/",
}

// protectedTemplateExtra is appended for candidate kinds "template" and
// "prompt" — the committed evals baseline/integrity docs a template/prompt
// candidate could otherwise quietly loosen to guarantee its own approval.
const protectedTemplateExtra = "docs/templates/minimal-loop-project/evals/"

// ProtectedPaths returns the compiled-in protected-path prefix set for the
// given SystemCandidate kind ("template", "prompt", "runtime", "config").
// "template" and "prompt" additionally protect the committed evals
// README/baseline docs; every kind protects the shared
// experiment/harness/gate/prompt-template machinery.
func ProtectedPaths(kind string) []string {
	base := make([]string, len(protectedBase))
	copy(base, protectedBase)
	switch kind {
	case "template", "prompt":
		return append(base, protectedTemplateExtra)
	default:
		return base
	}
}

// ComputeManifestIntersection returns the sorted, de-duplicated subset of
// changedPaths that intersects protected — the SYS-03 structural anti-gaming
// check. Every changed path is normalized via path.Clean before matching, so
// an unclean candidate-declared path (e.g. "./internal/eval/foo.go") cannot
// dodge the check by formatting alone. Clean only reduces "./"-style noise,
// though: forms it cannot canonicalize to a repo-relative path — absolute
// paths ("/internal/eval/x.go") and paths escaping the repo root via ".."
// ("../tide/internal/eval/x.go") — would silently miss the relative-prefix
// match, so they FAIL CLOSED as intersection hits instead: ChangedPaths is
// candidate-authored (the exact adversary this check exists for), and a
// canonical candidate has no reason to declare either form.
//
// Matching semantics, per protected entry:
//   - Entries ending in "/" are directory prefixes. A changed path matches
//     when its Cleaned form equals the prefix with the trailing slash
//     removed, OR starts with that Cleaned prefix followed by "/" —
//     boundary-safe, so protected "internal/eval/" never matches
//     "internal/evalx/anything" (a lookalike sibling directory is not the
//     protected directory).
//   - Entries NOT ending in "/" match only by exact string equality after
//     Clean — the same "x.go" vs "x_test.go" discipline
//     internal/webhook/v1alpha3/file_touch_utils.go's
//     ComputeFileTouchMismatches already established in this codebase.
//
// This is a pure function over []string — no LLM/prompt/dispatch code. The
// result feeds a hard-block condition message, so it must stay deterministic
// (sorted, duplicate-free).
func ComputeManifestIntersection(changedPaths, protected []string) []string {
	seen := make(map[string]struct{})
	for _, raw := range changedPaths {
		cleaned := path.Clean(raw)
		// Fail closed on non-canonical forms BEFORE prefix matching — see
		// the doc comment above. This holds regardless of the protected
		// set's contents: a path that cannot be proven repo-relative cannot
		// be proven to avoid the protected set either.
		if path.IsAbs(cleaned) || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			seen[cleaned] = struct{}{}
			continue
		}
		for _, p := range protected {
			if matchesProtected(cleaned, p) {
				seen[cleaned] = struct{}{}
				break
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	result := make([]string, 0, len(seen))
	for p := range seen {
		result = append(result, p)
	}
	sort.Strings(result)
	return result
}

// matchesProtected reports whether cleanedChanged (already path.Clean-d)
// matches a single protected entry, per ComputeManifestIntersection's
// doc-commented boundary-safe semantics.
func matchesProtected(cleanedChanged, protectedEntry string) bool {
	if strings.HasSuffix(protectedEntry, "/") {
		prefix := path.Clean(protectedEntry) // strips the trailing slash
		return cleanedChanged == prefix || strings.HasPrefix(cleanedChanged, prefix+"/")
	}
	return cleanedChanged == path.Clean(protectedEntry)
}
