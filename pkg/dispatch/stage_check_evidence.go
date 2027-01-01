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

package dispatch

import (
	"fmt"
	"slices"
	"strings"
)

// How one observed result of a check compares with the written requirement.
const (
	// StageCheckAgrees means the requirement demands this result.
	StageCheckAgrees = "agrees"
	// StageCheckConflicts means the requirement demands another result there.
	StageCheckConflicts = "conflicts"
	// StageCheckOpen means the requirement demands one particular result, and
	// what was observed does not say whether it was that one.
	StageCheckOpen = "open"
	// StageCheckSilent means the requirement does not speak about the situation.
	StageCheckSilent = "silent"
	// StageCheckUnconfirmed means one answer saw a conflict and another look did not confirm it.
	StageCheckUnconfirmed = "unconfirmed"
	// StageCheckDisputed needs adjudication before either approval or repair.
	StageCheckDisputed = "disputed"
	// StageCheckOnlyUntested means what looked like a conflict only tells of a missing test.
	StageCheckOnlyUntested = "untested"
)

const (
	// stageCheckLoose is a test that looks at the case and accepts other results too.
	stageCheckLoose = "loose assertion"
	// stageCheckInvocation requires a fully bound Task command receipt.
	stageCheckInvocation = "invocation"
	// stageCheckUntested is a result that was read in the code and no test looks at.
	stageCheckUntested = "untested"
	// stageCheckNotRun is code or a test that the recorded run left out, for example
	// because it is for another platform.
	stageCheckNotRun = "not run"
)

var stageCheckKinds = []string{"assertion", stageCheckLoose, stageCheckUntested, stageCheckNotRun, "content", "command"}
var stageCheckOutcomes = []string{
	StageCheckAgrees, StageCheckConflicts, StageCheckOpen, StageCheckSilent, StageCheckUnconfirmed,
	StageCheckOnlyUntested, StageCheckDisputed,
}

// StageCheckCriterion is one acceptance criterion of the plan that a Task belongs
// to. A Task answers for it as far as its own instructions repeat its words.
type StageCheckCriterion struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

// StageCheckRequirement is what an independent check observed about one
// requirement: a criterion of a Stage, or a part of a Task's instructions.
type StageCheckRequirement struct {
	ID           string                  `json:"id"`
	Sentences    []string                `json:"sentences"`
	Observations []StageCheckObservation `json:"observations"`
	Unobserved   []StageCheckUnobserved  `json:"unobserved"`
}

// StageCheckObservation is one result of the checked work and where it shows. The
// checker does not judge it. Outcome, Sentence and Demanded come from a separate
// question that saw the requirement, the situation and the result, and nothing else.
type StageCheckObservation struct {
	Ordinal   int    `json:"ordinal,omitempty"`
	Sentences []int  `json:"sentences"`
	Situation string `json:"situation"`
	Result    string `json:"result"`
	Kind      string `json:"kind"`
	Path      string `json:"path,omitempty"`
	Quote     string `json:"quote"`
	Differs   string `json:"differs,omitempty"`
	Outcome   string `json:"outcome,omitempty"`
	Sentence  int    `json:"sentence,omitempty"`
	Demanded  string `json:"demanded,omitempty"`
	// Outside names who decides this result, such as a provider, when nothing but the
	// work itself states it. Guessed is what was left open. The work's own tests agree
	// with its guess, so they do not show that it is right.
	Outside string `json:"outside,omitempty"`
	Guessed string `json:"guessed,omitempty"`
}

// StageCheckUnobserved is a sentence for which the checker could observe nothing.
type StageCheckUnobserved struct {
	Sentence int    `json:"sentence"`
	Reason   string `json:"reason"`
	Outcome  string `json:"outcome"`
}

func (o StageCheckObservation) inQuestion() bool {
	return o.Kind == stageCheckInvocation || o.Differs != "" || o.Kind == stageCheckLoose ||
		o.Kind == stageCheckUntested || o.Kind == stageCheckNotRun
}

