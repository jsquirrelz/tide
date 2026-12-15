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

import "sigs.k8s.io/controller-runtime/pkg/client"

// jobExecutionAuthority shares read-only credential and workspace provenance
// between Stage planner and Task executor admission. It grants no dispatch.
type jobExecutionAuthority struct {
	Reader     client.Reader
	SigningKey []byte
}

func (r *StageReconciler) jobAuthority() jobExecutionAuthority {
	return jobExecutionAuthority{Reader: r.APIReader, SigningKey: r.Deps.SigningKey}
}

func (r *TaskReconciler) jobAuthority() jobExecutionAuthority {
	return jobExecutionAuthority{Reader: r.Deps.CompletionReader, SigningKey: r.Deps.SigningKey}
}
