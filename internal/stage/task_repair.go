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
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const (
	// taskInputVersion 5 tells an executor the plan's checks and requirements, and
	// its repair every cause first. Versions 3, a first attempt, and 4, a repair,
	// did not. A retained input is rebuilt and rendered as its own version, so an
	// attempt that began before an upgrade still equals its retained Job.
	taskInputVersion       = 7 // reviewed draft on a replacement revision
	taskCauseInputVersion  = 6
	taskPlanInputVersion   = 5
	taskRepairInputVersion = 4

	repairFindingsMaxCount = 10
	// Every blocker of a check goes to the repair: one that is left out costs an
	// attempt, and the independent check that finds it again.
	taskRepairFindingsMaxCount = 32
	taskRepairFindingMaxBytes  = 1200
	// failedCommandMaxBytes holds the end of a command's output and the command.
	failedCommandMaxBytes      = 3000
	failedCommandMaxShownBytes = 600
	defaultTaskAttempts        = 3
)

// ErrTaskNotRepairable marks a settled attempt that another one cannot repair:
// its check asks for a person or approved it, its provider failed, its model
// never ran, or it left no result to start from.
var ErrTaskNotRepairable = errors.New("task attempt is not repairable")

// NoFurtherTaskAttempt says what stands against another attempt after a failed
// one, or nothing. A hold can still delay an attempt that nothing stands against.
func NoFurtherTaskAttempt(out dispatch.EnvelopeOut, progress *TaskProgress, attempt, limit int32) string {
	switch {
	case dispatch.IsBillingExhaustion(out):
		return "the provider's credit is used up"
	case dispatch.IsProviderFailure(out):
		return "a provider's failure is not retried by itself"
	case failedOutsideItsWork(out, progress):
		return "nothing shows that its model ran"
	case attempt >= limit:
		return fmt.Sprintf("it was the last of %d", limit)
	}
	return ""
}

func failedOutsideItsWork(out dispatch.EnvelopeOut, progress *TaskProgress) bool {
	ran := out.Usage.Iterations != 0 || out.Usage.InputTokens != 0 || out.Usage.OutputTokens != 0
	stopped := out.Execution != nil && out.Execution.EndedBy == dispatch.RunTerminated
	return dispatch.IsProviderFailure(out) || !ran && !stopped && progress == nil
}

// TaskAttemptLimit bounds every executor attempt of one Task revision, the
// first included.
func TaskAttemptLimit(project *tidev1.Project) int32 {
	if limit := project.Spec.MaxAttemptsPerTask; limit > 0 {
		return limit
	}
	return defaultTaskAttempts
}

// TaskRepairSource names the settled attempt that the next one repairs. CheckID
// is empty when the executor itself failed.
type TaskRepairSource struct {
	ExecutorID string
	CheckID    string
	Attempt    int32
	// version is that of the retained input to rebuild, or zero for a new attempt.
	version  int
	retained []dispatch.RepairFinding
}

// TaskRepair is what an attempt after the first starts from. BaseCommit of the
// input stays the Task's original base, so declared paths and integration still
// cover the whole change and not only the part this attempt adds.
type TaskRepair struct {
	ExecutorID  string `json:"executorID"`
	CheckID     string `json:"checkID,omitempty"`
	StartCommit string `json:"startCommit"`
	// Unchecked marks a StartCommit that no check has seen: the checkpoint of an
	// attempt that was cut off.
	Unchecked bool                     `json:"unchecked,omitempty"`
	Findings  []dispatch.RepairFinding `json:"findings"`
}

// StartCommit is the exact commit the executor's worktree is checked out at.
func (input *TaskInput) StartCommit() string {
	if input.Repair != nil {
		return input.Repair.StartCommit
	}
	if input.Draft != nil {
		return input.Draft.Commit
	}
	return input.BaseCommit
}

// CurrentTaskCheck returns the check of the Task's current executor attempt. A
// repaired Task keeps its previous attempt's settled check until the next one
// replaces it, and that check says nothing about the current work.
func CurrentTaskCheck(task *tidev1.Task) *tidev1.StageTaskCheckExecution {
	e, check := task.Status.StageExecution, task.Status.StageCheckExecution
	if e == nil || check == nil || check.ExecutorID != e.ID {
		return nil
	}
	return check
}

