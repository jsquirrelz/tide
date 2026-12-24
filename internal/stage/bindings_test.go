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
	"strings"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func boundStage() (*tidev1alpha3.Stage, string) {
	now := metav1.Now()
	digest := strings.Repeat("a", 64)
	policy := strings.Repeat("b", 64)
	artifact := tidev1alpha3.StageArtifactRef{Path: "plan.md", Commit: strings.Repeat("c", 40), SHA256: strings.Repeat("d", 64), SourceUID: "stage-uid"}
	manifest := artifact
	manifest.Path = "children.json"
	manifest.SHA256 = strings.Repeat("e", 64)
	key := tidev1alpha3.StageRevisionKey{Revision: 1, PlanDigest: digest}
	stage := &tidev1alpha3.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "ns", UID: "stage-uid"}, Spec: tidev1alpha3.StageSpec{ProjectRef: tidev1alpha3.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"}, Plan: &tidev1alpha3.StagePlanBinding{Revision: 1, Digest: digest, Artifact: artifact, ChildrenManifest: manifest, ChildMode: "tasks"}}, Status: tidev1alpha3.StageStatus{
		Approval:         &tidev1alpha3.StageApprovalRecord{ProjectUID: "project-uid", StageUID: "stage-uid", Key: key, ArtifactHash: artifact.SHA256, EffectivePolicyDigest: policy, ApprovedAt: now, Actor: "operator"},
		AdmittedRevision: &tidev1alpha3.StageAdmissionRecord{Key: key, Artifact: artifact, Manifest: manifest, ManifestDigest: manifest.SHA256, EffectivePolicyDigest: policy, ChildMode: "tasks", Seal: strings.Repeat("f", 64), AdmittedAt: &now},
	}}
	return stage, policy
}

func TestApprovalBindingRejectsStaleIdentityAndContent(t *testing.T) {
	t.Parallel()
	changes := map[string]func(*tidev1alpha3.Stage){
		"Project UID":       func(s *tidev1alpha3.Stage) { s.Spec.ProjectRef.UID = "new-project" },
		"Stage UID":         func(s *tidev1alpha3.Stage) { s.UID = "new-stage" },
		"revision":          func(s *tidev1alpha3.Stage) { s.Spec.Plan.Revision++ },
		"digest":            func(s *tidev1alpha3.Stage) { s.Spec.Plan.Digest = strings.Repeat("f", 64) },
		"reviewed artifact": func(s *tidev1alpha3.Stage) { s.Spec.Plan.Artifact.SHA256 = strings.Repeat("f", 64) },
		"timestamp":         func(s *tidev1alpha3.Stage) { s.Status.Approval.ApprovedAt = metav1.Time{} },
		"record missing":    func(s *tidev1alpha3.Stage) { s.Status.Approval = nil },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stage, policy := boundStage()
			change(stage)
			before := stage.DeepCopy()
			if ApprovalMatches(stage, policy) {
				t.Fatal("stale approval matched")
			}
			if stage.Status.Approval != nil && *stage.Status.Approval != *before.Status.Approval {
				t.Fatal("stale approval evidence was modified")
			}
		})
	}
	stage, policy := boundStage()
	if !ApprovalMatches(stage, policy) || ApprovalMatches(stage, strings.Repeat("f", 64)) {
		t.Fatal("policy binding failed")
	}
	stage.Spec.Title = "Renamed outcome"
	if !ApprovalMatches(stage, policy) {
		t.Fatal("display rename invalidated unchanged review")
	}
}

func TestAdmissionBindingRequiresCurrentCompleteSeal(t *testing.T) {
	t.Parallel()
	changes := map[string]func(*tidev1alpha3.Stage){
		"missing":           func(s *tidev1alpha3.Stage) { s.Status.AdmittedRevision = nil },
		"unsealed":          func(s *tidev1alpha3.Stage) { s.Status.AdmittedRevision.Seal = "" },
		"untimed":           func(s *tidev1alpha3.Stage) { s.Status.AdmittedRevision.AdmittedAt = nil },
		"new revision":      func(s *tidev1alpha3.Stage) { s.Spec.Plan.Revision++ },
		"manifest producer": func(s *tidev1alpha3.Stage) { s.Spec.Plan.ChildrenManifest.SourceUID = "other" },
		"manifest digest":   func(s *tidev1alpha3.Stage) { s.Status.AdmittedRevision.ManifestDigest = strings.Repeat("f", 64) },
		"artifact commit":   func(s *tidev1alpha3.Stage) { s.Spec.Plan.Artifact.Commit = strings.Repeat("f", 40) },
		"child mode":        func(s *tidev1alpha3.Stage) { s.Spec.Plan.ChildMode = "stages" },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stage, policy := boundStage()
			change(stage)
			if AdmissionMatches(stage, policy) {
				t.Fatal("stale or incomplete seal matched")
			}
		})
	}
	stage, policy := boundStage()
	if !AdmissionMatches(stage, policy) || AdmissionMatches(stage, strings.Repeat("f", 64)) {
		t.Fatal("current policy/seal binding failed")
	}
	if ApprovalMatches(nil, policy) || AdmissionMatches(nil, policy) || AdmissionMatches(stage, "") {
		t.Fatal("missing binding inputs matched")
	}
}
