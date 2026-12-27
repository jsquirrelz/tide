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
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os/exec"
	"reflect"
	"sort"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/credproxy"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Invoked by the real API/Git root-admission fixture after durable reservation.
func assertStagePlannerJobContract(r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput, pvc, repoPath string) {
	r.Deps.SigningKey = []byte(strings.Repeat("k", 32))
	ctx := context.Background()
	signing := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: stageSigningSecret, Namespace: project.Namespace}, Data: map[string][]byte{stageSigningKey: r.Deps.SigningKey}}
	provider := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{GenerateName: "stage-provider-", Namespace: project.Namespace}, Data: map[string][]byte{"ANTHROPIC_API_KEY": []byte("fixture-value")}}
	Expect(k8sClient.Create(ctx, signing)).To(Succeed())
	defer func() { Expect(k8sClient.Delete(ctx, signing)).To(Succeed()) }()
	Expect(k8sClient.Create(ctx, provider)).To(Succeed())
	defer func() { Expect(k8sClient.Delete(ctx, provider)).To(Succeed()) }()
	project.Spec.ProviderSecretRef = provider.Name
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	r.Deps.CredproxyImage = "proxy:fixture"
	r.Deps.TidePushImage = "checkout:fixture"
	job, err := r.buildStagePlannerJobWithCredentials(ctx, scope, project, input, pvc)
	Expect(err).NotTo(HaveOccurred())
	Expect(r.jobAuthority().checkStageJobCredentials(ctx, project, job)).To(Succeed())
	assertStageJobStoredSpec(ctx, r, scope, project, input, pvc, job)
	provider.Data["ANTHROPIC_API_KEY"] = []byte("rotated-fixture-value")
	Expect(k8sClient.Update(ctx, provider)).To(Succeed())
	Expect(r.jobAuthority().checkStageJobCredentials(ctx, project, job)).To(HaveOccurred(), "retained Job must reject rotated Secret")
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(provider), provider)).To(Succeed())
	Expect(job.Name).To(Equal(scope.Status.PlannerExecution.ID))
	Expect(job.Spec.Suspend).NotTo(BeNil(), "unbound Stage Job must be suspended")
	Expect(*job.Spec.Suspend).To(BeTrue())
	Expect(metav1.IsControlledBy(job, scope)).To(BeTrue())
	Expect(job.Labels["tideproject.k8s/estimated-cost"]).To(Equal("250"))
	Expect(*job.Spec.ActiveDeadlineSeconds).To(Equal(int64(input.Caps.WallClockSeconds) + podjob.DefaultWallClockGraceSeconds))
	checkout, checkoutErr := pkggit.AddReadOnlyWorktree(repoPath, string(scope.UID)+"-"+scope.Status.PlannerExecution.ID, input.BaseCommit)
	Expect(checkoutErr).NotTo(HaveOccurred())
	head, headErr := exec.Command("git", "-C", checkout, "rev-parse", "HEAD").Output()
	Expect(headErr).NotTo(HaveOccurred())
	Expect(strings.TrimSpace(string(head))).To(Equal(input.BaseCommit))
	path := "/workspace/envelopes/" + string(scope.UID) + "-" + scope.Status.PlannerExecution.ID
	var envelope dispatch.EnvelopeIn
	carrier, carrierErr := podjob.EnvelopeCarrier(&job.Spec.Template.Spec)
	Expect(carrierErr).NotTo(HaveOccurred())
	Expect(carrier.Name).To(Equal(podjob.ContainerNameSubagent), "the Stage worker writes its own envelope")
	for _, env := range carrier.Env {
		if env.Name == "ENVELOPE_IN_B64" {
			raw, decodeErr := base64.StdEncoding.DecodeString(env.Value)
			Expect(decodeErr).NotTo(HaveOccurred())
			Expect(json.Unmarshal(raw, &envelope)).To(Succeed())
		}
	}
	for _, c := range job.Spec.Template.Spec.InitContainers {
		if c.Name == "worktree-checkout" {
			Expect(c.Args).To(ContainElement("--branch=" + input.BaseCommit))
		}
	}
	Expect(envelope.AttemptID).To(Equal(scope.Status.PlannerExecution.ID))
	Expect(envelope.SignedToken).NotTo(BeEmpty())
	tokenBytes, tokenErr := base64.RawURLEncoding.DecodeString(envelope.SignedToken)
	Expect(tokenErr).NotTo(HaveOccurred())
	Expect(int64(binary.BigEndian.Uint64(tokenBytes[16:24]))).To(BeNumerically(">=", time.Now().Unix()+*job.Spec.ActiveDeadlineSeconds+240), "Stage token must retain a bounded suspension window in addition to the full Job deadline")
	expectAttemptCaps(envelope.Caps, input.Caps, scope.Status.PlannerExecution.Reservation)
	assertStagePlannerTokenRecovery(r, scope, input, job)
	for _, c := range job.Spec.Template.Spec.Containers {
		if c.Name != podjob.ContainerNameSubagent {
			continue
		}
		Expect(c.Image).To(Equal(input.Image))
		Expect(*c.SecurityContext.ReadOnlyRootFilesystem).To(BeTrue())
		for _, mount := range c.VolumeMounts {
			if mount.MountPath == "/workspace" {
				Expect(mount.ReadOnly).To(BeTrue())
			}
			if mount.Name == podjob.VolumeProjectWorkspace && !mount.ReadOnly {
				Expect(mount.MountPath).To(Equal(path))
			}
		}
	}
	for _, mutate := range []func(*tidev1.Stage){
		func(s *tidev1.Stage) { s.Status.PlannerExecution.Reservation = nil },
		func(s *tidev1.Stage) { s.Status.PlannerExecution.ID = "different" },
		func(s *tidev1.Stage) { s.Status.PlannerExecution.JobUID = "already-bound" },
		func(s *tidev1.Stage) { s.Finalizers = nil },
	} {
		changed := scope.DeepCopy()
		mutate(changed)
		_, err := r.buildStagePlannerJob(changed, project, input, "secret-fixture-uid", pvc)
		Expect(err).To(HaveOccurred())
	}
}

