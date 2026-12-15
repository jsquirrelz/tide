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
	"fmt"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageJobWorkspaceAnnotation = "tideproject.k8s/stage-workspace-uid"

// bindStageJobWorkspace records the observed PVC incarnation. Reconstruction
// before activation rejects replacement; Kubernetes itself mounts by name.
func (a jobExecutionAuthority) bindStageJobWorkspace(ctx context.Context, job *batchv1.Job, name string) error {
	pvc, err := a.stageDispatchWorkspace(ctx, job.Namespace, name)
	if err != nil {
		return err
	}
	if job.Annotations == nil {
		job.Annotations = map[string]string{}
	}
	job.Annotations[stageJobWorkspaceAnnotation] = string(pvc.UID)
	return nil
}

func (a jobExecutionAuthority) stageDispatchWorkspace(ctx context.Context, namespace, name string) (*corev1.PersistentVolumeClaim, error) {
	if a.Reader == nil || name == "" {
		return nil, fmt.Errorf("stage workspace requires an authoritative PVC read")
	}
	var pvc corev1.PersistentVolumeClaim
	if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &pvc); err != nil {
		return nil, err
	}
	if pvc.UID == "" || pvc.Status.Phase != corev1.ClaimBound || !pvc.DeletionTimestamp.IsZero() {
		return nil, fmt.Errorf("stage workspace PVC is not bound and active")
	}
	return &pvc, nil
}
