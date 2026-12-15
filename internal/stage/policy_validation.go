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
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ValidatePolicy checks authored or resolved policy values without defaulting or
// changing inheritance. Capability availability is a separate runtime check.
func ValidatePolicy(policy *tidev1.StagePolicy) error {
	if policy == nil {
		return nil
	}
	if p := policy.Planning; p != nil {
		if err := policyEnum("planning.strategy", p.Strategy, "single", "generateAndFilter", "tournament"); err != nil {
			return err
		}
		if p.Candidates != nil && *p.Candidates < 2 {
			return fmt.Errorf("planning.candidates must be at least two")
		}
		if p.Prompt != nil && (!utf8.ValidString(*p.Prompt) || utf8.RuneCountInString(*p.Prompt) > 16384) {
			return fmt.Errorf("invalid planning.prompt")
		}
	}
	if p := policy.Approval; p != nil {
		if err := policyEnum("approval.mode", p.Mode, "automatic", "required"); err != nil {
			return err
		}
	}
	if p := policy.Verification; p != nil {
		if err := validateVerificationPolicy(p); err != nil {
			return err
		}
	}
	if p := policy.Integration; p != nil {
		if err := policyText("integration.gateCommand", p.GateCommand, 4096); err != nil {
			return err
		}
		if p.MaxInfrastructureAttempts != nil && (*p.MaxInfrastructureAttempts < 1 || *p.MaxInfrastructureAttempts > 3) {
			return fmt.Errorf("integration.maxInfrastructureAttempts must be one through three")
		}
	}
	if p := policy.Failure; p != nil {
		return policyEnum("failure.profile", p.Profile, "strict", "conservative")
	}
	return nil
}

func validateVerificationPolicy(p *tidev1.StageVerificationPolicy) error {
	if err := policyText("verification.gateCommand", p.GateCommand, 4096); err != nil {
		return err
	}
	if err := policyTexts("verification.commands", p.Commands, 16, 4096); err != nil {
		return err
	}
	if err := policyTexts("verification.requiredArtifacts", p.RequiredArtifacts, 32, 1024); err != nil {
		return err
	}
	if p.MaxRepairAttempts != nil && (*p.MaxRepairAttempts < 0 || *p.MaxRepairAttempts > 5) {
		return fmt.Errorf("verification.maxRepairAttempts must be zero through five")
	}
	if p.MaxDuration != nil && (p.MaxDuration.Duration <= 0 || p.MaxDuration.Duration > 24*time.Hour) {
		return fmt.Errorf("verification.maxDuration must be positive and at most 24 hours")
	}
	if p.BudgetCents != nil && *p.BudgetCents < 0 {
		return fmt.Errorf("verification.budgetCents must not be negative")
	}
	return policyEnum("verification.onExhaustion", p.OnExhaustion, "escalate", "requireApproval")
}

func policyEnum(field string, value *string, allowed ...string) error {
	if value != nil && !slices.Contains(allowed, *value) {
		return fmt.Errorf("invalid %s", field)
	}
	return nil
}
func policyText(field string, value *string, limit int) error {
	if value != nil && (!utf8.ValidString(*value) || utf8.RuneCountInString(*value) < 1 || utf8.RuneCountInString(*value) > limit) {
		return fmt.Errorf("invalid %s", field)
	}
	return nil
}
func policyTexts(field string, values *[]string, count, length int) error {
	if values == nil {
		return nil
	}
	if len(*values) > count {
		return fmt.Errorf("too many %s", field)
	}
	for _, value := range *values {
		if err := policyText(field, &value, length); err != nil {
			return err
		}
	}
	return nil
}

func validateProposalConcurrency(value *tidev1.StageConcurrency) error {
	if value == nil {
		return nil
	}
	for _, limit := range []*int32{value.Executor, value.Planner, value.Verifier} {
		if limit != nil && (*limit < 1 || *limit > 32) {
			return fmt.Errorf("stage concurrency must be one through 32")
		}
	}
	return nil
}
