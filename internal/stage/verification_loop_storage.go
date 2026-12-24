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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	tidegit "github.com/jsquirrelz/tide/pkg/git"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const verificationLoopReferencePrefix = "refs/tide/stage-verification-loops/"
const verificationLoopPath = "verification-loop.json"
const verificationLoopMaxBytes = 16 * 1024 * 1024

// ErrVerificationLoopMissing denotes absence of retained membership, not zero
// executions or permission to reconstruct membership from descendant charges.
var ErrVerificationLoopMissing = errors.New("stage verification loop membership absent")

type VerificationLoop struct {
	events     []VerificationLoopEvent
	artifacts  []tidev1.StageArtifactRef
	references map[plumbing.ReferenceName]plumbing.Hash
}

func verificationLoopReference(stageUID, loopID string, sequence int) plumbing.ReferenceName {
	owner := sha256.Sum256([]byte(stageUID + "\x00" + loopID))
	slot := sha256.Sum256([]byte(strconv.Itoa(sequence)))
	return plumbing.ReferenceName(fmt.Sprintf("%s%x/%x", verificationLoopReferencePrefix, owner, slot))
}

func (w VerificationLoopWriter) Append(ctx context.Context, expected *tidev1.Stage, event *VerificationLoopEvent) (*tidev1.StageArtifactRef, error) {
	if w.Reader == nil || w.Repository == nil || w.Check == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" || event == nil {
		return nil, fmt.Errorf("verification loop requires observed Stage identity and original authority")
	}
	if !boundedText(w.AuthorName, 253) || !boundedText(w.AuthorEmail, 253) || strings.ContainsAny(w.AuthorName+w.AuthorEmail, "\r\n<>") {
		return nil, fmt.Errorf("verification loop requires valid author identity")
	}
	raw, err := canonicalJSON(event)
	if err != nil {
		return nil, err
	}
	event, err = decodeVerificationLoopEvent(raw)
	if err != nil {
		return nil, err
	}
	loop, err := ReadVerificationLoop(ctx, w.Repository, event.Namespace, event.Project, event.Stage, event.LoopID)
	if err != nil && !errors.Is(err, ErrVerificationLoopMissing) {
		return nil, err
	}
	if loop == nil {
		refs, err := scanSettlementReferences(ctx, w.Repository, 4096, verificationLoopReferencePrefix)
		if err != nil {
			return nil, err
		}
		loop = &VerificationLoop{references: refs}
	}
	if event.Sequence <= len(loop.events) {
		if !reflect.DeepEqual(loop.events[event.Sequence-1], *event) {
			return nil, fmt.Errorf("verification loop sequence conflicts with retained member")
		}
		ref := loop.artifacts[event.Sequence-1]
		if err := w.check(ctx, expected, event, loop, false); err != nil {
			return nil, err
		}
		return &ref, nil
	}
	if event.Sequence != len(loop.events)+1 {
		return nil, fmt.Errorf("verification loop cannot skip a sequence")
	}
	if err := validateVerificationLoopNext(ctx, w.Repository, loop, event); err != nil {
		return nil, err
	}
	check := func() error { return w.check(ctx, expected, event, loop, true) }
	if err := check(); err != nil {
		return nil, err
	}
	ref, err := w.retain(ctx, event, raw, check)
	if err != nil {
		return nil, err
	}
	saved, err := ReadVerificationLoop(ctx, w.Repository, event.Namespace, event.Project, event.Stage, event.LoopID)
	if err != nil {
		return nil, err
	}
	if len(saved.events) != event.Sequence || !reflect.DeepEqual(saved.events[event.Sequence-1], *event) {
		return nil, fmt.Errorf("verification loop readback changed")
	}
	if err := w.check(ctx, expected, event, saved, false); err != nil {
		return nil, err
	}
	return ref, nil
}

func (w VerificationLoopWriter) check(ctx context.Context, expected *tidev1.Stage, event *VerificationLoopEvent, loop *VerificationLoop, newMember bool) error {
	var current tidev1.Stage
	if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.Namespace != event.Namespace || current.Spec.ProjectRef != event.Project || event.Stage != (tidev1.ScopeRef{Kind: kindStage, Name: current.Name, UID: string(current.UID)}) {
		return fmt.Errorf("stage changed during verification loop retention")
	}
	if err := FenceVersion("stage changed during verification loop retention", expected, &current, true); err != nil {
		return err
	}
	source, err := verifyVerificationLoopSource(ctx, w.Reader, event, newMember)
	if err != nil {
		return err
	}
	if newMember {
		if err := verifyVerificationLoopNewMemberAbsence(ctx, w.Repository, event); err != nil {
			return err
		}
	}

	raw, err := canonicalJSON(event)
	if err != nil {
		return err
	}
	copy, err := decodeVerificationLoopEvent(raw)
	if err != nil {
		return err
	}
	if err := w.Check(ctx, current.DeepCopy(), copy); err != nil {
		return err
	}
	fresh := source.DeepCopyObject().(client.Object)
	if err := w.Reader.Get(ctx, client.ObjectKeyFromObject(source), fresh); err != nil {
		return err
	}
	if err := FenceVersion("verification loop source changed during authority check", source, fresh, true); err != nil {
		return err
	}
	if newMember {
		if err := verifyVerificationLoopNewMemberAbsence(ctx, w.Repository, event); err != nil {
			return err
		}
	}
	return loop.Check(ctx, w.Repository)
}

