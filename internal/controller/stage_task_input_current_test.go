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
	"strings"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func assertCurrentStageTaskInput(ctx context.Context, repo *gogit.Repository, observed *tidev1.Task, input *stageadmission.TaskInput) {
	verified, err := stageadmission.VerifyCurrentTaskInput(ctx, k8sClient, repo, observed, input.Provider, input.Image, input.Caps)
	Expect(err).NotTo(HaveOccurred())
	Expect(verified).To(Equal(input))
	for _, mutation := range []string{"provider", "image", "caps", "receipt", "version"} {
		candidate := observed.DeepCopy()
		provider, image, caps := input.Provider, input.Image, input.Caps
		switch mutation {
		case "provider":
			provider.Model = "changed-model"
		case "image":
			image = "example.invalid/executor@sha256:" + strings.Repeat("b", 64)
		case "caps":
			caps.Iterations++
		case "receipt":
			candidate.Status.StageExecution.Input.SHA256 = strings.Repeat("f", 64)
		case "version":
			candidate.ResourceVersion = "outdated"
		}
		_, err := stageadmission.VerifyCurrentTaskInput(ctx, k8sClient, repo, candidate, provider, image, caps)
		Expect(err).To(HaveOccurred(), mutation)
	}

	var project tidev1.Project
	key := client.ObjectKey{Namespace: observed.Namespace, Name: observed.Spec.ProjectRef.Name}
	Expect(k8sClient.Get(ctx, key, &project)).To(Succeed())
	original := project.Status.Git
	project.Status.Git.BaseSHA = strings.Repeat("c", 40)
	project.Status.Git.BranchName = "changed-base"
	Expect(k8sClient.Status().Update(ctx, &project)).To(Succeed())
	_, err = stageadmission.VerifyCurrentTaskInput(ctx, k8sClient, repo, observed, input.Provider, input.Image, input.Caps)
	Expect(err).To(HaveOccurred())
	Expect(k8sClient.Get(ctx, key, &project)).To(Succeed())
	project.Status.Git = original
	Expect(k8sClient.Status().Update(ctx, &project)).To(Succeed())
	_, err = stageadmission.VerifyCurrentTaskInput(ctx, k8sClient, repo, observed, input.Provider, input.Image, input.Caps)
	Expect(err).NotTo(HaveOccurred())
}
