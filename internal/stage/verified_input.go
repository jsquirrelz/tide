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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// ReuseVerifiedInput lets the guards of one admission share a full input
// verification. Between two writes, the reservation, build, pre-create and
// intent guards of a dispatch each re-verify the same inputs; inside a read
// session their API reads already come from memory, so the repeated work only
// re-derives an answer from unchanged evidence.
//
// verify runs unless the same read session already returned success for an
// identical question: the same lane and caller objects equal byte for byte
// (resourceVersion included). A kept answer is reused only after fence, which
// must re-read the caller's API objects and fail when their current versions
// differ, and only while the native reference catalog is still the one read
// before that verification started; git objects are immutable, so the catalog
// fences every native read. A changed catalog verifies again in full. Any
// write the session sends drops every kept verification, and one that overlaps
// a write is not kept. Failures are never kept, and outside a session, or when
// the question or its answer cannot be fingerprinted exactly, verify always
// runs. Each caller receives its own copy of the answer.
//
// Callers include in objects every process-local input the verification
// reads, such as the reservation store version, since no API write fences it.
//
// The guards around a verification are not part of it: Lease checks, Job
// specification and endpoint capacity checks, and the activation window still
// run at every boundary.
func ReuseVerifiedInput[T any](ctx context.Context, repo *gogit.Repository, lane string, objects []any, fence func() error, verify func() (T, error)) (T, error) {
	session := readSessionFrom(ctx)
	if session == nil || fence == nil {
		return fencedVerification(ctx, verify)
	}
	key, ok := verificationKey(lane, objects)
	if !ok {
		return fencedVerification(ctx, verify)
	}
	session.mu.Lock()
	kept, found := session.verified[key]
	session.mu.Unlock()
	if found {
		var reused bool
		value, err := MeasureAdmission(ctx, "verify-reuse", func() (T, error) {
			var value T
			if err := fence(); err != nil {
				return value, err
			}
			if catalog, ok := nativeReferenceCatalog(ctx, repo); !ok || catalog != kept.catalog {
				return value, nil
			}
			reused = true
			return value, json.Unmarshal(kept.answer, &value)
		})
		if err == nil && reused {
			relyOnNativePass(ctx, repo)
		}
		if err != nil || reused {
			return value, err
		}
		session.mu.Lock()
		delete(session.verified, key)
		session.mu.Unlock()
	}
	catalog, ok := nativeReferenceCatalog(ctx, repo)
	if !ok {
		return fencedVerification(ctx, verify)
	}
	session.mu.Lock()
	writes := session.allWrites
	session.mu.Unlock()
	value, err := verify()
	if err == nil {
		err = fenceNativePass(ctx)
	}
	if err != nil {
		return value, err
	}
	answer, ok := exactVerificationEncoding(value)
	if !ok {
		return value, nil
	}
	session.mu.Lock()
	if session.allWrites == writes {
		session.verified[key] = verifiedAnswer{catalog: catalog, answer: answer}
	}
	session.mu.Unlock()
	return value, nil
}

// fencedVerification runs verify and then fences the native pass it read
// through, so a guard never vouches for evidence no fence has checked.
func fencedVerification[T any](ctx context.Context, verify func() (T, error)) (T, error) {
	value, err := verify()
	if err == nil {
		err = fenceNativePass(ctx)
	}
	return value, err
}

// verifiedAnswer is a kept verification: the reference catalog read before it
// started and the exact encoding of its answer.
type verifiedAnswer struct {
	catalog string
	answer  []byte
}

// exactVerificationEncoding keeps an answer only when decoding its encoding
// reproduces it, so a reused copy can never lose a field.
func exactVerificationEncoding[T any](value T) ([]byte, bool) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	var decoded T
	if err := json.Unmarshal(raw, &decoded); err != nil || !reflect.DeepEqual(value, decoded) {
		return nil, false
	}
	return raw, true
}

// verificationKey digests the lane and every caller object. An object that
// does not encode has no key.
func verificationKey(lane string, objects []any) (string, bool) {
	if lane == "" {
		return "", false
	}
	sum := sha256.New()
	_, _ = fmt.Fprintf(sum, "%q\x00", lane)
	for _, object := range objects {
		raw, err := json.Marshal(object)
		if err != nil {
			return "", false
		}
		_, _ = fmt.Fprintf(sum, "%T\x00%d\x00", object, len(raw))
		_, _ = sum.Write(raw)
	}
	return hex.EncodeToString(sum.Sum(nil)), true
}

// nativeReferenceCatalog digests every reference of the original storer, never
// a buffered observation view; inside a native pass, the pass's catalog of it.
// A missing repository or an oversized or unreadable catalog has no digest.
func nativeReferenceCatalog(ctx context.Context, repo *gogit.Repository) (string, bool) {
	if repo == nil {
		return "", false
	}
	if digest, ok, inPass := passReferenceCatalog(ctx, repo); inPass {
		return digest, ok
	}
	storer := repo.Storer
	for {
		scoped, ok := storer.(interface{ nativeObjectObservation() *nativeObservation })
		if !ok {
			break
		}
		storer = scoped.nativeObjectObservation().Storer
	}
	refs, within, err := nativeObservationReferences(ctx, storer)
	if err != nil || !within {
		return "", false
	}
	return digestReferences(refs), true
}

// digestReferences digests a catalog independent of its order.
func digestReferences(references map[plumbing.ReferenceName]*plumbing.Reference) string {
	refs := make([]string, 0, len(references))
	for _, ref := range references {
		target := ref.Hash().String()
		if ref.Type() == plumbing.SymbolicReference {
			target = "ref: " + ref.Target().String()
		}
		refs = append(refs, ref.Name().String()+" "+target)
	}
	slices.Sort(refs)
	sum := sha256.New()
	for _, ref := range refs {
		_, _ = fmt.Fprintf(sum, "%s\x00", ref)
	}
	return hex.EncodeToString(sum.Sum(nil))
}
