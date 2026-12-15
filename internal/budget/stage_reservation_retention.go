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

import "fmt"

// retainScopedLane publishes a validated durable Stage reservation into local
// accounting without lowering conservative coverage. Amount, original Project
// identity and authoritative role change together under the store write lock.
// Unlike Reserve's general replacement semantics, this is a maximum merge.
func (s *ReservationStore) retainScopedLane(scope, key string, cents int64, nonExecutor bool) error {
	if s == nil || scope == "" || key == "" || cents < 1 {
		return fmt.Errorf("durable reservation retention requires scoped positive coverage")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m[key] < 0 || s.projects[key] != "" && s.projects[key] != scope {
		return fmt.Errorf("durable reservation conflicts with local accounting")
	}
	s.setScopedLaneLocked(scope, key, max(cents, s.m[key]), nonExecutor)
	return nil
}
