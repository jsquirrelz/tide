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

// generate_filter_emitter_envelope_test.go — Phase 59 Plan 09 (D-04/D-18
// second trigger leg) coverage: the three EMITTER planner dispatch sites
// (phase_controller.go -> plan child, milestone_controller.go -> phase
// child, project_controller.go -> milestone child) populate
// EnvelopeIn.GenerateFilterN with the CHILD level's resolved
// ResolveTidepoolRails ceiling ONLY when that child level's own
// Deps.GenerateFilterDefaults gate is open; a closed gate leaves the field
// unset (dark = byte-identical prompt, mirrors FanoutMaxShape's guarded
// injection). Plain Go tests (fake client, no envtest/Ginkgo) — mirrors
// hosting_chain_test.go / dispatch_concurrency_cap_test.go's precedent so
// `go test -run 'TestGenerateFilterEmitterEnvelope'` finds them (the Ginkgo
// suite bootstraps as a single TestControllers function that -run cannot
// target at this granularity).
package controller

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// decodeEnvelopeInFromJob mirrors task_verify_dispatch_test.go's
// decodeEnvelopeIn but uses t.Fatalf instead of Gomega's ExpectWithOffset —
// this file's tests are plain testing.T, not Ginkgo specs, and Gomega's
// fail handler is only guaranteed registered once the Ginkgo suite has run.
func decodeEnvelopeInFromJob(t *testing.T, job *batchv1.Job) pkgdispatch.EnvelopeIn {
	t.Helper()
	var envInB64 string
	for _, c := range job.Spec.Template.Spec.InitContainers {
		if c.Name != podjob.ContainerNameEnvelopeWriter {
			continue
		}
		for _, e := range c.Env {
			if e.Name == "ENVELOPE_IN_B64" {
				envInB64 = e.Value
			}
		}
	}
	if envInB64 == "" {
		t.Fatalf("job %q: envelope-writer init container carries no ENVELOPE_IN_B64", job.Name)
	}
	raw, err := base64.StdEncoding.DecodeString(envInB64)
	if err != nil {
		t.Fatalf("job %q: base64 decode ENVELOPE_IN_B64: %v", job.Name, err)
	}
	var envIn pkgdispatch.EnvelopeIn
	if err := json.Unmarshal(raw, &envIn); err != nil {
		t.Fatalf("job %q: unmarshal EnvelopeIn: %v", job.Name, err)
	}
	return envIn
}

// onlyPlannerJob lists all Jobs in the fake client and returns the single
// one found — the tests in this file dispatch exactly one planner Job per
// reconcilePlannerDispatch call, so a bare List (no label/name guessing) is
// the most change-resistant way to find it.
func onlyPlannerJob(t *testing.T, c client.Client) *batchv1.Job {
	t.Helper()
	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != 1 {
		t.Fatalf("got %d Jobs, want exactly 1", len(jobs.Items))
	}
	return &jobs.Items[0]
}

func genFilterTestHelmDefaults() ProviderDefaults {
	return ProviderDefaults{Image: "tide-subagent:test"}
}

// ---------- phase_controller.go -> plan child ----------

func TestGenerateFilterEmitterEnvelope_Phase_GateOpen_SetsPlanCeiling(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-proj-phase-open", Namespace: "default", UID: types.UID("gf-proj-phase-open-uid")},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", OutcomePrompt: "build something"},
	}
	ms := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-ms-phase-open", Namespace: "default", UID: types.UID("gf-ms-phase-open-uid")},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name},
	}
	ph := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-phase-open", Namespace: "default", UID: types.UID("gf-phase-open-uid")},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: ms.Name},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, ms, ph).WithStatusSubresource(ph).Build()

	r := &PhaseReconciler{
		Client: c,
		Scheme: s,
		Deps: PlannerReconcilerDeps{
			SigningKey:           testSigningKey,
			CredproxyImage:       testCredproxyImage,
			HelmProviderDefaults: genFilterTestHelmDefaults(),
			GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{
				"plan": {Enabled: true, N: 4},
			},
			FanoutDefaults: FanoutDefaults{MaxShapes: map[string]int{"plan": 7}},
		},
	}

	if _, err := r.reconcilePlannerDispatch(context.Background(), ph); err != nil {
		t.Fatalf("reconcilePlannerDispatch: %v", err)
	}

	job := onlyPlannerJob(t, c)
	envIn := decodeEnvelopeInFromJob(t, job)
	if envIn.GenerateFilterN != 7 {
		t.Errorf("GenerateFilterN = %d, want 7 (the resolved plan-level ceiling, gate open)", envIn.GenerateFilterN)
	}
}

func TestGenerateFilterEmitterEnvelope_Phase_GateClosed_Zero(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-proj-phase-closed", Namespace: "default", UID: types.UID("gf-proj-phase-closed-uid")},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", OutcomePrompt: "build something"},
	}
	ms := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-ms-phase-closed", Namespace: "default", UID: types.UID("gf-ms-phase-closed-uid")},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name},
	}
	ph := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-phase-closed", Namespace: "default", UID: types.UID("gf-phase-closed-uid")},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: ms.Name},
	}
	// Gate CLOSED: no "plan" key at all — mirrors the Helm chart's default
	// dark posture (D-15).
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, ms, ph).WithStatusSubresource(ph).Build()

	r := &PhaseReconciler{
		Client: c,
		Scheme: s,
		Deps: PlannerReconcilerDeps{
			SigningKey:           testSigningKey,
			CredproxyImage:       testCredproxyImage,
			HelmProviderDefaults: genFilterTestHelmDefaults(),
			FanoutDefaults:       FanoutDefaults{MaxShapes: map[string]int{"plan": 7}},
		},
	}

	if _, err := r.reconcilePlannerDispatch(context.Background(), ph); err != nil {
		t.Fatalf("reconcilePlannerDispatch: %v", err)
	}

	job := onlyPlannerJob(t, c)
	envIn := decodeEnvelopeInFromJob(t, job)
	if envIn.GenerateFilterN != 0 {
		t.Errorf("GenerateFilterN = %d, want 0 (gate closed -> dark, byte-identical prompt)", envIn.GenerateFilterN)
	}
}