// AwaitsTaskCheck reports a Task whose current attempt completed and whose check
// of that attempt has no Job yet.
func AwaitsTaskCheck(task *tidev1.Task) bool {
	e := task.Status.StageExecution
	if e == nil || e.State != plannerCompleted || e.FinishedAt == nil {
		return false
	}
	check := CurrentTaskCheck(task)
	return check == nil || check.State == plannerRequested && check.JobUID == ""
}

// ReadTaskRepair rebuilds a repair from the archived receipts of the attempt it
// replaces, never from current status. It grants no dispatch authority.
func ReadTaskRepair(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, source TaskRepairSource) (*TaskRepair, error) {
	if task == nil || task.Spec.ProjectRef == nil || task.Spec.StageRef == nil {
		return nil, fmt.Errorf("task repair requires Stage ownership")
	}
	owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
	_, settled, err := ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, source.ExecutorID)
	if err != nil {
		return nil, err
	}
	e := settled.Execution
	if e.Attempt != source.Attempt || e.Parent != *task.Spec.StageRef {
		return nil, fmt.Errorf("task repair source is not the previous attempt of this revision")
	}
	if !e.ActivationExpired && (e.Output == nil || e.State != plannerFailed && e.State != plannerCompleted) {
		return nil, fmt.Errorf("%w: executor %s left no result", ErrTaskNotRepairable, e.ID)
	}
	prior := task.DeepCopy()
	prior.Status.StageExecution, prior.Status.StageCheckExecution = &e, nil
	input, err := ReadTaskExecutionInput(ctx, repo, prior)
	if err != nil {
		return nil, err
	}
	if e.ActivationExpired {
		if source.CheckID != "" {
			return nil, fmt.Errorf("an unstarted executor cannot have a check")
		}
		// Preserve the original work and existing repair instructions. No
		// new candidate or checkpoint could have been produced.
		retry := &TaskRepair{ExecutorID: e.ID, StartCommit: input.StartCommit(), Unchecked: input.Draft != nil}
		if input.Repair != nil {
			retry.Unchecked, retry.Findings = input.Repair.Unchecked, input.Repair.Findings
		} else {
			retry.Findings = []dispatch.RepairFinding{{Summary: "The previous Job never started. Perform the original Task."}}
		}
		return retry, nil
	}
	out, err := ReadTaskOutput(ctx, repo, prior, *e.Output)
	if err != nil {
		return nil, err
	}
	if err := ValidateTaskOutputInput(input, prior, out); err != nil {
		return nil, err
	}
	if e.State == plannerFailed {
		if source.CheckID != "" {
			return nil, fmt.Errorf("failed Task executor cannot have an independent check")
		}
		progress, err := ReadTaskProgress(ctx, repo, input, &e)
		if err != nil && !errors.Is(err, errTaskProgressUnusable) {
			return nil, err
		}
		return failedTaskRepair(input, e, out, progress, source.version)
	}
	next, err := rejectedTaskRepair(ctx, repo, prior, owner, source, out)
	if err == nil && source.version == 0 && input.Version >= taskInputVersion {
		if err := requireRepairProgress(repo, input.Repair, next); err != nil {
			return nil, err
		}
	}
	return next, err
}