func (w VerificationLoopWriter) retain(ctx context.Context, event *VerificationLoopEvent, raw []byte, check func() error) (*tidev1.StageArtifactRef, error) {
	base, err := w.Repository.CommitObject(plumbing.NewHash(event.Member.Input.Commit))
	if err != nil {
		return nil, err
	}
	tree, hashes, err := storePlannerFiles(ctx, w.Repository, map[string][]byte{verificationLoopPath: raw})
	if err != nil {
		return nil, err
	}
	treeHash, err := storeRootObject(ctx, w.Repository, tree)
	if err != nil {
		return nil, err
	}
	parents := []plumbing.Hash{base.Hash}
	if event.Previous != nil {
		parents = []plumbing.Hash{plumbing.NewHash(event.Previous.Commit), base.Hash}
	}
	signature := object.Signature{Name: w.AuthorName, Email: w.AuthorEmail, When: base.Committer.When}
	commit := &object.Commit{Author: signature, Committer: signature, TreeHash: treeHash, ParentHashes: parents, Message: "tide: Stage verification loop " + event.LoopID + " member " + strconv.Itoa(event.Sequence) + "\n"}
	hash, err := storeRootObject(ctx, w.Repository, commit)
	if err != nil {
		return nil, err
	}
	name := verificationLoopReference(event.Stage.UID, event.LoopID, event.Sequence)
	hashes = append(hashes, treeHash, hash)
	if err := shareRootArtifactDirectories(ctx, w.Repository, name, hashes...); err != nil {
		return nil, err
	}
	if err := check(); err != nil {
		return nil, err
	}
	root, err := taskSettlementReferenceRoot(w.Repository)
	if err != nil {
		return nil, err
	}
	path := root.Name()
	if err := root.Close(); err != nil {
		return nil, err
	}
	if err := writeNative(ctx, w.Repository, func() error {
		return tidegit.RetainStageVerificationLoopEvent(ctx, path, event.Stage.UID, event.LoopID, event.Sequence, hash.String())
	}); err != nil {
		return nil, err
	}
	return &tidev1.StageArtifactRef{Path: verificationLoopPath, Commit: hash.String(), SHA256: plannerInputDigest(raw), SourceUID: event.Stage.UID, ExecutionID: event.LoopID}, nil
}

// ReadVerificationLoop reads a bounded, gap-free immutable sequence. It verifies
// exact retained inputs and repair associations without live mutable status.
func ReadVerificationLoop(ctx context.Context, repo *gogit.Repository, namespace string, project, stage tidev1.ScopeRef, loopID string) (*VerificationLoop, error) {
	if repo == nil || !boundedText(namespace, 63) || !validPlannerSettlementProject(project) || stage.Kind != kindStage || !validBoundScope(stage) || !validVerificationLoopID(loopID) {
		return nil, fmt.Errorf("invalid verification loop identity")
	}
	return observeNativeRead(ctx, repo, func(view *gogit.Repository) (*VerificationLoop, error) {
		return readVerificationLoop(ctx, view, namespace, project, stage, loopID)
	})
}

func readVerificationLoop(ctx context.Context, repo *gogit.Repository, namespace string, project, stage tidev1.ScopeRef, loopID string) (*VerificationLoop, error) {
	refs, err := scanSettlementReferences(ctx, repo, 4096, verificationLoopReferencePrefix)
	if err != nil {
		return nil, err
	}
	loop := &VerificationLoop{references: refs}
	ownerPrefix := strings.TrimSuffix(verificationLoopReference(stage.UID, loopID, 1).String(), fmt.Sprintf("%x", sha256.Sum256([]byte("1"))))
	var events []VerificationLoopEvent
	artifacts := map[int]tidev1.StageArtifactRef{}
	total := 0
	for name, hash := range refs {
		if !strings.HasPrefix(name.String(), ownerPrefix) {
			continue
		}
		ref, event, size, err := readVerificationLoopEvent(ctx, repo, plumbing.NewHashReference(name, hash))
		if err != nil {
			return nil, err
		}
		total += size
		if total > verificationLoopMaxBytes {
			return nil, fmt.Errorf("verification loop exceeds aggregate byte bound")
		}
		if event.Namespace != namespace || event.Project != project || event.Stage != stage || event.LoopID != loopID {
			return nil, fmt.Errorf("verification loop original ownership changed")
		}
		if _, exists := artifacts[event.Sequence]; exists {
			return nil, fmt.Errorf("verification loop duplicate sequence")
		}
		artifacts[event.Sequence] = *ref
		events = append(events, *event)
	}
	if len(events) == 0 {
		return nil, ErrVerificationLoopMissing
	}
	slices.SortFunc(events, func(a, b VerificationLoopEvent) int { return a.Sequence - b.Sequence })
	var replay verificationLoopReplay
	for i := range events {
		event := &events[i]
		if event.Sequence != i+1 {
			return nil, fmt.Errorf("verification loop sequence is incomplete")
		}
		if view, ok := repo.Storer.(interface{ nativeObjectObservation() *nativeObservation }); !ok || !view.nativeObjectObservation().active || view.nativeObjectObservation().exhausted {
			replay = verificationLoopReplay{}
		}
		if err := replay.validateNext(ctx, repo, loop, event); err != nil {
			return nil, err
		}
		loop.events = append(loop.events, *event)
		loop.artifacts = append(loop.artifacts, artifacts[event.Sequence])
	}
	return loop, loop.Check(ctx, repo)
}

