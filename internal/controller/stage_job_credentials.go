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
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"maps"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageJobCredentialsAnnotation = "tideproject.k8s/stage-credential-refs"
const stageSigningSecret = "tide-signing-key"
const stageSigningKey = "TIDE_SIGNING_KEY"

type stageCredentialRef struct {
	Name            string `json:"name"`
	UID             string `json:"uid"`
	ResourceVersion string `json:"resourceVersion"`
}

// buildStagePlannerJobWithCredentials reads actual Secrets before construction
// and records only their identities. The caller owns Project admission authority.
// Recovery checks the retained Job; it must never call this to replace a token.
func (r *StageReconciler) buildStagePlannerJobWithCredentials(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput, pvc string) (*batchv1.Job, error) {
	refs, err := r.jobAuthority().stageCredentialRefsForProvider(ctx, project, input.Provider)
	if err != nil {
		return nil, err
	}
	job, err := r.buildStagePlannerJob(scope, project, input, refs[1].UID, pvc)
	if err != nil {
		return nil, err
	}
	if err := r.bindStagePlannerJobCredentials(ctx, scope, project, job); err != nil {
		return nil, err
	}
	if err := r.jobAuthority().bindStageJobWorkspace(ctx, job, pvc); err != nil {
		return nil, err
	}
	return job, nil
}

func (r *StageReconciler) bindStagePlannerJobCredentials(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, job *batchv1.Job) error {
	return r.jobAuthority().bindCredentials(ctx, string(scope.UID), scope.Status.PlannerExecution.ID, project, job)
}

func (a jobExecutionAuthority) bindCredentials(ctx context.Context, ownerUID, executionID string, project *tidev1.Project, job *batchv1.Job) error {
	refs, err := a.stageCredentialRefsForJob(ctx, project, job)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	job.Annotations = maps.Clone(job.Annotations)
	if job.Annotations == nil {
		job.Annotations = map[string]string{}
	}
	job.Annotations[stageJobCredentialsAnnotation] = string(raw)
	if err := a.bindStageJobCredentialAuthority(ctx, ownerUID, executionID, project, job); err != nil {
		return err
	}
	if err := a.checkStageJobCredentials(ctx, project, job); err != nil {
		return err
	}
	return nil
}

func stageCredentialNames(project *tidev1.Project) ([]string, error) {
	if project == nil || project.Namespace == "" || project.UID == "" || len(project.Spec.Providers) > 32 {
		return nil, fmt.Errorf("stage credentials require a bounded original Project")
	}
	names := []string{stageSigningSecret}
	seen := map[string]bool{stageSigningSecret: true}
	candidates := []string{project.Spec.ProviderSecretRef}
	for _, provider := range project.Spec.Providers {
		candidates = append(candidates, provider.SecretRef)
	}
	for _, name := range candidates {
		if name == stageSigningSecret {
			return nil, fmt.Errorf("stage provider cannot reuse signing Secret")
		}
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	if len(names) < 2 {
		return nil, fmt.Errorf("stage credentials require provider Secrets")
	}
	return names, nil
}

func (a jobExecutionAuthority) stageCredentialRefs(ctx context.Context, project *tidev1.Project) ([]stageCredentialRef, error) {
	if a.Reader == nil {
		return nil, fmt.Errorf("stage credentials require an authoritative reader")
	}
	names, err := stageCredentialNames(project)
	if err != nil {
		return nil, err
	}
	return a.readStageCredentialRefs(ctx, project.Namespace, names)
}

func (a jobExecutionAuthority) readStageCredentialRefs(ctx context.Context, namespace string, names []string) ([]stageCredentialRef, error) {
	if a.Reader == nil {
		return nil, fmt.Errorf("stage credentials require an authoritative reader")
	}
	refs := make([]stageCredentialRef, 0, len(names))
	for _, name := range names {
		var secret corev1.Secret
		if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &secret); err != nil {
			return nil, err
		}
		if secret.UID == "" || secret.ResourceVersion == "" || !secret.DeletionTimestamp.IsZero() {
			return nil, fmt.Errorf("stage credential Secret identity is unavailable")
		}
		if name == stageSigningSecret {
			if len(secret.Data[stageSigningKey]) < 32 || !hmac.Equal(secret.Data[stageSigningKey], a.SigningKey) {
				return nil, fmt.Errorf("stage signing Secret differs from manager authority")
			}
		} else if _, overrides := secret.Data[stageSigningKey]; overrides {
			return nil, fmt.Errorf("stage provider Secret overrides signing authority")
		}
		refs = append(refs, stageCredentialRef{Name: name, UID: string(secret.UID), ResourceVersion: secret.ResourceVersion})
	}
	return refs, nil
}

// checkStageJobCredentials is read-only. Secret changes require recovery, not
// rewriting the Job's receipt. Caller must also fence Project/Stage/Job, verify
// retained input/token and complete Pod contents, and hold the admission Lease.
func (a jobExecutionAuthority) checkStageJobCredentials(ctx context.Context, project *tidev1.Project, job *batchv1.Job) error {
	if job == nil || project == nil || job.Namespace != project.Namespace {
		return fmt.Errorf("stage credential namespace mismatch")
	}
	refs, err := a.stageCredentialRefsForJob(ctx, project, job)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	if job.Annotations[stageJobCredentialsAnnotation] != string(raw) || job.Labels["tideproject.k8s/provider-secret-uid"] != refs[1].UID {
		return fmt.Errorf("stage Job credential identities changed")
	}
	proxy, err := stageJobContainer(job.Spec.Template.Spec.InitContainers, podjob.ContainerNameCredproxy)
	if err != nil {
		return err
	}
	if err := checkStageCredentialSources(project, job, proxy, refs); err != nil {
		return err
	}
	if err := a.checkStageJobCredentialAuthority(ctx, project, job); err != nil {
		return err
	}
	// envFrom does not pin UID/version in Kubernetes. Re-read after validation;
	// later changes remain a runtime race requiring separate qualification.
	for _, ref := range refs {
		var secret corev1.Secret
		if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: ref.Name}, &secret); err != nil {
			return err
		}
		if string(secret.UID) != ref.UID || secret.ResourceVersion != ref.ResourceVersion || !secret.DeletionTimestamp.IsZero() {
			return fmt.Errorf("stage credentials changed during validation")
		}
	}
	return nil
}
