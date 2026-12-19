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
	"time"

	"k8s.io/client-go/util/workqueue"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// A reconcile error backs off per object. controller-runtime's default ceiling
// is 1000 s, so an error that repeats while nothing else changes can silence an
// object for many minutes with no event to wake it. The ceiling is the 30 s the
// reconcilers already poll at; a success resets the backoff.
const (
	reconcileRetryFloor   = 100 * time.Millisecond
	reconcileRetryCeiling = 30 * time.Second
)

func reconcileRateLimiter() workqueue.TypedRateLimiter[reconcile.Request] {
	return workqueue.NewTypedItemExponentialFailureRateLimiter[reconcile.Request](reconcileRetryFloor, reconcileRetryCeiling)
}
