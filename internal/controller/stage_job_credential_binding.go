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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageExecutionEnv = "TIDE_STAGE_EXECUTION_ID"
const stageCredentialBindingEnv = "TIDE_STAGE_CREDENTIAL_BINDING"

type stageCredentialAuthority struct {
	Providers map[string]string
	Endpoint  string
}

// stageEffectiveProviderKeys mirrors proxy startup precedence: envFrom sources
// in order, then explicit Env values. Only credential/endpoint fields are read.
// Secret values stay in memory and are never returned in errors or receipts.
func (a jobExecutionAuthority) stageEffectiveProviderKeys(ctx context.Context, project *tidev1.Project, job *batchv1.Job) (*stageCredentialAuthority, error) {
	proxy, err := stageJobContainer(job.Spec.Template.Spec.InitContainers, podjob.ContainerNameCredproxy)
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{"TIDE_ENDPOINT_API_KEY": true, "TIDE_INFERENCE_ENDPOINT": true}
	for _, route := range credproxy.ProviderRoutesInfo() {
		wanted[route.KeyEnvVar] = true
	}
	values := map[string]string{}
	for _, source := range proxy.EnvFrom {
		if source.SecretRef == nil || source.ConfigMapRef != nil || source.Prefix != "" {
			return nil, fmt.Errorf("stage credential source is unsupported")
		}
		var secret corev1.Secret
		if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: source.SecretRef.Name}, &secret); err != nil {
			return nil, err
		}
		for name := range wanted {
			if value, ok := secret.Data[name]; ok {
				values[name] = string(value)
			}
		}
	}
	for _, env := range proxy.Env {
		if !wanted[env.Name] {
			continue
		}
		if env.ValueFrom == nil {
			values[env.Name] = env.Value
			continue
		}
		ref := env.ValueFrom.SecretKeyRef
		if ref == nil || env.ValueFrom.ConfigMapKeyRef != nil || env.ValueFrom.FieldRef != nil || env.ValueFrom.ResourceFieldRef != nil || ref.Optional != nil && *ref.Optional {
			return nil, fmt.Errorf("stage endpoint credential source is unsupported")
		}
		var secret corev1.Secret
		if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: ref.Name}, &secret); err != nil {
			return nil, err
		}
		value, ok := secret.Data[ref.Key]
		if !ok {
			return nil, fmt.Errorf("stage endpoint credential key is missing")
		}
		values[env.Name] = string(value)
	}
	endpoint, err := credproxy.ParseEndpoint(values["TIDE_INFERENCE_ENDPOINT"])
	if err != nil {
		return nil, fmt.Errorf("stage credential endpoint is invalid")
	}
	keys := map[string]string{}
	for _, route := range credproxy.ProviderRoutesInfo() {
		if value := values[route.KeyEnvVar]; value != "" {
			keys[route.Prefix] = value
		}
	}
	if endpoint != nil {
		keys = map[string]string{"/" + endpoint.Vendor(): values["TIDE_ENDPOINT_API_KEY"]}
	}
	return &stageCredentialAuthority{Providers: keys, Endpoint: values["TIDE_INFERENCE_ENDPOINT"]}, nil
}

func (a jobExecutionAuthority) bindStageJobCredentialAuthority(ctx context.Context, ownerUID, executionID string, project *tidev1.Project, job *batchv1.Job) error {
	keys, err := a.stageEffectiveProviderKeys(ctx, project, job)
	if err != nil {
		return err
	}
	binding, err := credproxy.SignCredentialBinding(a.SigningKey, ownerUID, executionID, keys.Providers, keys.Endpoint)
	if err != nil {
		return err
	}
	proxy, err := stageJobContainer(job.Spec.Template.Spec.InitContainers, podjob.ContainerNameCredproxy)
	if err != nil {
		return err
	}
	proxy.Args = append(proxy.Args, "-require-stage-credentials")
	proxy.Env = append(proxy.Env, corev1.EnvVar{Name: stageExecutionEnv, Value: executionID}, corev1.EnvVar{Name: stageCredentialBindingEnv, Value: binding})
	return nil
}

func (a jobExecutionAuthority) stageCredentialRefsForJob(ctx context.Context, project *tidev1.Project, job *batchv1.Job) ([]stageCredentialRef, error) {
	provider, err := stageJobCredentialProvider(job)
	if err != nil {
		return nil, err
	}
	refs, err := a.stageCredentialRefsForProvider(ctx, project, provider)
	if err != nil {
		return nil, err
	}
	proxy, err := stageJobContainer(job.Spec.Template.Spec.InitContainers, podjob.ContainerNameCredproxy)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, ref := range refs {
		seen[ref.Name] = true
	}
	for _, env := range proxy.Env {
		if env.ValueFrom == nil || env.ValueFrom.SecretKeyRef == nil {
			continue
		}
		name := env.ValueFrom.SecretKeyRef.Name
		if seen[name] {
			continue
		}
		seen[name] = true
		if len(refs) >= 64 {
			return nil, fmt.Errorf("stage credential references exceed bound")
		}
		var secret corev1.Secret
		if err := a.Reader.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: name}, &secret); err != nil {
			return nil, err
		}
		if secret.UID == "" || secret.ResourceVersion == "" || !secret.DeletionTimestamp.IsZero() {
			return nil, fmt.Errorf("stage endpoint Secret identity is unavailable")
		}
		refs = append(refs, stageCredentialRef{Name: name, UID: string(secret.UID), ResourceVersion: secret.ResourceVersion})
	}
	return refs, nil
}

func (a jobExecutionAuthority) checkStageJobCredentialAuthority(ctx context.Context, project *tidev1.Project, job *batchv1.Job) error {
	proxy, err := stageJobContainer(job.Spec.Template.Spec.InitContainers, podjob.ContainerNameCredproxy)
	if err != nil {
		return err
	}
	if len(proxy.Args) != 1 || proxy.Args[0] != "-require-stage-credentials" {
		return fmt.Errorf("stage proxy startup binding is not required")
	}
	attempt, err := stageJobLiteralEnv(proxy, stageExecutionEnv)
	if err != nil {
		return err
	}
	owner, err := stageJobLiteralEnv(proxy, "TIDE_TASK_UID")
	if err != nil {
		return err
	}
	binding, err := stageJobLiteralEnv(proxy, stageCredentialBindingEnv)
	if err != nil {
		return err
	}
	if attempt != job.Name || owner != job.Labels["tideproject.k8s/task-uid"] {
		return fmt.Errorf("stage credential authority identity mismatch")
	}
	keys, err := a.stageEffectiveProviderKeys(ctx, project, job)
	if err != nil {
		return err
	}
	return credproxy.VerifyCredentialBinding(a.SigningKey, owner, attempt, binding, keys.Providers, keys.Endpoint)
}