// A failed attempt leaves no candidate. The next one starts from its checkpoint,
// or else where it did, and still sees the findings it was given.
//
// An attempt may follow only a failure of the work or of the worker's own limits.
// A provider's failure stays with the operator, whatever was saved. A worker that
// was killed reported nothing, so only its verified checkpoint shows that it ran.
func failedTaskRepair(input *TaskInput, e tidev1.StageTaskExecution, out dispatch.EnvelopeOut, progress *TaskProgress, version int) (*TaskRepair, error) {
	if failedOutsideItsWork(out, progress) {
		return nil, fmt.Errorf("%w: executor %s failed outside its own work", ErrTaskNotRepairable, e.ID)
	}
	cause := strings.TrimSpace(out.Reason)
	if cause == "" {
		cause = string(out.TerminalReason)
	}
	repair := &TaskRepair{ExecutorID: e.ID, StartCommit: input.StartCommit(), Unchecked: input.Draft != nil}
	evidence := "The previous attempt failed: " + cause
	if input.Repair != nil {
		repair.Unchecked = input.Repair.Unchecked
	}
	if progress != nil {
		repair.StartCommit, repair.Unchecked = progress.Commit, true
		evidence = fmt.Sprintf("The previous attempt was cut off and left unchecked changes to %d declared files, which this one starts from. It ended with: %s", progress.Files, cause)
	}
	findings := BoundRepairFindings([]dispatch.Finding{{Evidence: evidence}}, taskRepairFindingMaxBytes)
	if input.Repair != nil {
		findings = append(findings, input.Repair.Findings...)
	}
	maxCount := taskRepairFindingsMaxCount
	if version == taskRepairInputVersion {
		maxCount = repairFindingsMaxCount
	}
	if (version == 0 || version >= taskCauseInputVersion) && len(findings) > maxCount {
		return nil, ErrRepairEvidence
	}
	repair.Findings = findings[:min(len(findings), maxCount)]
	return repair, nil
}

func rejectedTaskRepair(ctx context.Context, repo *gogit.Repository, prior *tidev1.Task, owner tidev1.ScopeRef, source TaskRepairSource, executed dispatch.EnvelopeOut) (*TaskRepair, error) {
	checkID := source.CheckID
	if checkID == "" {
		return nil, fmt.Errorf("completed Task executor requires its independent check")
	}
	_, settled, err := ReadTaskCheckSettlement(ctx, repo, prior.Namespace, *prior.Spec.ProjectRef, owner, checkID)
	if err != nil {
		return nil, err
	}
	check := settled.Execution
	if check.ExecutorID != prior.Status.StageExecution.ID {
		return nil, fmt.Errorf("task repair check belongs to another executor")
	}
	if check.State != plannerCompleted || check.Output == nil {
		return nil, fmt.Errorf("%w: check %s reached no verdict", ErrTaskNotRepairable, check.ID)
	}
	prior.Status.StageCheckExecution = &check
	out, err := ReadTaskCheckOutput(ctx, repo, prior, *check.Output)
	if err != nil {
		return nil, err
	}
	if out.Verdict == nil || (out.Verdict.Verdict != dispatch.VerdictRepairable && out.Verdict.Verdict != dispatch.VerdictBlocked) || out.StageTaskCheck == nil {
		return nil, fmt.Errorf("%w: check %s does not ask for changes", ErrTaskNotRepairable, check.ID)
	}
	if err := source.allowAfterCheck(ctx, repo, prior); err != nil {
		return nil, err
	}
	if executed.Git == nil || executed.Git.HeadSHA != out.StageTaskCheck.CandidateCommit {
		return nil, fmt.Errorf("task repair candidate differs from the checked one")
	}
	if UnstatedValue(out) != "" {
		return nil, fmt.Errorf("%w: check %s found a value that the plan has to state", ErrTaskNotRepairable, check.ID)
	}
	if out.Verdict.Verdict == dispatch.VerdictBlocked {
		d, err := disputeSelection(repo, prior, source)
		if err != nil {
			return nil, err
		}
		findings, err := d.findings(out, prior.Spec.DeclaredOutputPaths)
		if err != nil {
			return nil, err
		}
		return &TaskRepair{ExecutorID: check.ExecutorID, CheckID: check.ID, StartCommit: executed.Git.HeadSHA, Findings: findings}, nil
	}
	var findings []dispatch.RepairFinding
	switch source.version {
	case taskRepairInputVersion:
		findings = taskCheckFindings(out)
	case taskPlanInputVersion:
		findings = taskCheckCauses(out)
	default:
		if len(out.StageTaskCheck.CommandDigests) == 0 {
			retained, readErr := ReadTaskCheckExecutionInput(ctx, repo, prior)
			if readErr != nil {
				return nil, readErr
			}
			env, renderErr := retained.Envelope(&check)
			if renderErr != nil {
				return nil, renderErr
			}
			if len(env.Verify.Commands) != len(out.StageTaskCheck.Commands) {
				return nil, ErrRepairEvidence
			}
			for i, command := range env.Verify.Commands {
				if command != out.StageTaskCheck.Commands[i].Command {
					return nil, ErrRepairEvidence
				}
			}
		}
		findings, err = SupportedRepairCauses(out, owner.UID, prior.Spec.DeclaredOutputPaths, taskRepairFindingsMaxCount, failedCommandMaxBytes)
		if err != nil {
			return nil, err
		}
	}
	return &TaskRepair{ExecutorID: check.ExecutorID, CheckID: check.ID, StartCommit: executed.Git.HeadSHA, Findings: findings}, nil
}

