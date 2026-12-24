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
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
)

// Explicit Stage defaults permit exact comparison after API admission. New API
// defaults or mutating admission changes fail closed until qualified.
func setStageJobDefaults(job *batchv1.Job) {
	job.Spec.Completions = new(int32(1))
	job.Spec.Parallelism = new(int32(1))
	job.Spec.ManualSelector = new(false)
	job.Spec.CompletionMode = new(batchv1.NonIndexedCompletion)
	job.Spec.PodReplacementPolicy = new(batchv1.TerminatingOrFailed)
	pod := &job.Spec.Template.Spec
	for i := range pod.Volumes {
		secret := pod.Volumes[i].Secret
		if secret != nil && secret.DefaultMode == nil {
			secret.DefaultMode = new(corev1.SecretVolumeSourceDefaultMode)
		}
	}
	pod.DNSPolicy = corev1.DNSClusterFirst
	pod.SchedulerName = corev1.DefaultSchedulerName
	pod.DeprecatedServiceAccount = pod.ServiceAccountName
	pod.TerminationGracePeriodSeconds = new(int64(30))
	for _, containers := range [][]corev1.Container{pod.Containers, pod.InitContainers} {
		for i := range containers {
			c := &containers[i]
			c.ImagePullPolicy = corev1.PullIfNotPresent
			if !strings.Contains(c.Image, "@") && (strings.LastIndex(c.Image, ":") <= strings.LastIndex(c.Image, "/") || strings.HasSuffix(c.Image, ":latest")) {
				c.ImagePullPolicy = corev1.PullAlways
			}
			c.TerminationMessagePath = corev1.TerminationMessagePathDefault
			c.TerminationMessagePolicy = corev1.TerminationMessageReadFile
			for _, probe := range []*corev1.Probe{c.ReadinessProbe, c.StartupProbe, c.LivenessProbe} {
				if probe == nil {
					continue
				}
				if probe.PeriodSeconds == 0 {
					probe.PeriodSeconds = 10
				}
				if probe.TimeoutSeconds == 0 {
					probe.TimeoutSeconds = 1
				}
				if probe.SuccessThreshold == 0 {
					probe.SuccessThreshold = 1
				}
				if probe.FailureThreshold == 0 {
					probe.FailureThreshold = 3
				}
			}
		}
	}
}

// normalizedStageJobSpec removes only verified API-generated Job identity.
// Every other spec field, including Pod metadata, remains part of comparison.
func normalizedStageJobSpec(job *batchv1.Job) (*batchv1.JobSpec, error) {
	spec := job.Spec.DeepCopy()
	if job.UID == "" {
		return spec, nil
	}
	selector := spec.Selector
	if selector == nil || len(selector.MatchExpressions) != 0 || len(selector.MatchLabels) != 1 || selector.MatchLabels["batch.kubernetes.io/controller-uid"] != string(job.UID) {
		return nil, fmt.Errorf("stage Job selector does not bind observed UID")
	}
	for name, want := range map[string]string{"controller-uid": string(job.UID), "batch.kubernetes.io/controller-uid": string(job.UID), "job-name": job.Name, "batch.kubernetes.io/job-name": job.Name} {
		if spec.Template.Labels[name] != want {
			return nil, fmt.Errorf("stage Job generated Pod identity changed")
		}
		delete(spec.Template.Labels, name)
	}
	spec.Selector = nil
	return spec, nil
}

// checkStagePlannerJobSpec reconstructs from verified input and current config,
// preserving the actual token. It performs no API writes or credential renewal.
// Caller still owns admission authority and fences Stage/Project/Job versions.
func (r *StageReconciler) checkStagePlannerJobSpec(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput, pvc string, job *batchv1.Job) error {
	if err := r.checkStagePlannerJobToken(scope, input, job); err != nil {
		return err
	}
	if err := r.jobAuthority().checkStageJobCredentials(ctx, project, job); err != nil {
		return err
	}
	envelope, err := stageJobEnvelope(job)
	if err != nil {
		return err
	}
	refs, err := r.jobAuthority().stageCredentialRefsForProvider(ctx, project, input.Provider)
	if err != nil {
		return err
	}
	expectedScope := scope.DeepCopy()
	expectedScope.Status.PlannerExecution.State = stageExecutionRequested
	expectedScope.Status.PlannerExecution.JobUID = ""
	expected, err := r.stagePlannerJobWithToken(expectedScope, project, input, refs[1].UID, pvc, envelope.SignedToken)
	if err != nil {
		return err
	}
	if err := r.bindStagePlannerJobCredentials(ctx, expectedScope, project, expected); err != nil {
		return err
	}
	if err := r.jobAuthority().bindStageJobWorkspace(ctx, expected, pvc); err != nil {
		return err
	}
	actualSpec, err := normalizedStageJobSpec(job)
	if err != nil {
		return err
	}
	if job.Name != expected.Name || job.Namespace != expected.Namespace || !apiequality.Semantic.DeepEqual(job.OwnerReferences, expected.OwnerReferences) || !apiequality.Semantic.DeepEqual(job.Labels, expected.Labels) || !apiequality.Semantic.DeepEqual(job.Annotations, expected.Annotations) || !apiequality.Semantic.DeepEqual(actualSpec, &expected.Spec) {
		return fmt.Errorf("stage Job differs from authorized execution specification")
	}
	return nil
}
