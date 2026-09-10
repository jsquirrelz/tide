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

package credproxy

import (
	"encoding/json"
	"net/http"
)

// openAIErrorBody is the minimal shape of an OpenAI error response body,
// exposing only the structured fields the quota-exhaustion classifier needs.
// Deliberately does NOT decode error.message — matching on message text is
// exactly the false-positive/false-negative hazard this classifier avoids
// (Pitfall 3: OpenAI's messages reword far more readily than its type/code
// enums).
type openAIErrorBody struct {
	Error struct {
		Type string `json:"type"`
		Code string `json:"code"`
	} `json:"error"`
}

// openAIQuotaExhaustionCodes is the documented set of OpenAI error.code
// values that indicate genuine billing/quota exhaustion, as opposed to
// routine rate-limiting (also surfaced as HTTP 429 — D-12). Sourced from
// documentation pending a first live incident, mirroring how the Anthropic
// "credit balance" matcher earned its string.
var openAIQuotaExhaustionCodes = map[string]bool{
	"credit_balance_exhausted":          true,
	"organization_spend_limit_exceeded": true,
	"project_spend_limit_exceeded":      true,
	"organization_usage_limit_exceeded": true,
}

// isOpenAIQuotaExhaustion returns true iff the OpenAI upstream response is a
// genuine billing/quota exhaustion, never a routine rate limit (D-12).
//
// OpenAI multiplexes rate-limiting AND quota exhaustion onto the SAME HTTP
// status code (429) — unlike Anthropic's distinguishable 400. Classification
// MUST use structured error.type/error.code fields, never free-text
// error.message substring matching. Any unrecognized shape (wrong status,
// unparseable body, unrecognized type/code) returns false — a false positive
// here halts the entire Project under D-11's project-wide BillingHalt
// (T-63-04-04 mitigate).
func isOpenAIQuotaExhaustion(statusCode int, body []byte) bool {
	if statusCode != http.StatusTooManyRequests {
		return false
	}
	var parsed openAIErrorBody
	if err := json.Unmarshal(body, &parsed); err != nil {
		return false
	}
	if parsed.Error.Type == "insufficient_quota" {
		return true
	}
	return openAIQuotaExhaustionCodes[parsed.Error.Code]
}
