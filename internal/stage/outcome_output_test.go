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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/filesystem"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func outcomeOutputFixture(t *testing.T) (*gogit.Repository, *tidev1.Stage, *OutcomeCheckInput, dispatch.EnvelopeOut, OutcomeOutputWriter) {
	t.Helper()
	_, repo, scope, input, writer := outcomeStorageFixture(t)
	ref, err := writer.Persist(context.Background(), scope, input)
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewOutcomeExecution(scope, ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	e.State, e.JobUID = plannerRunning, "independent-outcome-job-uid"
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: e.RequestedAt}
	e.DispatchStartedAt = &e.RequestedAt
	scope.Status.VerificationExecution = e
	envelope, err := input.Envelope(e)
	if err != nil {
		t.Fatal(err)
	}
	r := &dispatch.StageOutcomeCheckResult{StageOutcomeCheckContext: *envelope.StageOutcomeCheck, JobUID: e.JobUID, CheckedCommit: input.Subject.BaseCommit, Artifacts: []dispatch.StageTaskArtifactCheck{}, Criteria: []dispatch.StageOutcomeCriterionResult{}}
	for _, command := range envelope.Verify.Commands {
		r.Commands = append(r.Commands, dispatch.StageTaskCommandResult{Command: command})
	}
	if r.IntegrationGate != nil {
		r.IntegrationGateResult = &dispatch.StageTaskCommandResult{Command: *r.IntegrationGate}
	}
	commit, err := repo.CommitObject(plumbing.NewHash(r.CheckedCommit))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range envelope.Verify.RequiredArtifacts {
		file, err := commit.File(path)
		if err != nil {
			t.Fatal(err)
		}
		content, err := file.Contents()
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(content))
		r.Artifacts = append(r.Artifacts, dispatch.StageTaskArtifactCheck{Path: path, SHA256: hex.EncodeToString(sum[:])})
	}
	for _, criterion := range input.Subject.Scope.PriorPlan.Acceptance {
		r.Criteria = append(r.Criteria, dispatch.StageOutcomeCriterionResult{ID: criterion.ID, Verdict: dispatch.VerdictApproved, Reason: "Checked this exact criterion against integrated work"})
	}
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), LoopRunID: string(scope.UID), AttemptID: e.ID, CompletedAt: time.Unix(2000, 0), TerminalReason: dispatch.TerminalReasonCompleted, Git: &dispatch.GitOutput{HeadSHA: r.CheckedCommit}, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}, StageOutcomeCheck: r, Usage: dispatch.Usage{EstimatedCostCents: 10}}
	if endpoint := input.Provider.Endpoint; endpoint != nil {
		out.Usage.EndpointName, out.Usage.EndpointDigest, out.Usage.CostSource = endpoint.Name, endpoint.Digest, "fixed-endpoint"
	}
	return repo, scope, input, out, OutcomeOutputWriter{Repository: repo, Stage: scope, AuthorName: "Outcome output test", AuthorEmail: "outcome@example.invalid", CheckCurrent: func(context.Context) error { return nil }}
}

func TestOutcomeOutputRetainsAndRecoversExactIndependentEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo, scope, input, out, writer := outcomeOutputFixture(t)
	before := scope.DeepCopy()
	branch, err := repo.Reference(plumbing.NewBranchReferenceName(input.Subject.Branch), false)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := writer.Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	again, err := writer.Persist(ctx, out)
	if err != nil || *again != *ref {
		t.Fatal("exact output retry changed receipt", err)
	}
	actual, err := ReadOutcomeOutput(ctx, repo, scope, *ref)
	if err != nil || !plannerOutputEqual(t, actual, out) {
		t.Fatal("retained output changed", err)
	}
	recovered, actual, err := RecoverOutcomeOutput(ctx, repo, scope)
	if err != nil || *recovered != *ref || !plannerOutputEqual(t, actual, out) {
		t.Fatal("output recovery changed receipt", err)
	}
	after, err := repo.Reference(branch.Name(), false)
	if err != nil || after.Hash() != branch.Hash() || !reflect.DeepEqual(scope, before) {
		t.Fatal("retention changed branch or Stage", err)
	}
	scope.Spec.Plan.Revision++
	scope.Spec.Plan.Digest = strings.Repeat("e", 64)
	if _, err := ReadOutcomeOutput(ctx, repo, scope, *ref); err != nil {
		t.Fatal("rescope erased historical outcome output", err)
	}
}

