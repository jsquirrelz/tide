/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

// Package gates unit tests for policy.go: EvaluatePolicy + DefaultGates +
// PolicyAuto/PolicyApprove/PolicyPause constants. Pure-func tests modeled on
// internal/budget/cap_test.go (table-driven, no envtest, no fake client).
package gates

import (
	"testing"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// Test 7: exported PolicyAuto/Approve/Pause constants carry the expected
// string values (the CEL-validated enum on the CRD field).
func TestPolicyConstants(t *testing.T) {
	cases := []struct {
		got  tideprojectv1alpha3.GatePolicy
		want string
	}{
		{PolicyAuto, "auto"},
		{PolicyApprove, "approve"},
		{PolicyPause, "pause"},
	}
	for _, tc := range cases {
		if string(tc.got) != tc.want {
			t.Errorf("constant value = %q; want %q", string(tc.got), tc.want)
		}
	}
}
