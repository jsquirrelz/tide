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

package stage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
)

// RescopeProposalRequest is the value of the Project rescope proposal
// annotation: one origin branch and the exact replacement commit it holds.
type RescopeProposalRequest struct {
	RemoteRef string `json:"remoteRef"`
	Commit    string `json:"commit"`
}

// Validate accepts only a full refs/heads/ name and an exact commit, so the
// fetch never resolves a tag, a pattern or an abbreviated hash.
func (r RescopeProposalRequest) Validate() error {
	ref := plumbing.ReferenceName(r.RemoteRef)
	if !ref.IsBranch() || ref.Validate() != nil || strings.ContainsAny(r.RemoteRef, "*:") || !validRootCommit(r.Commit) {
		return fmt.Errorf("rescope proposal requires a refs/heads/ reference and a full lowercase commit")
	}
	return nil
}

// ParseRescopeProposalRequest strictly decodes the annotation value.
func ParseRescopeProposalRequest(raw string) (RescopeProposalRequest, error) {
	var req RescopeProposalRequest
	decoder := json.NewDecoder(bytes.NewReader([]byte(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return req, fmt.Errorf("rescope proposal annotation: %w", err)
	}
	if decoder.More() {
		return req, fmt.Errorf("rescope proposal annotation has trailing content")
	}
	return req, req.Validate()
}
