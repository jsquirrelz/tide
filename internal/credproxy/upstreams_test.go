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

func TestParseUpstreamOverridesFailsClosed(t *testing.T) {
	for _, raw := range []string{
		`null`, `[]`, `{"/openai":`, `{"/openai":null}`, `{"/openai":""}`,
		`{"/unknown":"https://private.example"}`,
		`{"/openai":"https://one.example","/openai":"https://two.example"}`,
		`{"/openai":"https://private.example"} {}`,
		`{"/openai":"file:///private/secret"}`,
		`{"/openai":"https://user:secret@private.example"}`,
		`{"/openai":"https://private.example?key=secret"}`,
		`{"/openai":"https://private.example#secret"}`,
		`{"/openai":"https://private.example?"}`,
		`{"/openai":"https://private.example#"}`,
		`{"/openai":"https://private.example/api/../v1"}`,
		`{"/openai":"https://private.example/%2fapi"}`,
		`{"/openai":"https://private.example:invalid"}`,
		strings.Repeat(" ", 65537),
	} {
		t.Run(raw[:min(len(raw), 80)], func(t *testing.T) {
			_, err := ParseUpstreamOverrides(raw)
			if err == nil {
				t.Fatal("invalid configuration must fail, never use public defaults")
			}
			for _, sensitive := range []string{"private.example", "secret", "user:"} {
				if strings.Contains(err.Error(), sensitive) {
					t.Errorf("error exposes configuration: %s", err)
				}
			}
		})
	}
}

func TestParseUpstreamOverridesAcceptsExplicitOrigins(t *testing.T) {
	for _, raw := range []string{"", `{}`, `{"/openai":"https://openrouter.ai/api"}`, `{"/openai":"http://127.0.0.1:11434"}`, `{"/anthropic":"https://example.test/"}`} {
		if _, err := ParseUpstreamOverrides(raw); err != nil {
			t.Errorf("valid override rejected: %v", err)
		}
	}
}

func TestHandlerValidatesOverridesEvenWithoutRouteKey(t *testing.T) {
	for _, overrides := range []map[string]string{
		{"/openai": ""}, {"/typo": "https://example.test"}, {"/openai": "ftp://example.test"},
	} {
		p := &Proxy{ProviderKeys: map[string]string{"/anthropic": "test-only"}, UpstreamOverrides: overrides}
		if _, err := p.Handler(); err == nil {
			t.Fatal("invalid unkeyed override must fail construction")
		}
	}
}
