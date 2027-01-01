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
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func ParseEndpoint(raw string) (*dispatch.InferenceEndpoint, error) {
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 65536 {
		return nil, errors.New("endpoint profile exceeds limit")
	}
	if err := dispatch.RejectDuplicateJSONKeys([]byte(raw)); err != nil {
		return nil, err
	}
	var e dispatch.InferenceEndpoint
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&e); err != nil {
		return nil, errors.New("invalid endpoint profile")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("trailing endpoint profile data")
	}
	if err := e.Validate(); err != nil {
		return nil, err
	}
	if e.Digest == "" || e.WithDigest().Digest != e.Digest {
		return nil, errors.New("endpoint digest mismatch")
	}
	return &e, nil
}

// Named profiles permit only their protocol's inference resource and fixed
// model. Caller-supplied provider routing cannot change an OpenRouter pin.
func (p *Proxy) enforceEndpointRequest(w http.ResponseWriter, r *http.Request, path string) bool {
	e := p.Endpoint
	if e == nil {
		return true
	}
	expected := openAIChatPath
	prefix := "/openai"
	if e.Protocol == "anthropic" {
		expected = anthropicMessagesPath
		prefix = "/anthropic"
	}
	if r.Method != http.MethodPost || path != expected || r.URL.Path != prefix+expected || r.URL.RawPath != "" || r.URL.RawQuery != "" {
		http.Error(w, "forbidden: endpoint route not allowed", http.StatusForbidden)
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, endpointRequestLimit+1))
	if err != nil || len(raw) > endpointRequestLimit {
		http.Error(w, "inference request exceeds limit", http.StatusRequestEntityTooLarge)
		return false
	}
	if err := dispatch.RejectDuplicateJSONKeys(raw); err != nil {
		http.Error(w, "invalid inference request", 400)
		return false
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil || body == nil {
		http.Error(w, "invalid inference request", 400)
		return false
	}
	var model string
	if err := json.Unmarshal(body["model"], &model); err != nil || model != e.Model {
		http.Error(w, "forbidden: endpoint model mismatch", http.StatusForbidden)
		return false
	}
	// Replace provider routing with the trusted pin; refuse alternate models.
	// The trusted profile is the sole provider routing authority.
	for _, key := range []string{"models", "fallbacks", "route"} {
		if _, ok := body[key]; ok {
			http.Error(w, "forbidden: alternate models", http.StatusForbidden)
			return false
		}
	}
	if e.OpenRouterProvider != "" {
		routing, _ := json.Marshal(map[string]any{"order": []string{e.OpenRouterProvider}, "only": []string{e.OpenRouterProvider}, "allow_fallbacks": false, "require_parameters": true})
		body["provider"] = routing
	} else if _, ok := body["provider"]; ok {
		http.Error(w, "forbidden: provider routing", http.StatusForbidden)
		return false
	}
	raw, err = json.Marshal(body)
	if err != nil {
		http.Error(w, "invalid inference request", 400)
		return false
	}
	if p.PlannerRequestBytes > 0 && e.Protocol == dispatch.ProtocolOpenAIChat {
		raw, err = boundPlannerChat(raw, p.PlannerRequestBytes)
		if err != nil {
			http.Error(w, "planner request could not fit the configured window after omitting repository results", http.StatusRequestEntityTooLarge)
			return false
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	r.ContentLength = int64(len(raw))
	return true
}

func (p *Proxy) endpointUpstream(route providerRoute) (*url.URL, error) {
	if p.Endpoint != nil {
		if err := p.Endpoint.Validate(); err != nil {
			return nil, err
		}
		if p.Endpoint.Digest == "" || p.Endpoint.WithDigest().Digest != p.Endpoint.Digest {
			return nil, errors.New("endpoint digest mismatch")
		}
		base := p.Endpoint.BaseURL
		if p.Endpoint.Protocol == dispatch.ProtocolOpenAIChat {
			base = strings.TrimSuffix(base, "/v1")
		}
		return parseUpstreamURL(base)
	}
	base := route.Upstream
	if override := p.UpstreamOverrides[route.Prefix]; override != "" {
		base = override
	}
	return parseUpstreamURL(base)
}
