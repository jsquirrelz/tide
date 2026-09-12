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
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/memory"
	"github.com/jsquirrelz/tide/internal/owner"
)

func newMemoryHandoffFixture(t *testing.T) (*TaskReconciler, *tideprojectv1alpha3.Task, client.Client) {
	t.Helper()
	s := runtime.NewScheme()
	_ = tideprojectv1alpha3.AddToScheme(s)
	_ = batchv1.AddToScheme(s)
	_ = corev1.AddToScheme(s)
	project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "combined", Namespace: "mcp-work",
		UID: types.UID("11111111-2222-4333-8444-555555555555")},
		Spec: tideprojectv1alpha3.ProjectSpec{TargetRepo: "https://git.example.invalid/fixture.git",
			Memory: &tideprojectv1alpha3.MemoryRequest{Mode: "project", Recall: "optional", MaxPromptTokens: 1500}}}
	task := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "combined-task", Namespace: "mcp-work",
		UID: types.UID("22222222-3333-4444-8555-666666666666"), Labels: map[string]string{owner.LabelProject: "combined"}},
		Spec:   tideprojectv1alpha3.TaskSpec{DeclaredOutputPaths: []string{"result.txt"}},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded, Attempt: 1, LockedSHA: "abc123"}}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := memory.NewIssuer(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key)}), "https://memory.invalid", "memory-key")
	if err != nil {
		t.Fatal(err)
	}
	fakeClient := fake.NewClientBuilder().WithScheme(s).WithObjects(project, task).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}).Build()
	r := &TaskReconciler{Client: fakeClient, Scheme: s, Deps: TaskReconcilerDeps{
		MemoryIngestImage: "tide-memory:local",
		EndpointAdmission: &podjob.EndpointAdmission{Reader: fakeClient,
			MemoryService: &podjob.MemoryAdmission{Issuer: issuer,
				URL: "https://memory.mcp-work.svc.cluster.local:9443", CASecretName: "memory-ca"}}}}
	return r, task, fakeClient
}

func ingestJobs(t *testing.T, c client.Client) []batchv1.Job {
	t.Helper()
	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace("mcp-work")); err != nil {
		t.Fatal(err)
	}
	var matched []batchv1.Job
	for _, job := range jobs.Items {
		if job.Labels["tideproject.k8s/role"] == "memory-ingest" {
			matched = append(matched, job)
		}
	}
	return matched
}

func TestMemoryHandoffSpawnsExactlyOncePerVerifiedAttempt(t *testing.T) {
	r, task, c := newMemoryHandoffFixture(t)
	r.spawnMemoryHandoffIfNeeded(context.Background(), task)
	jobs := ingestJobs(t, c)
	if len(jobs) != 1 {
		t.Fatalf("expected one ingest Job, got %d", len(jobs))
	}
	latest := &tideprojectv1alpha3.Task{}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(task), latest); err != nil {
		t.Fatal(err)
	}
	want := string(task.UID) + "-1"
	if latest.Status.MemoryHandoffSpawnedUID != want {
		t.Fatalf("durable marker not stamped: %q", latest.Status.MemoryHandoffSpawnedUID)
	}
	r.spawnMemoryHandoffIfNeeded(context.Background(), latest)
	if len(ingestJobs(t, c)) != 1 {
		t.Fatal("marker did not prevent a duplicate spawn")
	}
}

func TestMemoryHandoffStaysDarkWithoutConfigurationOrOptIn(t *testing.T) {
	r, task, c := newMemoryHandoffFixture(t)
	r.Deps.MemoryIngestImage = ""
	r.spawnMemoryHandoffIfNeeded(context.Background(), task)
	if len(ingestJobs(t, c)) != 0 {
		t.Fatal("spawned without an ingest image")
	}

	r, task, c = newMemoryHandoffFixture(t)
	project := &tideprojectv1alpha3.Project{}
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "mcp-work", Name: "combined"}, project); err != nil {
		t.Fatal(err)
	}
	project.Spec.Memory = nil
	if err := c.Update(context.Background(), project); err != nil {
		t.Fatal(err)
	}
	r.spawnMemoryHandoffIfNeeded(context.Background(), task)
	if len(ingestJobs(t, c)) != 0 {
		t.Fatal("spawned for a memory-disabled Project")
	}

	r, task, c = newMemoryHandoffFixture(t)
	task.Status.Phase = tideprojectv1alpha3.LevelPhaseRunning
	r.spawnMemoryHandoffIfNeeded(context.Background(), task)
	if len(ingestJobs(t, c)) != 0 {
		t.Fatal("spawned before verified completion")
	}
}
