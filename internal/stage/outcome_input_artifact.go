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
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const outcomeCheckInputPath = "stage-outcome-input.json"

// NewOutcomeCheckInput verifies current accepted children and copies a pinned
// independent runtime. Callers must hold the original Project Lease and repeat
// admission gates before persisting input, intent, reservation or a Job.
func NewOutcomeCheckInput(ctx context.Context, reader client.Reader, repo *gogit.Repository, scope *tidev1.Stage, provider dispatch.ProviderSpec, image string, caps dispatch.Caps) (*OutcomeCheckInput, error) {
	ctx = nativeAcceptanceContext(ctx, repo)
	subject, err := ReadOutcomeSubject(ctx, reader, repo, scope)
	if err != nil {
		return nil, err
	}
	raw, err := encodeOutcomeCheckInput(&OutcomeCheckInput{Version: 1, Subject: subject, Provider: provider, Image: image, Caps: caps})
	if err != nil {
		return nil, err
	}
	return DecodeOutcomeCheckInput(raw)
}

// OutcomeInputCheck receives the read-only Git observation for one publication
// check. It must return before the observation is fenced and must not retain it.
type OutcomeInputCheck func(context.Context, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput) error

// OutcomeCheckInputWriter retains exact input before financial or worker
// admission. Check must fence runtime configuration, all holds and Lease
// ownership. Current child acceptance and Git tip are re-read at each boundary.
type OutcomeCheckInputWriter struct {
	Reader                  client.Reader
	Repository              *gogit.Repository
	AuthorName, AuthorEmail string
	Check                   OutcomeInputCheck
}

func (w OutcomeCheckInputWriter) Persist(ctx context.Context, expected *tidev1.Stage, input *OutcomeCheckInput) (tidev1.StageArtifactRef, error) {
	empty := tidev1.StageArtifactRef{}
	if w.Reader == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return empty, fmt.Errorf("stage outcome input requires observed identity and authoritative checks")
	}
	raw, err := encodeOutcomeCheckInput(input)
	if err != nil {
		return empty, err
	}
	input, err = DecodeOutcomeCheckInput(raw)
	if err != nil {
		return empty, err
	}
	check := func() error { return w.check(ctx, expected, input) }
	if err := check(); err != nil {
		return empty, err
	}
	ref, err := w.persist(ctx, input, raw, check)
	if err != nil {
		return empty, err
	}
	if _, err := ReadOutcomeCheckInputArtifact(ctx, w.Repository, input.Subject.Stage, ref); err != nil {
		return empty, err
	}
	if err := check(); err != nil {
		return empty, err
	}
	return ref, nil
}

func (w OutcomeCheckInputWriter) check(ctx context.Context, expected *tidev1.Stage, input *OutcomeCheckInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var current tidev1.Stage
	if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.Namespace != input.Subject.Namespace || current.Name != input.Subject.Stage.Name || string(current.UID) != input.Subject.Stage.UID {
		return fmt.Errorf("stage changed during outcome input publication")
	}
	if err := FenceVersion("stage changed during outcome input publication", expected, &current, true); err != nil {
		return err
	}
	raw, err := encodeOutcomeCheckInput(input)
	if err != nil {
		return err
	}
	copy, err := DecodeOutcomeCheckInput(raw)
	if err != nil {
		return err
	}
	// Both checks still read live API authority. Share immutable evidence only
	// until the callback returns, then revalidate the objects and reference set.
	_, err = ObserveNativeRead(ctx, w.Repository, func(observed *gogit.Repository) (struct{}, error) {
		ctx := nativeAcceptanceContext(ctx, observed)
		actual, err := ReadOutcomeSubject(ctx, w.Reader, observed, &current)
		if err != nil {
			return struct{}{}, err
		}
		if !reflect.DeepEqual(actual, input.Subject) {
			return struct{}{}, fmt.Errorf("stage outcome subject changed during input publication")
		}
		return struct{}{}, w.Check(ctx, observed, current.DeepCopy(), copy)
	})
	return err
}

func outcomeCheckInputReference(owner, digest string) plumbing.ReferenceName {
	uid := sha256.Sum256([]byte(owner))
	return plumbing.ReferenceName(fmt.Sprintf("refs/tide/stage-outcome-inputs/%x/%s", uid, digest))
}

