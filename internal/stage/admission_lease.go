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
	"errors"
	"fmt"
	"math"
	"time"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	coordinationv1 "k8s.io/api/coordination/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var ErrAdmissionLeaseBusy = Wait("LeaseContended", time.Second, errors.New("project admission lease is held by another worker"))
var ErrAdmissionLeaseLost = errors.New("project admission lease ownership was lost")

// defaultAdmissionLeaseDuration is the duration every production participant uses.
const defaultAdmissionLeaseDuration = 30 * time.Second

// AdmissionLeaseStore coordinates cooperative admission writers per Project UID.
// Reader must bypass caches. Duration defaults to 30 seconds and must be a whole
// number of seconds between 5 and 300. Production participants require bounded
// clock skew and must renew before expiry. No background renewal is implicit.
// Lease checks cannot make subsequent cross-object writes atomic; pending intent,
// capacity accounting, parent version fences and dispatch seal checks still bind.
type AdmissionLeaseStore struct {
	Reader   client.Reader
	Writer   client.Writer
	Duration time.Duration
	Now      func() time.Time
}

// AdmissionLease pins both the Lease incarnation and its acquisition generation.
// A worker must use a unique holder nonce per logical acquisition. Retrying that
// nonce recovers a lost response; sharing it between workers defeats exclusion.
type AdmissionLease struct {
	store                   AdmissionLeaseStore
	namespace, name, holder string
	uid                     types.UID
	project                 tidev1alpha3.ScopeRef
	generation              int32
}

func admissionLeaseName(uid string) string {
	digest := sha256.Sum256([]byte(uid))
	return "stage-admission-" + hex.EncodeToString(digest[:])[:40]
}

func (s AdmissionLeaseStore) configuration() (AdmissionLeaseStore, int32, error) {
	if s.Reader == nil || s.Writer == nil {
		return s, 0, fmt.Errorf("admission lease requires direct reader and writer")
	}
	if s.Duration == 0 {
		s.Duration = defaultAdmissionLeaseDuration
	}
	if s.Duration < 5*time.Second || s.Duration > 300*time.Second || s.Duration%time.Second != 0 {
		return s, 0, fmt.Errorf("admission lease duration must be 5 through 300 whole seconds")
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	return s, int32(s.Duration / time.Second), nil
}

// Acquire creates, recovers or conditionally takes over an expired Lease.
// A lost create or takeover race is ErrAdmissionLeaseBusy: the other writer
// holds the Lease. Nothing is retried in place, and a lost API response is
// still an error.
func (s AdmissionLeaseStore) Acquire(ctx context.Context, expected *tidev1alpha3.Project, holder string) (*AdmissionLease, error) {
	return s.acquire(ctx, expected, holder, false)
}

// AcquireForCleanup uses the same exclusion domain for accounting cleanup.
// It permits an original Project that is deleting, but grants no authority to
// admit work. Cleanup must retain its own UID/version and accounting fences.
func (s AdmissionLeaseStore) AcquireForCleanup(ctx context.Context, expected *tidev1alpha3.Project, holder string) (*AdmissionLease, error) {
	return s.acquire(ctx, expected, holder, true)
}

func (s AdmissionLeaseStore) acquire(ctx context.Context, expected *tidev1alpha3.Project, holder string, cleanup bool) (*AdmissionLease, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	configured, seconds, err := s.configuration()
	if err != nil {
		return nil, err
	}
	s = configured
	if expected == nil || expected.Name == "" || expected.Namespace == "" || expected.UID == "" || !boundedText(holder, 128) {
		return nil, fmt.Errorf("project identity and unique admission holder nonce are required")
	}
	var project tidev1alpha3.Project
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &project); err != nil {
		return nil, err
	}
	if project.UID != expected.UID || project.Spec.TopologyMode.Effective() != tidev1alpha3.TopologyModeStages || (!cleanup && !project.DeletionTimestamp.IsZero()) {
		return nil, fmt.Errorf("admission lease requires current active Stage-mode Project")
	}
	key := client.ObjectKey{Namespace: project.Namespace, Name: admissionLeaseName(string(project.UID))}
	var current coordinationv1.Lease
	err = s.Reader.Get(ctx, key, &current)
	if apierrors.IsNotFound(err) {
		current = coordinationv1.Lease{ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: key.Namespace, OwnerReferences: []metav1.OwnerReference{{APIVersion: tidev1alpha3.GroupVersion.String(), Kind: kindProject, Name: project.Name, UID: project.UID, Controller: new(true), BlockOwnerDeletion: new(true)}}}}
		setLeaseClaim(&current, holder, seconds, 0, s.Now())
		if err := s.Writer.Create(ctx, &current); err != nil {
			return nil, leaseWriteRace(err)
		}
	} else {
		if err != nil {
			return nil, err
		}
		if err := s.claimExisting(ctx, &current, projectScope(&project), holder, seconds); err != nil {
			return nil, err
		}
	}
	if err := s.Reader.Get(ctx, key, &current); err != nil {
		return nil, err
	}
	return s.claim(&current, projectScope(&project), holder)
}

