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
	"context"
	"errors"
	"strings"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type publicationTestWriter struct {
	client.SubResourceWriter
	client  client.Client
	updates int
	lost    error
	race    bool
}

func (w *publicationTestWriter) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	w.updates++
	if w.race {
		current := obj.DeepCopyObject().(client.Object)
		if err := w.client.Get(ctx, client.ObjectKeyFromObject(obj), current); err != nil {
			return err
		}
		current.SetAnnotations(map[string]string{"concurrent": "retained"})
		if err := w.client.Update(ctx, current); err != nil {
			return err
		}
	}
	if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
		return err
	}
	return w.lost
}

func publicationFixture(t *testing.T) (AdmissionPublisher, *publicationTestWriter, *tidev1alpha3.Stage, []VerifiedPendingChild) {
	t.Helper()
	inventory := currentGraphFixture(t)
	parent := &inventory.Stages[0]
	record := parent.Status.PendingRevision
	record.Artifact = tidev1alpha3.StageArtifactRef{Path: "plan.json", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("b", 64), SourceUID: string(parent.UID)}
	record.Manifest = tidev1alpha3.StageArtifactRef{Path: "children.json", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("c", 64), SourceUID: string(parent.UID)}
	record.ManifestDigest = record.Manifest.SHA256
	var policyErr error
	record.EffectivePolicyDigest, policyErr = PolicyDigest(ResolvePolicy())
	if policyErr != nil {
		t.Fatal(policyErr)
	}
	parent.Spec.Plan.Artifact, parent.Spec.Plan.ChildrenManifest = record.Artifact, record.Manifest
	scheme := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1alpha3.Stage{}, &tidev1alpha3.Project{}).WithObjects(inventory.Project, parent, &inventory.Tasks[0]).Build()
	writer := &publicationTestWriter{SubResourceWriter: c.Status(), client: c}
	p := AdmissionPublisher{Reader: c, Status: writer,
		Policy: func(_ context.Context, stage *tidev1alpha3.Stage) (ResolvedPolicy, error) {
			return ResolvePolicy(PolicyLayer{Policy: stage.Spec.Policy}), nil
		},
		Validate: func(context.Context, client.Object, string, []VerifiedPendingChild) error { return nil }}
	task := inventory.Tasks[0]
	children := []VerifiedPendingChild{{Binding: ChildBinding{ChildKey: task.Spec.StageRef.ChildKey, Scope: tidev1alpha3.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, Revision: task.Spec.StageRef.Revision}, ResourceVersion: task.ResourceVersion}}
	return p, writer, parent.DeepCopy(), children
}

func TestPublishAdmissionRecoversLostResponse(t *testing.T) {
	t.Parallel()
	p, writer, parent, children := publicationFixture(t)
	seal := strings.Repeat("e", 64)
	lost := errors.New("response lost after status commit")
	writer.lost = lost
	if got, err := p.Publish(context.Background(), parent, seal, children); got != nil || !errors.Is(err, lost) {
		t.Fatalf("lost response: %+v %v", got, err)
	}
	var committed tidev1alpha3.Stage
	if err := writer.client.Get(context.Background(), client.ObjectKeyFromObject(parent), &committed); err != nil {
		t.Fatal(err)
	}
	first := committed.Status.AdmittedRevision.DeepCopy()
	if first.Seal != seal || first.AdmittedAt == nil || first.AdmittedAt.IsZero() {
		t.Fatal("seal and timestamp not committed together")
	}
	got, err := p.Publish(context.Background(), parent, seal, children)
	if err != nil {
		t.Fatal(err)
	}
	if writer.updates != 1 || !got.(*tidev1alpha3.Stage).Status.AdmittedRevision.AdmittedAt.Equal(first.AdmittedAt) || parent.Status.AdmittedRevision != nil {
		t.Fatal("retry changed timestamp, duplicated write or mutated expected parent")
	}
	if got, err := p.Publish(context.Background(), parent, strings.Repeat("f", 64), children); got != nil || err == nil || writer.updates != 1 {
		t.Fatal("different seal replaced admitted revision")
	}
}