func (o StageCheckObservation) complete(invocations bool) bool {
	if o.Outcome != "" && !slices.Contains(stageCheckOutcomes, o.Outcome) {
		return false
	}
	for _, text := range []string{o.Situation, o.Result, o.Quote} {
		if strings.TrimSpace(text) == "" {
			return false
		}
	}
	return slices.Contains(stageCheckKinds, o.Kind) || invocations && o.Kind == stageCheckInvocation
}

// refuses reports whether the work cannot be approved because of this result. A
// result that was only read and stays vague is a gap on record, not a refusal.
func (o StageCheckObservation) refuses() bool {
	return o.Outcome == StageCheckConflicts || o.Outcome == StageCheckOpen && o.Kind == stageCheckLoose
}

// ValidateStageCheckEvidence refuses an approval that its own evidence denies: a
// result that the requirement contradicts or leaves open, a doubtful result that
// was never compared, or a sentence without any record. Checks from before this
// evidence existed carry none, and their verdict stands as it did.
func ValidateStageCheckEvidence(requirements []StageCheckRequirement, verdict Verdict) error {
	return validateCheckEvidence(requirements, verdict, false)
}

func validateCheckEvidence(requirements []StageCheckRequirement, verdict Verdict, invocations bool) error {
	seen := map[string]bool{}
	for _, item := range requirements {
		if strings.TrimSpace(item.ID) == "" || seen[item.ID] || len(item.Sentences) == 0 {
			return fmt.Errorf("check evidence names no distinct requirement")
		}
		seen[item.ID] = true
		recorded := make([]bool, len(item.Sentences))
		for _, o := range item.Observations {
			if !o.complete(invocations) {
				return fmt.Errorf("check evidence for %s holds an incomplete observation", item.ID)
			}
			if o.inQuestion() && o.Outcome == "" {
				return fmt.Errorf("check evidence for %s holds a doubtful result that nobody compared", item.ID)
			}
			if o.Outcome == StageCheckDisputed && verdict != VerdictBlocked {
				return fmt.Errorf("check of %s must be blocked while its result is disputed", item.ID)
			}
			if verdict == VerdictApproved && o.Guessed != "" {
				return fmt.Errorf("check approved %s although nothing but the work itself states what %s expects",
					item.ID, o.Outside)
			}
			if verdict == VerdictApproved && o.refuses() {
				return fmt.Errorf("check approved %s although its evidence %s", item.ID, o.Outcome)
			}
			for _, n := range o.Sentences {
				if n < 1 || n > len(recorded) {
					return fmt.Errorf("check evidence for %s names an unknown sentence", item.ID)
				}
				recorded[n-1] = true
			}
		}
		for _, u := range item.Unobserved {
			known := u.Sentence >= 1 && u.Sentence <= len(recorded) &&
				u.Outcome != StageCheckDisputed && slices.Contains(stageCheckOutcomes, u.Outcome)
			if !known || strings.TrimSpace(u.Reason) == "" {
				return fmt.Errorf("check evidence for %s holds an incomplete gap", item.ID)
			}
			if verdict == VerdictApproved && u.Outcome != StageCheckSilent && u.Outcome != StageCheckUnconfirmed {
				return fmt.Errorf("check approved %s although nothing shows sentence %d", item.ID, u.Sentence)
			}
			recorded[u.Sentence-1] = true
		}
		if n := slices.Index(recorded, false); n >= 0 {
			return fmt.Errorf("check evidence for %s leaves out sentence %d", item.ID, n+1)
		}
	}
	return nil
}

// RepairCause identifies a reproducible failure on one checked tree. Paths
// and preserved commands are bounded by the original approved input.
type RepairCause struct {
	Criterion     string   `json:"criterion"`
	Owner         string   `json:"owner"`
	CheckedCommit string   `json:"checkedCommit"`
	Evidence      string   `json:"evidence"`
	Expected      string   `json:"expected"`
	Observed      string   `json:"observed"`
	Paths         []string `json:"paths"`
	Preserve      []string `json:"preserve"`
}
