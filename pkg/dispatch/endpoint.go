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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const fixedUsageMode = "fixed"

// InferenceEndpoint is an operator-owned, immutable dispatch profile. API
// compatibility is independent of service identity and pricing.
type InferenceEndpoint struct {
	Name                  string         `json:"name"`
	Namespaces            []string       `json:"namespaces"`
	Protocol              string         `json:"protocol"`
	BaseURL               string         `json:"baseURL"`
	Model                 string         `json:"model"`
	Revision              string         `json:"revision"`
	SecretName            string         `json:"secretName"`
	SecretKey             string         `json:"secretKey"`
	CASecretName          string         `json:"caSecretName,omitempty"`
	MaxConcurrent         int            `json:"maxConcurrent"`
	ReserveCents          int64          `json:"reserveCents"`
	UsageMode             string         `json:"usageMode"`
	InputCentsPerMillion  *int64         `json:"inputCentsPerMillion,omitempty"`
	OutputCentsPerMillion *int64         `json:"outputCentsPerMillion,omitempty"`
	OpenRouterProvider    string         `json:"openRouterProvider,omitempty"`
	CapacityGroup         CapacityGroup  `json:"capacityGroup,omitempty"`
	RequestTimeoutSeconds RequestTimeout `json:"requestTimeoutSeconds,omitempty"`
	Digest                string         `json:"digest,omitempty"`
}

// CapacityGroup names an installation-wide, exclusive model Job slot. Only
// omission opts out. An explicit null or empty string must not disable the cap.
type CapacityGroup string

func (g *CapacityGroup) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err != nil || !endpointName.MatchString(name) {
		return errors.New("invalid inference endpoint capacity group")
	}
	*g = CapacityGroup(name)
	return nil
}

// MaxRequestsPerJob bounds the requests that one Job may have open, whatever its
// profile allows. The worker's MAX_COMPARISONS_AT_ONCE is the same number.
const MaxRequestsPerJob = 8

// RequestsPerJob is how many requests one Job may have open at this endpoint.
func (e InferenceEndpoint) RequestsPerJob() int {
	return max(1, min(e.MaxConcurrent, MaxRequestsPerJob))
}

// RequestTimeout is how many seconds the worker waits for a server that sends
// nothing. Only omission keeps the worker's default. An explicit zero or null
// must not remove the limit.
type RequestTimeout int32

const maxRequestTimeout RequestTimeout = 86400

func (t *RequestTimeout) UnmarshalJSON(data []byte) error {
	var seconds int32
	if err := json.Unmarshal(data, &seconds); err != nil || seconds < 1 {
		return errors.New("invalid inference request timeout")
	}
	*t = RequestTimeout(seconds)
	return nil
}

