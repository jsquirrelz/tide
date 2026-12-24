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
	"encoding/json"
	"fmt"
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

// Credential provenance follows the resolved provider in the immutable input,
// matching the checked Job builder. Named endpoints never import unrelated
// legacy provider Secrets into their transport or recovery authority.
func (a jobExecutionAuthority) stageCredentialRefsForProvider(ctx context.Context, project *tidev1.Project, provider dispatch.ProviderSpec) ([]stageCredentialRef, error) {
	if project == nil {
		return nil, fmt.Errorf("stage credentials require an original Project")
	}
	if err := provider.ValidateEndpoint(project.Namespace); err != nil {
		return nil, err
	}
	if provider.Endpoint == nil {
		return a.stageCredentialRefs(ctx, project)
	}
	selected := project.DeepCopy()
	selected.Spec.ProviderSecretRef = provider.Endpoint.SecretName
	selected.Spec.Providers = nil
	names, err := stageCredentialNames(selected)
	if err != nil {
		return nil, err
	}
	if ca := provider.Endpoint.CASecretName; ca != "" {
		if ca == stageSigningSecret {
			return nil, fmt.Errorf("stage endpoint CA cannot reuse signing Secret")
		}
		if !slices.Contains(names, ca) {
			names = append(names, ca)
		}
	}
	return a.readStageCredentialRefs(ctx, project.Namespace, names)
}

func stageJobCredentialProvider(job *batchv1.Job) (dispatch.ProviderSpec, error) {
	var provider dispatch.ProviderSpec
	raw := job.Annotations[podjob.EndpointAnnotation]
	if raw == "" {
		if job.Labels[podjob.EndpointLabel] != "" {
			return provider, fmt.Errorf("stage endpoint credential profile is missing")
		}
		return provider, nil
	}
	var endpoint dispatch.InferenceEndpoint
	if err := json.Unmarshal([]byte(raw), &endpoint); err != nil {
		return provider, fmt.Errorf("stage endpoint credential profile is invalid")
	}
	provider = dispatch.ProviderSpec{EndpointRef: endpoint.Name, Endpoint: &endpoint, Vendor: endpoint.Vendor(), Model: endpoint.Model}
	if err := provider.ValidateEndpoint(job.Namespace); err != nil {
		return provider, err
	}
	if job.Labels[podjob.EndpointLabel] != endpoint.Name || job.Spec.Template.Annotations[podjob.EndpointAnnotation] != raw {
		return provider, fmt.Errorf("stage endpoint credential profile differs from transport")
	}
	return provider, nil
}

func checkStageCredentialSources(project *tidev1.Project, job *batchv1.Job, proxy *corev1.Container, refs []stageCredentialRef) error {
	provider, err := stageJobCredentialProvider(job)
	if err != nil {
		return err
	}
	if provider.Endpoint != nil {
		if len(proxy.EnvFrom) != 0 {
			return fmt.Errorf("stage endpoint imported legacy credential sources")
		}
		raw, err := stageJobLiteralEnv(proxy, "TIDE_INFERENCE_ENDPOINT")
		if err != nil || raw != job.Annotations[podjob.EndpointAnnotation] {
			return fmt.Errorf("stage endpoint credential selection differs from profile")
		}
		for name, want := range map[string]corev1.SecretKeySelector{
			stageSigningKey:         {LocalObjectReference: corev1.LocalObjectReference{Name: stageSigningSecret}, Key: stageSigningKey},
			"TIDE_ENDPOINT_API_KEY": {LocalObjectReference: corev1.LocalObjectReference{Name: provider.Endpoint.SecretName}, Key: provider.Endpoint.SecretKey},
		} {
			if err := checkStageSecretEnv(proxy, name, want); err != nil {
				return err
			}
		}
		return nil
	}
	names, err := stageCredentialNames(project)
	if err != nil {
		return err
	}
	if len(proxy.EnvFrom) != len(names) {
		return fmt.Errorf("stage Job credential sources changed")
	}
	for i, source := range proxy.EnvFrom {
		if source.Prefix != "" || source.ConfigMapRef != nil || source.SecretRef == nil || source.SecretRef.Name != refs[i].Name || source.SecretRef.Optional != nil && *source.SecretRef.Optional {
			return fmt.Errorf("stage Job credential source is ambiguous")
		}
	}
	return nil
}

func checkStageSecretEnv(proxy *corev1.Container, name string, want corev1.SecretKeySelector) error {
	count := 0
	for _, env := range proxy.Env {
		if env.Name != name {
			continue
		}
		count++
		if env.Value != "" || env.ValueFrom == nil {
			return fmt.Errorf("stage endpoint credential requires a Secret reference")
		}
		source := env.ValueFrom
		ref := source.SecretKeyRef
		if source.ConfigMapKeyRef != nil || source.FieldRef != nil || source.ResourceFieldRef != nil || ref == nil || ref.Name != want.Name || ref.Key != want.Key || ref.Optional != nil && *ref.Optional {
			return fmt.Errorf("stage endpoint credential Secret reference changed")
		}
	}
	if count != 1 {
		return fmt.Errorf("stage endpoint credential reference is ambiguous")
	}
	return nil
}
