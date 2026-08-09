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
	"net/http"
	"testing"
)

// TestIsOpenAIQuotaExhaustion_Classifies429Bodies is the table-driven
// coverage for D-12: quota exhaustion vs the routine 429 rate-limit, each
// documented quota error.code, and the fail-closed shapes (wrong status,
// unparseable body, empty body).
func TestIsOpenAIQuotaExhaustion_Classifies429Bodies(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		want       bool
	}{
		{
			name:       "429 insufficient_quota type",
			statusCode: http.StatusTooManyRequests,
			body:       `{"error":{"type":"insufficient_quota","code":"insufficient_quota","message":"You exceeded your current quota"}}`,
			want:       true,
		},
		{
			name:       "429 rate_limit_exceeded must NOT classify as billing",
			statusCode: http.StatusTooManyRequests,
			body:       `{"error":{"type":"rate_limit_exceeded","code":"rate_limit_exceeded","message":"Rate limit reached"}}`,
			want:       false,
		},
		{
			name:       "429 credit_balance_exhausted code",
			statusCode: http.StatusTooManyRequests,
			body:       `{"error":{"type":"requests","code":"credit_balance_exhausted"}}`,
			want:       true,
		},
		{
			name:       "429 organization_spend_limit_exceeded code",
			statusCode: http.StatusTooManyRequests,
			body:       `{"error":{"type":"requests","code":"organization_spend_limit_exceeded"}}`,
			want:       true,
		},
		{
			name:       "429 project_spend_limit_exceeded code",
			statusCode: http.StatusTooManyRequests,
			body:       `{"error":{"type":"requests","code":"project_spend_limit_exceeded"}}`,
			want:       true,
		},
		{
			name:       "429 organization_usage_limit_exceeded code",
			statusCode: http.StatusTooManyRequests,
			body:       `{"error":{"type":"requests","code":"organization_usage_limit_exceeded"}}`,
			want:       true,
		},
		{
			name:       "429 unparseable body",
			statusCode: http.StatusTooManyRequests,
			body:       `not json`,
			want:       false,
		},
		{
			name:       "400 insufficient_quota is wrong status, not billing",
			statusCode: http.StatusBadRequest,
			body:       `{"error":{"type":"insufficient_quota"}}`,
			want:       false,
		},
		{
			name:       "empty body",
			statusCode: http.StatusTooManyRequests,
			body:       ``,
			want:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isOpenAIQuotaExhaustion(tt.statusCode, []byte(tt.body))
			if got != tt.want {
				t.Errorf("isOpenAIQuotaExhaustion(%d, %q) = %v, want %v", tt.statusCode, tt.body, got, tt.want)
			}
		})
	}
}
