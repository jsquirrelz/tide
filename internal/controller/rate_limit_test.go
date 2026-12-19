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
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// A repeating error must not silence an object: its retries stay within the
// reconcilers' own polling interval however often it fails.
func TestReconcileRetriesStayWithinThePollingInterval(t *testing.T) {
	limiter := reconcileRateLimiter()
	item := reconcile.Request{NamespacedName: types.NamespacedName{Namespace: "ns", Name: "stage"}}
	if first := limiter.When(item); first > time.Second {
		t.Fatalf("first retry waits %s; a transient race should retry promptly", first)
	}
	var last time.Duration
	for range 60 {
		last = limiter.When(item)
	}
	if last > 30*time.Second {
		t.Fatalf("after 60 failures a retry waits %s, beyond the 30 s polling interval", last)
	}
	limiter.Forget(item)
	if again := limiter.When(item); again > time.Second {
		t.Fatalf("a success must reset the backoff; next retry waits %s", again)
	}
}
