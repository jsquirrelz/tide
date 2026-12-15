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

package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// approveExact binds the legacy one-shot signal to an inspected object snapshot.
// It does not provide Stage plan-revision approval. Never retry a stale snapshot.
func approveExact(
	ctx context.Context, c client.Client, ns, projectName, target, expectedUID, projectUID, version string, out io.Writer,
) error {
	if ns == "" || expectedUID == "" || projectUID == "" || version == "" {
		return fmt.Errorf("tide: exact approval requires namespace and all identity fields")
	}
	level, name, ok := strings.Cut(target, "/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return fmt.Errorf("tide: target must be kind/name")
	}
	var obj client.Object
	switch level {
	case "project":
		obj = &tidev1.Project{}
	case "milestone":
		obj = &tidev1.Milestone{}
	case "phase":
		obj = &tidev1.Phase{}
	case "plan":
		obj = &tidev1.Plan{}
	case "task":
		obj = &tidev1.Task{}
	default:
		return fmt.Errorf("tide: unsupported exact approval kind %q", level)
	}
	var project tidev1.Project
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: projectName}, &project); err != nil {
		return err
	}
	if string(project.UID) != projectUID || !project.DeletionTimestamp.IsZero() {
		return fmt.Errorf("tide: Project identity changed or Project is terminating; inspect again")
	}
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, obj); err != nil {
		return err
	}
	if string(obj.GetUID()) != expectedUID || obj.GetResourceVersion() != version || !obj.GetDeletionTimestamp().IsZero() {
		return fmt.Errorf("tide: target snapshot changed or target is terminating; inspect again")
	}
	if level == "project" {
		if name != projectName || expectedUID != projectUID {
			return fmt.Errorf("tide: target is another Project")
		}
	} else if obj.GetLabels()[owner.LabelProject] != projectName || obj.GetLabels()[owner.LabelProjectUID] != projectUID {
		return fmt.Errorf("tide: target lacks matching immutable Project identity labels")
	}
	phase := exactApprovalPhase(obj)
	if phase != tidev1.LevelPhaseAwaitingApproval {
		return fmt.Errorf("tide: %s is %s, not AwaitingApproval; approval does not retry work", target, phase)
	}
	original := obj.DeepCopyObject().(client.Object)
	annotations := obj.GetAnnotations()
	if annotations == nil {
		annotations = map[string]string{}
	}
	annotations[gates.AnnotationApprovePrefix+level] = "true"
	obj.SetAnnotations(annotations)
	if err := c.Patch(ctx, obj, client.MergeFromWithOptions(original, client.MergeFromWithOptimisticLock{})); err != nil {
		return fmt.Errorf("tide: exact approval failed; inspect again before retrying: %w", err)
	}
	if out != nil {
		_, _ = fmt.Fprintf(out, "Recorded one-shot approval for %s/%s (UID %s); controller consumption pending. "+
			"This is not revision-bound acceptance.\n", ns, target, expectedUID)
	}
	return nil
}

func exactApprovalPhase(obj client.Object) string {
	var phase string
	switch v := obj.(type) {
	case *tidev1.Project:
		phase = v.Status.Phase
	case *tidev1.Milestone:
		phase = v.Status.Phase
	case *tidev1.Phase:
		phase = v.Status.Phase
	case *tidev1.Plan:
		phase = v.Status.Phase
	case *tidev1.Task:
		phase = v.Status.Phase
	}
	return phase
}
