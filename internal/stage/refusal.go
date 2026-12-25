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

// refusedProposal marks an error about what a proposal says. A retry reads the
// same proposal and refuses it again, so the Stage reports it and waits for an
// operator. The text and the wrapped error stay visible.
type refusedProposal struct{ error }

func (r refusedProposal) Unwrap() error { return r.error }

// RefuseProposal marks err as a refusal of the proposal's content. A declared
// outcome keeps its own meaning and comes back unchanged.
func RefuseProposal(err error) error {
	if err == nil {
		return nil
	}
	if _, declared := OutcomeOf(err); declared {
		return err
	}
	return refusedProposal{err}
}

// ProposalRefused reports whether err is a refusal of a proposal's content. A
// refusal joined with any other failure is a failure.
func ProposalRefused(err error) bool {
	_, refused := soleCause[refusedProposal](err)
	return refused
}