// taskCheckCauses are the reasons why a check sent the work back: what a failed
// command printed, then every blocker. A remark is none. It may be one that another
// look did not confirm, and an executor that is told to fix it breaks what was right.
//
// Incident 2026-12-29: a command failed on one empty line at the end of a file. The
// repair was told the first 1200 bytes of the command and nine remarks, and not the
// line that names the file and the reason. The next attempt failed on it as well.
func taskCheckCauses(out dispatch.EnvelopeOut) []dispatch.RepairFinding {
	result := out.StageTaskCheck
	var causes []dispatch.RepairFinding
	for _, command := range result.Commands {
		causes = append(causes, failedCommand("Failed check", command)...)
	}
	if gate := result.IntegrationGateResult; gate != nil {
		causes = append(causes, failedCommand("Failed integration gate", *gate)...)
	}
	var blockers []dispatch.Finding
	for _, finding := range out.Verdict.Findings {
		if strings.EqualFold(finding.Severity, "blocker") && finding.Dimension != gateCommandDimension {
			blockers = append(blockers, withSuggestedFix(finding))
		}
	}
	causes = append(causes, boundRepairFindings(blockers, taskRepairFindingMaxBytes, taskRepairFindingsMaxCount-len(causes))...)
	if len(causes) == 0 {
		return taskCheckFindings(out)
	}
	return causes
}

const (
	// gateCommandDimension marks the worker's own finding about a failed command.
	gateCommandDimension = "gate-command"
	// unstatedValueDimension marks a result that somebody outside the work decides
	// and that nothing but the work itself states.
	unstatedValueDimension = "unstated-value"
)

// UnstatedValue returns what a check found the work to have guessed, or nothing.
// Another attempt could only guess again: the plan has to state the value.
func UnstatedValue(out dispatch.EnvelopeOut) string {
	if out.Verdict == nil {
		return ""
	}
	for _, finding := range out.Verdict.Findings {
		if finding.Dimension == unstatedValueDimension && strings.EqualFold(finding.Severity, "blocker") {
			return finding.Evidence
		}
	}
	return ""
}

func failedCommand(kind string, result dispatch.StageTaskCommandResult) []dispatch.RepairFinding {
	if result.ExitCode == 0 {
		return nil
	}
	return []dispatch.RepairFinding{{Severity: "blocker", Summary: FailedCommandCause(kind, result, failedCommandMaxBytes)}}
}

// FailedCommandCause says in at most maxBytes why a command failed. The end of its
// output comes first: it holds the reason, and a command alone can be longer than all
// that a repair is told.
func FailedCommandCause(kind string, result dispatch.StageTaskCommandResult, maxBytes int) string {
	command := result.Command
	output := strings.TrimSpace(result.OutputTail)
	if output == "" {
		return firstBytes(fmt.Sprintf("%s (exit %d): %s", kind, result.ExitCode, command), maxBytes)
	}
	if len(command) > failedCommandMaxShownBytes {
		command = firstBytes(command, failedCommandMaxShownBytes) + " [...]"
	}
	head, foot := fmt.Sprintf("%s (exit %d). Its output ends with:\n", kind, result.ExitCode), "\nThe command: "+command
	if room := maxBytes - len(head) - len(foot); room < maxBytes/2 {
		foot = ""
	}
	return head + lastBytes(output, maxBytes-len(head)-len(foot)) + foot
}

func firstBytes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "")
}

func lastBytes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[len(text)-limit:], "")
}

func withSuggestedFix(finding dispatch.Finding) dispatch.Finding {
	if finding.Evidence != "" && finding.SuggestedFix != "" {
		finding.Evidence += " Suggested fix: " + finding.SuggestedFix
	}
	return finding
}

