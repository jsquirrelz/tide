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

// Test name map:
//   - TestCullMarker_JSONRoundTrip / TestRescopeMarker_JSONRoundTrip /
//     TestBudgetEnvelope_JSONRoundTrip — a fully-populated value marshals and
//     unmarshals back to an equal value (mirrors TestLoopPolicy_JSONRoundTrip).
//   - TestCullMarker_DeepCopy / TestRescopeMarker_DeepCopy /
//     TestBudgetEnvelope_DeepCopy — the generated DeepCopy produces an
//     independent value; mutating the copy does not affect the original.
//   - TestCullMarker_ZeroValueOmitted / TestRescopeMarker_ZeroValueOmitted /
//     TestBudgetEnvelope_ZeroValueOmitted — an unset (nil) marker embedded as
//     a pointer field marshals away entirely under omitempty.
package v1alpha3_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func fullyPopulatedCullMarker() tidev1alpha3.CullMarker {
	requestedAt := metav1.NewTime(time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC).Local())
	return tidev1alpha3.CullMarker{
		Reason:      "duplicate scope, superseded by rescope",
		RequestedAt: requestedAt,
	}
}

func fullyPopulatedRescopeMarker() tidev1alpha3.RescopeMarker {
	requestedAt := metav1.NewTime(time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC).Local())
	return tidev1alpha3.RescopeMarker{
		Revision:    3,
		Note:        "goal text edited in phase brief",
		RequestedAt: requestedAt,
	}
}

func fullyPopulatedBudgetEnvelope() tidev1alpha3.BudgetEnvelope {
	return tidev1alpha3.BudgetEnvelope{
		AllocatedCents: 25000,
	}
}

func TestCullMarker_JSONRoundTrip(t *testing.T) {
	want := fullyPopulatedCullMarker()

	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("json.Marshal(CullMarker): %v", err)
	}

	var got tidev1alpha3.CullMarker
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(CullMarker): %v", err)
	}

	if !reflect.DeepEqual(want, got) {
		t.Errorf("CullMarker round-trip mismatch:\n want: %+v\n got:  %+v", want, got)
	}
}

func TestRescopeMarker_JSONRoundTrip(t *testing.T) {
	want := fullyPopulatedRescopeMarker()

	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("json.Marshal(RescopeMarker): %v", err)
	}

	var got tidev1alpha3.RescopeMarker
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(RescopeMarker): %v", err)
	}

	if !reflect.DeepEqual(want, got) {
		t.Errorf("RescopeMarker round-trip mismatch:\n want: %+v\n got:  %+v", want, got)
	}
}

func TestBudgetEnvelope_JSONRoundTrip(t *testing.T) {
	want := fullyPopulatedBudgetEnvelope()

	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("json.Marshal(BudgetEnvelope): %v", err)
	}

	var got tidev1alpha3.BudgetEnvelope
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal(BudgetEnvelope): %v", err)
	}

	if !reflect.DeepEqual(want, got) {
		t.Errorf("BudgetEnvelope round-trip mismatch:\n want: %+v\n got:  %+v", want, got)
	}
}

func TestCullMarker_DeepCopy(t *testing.T) {
	original := fullyPopulatedCullMarker()
	copied := original.DeepCopy()

	if !reflect.DeepEqual(original, *copied) {
		t.Fatalf("CullMarker.DeepCopy() mismatch:\n want: %+v\n got:  %+v", original, *copied)
	}

	copied.Reason = "mutated on the copy"
	if original.Reason == copied.Reason {
		t.Errorf("mutating the DeepCopy affected the original: %+v", original)
	}
}

func TestRescopeMarker_DeepCopy(t *testing.T) {
	original := fullyPopulatedRescopeMarker()
	copied := original.DeepCopy()

	if !reflect.DeepEqual(original, *copied) {
		t.Fatalf("RescopeMarker.DeepCopy() mismatch:\n want: %+v\n got:  %+v", original, *copied)
	}

	copied.Revision = 99
	if original.Revision == copied.Revision {
		t.Errorf("mutating the DeepCopy affected the original: %+v", original)
	}
}