func (w OutcomeCheckInputWriter) persist(ctx context.Context, input *OutcomeCheckInput, raw []byte, check func() error) (tidev1.StageArtifactRef, error) {
	empty := tidev1.StageArtifactRef{}
	digest := plannerInputDigest(raw)
	reference := outcomeCheckInputReference(input.Subject.Stage.UID, digest)
	retained, err := w.Repository.Reference(reference, false)
	if err == nil {
		ref := tidev1.StageArtifactRef{Path: outcomeCheckInputPath, Commit: retained.Hash().String(), SHA256: digest, SourceUID: input.Subject.Stage.UID}
		stored, err := ReadOutcomeCheckInputArtifact(ctx, w.Repository, input.Subject.Stage, ref)
		if err != nil {
			return empty, err
		}
		actual, err := encodeOutcomeCheckInput(stored)
		if err != nil || !bytes.Equal(actual, raw) {
			return empty, fmt.Errorf("retained Stage outcome input differs from exact snapshot")
		}
		return ref, check()
	}
	if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return empty, err
	}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return empty, fmt.Errorf("stage outcome input requires valid author identity")
	}
	base, err := w.Repository.CommitObject(plumbing.NewHash(input.Subject.BaseCommit))
	if err != nil {
		return empty, err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{outcomeCheckInputPath: raw})
	if err != nil {
		return empty, err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return empty, err
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: []plumbing.Hash{base.Hash}, Message: "tide: Stage outcome input " + digest + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return empty, err
	}
	hashes = append(hashes, treeHash, hash)
	if err := shareRootArtifactDirectories(ctx, w.Repository, reference, hashes...); err != nil {
		return empty, err
	}
	if err := check(); err != nil {
		return empty, err
	}
	if err := retainRootArtifact(ctx, w.Repository, reference, hash); err != nil {
		return empty, err
	}
	return tidev1.StageArtifactRef{Path: outcomeCheckInputPath, Commit: hash.String(), SHA256: digest, SourceUID: input.Subject.Stage.UID}, nil
}

// ReadOutcomeCheckInputArtifact reads historical input without new-work gates.
// It verifies direct retention, exact bytes, commit lineage, sealed manifest,
// every accepted child and retained authored evidence. It supplies no current
// acceptance, dispatch or financial authority.
func ReadOutcomeCheckInputArtifact(ctx context.Context, repo *gogit.Repository, owner tidev1.ScopeRef, ref tidev1.StageArtifactRef) (*OutcomeCheckInput, error) {
	ctx = nativeAcceptanceContext(ctx, repo)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, reads := withAcceptanceReads(ctx)
	return observeNativeRead(ctx, repo, func(observed *gogit.Repository) (*OutcomeCheckInput, error) {
		if observed == nil {
			return readObservedOutcomeCheckInputArtifact(ctx, observed, owner, ref)
		}
		var state *nativeObservation
		if scoped, ok := observed.Storer.(interface{ nativeObjectObservation() *nativeObservation }); ok {
			state = scoped.nativeObjectObservation()
		}
		historicalPath, _ := ctx.Value(acceptancePathKey{}).([]string)
		currentPath, _ := ctx.Value(currentAcceptancePathKey{}).([]string)
		// A proof validates a particular recursive path and receipt inventory.
		// Reuse in another context would skip its cycle, depth or conflict checks.
		key := nativeInputObservationKey{owner: owner, artifact: ref, reads: reads, historicalPath: fmt.Sprintf("%q", historicalPath), currentPath: fmt.Sprintf("%q", currentPath)}
		if state != nil && !state.exhausted {
			if cached, ok := state.inputs[key]; ok {
				return DecodeOutcomeCheckInput(cached)
			}
		}
		input, err := readObservedOutcomeCheckInputArtifact(ctx, observed, owner, ref)
		if err != nil {
			return nil, err
		}
		if state != nil && !state.exhausted {
			raw, err := canonicalJSON(input)
			if err != nil {
				return nil, err
			}
			if len(state.inputs)+len(state.acceptances) < nativeObservationObjectLimit && state.bytes+int64(len(raw)) <= nativeObservationByteLimit {
				state.inputs[key] = raw
				state.bytes += int64(len(raw))
			}
		}
		return input, nil
	})
}

func readObservedOutcomeCheckInputArtifact(ctx context.Context, repo *gogit.Repository, owner tidev1.ScopeRef, ref tidev1.StageArtifactRef) (*OutcomeCheckInput, error) {
	ctx, _ = withAcceptanceReads(ctx)
	if repo == nil || owner.Kind != kindStage || ref.SourceUID != owner.UID || ref.Path != outcomeCheckInputPath || ref.ExecutionID != "" {
		return nil, fmt.Errorf("invalid Stage outcome input artifact binding")
	}
	retained, err := repo.Reference(outcomeCheckInputReference(owner.UID, ref.SHA256), false)
	if err != nil {
		return nil, err
	}
	if retained.Type() != plumbing.HashReference || retained.Hash().String() != ref.Commit {
		return nil, fmt.Errorf("stage outcome input differs from retained private reference")
	}
	raw, err := ReadGitManifest(ctx, repo, ref, nil)
	if err != nil {
		return nil, err
	}
	input, err := DecodeOutcomeCheckInput(raw)
	if err != nil {
		return nil, err
	}
	if input.Subject.Stage != owner {
		return nil, fmt.Errorf("stage outcome input owner changed")
	}
	commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
	if err != nil {
		return nil, err
	}
	if len(commit.ParentHashes) != 1 || commit.ParentHashes[0].String() != input.Subject.BaseCommit {
		return nil, fmt.Errorf("stage outcome input has different integration lineage")
	}
	if err := validateRetainedOutcomeSubject(ctx, repo, input.Subject); err != nil {
		return nil, err
	}
	return input, nil
}

