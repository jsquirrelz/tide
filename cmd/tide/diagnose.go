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

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type diagnosis struct {
	Dispatch  int32    `json:"dispatch,omitempty"`
	WorkLimit int32    `json:"workLimit,omitempty"`
	Scope     string   `json:"scope"`
	Owner     string   `json:"owner,omitempty"`
	History   string   `json:"history,omitempty"`
	Current   string   `json:"current"`
	Evidence  []string `json:"evidence,omitempty"`
	Next      string   `json:"next,omitempty"`
}

func newDiagnoseCmd() *cobra.Command {
	return &cobra.Command{Use: "diagnose PROJECT",
		Short: "Inspect Stage history, current holds and Task recovery options without writing",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			reader, err := K8sClient()
			if err != nil {
				return err
			}
			ns, err := resolveNamespace()
			if err != nil {
				return err
			}
			key := client.ObjectKey{Namespace: ns, Name: args[0]}
			return diagnose(cmd.Context(), reader, key, outputFormat, cmd.OutOrStdout())
		}}
}

// Read each resource kind once. A mixed snapshot cannot authorize changes.
// Print only status reasons and receipt identities, never provider messages.
func diagnose(ctx context.Context, reader client.Reader, key client.ObjectKey, format string, w io.Writer) error {
	var project tidev1.Project
	if err := reader.Get(ctx, key, &project); err != nil {
		return err
	}
	var scopes tidev1.StageList
	var tasks tidev1.TaskList
	if err := reader.List(ctx, &scopes, client.InNamespace(key.Namespace)); err != nil {
		return err
	}
	if err := reader.List(ctx, &tasks, client.InNamespace(key.Namespace)); err != nil {
		return err
	}
	rows := make([]diagnosis, 0, len(scopes.Items)+len(tasks.Items))
	parents := map[string]*tidev1.Stage{}
	for i := range scopes.Items {
		s := &scopes.Items[i]
		if s.Spec.ProjectRef.UID != string(project.UID) || s.Spec.ProjectRef.Name != key.Name {
			continue
		}
		parents[string(s.UID)] = s
		rows = append(rows, diagnoseStage(s))
	}
	for i := range tasks.Items {
		t := &tasks.Items[i]
		ref := t.Spec.ProjectRef
		if ref == nil || ref.UID != string(project.UID) || ref.Name != key.Name || t.Spec.StageRef == nil {
			continue
		}
		row := diagnoseTask(t, stage.TaskAttemptLimit(&project))
		row.planRecovery(t, parents[t.Spec.StageRef.UID])
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Scope < rows[j].Scope })
	switch format {
	case planFormatJSON:
		return json.NewEncoder(w).Encode(rows)
	case planFormatHuman, "":
		for _, row := range rows {
			if _, err := fmt.Fprintf(w, "%s %s  %s  %s\n", row.Scope, row.Owner, row.Current, row.History); err != nil {
				return err
			}
			if row.Dispatch > 0 {
				fmt.Fprintf(w, "  Dispatch %d, work limit %d\n", row.Dispatch, row.WorkLimit)
			}
			for _, line := range append(row.Evidence, row.Next) {
				if line != "" {
					if _, err := fmt.Fprintln(w, "  "+line); err != nil {
						return err
					}
				}
			}
		}
		return nil
	default:
		return fmt.Errorf("diagnose supports human or json output")
	}
}

func (d *diagnosis) addEvidence(id string, ref *tidev1.StageArtifactRef) {
	if ref != nil {
		id += " " + ref.Commit + ":" + ref.Path + " sha256=" + ref.SHA256
	}
	d.Evidence = append(d.Evidence, id)
}

func diagnoseTask(t *tidev1.Task, limit int32) diagnosis {
	d := diagnosis{Scope: "task/" + t.Name, Current: "awaiting observation"}
	if p := t.Spec.StageRef; p != nil {
		d.Owner = fmt.Sprintf("stage/%s r%d", p.Name, p.Revision)
	}
	e, c := t.Status.StageExecution, stage.CurrentTaskCheck(t)
	if e != nil {
		d.addEvidence(e.ID, e.Output)
	}
	if c != nil {
		d.addEvidence(c.ID, c.Output)
	}
	d.observeTask(t)
	d.Current, d.Next = stage.TaskRecoveryAdvice(t, d.Current, limit)
	d.WorkLimit = limit
	if e != nil {
		d.Dispatch = e.Attempt
	}
	return d
}

