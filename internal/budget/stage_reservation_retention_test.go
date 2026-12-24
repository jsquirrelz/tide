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

package budget

import (
	"sync"
	"testing"
)

func TestStageReservationRetentionConflicts(t *testing.T) {
	for _, scenario := range []string{"unscoped", "foreign Project", "negative local", "zero receipt", "missing scope", "missing key", "nil store"} {
		t.Run(scenario, func(t *testing.T) {
			store := NewReservationStore()
			scope, key, cents := "default/project", "attempt", int64(600)
			priorScope, priorCents := "", int64(900)
			switch scenario {
			case "foreign Project":
				priorScope = "default/other"
			case "negative local":
				priorCents = -1
			case "zero receipt":
				cents = 0
			case "missing scope":
				scope = ""
			case "missing key":
				key = ""
			}
			store.reserveScopedLane(priorScope, "attempt", priorCents, false)
			if scenario == "nil store" {
				store = nil
			}
			err := store.retainScopedLane(scope, key, cents, true)
			if scenario == "unscoped" {
				if err != nil || store.ReservedFor(key) != 900 || store.TotalLeafExecutorReservedFor([]string{key}) != 0 || store.projects[key] != scope {
					t.Fatal("unscoped coverage was lost or not attributed", err)
				}
				return
			}
			if err == nil {
				t.Fatal("invalid retention accepted")
			}
			if store != nil && (store.ReservedFor("attempt") != priorCents || store.projects["attempt"] != priorScope || store.nonExecutor["attempt"]) {
				t.Fatal("failed retention mutated accounting")
			}
		})
	}
}

func TestStageReservationRetentionConcurrentMaximum(t *testing.T) {
	store := NewReservationStore()
	var workers sync.WaitGroup
	errors := make(chan error, 128)
	for cents := range int64(128) {
		workers.Go(func() { errors <- store.retainScopedLane("default/project", "attempt", cents+1, false) })
	}
	workers.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	if store.ReservedFor("attempt") != 128 || store.TotalLeafExecutorReservedFor([]string{"attempt"}) != 128 {
		t.Fatal("concurrent retention lowered the maximum")
	}
}
