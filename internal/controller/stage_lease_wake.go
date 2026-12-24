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

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"

	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

// leaseWakeQueue requeues a reconciled object as soon as this process
// releases the Project admission Lease its reconcile found held
// (stageadmission.WithAdmissionLeaseWake). LeaseContended's timer still
// retries; a full queue drops the wake to it.
type leaseWakeQueue chan event.GenericEvent

const leaseWakeQueueSize = 256

type leaseWakeKey struct {
	kind string
	key  types.NamespacedName
}

// with returns ctx carrying a wake that requeues object, which names only the
// reconciled object's key. A nil queue (a reconciler built outside a manager)
// wakes nothing.
func (q leaseWakeQueue) with(ctx context.Context, kind string, object client.Object) context.Context {
	if q == nil {
		return ctx
	}
	return stageadmission.WithAdmissionLeaseWake(ctx, leaseWakeKey{kind: kind, key: client.ObjectKeyFromObject(object)}, func() {
		select {
		case q <- event.GenericEvent{Object: object}:
		default:
		}
	})
}
