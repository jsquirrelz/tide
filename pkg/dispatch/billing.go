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

package dispatch

import "strings"

// BillingHaltHeader marks an upstream response that credproxy's route
// classifier judged to be provider credit or quota exhaustion. The classifier
// is the only reader of provider-specific error shapes; the worker and the
// controller see this header and the reason prefix below, never a provider
// message.
const BillingHaltHeader = "X-Tide-Billing-Halt"

// BillingHaltReasonPrefix starts EnvelopeOut.Reason when the worker's model
// call failed on a response carrying BillingHaltHeader. The worker emits it
// (verifier/__main__.py); billing_halt_golden.json pins both sides.
const BillingHaltReasonPrefix = "billing-halt:"

// ProviderFailureReasonPrefix starts EnvelopeOut.Reason when the worker's model
// call ended on a connection failure or a response that only the provider can
// clear (rate limit or server error). The same golden pins both sides.
const ProviderFailureReasonPrefix = "provider-failure:"

// IsProviderFailure reports whether a failed dispatch output carries a worker
// marker that places the failure at the provider, not at the dispatched work.
func IsProviderFailure(out EnvelopeOut) bool {
	return IsBillingExhaustion(out) || out.ExitCode != 0 && strings.HasPrefix(out.Reason, ProviderFailureReasonPrefix)
}

// IsBillingExhaustion reports whether a failed dispatch output carries the
// worker's billing marker. Free text is never read: a provider message that
// merely mentions credit cannot halt a Project, and a successful output never
// does.
func IsBillingExhaustion(out EnvelopeOut) bool {
	return out.ExitCode != 0 && strings.HasPrefix(out.Reason, BillingHaltReasonPrefix)
}
