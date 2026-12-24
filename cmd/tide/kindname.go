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

// kindname.go — the shared kind/name CLI addressing parser (D-09: every
// Oversight verb targets `<kind>/<name>`, no bare-name kind inference,
// ever). Verbs call ParseKindName with their own per-verb allow-list rather
// than re-deriving a second parser.
//
// WR-07: a loose character class let malformed names reach the apiserver as
// a confusing 422. The fix is two-step — an anchored regex first, then a
// local DNS-1123 validation pass — because the regex's permissive name
// segment alone still accepts strings the apiserver would reject (uppercase,
// leading/trailing hyphen, over-length).
package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// kindNameRE anchors the <kind>/<name> grammar to the addressable TIDE kinds,
// lowercase only — no case folding, because an unambiguous grammar has one
// spelling. The name segment's [^/]+ rejects a bare kind, a trailing slash,
// and an extra path segment (e.g. "task/a/b"); full name legality is a
// separate DNS-1123 pass below, which catches what this character class
// alone would still let through.
var kindNameRE = regexp.MustCompile(`^(stage|task)/[^/]+$`)

// allKinds is the full TIDE addressing vocabulary — the default allow-list
// (and the vocabulary named in error messages) when a caller passes none.
var allKinds = []string{"stage", "task"}

// KindName is a parsed <kind>/<name> CLI target.
type KindName struct {
	Kind string
	Name string
}

// ParseKindName parses arg as "<kind>/<name>" and validates both segments
// locally before any apiserver call sees them (WR-07). allowed, when
// non-empty, restricts which kinds this call site accepts. An empty allowed
// accepts every kind in allKinds and names them in rejection messages.
func ParseKindName(arg string, allowed ...string) (KindName, error) {
	vocabulary := allowed
	if len(vocabulary) == 0 {
		vocabulary = allKinds
	}

	if !kindNameRE.MatchString(arg) {
		return KindName{}, fmt.Errorf(
			"tide: %q is not a valid target — expected <kind>/<name>; allowed kinds: %s",
			arg, strings.Join(vocabulary, ", "),
		)
	}

	parts := strings.SplitN(arg, "/", 2)
	kind, name := parts[0], parts[1]

	// Second validation step: the regex's name segment accepts strings the
	// apiserver would still reject. Checking it here, before any Get/List,
	// keeps the failure a friendly local error instead of an apiserver 422.
	//
	// IN-07: DNS-1123 SUBDOMAIN, not label. K8s object names are subdomains
	// (dots allowed, 253-char bound); the label check rejected legal CR names
	// like "task/v1.2-cleanup" client-side even though the apiserver would
	// accept them, making a real object unaddressable by every verb sharing
	// this helper. Client-side validation must never be STRICTER than the
	// server it is anticipating.
	if errs := validation.IsDNS1123Subdomain(name); len(errs) > 0 {
		return KindName{}, fmt.Errorf(
			"tide: name %q is not a valid DNS-1123 subdomain: %s", name, strings.Join(errs, "; "),
		)
	}

	if !kindAllowed(vocabulary, kind) {
		return KindName{}, fmt.Errorf(
			"tide: kind %q is not valid here — allowed kinds: %s", kind, strings.Join(vocabulary, ", "),
		)
	}

	return KindName{Kind: kind, Name: name}, nil
}

func kindAllowed(vocabulary []string, kind string) bool {
	return slices.Contains(vocabulary, kind)
}

// GetNode fetches the typed object addressed by kn from namespace ns,
// converting a NotFound into a friendly message matching cancel.go's
// message voice rather than surfacing the raw apierror.
func GetNode(ctx context.Context, c client.Client, ns string, kn KindName) (client.Object, error) {
	var obj client.Object
	switch kn.Kind {
	case "stage":
		obj = &tidev1alpha3.Stage{}
	case "task":
		obj = &tidev1alpha3.Task{}
	default:
		// Unreachable via ParseKindName's own allow-list check, but guarded
		// so a hand-built KindName (e.g. from a future call site) fails
		// loudly instead of nil-dereferencing obj below.
		return nil, fmt.Errorf("tide: unknown kind %q", kn.Kind)
	}

	key := types.NamespacedName{Namespace: ns, Name: kn.Name}
	if err := c.Get(ctx, key, obj); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("tide: %s %q not found in namespace %q", kn.Kind, kn.Name, ns)
		}
		return nil, fmt.Errorf("get %s %s: %w", kn.Kind, kn.Name, err)
	}
	return obj, nil
}