func setLeaseClaim(lease *coordinationv1.Lease, holder string, seconds, generation int32, now time.Time) {
	timestamp := metav1.NewMicroTime(now)
	lease.Spec.HolderIdentity = new(holder)
	lease.Spec.LeaseDurationSeconds = new(seconds)
	lease.Spec.AcquireTime, lease.Spec.RenewTime = &timestamp, timestamp.DeepCopy()
	lease.Spec.LeaseTransitions = new(generation)
}

func matchLeaseProject(lease *coordinationv1.Lease, project tidev1alpha3.ScopeRef) error {
	if !lease.DeletionTimestamp.IsZero() {
		return ErrAdmissionLeaseLost
	}
	if err := matchPendingOwner(lease, project); err != nil {
		return fmt.Errorf("admission lease ownership collision: %w", err)
	}
	return nil
}

func leaseExpired(lease *coordinationv1.Lease, now time.Time) (bool, error) {
	if lease.Spec.HolderIdentity == nil || *lease.Spec.HolderIdentity == "" {
		return true, nil
	}
	if lease.Spec.LeaseDurationSeconds == nil || *lease.Spec.LeaseDurationSeconds < 1 || lease.Spec.RenewTime == nil {
		return false, fmt.Errorf("held admission lease has invalid expiry metadata")
	}
	return !now.Before(lease.Spec.RenewTime.Add(time.Duration(*lease.Spec.LeaseDurationSeconds) * time.Second)), nil
}

func (s AdmissionLeaseStore) claim(current *coordinationv1.Lease, project tidev1alpha3.ScopeRef, holder string) (*AdmissionLease, error) {
	if err := matchLeaseProject(current, project); err != nil {
		return nil, err
	}
	expired, err := leaseExpired(current, s.Now())
	if err != nil {
		return nil, err
	}
	if expired || current.UID == "" || current.ResourceVersion == "" || current.Spec.HolderIdentity == nil || *current.Spec.HolderIdentity != holder || current.Spec.LeaseTransitions == nil {
		return nil, ErrAdmissionLeaseLost
	}
	return &AdmissionLease{store: s, namespace: current.Namespace, name: current.Name, uid: current.UID, project: project, holder: holder, generation: *current.Spec.LeaseTransitions}, nil
}

func (l *AdmissionLease) read(ctx context.Context) (*coordinationv1.Lease, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if l == nil || l.store.Reader == nil || l.store.Now == nil || l.uid == "" {
		return nil, ErrAdmissionLeaseLost
	}
	var current coordinationv1.Lease
	if err := l.store.Reader.Get(ctx, client.ObjectKey{Namespace: l.namespace, Name: l.name}, &current); err != nil {
		return nil, err
	}
	if current.UID != l.uid || current.Spec.HolderIdentity == nil || *current.Spec.HolderIdentity != l.holder || current.Spec.LeaseTransitions == nil || *current.Spec.LeaseTransitions != l.generation {
		return nil, ErrAdmissionLeaseLost
	}
	if err := matchLeaseProject(&current, l.project); err != nil {
		return nil, err
	}
	expired, err := leaseExpired(&current, l.store.Now())
	if err != nil {
		return nil, err
	}
	if expired {
		return nil, ErrAdmissionLeaseLost
	}
	return &current, nil
}

