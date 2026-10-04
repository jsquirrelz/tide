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
