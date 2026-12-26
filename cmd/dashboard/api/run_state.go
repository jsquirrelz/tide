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

package api

import (
	"cmp"
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// runState is what a person watching a run needs to know first. The server
// derives it from current status. It never authorizes work or records
// acceptance; the raw readiness reason stays available as a scope's state.
type runState string

const (
	runFailed     runState = "Failed"
	runNeedsYou   runState = "NeedsYou"
	runRunning    runState = "Running"
	runWaiting    runState = "Waiting"
	runAccepted   runState = "Accepted"
	runSuperseded runState = "Superseded"
)

// runUrgency orders runs for attention. A state it omits sorts last.
var runUrgency = map[runState]int{runFailed: 0, runNeedsYou: 1, runRunning: 2, runWaiting: 3, runAccepted: 4}

// runCause names the scope that stopped and what its controller reported.
type runCause struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	UID     string `json:"uid"`
	Title   string `json:"title,omitempty"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// scopeRun is a scope's run state with the stop, if any, that explains it.
type scopeRun struct {
	RunState runState  `json:"runState,omitempty"`
	Cause    *runCause `json:"cause,omitempty"`
}

// runStates derives every member's state and carries a stop up to the Stages and
// Project that contain it, because their own conditions only say that acceptance
// is pending. The most urgent state wins, except that work a scope runs itself,
// such as a repair planner, outranks the stopped children it may replace.
// Replaced work never affects its parent.
func runStates(project *tidev1.Project, members map[string]dispatchOwner, objects []dispatchMemberObject) map[string]scopeRun {
	children := make(map[string][]dispatchMemberObject)
	for _, entry := range objects {
		if member, ok := members[string(entry.object.GetUID())]; ok {
			children[member.ParentUID] = append(children[member.ParentUID], entry)
		}
	}
	states := make(map[string]scopeRun, len(members))
	// CurrentGraph selects current children by the same revision rule but refuses
	// an inconsistent run, which is when a person most needs this view.
	var visit func(uid string, own scopeRun, final bool, revision int64, superseded bool) scopeRun
	visit = func(uid string, own scopeRun, final bool, revision int64, superseded bool) scopeRun {
		below := children[uid]
		slices.SortFunc(below, func(a, b dispatchMemberObject) int {
			x, y := members[string(a.object.GetUID())], members[string(b.object.GetUID())]
			return cmp.Or(cmp.Compare(x.Title, y.Title), cmp.Compare(x.UID, y.UID))
		})
		for _, entry := range below {
			var run scopeRun
			member := members[string(entry.object.GetUID())]
			switch scope := entry.object.(type) {
			case *tidev1.Stage:
				planned := int64(0)
				if scope.Spec.Plan != nil {
					planned = scope.Spec.Plan.Revision
				}
				childRun, childFinal := stageRun(member, scope)
				run = visit(member.UID, childRun, childFinal, planned, superseded || scope.Spec.ParentAdmission.Revision < revision)
			case *tidev1.Task:
				run = taskRun(member, scope)
				if superseded || scope.Spec.StageRef.Revision < revision {
					run = scopeRun{RunState: runSuperseded}
				}
				states[member.UID] = run
			}
			if !final && run.RunState != runAccepted && run.RunState != runSuperseded && runUrgency[run.RunState] < runUrgency[own.RunState] {
				own = run
			}
		}
		if superseded {
			own = scopeRun{RunState: runSuperseded}
		}
		states[uid] = own
		return own
	}
	revision := int64(0)
	if record := cmp.Or(project.Status.StageRootAdmission, project.Status.StageRootPending); record != nil {
		revision = record.Key.Revision
	}
	uid := string(project.UID)
	own, final := projectRun(members[uid], project)
	visit(uid, own, final, revision, false)
	return states
}

// executing reports work that may hold a model slot or a Job. A Job can exist
// from the moment its dispatch is recorded.
func executing(state string, dispatched *metav1.Time) bool {
	return state == executionRunning || state == executionRequested && dispatched != nil
}

func taskRun(member dispatchOwner, task *tidev1.Task) scopeRun {
	if stageTaskScopeState(task) == scopeStateAccepted {
		return scopeRun{RunState: runAccepted}
	}
	if e := task.Status.StageExecution; e != nil && executing(e.State, e.DispatchStartedAt) {
		return scopeRun{RunState: runRunning}
	}
	if e := task.Status.StageCheckExecution; e != nil && executing(e.State, e.DispatchStartedAt) {
		return scopeRun{RunState: runRunning}
	}
	return stoppedRun(member, task.Status.Conditions, task.Generation, "StageReady")
}

// stageRun also reports whether the Stage's own state stands whatever its
// children report.
func stageRun(member dispatchOwner, scope *tidev1.Stage) (scopeRun, bool) {
	if stageScopeState(scope) == scopeStateAccepted {
		return scopeRun{RunState: runAccepted}, true
	}
	if e := scope.Status.PlannerExecution; e != nil && executing(e.State, e.DispatchStartedAt) {
		return scopeRun{RunState: runRunning}, true
	}
	if e := scope.Status.VerificationExecution; e != nil && executing(e.State, e.DispatchStartedAt) {
		return scopeRun{RunState: runRunning}, true
	}
	// A requested replacement answers whatever stopped the old revision.
	if request := scope.Spec.Rescope; request != nil && (!stageadmission.RescopeMatches(scope.Status.Rescope, request) || scope.Status.Rescope.State != "Complete") {
		return scopeRun{RunState: runWaiting}, true
	}
	return stoppedRun(member, scope.Status.Conditions, scope.Generation, "Ready"), false
}

func projectRun(member dispatchOwner, project *tidev1.Project) (scopeRun, bool) {
	conditions := project.Status.Conditions
	if stageProjectScopeState(project) == scopeStateAccepted {
		if delivered := meta.FindStatusCondition(conditions, tidev1.ConditionDelivered); delivered != nil && delivered.Status == metav1.ConditionFalse && delivered.Reason != tidev1.ReasonDeliveryPending {
			return stopAt(member, runNeedsYou, *delivered), true
		}
		return scopeRun{RunState: runAccepted}, true
	}
	if clone := meta.FindStatusCondition(conditions, tidev1.ConditionCloneFailed); clone != nil && clone.Status == metav1.ConditionTrue {
		return stopAt(member, runFailed, *clone), false
	}
	for _, kind := range []string{tidev1.ConditionBudgetBlocked, tidev1.ConditionBudgetExceeded, tidev1.ConditionBillingHalt, tidev1.ConditionVerifyHalt} {
		if hold := meta.FindStatusCondition(conditions, kind); hold != nil && hold.Status == metav1.ConditionTrue {
			return stopAt(member, runNeedsYou, *hold), false
		}
	}
	return stoppedRun(member, conditions, project.Generation, "StageReady"), false
}

// stoppedRun reads the readiness and declared hold of the current generation.
func stoppedRun(member dispatchOwner, conditions []metav1.Condition, generation int64, readiness string) scopeRun {
	if ready := currentScopeCondition(conditions, generation, readiness); ready != nil && ready.Status != metav1.ConditionTrue {
		if run, ok := stopFor(member, *ready); ok {
			return run
		}
	}
	if hold := currentScopeCondition(conditions, generation, "Waiting"); hold != nil && hold.Status == metav1.ConditionTrue {
		if run, ok := stopFor(member, *hold); ok {
			return run
		}
	}
	return scopeRun{RunState: runWaiting}
}

func stopFor(member dispatchOwner, condition metav1.Condition) (scopeRun, bool) {
	switch stageadmission.StopOf(condition.Reason) {
	case stageadmission.StopFailed:
		return stopAt(member, runFailed, condition), true
	case stageadmission.StopHeld:
		return stopAt(member, runNeedsYou, condition), true
	}
	return scopeRun{}, false
}

func stopAt(member dispatchOwner, state runState, condition metav1.Condition) scopeRun {
	return scopeRun{RunState: state, Cause: &runCause{Kind: member.Kind, Name: member.Name, UID: member.UID, Title: member.Title, Reason: condition.Reason, Message: condition.Message}}
}

// lastActivity is the latest time a member's work was requested, dispatched or
// finished. Conditions are left out: polling can rewrite them long after a stop.
func lastActivity(project *tidev1.Project, objects []dispatchMemberObject) *metav1.Time {
	latest := project.CreationTimestamp
	saw := func(times ...*metav1.Time) {
		for _, t := range times {
			if t != nil && t.After(latest.Time) {
				latest = *t
			}
		}
	}
	for _, entry := range objects {
		switch scope := entry.object.(type) {
		case *tidev1.Stage:
			if e := scope.Status.PlannerExecution; e != nil {
				saw(&e.RequestedAt, e.DispatchStartedAt, e.FinishedAt)
			}
			if e := scope.Status.VerificationExecution; e != nil {
				saw(&e.RequestedAt, e.DispatchStartedAt, e.FinishedAt)
			}
		case *tidev1.Task:
			if e := scope.Status.StageExecution; e != nil {
				saw(&e.RequestedAt, e.DispatchStartedAt, e.FinishedAt)
			}
			if e := scope.Status.StageCheckExecution; e != nil {
				saw(&e.RequestedAt, e.DispatchStartedAt, e.FinishedAt)
			}
		}
	}
	return &latest
}
