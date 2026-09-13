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

package controller

import (
	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// projectIdentityMismatch reports whether a name-resolved Project contradicts
// the child's own LabelProjectUID identity anchor (260910-jvl open finding:
// historical Project attribution under mutable ancestor references). Names
// survive delete-and-recreate; UIDs never do. A resolver that trips this
// fence must treat the Project as UNRESOLVED — park/requeue through the
// existing orphan handling — never hand the imposter to gate policy, budget
// caps, memory scoping or the git push triggers. Children without the anchor
// (legacy objects, creation windows) keep the historical name-trusting
// behavior; the fence only ever refuses a CONTRADICTED identity.
func projectIdentityMismatch(child client.Object, p *tideprojectv1alpha3.Project) bool {
	if child == nil || p == nil {
		return false
	}
	anchor := child.GetLabels()[owner.LabelProjectUID]
	return anchor != "" && anchor != string(p.UID)
}
