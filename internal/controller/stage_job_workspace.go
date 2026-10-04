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
