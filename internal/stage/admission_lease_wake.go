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
	"slices"
	"sync"
	"time"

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
// A release wakes one waiter, the longest waiting, not all of them. Woken
// together, the waiters raced for the Lease and the one with the shortest path
// to it always won: five sibling Tasks re-took it about 1.6 times a second
// while their Stage's seal, which reads more before acquiring, lost every race
// for minutes. A woken waiter that loses the Lease to a newcomer keeps its
// turn at the head of the queue. A woken waiter that neither acquires nor
// contends within admissionLeaseWakeGrace (its reconcile found other work, or
// a full wake queue dropped it) passes its turn to the next waiter.
//
// A waiter registers when its acquisition finds the Lease held and is woken,
// once, by a release. A release between the waiter's read of the Lease and its
// registration is seen through the release count the acquisition recorded
// before reading, so it wakes the waiter at once instead of leaving it to the
// timer.
var admissionLeaseWakes = &leaseWakes{counts: map[types.UID]uint64{}, queues: map[types.UID]*leaseWakeQueue{}}

// admissionLeaseWakeGrace is how long a woken waiter holds its turn before it
// passes to the next waiter. It is well under LeaseContended's one-second
// backstop and well over an in-process requeue.
var admissionLeaseWakeGrace = 250 * time.Millisecond

type leaseWakes struct {
	mu     sync.Mutex
	counts map[types.UID]uint64
	queues map[types.UID]*leaseWakeQueue
}

// leaseWakeQueue holds one Project's waiters in arrival order. turn is the
// waiter woken last until it acquires, contends again or passes its turn;
// woken are the waiters woken since they last registered.
type leaseWakeQueue struct {
	order []any
	wakes map[any]func()
	woken map[any]bool
	turn  *leaseWakeTurn
}

type leaseWakeTurn struct{ key any }

type admissionLeaseWake struct {
	key  any
	wake func()
}

type admissionLeaseWakeKey struct{}

// WithAdmissionLeaseWake makes an acquisition under ctx that finds the Lease
// held register wake under key, which must be comparable and name the
// reconciled object: wake must requeue it without blocking. One registration
// per key is kept until a release calls it.
func WithAdmissionLeaseWake(ctx context.Context, key any, wake func()) context.Context {
	return context.WithValue(ctx, admissionLeaseWakeKey{}, admissionLeaseWake{key: key, wake: wake})
}

// releases returns the number of releases of uid this process has seen.
func (w *leaseWakes) releases(uid types.UID) uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.counts[uid]
}

func (w *leaseWakes) queue(uid types.UID) *leaseWakeQueue {
	q := w.queues[uid]
	if q == nil {
		q = &leaseWakeQueue{wakes: map[any]func(){}, woken: map[any]bool{}}
		w.queues[uid] = q
	}
	return q
}

// yieldTurn lets the controller reconcile just woken by release reach the
// Lease before a polling sibling takes it. The timer in next bounds the wait
// even when the selected reconcile has no more work. External callers do
// not participate. The API server still arbitrates every real acquisition.
func (w *leaseWakes) yieldTurn(ctx context.Context, uid types.UID) bool {
	waiter, ok := ctx.Value(admissionLeaseWakeKey{}).(admissionLeaseWake)
	if !ok || waiter.wake == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	q := w.queues[uid]
	return q != nil && q.turn != nil && q.turn.key != waiter.key
}

// wait registers the wake of ctx for a release of uid. seen is the release
// count read before the acquisition read the Lease; a release since then
// wakes the waiter now. A waiter woken since it last registered rejoins at the
// head of the queue; any other joins at its tail, or keeps its place.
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
	q := w.queue(uid)
	if q.turn != nil && q.turn.key == waiter.key {
		q.turn = nil
	}
	if _, queued := q.wakes[waiter.key]; !queued {
		if q.woken[waiter.key] {
			q.order = slices.Insert(q.order, 0, waiter.key)
		} else {
			q.order = append(q.order, waiter.key)
		}
	}
	delete(q.woken, waiter.key)
	q.wakes[waiter.key] = waiter.wake
	w.mu.Unlock()
}

// acquired records an acquisition of uid by ctx's waiter, if any, which
// leaves the queue. The holder's release wakes the next waiter, so no turn is
// passed meanwhile.
func (w *leaseWakes) acquired(ctx context.Context, uid types.UID) {
	w.mu.Lock()
	defer w.mu.Unlock()
	q := w.queues[uid]
	if q == nil {
		return
	}
	q.turn = nil
	if waiter, ok := ctx.Value(admissionLeaseWakeKey{}).(admissionLeaseWake); ok {
		delete(q.woken, waiter.key)
		if _, queued := q.wakes[waiter.key]; queued {
			q.order = slices.DeleteFunc(q.order, func(key any) bool { return key == waiter.key })
			delete(q.wakes, waiter.key)
		}
	}
}

// release counts a release of uid and wakes the longest waiting waiter.
func (w *leaseWakes) release(uid types.UID) {
	w.mu.Lock()
	w.counts[uid]++
	wake := w.next(uid)
	w.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// next takes the head waiter of uid's queue and gives it the turn, which
// passes on after admissionLeaseWakeGrace unless the waiter acquires or
// contends first. It returns the wake to call outside the lock.
func (w *leaseWakes) next(uid types.UID) func() {
	q := w.queues[uid]
	if q == nil {
		return nil
	}
	q.turn = nil
	if len(q.order) == 0 {
		clear(q.woken)
		return nil
	}
	key := q.order[0]
	q.order = q.order[1:]
	wake := q.wakes[key]
	delete(q.wakes, key)
	if len(q.order) == 0 {
		clear(q.woken)
	}
	q.woken[key] = true
	turn := &leaseWakeTurn{key: key}
	q.turn = turn
	time.AfterFunc(admissionLeaseWakeGrace, func() { w.pass(uid, turn) })
	return wake
}

// pass wakes the next waiter when turn's waiter neither acquired nor
// contended again.
func (w *leaseWakes) pass(uid types.UID, turn *leaseWakeTurn) {
	w.mu.Lock()
	var wake func()
	if q := w.queues[uid]; q != nil && q.turn == turn {
		wake = w.next(uid)
	}
	w.mu.Unlock()
	if wake != nil {
		wake()
	}
}
