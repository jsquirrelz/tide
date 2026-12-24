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

package stage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"unicode/utf8"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// ChildContent is the material content of one validated proposal, not a wire
// manifest or an admitted child. Spec excludes server identity, display-only
// title and runtime observations; the typed proposal decoder owns that boundary.
type ChildContent struct {
	ChildKey string `json:"childKey"`
	Spec     any    `json:"spec"`
}

// PlanContent contains precisely the revision's behavioral digest inputs.
// Resource identity is bound separately by Stage/Project UID and parent admission.
// It deliberately has no title, timestamps, counters, waves or provenance labels.
type PlanContent struct {
	Goal                  string                                  `json:"goal"`
	ContextRefs           []tidev1alpha3.StageArtifactRef         `json:"contextRefs"`
	ChildMode             string                                  `json:"childMode"`
	Children              []ChildContent                          `json:"children"`
	PlanningPrerequisites []tidev1alpha3.StagePrerequisite        `json:"planningPrerequisites"`
	ExecutionDependencies []tidev1alpha3.StagePrerequisite        `json:"executionDependencies"`
	Acceptance            []tidev1alpha3.StageAcceptanceCriterion `json:"acceptance"`
	NoWork                *tidev1alpha3.StageNoWork               `json:"noWork,omitempty"`
	Policy                *tidev1alpha3.StagePolicy               `json:"policy"`
}

// PlanDigest fingerprints validated content. It does not validate proposal schema,
// references, capabilities or admission. Dependency sets and child keys are sorted;
// other array order remains authored. Callers pass typed, normalized child specs.
func PlanDigest(content PlanContent) (string, error) {
	if content.Policy == nil {
		return "", errors.New("resolved policy is required")
	}
	content.ContextRefs = append([]tidev1alpha3.StageArtifactRef{}, content.ContextRefs...)
	content.Children = append([]ChildContent{}, content.Children...)
	if len(content.Children) > 16 {
		return "", errors.New("child count exceeds Stage ceiling")
	}
	sort.Slice(content.Children, func(i, j int) bool { return content.Children[i].ChildKey < content.Children[j].ChildKey })
	for i, child := range content.Children {
		if child.ChildKey == "" || utf8.RuneCountInString(child.ChildKey) > 64 || !utf8.ValidString(child.ChildKey) {
			return "", errors.New("invalid child key")
		}
		if i > 0 && content.Children[i-1].ChildKey == child.ChildKey {
			return "", errors.New("duplicate child key")
		}
	}
	children, err := canonicalJSON(content.Children)
	if err != nil {
		return "", err
	}
	if len(children) > 262144 {
		return "", errors.New("child content exceeds manifest ceiling")
	}
	content.PlanningPrerequisites, err = sortedPrerequisites(content.PlanningPrerequisites)
	if err != nil {
		return "", err
	}
	content.ExecutionDependencies, err = sortedPrerequisites(content.ExecutionDependencies)
	if err != nil {
		return "", err
	}
	return contentDigest(content)
}

// PolicyDigest excludes source labels: unchanged effective behavior has the same
// digest even when an equivalent value is inherited from a different scope.
func PolicyDigest(resolved ResolvedPolicy) (string, error) {
	if resolved.Policy == nil {
		return "", errors.New("resolved policy is required")
	}
	return contentDigest(resolved.Policy)
}

func sortedPrerequisites(input []tidev1alpha3.StagePrerequisite) ([]tidev1alpha3.StagePrerequisite, error) {
	if len(input) > 32 {
		return nil, errors.New("dependency count exceeds Stage ceiling")
	}
	out := append([]tidev1alpha3.StagePrerequisite{}, input...)
	keys := make(map[tidev1alpha3.StagePrerequisite]string, len(out))
	for _, ref := range out {
		if _, exists := keys[ref]; exists {
			return nil, errors.New("duplicate dependency")
		}
		raw, err := canonicalJSON(ref)
		if err != nil {
			return nil, err
		}
		keys[ref] = string(raw)
	}
	sort.Slice(out, func(i, j int) bool { return keys[out[i]] < keys[out[j]] })
	return out, nil
}

func contentDigest(value any) (string, error) {
	raw, err := canonicalJSON(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]), nil
}

// canonicalEncodings remembers canonical encodings by the digest of the bytes
// json.Marshal produced: canonicalization is a pure function of those bytes,
// and every admission guard re-encodes the same immutable inputs.
var canonicalEncodings = newCanonicalMemo(8 << 20)

func canonicalJSON(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256(raw)
	if canonical, ok := canonicalEncodings.get(key); ok {
		return canonical, nil
	}
	canonical, err := canonicalizeJSON(raw)
	if err != nil {
		return nil, err
	}
	canonicalEncodings.put(key, canonical)
	return canonical, nil
}

// Round-trip through maps sorts keys in nested structs too. UseNumber keeps int64
// values exact instead of converting budget/token values through float64.
func canonicalizeJSON(raw []byte) ([]byte, error) {
	if err := dispatch.RejectDuplicateJSONKeys(raw); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var object any
	if err := decoder.Decode(&object); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(object); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}