func TestPublishAdmissionReturnsParentConflictWithoutRetry(t *testing.T) {
	t.Parallel()
	p, writer, parent, children := publicationFixture(t)
	writer.race = true
	if got, err := p.Publish(context.Background(), parent, strings.Repeat("e", 64), children); got != nil || !apierrors.IsConflict(err) || writer.updates != 1 {
		t.Fatalf("parent conflict was retried or hidden: %+v %v", got, err)
	}
	var current tidev1alpha3.Stage
	if err := writer.client.Get(context.Background(), client.ObjectKeyFromObject(parent), &current); err != nil {
		t.Fatal(err)
	}
	if current.Status.AdmittedRevision != nil || current.Annotations["concurrent"] != "retained" {
		t.Fatal("conflict overwrote concurrent state")
	}
}

func TestPublishAdmissionRejectsChangedChildFence(t *testing.T) {
	t.Parallel()
	p, writer, parent, children := publicationFixture(t)
	var task tidev1alpha3.Task
	key := client.ObjectKey{Namespace: parent.Namespace, Name: children[0].Binding.Scope.Name}
	if err := writer.client.Get(context.Background(), key, &task); err != nil {
		t.Fatal(err)
	}
	task.Spec.PromptPath = "changed.json"
	if err := writer.client.Update(context.Background(), &task); err != nil {
		t.Fatal(err)
	}
	if got, err := p.Publish(context.Background(), parent, strings.Repeat("e", 64), children); got != nil || err == nil || writer.updates != 0 {
		t.Fatalf("stale child read fence published: %+v %v", got, err)
	}
}

func TestPublishAdmissionRechecksValidatorBeforeWrite(t *testing.T) {
	t.Parallel()
	p, writer, parent, children := publicationFixture(t)
	changed := errors.New("Project admission ownership changed")
	calls := 0
	p.Validate = func(context.Context, client.Object, string, []VerifiedPendingChild) error {
		calls++
		if calls == 2 {
			return changed
		}
		return nil
	}
	if got, err := p.Publish(context.Background(), parent, strings.Repeat("e", 64), children); got != nil || !errors.Is(err, changed) || writer.updates != 0 {
		t.Fatalf("changed admission guard published: %+v %v", got, err)
	}
}

func TestPublishAdmissionRequiresValidatorAndCompleteIntent(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{"validator", "version", "pending", "seal", "manifest"} {
		t.Run(failure, func(t *testing.T) {
			t.Parallel()
			p, writer, parent, children := publicationFixture(t)
			seal := strings.Repeat("e", 64)
			switch failure {
			case "validator":
				p.Validate = nil
			case "version":
				parent.ResourceVersion = ""
			case "pending":
				parent.Status.PendingRevision = nil
			case "seal":
				seal = "invalid"
			case "manifest":
				parent.Status.PendingRevision.ManifestDigest = strings.Repeat("f", 64)
			}
			if got, err := p.Publish(context.Background(), parent, seal, children); got != nil || err == nil || writer.updates != 0 {
				t.Fatalf("invalid publication accepted: %+v %v", got, err)
			}
		})
	}
}