var endpointName = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)
var secretKeyName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,253}$`)

func (e InferenceEndpoint) Vendor() string {
	if e.Protocol == "anthropic" {
		return "anthropic"
	}
	return "openai"
}

// Validate reports static errors: private URLs and credential references never
// enter status or logs through a parser error.
const ProtocolOpenAIChat = "openai-chat"

func (e InferenceEndpoint) Validate() error {
	for _, validate := range []func() error{
		e.validateIdentity, e.validateDestination, e.validateUsage, e.validateTimeout,
	} {
		if err := validate(); err != nil {
			return err
		}
	}
	return nil
}

func (e InferenceEndpoint) validateIdentity() error {
	bad := errors.New("invalid inference endpoint identity or capacity")
	if !endpointName.MatchString(e.Name) || len(e.Namespaces) == 0 || len(e.Namespaces) > 64 ||
		(e.CapacityGroup != "" && !endpointName.MatchString(string(e.CapacityGroup))) ||
		!endpointName.MatchString(e.SecretName) || !secretKeyName.MatchString(e.SecretKey) ||
		(e.CASecretName != "" && !endpointName.MatchString(e.CASecretName)) ||
		(e.Protocol != "anthropic" && e.Protocol != ProtocolOpenAIChat) ||
		strings.TrimSpace(e.Model) != e.Model || e.Model == "" || len(e.Model) > 256 ||
		strings.TrimSpace(e.Revision) != e.Revision || e.Revision == "" || len(e.Revision) > 256 ||
		e.MaxConcurrent < 1 || e.MaxConcurrent > 1024 || e.ReserveCents < 1 || e.ReserveCents > 100000000 {
		return bad
	}
	seen := map[string]bool{}
	for _, ns := range e.Namespaces {
		if !endpointName.MatchString(ns) || seen[ns] {
			return bad
		}
		seen[ns] = true
	}
	return nil
}

func (e InferenceEndpoint) validateDestination() error {
	bad := errors.New("invalid inference endpoint destination")
	u, err := url.Parse(e.BaseURL)
	if err != nil || u == nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(e.BaseURL, "#") ||
		u.RawPath != "" || u.Opaque != "" || strings.Contains(u.Path, "//") || strings.HasSuffix(e.BaseURL, "/") {
		return bad
	}
	if len(e.BaseURL) > 2048 || u.Host != strings.ToLower(u.Host) {
		return bad
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part == "." || part == ".." {
			return bad
		}
	}
	if e.Protocol == ProtocolOpenAIChat && !strings.HasSuffix(u.Path, "/v1") {
		return errors.New("OpenAI chat endpoint baseURL must end in /v1")
	}
	return e.validateRouter(u.Hostname())
}

func (e InferenceEndpoint) validateRouter(host string) error {
	if host == "openrouter.ai" && (e.Protocol != ProtocolOpenAIChat || e.OpenRouterProvider == "") {
		return errors.New("OpenRouter requires an explicit provider")
	}
	if e.OpenRouterProvider != "" && (host != "openrouter.ai" || len(e.OpenRouterProvider) > 128 ||
		strings.ContainsAny(e.OpenRouterProvider, " \t\r\n") || strings.Contains(e.OpenRouterProvider, "REPLACE")) {
		return errors.New("invalid inference endpoint provider routing")
	}
	return nil
}

func (e InferenceEndpoint) validateUsage() error {
	bad := errors.New("invalid inference endpoint usage policy")
	if e.UsageMode != "unknown" && e.UsageMode != fixedUsageMode {
		return bad
	}
	if e.UsageMode == fixedUsageMode {
		if e.InputCentsPerMillion == nil || e.OutputCentsPerMillion == nil {
			return bad
		}
		if *e.InputCentsPerMillion < 0 || *e.OutputCentsPerMillion < 0 ||
			*e.InputCentsPerMillion > 100000000 || *e.OutputCentsPerMillion > 100000000 {
			return bad
		}
	} else if e.InputCentsPerMillion != nil || e.OutputCentsPerMillion != nil {
		return bad
	}
	return nil
}

func (e InferenceEndpoint) validateTimeout() error {
	if e.RequestTimeoutSeconds < 0 || e.RequestTimeoutSeconds > maxRequestTimeout {
		return errors.New("invalid inference request timeout")
	}
	return nil
}

func (e InferenceEndpoint) WithDigest() InferenceEndpoint {
	e.Digest = ""
	data, _ := json.Marshal(e)
	sum := sha256.Sum256(data)
	e.Digest = hex.EncodeToString(sum[:])
	return e
}

func (e InferenceEndpoint) ValidateResolved(namespace string) error {
	if err := e.Validate(); err != nil {
		return err
	}
	if e.Digest == "" || e.WithDigest().Digest != e.Digest {
		return errors.New("inference endpoint digest mismatch")
	}
	if slices.Contains(e.Namespaces, namespace) {
		return nil
	}
	return errors.New("inference endpoint is not granted to this namespace")
}

// ParseInferenceEndpoints accepts an operator registry, never a Project's URL.
// Lists make duplicate profile names explicit; unknown JSON fields fail closed.
func ParseInferenceEndpoints(raw string) (map[string]InferenceEndpoint, error) {
	result := map[string]InferenceEndpoint{}
	if raw == "" {
		return result, nil
	}
	if len(raw) > 65536 {
		return nil, errors.New("inference registry exceeds size limit")
	}
	if err := RejectDuplicateJSONKeys([]byte(raw)); err != nil {
		return nil, err
	}
	var profiles []InferenceEndpoint
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&profiles); err != nil || profiles == nil {
		return nil, errors.New("invalid inference registry JSON")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("trailing inference registry data")
	}
	for _, e := range profiles {
		if err := e.Validate(); err != nil {
			return nil, err
		}
		if _, ok := result[e.Name]; ok || e.Digest != "" {
			return nil, errors.New("duplicate or pre-digested inference profile")
		}
		result[e.Name] = e.WithDigest()
	}
	return result, nil
}

func (p ProviderSpec) ValidateEndpoint(namespace string) error {
	if p.EndpointRef == "" && p.Endpoint == nil {
		return nil
	}
	if p.Endpoint == nil || p.EndpointRef != p.Endpoint.Name {
		return errors.New("unknown inference endpoint reference")
	}
	if err := p.Endpoint.ValidateResolved(namespace); err != nil {
		return err
	}
	if p.Model != p.Endpoint.Model || p.Vendor != p.Endpoint.Vendor() {
		return errors.New("model or vendor override conflicts with inference endpoint")
	}
	return nil
}

// FixedZeroRate reports whether a validated pin prices every token at zero.
// An absent rate or an unknown usage mode is never a free endpoint.
func (e *InferenceEndpoint) FixedZeroRate() bool {
	return e != nil && e.UsageMode == fixedUsageMode && e.InputCentsPerMillion != nil && *e.InputCentsPerMillion == 0 &&
		e.OutputCentsPerMillion != nil && *e.OutputCentsPerMillion == 0
}
