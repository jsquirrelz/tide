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

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func endpointFixture() InferenceEndpoint {
	input, output := int64(20), int64(40)
	return InferenceEndpoint{Name: "fixture", Namespaces: []string{"test"}, Protocol: "openai-chat", BaseURL: "https://inference.example.invalid/api/v1", Model: "fixture-coder", Revision: "weights-r1", SecretName: "inference-key", SecretKey: "api-key", MaxConcurrent: 2, ReserveCents: 10, UsageMode: "fixed", InputCentsPerMillion: &input, OutputCentsPerMillion: &output}
}

func TestSharedServerRegistry(t *testing.T) {
	raw, err := os.ReadFile("../../examples/inference/shared-server-endpoints.json")
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := ParseInferenceEndpoints(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	q, c := profiles["planning-model"], profiles["coding-model"]
	if len(profiles) != 2 || q.BaseURL != c.BaseURL || q.Model == c.Model || q.Revision == c.Revision ||
		q.SecretName == c.SecretName || q.Digest == c.Digest {
		t.Fatal("same gateway must preserve distinct routes")
	}
	moved, err := ParseInferenceEndpoints(strings.ReplaceAll(string(raw), `"shared-server"`, `"other"`))
	if err != nil || moved[q.Name].Digest == q.Digest {
		t.Fatal("capacity membership must be pinned by the profile digest")
	}
	for _, bad := range []string{`"Bad Group"`, `""`, `null`, `"shared-"`} {
		if _, err := ParseInferenceEndpoints(strings.ReplaceAll(string(raw), `"shared-server"`, bad)); err == nil {
			t.Errorf("accepted invalid capacity group %s", bad)
		}
	}
}

func TestRequestTimeoutIsConfiguredByProfile(t *testing.T) {
	read := func(seconds string) (InferenceEndpoint, error) {
		data, err := json.Marshal(endpointFixture())
		if err != nil {
			t.Fatal(err)
		}
		raw := "[" + strings.TrimSuffix(string(data), "}") + seconds + "}]"
		profiles, err := ParseInferenceEndpoints(raw)
		return profiles["fixture"], err
	}
	unset, err := read("")
	if err != nil || unset.Digest != endpointFixture().WithDigest().Digest || unset.RequestTimeoutSeconds != 0 {
		t.Fatal("a profile without a timeout must keep its digest", err)
	}
	for _, seconds := range []int{1, 2400, 86400} {
		e, err := read(fmt.Sprintf(`,"requestTimeoutSeconds":%d`, seconds))
		if err != nil || int(e.RequestTimeoutSeconds) != seconds || e.Digest == unset.Digest {
			t.Errorf("timeout of %d seconds was lost or not pinned: %v", seconds, err)
		}
	}
	for _, bad := range []string{"0", "-1", "86401", "null", "1.5", `"60"`} {
		if _, err := read(`,"requestTimeoutSeconds":` + bad); err == nil {
			t.Errorf("accepted request timeout %s", bad)
		}
	}
	for _, seconds := range []RequestTimeout{-1, 86401} {
		e := endpointFixture()
		e.RequestTimeoutSeconds = seconds
		if e.Validate() == nil {
			t.Errorf("a profile built in code accepted %d seconds", seconds)
		}
	}
}

// Squid ends a silent tunnel after 15 minutes unless told otherwise.
func TestEgressProxyAllowsTheLongestRequest(t *testing.T) {
	conf, err := os.ReadFile("../../images/tide-egress-proxy/squid.conf.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(conf), fmt.Sprintf("\nread_timeout %d seconds\n", maxRequestTimeout)) {
		t.Fatal("the egress proxy can end a request before its profile's timeout")
	}
}

func TestInferenceEndpointWire(t *testing.T) {
	grouped, timed := endpointFixture(), endpointFixture()
	grouped.CapacityGroup = "shared"
	timed.RequestTimeoutSeconds = 2400
	for file, e := range map[string]InferenceEndpoint{
		"inference_endpoint_golden.json":         endpointFixture(),
		"inference_endpoint_grouped_golden.json": grouped,
		"inference_endpoint_timed_golden.json":   timed,
	} {
		t.Run(file, func(t *testing.T) { checkEndpointWire(t, file, e.WithDigest()) })
	}
}

// The worker recomputes this digest, so each optional field needs its own
// Go-emitted fixture.
func checkEndpointWire(t *testing.T, file string, e InferenceEndpoint) {
	t.Helper()
	in := ProviderSpec{Vendor: e.Vendor(), Model: e.Model, EndpointRef: e.Name, Endpoint: &e}
	data, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	path := filepath.Join("testdata", file)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(want) {
		t.Fatal("endpoint wire drift; regenerate Go golden deliberately")
	}
	if err := in.ValidateEndpoint("test"); err != nil {
		t.Fatal(err)
	}
	if err := in.ValidateEndpoint("other"); err == nil {
		t.Fatal("cross-namespace profile allowed")
	}
	in.Model = "other"
	if err := in.ValidateEndpoint("test"); err == nil {
		t.Fatal("model drift allowed")
	}
}

func TestInferenceRegistryRejectsInvalidProfiles(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*InferenceEndpoint)
	}{
		{"invalid alias", func(e *InferenceEndpoint) { e.Name = "invalid-" }},
		{"invalid namespace", func(e *InferenceEndpoint) { e.Namespaces = []string{"invalid-"} }},
		{"invalid secret", func(e *InferenceEndpoint) { e.SecretName = "invalid-" }},
		{"http", func(e *InferenceEndpoint) { e.BaseURL = "http://private.invalid/v1" }},
		{"query", func(e *InferenceEndpoint) { e.BaseURL += "?secret=value" }},
		{"fragment", func(e *InferenceEndpoint) { e.BaseURL += "#" }},
		{"path", func(e *InferenceEndpoint) { e.BaseURL = "https://inference.invalid/a/../v1" }},
		{"encoded", func(e *InferenceEndpoint) { e.BaseURL = "https://inference.invalid/%76%31" }},
		{"credentials", func(e *InferenceEndpoint) { e.SecretKey = "" }},
		{"capacity", func(e *InferenceEndpoint) { e.MaxConcurrent = 0 }},
		{"revision", func(e *InferenceEndpoint) { e.Revision = "" }},
		{"unknown priced", func(e *InferenceEndpoint) { e.UsageMode = "unknown" }},
		{"router unpinned", func(e *InferenceEndpoint) { e.BaseURL = "https://openrouter.ai/api/v1" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := endpointFixture()
			tc.edit(&e)
			data, _ := json.Marshal([]InferenceEndpoint{e})
			if _, err := ParseInferenceEndpoints(string(data)); err == nil {
				t.Fatal("invalid profile accepted")
			}
		})
	}
	e := endpointFixture()
	data, _ := json.Marshal([]InferenceEndpoint{e, e})
	if _, err := ParseInferenceEndpoints(string(data)); err == nil {
		t.Fatal("duplicate accepted")
	}
	data, _ = json.Marshal([]InferenceEndpoint{e})
	for _, raw := range []string{string(data) + "{}", strings.Replace(string(data), `"name":`, `"unknown":1,"name":`, 1), "null", strings.Replace(string(data), `"name":`, `"name":"duplicate","name":`, 1)} {
		if _, err := ParseInferenceEndpoints(raw); err == nil {
			t.Fatal("invalid registry accepted")
		}
	}
}