func assertStagePlannerTokenRecovery(r *StageReconciler, scope *tidev1.Stage, input *stageadmission.PlannerInput, job *batchv1.Job) {
	before, err := json.Marshal(job)
	Expect(err).NotTo(HaveOccurred())
	Expect(r.checkStagePlannerJobToken(scope, input, job)).To(Succeed())
	Expect(r.checkStagePlannerJobToken(scope, input, job)).To(Succeed())
	after, err := json.Marshal(job)
	Expect(err).NotTo(HaveOccurred())
	Expect(bytes.Equal(after, before)).To(BeTrue(), "validation must not mutate the retained Job")
	for _, scenario := range []string{"short validity", "wrong owner", "changed prompt", "changed deadline", "different fallback", "duplicate fallback", "indirect envelope", "duplicate writer", "unknown field", "trailing data", "oversized"} {
		changed := job.DeepCopy()
		writer, err := podjob.EnvelopeCarrier(&changed.Spec.Template.Spec)
		Expect(err).NotTo(HaveOccurred())
		envelope, err := stageJobEnvelope(changed)
		Expect(err).NotTo(HaveOccurred())
		switch scenario {
		case "short validity", "wrong owner":
			uid, duration := string(scope.UID), time.Minute
			if scenario == "wrong owner" {
				uid = "other"
				duration = 24 * time.Hour
			}
			envelope.SignedToken, err = credproxy.Sign(r.Deps.SigningKey, uid, duration)
			Expect(err).NotTo(HaveOccurred())
		case "changed prompt":
			envelope.Prompt = "changed"
		case "changed deadline":
			changed.Spec.ActiveDeadlineSeconds = new(int64(1))
		case "different fallback", "duplicate fallback":
			main, err := stageJobContainer(changed.Spec.Template.Spec.Containers, podjob.ContainerNameSubagent)
			Expect(err).NotTo(HaveOccurred())
			if scenario == "duplicate fallback" {
				main.Env = append(main.Env, corev1.EnvVar{Name: "ANTHROPIC_AUTH_TOKEN", Value: envelope.SignedToken})
			} else {
				for i := range main.Env {
					if main.Env[i].Name == "ANTHROPIC_AUTH_TOKEN" {
						main.Env[i].Value = "different"
					}
				}
			}
		case "duplicate writer":
			changed.Spec.Template.Spec.InitContainers = append(changed.Spec.Template.Spec.InitContainers, *writer)
		}
		raw, err := json.Marshal(envelope)
		Expect(err).NotTo(HaveOccurred())
		if scenario == "unknown field" {
			raw = append([]byte(`{"unexpected":true,`), raw[1:]...)
		}
		if scenario == "trailing data" {
			raw = append(raw, []byte(` {}`)...)
		}
		for i := range writer.Env {
			if writer.Env[i].Name == "ENVELOPE_IN_B64" {
				writer.Env[i].Value = base64.StdEncoding.EncodeToString(raw)
				if scenario == "indirect envelope" {
					writer.Env[i].ValueFrom = &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.name"}}
				}
				if scenario == "oversized" {
					writer.Env[i].Value = strings.Repeat("a", 1024*1024+1)
				}
			}
		}
		Expect(r.checkStagePlannerJobToken(scope, input, changed)).To(HaveOccurred(), scenario)
	}
}