func diagnoseStage(s *tidev1.Stage) diagnosis {
	d := diagnosis{Scope: "stage/" + s.Name, Current: "awaiting observation"}
	a := meta.FindStatusCondition(s.Status.Conditions, "Accepted")
	if a != nil && a.Status == metav1.ConditionTrue && a.Reason == "RevisionAccepted" {
		d.History = a.Message
	}
	if r := meta.FindStatusCondition(s.Status.Conditions, "Ready"); r != nil && r.ObservedGeneration == s.Generation {
		d.Current = r.Reason
	}
	if e := s.Status.VerificationExecution; e != nil {
		d.addEvidence(e.ID, e.Output)
	}
	for _, prev := range s.Status.Superseded {
		d.History += fmt.Sprintf(" [superseded r%d -> r%d]", prev.Request.From.Revision, prev.Request.ToRevision)
	}
	if r := s.Status.Rescope; r != nil && r.State != "Complete" {
		d.Current = fmt.Sprintf("rescope r%d -> r%d %s", r.From.Revision, r.ToRevision, r.State)
	}
	switch d.Current {
	case "StageRepairHeld", "RepairEvidenceHeld", stage.StageRepairApprovalRequiredReason, stage.VerificationBlocked:
		d.Next = "Review the original verification evidence, remaining limits and plan ownership before replacing work."
	}
	if a := s.Status.AdmittedRevision; a != nil && stage.StopOf(d.Current) == stage.StopFailed {
		d.Next = previewCommand(s, a)
	}
	return d
}

func (d *diagnosis) observeTask(t *tidev1.Task) {
	const ready = "StageReady"
	names := []string{ready, "ExecutionHoldsClear", "StageDispatchReady", "StageCheckReady", tidev1.ConditionVerifyHalt}
	for _, name := range names {
		cond := meta.FindStatusCondition(t.Status.Conditions, name)
		if cond == nil || cond.ObservedGeneration != t.Generation {
			continue
		}
		if name == ready && cond.Status == metav1.ConditionTrue && cond.Reason == stage.TaskAcceptedReason {
			d.History = cond.Reason
		}
		if name == ready ||
			name == tidev1.ConditionVerifyHalt && cond.Status == metav1.ConditionTrue ||
			name != tidev1.ConditionVerifyHalt && cond.Status == metav1.ConditionFalse {
			d.Current = cond.Reason
		}
	}

}

// Only offer a preview for authenticated membership of the observed revision.
// The server checks these preconditions again before preparing any work.
func (d *diagnosis) planRecovery(task *tidev1.Task, parent *tidev1.Stage) {
	if parent == nil || task.Spec.Culled != nil || d.History == stage.TaskAcceptedReason ||
		(d.Current != stage.TaskRepairStalledReason && !strings.HasSuffix(d.Current, " (attempts exhausted)")) {
		return
	}
	p, a := task.Spec.StageRef, parent.Status.AdmittedRevision
	if p == nil || a == nil || p.Name != parent.Name || p.UID != string(parent.UID) ||
		p.Revision != a.Key.Revision || p.PlanDigest != a.Key.PlanDigest || parent.Spec.Cull != nil ||
		parent.Status.Rescope != nil && parent.Status.Rescope.State != "Complete" {
		return
	}
	accepted := meta.FindStatusCondition(parent.Status.Conditions, "Accepted")
	if accepted != nil && accepted.Status == metav1.ConditionTrue {
		return
	}
	d.Next += " " + previewCommand(parent, a)
}

func previewCommand(s *tidev1.Stage, a *tidev1.StageAdmissionRecord) string {
	return fmt.Sprintf("tide rescope stage/%s -n %s --expected-uid %s --project-uid %s "+
		"--generation %d --revision %d --digest %s --to-revision %d --mode drain --request-id \"$REQUEST_ID\" "+
		" --replacement \"$REPLACEMENT_JSON\" --reason 'review replacement' --dry-run",
		s.Name, s.Namespace, s.UID, s.Spec.ProjectRef.UID, s.Generation,
		a.Key.Revision, a.Key.PlanDigest, a.Key.Revision+1)
}