// taskCheckFindings is what a repair of version 4 is told, and one whose check names
// no cause: every finding, in the check's order.
func taskCheckFindings(out dispatch.EnvelopeOut) []dispatch.RepairFinding {
	result := out.StageTaskCheck
	findings := make([]dispatch.Finding, 0, len(out.Verdict.Findings)+len(result.Commands)+1)
	for _, command := range result.Commands {
		if command.ExitCode != 0 {
			findings = append(findings, dispatch.Finding{Evidence: fmt.Sprintf("Failed check (exit %d): %s", command.ExitCode, command.Command)})
		}
	}
	if gate := result.IntegrationGateResult; gate != nil && gate.ExitCode != 0 {
		findings = append(findings, dispatch.Finding{Evidence: fmt.Sprintf("Failed integration gate (exit %d): %s", gate.ExitCode, gate.Command)})
	}
	for _, finding := range out.Verdict.Findings {
		findings = append(findings, withSuggestedFix(finding))
	}
	if bounded := BoundRepairFindings(findings, taskRepairFindingMaxBytes); len(bounded) != 0 {
		return bounded
	}
	return BoundRepairFindings([]dispatch.Finding{{Evidence: "The independent check asked for changes. " + out.Verdict.Summary}}, taskRepairFindingMaxBytes)
}

// BoundRepairFindings condenses a verdict's findings into the bounded shape a
// repair prompt renders. Each summary comes from Evidence, else SuggestedFix.
// A finding without either tells a model nothing and is left out.
func BoundRepairFindings(findings []dispatch.Finding, maxBytes int) []dispatch.RepairFinding {
	return boundRepairFindings(findings, maxBytes, repairFindingsMaxCount)
}

func boundRepairFindings(findings []dispatch.Finding, maxBytes, maxCount int) []dispatch.RepairFinding {
	var out []dispatch.RepairFinding
	for _, f := range findings {
		summary := strings.TrimSpace(f.Evidence)
		if summary == "" {
			summary = strings.TrimSpace(f.SuggestedFix)
		}
		if summary == "" {
			continue
		}
		if len(out) >= maxCount {
			break
		}
		out = append(out, dispatch.RepairFinding{Severity: f.Severity, Confidence: f.Confidence, Summary: firstBytes(summary, maxBytes)})
	}
	return out
}

func validateTaskInputRepair(input *TaskInput) error {
	repair := input.Repair
	if input.Version < taskPlanInputVersion && (repair != nil) != (input.Version == taskRepairInputVersion) {
		return fmt.Errorf("task input version differs from its repair")
	}
	if repair == nil {
		return nil
	}
	maxCount, maxBytes := repairFindingsMaxCount, taskRepairFindingMaxBytes
	if input.Version >= taskPlanInputVersion {
		maxCount, maxBytes = taskRepairFindingsMaxCount, failedCommandMaxBytes
	}
	if !boundedText(repair.ExecutorID, 253) || repair.CheckID != "" && !boundedText(repair.CheckID, 253) || !validRootCommit(repair.StartCommit) || len(repair.Findings) < 1 || len(repair.Findings) > maxCount {
		return fmt.Errorf("invalid Task repair")
	}
	for _, finding := range repair.Findings {
		if input.Version >= taskCauseInputVersion && repair.CheckID != "" && !validRepairCause(finding.Cause, input.Task.UID, repair.CheckID) {
			return ErrRepairEvidence
		}
		if strings.TrimSpace(finding.Summary) == "" || len(finding.Summary) > maxBytes || !utf8.ValidString(finding.Summary) {
			return fmt.Errorf("invalid Task repair finding")
		}
	}
	return nil
}

func (s TaskRepairSource) allowAfterCheck(ctx context.Context, repo *gogit.Repository, prior *tidev1.Task) error {
	if s.version != 0 || prior.Status.StageCheckExecution.Attempt <= 1 {
		return nil
	}
	in, err := ReadTaskCheckExecutionInput(ctx, repo, prior)
	if err != nil {
		return err
	}
	if in.IsChallenge() {
		return fmt.Errorf("%w: independent challenge ended without approval", ErrTaskNotRepairable)
	}
	return nil
}