func assertStageJobStoredSpec(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput, pvc string, job *batchv1.Job) {
	actual := job.DeepCopy()
	Expect(k8sClient.Create(ctx, actual)).To(Succeed())
	defer func() {
		Expect(k8sClient.Delete(ctx, actual, client.Preconditions{UID: &actual.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
	}()
	a, _ := json.Marshal(job.Spec)
	normalized, err := normalizedStageJobSpec(actual)
	Expect(err).NotTo(HaveOccurred())
	b, _ := json.Marshal(normalized)
	var before, after any
	Expect(json.Unmarshal(a, &before)).To(Succeed())
	Expect(json.Unmarshal(b, &after)).To(Succeed())
	paths := stageSpecDifferencePaths("spec", before, after)
	sort.Strings(paths)
	Expect(paths).To(BeEmpty(), "stored Job differs from construction; only field paths are reported")
	Expect(r.checkStagePlannerJobSpec(ctx, scope, project, input, pvc, actual)).To(Succeed())
	beforeJob, err := json.Marshal(actual)
	Expect(err).NotTo(HaveOccurred())
	for _, scenario := range []string{"image", "command", "raw credentials", "privilege", "workspace write", "extra volume", "service account", "token mount", "host network", "resources", "sidecar args", "Pod metadata", "selector", "Job labels", "owner"} {
		changed := actual.DeepCopy()
		pod := &changed.Spec.Template.Spec
		switch scenario {
		case "image":
			pod.Containers[0].Image = "different:latest"
		case "command":
			pod.Containers[0].Command = []string{"different"}
		case "raw credentials":
			pod.Containers[0].EnvFrom = []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: project.Spec.ProviderSecretRef}}}}
		case "privilege":
			pod.Containers[0].SecurityContext.Privileged = new(true)
		case "workspace write":
			for i := range pod.Containers[0].VolumeMounts {
				pod.Containers[0].VolumeMounts[i].ReadOnly = false
			}
		case "extra volume":
			pod.Volumes = append(pod.Volumes, corev1.Volume{Name: "unexpected", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}})
		case "service account":
			pod.ServiceAccountName = "default"
		case "token mount":
			pod.AutomountServiceAccountToken = new(true)
		case "host network":
			pod.HostNetwork = true
		case "resources":
			pod.Containers[0].Resources.Limits = corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1")}
		case "sidecar args":
			proxy, err := stageJobContainer(pod.InitContainers, podjob.ContainerNameCredproxy)
			Expect(err).NotTo(HaveOccurred())
			proxy.Args = nil
		case "Pod metadata":
			changed.Spec.Template.Labels["unexpected"] = "true"
		case "selector":
			changed.Spec.Selector.MatchLabels["batch.kubernetes.io/controller-uid"] = "other"
		case "Job labels":
			changed.Labels["unexpected"] = "true"
		case "owner":
			changed.OwnerReferences[0].UID = "other"
		}
		Expect(r.checkStagePlannerJobSpec(ctx, scope, project, input, pvc, changed)).To(HaveOccurred(), scenario)
	}
	afterJob, err := json.Marshal(actual)
	Expect(err).NotTo(HaveOccurred())
	Expect(bytes.Equal(beforeJob, afterJob)).To(BeTrue(), "spec validation must not rewrite retained Job")
}

func stageSpecDifferencePaths(path string, a, b any) []string {
	if reflect.DeepEqual(a, b) {
		return nil
	}
	if left, ok := a.(map[string]any); ok {
		if right, ok := b.(map[string]any); ok {
			keys := map[string]bool{}
			for k := range left {
				keys[k] = true
			}
			for k := range right {
				keys[k] = true
			}
			var paths []string
			for key := range keys {
				paths = append(paths, stageSpecDifferencePaths(path+"."+key, left[key], right[key])...)
			}
			return paths
		}
	}
	if left, ok := a.([]any); ok {
		if right, ok := b.([]any); ok && len(left) == len(right) {
			var paths []string
			for i := range left {
				paths = append(paths, stageSpecDifferencePaths(fmt.Sprintf("%s[%d]", path, i), left[i], right[i])...)
			}
			return paths
		}
	}
	return []string{path}
}

// expectAttemptCaps compares a Job's caps with its retained input. Only what the
// attempt may spend comes from its reservation.
func expectAttemptCaps(got, retained dispatch.Caps, reservation *tidev1.StagePlannerReservation) {
	ExpectWithOffset(1, retained.CostCents).To(BeZero(), "a retained input must not carry one attempt's limit")
	if reservation.LimitCents != nil {
		retained.CostCents = *reservation.LimitCents
	}
	ExpectWithOffset(1, got).To(Equal(retained))
}