// Each fault gets its own writable repository and object graph. Only the
// immutable prefix, up through input publication, is prepared once per table.
func copyEvidenceRepo(t *testing.T, original *gogit.Repository) *gogit.Repository {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(original.Storer.(*filesystem.Storage).Filesystem().Root())); err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

type outcomeOutputFactory func(*testing.T) (*gogit.Repository, *tidev1.Stage, *OutcomeCheckInput, dispatch.EnvelopeOut, OutcomeOutputWriter)

func prepareOutcomeOutputs(t *testing.T) outcomeOutputFactory {
	t.Helper()
	repo, scope, input, out, writer := outcomeOutputFixture(t)
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return func(t *testing.T) (*gogit.Repository, *tidev1.Stage, *OutcomeCheckInput, dispatch.EnvelopeOut, OutcomeOutputWriter) {
		t.Helper()
		var output dispatch.EnvelopeOut
		if err := json.Unmarshal(raw, &output); err != nil {
			t.Fatal(err)
		}
		w := writer
		w.Repository, w.Stage = copyEvidenceRepo(t, repo), scope.DeepCopy()
		return w.Repository, w.Stage, input, output, w
	}
}

func TestOutcomeOutputRejectsChangedObligations(t *testing.T) {
	t.Parallel()
	fixture := prepareOutcomeOutputs(t)
	cases := []struct {
		name   string
		change func(*dispatch.EnvelopeOut)
	}{
		{"missing result", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck = nil }},
		{"wrong Job", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.JobUID = "foreign" }},
		{"wrong digest", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.InputDigest = strings.Repeat("f", 64) }},
		{"changed subject", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Subject = json.RawMessage(`{}`) }},
		{"wrong checkpoint", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.CheckedCommit = strings.Repeat("a", 40) }},
		{"missing commands", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Commands = nil }},
		{"changed command", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Commands[0].Command = "true" }},
		{"failed command approved", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Commands[0].ExitCode = 9 }},
		{"missing artifact", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Artifacts = nil }},
		{"artifact hash", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Artifacts[0].SHA256 = strings.Repeat("f", 64) }},
		{"foreign artifact", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Artifacts[0].Path = "foreign" }},
		{"missing criterion", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Criteria = nil }},
		{"duplicate criterion", func(o *dispatch.EnvelopeOut) {
			o.StageOutcomeCheck.Criteria = append(o.StageOutcomeCheck.Criteria, o.StageOutcomeCheck.Criteria[0])
		}},
		{"foreign criterion", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Criteria[0].ID = "foreign" }},
		{"invalid verdict", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Criteria[0].Verdict = "complete" }},
		{"empty reason", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Criteria[0].Reason = " " }},
		{"failed criterion approved", func(o *dispatch.EnvelopeOut) { o.StageOutcomeCheck.Criteria[0].Verdict = dispatch.VerdictRepairable }},
		{"blocked criterion repairable", func(o *dispatch.EnvelopeOut) {
			o.StageOutcomeCheck.Criteria[0].Verdict = dispatch.VerdictBlocked
			o.Verdict.Verdict = dispatch.VerdictRepairable
		}},
		{"unexpected no-work", func(o *dispatch.EnvelopeOut) {
			o.StageOutcomeCheck.NoWork = &dispatch.StageOutcomeNoWorkResult{Verdict: dispatch.VerdictApproved, Reason: "empty"}
		}},
		{"undeclared gate", func(o *dispatch.EnvelopeOut) {
			o.StageOutcomeCheck.IntegrationGateResult = &dispatch.StageTaskCommandResult{Command: "true"}
		}},
		{"Task check claim", func(o *dispatch.EnvelopeOut) { o.StageTaskCheck = &dispatch.StageTaskCheckResult{} }},
		{"child claim", func(o *dispatch.EnvelopeOut) { o.ChildCount = 1 }},
		{"wrong endpoint", func(o *dispatch.EnvelopeOut) { o.Usage.EndpointName = "foreign" }},
		{"wrong run", func(o *dispatch.EnvelopeOut) { o.LoopRunID = "foreign" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			repo, scope, _, out, writer := fixture(t)
			c.change(&out)
			if _, err := writer.Persist(context.Background(), out); err == nil {
				t.Fatal("changed output retained")
			}
			if _, _, err := RecoverOutcomeOutput(context.Background(), repo, scope); !errors.Is(err, ErrOutcomeOutputMissing) {
				t.Fatal("rejected output left receipt", err)
			}
		})
	}
}

