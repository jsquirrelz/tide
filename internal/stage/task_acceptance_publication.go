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

package stage

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TaskAcceptancePublisher promotes an independently checked checkpoint before
// retaining acceptance. The Writer's authority callback must authenticate the
// original Project Lease and stopped independent check Job. Publication neither
// executes checks nor marks a Task or Stage successful.
type TaskAcceptancePublisher struct {
	Writer TaskAcceptanceWriter
}

// ErrTaskIntegrationHeadChanged requires a new independent check before
// publishing a different combined tree. It never authorizes branch movement.
var ErrTaskIntegrationHeadChanged = errors.New("project integration head changed; checkpoint requires new independent checks")

// Ensure recovers a lost promotion/retention response without moving an unrelated
// branch head. A published checkpoint alone never supplies accepted work.
func (p TaskAcceptancePublisher) Ensure(ctx context.Context, expected *tidev1.Task, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) (*tidev1.StageArtifactRef, error) {
	w := p.Writer
	if err := w.validateConfiguration(expected); err != nil {
		return nil, err
	}
	expected = expected.DeepCopy()
	raw, err := canonicalJSON(&TaskAcceptance{Version: 1, Tidepool: w.Tidepool, Namespace: expected.Namespace, Project: *expected.Spec.ProjectRef, Task: tidev1.ScopeRef{Kind: kindTask, Name: expected.Name, UID: string(expected.UID)}, Execution: *expected.Status.StageExecution.DeepCopy(), Integration: integration, Verification: verification})
	if err != nil {
		return nil, err
	}
	record, err := decodeTaskAcceptance(raw)
	if err != nil {
		return nil, err
	}
	check := func() (*TaskInput, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var current tidev1.Task
		if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
			return nil, err
		}
		if err := FenceVersion("task changed during integration publication", expected, &current, true); err != nil {
			return nil, err
		}
		input, ancestry, err := verifyTaskAcceptanceMembership(ctx, w.Reader, w.Repository, &current, record)
		if err != nil {
			return nil, err
		}
		copy, err := decodeTaskAcceptance(raw)
		if err != nil {
			return nil, err
		}
		if err := w.Check(ctx, current.DeepCopy(), copy); err != nil {
			return nil, err
		}
		if err := fenceTaskApprovalAncestry(ctx, w.Reader, &current, ancestry); err != nil {
			return nil, err
		}
		return input, ctx.Err()
	}
	input, err := check()
	if err != nil {
		return nil, err
	}
	_, previous, err := ReadTaskAcceptance(ctx, w.Repository, record.Namespace, record.Project, record.Task, record.Execution.ID)
	if err == nil && !reflect.DeepEqual(previous, record) {
		return nil, fmt.Errorf("task acceptance conflicts with retained evidence")
	}
	if err != nil && !errors.Is(err, ErrTaskAcceptanceMissing) {
		return nil, err
	}
	if err := p.publish(ctx, input.Branch, record.Integration, check); err != nil {
		return nil, err
	}
	w.Tidepool = record.Tidepool
	return w.persist(ctx, expected, record.Integration, record.Verification)
}

func (p TaskAcceptancePublisher) publish(ctx context.Context, branchName string, integration TaskIntegrationEvidence, check func() (*TaskInput, error)) error {
	repo := p.Writer.Repository
	name := plumbing.NewBranchReferenceName(branchName)
	branch, err := repo.Reference(name, false)
	if err != nil {
		return err
	}
	if branch.Type() != plumbing.HashReference {
		return fmt.Errorf("task publication requires a direct Project integration branch")
	}
	if err := requireCommitContains(ctx, repo, branch.Hash().String(), integration.IntegratedCommit); err == nil {
		// A retry or later accepted descendant already contains this checkpoint.
		_, err := check()
		return err
	}
	if branch.Hash().String() != integration.BaseCommit {
		return ErrTaskIntegrationHeadChanged
	}
	if _, err := check(); err != nil {
		return err
	}
	if err := writeNative(ctx, repo, func() error {
		return repo.Storer.CheckAndSetReference(plumbing.NewHashReference(name, plumbing.NewHash(integration.IntegratedCommit)), branch)
	}); err != nil {
		return err
	}
	_, err = check()
	return err
}
