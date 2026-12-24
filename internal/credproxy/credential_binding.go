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
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// SignCredentialBinding binds the effective credential authority to one attempt.
// The returned HMAC exposes no credential values and cannot be used as a bearer
// token. Keys must be the same route-prefix map the proxy will actually use.
func SignCredentialBinding(key []byte, owner, attempt string, providers map[string]string, endpoint string) (string, error) {
	if len(key) < 32 || owner == "" || len(owner) > 128 || attempt == "" || len(attempt) > 253 || len(providers) == 0 || len(providers) > 32 || len(endpoint) > 262144 {
		return "", errors.New("invalid credential binding authority")
	}
	for route, value := range providers {
		if route == "" || len(route) > 64 || value == "" || len(value) > 8192 {
			return "", errors.New("invalid credential binding provider")
		}
	}
	raw, err := json.Marshal(struct {
		Domain, Owner, Attempt, Endpoint string
		Providers                        map[string]string
	}{"tide-stage-credential-binding-v1", owner, attempt, endpoint, providers})
	if err != nil {
		return "", errors.New("invalid credential binding payload")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	return "v1:" + hex.EncodeToString(mac.Sum(nil)), nil
}

// VerifyCredentialBinding is required for Stage attempts before proxy startup.
// Both empty markers retain legacy startup behavior; a partial marker fails.
func VerifyCredentialBinding(key []byte, owner, attempt, binding string, providers map[string]string, endpoint string) error {
	if attempt == "" && binding == "" {
		return nil
	}
	expected, err := SignCredentialBinding(key, owner, attempt, providers, endpoint)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(expected), []byte(binding)) {
		return errors.New("loaded credentials do not match the Stage attempt")
	}
	return nil
}