func TestOutcomeOutputKeepsNegativeVerdictsAndFailureUsage(t *testing.T) {
	t.Parallel()
	fixture := prepareOutcomeOutputs(t)
	for _, mode := range []string{"repairable", "blocked", "tool failure", "canonical whitespace", "lost response", "deleting cleanup"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			repo, scope, _, out, writer := fixture(t)
			switch mode {
			case "repairable":
				out.StageOutcomeCheck.Commands[0].ExitCode = 9
				out.Verdict.Verdict = dispatch.VerdictRepairable
			case "blocked":
				out.StageOutcomeCheck.Criteria[0].Verdict = dispatch.VerdictBlocked
				out.Verdict.Verdict = dispatch.VerdictBlocked
			case "tool failure":
				out.ExitCode = 1
				out.TerminalReason = dispatch.TerminalReasonToolFailure
				out.StageOutcomeCheck = nil
				out.Verdict = nil
				out.Git = nil
			case "canonical whitespace":
				var subject any
				if err := json.Unmarshal(out.StageOutcomeCheck.Subject, &subject); err != nil {
					t.Fatal(err)
				}
				raw, err := json.MarshalIndent(subject, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				out.StageOutcomeCheck.Subject = raw
			case "lost response":
				calls := 0
				writer.CheckCurrent = func(context.Context) error {
					calls++
					if calls == 3 {
						return errors.New("lost retained output response")
					}
					return nil
				}
			case "deleting cleanup":
				scope.DeletionTimestamp = new(metav1.NewTime(time.Unix(1900, 0)))
				writer.AllowDeleting = true
			}
			ref, err := writer.Persist(ctx, out)
			if mode == "lost response" {
				if err == nil || ref != nil {
					t.Fatal("lost response hidden")
				}
				ref, _, err = RecoverOutcomeOutput(ctx, repo, scope)
			}
			if err != nil {
				t.Fatal(err)
			}
			actual, err := ReadOutcomeOutput(ctx, repo, scope, *ref)
			if err != nil || !plannerOutputEqual(t, actual, out) {
				t.Fatal("retained negative output or usage changed", err)
			}
		})
	}
}

func TestRuntimeOutcomeOutputRejectsOmittedAndNoncanonicalWire(t *testing.T) {
	t.Parallel()
	fixture := prepareOutcomeOutputs(t)
	for _, mode := range []string{"valid", "missing exit code", "missing command exit", "null command exit", "spaced null command exit", "spaced null usage", "wrong casing", "duplicate field", "unknown field", "invalid UTF-8", "symlink", "missing output"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			repo, scope, _, out, _ := fixture(t)
			workspace := t.TempDir()
			dir := filepath.Join(workspace, scope.Spec.ProjectRef.UID, "workspace", "envelopes", scope.Status.VerificationExecution.ID)
			if err := os.MkdirAll(dir, 0o750); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "missing exit code":
				raw = []byte(strings.Replace(string(raw), `"exitCode":0,`, "", 1))
			case "missing command exit":
				raw = []byte(strings.ReplaceAll(string(raw), `,"exitCode":0`, ""))
			case "null command exit":
				raw = []byte(strings.ReplaceAll(string(raw), `,"exitCode":0`, `,"exitCode":null`))
			case "spaced null command exit":
				raw = []byte(strings.ReplaceAll(string(raw), `,"exitCode":0`, `,"exitCode": null `))
			case "spaced null usage":
				raw = []byte(strings.ReplaceAll(string(raw), `"inputTokens":0`, `"inputTokens": null `))
			case "wrong casing":
				raw = []byte(strings.Replace(string(raw), `"jobUID":`, `"JobUID":`, 1))
			case "duplicate field":
				raw = append([]byte(`{"exitCode":0,`), raw[1:]...)
			case "unknown field":
				raw = append([]byte(`{"waive":true,`), raw[1:]...)
			case "invalid UTF-8":
				raw = []byte(strings.Replace(string(raw), "Checked this exact criterion", string([]byte{0xff}), 1))
			}
			path := filepath.Join(dir, retainedOutputPath)
			if mode == "symlink" {
				outside := filepath.Join(workspace, "outside.json")
				if err := os.WriteFile(outside, raw, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			} else if mode != "missing output" {
				if err := os.WriteFile(path, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			actual, err := ReadRuntimeOutcomeOutput(context.Background(), workspace, repo, scope)
			if mode == "valid" {
				if err != nil || !plannerOutputEqual(t, actual, out) {
					t.Fatal("valid wire rejected", err)
				}
			} else if err == nil {
				t.Fatal("invalid wire supplied output")
			}
		})
	}
}

