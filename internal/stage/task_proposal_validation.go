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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// These checks apply to the values that TaskSpec serializes. Optional scalar
// zero values use the existing API's omitempty/default behavior. Runtime rails,
// provider configuration and capability support must be checked separately.
func validateTaskProposalSettings(p *TaskProposal) error {
	if p.DraftSource != nil {
		if p.Tidepool != nil {
			return fmt.Errorf("a draft requires an individual Task")
		}
		if err := p.DraftSource.validate(); err != nil {
			return err
		}
	}
	if c := p.Caps; c != nil && (c.WallClockSeconds < 0 || c.Iterations < 0 || c.InputTokens < 0 || c.OutputTokens < 0) {
		return fmt.Errorf("task caps must not be negative")
	}
	{
		d := p.Dev
		if err := policyEnum("task.dev.testMode", &d.TestMode, "", "success", "fail-exit-1", "hang", "exceed-output-paths", "wait-for-signal"); err != nil {
			return err
		}
	}
	{
		v := p.Verification
		if err := policyEnum("task.verification.phase", &v.Phase, "", "Draft", "Locked", "Superseded"); err != nil {
			return err
		}
		if v.Version < 0 || v.MaxIterations < 0 {
			return fmt.Errorf("task verification version and iterations must not be negative")
		}
		if err := policyEnum("task.verification.onExhaustion", &v.OnExhaustion, "", "escalate", "requireApproval"); err != nil {
			return err
		}
	}
	if err := validateTaskProposalOverride(p.DispatchOverride); err != nil {
		return err
	}
	return validateTaskProposalTidepool(p.Tidepool)
}

func validateTaskProposalOverride(override *tidev1.DispatchOverride) error {
	if override == nil {
		return nil
	}
	return policyEnum("task.dispatchOverride.vendor", &override.Vendor, "", "anthropic", "openai", "amazon", "google", "xai")
}

func validateTaskProposalTidepool(pool *tidev1.TidepoolSpec) error {
	if pool == nil {
		return nil
	}
	if pool.N < 2 {
		return fmt.Errorf("task tidepool requires at least two siblings")
	}
	if len(pool.SiblingOverrides) > 0 && int64(len(pool.SiblingOverrides)) != int64(pool.N) {
		return fmt.Errorf("task tidepool overrides must match sibling count")
	}
	for n := range pool.SiblingOverrides {
		if err := validateTaskProposalOverride(&pool.SiblingOverrides[n]); err != nil {
			return err
		}
	}
	if reduce := pool.Reduce; reduce != nil {
		if err := policyEnum("task.tidepool.reduce.strategy", &reduce.Strategy, "quorum", "judge", "filter", "tournament"); err != nil {
			return err
		}
		if reduce.MinSuccess < 1 || reduce.MinSuccess > pool.N {
			return fmt.Errorf("task tidepool reduce threshold must be one through sibling count")
		}
	}
	return nil
}