func (l *VerificationLoop) Check(ctx context.Context, repo *gogit.Repository) error {
	if l == nil || l.references == nil {
		return fmt.Errorf("verification loop observation is not initialized")
	}
	refs, err := scanSettlementReferences(ctx, repo, 4096, verificationLoopReferencePrefix)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(l.references, refs) {
		return fmt.Errorf("verification loop inventory changed")
	}
	return nil
}

func decodeVerificationLoopEvent(raw []byte) (*VerificationLoopEvent, error) {
	if len(raw) > plannerInputMaxBytes || !utf8.Valid(raw) {
		return nil, fmt.Errorf("invalid verification loop encoding or size")
	}
	manifestFieldsErr, manifestJSONErr := inspectManifestJSON(raw, reflect.TypeFor[VerificationLoopEvent]())
	if err := manifestJSONErr; err != nil {
		return nil, err
	}
	var event VerificationLoopEvent
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&event); err != nil {
		return nil, err
	}
	var extra any
	if err := d.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("verification loop has trailing JSON data")
	}
	if err := manifestFieldsErr; err != nil {
		return nil, err
	}
	if err := validateVerificationLoopEvent(&event); err != nil {
		return nil, err
	}
	// Version 1 receipts have one producer encoding. In particular, an absent
	// predecessor or repair association cannot be replaced with an explicit null.
	canonical, err := canonicalJSON(&event)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(raw, canonical) {
		return nil, fmt.Errorf("verification loop receipt is not canonical")
	}
	return &event, nil
}

func readVerificationLoopEvent(ctx context.Context, repo *gogit.Repository, retained *plumbing.Reference) (*tidev1.StageArtifactRef, *VerificationLoopEvent, int, error) {
	commit, err := repo.CommitObject(retained.Hash())
	if err != nil {
		return nil, nil, 0, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, nil, 0, err
	}
	if len(tree.Entries) != 1 || tree.Entries[0].Name != verificationLoopPath || tree.Entries[0].Mode != filemode.Regular {
		return nil, nil, 0, fmt.Errorf("verification loop tree is not its sole regular receipt")
	}
	file, err := commit.File(verificationLoopPath)
	if err != nil {
		return nil, nil, 0, err
	}
	if file.Size < 0 || file.Size > plannerInputMaxBytes {
		return nil, nil, 0, fmt.Errorf("verification loop exceeds per-event byte bound")
	}
	reader, err := file.Reader()
	if err != nil {
		return nil, nil, 0, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(reader, plannerInputMaxBytes+1))
	if err := errors.Join(readErr, reader.Close()); err != nil {
		return nil, nil, 0, err
	}
	if int64(len(raw)) != file.Size {
		return nil, nil, 0, fmt.Errorf("verification loop blob changed size")
	}
	event, err := decodeVerificationLoopEvent(raw)
	if err != nil {
		return nil, nil, 0, err
	}
	if retained.Name() != verificationLoopReference(event.Stage.UID, event.LoopID, event.Sequence) {
		return nil, nil, 0, fmt.Errorf("verification loop reference identity changed")
	}
	parents := []plumbing.Hash{plumbing.NewHash(event.Member.Input.Commit)}
	if event.Previous != nil {
		parents = []plumbing.Hash{plumbing.NewHash(event.Previous.Commit), plumbing.NewHash(event.Member.Input.Commit)}
	}
	if !reflect.DeepEqual(commit.ParentHashes, parents) {
		return nil, nil, 0, fmt.Errorf("verification loop predecessor or input lineage changed")
	}
	ref := &tidev1.StageArtifactRef{Path: verificationLoopPath, Commit: commit.Hash.String(), SHA256: plannerInputDigest(raw), SourceUID: event.Stage.UID, ExecutionID: event.LoopID}
	return ref, event, len(raw), ctx.Err()
}
