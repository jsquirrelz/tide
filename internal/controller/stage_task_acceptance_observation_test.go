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
	"errors"
	"fmt"

	billy "github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Count initial native traversals in the real API fixture. The counter retains
// filesystem access, so the final uncached authentication stays independent.
// Repeated observations must start new proofs, even with the same context.
func assertStageTaskAcceptedReadObservationAPI(ctx context.Context, r *TaskReconciler, task *tidev1.Task) {
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	Expect(err).NotTo(HaveOccurred())
	disk, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem })
	Expect(ok).To(BeTrue())
	counter := &outcomeDispatchObservationCounter{Storer: repo.Storer, fs: disk.Filesystem(), reads: make(map[plumbing.Hash]int)}
	counted := *repo
	counted.Storer = counter
	input := plumbing.NewHash(task.Status.StageCheckExecution.Input.Commit)
	for n := range 2 {
		before := counter.reads[input]
		Expect(r.observeStageTaskAcceptedCondition(ctx, &counted, task)).To(Succeed())
		reads := counter.reads[input] - before
		_, err := fmt.Fprintf(GinkgoWriter, "accepted Task observation %d: initial independent-input commit reads=%d\n", n+1, reads)
		Expect(err).NotTo(HaveOccurred())
		Expect(reads).To(Equal(1), "one synchronous accepted observation must share its immutable input proof; a later observation must reread it")
	}
	// An API read changes the catalog after the first independent-input proof.
	// Separate inner observations could each succeed against different catalogs;
	// the encompassing read must reject the change before returning acceptance.
	reader := r.Deps.CompletionReader
	defer func() { r.Deps.CompletionReader = reader }()
	reference := plumbing.ReferenceName("refs/tide/observation/accepted-task-boundary")
	before := counter.reads[input]
	fired := false
	r.Deps.CompletionReader = &stageTaskAcceptanceReadFault{Reader: reader, get: func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if _, taskRead := obj.(*tidev1.Task); taskRead && !fired && counter.reads[input] > before {
			fired = true
			if err := repo.Storer.SetReference(plumbing.NewHashReference(reference, input)); err != nil {
				return err
			}
		}
		return reader.Get(ctx, key, obj, opts...)
	}}
	err = r.observeStageTaskAcceptedCondition(ctx, &counted, task)
	r.Deps.CompletionReader = reader
	Expect(repo.Storer.RemoveReference(reference)).To(Succeed())
	Expect(fired).To(BeTrue(), "fault must occur after retained input traversal")
	Expect(errors.Is(err, stageadmission.ErrNativeReferencesChanged)).To(BeTrue(), "one accepted observation must reject a changed native catalog: %v", err)
	Expect(r.observeStageTaskAcceptedCondition(ctx, &counted, task)).To(Succeed(), "another observation must start an independent current proof")
}
