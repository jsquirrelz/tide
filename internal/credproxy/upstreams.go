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
	"errors"
	"io"
	"net/url"
	"strings"
)

// ParseUpstreamOverrides accepts an explicit route-to-origin map for test and
// operator-managed endpoints. A malformed map never falls back to public APIs.
// Errors deliberately omit configuration values, which may be private.
func ParseUpstreamOverrides(raw string) (map[string]string, error) {
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 65536 {
		return nil, errors.New("upstream overrides exceed configuration size limit")
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, errors.New("upstream overrides must be a JSON object")
	}
	overrides := make(map[string]string)
	for decoder.More() {
		token, err = decoder.Token()
		if err != nil {
			return nil, errors.New("invalid upstream override entry")
		}
		prefix, ok := token.(string)
		if !ok {
			return nil, errors.New("invalid upstream route name")
		}
		if _, exists := overrides[prefix]; exists {
			return nil, errors.New("duplicate upstream route name")
		}
		var value string
		if err := decoder.Decode(&value); err != nil {
			return nil, errors.New("upstream override must be a URL string")
		}
		overrides[prefix] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, errors.New("unterminated upstream overrides")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("unexpected data after upstream overrides")
	}
	if err := validateUpstreamOverrides(overrides); err != nil {
		return nil, err
	}
	return overrides, nil
}

func validateUpstreamOverrides(overrides map[string]string) error {
	for prefix, value := range overrides {
		known := false
		for _, route := range providerRoutes {
			if prefix == route.Prefix {
				known = true
				break
			}
		}
		if !known {
			return errors.New("unrecognized upstream route name")
		}
		if _, err := parseUpstreamURL(value); err != nil {
			return err
		}
	}
	return nil
}

func parseUpstreamURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(value, "#") || u.Opaque != "" {
		return nil, errors.New("upstream must be an HTTP(S) URL with a host and no credentials, query, or fragment")
	}
	// Prefixes such as /api are supported; encoded paths or dot segments are
	// ambiguous when joined with the provider's allowlisted resource path.
	if u.RawPath != "" || strings.Contains(u.Path, "//") {
		return nil, errors.New("upstream path must be canonical")
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if segment == "." || segment == ".." {
			return nil, errors.New("upstream path must be canonical")
		}
	}
	return u, nil
}