func TestPublishProjectRootIsAtomicAndImmutable(t *testing.T) {
	t.Parallel()
	p, writer, stage, _ := publicationFixture(t)
	var project tidev1alpha3.Project
	projectKey := client.ObjectKey{Namespace: stage.Namespace, Name: stage.Spec.ProjectRef.Name}
	if err := writer.client.Get(context.Background(), projectKey, &project); err != nil {
		t.Fatal(err)
	}
	project.Status.StageRootPending = stage.Status.PendingRevision.DeepCopy()
	project.Status.StageRootPending.ChildMode = "stages"
	if err := writer.client.Status().Update(context.Background(), &project); err != nil {
		t.Fatal(err)
	}
	if err := writer.client.Get(context.Background(), projectKey, &project); err != nil {
		t.Fatal(err)
	}
	children := []VerifiedPendingChild{{Binding: ChildBinding{ChildKey: stage.Spec.ParentAdmission.ChildKey, Scope: tidev1alpha3.ScopeRef{Kind: "Stage", Name: stage.Name, UID: string(stage.UID)}, Revision: stage.Spec.Plan.Revision}, ResourceVersion: stage.ResourceVersion}}
	got, err := p.Publish(context.Background(), &project, strings.Repeat("e", 64), children)
	if err != nil {
		t.Fatal(err)
	}
	admitted := got.(*tidev1alpha3.Project)
	if admitted.Status.StageRootAdmission == nil || admitted.Status.StageRootAdmission.AdmittedAt == nil || writer.updates != 1 {
		t.Fatal("root admission did not commit atomically")
	}
	admitted.Status.StageRootPending.Key.Revision++
	if err := writer.client.Status().Update(context.Background(), admitted); err != nil {
		t.Fatal(err)
	}
	if err := writer.client.Get(context.Background(), projectKey, &project); err != nil {
		t.Fatal(err)
	}
	if got, err := p.Publish(context.Background(), &project, strings.Repeat("f", 64), children); got != nil || err == nil || writer.updates != 1 {
		t.Fatalf("root admission was replaced: %+v %v", got, err)
	}
}

func TestPublicationRejectsMissingRequiredApproval(t *testing.T) {
	t.Parallel()
	publisher, writer, parent, children := publicationFixture(t)
	parent.Spec.Policy = &tidev1alpha3.StagePolicy{Approval: &tidev1alpha3.StageApprovalPolicy{Mode: new(approvalModeRequired)}}
	if err := writer.client.Update(context.Background(), parent); err != nil {
		t.Fatal(err)
	}
	digest, err := PolicyDigest(ResolvePolicy(PolicyLayer{Policy: parent.Spec.Policy}))
	if err != nil {
		t.Fatal(err)
	}
	parent.Status.PendingRevision.EffectivePolicyDigest = digest
	if err := writer.client.Status().Update(context.Background(), parent); err != nil {
		t.Fatal(err)
	}
	got, err := publisher.Publish(context.Background(), parent, strings.Repeat("f", 64), children)
	if err == nil || got != nil || writer.updates != 0 {
		t.Fatalf("unapproved revision published: %v %v writes=%d", got, err, writer.updates)
	}
}

func TestPublicationRequiresFreshCompletePolicy(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{"missing resolver", "incomplete policy", "changed before write", "reader failure"} {
		t.Run(failure, func(t *testing.T) {
			t.Parallel()
			publisher, writer, parent, children := publicationFixture(t)
			calls := 0
			publisher.Policy = func(context.Context, *tidev1alpha3.Stage) (ResolvedPolicy, error) {
				calls++
				switch failure {
				case "incomplete policy":
					return ResolvedPolicy{}, nil
				case "reader failure":
					return ResolvedPolicy{}, errors.New("authoritative policy read failed")
				case "changed before write":
					if calls == 2 {
						return ResolvePolicy(PolicyLayer{Policy: &tidev1alpha3.StagePolicy{Approval: &tidev1alpha3.StageApprovalPolicy{Mode: new(approvalModeRequired)}}}), nil
					}
				}
				return ResolvePolicy(), nil
			}
			if failure == "missing resolver" {
				publisher.Policy = nil
			}
			got, err := publisher.Publish(context.Background(), parent, strings.Repeat("f", 64), children)
			if err == nil || got != nil || writer.updates != 0 {
				t.Fatalf("invalid policy published: %v %v writes=%d", got, err, writer.updates)
			}
			if failure == "changed before write" && calls != 2 {
				t.Fatalf("missing final policy check: calls=%d", calls)
			}
		})
	}
}