func TestOutcomeOutputAuthorityAndRetainedProvenance(t *testing.T) {
	t.Parallel()
	fixture := prepareOutcomeOutputs(t)
	for _, mode := range []string{"missing authority", "lost Lease", "deleting without cleanup", "reused child executor", "reused child verifier", "missing child receipt", "hash", "commit", "source", "attempt", "path", "indirect reference", "conflicting retry"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			repo, scope, input, out, writer := fixture(t)
			switch mode {
			case "missing authority":
				writer.CheckCurrent = nil
			case "lost Lease":
				writer.CheckCurrent = func(context.Context) error { return errors.New("original Project Lease lost") }
			case "deleting without cleanup":
				scope.DeletionTimestamp = new(metav1.NewTime(time.Unix(1900, 0)))
			case "reused child executor", "reused child verifier":
				child := input.Subject.Children[0]
				_, accepted, err := ReadTaskAcceptance(ctx, repo, scope.Namespace, input.Subject.Scope.ProjectRef, child.Binding.Scope, child.Acceptance.ExecutionID)
				if err != nil {
					t.Fatal(err)
				}
				scope.Status.VerificationExecution.JobUID = accepted.Execution.JobUID
				if mode == "reused child verifier" {
					scope.Status.VerificationExecution.JobUID = accepted.Verification.JobUID
				}
				out.StageOutcomeCheck.JobUID = scope.Status.VerificationExecution.JobUID
			case "missing child receipt":
				child := input.Subject.Children[0]
				if err := repo.Storer.RemoveReference(taskAcceptanceReference(child.Binding.Scope.UID, child.Acceptance.ExecutionID)); err != nil {
					t.Fatal(err)
				}
			}
			ref, err := writer.Persist(ctx, out)
			if mode == "missing authority" || mode == "lost Lease" || mode == "deleting without cleanup" || mode == "reused child executor" || mode == "reused child verifier" || mode == "missing child receipt" {
				if err == nil || ref != nil {
					t.Fatal("unauthorized output retained")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "hash":
				ref.SHA256 = strings.Repeat("f", 64)
			case "commit":
				ref.Commit = input.Subject.BaseCommit
			case "source":
				ref.SourceUID = "foreign"
			case "attempt":
				ref.ExecutionID = "foreign"
			case "path":
				ref.Path = "foreign.json"
			case "indirect reference":
				identity, err := outcomeOutputScope(scope)
				if err != nil {
					t.Fatal(err)
				}
				if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(retainedOutputReference(identity), plumbing.NewBranchReferenceName(input.Subject.Branch))); err != nil {
					t.Fatal(err)
				}
			case "conflicting retry":
				out.Usage.EstimatedCostCents++
				if _, err := writer.Persist(ctx, out); err == nil {
					t.Fatal("conflicting output rewrote retained receipt")
				}
				actual, err := ReadOutcomeOutput(ctx, repo, scope, *ref)
				if err != nil || actual.Usage.EstimatedCostCents != 10 {
					t.Fatal("conflicting retry changed original usage", err)
				}
				return
			}
			if _, err := ReadOutcomeOutput(ctx, repo, scope, *ref); err == nil {
				t.Fatal("changed provenance supplied output")
			}
		})
	}
}

func TestOutcomeOutputNoWorkJudgment(t *testing.T) {
	t.Parallel()
	_, _, input, out, _ := outcomeOutputFixture(t)
	// Judgment-shape qualification only. This synthetic subject is never passed
	// through retention, sealed-manifest admission, accounting or acceptance.
	subject := input.Subject
	subject.Scope.PriorPlan.NoWork = &tidev1.StageNoWork{Reason: "Existing work satisfies the goal"}
	if err := validateOutcomeJudgments(subject, out.StageOutcomeCheck, out.Verdict, false); err == nil {
		t.Fatal("no-work rationale was not independently judged")
	}
	out.StageOutcomeCheck.NoWork = &dispatch.StageOutcomeNoWorkResult{Verdict: dispatch.VerdictApproved, Reason: "Pinned evidence satisfies the authored rationale"}
	if err := validateOutcomeJudgments(subject, out.StageOutcomeCheck, out.Verdict, false); err != nil {
		t.Fatal(err)
	}
	out.StageOutcomeCheck.NoWork.Verdict = dispatch.VerdictRepairable
	if err := validateOutcomeJudgments(subject, out.StageOutcomeCheck, out.Verdict, false); err == nil {
		t.Fatal("overall approval waived failed no-work judgment")
	}
	out.Verdict.Verdict = dispatch.VerdictRepairable
	if err := validateOutcomeJudgments(subject, out.StageOutcomeCheck, out.Verdict, false); err != nil {
		t.Fatal(err)
	}
	out.StageOutcomeCheck.NoWork.Reason = " "
	if err := validateOutcomeJudgments(subject, out.StageOutcomeCheck, out.Verdict, false); err == nil {
		t.Fatal("blank no-work reason accepted")
	}
}