func TestBudgetEnvelope_DeepCopy(t *testing.T) {
	original := fullyPopulatedBudgetEnvelope()
	copied := original.DeepCopy()

	if !reflect.DeepEqual(original, *copied) {
		t.Fatalf("BudgetEnvelope.DeepCopy() mismatch:\n want: %+v\n got:  %+v", original, *copied)
	}

	copied.AllocatedCents = 1
	if original.AllocatedCents == copied.AllocatedCents {
		t.Errorf("mutating the DeepCopy affected the original: %+v", original)
	}
}

// oversightMarkerHolder is a synthetic, test-only struct mirroring how the
// level Specs (Task 2) embed these markers: pointer fields with omitempty —
// proving absence is representable without touching a real Kind.
type oversightMarkerHolder struct {
	Culled  *tidev1alpha3.CullMarker     `json:"culled,omitempty"`
	Rescope *tidev1alpha3.RescopeMarker  `json:"rescope,omitempty"`
	Budget  *tidev1alpha3.BudgetEnvelope `json:"budget,omitempty"`
}

func TestCullMarker_ZeroValueOmitted(t *testing.T) {
	holder := oversightMarkerHolder{}

	data, err := json.Marshal(holder)
	if err != nil {
		t.Fatalf("json.Marshal(oversightMarkerHolder): %v", err)
	}

	if string(data) != "{}" {
		t.Errorf("expected all-nil marker holder to marshal to {}, got: %s", data)
	}
}

func TestRescopeMarker_ZeroValueOmitted(t *testing.T) {
	holder := oversightMarkerHolder{}
	rescope := fullyPopulatedRescopeMarker()
	holder.Rescope = &rescope

	data, err := json.Marshal(holder)
	if err != nil {
		t.Fatalf("json.Marshal(oversightMarkerHolder): %v", err)
	}

	if !json.Valid(data) {
		t.Fatalf("marshalled JSON is invalid: %s", data)
	}

	var roundTripped oversightMarkerHolder
	if err := json.Unmarshal(data, &roundTripped); err != nil {
		t.Fatalf("json.Unmarshal(oversightMarkerHolder): %v", err)
	}
	if roundTripped.Culled != nil {
		t.Errorf("expected Culled to stay nil (absent, never a zero-value struct), got: %+v", roundTripped.Culled)
	}
	if roundTripped.Budget != nil {
		t.Errorf("expected Budget to stay nil (absent, never a zero-value struct), got: %+v", roundTripped.Budget)
	}
	if roundTripped.Rescope == nil || !reflect.DeepEqual(*roundTripped.Rescope, rescope) {
		t.Errorf("expected Rescope to round-trip populated, got: %+v", roundTripped.Rescope)
	}
}

func TestBudgetEnvelope_ZeroValueOmitted(t *testing.T) {
	holder := oversightMarkerHolder{}
	budget := fullyPopulatedBudgetEnvelope()
	holder.Budget = &budget

	data, err := json.Marshal(holder)
	if err != nil {
		t.Fatalf("json.Marshal(oversightMarkerHolder): %v", err)
	}

	var roundTripped oversightMarkerHolder
	if err := json.Unmarshal(data, &roundTripped); err != nil {
		t.Fatalf("json.Unmarshal(oversightMarkerHolder): %v", err)
	}
	if roundTripped.Culled != nil {
		t.Errorf("expected Culled to stay nil (absent), got: %+v", roundTripped.Culled)
	}
	if roundTripped.Rescope != nil {
		t.Errorf("expected Rescope to stay nil (absent), got: %+v", roundTripped.Rescope)
	}
	if roundTripped.Budget == nil || !reflect.DeepEqual(*roundTripped.Budget, budget) {
		t.Errorf("expected Budget to round-trip populated, got: %+v", roundTripped.Budget)
	}
}
