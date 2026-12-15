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
	"strings"
	"testing"
)

func TestCredentialBinding(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	providers := map[string]string{"/anthropic": "fixture-a", "/openai": "fixture-b"}
	binding, err := SignCredentialBinding(key, "stage", "attempt", providers, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"same", "reordered", "rotated provider", "rotated signing", "different attempt", "different owner", "added provider", "missing binding", "partial legacy", "legacy", "changed endpoint"} {
		t.Run(scenario, func(t *testing.T) {
			actual := map[string]string{"/openai": "fixture-b", "/anthropic": "fixture-a"}
			owner, attempt, expected := "stage", "attempt", binding
			actualKey := key
			endpoint := ""
			switch scenario {
			case "changed endpoint":
				endpoint = "changed"
			case "rotated provider":
				actual["/anthropic"] = "changed"
			case "rotated signing":
				actualKey = []byte(strings.Repeat("x", 32))
			case "different attempt":
				attempt = "another"
			case "different owner":
				owner = "another"
			case "added provider":
				actual["/other"] = "extra"
			case "missing binding":
				expected = ""
			case "partial legacy":
				attempt = ""
			case "legacy":
				attempt = ""
				expected = ""
			}
			err := VerifyCredentialBinding(actualKey, owner, attempt, expected, actual, endpoint)
			wantError := scenario != "same" && scenario != "reordered" && scenario != "legacy"
			if (err != nil) != wantError {
				t.Fatalf("binding validation error=%v", err)
			}
		})
	}
}