func TestOutcomeOutputWorkerWireRoundTrip(t *testing.T) {
	t.Parallel()
	repo, scope, input, _, writer := outcomeOutputFixture(t)
	if path := os.Getenv("TIDE_EXPORT_OUTCOME_ENVELOPE"); path != "" {
		envelope, err := input.Envelope(scope.Status.VerificationExecution)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.MarshalIndent(envelope, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	path := os.Getenv("TIDE_IMPORT_OUTCOME_OUTPUT")
	if path == "" {
		t.Skip("optional actual Python worker output round trip")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := outcomeOutputScope(scope)
	if err != nil {
		t.Fatal(err)
	}
	out, err := decodeRetainedOutput(raw, identity)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := writer.Persist(context.Background(), out)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := ReadOutcomeOutput(context.Background(), repo, scope, *ref)
	if err != nil || !plannerOutputEqual(t, actual, out) {
		t.Fatal("actual worker output changed during retention", err)
	}
}

func TestOutcomeOutputPublicationSurvivesLostResponseAndRescope(t *testing.T) {
	t.Parallel()
	fixture := prepareOutcomeOutputs(t)
	for _, mode := range []string{"normal", "lost response", "rescope", "deleting cleanup", "missing authority", "lost Lease", "Unknown immutable"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			repo, scope, _, out, writer := fixture(t)
			api, _, _, _ := outcomeSubjectObjects(t)
			var current tidev1.Stage
			if err := api.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil {
				t.Fatal(err)
			}
			current.Status.VerificationExecution = scope.Status.VerificationExecution.DeepCopy()
			if err := api.Status().Update(ctx, &current); err != nil {
				t.Fatal(err)
			}
			scope = &current
			writer.Stage = scope
			ref, err := writer.Persist(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			planner := scope.Status.PlannerExecution.DeepCopy()
			if mode == "rescope" {
				scope.Spec.Plan.Revision++
				scope.Spec.Plan.Digest = strings.Repeat("f", 64)
				if err := api.Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "deleting cleanup" {
				scope.Finalizers = []string{"fixture/accounting"}
				if err := api.Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
				if err := api.Delete(ctx, scope); err != nil {
					t.Fatal(err)
				}
				if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "Unknown immutable" {
				e := scope.Status.VerificationExecution
				e.State = plannerUnknown
				e.FinishedAt = new(metav1.NewTime(out.CompletedAt))
				if err := api.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			status := &publicationTestWriter{SubResourceWriter: api.Status(), client: api}
			lost := errors.New("lost committed outcome status response")
			if mode == "lost response" {
				status.lost = lost
			}
			publisher := OutcomeOutputPublisher{Reader: api, Status: status, Repository: repo, Check: func(context.Context, *tidev1.Stage, dispatch.EnvelopeOut) error { return nil }}
			if mode == "missing authority" {
				publisher.Check = nil
			}
			if mode == "lost Lease" {
				publisher.Check = func(context.Context, *tidev1.Stage, dispatch.EnvelopeOut) error {
					return errors.New("original Project Lease lost")
				}
			}
			published, actual, err := publisher.Ensure(ctx, scope)
			if mode == "missing authority" || mode == "lost Lease" || mode == "Unknown immutable" {
				if err == nil || published != nil {
					t.Fatal("held publication succeeded")
				}
				return
			}
			if mode == "lost response" {
				if !errors.Is(err, lost) {
					t.Fatal("lost response hidden", err)
				}
				status.lost = nil
				published, actual, err = publisher.Ensure(ctx, scope)
			}
			if err != nil {
				t.Fatal(err)
			}
			e := published.Status.VerificationExecution
			if e.State != plannerCompleted || e.Output == nil || *e.Output != *ref || e.FinishedAt == nil || !e.FinishedAt.Time.Equal(out.CompletedAt) || e.Settled || e.SettledCostCents != nil || !reflect.DeepEqual(planner, published.Status.PlannerExecution) || !plannerOutputEqual(t, actual, out) {
				t.Fatal("publication changed original identity, planner or charge")
			}
			if _, _, err := publisher.Ensure(ctx, published); err != nil || status.updates != 1 {
				t.Fatal("exact retry rewrote terminal outcome", err, status.updates)
			}
		})
	}
}