func outcomeSubjectStage(subject *OutcomeSubject) *tidev1.Stage {
	s := subject.Scope
	return &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: subject.Namespace, Name: subject.Stage.Name, UID: types.UID(subject.Stage.UID)}, Spec: tidev1.StageSpec{ProjectRef: s.ProjectRef, ParentRef: s.ParentRef, ParentAdmission: s.ParentAdmission, Goal: s.Goal, ContextRefs: s.ContextRefs, PlanningPrerequisites: s.PlanningPrerequisites, ExecutionDependencies: s.ExecutionDependencies, Plan: s.PriorPlan, Budget: s.Budget, Concurrency: s.Concurrency}}
}

func validateRetainedOutcomeSubject(ctx context.Context, repo *gogit.Repository, subject *OutcomeSubject) error {
	if err := validateOutcomeSubject(subject); err != nil {
		return err
	}
	plan := subject.Scope.PriorPlan
	if subject.Replacement != nil {
		if _, err := retainedReplacementProposal(ctx, repo, subject); err != nil {
			return err
		}
	} else if plan.Artifact.SourceUID == subject.Scope.ProjectRef.UID {
		if err := verifySuppliedLineage(ctx, repo, subject.Scope.ProjectRef.UID, subject.BaseCommit, subject.BaseCommit, plan); err != nil {
			return err
		}
	}
	if _, err := ReadRetainedArtifact(ctx, repo, subject.Scope.PriorPlan.Artifact); err != nil {
		return err
	}
	raw, err := ReadGitManifest(ctx, repo, subject.Scope.PriorPlan.ChildrenManifest, nil)
	if err != nil {
		return err
	}
	for _, child := range subject.Children {
		if err := validateRetainedOutcomeChild(ctx, repo, subject, child); err != nil {
			return err
		}
		if err := requireCommitContains(ctx, repo, subject.BaseCommit, child.IntegratedCommit); err != nil {
			return err
		}
	}
	if err := validateRetainedOutcomeManifest(subject, raw); err != nil {
		return err
	}
	for _, evidence := range subject.Evidence {
		raw, err := ReadRetainedArtifact(ctx, repo, evidence.Artifact)
		if err != nil {
			return err
		}
		if !bytes.Equal(raw, evidence.Bytes) {
			return fmt.Errorf("stage outcome retained evidence bytes changed")
		}
	}
	return nil
}

// ReadOutcomeExecutionInput retains original ancestry for completion/accounting
// after mutable plan changes or holds. Current new-work checks remain separate.
func ReadOutcomeExecutionInput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*OutcomeCheckInput, error) {
	if scope == nil || scope.Status.VerificationExecution == nil {
		return nil, fmt.Errorf("stage outcome input requires its independent receipt")
	}
	e := scope.Status.VerificationExecution
	if err := validateOutcomeExecution(scope, e); err != nil {
		return nil, err
	}
	input, err := ReadOutcomeCheckInputArtifact(ctx, repo, tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, e.Input)
	if err != nil {
		return nil, err
	}
	if err := validateOutcomeExecutionInputBinding(scope, input); err != nil {
		return nil, err
	}
	return input, nil
}

// Validate the receipt against a freshly authenticated input. This performs no
// native read or caching: callers must first read the original input and all its
// child proofs at their own boundary. Avoid recursively rereading that same tree
// just to check its execution binding within the boundary.
func validateOutcomeExecutionInputBinding(scope *tidev1.Stage, input *OutcomeCheckInput) error {
	if scope == nil || scope.Status.VerificationExecution == nil || input == nil || input.Subject == nil {
		return fmt.Errorf("stage outcome input requires its independent receipt")
	}
	e := scope.Status.VerificationExecution
	if err := validateOutcomeExecution(scope, e); err != nil {
		return err
	}
	owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	if input.Subject.Stage != owner || input.Subject.Namespace != scope.Namespace || input.Subject.Scope.ProjectRef != scope.Spec.ProjectRef || input.Subject.Scope.ParentRef != scope.Spec.ParentRef || input.Subject.Scope.ParentAdmission != scope.Spec.ParentAdmission {
		return fmt.Errorf("stage outcome receipt belongs to another original membership")
	}
	_, err := input.Envelope(e)
	return err
}
