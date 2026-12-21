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
	"sync"

	"k8s.io/apimachinery/pkg/types"
)

// admissionLeaseWakes wakes the reconciles that found a Project's admission
// Lease held as soon as this process releases it. Every Task and Stage of a
// Project serialises on that one Lease, so a contended reconcile that only
// retried on LeaseContended's timer left the Lease idle for up to that delay
// after each release, once per sibling. The timer stays as the backstop for a
// release this process does not see: a holder in another process (an operator
// command) or a Lease that expired.
//
// A waiter registers when its acquisition finds the Lease held and is woken,
// once, by the next release. A release between the waiter's read of the Lease
// and its registration is seen through the release count the acquisition
// recorded before reading, so it wakes the waiter at once instead of leaving
// it to the timer.
var admissionLeaseWakes = &leaseWakes{counts: map[types.UID]uint64{}, waiters: map[types.UID]map[any]func(){}}

type leaseWakes struct {
	mu      sync.Mutex
	counts  map[types.UID]uint64
	waiters map[types.UID]map[any]func()
}

type admissionLeaseWake struct {
	key  any
	wake func()
}

type admissionLeaseWakeKey struct{}

// WithAdmissionLeaseWake makes an acquisition under ctx that finds the Lease
// held register wake under key, which must be comparable and name the
// reconciled object: wake must requeue it without blocking. One registration
// per key is kept until the next release calls it.
func WithAdmissionLeaseWake(ctx context.Context, key any, wake func()) context.Context {
	return context.WithValue(ctx, admissionLeaseWakeKey{}, admissionLeaseWake{key: key, wake: wake})
}

// releases returns the number of releases of uid this process has seen.
func (w *leaseWakes) releases(uid types.UID) uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.counts[uid]
}

// wait registers the wake of ctx for the next release of uid. seen is the
// release count read before the acquisition read the Lease; a release since
// then wakes the waiter now.
func (w *leaseWakes) wait(ctx context.Context, uid types.UID, seen uint64) {
	waiter, ok := ctx.Value(admissionLeaseWakeKey{}).(admissionLeaseWake)
	if !ok || waiter.wake == nil {
		return
	}
	w.mu.Lock()
	if w.counts[uid] != seen {
		w.mu.Unlock()
		waiter.wake()
		return
	}
	if w.waiters[uid] == nil {
		w.waiters[uid] = map[any]func(){}
	}
	w.waiters[uid][waiter.key] = waiter.wake
	w.mu.Unlock()
}

// release counts a release of uid and wakes every waiter registered for it.
func (w *leaseWakes) release(uid types.UID) {
	w.mu.Lock()
	w.counts[uid]++
	waiters := w.waiters[uid]
	delete(w.waiters, uid)
	w.mu.Unlock()
	for _, wake := range waiters {
		wake()
	}
}