// ---------- milestone_controller.go -> phase child ----------

func TestGenerateFilterEmitterEnvelope_Milestone_GateOpen_SetsPhaseCeiling(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-proj-ms-open", Namespace: "default", UID: types.UID("gf-proj-ms-open-uid")},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", OutcomePrompt: "build something"},
	}
	ms := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-ms-open", Namespace: "default", UID: types.UID("gf-ms-open-uid")},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, ms).WithStatusSubresource(ms).Build()

	r := &MilestoneReconciler{
		Client: c,
		Scheme: s,
		Deps: PlannerReconcilerDeps{
			SigningKey:           testSigningKey,
			CredproxyImage:       testCredproxyImage,
			HelmProviderDefaults: genFilterTestHelmDefaults(),
			GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{
				"phase": {Enabled: true, N: 4},
			},
			FanoutDefaults: FanoutDefaults{MaxShapes: map[string]int{"phase": 6}},
		},
	}

	if _, err := r.reconcilePlannerDispatch(context.Background(), ms); err != nil {
		t.Fatalf("reconcilePlannerDispatch: %v", err)
	}

	job := onlyPlannerJob(t, c)
	envIn := decodeEnvelopeInFromJob(t, job)
	if envIn.GenerateFilterN != 6 {
		t.Errorf("GenerateFilterN = %d, want 6 (the resolved phase-level ceiling, gate open)", envIn.GenerateFilterN)
	}
}

func TestGenerateFilterEmitterEnvelope_Milestone_GateClosed_Zero(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-proj-ms-closed", Namespace: "default", UID: types.UID("gf-proj-ms-closed-uid")},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", OutcomePrompt: "build something"},
	}
	ms := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-ms-closed", Namespace: "default", UID: types.UID("gf-ms-closed-uid")},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project, ms).WithStatusSubresource(ms).Build()

	r := &MilestoneReconciler{
		Client: c,
		Scheme: s,
		Deps: PlannerReconcilerDeps{
			SigningKey:           testSigningKey,
			CredproxyImage:       testCredproxyImage,
			HelmProviderDefaults: genFilterTestHelmDefaults(),
			FanoutDefaults:       FanoutDefaults{MaxShapes: map[string]int{"phase": 6}},
		},
	}

	if _, err := r.reconcilePlannerDispatch(context.Background(), ms); err != nil {
		t.Fatalf("reconcilePlannerDispatch: %v", err)
	}

	job := onlyPlannerJob(t, c)
	envIn := decodeEnvelopeInFromJob(t, job)
	if envIn.GenerateFilterN != 0 {
		t.Errorf("GenerateFilterN = %d, want 0 (gate closed -> dark, byte-identical prompt)", envIn.GenerateFilterN)
	}
}

// ---------- project_controller.go -> milestone child ----------

func TestGenerateFilterEmitterEnvelope_Project_GateOpen_SetsMilestoneCeiling(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-proj-open", Namespace: "default", UID: types.UID("gf-proj-open-uid")},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", OutcomePrompt: "build something"},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project).WithStatusSubresource(project).Build()

	r := &ProjectReconciler{
		Client: c,
		Scheme: s,
		Deps: PlannerReconcilerDeps{
			SigningKey:           testSigningKey,
			CredproxyImage:       testCredproxyImage,
			HelmProviderDefaults: genFilterTestHelmDefaults(),
			GenerateFilterDefaults: map[string]pkgdispatch.GenerateFilterLevelDefault{
				"milestone": {Enabled: true, N: 4},
			},
			FanoutDefaults: FanoutDefaults{MaxShapes: map[string]int{"milestone": 8}},
		},
	}

	if _, err := r.reconcileProjectPlannerDispatch(context.Background(), project); err != nil {
		t.Fatalf("reconcileProjectPlannerDispatch: %v", err)
	}

	job := onlyPlannerJob(t, c)
	envIn := decodeEnvelopeInFromJob(t, job)
	if envIn.GenerateFilterN != 8 {
		t.Errorf("GenerateFilterN = %d, want 8 (the resolved milestone-level ceiling, gate open)", envIn.GenerateFilterN)
	}
}

func TestGenerateFilterEmitterEnvelope_Project_GateClosed_Zero(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "gf-proj-closed", Namespace: "default", UID: types.UID("gf-proj-closed-uid")},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", OutcomePrompt: "build something"},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project).WithStatusSubresource(project).Build()

	r := &ProjectReconciler{
		Client: c,
		Scheme: s,
		Deps: PlannerReconcilerDeps{
			SigningKey:           testSigningKey,
			CredproxyImage:       testCredproxyImage,
			HelmProviderDefaults: genFilterTestHelmDefaults(),
			FanoutDefaults:       FanoutDefaults{MaxShapes: map[string]int{"milestone": 8}},
		},
	}

	if _, err := r.reconcileProjectPlannerDispatch(context.Background(), project); err != nil {
		t.Fatalf("reconcileProjectPlannerDispatch: %v", err)
	}

	job := onlyPlannerJob(t, c)
	envIn := decodeEnvelopeInFromJob(t, job)
	if envIn.GenerateFilterN != 0 {
		t.Errorf("GenerateFilterN = %d, want 0 (gate closed -> dark, byte-identical prompt)", envIn.GenerateFilterN)
	}
}
