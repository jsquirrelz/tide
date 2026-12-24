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
	"testing"

	billy "github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage"
)

type loopReadCounter struct {
	storage.Storer
	fs    billy.Filesystem
	reads map[plumbing.Hash]int
}

func (s *loopReadCounter) Filesystem() billy.Filesystem { return s.fs }
func (s *loopReadCounter) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	s.reads[hash]++
	return s.Storer.EncodedObject(kind, hash)
}

// Count validation requests, excluding the separate uncached boundary proof.
// Each independent observation must fetch originals again, while repeated
// validation of a retained cohort must share bounded immutable object reads.
func TestVerificationLoopReadBoundsRepeatedObjects(t *testing.T) {
	t.Parallel()
	f := retainedRepairCohortFixture(t)
	counter := &loopReadCounter{Storer: f.repo.Storer, fs: f.repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
	observed := *f.repo
	observed.Storer = counter
	for run := range 2 {
		counter.reads = make(map[plumbing.Hash]int)
		loop, err := ReadVerificationLoop(context.Background(), &observed, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
		cohortCheck(t, err)
		if len(loop.Members()) != 5 {
			t.Fatal("repair cohort membership changed", len(loop.Members()))
		}
		total, maximum := 0, 0
		for _, count := range counter.reads {
			total += count
			if count > maximum {
				maximum = count
			}
		}
		t.Logf("observation %d: unique objects %d, validation requests %d, maximum repeated requests %d", run, len(counter.reads), total, maximum)
		if len(counter.reads) == 0 || maximum > 1 {
			t.Errorf("independent cohort read repeats immutable object validation: maximum %d", maximum)
		}
	}
}
