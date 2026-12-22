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
	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// Exported policy constants — these are the only three values the CEL enum
// validation on api/v1alpha3.GatePolicy permits. Threat T-04-G1 mitigation:
// the CEL constraint (`+kubebuilder:validation:Enum=auto;approve;pause`) at
// admission time forbids anything else, so EvaluatePolicy never sees a
// fourth value off the wire.
const (
	// PolicyAuto — advance through the boundary immediately. The default.
	PolicyAuto tideprojectv1alpha3.GatePolicy = "auto"

	// PolicyApprove — pause at the boundary; resume when the matching
	// tideproject.k8s/approve-<level> annotation arrives (D-G3).
	PolicyApprove tideprojectv1alpha3.GatePolicy = "approve"

	// PolicyPause — halt at the boundary; resume requires explicit `tide
	// resume` (D-G2). Stronger than approve: no annotation polling.
	PolicyPause tideprojectv1alpha3.GatePolicy = "pause"
)
