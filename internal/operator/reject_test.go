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

package operator_test

import (
	"context"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/operator"
)

func TestRejectWritesAnnotationWithReason(t *testing.T) {
	p := makeStageProject("my-project")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p).Build()

	if err := operator.RejectProject(context.Background(), c, "default", "my-project", "operator stopped"); err != nil {
		t.Fatalf("RejectProject: %v", err)
	}
	var got tidev1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "my-project"}, &got); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if v := got.Annotations["tideproject.k8s/reject"]; v != "operator stopped" {
		t.Errorf("expected reject annotation value 'operator stopped'; got %q (annotations=%v)", v, got.Annotations)
	}
}

func TestRejectDefaultsReasonWhenEmpty(t *testing.T) {
	p := makeStageProject("my-project")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p).Build()

	if err := operator.RejectProject(context.Background(), c, "default", "my-project", ""); err != nil {
		t.Fatalf("RejectProject: %v", err)
	}
	var got tidev1alpha3.Project
	_ = c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "my-project"}, &got)
	if v := got.Annotations["tideproject.k8s/reject"]; v != "rejected by operator" {
		t.Errorf("expected default reason 'rejected by operator'; got %q", v)
	}
}

func TestRejectProjectNotFound(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
	if err := operator.RejectProject(context.Background(), c, "default", "missing", "x"); err == nil {
		t.Fatal("expected not-found error; got nil")
	}
}

func TestRejectPreservesOtherAnnotations(t *testing.T) {
	p := makeStageProject("my-project")
	p.Annotations = map[string]string{"unrelated.example.com/key": "keep"}
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p).Build()

	if err := operator.RejectProject(context.Background(), c, "default", "my-project", "halt now"); err != nil {
		t.Fatalf("RejectProject: %v", err)
	}
	var got tidev1alpha3.Project
	_ = c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "my-project"}, &got)
	if got.Annotations["unrelated.example.com/key"] != "keep" {
		t.Errorf("MergeFrom should preserve unrelated annotation; got %v", got.Annotations)
	}
	if got.Annotations["tideproject.k8s/reject"] != "halt now" {
		t.Errorf("reject annotation missing; annotations=%v", got.Annotations)
	}
}

func TestRejectRefusesLegacyProject(t *testing.T) {
	p := makeProject("legacy")
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(p).Build()

	err := operator.RejectProject(context.Background(), c, "default", "legacy", "x")
	if err == nil || !strings.Contains(err.Error(), tidev1alpha3.ReasonLegacyTopologyUnsupported) {
		t.Fatalf("expected legacy-topology refusal; got %v", err)
	}
	var got tidev1alpha3.Project
	_ = c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "legacy"}, &got)
	if _, has := got.Annotations["tideproject.k8s/reject"]; has {
		t.Errorf("legacy Project must not be annotated; annotations=%v", got.Annotations)
	}
}