// Check can supply PendingAdmissionGuard.CheckExclusive. It never renews a claim.
func (l *AdmissionLease) Check(ctx context.Context) error { _, err := l.read(ctx); return err }

// CheckProject binds a live acquisition to the caller's original Project.
// Resource versions may advance while the Lease is held; callers retain their
// own object-version and active/deleting-state fences for the intended action.
func (l *AdmissionLease) CheckProject(ctx context.Context, project *tidev1alpha3.Project) error {
	if l == nil || project == nil || project.Namespace != l.namespace || l.project != (tidev1alpha3.ScopeRef{Kind: kindProject, Name: project.Name, UID: string(project.UID)}) {
		return ErrAdmissionLeaseLost
	}
	return l.Check(ctx)
}

// Renew conditionally extends the still-current acquisition; an expired token
// cannot resurrect itself. The caller owns renewal scheduling and cancellation.
func (l *AdmissionLease) Renew(ctx context.Context) error {
	current, err := l.read(ctx)
	if err != nil {
		return err
	}
	now := metav1.NewMicroTime(l.store.Now())
	current.Spec.RenewTime = &now
	return l.store.Writer.Update(ctx, current)
}

// Release clears only the exact current acquisition, preserving Lease identity
// and its generation. Stale workers cannot release a successor's claim.
func (l *AdmissionLease) Release(ctx context.Context) error {
	current, err := l.read(ctx)
	if err != nil {
		return err
	}
	current.Spec.HolderIdentity, current.Spec.AcquireTime, current.Spec.RenewTime = nil, nil, nil
	return l.store.Writer.Update(ctx, current)
}

func (s AdmissionLeaseStore) claimExisting(ctx context.Context, current *coordinationv1.Lease, project tidev1alpha3.ScopeRef, holder string, seconds int32) error {
	if err := matchLeaseProject(current, project); err != nil {
		return err
	}
	expired, err := leaseExpired(current, s.Now())
	if err != nil {
		return err
	}
	if !expired {
		if current.Spec.HolderIdentity == nil || *current.Spec.HolderIdentity != holder {
			return ErrAdmissionLeaseBusy
		}
		return nil
	}
	generation := int32(0)
	if current.Spec.LeaseTransitions != nil {
		generation = *current.Spec.LeaseTransitions
	}
	if generation < 0 || generation == math.MaxInt32 {
		return fmt.Errorf("admission lease acquisition generation is invalid or exhausted")
	}
	setLeaseClaim(current, holder, seconds, generation+1, s.Now())
	return leaseWriteRace(s.Writer.Update(ctx, current))
}

// A rejected conditional write leaves no claim of ours on the Lease.
func leaseWriteRace(err error) error {
	if apierrors.IsConflict(err) || apierrors.IsAlreadyExists(err) {
		return ErrAdmissionLeaseBusy
	}
	return err
}

// AdmissionContended recognizes only contention on the original Project
// Lease during acquisition. A combined failure or a lost response must still
// surface. Never use this to classify errors from work, renewal or release.
func AdmissionContended(project *tidev1alpha3.Project, err error) bool {
	if err == ErrAdmissionLeaseBusy { //nolint:errorlint // joined errors must surface
		return true
	}
	status, ok := err.(*apierrors.StatusError) //nolint:errorlint // only a direct API conflict is contention
	if !ok || project == nil || project.UID == "" || !apierrors.IsConflict(status) && !apierrors.IsAlreadyExists(status) {
		return false
	}
	details := status.ErrStatus.Details
	return details != nil && details.Group == coordinationv1.GroupName && details.Kind == "leases" && details.Name == admissionLeaseName(string(project.UID))
}

// AcquireForOperator waits briefly for a competing writer. It never repeats
// the operator's action. The caller must revalidate the reviewed snapshot
// under the returned lease before writing.
func (s AdmissionLeaseStore) AcquireForOperator(ctx context.Context, project *tidev1alpha3.Project, holder string) (*AdmissionLease, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		lease, err := s.Acquire(ctx, project, holder)
		if !AdmissionContended(project, err) || !time.Now().Before(deadline) {
			return lease, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
